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
        #expect(EpisodeParser.match(items[0], term: "   ") == true)
        #expect(EpisodeParser.match(items[0], term: "不存在") == false)
    }

    @Test("Covers date formats, cut kinds, release names, standalone spans and bare numbers")
    func edgeCasesAndHelpers() {
        // EpisodeDate formatting and comparison
        let shortDate = EpisodeDate(year: 0, month: 11, day: 28)
        let fullDate = EpisodeDate(year: 2026, month: 11, day: 28)
        #expect(shortDate.formatted == "11-28")
        #expect(fullDate.formatted == "2026-11-28")
        #expect(shortDate < fullDate)

        // Compact date issue, middle part + extra kind, EP prefix, and release name stripping
        let compact = EpisodeParser.parseTitle("20261128期 嘉宾互动")
        #expect(compact.airDate == fullDate)
        #expect(compact.ep == 0)
        #expect(compact.part == .none)

        let middleExtra = EpisodeParser.parseTitle("2026-11-28 第8期 中 嘉宾互动 彩蛋")
        #expect(middleExtra.airDate == fullDate)
        #expect(middleExtra.ep == 8)
        #expect(middleExtra.part == .middle)
        #expect(middleExtra.kind == .extra)

        let epPrefix = EpisodeParser.parseTitle("EP05 花絮 幕后记录")
        #expect(epPrefix.ep == 5)
        #expect(epPrefix.kind == .behind)

        let release = EpisodeParser.parseTitle("S01E03.1080p.WEB-DL.x264")
        #expect(release.ep == 3)
        #expect(release.topic.isEmpty)

        // Standalone spans (using >12 values to avoid ambiguity with MM-DD dates)
        let spanItems = EpisodeParser.parse([ep("13-14"), ep("15-16")])
        #expect(spanItems[0].ep == 13)
        #expect(spanItems[1].ep == 15)
        let (spanEditions, _) = EpisodeParser.editions(spanItems)
        #expect(spanEditions.first?.numberLabel == "15-16")
        #expect(EpisodeParser.singles(spanEditions))

        // Bare episode numbers and compact date number guard
        let bareItems = EpisodeParser.parse([ep("1"), ep("2"), ep("3"), ep("20261128", number: 20261128)])
        #expect(bareItems[0].ep == 1)
        #expect(bareItems[3].ep == 0)
        #expect(bareItems[3].isDatedOnly)

        // Day-grouped editions and unparseable rest items
        let onlyDates = EpisodeParser.parse([ep("2026-11-28"), ep("2026-11-21")])
        #expect(EpisodeParser.read(onlyDates).layout == .grouped)

        let datedWithExtra = EpisodeParser.parse([ep("2026-11-28"), ep("2026-11-21"), ep("预告片")])
        #expect(EpisodeParser.read(datedWithExtra).layout == .list)
        let (dayEditions, dayRest) = EpisodeParser.editions(datedWithExtra)
        #expect(dayEditions.count == 2)
        #expect(dayEditions[0].id == 20261128)
        #expect(dayEditions[0].numberLabel.isEmpty)
        #expect(dayEditions[0].days == [fullDate])
        #expect(!dayEditions[0].isTelling)
        #expect(dayRest.count == 1)

        // Read layouts for empty, topic list and non-continuous multi-version
        #expect(EpisodeParser.read([]).layout == .grid)
        let topicList = EpisodeParser.parse([
            ep("第1期 失物招领处的秘密"),
            ep("第2期 深夜食堂故事集"),
            ep("第3期 周末露营大挑战"),
        ])
        #expect(EpisodeParser.read(topicList).layout == .list)
        #expect(EpisodeParser.read(topicList).hasTopics)
        #expect(topicList[0].title == "失物招领处的秘密")
        #expect(topicList[0].subject() == "失物招领处的秘密")

        let multiVersion = EpisodeParser.parse([
            ep("第1期 上 正片"),
            ep("第1期 下 纯享"),
            ep("第2期 上 正片"),
        ])
        #expect(EpisodeParser.read(multiVersion).layout == .grouped)
        #expect(EpisodeParser.runs(multiVersion) == false)
        #expect(EpisodeParser.runs([]) == false)
        #expect(EpisodeParser.segments(maxEP: 0).isEmpty)
        #expect(EpisodeParser.segmentOf(ep: 51) == 1)
    }
}
