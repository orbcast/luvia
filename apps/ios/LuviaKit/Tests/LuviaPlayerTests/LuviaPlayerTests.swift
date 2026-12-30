import AVFoundation
import Foundation
import LuviaCore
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
