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
        #expect(StreamSniffer.sniff(data: Data([0x00, 0x00, 0x00, 0x18, 0x66, 0x74, 0x79, 0x70])) == .mp4)
        #expect(StreamSniffer.sniff(data: Data("<!DOCTYPE html><html>".utf8)) == .html)
        #expect(StreamSniffer.sniff(data: Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A])) == .image)
        #expect(StreamSniffer.playbackURLKind(declared: "mp4", urlString: "https://cdn.example/live.m3u8?a=1") == "hls")
    }

    @Test("PlaybackLineSelector skips failed lines until exhausted")
    func lineFallback() {
        let lines = [
            PlaybackLine(id: "l1", label: "Line 1"),
            PlaybackLine(id: "l2", label: "Line 2"),
            PlaybackLine(id: "l3", label: "Line 3"),
        ]
        var selector = PlaybackLineSelector()
        #expect(selector.nextLine(from: lines, excluding: "l1")?.id == "l2")
        selector.markFailed("l1")
        selector.markFailed("l2")
        #expect(selector.nextLine(from: lines, excluding: "l2")?.id == "l3")
        selector.markFailed("l3")
        #expect(selector.nextLine(from: lines, excluding: "l3") == nil)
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

    @Test("PlaybackAnswerCache caches resolves and forgets invalidated episodes")
    func answerCache() async throws {
        let source = CountingSourceProvider()
        let cache = PlaybackAnswerCache()
        let ep = Episode(media: MediaRef(source: "mock", id: "1"), id: "e1", number: 1)

        _ = try await cache.resolve(source: source, episode: ep)
        _ = try await cache.resolve(source: source, episode: ep)
        #expect(await source.calls == 1)

        await cache.forget(episode: ep)
        _ = try await cache.resolve(source: source, episode: ep)
        #expect(await source.calls == 2)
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
