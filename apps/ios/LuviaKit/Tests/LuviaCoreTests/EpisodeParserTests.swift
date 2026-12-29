import Foundation
import LuviaCore
import Testing

@Suite("Episode Parser")
struct EpisodeParserTests {
    private func ep(_ title: String, number: Int = 0) -> Episode {
        Episode(media: MediaRef(source: "demo", id: "m1"), id: title, number: number, title: title)
    }

    @Test("Parses variety issue, date, part, cut kind, and topic")
    func parsesVarietyTitle() {
        let parsed = EpisodeParser.parseTitle("2026-11-28 第8期 上 泼水猎词纯享")
        #expect(parsed.airDate == EpisodeDate(year: 2026, month: 11, day: 28))
        #expect(parsed.ep == 8)
        #expect(parsed.part == .top)
        #expect(parsed.kind == .pure)
        #expect(parsed.topic == "泼水猎词")
    }

    @Test("Parses S01E18 format and preserves topic")
    func parsesSeasonEpisode() {
        let parsed = EpisodeParser.parseTitle("S01E18 失物招领处")
        #expect(parsed.ep == 18)
        #expect(parsed.part == .none)
        #expect(parsed.kind == .main)
        #expect(parsed.topic == "失物招领处")
    }

    @Test("Reads continuous long series as segmented grid")
    func readsLongSeriesAsGrid() {
        let list = (1...120).map { ep("第\($0)集", number: $0) }
        let items = EpisodeParser.parse(list)
        let reading = EpisodeParser.read(items)
        #expect(reading.layout == .grid)
        #expect(reading.continuous == true)
        #expect(reading.isLong == true)
        #expect(EpisodeParser.runs(items) == true)
        let segments = EpisodeParser.segments(maxEP: reading.maxEP)
        #expect(segments.count == 3)
        #expect(segments[0].description == "1-50")
        #expect(segments[2].description == "101-120")
    }

    @Test("Groups multi-version variety episodes into editions")
    func groupsVarietyEditions() {
        let list = [
            ep("第1期 上 正片"),
            ep("第1期 下 纯享"),
            ep("第2期 正片"),
            ep("先导特辑"),
        ]
        let items = EpisodeParser.parse(list)
        let (editions, rest) = EpisodeParser.editions(items)
        #expect(editions.count == 2)
        #expect(editions[0].ep == 2)
        #expect(editions[1].ep == 1)
        #expect(editions[1].items.count == 2)
        #expect(rest.count == 1)
    }

    @Test("Matches ignoring spaces, case, and full-width width")
    func matchesNormalized() {
        let items = EpisodeParser.parse([ep("第8期 Ｓ０１ 泼水 猎词")])
        #expect(EpisodeParser.match(items[0], term: "s01泼水猎词") == true)
        #expect(EpisodeParser.match(items[0], term: "不存在") == false)
    }
}
