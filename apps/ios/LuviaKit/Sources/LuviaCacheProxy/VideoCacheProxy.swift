import Foundation
import Network

public struct VideoCacheProxyOptions: Sendable {
    public var maxBytes: Int64
    public var allowPrivate: Bool
    public var requestTimeout: TimeInterval

    public init(
        maxBytes: Int64 = DiskCacheStore.defaultMaxBytes,
        allowPrivate: Bool = false,
        requestTimeout: TimeInterval = 30
    ) {
        self.maxBytes = maxBytes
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
        do {
            try ProxyGuard.validateTarget(request.url, allowPrivate: allowPrivate)
            completionHandler(request)
        } catch {
            completionHandler(nil)
        }
    }
}

/// Loopback HTTP/1.1 caching proxy built on `Network.framework` `NWListener`.
/// Binds exclusively to `127.0.0.1:0`, enforces a per-session random token and SSRF
/// filtering, rewrites HLS playlists to preserve `playbackHeaders`, supports HTTP `Range`
/// slicing, and warms up the first 3 segments of the next HLS episode.
public final class VideoCacheProxy: @unchecked Sendable {
    private static let defaultUserAgent = "Luvia/1.0 (+videocache)"
    private static let prefetchSegments = 3
    private static let prefetchHops = 2
    private static let maxRequestBytes = 64 * 1024

    public let store: DiskCacheStore
    private let options: VideoCacheProxyOptions
    private let token: String
    private let session: URLSession
    private let queue = DispatchQueue(label: "app.luvia.videocache.proxy")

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
        self.store = DiskCacheStore(directory: directory, maxBytes: options.maxBytes)
        self.token = ProxyGuard.generateToken()

        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForRequest = options.requestTimeout
        config.timeoutIntervalForResource = max(options.requestTimeout * 4, 120)
        config.requestCachePolicy = .reloadIgnoringLocalCacheData
        config.urlCache = nil
        let delegate = RedirectGuardDelegate(allowPrivate: options.allowPrivate)
        self.session = URLSession(configuration: config, delegate: delegate, delegateQueue: nil)
    }

    public var baseURL: String? {
        stateLock.lock()
        defer { stateLock.unlock() }
        return currentBaseURL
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
                    self?.handleConnection(connection)
                }

                stateLock.withLock {
                    self.listener = newListener
                    self.isStopped = false
                }

                newListener.start(queue: queue)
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
        stateLock.lock()
        isStopped = true
        let activeListener = listener
        listener = nil
        currentBaseURL = nil
        let tasks = prefetchTasks
        prefetchTasks.removeAll()
        let running = Array(inflight.values)
        inflight.removeAll()
        stateLock.unlock()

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
        stateLock.lock()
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
        stateLock.unlock()
    }

    private func lookupHeadersSync(for rawURL: String) -> [String: String] {
        let key = DiskCacheStore.key(for: rawURL)
        stateLock.lock()
        defer { stateLock.unlock() }
        return headerBook[key] ?? [:]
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
        stateLock.lock()
        prefetchTasks.append(task)
        if prefetchTasks.count > 16 {
            prefetchTasks.removeFirst(prefetchTasks.count - 16)
        }
        stateLock.unlock()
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

    // MARK: - Connection & HTTP Handling

    private func makeProxyURL(base: String, upstream: String) -> String {
        var components = URLComponents(string: "\(base)/media")!
        components.queryItems = [
            URLQueryItem(name: "t", value: token),
            URLQueryItem(name: "u", value: upstream),
        ]
        return components.url?.absoluteString ?? upstream
    }

    private func handleConnection(_ connection: NWConnection) {
        connection.start(queue: queue)
        receiveRequestHeader(on: connection, buffer: Data())
    }

    private func receiveRequestHeader(on connection: NWConnection, buffer: Data) {
        connection.receive(minimumIncompleteLength: 1, maximumLength: 16 * 1024) { [weak self] data, _, isComplete, error in
            guard let self else {
                connection.cancel()
                return
            }
            if error != nil {
                connection.cancel()
                return
            }
            var accumulated = buffer
            if let data {
                accumulated.append(data)
            }
            if let separatorRange = accumulated.range(of: Data("\r\n\r\n".utf8)) {
                let headerData = accumulated[..<separatorRange.lowerBound]
                let headerText = String(decoding: headerData, as: UTF8.self)
                Task {
                    await self.processHTTPRequest(headerText: headerText, on: connection)
                }
                return
            }
            if isComplete || accumulated.count > Self.maxRequestBytes {
                self.sendResponse(status: 400, reason: "Bad Request", headers: [:], body: Data(), on: connection)
                return
            }
            self.receiveRequestHeader(on: connection, buffer: accumulated)
        }
    }

    private func processHTTPRequest(headerText: String, on connection: NWConnection) async {
        let lines = headerText.components(separatedBy: "\r\n")
        guard let requestLine = lines.first else {
            sendResponse(status: 400, reason: "Bad Request", headers: [:], body: Data(), on: connection)
            return
        }
        let parts = requestLine.split(separator: " ", maxSplits: 2).map(String.init)
        guard parts.count >= 2 else {
            sendResponse(status: 400, reason: "Bad Request", headers: [:], body: Data(), on: connection)
            return
        }
        let method = parts[0].uppercased()
        let targetPath = parts[1]
        guard method == "GET" || method == "HEAD" else {
            sendResponse(status: 405, reason: "Method Not Allowed", headers: [:], body: Data(), on: connection)
            return
        }
        var requestHeaders: [String: String] = [:]
        for line in lines.dropFirst() {
            guard let colon = line.firstIndex(of: ":") else { continue }
            let key = line[..<colon].trimmingCharacters(in: .whitespaces).lowercased()
            let val = line[line.index(after: colon)...].trimmingCharacters(in: .whitespaces)
            requestHeaders[key] = val
        }

        guard let components = URLComponents(string: "http://127.0.0.1\(targetPath)"),
              components.path == "/media"
        else {
            sendResponse(status: 404, reason: "Not Found", headers: [:], body: Data(), on: connection)
            return
        }
        let givenToken = components.queryItems?.first(where: { $0.name == "t" })?.value ?? ""
        guard ProxyGuard.constantTimeEqual(givenToken, token) else {
            sendResponse(status: 403, reason: "Forbidden", headers: [:], body: Data("forbidden".utf8), on: connection)
            return
        }
        guard let upstreamRaw = components.queryItems?.first(where: { $0.name == "u" })?.value,
              let upstreamURL = URL(string: upstreamRaw)
        else {
            sendResponse(status: 400, reason: "Bad Request", headers: [:], body: Data(), on: connection)
            return
        }
        do {
            try ProxyGuard.validateTarget(upstreamURL, allowPrivate: options.allowPrivate)
        } catch {
            sendResponse(status: 403, reason: "Forbidden", headers: [:], body: Data("blocked target".utf8), on: connection)
            return
        }

        let rangeHeader = requestHeaders["range"]

        // Check existing cache first (rebind HLS playlists if the port or token changed).
        if let cached = await store.lookup(rawURL: upstreamRaw, markWatched: true) {
            await serveCached(
                cached,
                method: method,
                rangeHeader: rangeHeader,
                on: connection
            )
            return
        }

        // If the client sent a Range request for a non-playlist object, pass through
        // directly when large or fetch & cache prefix for reuse.
        let syncHeaders = lookupHeadersSync(for: upstreamRaw)
        let upstreamHeaders = syncHeaders.isEmpty ? await store.headers(for: upstreamRaw) : syncHeaders
        if let fetched = await fetchAndStoreSingleFlight(
            rawURL: upstreamRaw,
            upstreamURL: upstreamURL,
            upstreamHeaders: upstreamHeaders,
            watched: true,
            publishProgress: true
        ) {
            await serveCached(
                fetched,
                method: method,
                rangeHeader: rangeHeader,
                on: connection
            )
            return
        }

        // Fallback: direct passthrough (e.g., object exceeded disk budget or non-cacheable stream).
        await passthrough(
            upstreamURL: upstreamURL,
            upstreamHeaders: upstreamHeaders,
            method: method,
            rangeHeader: rangeHeader,
            on: connection
        )
    }

    private func serveCached(
        _ cached: CachedDiskObject,
        method: String,
        rangeHeader: String?,
        on connection: NWConnection
    ) async {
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
            sendResponse(
                status: 200,
                reason: "OK",
                headers: responseHeaders,
                body: method == "HEAD" ? Data() : body,
                on: connection
            )
            return
        }

        if let rangeHeader, let parsed = Self.parseRangeHeader(rangeHeader, totalLength: total) {
            guard parsed.start < total else {
                responseHeaders["Content-Range"] = "bytes */\(total)"
                sendResponse(status: 416, reason: "Range Not Satisfiable", headers: responseHeaders, body: Data(), on: connection)
                return
            }
            let length = parsed.end - parsed.start + 1
            guard let slice = await store.readSlice(key: cached.key, start: parsed.start, length: length) else {
                sendResponse(status: 500, reason: "Internal Server Error", headers: [:], body: Data(), on: connection)
                return
            }
            responseHeaders["Content-Range"] = "bytes \(parsed.start)-\(parsed.end)/\(total)"
            responseHeaders["Content-Length"] = String(slice.count)
            sendResponse(
                status: 206,
                reason: "Partial Content",
                headers: responseHeaders,
                body: method == "HEAD" ? Data() : slice,
                on: connection
            )
            return
        }

        guard let full = await store.readSlice(key: cached.key, start: 0, length: total) else {
            sendResponse(status: 500, reason: "Internal Server Error", headers: [:], body: Data(), on: connection)
            return
        }
        responseHeaders["Content-Length"] = String(full.count)
        sendResponse(
            status: 200,
            reason: "OK",
            headers: responseHeaders,
            body: method == "HEAD" ? Data() : full,
            on: connection
        )
    }

    private func fetchAndStoreSingleFlight(
        rawURL: String,
        upstreamURL: URL,
        upstreamHeaders: [String: String],
        watched: Bool,
        publishProgress: Bool
    ) async -> CachedDiskObject? {
        let key = DiskCacheStore.key(for: rawURL)
        let existingTask: Task<CachedDiskObject?, Never>? = stateLock.withLock {
            inflight[key]
        }

        if let existingTask {
            let result = await existingTask.value
            if watched, result != nil {
                await store.markWatched(rawURL: rawURL)
            }
            return result
        }

        let task = Task<CachedDiskObject?, Never> { [weak self] in
            guard let self else { return nil }
            let seq = publishProgress ? await self.store.beginTransfer() : 0
            do {
                var request = URLRequest(url: upstreamURL)
                request.httpMethod = "GET"
                for (name, value) in upstreamHeaders {
                    request.setValue(value, forHTTPHeaderField: name)
                }
                if request.value(forHTTPHeaderField: "User-Agent") == nil {
                    request.setValue(Self.defaultUserAgent, forHTTPHeaderField: "User-Agent")
                }

                let (data, response) = try await self.session.data(for: request)
                guard let http = response as? HTTPURLResponse,
                      (200...299).contains(http.statusCode)
                else {
                    return nil
                }
                if publishProgress {
                    await self.store.recordTransferBytes(Int64(data.count), seq: seq)
                }

                let rawContentType = http.value(forHTTPHeaderField: "Content-Type") ?? "application/octet-stream"
                let isPlaylist = HLSRewriter.hasPlaylistTag(data)
                    || rawContentType.lowercased().contains("mpegurl")

                if isPlaylist, let base = self.baseURL {
                    let bodyText = String(decoding: data, as: UTF8.self)
                    let finalURL = http.url ?? upstreamURL
                    var inheritedRefs: [String] = []
                    let rewritten = HLSRewriter.rewritePlaylist(body: bodyText, baseURL: finalURL) { absolute in
                        inheritedRefs.append(absolute)
                        return self.makeProxyURL(base: base, upstream: absolute)
                    }
                    if !upstreamHeaders.isEmpty {
                        for ref in inheritedRefs {
                            self.recordHeadersSync(upstreamHeaders, for: ref, overwrite: false)
                            await self.store.inheritHeaders(upstreamHeaders, for: ref)
                        }
                    }
                    let rewrittenData = Data(rewritten.utf8)
                    return await self.store.store(
                        rawURL: rawURL,
                        data: rewrittenData,
                        contentType: HLSRewriter.playlistContentType,
                        statusCode: 200,
                        totalLength: Int64(rewrittenData.count),
                        isPlaylist: true,
                        isComplete: true,
                        watched: watched
                    )
                }

                return await self.store.store(
                    rawURL: rawURL,
                    data: data,
                    contentType: rawContentType,
                    statusCode: 200,
                    totalLength: Int64(data.count),
                    isPlaylist: false,
                    isComplete: true,
                    watched: watched
                )
            } catch {
                return nil
            }
        }

        stateLock.withLock {
            inflight[key] = task
        }

        let result = await task.value

        _ = stateLock.withLock {
            inflight.removeValue(forKey: key)
        }

        return result
    }

    private func passthrough(
        upstreamURL: URL,
        upstreamHeaders: [String: String],
        method: String,
        rangeHeader: String?,
        on connection: NWConnection
    ) async {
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
        do {
            let (data, response) = try await session.data(for: request)
            guard let http = response as? HTTPURLResponse else {
                sendResponse(status: 502, reason: "Bad Gateway", headers: [:], body: Data(), on: connection)
                return
            }
            var headers: [String: String] = [
                "Content-Type": http.value(forHTTPHeaderField: "Content-Type") ?? "application/octet-stream",
                "Accept-Ranges": http.value(forHTTPHeaderField: "Accept-Ranges") ?? "bytes",
                "Content-Length": String(data.count),
                "X-Luvia-Cache": "BYPASS",
            ]
            if let cr = http.value(forHTTPHeaderField: "Content-Range") {
                headers["Content-Range"] = cr
            }
            let reason = HTTPURLResponse.localizedString(forStatusCode: http.statusCode)
            sendResponse(
                status: http.statusCode,
                reason: reason,
                headers: headers,
                body: method == "HEAD" ? Data() : data,
                on: connection
            )
        } catch {
            sendResponse(status: 502, reason: "Bad Gateway", headers: [:], body: Data(), on: connection)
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

    private func sendResponse(
        status: Int,
        reason: String,
        headers: [String: String],
        body: Data,
        on connection: NWConnection
    ) {
        var finalHeaders = headers
        if finalHeaders["Content-Length"] == nil {
            finalHeaders["Content-Length"] = String(body.count)
        }
        finalHeaders["Connection"] = "close"

        var head = "HTTP/1.1 \(status) \(reason)\r\n"
        for (name, value) in finalHeaders.sorted(by: { $0.key < $1.key }) {
            head += "\(name): \(value)\r\n"
        }
        head += "\r\n"

        var payload = Data(head.utf8)
        payload.append(body)
        connection.send(content: payload, completion: .contentProcessed { _ in
            connection.cancel()
        })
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
