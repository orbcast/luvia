import Foundation
import Network

public struct VideoCacheProxyOptions: Sendable {
    public var maxBytes: Int64
    public var maxObjectBytes: Int64
    public var allowPrivate: Bool
    public var requestTimeout: TimeInterval

    public init(
        maxBytes: Int64 = DiskCacheStore.defaultMaxBytes,
        maxObjectBytes: Int64 = 64 * 1024 * 1024,
        allowPrivate: Bool = false,
        requestTimeout: TimeInterval = 30
    ) {
        self.maxBytes = maxBytes
        self.maxObjectBytes = max(1, maxObjectBytes)
        self.allowPrivate = allowPrivate
        self.requestTimeout = requestTimeout
    }
}

private final class RedirectGuardDelegate: NSObject, URLSessionTaskDelegate, Sendable {
    let allowPrivate: Bool

    init(allowPrivate: Bool) {
        self.allowPrivate = allowPrivate
    }

    func urlSession(
        _ session: URLSession,
        task: URLSessionTask,
        willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest,
        completionHandler: @escaping (URLRequest?) -> Void
    ) {
        completionHandler(
            ProxyGuard.sanitizeRedirectRequest(
                response: response,
                newRequest: request,
                allowPrivate: allowPrivate
            )
        )
    }
}

/// Loopback HTTP/1.1 caching proxy built on `Network.framework` `NWListener`.
/// Binds exclusively to `127.0.0.1:0`, enforces a per-session random token and SSRF
/// filtering (including redirect downgrade blocking and credential stripping), streams
/// non-playlist segments while caching copies in parallel over keep-alive connections,
/// rewrites HLS playlists to preserve `playbackHeaders`, supports HTTP `Range` slicing,
/// and warms up the first 3 segments of the next HLS episode.
public final class VideoCacheProxy: @unchecked Sendable {
    private static let defaultUserAgent = "Luvia/1.0 (+videocache)"
    private static let prefetchSegments = 3
    private static let prefetchHops = 2
    private static let maxRequestBytes = 64 * 1024
    private static let sniffPrefixBytes = 64
    private static let transferReportBatchBytes: Int64 = 32 * 1024
    private static let headerTerminator = Data([0x0D, 0x0A, 0x0D, 0x0A])

    public let store: DiskCacheStore
    private let options: VideoCacheProxyOptions
    private let maxCacheObjectBytes: Int64
    private let token: String
    private let session: URLSession
    private let relay: StreamingHTTPRelay
    private let listenerQueue = DispatchQueue(label: "app.luvia.videocache.listener")
    private let connectionQueue = DispatchQueue(label: "app.luvia.videocache.conn", attributes: .concurrent)

    private let stateLock = NSLock()
    private var listener: NWListener?
    private var currentBaseURL: String?
    private var isStopped = false
    private var inflight: [String: Task<CachedDiskObject?, Never>] = [:]
    private var prefetchTasks: [Task<Void, Never>] = []
    private var headerBook: [String: [String: String]] = [:]
    private var headerOrder: [String] = []

    public init(directory: URL, options: VideoCacheProxyOptions = VideoCacheProxyOptions()) {
        self.options = options
        self.maxCacheObjectBytes = min(max(1, options.maxBytes), max(1, options.maxObjectBytes))
        self.store = DiskCacheStore(directory: directory, maxBytes: options.maxBytes)
        self.token = ProxyGuard.generateToken()

        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForRequest = options.requestTimeout
        config.timeoutIntervalForResource = max(options.requestTimeout * 4, 120)
        config.requestCachePolicy = .reloadIgnoringLocalCacheData
        config.urlCache = nil
        let delegate = RedirectGuardDelegate(allowPrivate: options.allowPrivate)
        self.session = URLSession(configuration: config, delegate: delegate, delegateQueue: nil)

        let relayConfig = URLSessionConfiguration.ephemeral
        // Under streaming relay, timeoutIntervalForRequest behaves as idle time between chunks.
        relayConfig.timeoutIntervalForRequest = max(options.requestTimeout, 60)
        relayConfig.timeoutIntervalForResource = max(options.requestTimeout * 20, 600)
        relayConfig.requestCachePolicy = .reloadIgnoringLocalCacheData
        relayConfig.urlCache = nil
        self.relay = StreamingHTTPRelay(configuration: relayConfig, allowPrivate: options.allowPrivate)
    }

    public var baseURL: String? {
        stateLock.withLock { currentBaseURL }
    }

    public var sessionToken: String { token }

    private final class StartOnceContinuation: @unchecked Sendable {
        private let lock = NSLock()
        private var resumed = false
        private let continuation: CheckedContinuation<String, Error>

        init(_ continuation: CheckedContinuation<String, Error>) {
            self.continuation = continuation
        }

        func finish(_ result: Result<String, Error>) {
            let shouldResume = lock.withLock { () -> Bool in
                guard !resumed else { return false }
                resumed = true
                return true
            }
            if shouldResume {
                continuation.resume(with: result)
            }
        }
    }

    private final class StreamCompletion: @unchecked Sendable {
        private let lock = NSLock()
        private var finished = false
        private var value: CachedDiskObject?
        private var continuation: CheckedContinuation<CachedDiskObject?, Never>?

        func wait() async -> CachedDiskObject? {
            await withTaskCancellationHandler {
                await withCheckedContinuation { (cont: CheckedContinuation<CachedDiskObject?, Never>) in
                    let immediate = lock.withLock { () -> (Bool, CachedDiskObject?) in
                        if finished { return (true, value) }
                        continuation = cont
                        return (false, nil)
                    }
                    if immediate.0 {
                        cont.resume(returning: immediate.1)
                    }
                }
            } onCancel: {
                self.finish(nil)
            }
        }

        func finish(_ result: CachedDiskObject?) {
            let cont = lock.withLock { () -> CheckedContinuation<CachedDiskObject?, Never>? in
                guard !finished else { return nil }
                finished = true
                value = result
                let held = continuation
                continuation = nil
                return held
            }
            cont?.resume(returning: result)
        }
    }

    private struct RequestHead {
        let method: String
        let targetPath: String
        let httpVersion: String
        let headers: [String: String]

        var wantsKeepAlive: Bool {
            let conn = (headers["connection"] ?? "").lowercased()
            if conn.contains("close") { return false }
            if httpVersion.hasSuffix("1.0") { return conn.contains("keep-alive") }
            return true
        }
    }

    private enum ResponseFraming: Equatable {
        case contentLength(Int64)
        case chunked
        case close
    }

    private enum InflightClaim {
        case leader(StreamCompletion)
        case follower(Task<CachedDiskObject?, Never>)
    }

    /// Starts the loopback listener if not already active and returns the base URL (`http://127.0.0.1:<port>`).
    @discardableResult
    public func start() async throws -> String {
        if let existing = baseURL {
            return existing
        }
        return try await withCheckedThrowingContinuation { continuation in
            let once = StartOnceContinuation(continuation)

            do {
                let params = NWParameters.tcp
                params.allowLocalEndpointReuse = true
                params.requiredLocalEndpoint = NWEndpoint.hostPort(host: .ipv4(.loopback), port: .any)
                let newListener = try NWListener(using: params)

                newListener.stateUpdateHandler = { [weak self] state in
                    guard let self else {
                        once.finish(.failure(ProxyGuardError.badURL))
                        return
                    }
                    switch state {
                    case .ready:
                        if let port = newListener.port?.rawValue {
                            let url = "http://127.0.0.1:\(port)"
                            self.stateLock.withLock {
                                self.listener = newListener
                                self.currentBaseURL = url
                                self.isStopped = false
                            }
                            once.finish(.success(url))
                        } else {
                            once.finish(.failure(ProxyGuardError.badURL))
                        }
                    case let .failed(error):
                        self.stateLock.withLock {
                            if self.listener === newListener {
                                self.listener = nil
                                self.currentBaseURL = nil
                            }
                        }
                        once.finish(.failure(error))
                    case .cancelled:
                        self.stateLock.withLock {
                            if self.listener === newListener {
                                self.listener = nil
                                self.currentBaseURL = nil
                            }
                        }
                        once.finish(.failure(CancellationError()))
                    default:
                        break
                    }
                }

                newListener.newConnectionHandler = { [weak self] connection in
                    guard let self else {
                        connection.cancel()
                        return
                    }
                    connection.start(queue: self.connectionQueue)
                    Task.detached(priority: .userInitiated) { [weak self] in
                        guard let self else {
                            connection.cancel()
                            return
                        }
                        await self.handleConnectionLoop(connection)
                    }
                }

                stateLock.withLock {
                    self.listener = newListener
                    self.isStopped = false
                }

                newListener.start(queue: listenerQueue)
            } catch {
                once.finish(.failure(error))
            }
        }
    }

    /// Re-creates the loopback listener after iOS background suspension cancels the socket.
    public func restartIfNeeded() async {
        if baseURL != nil { return }
        _ = try? await start()
    }

    public func stop() {
        let (activeListener, tasks, running) = stateLock.withLock { () -> (NWListener?, [Task<Void, Never>], [Task<CachedDiskObject?, Never>]) in
            isStopped = true
            let existingListener = listener
            listener = nil
            currentBaseURL = nil
            let existingPrefetch = prefetchTasks
            prefetchTasks.removeAll()
            let existingInflight = Array(inflight.values)
            inflight.removeAll()
            return (existingListener, existingPrefetch, existingInflight)
        }

        for task in tasks { task.cancel() }
        for task in running { task.cancel() }
        activeListener?.cancel()
    }

    /// Rewrites an upstream http(s) URL into an authenticated loopback proxy URL.
    /// Falls back to `rawURL` if the proxy is not running or the URL is not http(s).
    public func proxyURL(for rawURL: String, headers: [String: String] = [:]) -> String {
        guard let base = baseURL,
              let parsed = URL(string: rawURL),
              let scheme = parsed.scheme?.lowercased(),
              scheme == "http" || scheme == "https"
        else {
            return rawURL
        }
        if !headers.isEmpty {
            recordHeadersSync(headers, for: rawURL, overwrite: true)
        }
        return makeProxyURL(base: base, upstream: rawURL)
    }

    private func recordHeadersSync(_ headers: [String: String], for rawURL: String, overwrite: Bool) {
        guard !headers.isEmpty else { return }
        let key = DiskCacheStore.key(for: rawURL)
        stateLock.withLock {
            if overwrite || headerBook[key] == nil {
                if headerBook[key] == nil {
                    headerOrder.append(key)
                }
                headerBook[key] = headers
                while headerOrder.count > DiskCacheStore.maxHeaderEntries {
                    let oldest = headerOrder.removeFirst()
                    headerBook.removeValue(forKey: oldest)
                }
            }
        }
    }

    private func lookupHeadersSync(for rawURL: String) -> [String: String] {
        let key = DiskCacheStore.key(for: rawURL)
        return stateLock.withLock { headerBook[key] ?? [:] }
    }

    /// Warms an HLS playlist and its first `prefetchSegments` entries without blocking playback.
    public func prefetch(url rawURL: String, headers: [String: String] = [:]) {
        guard HLSRewriter.isPlaylistAddress(rawURL),
              let parsed = URL(string: rawURL),
              (try? ProxyGuard.validateTarget(parsed, allowPrivate: options.allowPrivate)) != nil
        else {
            return
        }
        if !headers.isEmpty {
            recordHeadersSync(headers, for: rawURL, overwrite: true)
        }
        let task = Task { [weak self] in
            guard let self else { return }
            if !headers.isEmpty {
                await self.store.rememberHeaders(headers, for: rawURL)
            }
            await self.prefetchPlaylist(rawURL: rawURL, hopsRemaining: Self.prefetchHops)
        }
        stateLock.withLock {
            prefetchTasks.append(task)
            if prefetchTasks.count > 16 {
                prefetchTasks.removeFirst(prefetchTasks.count - 16)
            }
        }
    }

    public func diskUsageBytes() async -> Int64 {
        await store.diskUsageBytes()
    }

    public func clearCache() async {
        stateLock.withLock {
            headerBook.removeAll()
            headerOrder.removeAll()
        }
        await store.clearAll()
    }

    public func currentTransfer() async -> TransferSnapshot? {
        await store.currentTransfer()
    }

    // MARK: - Connection Loop & HTTP/1.1 Keep-Alive

    private func makeProxyURL(base: String, upstream: String) -> String {
        var components = URLComponents(string: "\(base)/media")!
        components.queryItems = [
            URLQueryItem(name: "t", value: token),
            URLQueryItem(name: "u", value: upstream),
        ]
        return components.url?.absoluteString ?? upstream
    }

    private func handleConnectionLoop(_ connection: NWConnection) async {
        var carry = Data()
        while true {
            do {
                guard let headerData = try await receiveRequestHeader(on: connection, carry: &carry) else {
                    connection.cancel()
                    return
                }
                guard let head = Self.parseRequestHead(headerData) else {
                    await sendErrorAndClose(status: 400, reason: "Bad Request", on: connection)
                    return
                }
                let keepAlive = await processHTTPRequest(head, on: connection)
                if !keepAlive {
                    connection.cancel()
                    return
                }
            } catch {
                connection.cancel()
                return
            }
        }
    }

    private func receiveRequestHeader(on connection: NWConnection, carry: inout Data) async throws -> Data? {
        while true {
            if let range = carry.range(of: Self.headerTerminator) {
                let header = Data(carry[..<range.lowerBound])
                carry = Data(carry[range.upperBound...])
                return header
            }
            if carry.count > Self.maxRequestBytes {
                return nil
            }
            let chunk = try await receiveChunk(on: connection, maxLength: 16 * 1024)
            if chunk.isEmpty {
                return nil
            }
            carry.append(chunk)
        }
    }

    private func receiveChunk(on connection: NWConnection, maxLength: Int) async throws -> Data {
        try await withCheckedThrowingContinuation { continuation in
            connection.receive(minimumIncompleteLength: 1, maximumLength: maxLength) { data, _, isComplete, error in
                if let error {
                    continuation.resume(throwing: error)
                } else if let data, !data.isEmpty {
                    continuation.resume(returning: data)
                } else if isComplete {
                    continuation.resume(returning: Data())
                } else {
                    continuation.resume(returning: Data())
                }
            }
        }
    }

    private static func parseRequestHead(_ data: Data) -> RequestHead? {
        let text = String(decoding: data, as: UTF8.self)
        let lines = text.components(separatedBy: "\r\n")
        guard let requestLine = lines.first else { return nil }
        let parts = requestLine.split(separator: " ", maxSplits: 2).map(String.init)
        guard parts.count >= 2 else { return nil }
        let version = parts.count >= 3 ? parts[2] : "HTTP/1.0"
        var headers: [String: String] = [:]
        for line in lines.dropFirst() {
            guard let colon = line.firstIndex(of: ":") else { continue }
            let key = line[..<colon].trimmingCharacters(in: .whitespaces).lowercased()
            let val = line[line.index(after: colon)...].trimmingCharacters(in: .whitespaces)
            headers[key] = val
        }
        return RequestHead(
            method: parts[0].uppercased(),
            targetPath: parts[1],
            httpVersion: version,
            headers: headers
        )
    }

    private func processHTTPRequest(_ head: RequestHead, on connection: NWConnection) async -> Bool {
        let method = head.method
        guard method == "GET" || method == "HEAD" else {
            await sendErrorAndClose(status: 405, reason: "Method Not Allowed", on: connection)
            return false
        }
        guard let components = URLComponents(string: "http://127.0.0.1\(head.targetPath)"),
              components.path == "/media"
        else {
            await sendErrorAndClose(status: 404, reason: "Not Found", on: connection)
            return false
        }
        let givenToken = components.queryItems?.first(where: { $0.name == "t" })?.value ?? ""
        guard ProxyGuard.constantTimeEqual(givenToken, token) else {
            await sendErrorAndClose(status: 403, reason: "Forbidden", body: Data("forbidden".utf8), on: connection)
            return false
        }
        guard let upstreamRaw = components.queryItems?.first(where: { $0.name == "u" })?.value,
              let upstreamURL = URL(string: upstreamRaw)
        else {
            await sendErrorAndClose(status: 400, reason: "Bad Request", on: connection)
            return false
        }
        do {
            try ProxyGuard.validateTarget(upstreamURL, allowPrivate: options.allowPrivate)
        } catch {
            await sendErrorAndClose(status: 403, reason: "Forbidden", body: Data("blocked target".utf8), on: connection)
            return false
        }

        let rangeHeader = head.headers["range"]
        let keepAlive = head.wantsKeepAlive

        // 1. Serve from cache first (rebinds HLS playlists if port/token changed).
        if let cached = await store.lookup(rawURL: upstreamRaw, markWatched: true) {
            return await serveCached(
                cached,
                method: method,
                rangeHeader: rangeHeader,
                keepAlive: keepAlive,
                on: connection
            )
        }

        let syncHeaders = lookupHeadersSync(for: upstreamRaw)
        let upstreamHeaders = syncHeaders.isEmpty ? await store.headers(for: upstreamRaw) : syncHeaders

        // 2. Partial/HEAD requests bypass full-object cache single-flight and stream directly.
        if method == "HEAD" || rangeHeader != nil {
            return await streamFromUpstream(
                rawURL: upstreamRaw,
                upstreamURL: upstreamURL,
                upstreamHeaders: upstreamHeaders,
                method: method,
                rangeHeader: rangeHeader,
                keepAlive: keepAlive,
                cacheCompletion: nil,
                on: connection
            )
        }

        // 3. Full GET coalesces concurrent misses via leader/follower single-flight:
        //    leader streams bytes immediately while populating cache; follower waits for cache.
        let key = DiskCacheStore.key(for: upstreamRaw)
        switch claimInflight(for: key) {
        case let .leader(completion):
            return await streamFromUpstream(
                rawURL: upstreamRaw,
                upstreamURL: upstreamURL,
                upstreamHeaders: upstreamHeaders,
                method: method,
                rangeHeader: nil,
                keepAlive: keepAlive,
                cacheCompletion: completion,
                on: connection
            )
        case let .follower(existingTask):
            if let cached = await existingTask.value {
                await store.markWatched(rawURL: upstreamRaw)
                return await serveCached(
                    cached,
                    method: method,
                    rangeHeader: nil,
                    keepAlive: keepAlive,
                    on: connection
                )
            }
            if stateLock.withLock({ isStopped }) {
                return false
            }
            // Leader failed or object exceeded cache limit; stream directly.
            return await streamFromUpstream(
                rawURL: upstreamRaw,
                upstreamURL: upstreamURL,
                upstreamHeaders: upstreamHeaders,
                method: method,
                rangeHeader: nil,
                keepAlive: keepAlive,
                cacheCompletion: nil,
                on: connection
            )
        }
    }

    private func claimInflight(for key: String) -> InflightClaim {
        stateLock.withLock {
            if let existing = inflight[key] {
                return .follower(existing)
            }
            let completion = StreamCompletion()
            let task = Task<CachedDiskObject?, Never> {
                await completion.wait()
            }
            inflight[key] = task
            return .leader(completion)
        }
    }

    private func releaseInflight(key: String, completion: StreamCompletion, stored: CachedDiskObject?) {
        _ = stateLock.withLock {
            inflight.removeValue(forKey: key)
        }
        completion.finish(stored)
    }

    private func serveCached(
        _ cached: CachedDiskObject,
        method: String,
        rangeHeader: String?,
        keepAlive: Bool,
        on connection: NWConnection
    ) async -> Bool {
        let total = cached.metadata.storedBytes
        var responseHeaders: [String: String] = [
            "Content-Type": cached.metadata.contentType,
            "Accept-Ranges": "bytes",
            "X-Luvia-Cache": "HIT",
        ]

        if cached.metadata.isPlaylist, let full = await store.readSlice(key: cached.key, start: 0, length: total) {
            let text = String(decoding: full, as: UTF8.self)
            let rebound: String
            if let base = baseURL {
                rebound = HLSRewriter.rebindPlaylist(text) { upstream in
                    self.makeProxyURL(base: base, upstream: upstream)
                }
            } else {
                rebound = text
            }
            let body = Data(rebound.utf8)
            responseHeaders["Content-Type"] = HLSRewriter.playlistContentType
            responseHeaders["Content-Length"] = String(body.count)
            return await sendBufferedResponse(
                status: 200,
                reason: "OK",
                headers: responseHeaders,
                body: method == "HEAD" ? Data() : body,
                keepAlive: keepAlive,
                on: connection
            )
        }

        if let rangeHeader, let parsed = Self.parseRangeHeader(rangeHeader, totalLength: total) {
            guard parsed.start < total else {
                responseHeaders["Content-Range"] = "bytes */\(total)"
                await sendErrorAndClose(status: 416, reason: "Range Not Satisfiable", headers: responseHeaders, on: connection)
                return false
            }
            let length = parsed.end - parsed.start + 1
            guard let slice = await store.readSlice(key: cached.key, start: parsed.start, length: length) else {
                await sendErrorAndClose(status: 500, reason: "Internal Server Error", on: connection)
                return false
            }
            responseHeaders["Content-Range"] = "bytes \(parsed.start)-\(parsed.end)/\(total)"
            responseHeaders["Content-Length"] = String(slice.count)
            return await sendBufferedResponse(
                status: 206,
                reason: "Partial Content",
                headers: responseHeaders,
                body: method == "HEAD" ? Data() : slice,
                keepAlive: keepAlive,
                on: connection
            )
        }

        guard let full = await store.readSlice(key: cached.key, start: 0, length: total) else {
            await sendErrorAndClose(status: 500, reason: "Internal Server Error", on: connection)
            return false
        }
        responseHeaders["Content-Length"] = String(full.count)
        return await sendBufferedResponse(
            status: 200,
            reason: "OK",
            headers: responseHeaders,
            body: method == "HEAD" ? Data() : full,
            keepAlive: keepAlive,
            on: connection
        )
    }

    private func streamFromUpstream(
        rawURL: String,
        upstreamURL: URL,
        upstreamHeaders: [String: String],
        method: String,
        rangeHeader: String?,
        keepAlive: Bool,
        cacheCompletion: StreamCompletion?,
        on connection: NWConnection
    ) async -> Bool {
        let key = DiskCacheStore.key(for: rawURL)
        var storedObject: CachedDiskObject?
        defer {
            if let cacheCompletion {
                releaseInflight(key: key, completion: cacheCompletion, stored: storedObject)
            }
        }

        var request = URLRequest(url: upstreamURL)
        request.httpMethod = method
        for (name, value) in upstreamHeaders {
            request.setValue(value, forHTTPHeaderField: name)
        }
        if let rangeHeader {
            request.setValue(rangeHeader, forHTTPHeaderField: "Range")
        }
        if request.value(forHTTPHeaderField: "User-Agent") == nil {
            request.setValue(Self.defaultUserAgent, forHTTPHeaderField: "User-Agent")
        }

        let seq = await store.beginTransfer()
        var pendingTransferBytes: Int64 = 0

        do {
            let (http, bodyStream) = try await relay.fetch(request)
            let rawContentType = http.value(forHTTPHeaderField: "Content-Type") ?? "application/octet-stream"
            let reason = HTTPURLResponse.localizedString(forStatusCode: http.statusCode)
            let hasContentEncoding: Bool = {
                guard let enc = http.value(forHTTPHeaderField: "Content-Encoding")?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(),
                      !enc.isEmpty, enc != "identity"
                else {
                    return false
                }
                return true
            }()

            if method == "HEAD" {
                var headers: [String: String] = [
                    "Content-Type": rawContentType,
                    "Accept-Ranges": http.value(forHTTPHeaderField: "Accept-Ranges") ?? "bytes",
                    "X-Luvia-Cache": "BYPASS",
                ]
                if let cr = http.value(forHTTPHeaderField: "Content-Range") {
                    headers["Content-Range"] = cr
                }
                if !hasContentEncoding, http.expectedContentLength >= 0 {
                    headers["Content-Length"] = String(http.expectedContentLength)
                }
                return await sendBufferedResponse(
                    status: http.statusCode,
                    reason: reason,
                    headers: headers,
                    body: Data(),
                    keepAlive: keepAlive && headers["Content-Length"] != nil,
                    on: connection
                )
            }

            var iterator = bodyStream.makeAsyncIterator()
            var prefix = Data()
            while prefix.count < Self.sniffPrefixBytes, let chunk = try await iterator.next() {
                prefix.append(chunk)
                pendingTransferBytes += Int64(chunk.count)
                if pendingTransferBytes >= Self.transferReportBatchBytes {
                    await store.recordTransferBytes(pendingTransferBytes, seq: seq)
                    pendingTransferBytes = 0
                }
            }

            let isOK = http.statusCode == 200
            let cacheable = cacheCompletion != nil && isOK && rangeHeader == nil
            let isPlaylist = HLSRewriter.hasPlaylistTag(prefix)
                || rawContentType.lowercased().contains("mpegurl")

            if isPlaylist, isOK, let base = baseURL {
                var manifestData = prefix
                while let chunk = try await iterator.next() {
                    manifestData.append(chunk)
                    pendingTransferBytes += Int64(chunk.count)
                    if pendingTransferBytes >= Self.transferReportBatchBytes {
                        await store.recordTransferBytes(pendingTransferBytes, seq: seq)
                        pendingTransferBytes = 0
                    }
                }
                if pendingTransferBytes > 0 {
                    await store.recordTransferBytes(pendingTransferBytes, seq: seq)
                    pendingTransferBytes = 0
                }

                let bodyText = String(decoding: manifestData, as: UTF8.self)
                let finalURL = http.url ?? upstreamURL
                var inheritedRefs: [String] = []
                let rewritten = HLSRewriter.rewritePlaylist(body: bodyText, baseURL: finalURL) { absolute in
                    inheritedRefs.append(absolute)
                    return self.makeProxyURL(base: base, upstream: absolute)
                }
                if !upstreamHeaders.isEmpty {
                    for ref in inheritedRefs {
                        recordHeadersSync(upstreamHeaders, for: ref, overwrite: false)
                        await store.inheritHeaders(upstreamHeaders, for: ref)
                    }
                }
                let rewrittenData = Data(rewritten.utf8)
                if cacheable {
                    storedObject = await store.store(
                        rawURL: rawURL,
                        data: rewrittenData,
                        contentType: HLSRewriter.playlistContentType,
                        statusCode: 200,
                        totalLength: Int64(rewrittenData.count),
                        isPlaylist: true,
                        isComplete: true,
                        watched: true
                    )
                }
                let headers: [String: String] = [
                    "Content-Type": HLSRewriter.playlistContentType,
                    "Accept-Ranges": "bytes",
                    "Content-Length": String(rewrittenData.count),
                    "X-Luvia-Cache": cacheable ? "MISS" : "BYPASS",
                ]
                return await sendBufferedResponse(
                    status: 200,
                    reason: "OK",
                    headers: headers,
                    body: rewrittenData,
                    keepAlive: keepAlive,
                    on: connection
                )
            }

            // Stream non-playlist bytes straight through while buffering a bounded copy for cache.
            let expectedLength = hasContentEncoding ? -1 : http.expectedContentLength
            let framing: ResponseFraming = expectedLength >= 0
                ? .contentLength(expectedLength)
                : (keepAlive ? .chunked : .close)

            var responseHeaders: [String: String] = [
                "Content-Type": rawContentType,
                "Accept-Ranges": http.value(forHTTPHeaderField: "Accept-Ranges") ?? "bytes",
                "X-Luvia-Cache": cacheable ? "MISS" : "BYPASS",
            ]
            if let cr = http.value(forHTTPHeaderField: "Content-Range") {
                responseHeaders["Content-Range"] = cr
            }
            switch framing {
            case let .contentLength(len):
                responseHeaders["Content-Length"] = String(len)
                responseHeaders["Connection"] = keepAlive ? "keep-alive" : "close"
            case .chunked:
                responseHeaders["Transfer-Encoding"] = "chunked"
                responseHeaders["Connection"] = "keep-alive"
            case .close:
                responseHeaders["Connection"] = "close"
            }

            let headData = Self.encodeResponseHead(status: http.statusCode, reason: reason, headers: responseHeaders)
            try await sendRaw(headData, on: connection)

            let isChunked = framing == .chunked
            let cacheLimit = Int(maxCacheObjectBytes)
            var collected: Data? = (cacheable && prefix.count <= cacheLimit) ? Data() : nil
            if collected != nil {
                let hint = expectedLength > 0 ? Int(min(expectedLength, Int64(cacheLimit))) : min(cacheLimit, 256 * 1024)
                collected?.reserveCapacity(hint)
            }

            if !prefix.isEmpty {
                try await sendRaw(isChunked ? Self.encodeChunk(prefix) : prefix, on: connection)
                Self.collect(prefix, into: &collected, limit: cacheLimit)
            }

            while let chunk = try await iterator.next() {
                if !chunk.isEmpty {
                    pendingTransferBytes += Int64(chunk.count)
                    if pendingTransferBytes >= Self.transferReportBatchBytes {
                        await store.recordTransferBytes(pendingTransferBytes, seq: seq)
                        pendingTransferBytes = 0
                    }
                    try await sendRaw(isChunked ? Self.encodeChunk(chunk) : chunk, on: connection)
                    Self.collect(chunk, into: &collected, limit: cacheLimit)
                }
            }

            if pendingTransferBytes > 0 {
                await store.recordTransferBytes(pendingTransferBytes, seq: seq)
            }
            if isChunked {
                try await sendRaw(Self.chunkTerminator, on: connection)
            }
            if cacheable, let collected, !collected.isEmpty {
                storedObject = await store.store(
                    rawURL: rawURL,
                    data: collected,
                    contentType: rawContentType,
                    statusCode: 200,
                    totalLength: Int64(collected.count),
                    isPlaylist: false,
                    isComplete: true,
                    watched: true
                )
            }
            return keepAlive && framing != .close
        } catch {
            if pendingTransferBytes > 0 {
                await store.recordTransferBytes(pendingTransferBytes, seq: seq)
            }
            return false
        }
    }

    private func fetchAndStoreSingleFlight(
        rawURL: String,
        upstreamURL: URL,
        upstreamHeaders: [String: String],
        watched: Bool,
        publishProgress: Bool
    ) async -> CachedDiskObject? {
        let key = DiskCacheStore.key(for: rawURL)
        switch claimInflight(for: key) {
        case let .follower(existingTask):
            let result = await existingTask.value
            if watched, result != nil {
                await store.markWatched(rawURL: rawURL)
            }
            return result
        case let .leader(completion):
            var stored: CachedDiskObject?
            defer {
                releaseInflight(key: key, completion: completion, stored: stored)
            }
            let seq = publishProgress ? await store.beginTransfer() : 0
            do {
                var request = URLRequest(url: upstreamURL)
                request.httpMethod = "GET"
                for (name, value) in upstreamHeaders {
                    request.setValue(value, forHTTPHeaderField: name)
                }
                if request.value(forHTTPHeaderField: "User-Agent") == nil {
                    request.setValue(Self.defaultUserAgent, forHTTPHeaderField: "User-Agent")
                }

                let (data, response) = try await session.data(for: request)
                guard let http = response as? HTTPURLResponse,
                      (200...299).contains(http.statusCode)
                else {
                    return nil
                }
                if publishProgress {
                    await store.recordTransferBytes(Int64(data.count), seq: seq)
                }

                let rawContentType = http.value(forHTTPHeaderField: "Content-Type") ?? "application/octet-stream"
                let isPlaylist = HLSRewriter.hasPlaylistTag(data)
                    || rawContentType.lowercased().contains("mpegurl")

                if isPlaylist, let base = baseURL {
                    let bodyText = String(decoding: data, as: UTF8.self)
                    let finalURL = http.url ?? upstreamURL
                    var inheritedRefs: [String] = []
                    let rewritten = HLSRewriter.rewritePlaylist(body: bodyText, baseURL: finalURL) { absolute in
                        inheritedRefs.append(absolute)
                        return self.makeProxyURL(base: base, upstream: absolute)
                    }
                    if !upstreamHeaders.isEmpty {
                        for ref in inheritedRefs {
                            recordHeadersSync(upstreamHeaders, for: ref, overwrite: false)
                            await store.inheritHeaders(upstreamHeaders, for: ref)
                        }
                    }
                    let rewrittenData = Data(rewritten.utf8)
                    stored = await store.store(
                        rawURL: rawURL,
                        data: rewrittenData,
                        contentType: HLSRewriter.playlistContentType,
                        statusCode: 200,
                        totalLength: Int64(rewrittenData.count),
                        isPlaylist: true,
                        isComplete: true,
                        watched: watched
                    )
                    return stored
                }

                stored = await store.store(
                    rawURL: rawURL,
                    data: data,
                    contentType: rawContentType,
                    statusCode: 200,
                    totalLength: Int64(data.count),
                    isPlaylist: false,
                    isComplete: true,
                    watched: watched
                )
                return stored
            } catch {
                return nil
            }
        }
    }

    private func prefetchPlaylist(rawURL: String, hopsRemaining: Int) async {
        guard !Task.isCancelled, await store.hasPrefetchRoom() else { return }
        guard let parsed = URL(string: rawURL) else { return }
        let inheritedHeaders = await store.headers(for: rawURL)

        let object: CachedDiskObject?
        if let cached = await store.lookup(rawURL: rawURL, markWatched: false) {
            object = cached
        } else {
            object = await fetchAndStoreSingleFlight(
                rawURL: rawURL,
                upstreamURL: parsed,
                upstreamHeaders: inheritedHeaders,
                watched: false,
                publishProgress: false
            )
        }
        guard let object, object.metadata.isPlaylist, hopsRemaining > 0 else { return }
        guard let bodyData = await store.readSlice(key: object.key, start: 0, length: object.metadata.storedBytes) else {
            return
        }
        let refs = HLSRewriter.playlistRefs(String(decoding: bodyData, as: UTF8.self))
        let base = baseURL
        for ref in refs.prefix(Self.prefetchSegments) {
            guard !Task.isCancelled, await store.hasPrefetchRoom() else { return }
            guard let target = HLSRewriter.resolveRef(base: parsed, ref: ref, proxyBaseURL: base),
                  (try? ProxyGuard.validateTarget(target, allowPrivate: options.allowPrivate)) != nil
            else { continue }
            let targetRaw = target.absoluteString
            if !inheritedHeaders.isEmpty {
                await store.inheritHeaders(inheritedHeaders, for: targetRaw)
            }
            if await store.lookup(rawURL: targetRaw, markWatched: false) != nil {
                continue
            }
            if let fetched = await fetchAndStoreSingleFlight(
                rawURL: targetRaw,
                upstreamURL: target,
                upstreamHeaders: inheritedHeaders,
                watched: false,
                publishProgress: false
            ), fetched.metadata.isPlaylist {
                await prefetchPlaylist(rawURL: targetRaw, hopsRemaining: hopsRemaining - 1)
            }
        }
    }

    // MARK: - Wire Helpers

    private static let chunkTerminator = Data("0\r\n\r\n".utf8)

    private static func collect(_ chunk: Data, into buffer: inout Data?, limit: Int) {
        guard var current = buffer else { return }
        if current.count + chunk.count > limit {
            buffer = nil
            return
        }
        current.append(chunk)
        buffer = current
    }

    private static func encodeChunk(_ data: Data) -> Data {
        var out = Data("\(String(data.count, radix: 16))\r\n".utf8)
        out.append(data)
        out.append(contentsOf: [0x0D, 0x0A])
        return out
    }

    private static func encodeResponseHead(status: Int, reason: String, headers: [String: String]) -> Data {
        var head = "HTTP/1.1 \(status) \(reason)\r\n"
        for (name, value) in headers.sorted(by: { $0.key < $1.key }) {
            head += "\(name): \(value)\r\n"
        }
        head += "\r\n"
        return Data(head.utf8)
    }

    private func sendBufferedResponse(
        status: Int,
        reason: String,
        headers: [String: String],
        body: Data,
        keepAlive: Bool,
        on connection: NWConnection
    ) async -> Bool {
        var finalHeaders = headers
        if finalHeaders["Content-Length"] == nil {
            finalHeaders["Content-Length"] = String(body.count)
        }
        finalHeaders["Connection"] = keepAlive ? "keep-alive" : "close"

        var payload = Self.encodeResponseHead(status: status, reason: reason, headers: finalHeaders)
        payload.append(body)
        do {
            try await sendRaw(payload, on: connection)
            return keepAlive
        } catch {
            return false
        }
    }

    private func sendErrorAndClose(
        status: Int,
        reason: String,
        headers: [String: String] = [:],
        body: Data = Data(),
        on connection: NWConnection
    ) async {
        _ = await sendBufferedResponse(
            status: status,
            reason: reason,
            headers: headers,
            body: body,
            keepAlive: false,
            on: connection
        )
        connection.cancel()
    }

    private func sendRaw(_ data: Data, on connection: NWConnection) async throws {
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            connection.send(content: data, completion: .contentProcessed { error in
                if let error {
                    continuation.resume(throwing: error)
                } else {
                    continuation.resume()
                }
            })
        }
    }

    public static func parseRangeHeader(_ header: String, totalLength: Int64) -> (start: Int64, end: Int64)? {
        guard totalLength > 0 else { return nil }
        let trimmed = header.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard trimmed.hasPrefix("bytes=") else { return nil }
        let spec = String(trimmed.dropFirst("bytes=".count))
        guard !spec.contains(",") else { return nil }
        let bounds = spec.split(separator: "-", maxSplits: 1, omittingEmptySubsequences: false).map(String.init)
        guard bounds.count == 2 else { return nil }

        let startStr = bounds[0].trimmingCharacters(in: .whitespaces)
        let endStr = bounds[1].trimmingCharacters(in: .whitespaces)

        if startStr.isEmpty {
            guard let suffix = Int64(endStr), suffix > 0 else { return nil }
            let start = max(0, totalLength - suffix)
            return (start, totalLength - 1)
        }
        guard let start = Int64(startStr), start >= 0 else { return nil }
        if endStr.isEmpty {
            return (start, totalLength - 1)
        }
        guard let end = Int64(endStr), end >= start else { return nil }
        return (start, min(end, totalLength - 1))
    }
}
