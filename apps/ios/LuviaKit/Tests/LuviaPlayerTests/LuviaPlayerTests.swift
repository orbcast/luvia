import AVFoundation
import Foundation
import LuviaCore
import Network
import Testing
@testable import LuviaPlayer

@Suite("LuviaPlayer Clock, Layout, Sniffer & Settings")
struct LuviaPlayerTests {
    @Test("DanmakuClock interpolates smoothly between slow reports and never steps backward")
    func clockInterpolation() {
        var clock = DanmakuClock()
        let p0 = clock.read(sample: 10.0, now: 100.0, rate: 1.0)
        #expect(abs(p0 - 10.0) < 0.001)

        // Advance wall clock by 50ms while sample stays at 10.0 (slow player reporting).
        let p1 = clock.read(sample: 10.0, now: 100.05, rate: 1.0)
        #expect(p1 > 10.04)

        // Late report arriving slightly behind should not pull comments backward.
        let p2 = clock.read(sample: 10.02, now: 100.08, rate: 1.0)
        #expect(p2 >= p1 - 0.0001)
    }

    @Test("DanmakuClock rides out stalled and backward reports during a rate-change settle window (ADR 0028)")
    func clockRateChangeSettle() {
        var clock = DanmakuClock()
        _ = clock.read(sample: 5.0, now: 10.0, rate: 1.0)
        _ = clock.read(sample: 5.05, now: 10.05, rate: 1.0)

        // Change speed to 2x; player temporarily holds report at 5.05.
        let pChange = clock.read(sample: 5.05, now: 10.08, rate: 2.0)
        // Elapsed 30ms since last read ran at old 1x rate.
        #expect(pChange >= 5.07)

        // 200ms later (inside 500ms settle window), report is still stalled at 5.05 — clock keeps advancing at 2x!
        let pMid = clock.read(sample: 5.05, now: 10.28, rate: 2.0)
        #expect(pMid > pChange + 0.35)

        // Backward sample during settle window does not snap backward.
        let pBack = clock.read(sample: 5.00, now: 10.32, rate: 2.0)
        #expect(pBack > pMid)

        // After settle window expires with report still stuck, clock freezes with the picture.
        let pFrozen1 = clock.read(sample: 5.00, now: 10.70, rate: 2.0)
        let pFrozen2 = clock.read(sample: 5.00, now: 10.80, rate: 2.0)
        #expect(abs(pFrozen2 - pFrozen1) < 0.0001)
    }

    @Test("DanmakuClock snaps immediately on seek jumps greater than 2 seconds")
    func clockSeekSnap() {
        var clock = DanmakuClock()
        _ = clock.read(sample: 10.0, now: 1.0, rate: 1.0)
        let jumped = clock.read(sample: 45.0, now: 1.05, rate: 1.0)
        #expect(abs(jumped - 45.0) < 0.001)
    }

    @Test("DanmakuLayoutEngine respects mode toggles, area band and entry-time semantics")
    func layoutEngineRules() {
        let comments = [
            DanmakuComment(atSeconds: 10.0, text: "scroll", mode: 1),
            DanmakuComment(atSeconds: 10.5, text: "top", mode: 5),
            DanmakuComment(atSeconds: 11.0, text: "bottom", mode: 4),
            DanmakuComment(atSeconds: 20.0, text: "future", mode: 1),
        ]
        var settings = DanmakuSettings(area: .top, lanes: 4, scroll: true, top: true, bottom: false)
        let placed = DanmakuLayoutEngine.layout(comments: comments, at: 12.0, settings: settings)
        #expect(placed.count == 2)
        #expect(placed.map(\.text) == ["scroll", "top"])
        #expect(placed.allSatisfy { $0.normalizedY >= 0.04 && $0.normalizedY <= 0.45 })

        settings.bottom = true
        let withBottom = DanmakuLayoutEngine.layout(comments: comments, at: 12.0, settings: settings)
        #expect(withBottom.count == 3)
        #expect(withBottom.last?.kind == .bottom)
    }

    @Test("DanmakuLayoutEngine fits portrait video rects, caps lanes, scales speed and avoids overlap")
    func portraitLayoutAndBinarySearch() {
        // 16:9 video centered on portrait iPhone (393x852) stays strictly inside the video picture.
        let portraitRect = DanmakuLayoutEngine.fittedVideoRect(
            containerSize: CGSize(width: 393, height: 852),
            naturalSize: CGSize(width: 1920, height: 1080),
            safeTop: 59,
            safeBottom: 34
        )
        #expect(abs(portraitRect.width - 393) < 0.5)
        #expect(abs(portraitRect.height - 221.06) < 0.5)
        #expect(portraitRect.minY > 59 && portraitRect.maxY < 852 - 34)

        // Tall vertical video clamps cleanly inside safe-area bounds.
        let tallRect = DanmakuLayoutEngine.fittedVideoRect(
            containerSize: CGSize(width: 393, height: 852),
            naturalSize: CGSize(width: 900, height: 2100),
            safeTop: 59,
            safeBottom: 34
        )
        #expect(tallRect.minY >= 59)
        #expect(tallRect.maxY <= 852 - 34)

        // Unknown naturalSize falls back to safe area.
        let fallbackRect = DanmakuLayoutEngine.fittedVideoRect(
            containerSize: CGSize(width: 393, height: 852),
            naturalSize: .zero,
            safeTop: 59,
            safeBottom: 34
        )
        #expect(abs(fallbackRect.height - 759) < 0.5)

        // Short portrait top band caps lanes instead of overlapping 8 rows in ~90pt.
        let capped = DanmakuLayoutEngine.effectiveLaneCount(requested: 8, bandHeightPixels: 90, fontSize: 18)
        #expect(capped <= 4 && capped >= 1)

        // Portrait crossing speed scales faster than landscape while keeping .zero unchanged.
        #expect(DanmakuLayoutEngine.effectiveCrossingSeconds(base: 12.0, containerWidth: 0) == 12.0)
        #expect(DanmakuLayoutEngine.effectiveCrossingSeconds(base: 12.0, containerWidth: 393) < 8.0)

        // Long comment in portrait pushes the next scroll comment onto a separate lane.
        let crowded = [
            DanmakuComment(atSeconds: 10.0, text: "这是一条非常长的竖屏测试弹幕内容哦", mode: 1),
            DanmakuComment(atSeconds: 11.8, text: "紧接着的第二条", mode: 1),
        ]
        let placed = DanmakuLayoutEngine.layout(
            comments: crowded,
            at: 12.0,
            settings: DanmakuSettings(area: .full, size: 18, speed: 8, lanes: 6),
            containerSize: CGSize(width: 393, height: 221)
        )
        #expect(placed.count == 2)
        #expect(placed[0].lane != placed[1].lane)

        // Binary search finds active comments in a large sorted timeline.
        let many = (0..<500).map { DanmakuComment(atSeconds: Double($0), text: "c\($0)", mode: 1) }
        let slice = DanmakuLayoutEngine.layout(
            comments: many,
            at: 400.0,
            settings: DanmakuSettings(area: .full, speed: 8, lanes: 8)
        )
        #expect(!slice.isEmpty)
        #expect(slice.allSatisfy { $0.id <= 400 })
    }

    @Test("StreamSniffer detects HLS, MP4, HTML and images from leading bytes")
    func streamSniffer() {
        #expect(StreamSniffer.sniff(data: Data("#EXTM3U\n#EXTINF:5,".utf8), contentType: "video/mp4") == .hls)
        // UTF-8 BOM + leading whitespace before #EXTM3U.
        #expect(StreamSniffer.sniff(data: Data([0xEF, 0xBB, 0xBF, 0x20, 0x0A] + Array("#EXTM3U".utf8))) == .hls)
        #expect(StreamSniffer.sniff(data: Data([0x00, 0x00, 0x00, 0x18, 0x66, 0x74, 0x79, 0x70])) == .mp4)
        #expect(StreamSniffer.sniff(data: Data([0x00, 0x00, 0x00, 0x10, 0x6D, 0x6F, 0x6F, 0x76])) == .mp4)
        #expect(StreamSniffer.sniff(data: Data("<!DOCTYPE html><html>".utf8)) == .html)
        #expect(StreamSniffer.sniff(data: Data("<html><body>".utf8)) == .html)
        #expect(StreamSniffer.sniff(data: Data("{\"err\":1}".utf8)) == .unknown)
        #expect(StreamSniffer.sniff(data: Data("{\"url\":\"x\"}".utf8), contentType: "application/vnd.apple.mpegurl") == .hls)
        #expect(StreamSniffer.sniff(data: Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A])) == .image)
        #expect(StreamSniffer.sniff(data: Data([0xFF, 0xD8, 0xFF, 0xE0])) == .image)
        #expect(StreamSniffer.sniff(data: Data([0x47, 0x49, 0x46, 0x38, 0x39, 0x61])) == .image)
        #expect(StreamSniffer.sniff(data: Data([0x52, 0x49, 0x46, 0x46, 0, 0, 0, 0, 0x57, 0x45, 0x42, 0x50])) == .image)

        // Content-Type and URL fallbacks when leading bytes are uninformative.
        let opaque = Data([0x01, 0x02, 0x03, 0x04])
        #expect(StreamSniffer.sniff(data: opaque, contentType: "application/x-mpegurl") == .hls)
        #expect(StreamSniffer.sniff(data: opaque, contentType: "video/webm") == .mp4)
        #expect(StreamSniffer.sniff(data: opaque, contentType: "text/html; charset=utf-8") == .html)
        #expect(StreamSniffer.sniff(data: opaque, contentType: "image/jpeg") == .image)
        #expect(StreamSniffer.sniff(data: opaque, urlString: "https://cdn.example/index.m3u8") == .hls)
        #expect(StreamSniffer.sniff(data: opaque, urlString: "https://cdn.example/movie.mp4") == .mp4)
        #expect(StreamSniffer.sniff(data: opaque) == .unknown)
        #expect(StreamKind.hls.isPlayableMedia)
        #expect(StreamKind.mp4.isPlayableMedia)
        #expect(!StreamKind.html.isPlayableMedia)

        #expect(StreamSniffer.playbackURLKind(declared: "mp4", urlString: "https://cdn.example/live.m3u8?a=1") == "hls")
        #expect(StreamSniffer.playbackURLKind(declared: "", urlString: "https://cdn.example/play?format=m3u8") == "hls")
        #expect(StreamSniffer.playbackURLKind(declared: "dash", urlString: "https://cdn.example/manifest") == "dash")
        #expect(StreamSniffer.playbackURLKind(declared: "", urlString: "https://cdn.example/file.mp4") == "mp4")
        #expect(StreamSniffer.playbackURLKind(declared: "", urlString: "https://cdn.example/stream") == "hls")
    }

    @Test("PlaybackLineSelector skips failed lines until exhausted and resets cleanly")
    func lineFallback() {
        let lines = [
            PlaybackLine(id: "l1", label: "Line 1"),
            PlaybackLine(id: "l2", label: "Line 2"),
            PlaybackLine(id: "l3", label: "Line 3"),
        ]
        var selector = PlaybackLineSelector()
        #expect(selector.hasAlternative(in: lines, currentID: "l1"))
        #expect(selector.nextLine(from: lines, excluding: "l1")?.id == "l2")
        selector.markFailed("l1")
        selector.markFailed("l2")
        #expect(selector.nextLine(from: lines, excluding: "l2")?.id == "l3")
        selector.markFailed("l3")
        #expect(!selector.hasAlternative(in: lines, currentID: "l3"))
        #expect(selector.nextLine(from: lines, excluding: "l3") == nil)
        selector.reset()
        #expect(selector.nextLine(from: lines)?.id == "l1")
    }

    @Test("PlayerSettingsStore round-trips desktop-compatible player.json and clamps invalid values")
    func settingsPersistence() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("luvia-player-prefs-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: dir) }
        let file = dir.appendingPathComponent("player.json")

        let ref = MediaRef(source: "kanju", id: "show-42")
        let store = PlayerSettingsStore(fileURL: file)
        await store.updateDanmaku(DanmakuSettings(area: .top, opacity: 0.75, size: 22, bold: true, speed: 6, lanes: 10, scroll: true, top: false, bottom: true))
        await store.updatePrefs(PlayerPrefs(volume: 0.55, muted: true, danmakuEnabled: false, sharpen: true))
        await store.setPanelChoice(PanelChoice(view: .grid, sort: .byKind), for: ref)

        // Verify desktop-compatible JSON field names exist on disk.
        let raw = try Data(contentsOf: file)
        let json = try JSONSerialization.jsonObject(with: raw) as? [String: Any]
        #expect(json?["Area"] as? Int == 1)
        #expect(json?["Bold"] as? Bool == true)
        #expect((json?["panels"] as? [String: Any])?["kanju:show-42"] != nil)

        // Re-open and confirm persistence.
        let reopened = PlayerSettingsStore(fileURL: file)
        let snap = await reopened.current()
        #expect(snap.danmaku.area == .top)
        #expect(snap.danmaku.size == 22)
        #expect(snap.danmaku.top == false)
        #expect(snap.prefs.muted == true)
        #expect(snap.prefs.danmakuEnabled == false)
        #expect(snap.prefs.sharpen == true)
        #expect(await reopened.panelChoice(for: ref).view == .grid)
    }

    @Test("PlaybackAnswerCache caches resolves, honors TTL expiry, aliases lineID and forgets invalidated episodes")
    func answerCache() async throws {
        let clock = PlayerTestClock(Date(timeIntervalSince1970: 1_000))
        let source = CountingSourceProvider()
        let cache = PlaybackAnswerCache(now: { clock.now })
        let ep = Episode(media: MediaRef(source: "mock", id: "1"), id: "e1", number: 1)

        _ = try await cache.resolve(source: source, episode: ep)
        _ = try await cache.resolve(source: source, episode: ep)
        // Default lineID "l1" was aliased when resolving empty lineID.
        _ = try await cache.resolve(source: source, episode: ep, lineID: "l1")
        #expect(await source.calls == 1)

        // Advance past default TTL -> re-resolves.
        clock.advance(by: PlaybackAnswerCache.defaultTTL + 1)
        _ = try await cache.resolve(source: source, episode: ep)
        #expect(await source.calls == 2)

        await cache.forget(episode: ep)
        _ = try await cache.resolve(source: source, episode: ep)
        #expect(await source.calls == 3)
    }

    @Test("StreamSniffer.probe validates headers, catches spoofed media and HTTP failures, and tolerates inconclusive probes")
    func streamProbe() async {
        let hlsURL = URL(string: "https://cdn.example.com/live/index.m3u8")!
        let req = StreamSniffer.buildProbeRequest(
            url: hlsURL,
            headers: ["Referer": "https://origin.example.com"],
            timeout: 2.0
        )
        #expect(req.httpMethod == "GET")
        #expect(req.value(forHTTPHeaderField: "Range") == "bytes=0-511")
        #expect(req.value(forHTTPHeaderField: "Referer") == "https://origin.example.com")
        #expect(req.value(forHTTPHeaderField: "User-Agent") == StreamSniffer.defaultProbeUserAgent)

        let customUAReq = StreamSniffer.buildProbeRequest(url: hlsURL, headers: ["user-agent": "Custom/1.0"])
        #expect(customUAReq.value(forHTTPHeaderField: "User-Agent") == "Custom/1.0")

        // Valid HLS even with misleading Content-Type.
        let hlsResult = await StreamSniffer.probe(url: hlsURL, transport: { _ in
            StreamProbeResponse(statusCode: 206, contentType: "video/mp4", body: Data("#EXTM3U\n#EXTINF:5,\n".utf8))
        })
        #expect(hlsResult == .playable(.hls))
        #expect(!hlsResult.isRejected)

        // Spoofed HTML and image bodies are rejected.
        let htmlResult = await StreamSniffer.probe(url: hlsURL, transport: { _ in
            StreamProbeResponse(statusCode: 200, contentType: "text/html", body: Data("<!DOCTYPE html><html>".utf8))
        })
        #expect(htmlResult == .rejected(.html, statusCode: 200))
        #expect(htmlResult.isRejected)

        let imageResult = await StreamSniffer.probe(url: hlsURL, transport: { _ in
            StreamProbeResponse(statusCode: 200, contentType: "video/mp4", body: Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]))
        })
        #expect(imageResult == .rejected(.image, statusCode: 200))

        // Expired/missing upstream HTTP errors are rejected; 405/416 and transport errors stay inconclusive.
        let forbidden = await StreamSniffer.probe(url: hlsURL, transport: { _ in
            StreamProbeResponse(statusCode: 403, contentType: "application/json", body: Data("{}".utf8))
        })
        #expect(forbidden == .rejected(.unknown, statusCode: 403))

        let methodNotAllowed = await StreamSniffer.probe(url: hlsURL, transport: { _ in
            StreamProbeResponse(statusCode: 405)
        })
        #expect(methodNotAllowed == .inconclusive)

        let rangeUnsat = await StreamSniffer.probe(url: hlsURL, transport: { _ in
            StreamProbeResponse(statusCode: 416)
        })
        #expect(rangeUnsat == .inconclusive)

        let networkErr = await StreamSniffer.probe(url: hlsURL, transport: { _ in
            throw URLError(.timedOut)
        })
        #expect(networkErr == .inconclusive)

        // Private loopback blocked unless explicitly allowed.
        let blocked = await StreamSniffer.probe(
            url: URL(string: "http://127.0.0.1:8080/a.m3u8")!,
            allowPrivate: false,
            transport: { _ in
                StreamProbeResponse(statusCode: 200, body: Data("#EXTM3U".utf8))
            }
        )
        #expect(blocked == .rejected(.unknown, statusCode: nil))
    }

    @Test("DanmakuClock pause sync, reset, threshold and DanmakuSettings clamping")
    func clockAndSettingsEdgeCases() {
        var clock = DanmakuClock()
        #expect(DanmakuClock.jumpThreshold(for: 1.0) == DanmakuClock.jumpThreshold)
        #expect(DanmakuClock.jumpThreshold(for: 2.0) == DanmakuClock.jumpThreshold * 2.0)

        clock.syncPaused(sample: 12.0, now: 1.0, rate: 1.0)
        #expect(clock.isStarted)
        #expect(abs(clock.position - 12.0) < 0.001)
        clock.syncPaused(sample: 12.05, now: 1.1, rate: 1.5)
        #expect(abs(clock.position - 12.0) < 0.001)
        clock.syncPaused(sample: 20.0, now: 1.2, rate: 1.0)
        #expect(abs(clock.position - 20.0) < 0.001)
        clock.reset()
        #expect(!clock.isStarted)

        let clamped = DanmakuSettings(opacity: -1, size: 99, speed: 1, lanes: 40).clamped()
        #expect(clamped.opacity == 0.9)
        #expect(clamped.size == 18)
        #expect(clamped.speed == 8)
        #expect(clamped.lanes == 8)
        let midSpeed = DanmakuSettings.speed(at: 0.5)
        #expect(abs(midSpeed - 9.0) < 0.001)
        let s = DanmakuSettings(speed: midSpeed)
        #expect(abs(s.speedShare - 0.5) < 0.001)
        #expect(abs(s.crossingSeconds - 14.0) < 0.001)
    }

    @Test("PlayerSettingsStore handles corrupt JSON and removes default panel entries")
    func settingsEdgeCases() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("luvia-player-bad-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: dir) }
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let file = dir.appendingPathComponent("player.json")
        try Data("{not valid json".utf8).write(to: file)

        let store = PlayerSettingsStore(fileURL: file)
        let snap = await store.current()
        #expect(snap.danmaku == DanmakuSettings().clamped())
        #expect(snap.prefs == PlayerPrefs())

        let ref = MediaRef(source: "kanju", id: "show-1")
        await store.setPanelChoice(PanelChoice(view: .list, sort: .byKind), for: ref)
        #expect(await store.panelChoice(for: ref).view == .list)
        await store.setPanelChoice(PanelChoice(view: .auto, sort: .byDate), for: ref)
        #expect(await store.current().panels.isEmpty)
    }

    @MainActor
    @Test("PlayerController enforces clamping, boosting, idle guards and load/teardown transitions")
    func controllerStateMachine() {
        let controller = PlayerController()
        defer { controller.teardown() }

        #expect(controller.stage == .idle)
        #expect(!controller.isReady)
        #expect(!controller.isPlaying)
        #expect(!controller.hasRenderedFrame)
        #expect(controller.rate == 1.0)
        #expect(controller.effectiveRate == 1.0)
        #expect(controller.volume == 0.7)
        #expect(!controller.isMuted)
        #expect(!controller.sharpenEnabled)

        controller.rate = 0.1
        #expect(controller.rate == 0.5)
        controller.rate = 5.0
        #expect(controller.rate == 3.0)
        controller.rate = 1.25
        #expect(controller.effectiveRate == 1.25)

        controller.isBoosting = true
        #expect(controller.effectiveRate == 2.0)
        controller.isBoosting = false
        #expect(controller.effectiveRate == 1.25)

        // Stopping or pausing clears any active boost so resuming stays at the chosen rate.
        controller.isBoosting = true
        controller.pause()
        #expect(!controller.isBoosting)
        controller.isBoosting = true
        controller.stop()
        #expect(!controller.isBoosting)

        controller.volume = -0.5
        #expect(controller.volume == 0.0)
        #expect(controller.player.volume == 0.0)
        controller.volume = 1.8
        #expect(controller.volume == 1.0)
        #expect(controller.player.volume == 1.0)

        controller.isMuted = true
        #expect(controller.player.isMuted)

        // Actions without a loaded item stay safely idle.
        controller.play()
        controller.togglePlayPause()
        controller.pause()
        controller.seek(to: 10)
        controller.skip(by: 5)
        #expect(controller.stage == .idle)
        #expect(!controller.isPlaying)

        // Loading enters .preparing; teardown cleanly resets to .idle.
        controller.load(
            url: URL(string: "https://example.invalid/stream.m3u8")!,
            title: "Test",
            subtitle: "Ep 1",
            resumeSeconds: 0,
            autoplay: false
        )
        #expect(controller.stage == .preparing)
        #expect(!controller.isPlaying)
        #expect(controller.waitStartedAt != nil)

        controller.stop()
        #expect(controller.stage == .idle)
        #expect(!controller.isReady)
        #expect(!controller.hasRenderedFrame)
        #expect(controller.currentTime == 0)
        #expect(controller.duration == 0)
        #expect(controller.aimTime == nil)
        #expect(controller.waitStartedAt == nil)
        #expect(controller.observedDownloadBytesPerSecond == nil)

        // Loading with resumeSeconds dispatches seek immediately and updates aim/current time.
        controller.load(
            url: URL(string: "https://example.invalid/stream.m3u8")!,
            title: "Test",
            subtitle: "Ep 2",
            resumeSeconds: 42.0,
            autoplay: false
        )
        #expect(controller.aimTime == 42.0)
        #expect(controller.currentTime == 42.0)
        controller.stop()
        #expect(controller.aimTime == nil)
    }

    @Test("PlayerBufferingPolicy and stage machine transition startup -> steady and reset on load/seek")
    func bufferingPolicyTransitions() {
        let policy = PlayerBufferingPolicy()
        #expect(policy.forwardBufferSeconds(at: .startup) == 5.0)
        #expect(policy.forwardBufferSeconds(at: .steady) == 0.0)
        #expect(policy.peakBitRate(at: .startup) == 4_000_000)
        #expect(policy.peakBitRate(at: .steady) == 0.0)

        var machine = PlayerBufferingStageMachine()
        #expect(machine.stage == .startup)
        let restartedWhileStartup = machine.restart()
        #expect(!restartedWhileStartup)
        let steadyNoBuffer = machine.update(isPlaying: true, isLikelyToKeepUp: false)
        #expect(!steadyNoBuffer)
        let steadyPaused = machine.update(isPlaying: false, isLikelyToKeepUp: true)
        #expect(!steadyPaused)
        let enteredSteady = machine.update(isPlaying: true, isLikelyToKeepUp: true)
        #expect(enteredSteady)
        #expect(machine.stage == .steady)
        // Does not oscillate back while steady.
        let stayedSteady = machine.update(isPlaying: true, isLikelyToKeepUp: false)
        #expect(!stayedSteady)
        #expect(machine.stage == .steady)
        // Explicit restart returns to startup.
        let restartedFromSteady = machine.restart()
        #expect(restartedFromSteady)
        #expect(machine.stage == .startup)
    }

    @Test("DownloadSpeedSampler smooths byte deltas, falls back to observedBitrate and expires stale samples")
    func downloadSpeedSampler() {
        var sampler = DownloadSpeedSampler(staleSeconds: 4.0, alpha: 0.5)
        #expect(sampler.currentSpeed(at: 10.0) == nil)

        // First sample uses observedBitrate fallback (8 Mbps = 1 MB/s).
        let s1 = sampler.update(bytesTransferred: 1000, observedBitrate: 8_000_000, at: 10.0)
        #expect(abs((s1 ?? 0) - 1_000_000) < 0.1)

        // Second sample computes delta bytes / delta time = 2_000_000 B/s, EMA(0.5) -> 1_500_000 B/s.
        let s2 = sampler.update(bytesTransferred: 2_001_000, observedBitrate: 0, at: 11.0)
        #expect(abs((s2 ?? 0) - 1_500_000) < 0.1)

        // Within stale window still returns smoothed value; beyond stale window returns nil.
        #expect(sampler.currentSpeed(at: 14.0) != nil)
        #expect(sampler.currentSpeed(at: 15.5) == nil)

        sampler.reset()
        #expect(sampler.currentSpeed(at: 15.5) == nil)
    }

    @Test("StreamSniffer.probe exercises real URLSession.bytes loopback, truncation, HTTP errors and redirect sanitization")
    func streamProbeLoopbackAndRedirects() async throws {
        let originA = MockProbeOrigin()
        let originB = MockProbeOrigin()
        let portA = try await originA.start()
        let portB = try await originB.start()
        defer {
            originA.stop()
            originB.stop()
        }

        let authHeaders = [
            "Referer": "https://origin.example.com",
            "Cookie": "sid=secret",
            "Authorization": "Bearer token123",
        ]

        // 1. 206 Partial Content HLS with misleading Content-Type.
        let hlsURL = URL(string: "http://127.0.0.1:\(portA)/hls.m3u8")!
        let hlsResult = await StreamSniffer.probe(url: hlsURL, headers: authHeaders, allowPrivate: true)
        #expect(hlsResult == .playable(.hls))
        let hlsSeen = originA.capturedHeaders(for: "/hls.m3u8")
        #expect(hlsSeen["range"] == "bytes=0-511")
        #expect(hlsSeen["referer"] == "https://origin.example.com")
        #expect(hlsSeen["user-agent"] == StreamSniffer.defaultProbeUserAgent)

        // 2. Large 200 OK MP4 body (> 512 bytes) stops after probeByteCount.
        let mp4URL = URL(string: "http://127.0.0.1:\(portA)/large.mp4")!
        let mp4Result = await StreamSniffer.probe(url: mp4URL, allowPrivate: true)
        #expect(mp4Result == .playable(.mp4))

        // 3. HTTP 403 is rejected; 405 remains inconclusive.
        let deniedResult = await StreamSniffer.probe(url: URL(string: "http://127.0.0.1:\(portA)/denied")!, allowPrivate: true)
        #expect(deniedResult == .rejected(.unknown, statusCode: 403))
        let noMethodResult = await StreamSniffer.probe(url: URL(string: "http://127.0.0.1:\(portA)/no-method")!, allowPrivate: true)
        #expect(noMethodResult == .inconclusive)

        // 4. Same-origin 302 follows redirect and preserves Cookie and Referer (CFNetwork strips Authorization on redirects).
        let sameRedirectURL = URL(string: "http://127.0.0.1:\(portA)/redirect-same")!
        let sameResult = await StreamSniffer.probe(url: sameRedirectURL, headers: authHeaders, allowPrivate: true)
        #expect(sameResult == .playable(.hls))
        let sameTargetSeen = originA.capturedHeaders(for: "/same-target.m3u8")
        #expect(sameTargetSeen["cookie"] == "sid=secret")
        #expect(sameTargetSeen["referer"] == "https://origin.example.com")

        // 5. Cross-origin 302 (different port) strips Cookie and Authorization.
        let crossRedirectURL = URL(string: "http://127.0.0.1:\(portA)/redirect-cross?targetPort=\(portB)")!
        let crossResult = await StreamSniffer.probe(url: crossRedirectURL, headers: authHeaders, allowPrivate: true)
        #expect(crossResult == .playable(.hls))
        let crossTargetSeen = originB.capturedHeaders(for: "/cross-target.m3u8")
        #expect(crossTargetSeen["cookie"] == nil)
        #expect(crossTargetSeen["authorization"] == nil)

        // 6. Redirect to a disallowed scheme is blocked instead of followed.
        let badRedirectURL = URL(string: "http://127.0.0.1:\(portA)/redirect-file")!
        let badRedirectResult = await StreamSniffer.probe(url: badRedirectURL, headers: authHeaders, allowPrivate: true)
        #expect(badRedirectResult == .inconclusive)

        // 7. Closed loopback port returns inconclusive.
        let deadOrigin = MockProbeOrigin()
        let deadPort = try await deadOrigin.start()
        deadOrigin.stop()
        let unreachableResult = await StreamSniffer.probe(
            url: URL(string: "http://127.0.0.1:\(deadPort)/dead.m3u8")!,
            timeout: 1.0,
            allowPrivate: true
        )
        #expect(unreachableResult == .inconclusive)
    }
}

private final class MockProbeOrigin: @unchecked Sendable {
    private let lock = NSLock()
    private var listener: NWListener?
    private let queue = DispatchQueue(label: "app.luvia.mock.probe")
    private var headersByPath: [String: [String: String]] = [:]
    private var port: UInt16 = 0

    func capturedHeaders(for path: String) -> [String: String] {
        lock.withLock { headersByPath[path] ?? [:] }
    }

    func start() async throws -> UInt16 {
        try await withCheckedThrowingContinuation { continuation in
            let resumed = LockedFlag()
            do {
                let params = NWParameters.tcp
                params.requiredLocalEndpoint = NWEndpoint.hostPort(host: .ipv4(.loopback), port: .any)
                let newListener = try NWListener(using: params)
                newListener.stateUpdateHandler = { [weak self] state in
                    switch state {
                    case .ready:
                        if let boundPort = newListener.port?.rawValue, resumed.claim() {
                            self?.lock.withLock { self?.port = boundPort }
                            continuation.resume(returning: boundPort)
                        }
                    case let .failed(error):
                        if resumed.claim() {
                            continuation.resume(throwing: error)
                        }
                    default:
                        break
                    }
                }
                newListener.newConnectionHandler = { [weak self] conn in
                    guard let origin = self else {
                        conn.cancel()
                        return
                    }
                    conn.start(queue: origin.queue)
                    origin.receiveRequest(on: conn, buffer: Data())
                }
                lock.withLock { self.listener = newListener }
                newListener.start(queue: queue)
            } catch {
                if resumed.claim() {
                    continuation.resume(throwing: error)
                }
            }
        }
    }

    func stop() {
        let current = lock.withLock {
            let existing = listener
            listener = nil
            return existing
        }
        current?.cancel()
    }

    private func receiveRequest(on conn: NWConnection, buffer: Data) {
        conn.receive(minimumIncompleteLength: 1, maximumLength: 16 * 1024) { [weak self] data, _, isComplete, _ in
            guard let origin = self else {
                conn.cancel()
                return
            }
            var accumulated = buffer
            if let data {
                accumulated.append(data)
            }
            let marker = Data("\r\n\r\n".utf8)
            if accumulated.range(of: marker) == nil && !isComplete && accumulated.count < 16 * 1024 {
                origin.receiveRequest(on: conn, buffer: accumulated)
                return
            }
            origin.handleRequest(data: accumulated, on: conn)
        }
    }

    private func handleRequest(data: Data, on conn: NWConnection) {
        let text = String(decoding: data, as: UTF8.self)
        let lines = text.components(separatedBy: "\r\n")
        let target = lines.first?.split(separator: " ").dropFirst().first.map(String.init) ?? "/"
        let components = target.split(separator: "?", maxSplits: 1, omittingEmptySubsequences: false)
        let path = String(components[0])
        let query = components.count > 1 ? String(components[1]) : ""

        var parsedHeaders: [String: String] = [:]
        for line in lines.dropFirst() {
            if line.isEmpty { break }
            guard let colon = line.firstIndex(of: ":") else { continue }
            let key = line[..<colon].trimmingCharacters(in: .whitespaces).lowercased()
            let value = line[line.index(after: colon)...].trimmingCharacters(in: .whitespaces)
            parsedHeaders[key] = value
        }

        let currentPort = lock.withLock { () -> UInt16 in
            headersByPath[path] = parsedHeaders
            return port
        }

        let response: Data
        switch path {
        case "/hls.m3u8", "/same-target.m3u8", "/cross-target.m3u8":
            response = Self.httpResponse(
                status: "206 Partial Content",
                headers: ["Content-Type": "video/mp4"],
                body: Data("#EXTM3U\n#EXTINF:5,\nseg0.ts\n".utf8)
            )
        case "/large.mp4":
            var body = Data([0x00, 0x00, 0x00, 0x18, 0x66, 0x74, 0x79, 0x70])
            body.append(Data(repeating: 0x00, count: 2040))
            response = Self.httpResponse(
                status: "200 OK",
                headers: ["Content-Type": "application/octet-stream"],
                body: body
            )
        case "/denied":
            response = Self.httpResponse(
                status: "403 Forbidden",
                headers: ["Content-Type": "application/json"],
                body: Data("{}".utf8)
            )
        case "/no-method":
            response = Self.httpResponse(
                status: "405 Method Not Allowed",
                headers: [:],
                body: Data()
            )
        case "/redirect-same":
            response = Self.httpResponse(
                status: "302 Found",
                headers: ["Location": "http://127.0.0.1:\(currentPort)/same-target.m3u8"],
                body: Data()
            )
        case "/redirect-cross":
            let targetPort = query.split(separator: "&")
                .first(where: { $0.hasPrefix("targetPort=") })
                .map { String($0.dropFirst("targetPort=".count)) } ?? "\(currentPort)"
            response = Self.httpResponse(
                status: "302 Found",
                headers: ["Location": "http://127.0.0.1:\(targetPort)/cross-target.m3u8"],
                body: Data()
            )
        case "/redirect-file":
            response = Self.httpResponse(
                status: "302 Found",
                headers: ["Location": "file:///etc/passwd", "Content-Type": "text/html"],
                body: Data("<html>blocked</html>".utf8)
            )
        default:
            response = Self.httpResponse(status: "404 Not Found", headers: [:], body: Data())
        }
        conn.send(content: response, completion: .contentProcessed { _ in conn.cancel() })
    }

    private static func httpResponse(status: String, headers: [String: String], body: Data) -> Data {
        var head = "HTTP/1.1 \(status)\r\n"
        for (name, value) in headers {
            head += "\(name): \(value)\r\n"
        }
        head += "Content-Length: \(body.count)\r\nConnection: close\r\n\r\n"
        var out = Data(head.utf8)
        out.append(body)
        return out
    }
}

private final class LockedFlag: @unchecked Sendable {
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

private final class PlayerTestClock: @unchecked Sendable {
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

private actor CountingSourceProvider: SourceProvider {
    var calls = 0

    nonisolated var id: String { "mock" }
    nonisolated var name: String { "Mock" }
    nonisolated var hasUpdates: Bool { false }
    nonisolated var supportsComments: Bool { false }
    nonisolated var supportsManifest: Bool { false }

    func home() async throws -> HomeFeed { HomeFeed() }
    func list(_ query: ListQuery) async throws -> ListPage { ListPage() }
    func updates(day: ScheduleDay) async throws -> [ScheduleUpdate] { [] }
    func detail(for ref: MediaRef) async throws -> MediaDetail { MediaDetail(ref: ref) }
    func episodes(for ref: MediaRef) async throws -> [Episode] { [] }
    func resolve(episode: Episode, lineID: String) async throws -> PlaybackInfo {
        calls += 1
        let line = PlaybackLine(id: "l1", label: "Main", urlKind: "hls", isDefault: true)
        return PlaybackInfo(url: "https://cdn.example/index.m3u8", urlKind: "hls", line: line, lines: [line])
    }
    func comments(for episode: Episode, limit: Int) async throws -> [DanmakuComment] { [] }
    func manifest(for episode: Episode, limit: Int) async throws -> [DanmakuComment] { [] }
    func danmakuWindows(for episode: Episode) async throws -> [DanmakuWindow] { [] }
    func danmakuSegment(for episode: Episode, window: DanmakuWindow) async throws -> [DanmakuComment] { [] }
}
