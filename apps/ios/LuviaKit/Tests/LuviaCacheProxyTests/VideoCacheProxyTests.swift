import Foundation
import Network
import Testing
@testable import LuviaCacheProxy

@Suite("LuviaCacheProxy Guard, HLS Rewrite, LRU & Loopback Integration")
struct VideoCacheProxyTests {
    @Test("ProxyGuard validates tokens in constant time and blocks private/loopback targets")
    func guardRules() {
        let token = ProxyGuard.generateToken()
        #expect(token.count == 32)
        #expect(ProxyGuard.constantTimeEqual(token, token))
        #expect(!ProxyGuard.constantTimeEqual(token, String(repeating: "0", count: 32)))
        #expect(!ProxyGuard.constantTimeEqual("", ""))

        let blocked = [
            "http://localhost/video.m3u8",
            "http://sub.localhost:8080/a.ts",
            "http://127.0.0.1/a.ts",
            "http://10.0.0.5/a.ts",
            "http://172.16.0.1/a.ts",
            "http://192.168.1.2/a.ts",
            "http://169.254.169.254/latest/meta-data",
            "http://0.0.0.0/a.ts",
            "http://[::1]/a.ts",
            "http://[fe80::1]/a.ts",
            "http://[fc00::1]/a.ts",
            "http://[::ffff:127.0.0.1]/a.ts",
            "file:///etc/passwd",
        ]
        for raw in blocked {
            #expect(throws: ProxyGuardError.self) {
                try ProxyGuard.validateTarget(URL(string: raw), allowPrivate: false)
            }
        }

        #expect(throws: Never.self) {
            try ProxyGuard.validateTarget(URL(string: "https://cdn.example.com/hls/index.m3u8"), allowPrivate: false)
        }
        #expect(throws: Never.self) {
            try ProxyGuard.validateTarget(URL(string: "http://127.0.0.1:9999/test.m3u8"), allowPrivate: true)
        }
    }

    @Test("ProxyGuard.sanitizeRedirectRequest blocks downgrades and strips credentials cross-origin")
    func redirectSanitization() {
        let httpsOrigin = URL(string: "https://cdn.example.com/a/index.m3u8")!
        let httpsResp = HTTPURLResponse(url: httpsOrigin, statusCode: 302, httpVersion: "HTTP/1.1", headerFields: nil)!

        // Blocks HTTPS -> HTTP downgrade.
        let downgradeReq = URLRequest(url: URL(string: "http://cdn.example.com/b.m3u8")!)
        #expect(ProxyGuard.sanitizeRedirectRequest(response: httpsResp, newRequest: downgradeReq, allowPrivate: false) == nil)

        // Blocks redirect to private IP when allowPrivate is false.
        let privateReq = URLRequest(url: URL(string: "https://192.168.1.10/b.m3u8")!)
        #expect(ProxyGuard.sanitizeRedirectRequest(response: httpsResp, newRequest: privateReq, allowPrivate: false) == nil)

        // Same origin preserves Cookie and Authorization.
        var sameReq = URLRequest(url: URL(string: "https://cdn.example.com:443/b.m3u8")!)
        sameReq.setValue("sid=1", forHTTPHeaderField: "Cookie")
        sameReq.setValue("Bearer tok", forHTTPHeaderField: "Authorization")
        let sameResult = ProxyGuard.sanitizeRedirectRequest(response: httpsResp, newRequest: sameReq, allowPrivate: false)
        #expect(sameResult?.value(forHTTPHeaderField: "Cookie") == "sid=1")
        #expect(sameResult?.value(forHTTPHeaderField: "Authorization") == "Bearer tok")

        // Cross origin strips Cookie and Authorization while preserving Referer.
        var crossReq = URLRequest(url: URL(string: "https://other.example.com/b.m3u8")!)
        crossReq.setValue("sid=1", forHTTPHeaderField: "Cookie")
        crossReq.setValue("Bearer tok", forHTTPHeaderField: "Authorization")
        crossReq.setValue("https://origin.example.com", forHTTPHeaderField: "Referer")
        let crossResult = ProxyGuard.sanitizeRedirectRequest(response: httpsResp, newRequest: crossReq, allowPrivate: false)
        #expect(crossResult?.value(forHTTPHeaderField: "Cookie") == nil)
        #expect(crossResult?.value(forHTTPHeaderField: "Authorization") == nil)
        #expect(crossResult?.value(forHTTPHeaderField: "Referer") == "https://origin.example.com")
    }

    @Test("HLSRewriter rewrites variants, segments, keys and maps and rebinds stale proxy URLs")
    func hlsRewriteAndRebind() {
        let playlist = """
        #EXTM3U
        #EXT-X-VERSION:3
        #EXT-X-KEY:METHOD=AES-128,URI="keys/enc.key"
        #EXT-X-MAP:URI="init.mp4"
        #EXTINF:5.0,
        seg0.ts
        #EXTINF:5.0,
        https://other.cdn.example.com/seg1.ts
        """
        let base = URL(string: "https://cdn.example.com/show/index.m3u8")!
        let rewritten = HLSRewriter.rewritePlaylist(body: playlist, baseURL: base) { absolute in
            "http://127.0.0.1:50000/media?t=abc&u=\(absolute)"
        }
        #expect(rewritten.contains(#"URI="http://127.0.0.1:50000/media?t=abc&u=https://cdn.example.com/show/keys/enc.key""#))
        #expect(rewritten.contains(#"URI="http://127.0.0.1:50000/media?t=abc&u=https://cdn.example.com/show/init.mp4""#))
        #expect(rewritten.contains("http://127.0.0.1:50000/media?t=abc&u=https://cdn.example.com/show/seg0.ts"))
        #expect(rewritten.contains("http://127.0.0.1:50000/media?t=abc&u=https://other.cdn.example.com/seg1.ts"))

        let refs = HLSRewriter.playlistRefs(playlist)
        #expect(refs == ["seg0.ts", "https://other.cdn.example.com/seg1.ts"])

        let rebound = HLSRewriter.rebindPlaylist(rewritten) { absolute in
            "http://127.0.0.1:61000/media?t=newtok&u=\(absolute)"
        }
        #expect(rebound.contains("http://127.0.0.1:61000/media?t=newtok&u=https://cdn.example.com/show/seg0.ts"))
        #expect(!rebound.contains("50000"))

        let unproxied = HLSRewriter.originURL(
            from: "http://127.0.0.1:61000/media?t=newtok&u=https%3A%2F%2Fcdn.example.com%2Fseg0.ts",
            proxyBaseURL: "http://127.0.0.1:61000"
        )
        #expect(unproxied == "https://cdn.example.com/seg0.ts")
    }

    @Test("DiskCacheStore evicts unwatched prefetch items before watched LRU entries")
    func diskCacheLRUAndPrefetchQuota() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("luvia-cache-lru-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: dir) }

        let store = DiskCacheStore(directory: dir, maxBytes: 100)
        // Store watched item (40 bytes)
        _ = await store.store(rawURL: "https://a.example/w1", data: Data(repeating: 1, count: 40), contentType: "video/mp2t", watched: true)
        // Store unwatched item (40 bytes) — exceeds 1/4 prefetch share (25 bytes), gets trimmed to stay bounded.
        _ = await store.store(rawURL: "https://a.example/u1", data: Data(repeating: 2, count: 40), contentType: "video/mp2t", watched: false)
        // Store another watched item (40 bytes)
        _ = await store.store(rawURL: "https://a.example/w2", data: Data(repeating: 3, count: 40), contentType: "video/mp2t", watched: true)

        #expect(await store.diskUsageBytes() <= 100)
        #expect(await store.lookup(rawURL: "https://a.example/w2", markWatched: false) != nil)
        #expect(await store.lookup(rawURL: "https://a.example/u1", markWatched: false) == nil)
    }

    @Test("DiskCacheStore covers reload scan, orphan cleanup, slices, headers, transfer progress and clearAll")
    func diskCacheExtendedOperations() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("luvia-cache-ext-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: dir) }

        let clock = LockedClock(Date(timeIntervalSince1970: 1_000))
        let store = DiskCacheStore(directory: dir, maxBytes: 200, now: { clock.now })

        // Reject empty and oversized payloads.
        #expect(await store.store(rawURL: "https://a.example/empty", data: Data(), contentType: "video/mp2t") == nil)
        #expect(await store.store(rawURL: "https://a.example/huge", data: Data(repeating: 9, count: 201), contentType: "video/mp2t") == nil)
        #expect(await store.hasPrefetchRoom())

        // Store unwatched item and verify readSlice boundaries.
        let payload = Data("0123456789ABCDEF".utf8)
        let saved = await store.store(rawURL: "https://a.example/seg", data: payload, contentType: "video/mp2t", watched: false)
        let key = try #require(saved?.key)
        #expect(await store.unwatchedUsageBytes() == 16)
        #expect(await store.readSlice(key: key, start: 4, length: 6) == Data("456789".utf8))
        #expect(await store.readSlice(key: key, start: 12, length: 10) == nil)
        #expect(await store.readSlice(key: key, start: -1, length: 4) == nil)

        // Lookup with markWatched promotes unwatched item.
        #expect(await store.lookup(rawURL: "https://a.example/seg", markWatched: true)?.metadata.watched == true)
        #expect(await store.unwatchedUsageBytes() == 0)

        // Write an orphan .meta file and reopen store to verify scanDisk & orphan cleanup.
        let orphanMeta = dir.appendingPathComponent("orphan.meta")
        try Data("{}".utf8).write(to: orphanMeta)
        let reopened = DiskCacheStore(directory: dir, maxBytes: 200, now: { clock.now })
        #expect(await reopened.diskUsageBytes() == 16)
        #expect(!FileManager.default.fileExists(atPath: orphanMeta.path))

        // Delete backing .data file externally -> lookup cleans stale entry.
        let dataFile = await reopened.dataURL(for: key)
        try FileManager.default.removeItem(at: dataFile)
        #expect(await reopened.lookup(rawURL: "https://a.example/seg", markWatched: false) == nil)
        #expect(await reopened.diskUsageBytes() == 0)

        // Header remember / inherit does not overwrite existing headers.
        await reopened.rememberHeaders(["Referer": "https://one.example"], for: "https://a.example/h")
        await reopened.inheritHeaders(["Referer": "https://two.example"], for: "https://a.example/h")
        await reopened.inheritHeaders(["Referer": "https://two.example"], for: "https://a.example/h2")
        #expect(await reopened.headers(for: "https://a.example/h")["Referer"] == "https://one.example")
        #expect(await reopened.headers(for: "https://a.example/h2")["Referer"] == "https://two.example")

        // Transfer snapshot tracks rate and expires after quiet period.
        let seq = await reopened.beginTransfer()
        clock.advance(by: 1.0)
        await reopened.recordTransferBytes(2048, seq: seq)
        let snap = await reopened.currentTransfer()
        #expect(snap?.bytesReceived == 2048)
        #expect((snap?.bytesPerSecond ?? 0) > 2000)
        clock.advance(by: DiskCacheStore.progressQuietSeconds + 0.5)
        #expect(await reopened.currentTransfer() == nil)

        // clearAll resets disk, counters, headers and transfer state.
        _ = await reopened.store(rawURL: "https://a.example/x", data: Data(repeating: 7, count: 10), contentType: "video/mp2t")
        await reopened.clearAll()
        #expect(await reopened.diskUsageBytes() == 0)
        #expect(await reopened.unwatchedUsageBytes() == 0)
        #expect(await reopened.headers(for: "https://a.example/h").isEmpty)
        #expect(await reopened.currentTransfer() == nil)
    }

    @Test("parseRangeHeader handles explicit, open-ended and suffix ranges")
    func rangeParsing() {
        let r1 = VideoCacheProxy.parseRangeHeader("bytes=0-9", totalLength: 100)
        #expect(r1?.start == 0 && r1?.end == 9)
        let r2 = VideoCacheProxy.parseRangeHeader("bytes=90-", totalLength: 100)
        #expect(r2?.start == 90 && r2?.end == 99)
        let r3 = VideoCacheProxy.parseRangeHeader("bytes=-16", totalLength: 100)
        #expect(r3?.start == 84 && r3?.end == 99)
        let r4 = VideoCacheProxy.parseRangeHeader("bytes=0-500", totalLength: 100)
        #expect(r4?.start == 0 && r4?.end == 99)
        #expect(VideoCacheProxy.parseRangeHeader("bytes=50-10", totalLength: 100) == nil)
        #expect(VideoCacheProxy.parseRangeHeader("", totalLength: 100) == nil)
        #expect(VideoCacheProxy.parseRangeHeader("items=0-1", totalLength: 100) == nil)
        #expect(VideoCacheProxy.parseRangeHeader("bytes=0-1,2-3", totalLength: 100) == nil)
        #expect(VideoCacheProxy.parseRangeHeader("bytes=-0", totalLength: 100) == nil)
        #expect(VideoCacheProxy.parseRangeHeader("bytes=abc-def", totalLength: 100) == nil)
        #expect(VideoCacheProxy.parseRangeHeader("bytes=0-1", totalLength: 0) == nil)
    }

    @Test("Loopback proxy enforces token, passes headers, rewrites HLS, caches segments and serves Range")
    func loopbackIntegration() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("luvia-cache-it-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: dir) }

        let upstream = MockLoopbackOrigin()
        let upstreamPort = try await upstream.start()
        defer { upstream.stop() }

        let proxy = VideoCacheProxy(
            directory: dir,
            options: VideoCacheProxyOptions(maxBytes: 1024 * 1024, allowPrivate: true)
        )
        let base = try await proxy.start()
        defer { proxy.stop() }

        // 1. Missing token is rejected with 403.
        let badURL = URL(string: "\(base)/media?t=wrong&u=http://127.0.0.1:\(upstreamPort)/seg0.ts")!
        let (_, badResp) = try await URLSession.shared.data(from: badURL)
        #expect((badResp as? HTTPURLResponse)?.statusCode == 403)

        // 2. Fetch HLS playlist with custom Referer header.
        let playlistOrigin = "http://127.0.0.1:\(upstreamPort)/index.m3u8"
        let proxiedPlaylist = proxy.proxyURL(for: playlistOrigin, headers: ["Referer": "https://origin.example"])
        let (playlistData, playlistResp) = try await URLSession.shared.data(from: URL(string: proxiedPlaylist)!)
        #expect((playlistResp as? HTTPURLResponse)?.statusCode == 200)
        let playlistText = String(decoding: playlistData, as: UTF8.self)
        #expect(playlistText.contains("/media?t=\(proxy.sessionToken)"))
        #expect(upstream.capturedReferers["/index.m3u8"] == "https://origin.example")

        // 3. Extract rewritten segment URL, fetch twice, confirm Range and single upstream hit.
        let lines = playlistText.components(separatedBy: "\n").filter { !$0.hasPrefix("#") && !$0.isEmpty }
        #expect(lines.count == 4)
        let seg0URL = URL(string: lines[0])!
        let (seg0Data, seg0Resp) = try await URLSession.shared.data(from: seg0URL)
        #expect((seg0Resp as? HTTPURLResponse)?.statusCode == 200)
        #expect(seg0Data == Data("SEGMENT-0-BYTES!".utf8))
        #expect(upstream.capturedReferers["/seg0.ts"] == "https://origin.example")

        var rangeReq = URLRequest(url: seg0URL)
        rangeReq.setValue("bytes=0-6", forHTTPHeaderField: "Range")
        let (rangeData, rangeResp) = try await URLSession.shared.data(for: rangeReq)
        let httpRange = rangeResp as? HTTPURLResponse
        #expect(httpRange?.statusCode == 206)
        #expect(httpRange?.value(forHTTPHeaderField: "X-Luvia-Cache") == "HIT")
        #expect(rangeData == Data("SEGMENT".utf8))
        #expect(upstream.hitCount(for: "/seg0.ts") == 1)

        // 4. Prefetch warms only leading 3 segments of a second playlist.
        let nextOrigin = "http://127.0.0.1:\(upstreamPort)/next/index.m3u8"
        proxy.prefetch(url: nextOrigin, headers: ["Referer": "https://next.example"])
        try await Task.sleep(nanoseconds: 400_000_000)
        #expect(upstream.hitCount(for: "/next/s0.ts") == 1)
        #expect(upstream.hitCount(for: "/next/s1.ts") == 1)
        #expect(upstream.hitCount(for: "/next/s2.ts") == 1)
        #expect(upstream.hitCount(for: "/next/s3.ts") == 0)

        // 5. HEAD request returns Content-Length with empty body; out-of-range returns 416.
        var headReq = URLRequest(url: seg0URL)
        headReq.httpMethod = "HEAD"
        let (headData, headResp) = try await URLSession.shared.data(for: headReq)
        let httpHead = headResp as? HTTPURLResponse
        #expect(httpHead?.statusCode == 200)
        #expect(httpHead?.value(forHTTPHeaderField: "Content-Length") == "16")
        #expect(headData.isEmpty)

        var badRangeReq = URLRequest(url: seg0URL)
        badRangeReq.setValue("bytes=999-1005", forHTTPHeaderField: "Range")
        let (_, badRangeResp) = try await URLSession.shared.data(for: badRangeReq)
        #expect((badRangeResp as? HTTPURLResponse)?.statusCode == 416)
        #expect((badRangeResp as? HTTPURLResponse)?.value(forHTTPHeaderField: "Content-Range") == "bytes */16")

        // 6. Malformed path, unsupported method and missing target URL return 404/405/400.
        let (_, notFoundResp) = try await URLSession.shared.data(from: URL(string: "\(base)/unknown")!)
        #expect((notFoundResp as? HTTPURLResponse)?.statusCode == 404)

        var postReq = URLRequest(url: seg0URL)
        postReq.httpMethod = "POST"
        let (_, postResp) = try await URLSession.shared.data(for: postReq)
        #expect((postResp as? HTTPURLResponse)?.statusCode == 405)

        let (_, missingUResp) = try await URLSession.shared.data(from: URL(string: "\(base)/media?t=\(proxy.sessionToken)")!)
        #expect((missingUResp as? HTTPURLResponse)?.statusCode == 400)

        // 7. Concurrent requests for an uncached slow segment coalesce via single-flight.
        let slowURL = URL(string: proxy.proxyURL(for: "http://127.0.0.1:\(upstreamPort)/slow.ts"))!
        async let rA = URLSession.shared.data(from: slowURL)
        async let rB = URLSession.shared.data(from: slowURL)
        let (resA, resB) = try await (rA, rB)
        #expect((resA.1 as? HTTPURLResponse)?.statusCode == 200)
        #expect((resB.1 as? HTTPURLResponse)?.statusCode == 200)
        #expect(resA.0 == resB.0)
        #expect(upstream.hitCount(for: "/slow.ts") == 1)

        // 8. Stopped proxy falls back to raw URL; restartIfNeeded rebinds cached playlist URLs.
        proxy.stop()
        #expect(proxy.baseURL == nil)
        #expect(proxy.proxyURL(for: playlistOrigin) == playlistOrigin)
        #expect(proxy.proxyURL(for: "file:///tmp/local.mp4") == "file:///tmp/local.mp4")

        await proxy.restartIfNeeded()
        let restartedBase = try #require(proxy.baseURL)
        let reboundPlaylistURL = URL(string: proxy.proxyURL(for: playlistOrigin))!
        let (reboundData, reboundResp) = try await URLSession.shared.data(from: reboundPlaylistURL)
        let httpRebound = reboundResp as? HTTPURLResponse
        #expect(httpRebound?.statusCode == 200)
        #expect(httpRebound?.value(forHTTPHeaderField: "X-Luvia-Cache") == "HIT")
        #expect(String(decoding: reboundData, as: UTF8.self).contains("\(restartedBase)/media?t=\(proxy.sessionToken)"))
    }

    @Test("Loopback proxy blocks private upstream targets when allowPrivate is false")
    func loopbackSSRFBlocked() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("luvia-cache-ssrf-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: dir) }

        let proxy = VideoCacheProxy(
            directory: dir,
            options: VideoCacheProxyOptions(maxBytes: 1024 * 1024, allowPrivate: false)
        )
        _ = try await proxy.start()
        defer { proxy.stop() }

        let blockedURL = URL(string: proxy.proxyURL(for: "http://127.0.0.1:9/secret.ts"))!
        let (_, resp) = try await URLSession.shared.data(from: blockedURL)
        #expect((resp as? HTTPURLResponse)?.statusCode == 403)
    }

    @Test("Loopback proxy streams first chunk before completion, keeps connections alive and skips caching oversized objects")
    func streamingAndKeepAlive() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("luvia-cache-stream-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: dir) }

        let upstream = MockLoopbackOrigin()
        let upstreamPort = try await upstream.start()
        defer { upstream.stop() }

        let proxy = VideoCacheProxy(
            directory: dir,
            options: VideoCacheProxyOptions(maxBytes: 1024 * 1024, maxObjectBytes: 512, allowPrivate: true)
        )
        let base = try await proxy.start()
        defer { proxy.stop() }

        // 1. Streaming delivers leading bytes before the upstream finishes sending the tail chunk.
        let trickleURL = URL(string: proxy.proxyURL(for: "http://127.0.0.1:\(upstreamPort)/trickle.ts"))!
        let startedAt = Date()
        let (bytes, streamResp) = try await URLSession.shared.bytes(for: URLRequest(url: trickleURL))
        let httpStream = streamResp as? HTTPURLResponse
        #expect(httpStream?.statusCode == 200)
        #expect(httpStream?.value(forHTTPHeaderField: "X-Luvia-Cache") == "MISS")

        var collected = Data()
        var firstChunkDelay: TimeInterval?
        for try await byte in bytes {
            collected.append(byte)
            if firstChunkDelay == nil && collected.count >= 128 {
                firstChunkDelay = Date().timeIntervalSince(startedAt)
            }
        }
        let totalDelay = Date().timeIntervalSince(startedAt)
        #expect(collected.count == 256)
        #expect(firstChunkDelay != nil)
        if let first = firstChunkDelay {
            #expect(first < totalDelay - 0.1)
        }

        // Subsequent request is served from cache.
        let (hitData, hitResp) = try await URLSession.shared.data(from: trickleURL)
        #expect((hitResp as? HTTPURLResponse)?.value(forHTTPHeaderField: "X-Luvia-Cache") == "HIT")
        #expect(hitData == collected)
        #expect(upstream.hitCount(for: "/trickle.ts") == 1)

        // 2. Oversized object (> maxObjectBytes) streams cleanly without populating disk cache.
        let oversizedURL = URL(string: proxy.proxyURL(for: "http://127.0.0.1:\(upstreamPort)/oversized.ts"))!
        let (overData1, overResp1) = try await URLSession.shared.data(from: oversizedURL)
        let (overData2, overResp2) = try await URLSession.shared.data(from: oversizedURL)
        #expect((overResp1 as? HTTPURLResponse)?.statusCode == 200)
        #expect((overResp2 as? HTTPURLResponse)?.statusCode == 200)
        #expect(overData1.count == 1024)
        #expect(overData2 == overData1)
        #expect((overResp2 as? HTTPURLResponse)?.value(forHTTPHeaderField: "X-Luvia-Cache") == "MISS")
        #expect(upstream.hitCount(for: "/oversized.ts") == 2)

        // 3. HTTP/1.1 Keep-Alive serves two sequential requests over the same TCP connection.
        let port = try #require(URL(string: base)?.port.map(UInt16.init))
        let targetPath = "/media?t=\(proxy.sessionToken)&u=http://127.0.0.1:\(upstreamPort)/trickle.ts"
        let responses = try await sendTwoKeepAliveRequests(port: port, path: targetPath)
        #expect(responses.contains("HTTP/1.1 200 OK"))
        #expect(responses.components(separatedBy: "HTTP/1.1 200 OK").count - 1 == 2)
        #expect(responses.lowercased().contains("connection: keep-alive"))
    }
}

private func sendTwoKeepAliveRequests(port: UInt16, path: String) async throws -> String {
    let conn = NWConnection(
        host: .ipv4(.loopback),
        port: NWEndpoint.Port(rawValue: port)!,
        using: .tcp
    )
    let queue = DispatchQueue(label: "app.luvia.keepalive.test")
    conn.start(queue: queue)
    defer { conn.cancel() }

    try await withCheckedThrowingContinuation { (cont: CheckedContinuation<Void, Error>) in
        let flag = LockedOnce()
        conn.stateUpdateHandler = { state in
            switch state {
            case .ready:
                if flag.claim() { cont.resume() }
            case let .failed(err):
                if flag.claim() { cont.resume(throwing: err) }
            default:
                break
            }
        }
    }

    let req1 = "GET \(path) HTTP/1.1\r\nHost: 127.0.0.1:\(port)\r\nConnection: keep-alive\r\n\r\n"
    let req2 = "GET \(path) HTTP/1.1\r\nHost: 127.0.0.1:\(port)\r\nConnection: close\r\n\r\n"
    try await sendAll(Data((req1 + req2).utf8), on: conn)

    var received = Data()
    while true {
        let chunk = try await withCheckedThrowingContinuation { (cont: CheckedContinuation<Data, Error>) in
            conn.receive(minimumIncompleteLength: 1, maximumLength: 16 * 1024) { data, _, isComplete, error in
                if let error {
                    cont.resume(throwing: error)
                } else if let data, !data.isEmpty {
                    cont.resume(returning: data)
                } else if isComplete {
                    cont.resume(returning: Data())
                } else {
                    cont.resume(returning: Data())
                }
            }
        }
        if chunk.isEmpty { break }
        received.append(chunk)
    }
    return String(decoding: received, as: UTF8.self)
}

private func sendAll(_ data: Data, on conn: NWConnection) async throws {
    try await withCheckedThrowingContinuation { (cont: CheckedContinuation<Void, Error>) in
        conn.send(content: data, completion: .contentProcessed { error in
            if let error {
                cont.resume(throwing: error)
            } else {
                cont.resume()
            }
        })
    }
}

private final class LockedOnce: @unchecked Sendable {
    private let lock = NSLock()
    private var claimed = false
    func claim() -> Bool {
        lock.withLock {
            if claimed { return false }
            claimed = true
            return true
        }
    }
}

private final class MockLoopbackOrigin: @unchecked Sendable {
    private let lock = NSLock()
    private var listener: NWListener?
    private let queue = DispatchQueue(label: "app.luvia.mock.origin")
    private var hits: [String: Int] = [:]
    private var referers: [String: String] = [:]

    var capturedReferers: [String: String] {
        lock.lock()
        defer { lock.unlock() }
        return referers
    }

    func hitCount(for path: String) -> Int {
        lock.lock()
        defer { lock.unlock() }
        return hits[path] ?? 0
    }

    func start() async throws -> UInt16 {
        try await withCheckedThrowingContinuation { continuation in
            do {
                let params = NWParameters.tcp
                params.requiredLocalEndpoint = NWEndpoint.hostPort(host: .ipv4(.loopback), port: .any)
                let newListener = try NWListener(using: params)
                newListener.stateUpdateHandler = { state in
                    if case .ready = state, let port = newListener.port?.rawValue {
                        continuation.resume(returning: port)
                    } else if case let .failed(err) = state {
                        continuation.resume(throwing: err)
                    }
                }
                newListener.newConnectionHandler = { [weak self] conn in
                    guard let origin = self else {
                        conn.cancel()
                        return
                    }
                    conn.start(queue: origin.queue)
                    conn.receive(minimumIncompleteLength: 1, maximumLength: 16 * 1024) { data, _, _, _ in
                        guard let data else {
                            conn.cancel()
                            return
                        }
                        let text = String(decoding: data, as: UTF8.self)
                        let lines = text.components(separatedBy: "\r\n")
                        let path = lines.first?.split(separator: " ").dropFirst().first.map(String.init) ?? "/"
                        var ref = ""
                        for line in lines.dropFirst() {
                            if line.lowercased().hasPrefix("referer:") {
                                ref = line.dropFirst("referer:".count).trimmingCharacters(in: .whitespaces)
                            }
                        }
                        origin.lock.lock()
                        origin.hits[path, default: 0] += 1
                        if !ref.isEmpty { origin.referers[path] = ref }
                        origin.lock.unlock()

                        if path == "/trickle.ts" {
                            let part1 = Data(repeating: 0x41, count: 128)
                            let part2 = Data(repeating: 0x42, count: 128)
                            let header = "HTTP/1.1 200 OK\r\nContent-Type: video/mp2t\r\nContent-Length: 256\r\nConnection: close\r\n\r\n"
                            var first = Data(header.utf8)
                            first.append(part1)
                            conn.send(content: first, completion: .contentProcessed { _ in
                                origin.queue.asyncAfter(deadline: .now() + .milliseconds(300)) {
                                    conn.send(content: part2, completion: .contentProcessed { _ in conn.cancel() })
                                }
                            })
                            return
                        }
                        if path == "/oversized.ts" {
                            let body = Data(repeating: 0x43, count: 1024)
                            let header = "HTTP/1.1 200 OK\r\nContent-Type: video/mp2t\r\nContent-Length: \(body.count)\r\nConnection: close\r\n\r\n"
                            var out = Data(header.utf8)
                            out.append(body)
                            conn.send(content: out, completion: .contentProcessed { _ in conn.cancel() })
                            return
                        }
                        let body: Data
                        let contentType: String
                        if path == "/index.m3u8" {
                            body = Data("#EXTM3U\n#EXTINF:5,\nseg0.ts\n#EXTINF:5,\nseg1.ts\n#EXTINF:5,\nseg2.ts\n#EXTINF:5,\nseg3.ts\n".utf8)
                            contentType = "application/vnd.apple.mpegurl"
                        } else if path == "/next/index.m3u8" {
                            body = Data("#EXTM3U\n#EXTINF:5,\ns0.ts\n#EXTINF:5,\ns1.ts\n#EXTINF:5,\ns2.ts\n#EXTINF:5,\ns3.ts\n".utf8)
                            contentType = "application/vnd.apple.mpegurl"
                        } else {
                            body = Data("SEGMENT-0-BYTES!".utf8)
                            contentType = "video/mp2t"
                        }
                        let header = "HTTP/1.1 200 OK\r\nContent-Type: \(contentType)\r\nContent-Length: \(body.count)\r\nConnection: close\r\n\r\n"
                        var out = Data(header.utf8)
                        out.append(body)
                        if path == "/slow.ts" {
                            origin.queue.asyncAfter(deadline: .now() + .milliseconds(200)) {
                                conn.send(content: out, completion: .contentProcessed { _ in conn.cancel() })
                            }
                        } else {
                            conn.send(content: out, completion: .contentProcessed { _ in conn.cancel() })
                        }
                    }
                }
                self.listener = newListener
                newListener.start(queue: queue)
            } catch {
                continuation.resume(throwing: error)
            }
        }
    }

    func stop() {
        listener?.cancel()
        listener = nil
    }
}

private final class LockedClock: @unchecked Sendable {
    private let lock = NSLock()
    private var value: Date

    init(_ initial: Date) {
        self.value = initial
    }

    var now: Date {
        lock.withLock { value }
    }

    func advance(by seconds: TimeInterval) {
        lock.withLock { value = value.addingTimeInterval(seconds) }
    }
}
