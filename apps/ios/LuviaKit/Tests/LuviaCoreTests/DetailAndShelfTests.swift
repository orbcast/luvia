import Foundation
import LuviaCore
import Testing

@Suite("Detail Presentation & Episode Shelf")
struct DetailAndShelfTests {
    private let ref = MediaRef(source: "demo", id: "title-1")

    private func ep(
        _ id: String,
        title: String,
        number: Int = 0,
        durationSeconds: TimeInterval = 0
    ) -> Episode {
        Episode(
            media: ref,
            id: id,
            number: number,
            title: title,
            durationSeconds: durationSeconds
        )
    }

    // MARK: - 1. Variety show (always Edition grid)

    @Test("Variety show always uses Edition grid even when episodes are numbered continuously")
    func varietyNeverUsesEpisodeMatrix() {
        let list = (1...12).map { ep("v-\($0)", title: "第\($0)期", number: $0) }
        let items = EpisodeParser.parse(list)
        #expect(EpisodeParser.runs(items) == true)
        #expect(EpisodePresentation.isNumbered(kind: .variety, items: items) == false)
        #expect(EpisodePresentation.isNumbered(kind: .series, items: items) == true)
    }

    @Test("Variety editions group cuts, paginate past 36, flip order, and track through state")
    func varietyShelfGroupingPaginationAndThrough() {
        var list: [Episode] = []
        for issue in 1...40 {
            list.append(ep("e\(issue)-m", title: "2026-01-\(String(format: "%02d", min(issue, 28))) 第\(issue)期 正片"))
            list.append(ep("e\(issue)-p", title: "2026-01-\(String(format: "%02d", min(issue, 28))) 第\(issue)期 纯享"))
        }
        list.append(ep("sp-1", title: "先导特辑"))

        let items = EpisodeParser.parse(list)
        let shelf = EpisodeShelf.shelve(items: items, chosenID: 0, currentIndex: 0, flipped: false)
        #expect(shelf.all.count == 40)
        #expect(shelf.rest.count == 1)
        #expect(shelf.singles == false)
        #expect(shelf.page.count == 4)
        #expect(shelf.pages.count == 2)
        #expect(shelf.pages[0].label == "40 \u{2013} 5")
        #expect(shelf.pages[1].label == "4 \u{2013} 1")
        #expect(shelf.open?.ep == 1)
        // activeIndex points to issue 1 (index 39), so active page is the second page.
        #expect(shelf.page.first?.ep == 4)

        let flipped = EpisodeShelf.shelve(items: items, chosenID: 39, currentIndex: -1, flipped: true)
        #expect(flipped.all.first?.ep == 1)
        #expect(flipped.open?.ep == 39)
        #expect(flipped.find(id: 999) == nil)

        // Marking only the main cut seen counts the edition as through/seen.
        let issue40 = shelf.find(id: 40)!
        let mainItem = issue40.items.first { $0.kind == .main }!
        let seenState = shelf.state(of: issue40) { item in
            item.index == mainItem.index ? .seen : .ahead
        }
        #expect(seenState == .seen)
        #expect(EpisodeShelf.isThrough(issue40) { _ in .ahead } == false)

        let words = EpisodeShelf.cellWords(for: issue40)
        #expect(words.main == "40")
        #expect(words.under == "01-28")
    }

    @Test("Variety cut filtering and multi-day spread detection")
    func varietyCutFilteringAndSpread() {
        let items = EpisodeParser.parse([
            ep("1", title: "2026-11-01 第8期 上 正片"),
            ep("2", title: "2026-11-02 第8期 下 纯享"),
            ep("3", title: "2026-11-02 第8期 彩蛋"),
            ep("4", title: "2026-11-03 第9期 预告"),
            ep("5", title: "2026-11-04 第9期 花絮"),
        ])
        let kinds = EpisodePresentation.availableKinds(in: items)
        #expect(kinds == [.main, .pure, .extra, .trailer, .behind])
        let pureOnly = EpisodePresentation.filter(items: items, kind: .pure)
        #expect(pureOnly.count == 1)
        #expect(EpisodePresentation.filter(items: items, kind: nil).count == 5)
        #expect(EpisodePresentation.isSpread(items[0], in: items) == true)
        #expect(EpisodePresentation.isSpread(items[3], in: items) == true)
    }

    // MARK: - 2. Continuous series

    @Test("Continuous series uses Episode matrix, resume index, seen progression, and flip")
    func continuousSeriesMatrixAndResume() {
        let list = (1...16).map { ep("s-\($0)", title: "第\($0)集", number: $0, durationSeconds: 2700) }
        let items = EpisodeParser.parse(list)
        #expect(EpisodePresentation.isNumbered(kind: .series, items: items) == true)

        let progress = WatchProgress(
            media: ref,
            title: "Series",
            episode: list[4], // episode 5
            positionSeconds: 900,
            durationSeconds: 2700
        )
        let resume = EpisodePresentation.resumeIndex(in: list, progress: progress)
        #expect(resume == 4)

        let watched: [String: WatchEntry] = [
            items[7].key: WatchEntry(durationSeconds: 2680, finished: true),
        ]
        #expect(EpisodePresentation.state(of: items[4], selectedIndex: resume, watched: watched, progress: progress) == .here)
        #expect(EpisodePresentation.state(of: items[1], selectedIndex: resume, watched: watched, progress: progress) == .seen)
        #expect(EpisodePresentation.state(of: items[7], selectedIndex: resume, watched: watched, progress: progress) == .seen)
        #expect(EpisodePresentation.state(of: items[9], selectedIndex: resume, watched: watched, progress: progress) == .ahead)

        let forward = EpisodePresentation.run(items: items, segmentIndex: 0, flipped: false)
        let reversed = EpisodePresentation.run(items: items, segmentIndex: 0, flipped: true)
        #expect(forward.first?.ep == 1 && forward.last?.ep == 16)
        #expect(reversed.first?.ep == 16 && reversed.last?.ep == 1)

        // Exact end progress marks the episode seen.
        let finishedProgress = WatchProgress(
            media: ref,
            title: "Series",
            episode: list[10],
            positionSeconds: 2700,
            durationSeconds: 2700
        )
        #expect(EpisodePresentation.isSeen(items[10], watched: [:], progress: finishedProgress) == true)
    }

    // MARK: - 3. Long series (100+ episodes)

    @Test("Long series segments into 50-episode windows and keeps specials separate")
    func longSeriesSegments() {
        var list = (1...125).map { ep("l-\($0)", title: "第\($0)集", number: $0) }
        list.append(ep("l-sp", title: "总集篇特别版"))
        let items = EpisodeParser.parse(list)

        #expect(EpisodePresentation.isNumbered(kind: .anime, items: items) == true)
        let segments = EpisodeParser.segments(maxEP: EpisodeParser.maxEP(items))
        #expect(segments.map(\.description) == ["1-50", "51-100", "101-125"])

        let segIndex = EpisodeParser.segmentOf(ep: 108)
        #expect(segIndex == 2)
        let window = EpisodePresentation.run(items: items, segmentIndex: segIndex, flipped: false)
        #expect(window.count == 25)
        #expect(window.first?.ep == 101 && window.last?.ep == 125)

        let clamped = EpisodePresentation.run(items: items, segmentIndex: 99, flipped: false)
        #expect(clamped.count == 25)

        let specials = EpisodePresentation.specials(in: items)
        #expect(specials.count == 1)
        #expect(specials[0].raw == "总集篇特别版")
    }

    // MARK: - 4. Unnumbered specials & dated single editions

    @Test("Unnumbered specials and dated-only items group cleanly without inventing numbers")
    func unnumberedSpecialsAndDatedEditions() {
        let specialsOnly = EpisodeParser.parse([
            ep("sp-a", title: "幕后访谈"),
            ep("sp-b", title: "导演特辑"),
        ])
        #expect(EpisodePresentation.isNumbered(kind: .movie, items: specialsOnly) == false)
        let emptyShelf = EpisodeShelf.shelve(items: specialsOnly)
        #expect(emptyShelf.all.isEmpty)
        #expect(emptyShelf.rest.count == 2)
        #expect(emptyShelf.open == nil)
        #expect(emptyShelf.page.isEmpty)
        #expect(emptyShelf.pages.isEmpty)

        let dated = EpisodeParser.parse([
            ep("d1", title: "2026-05-01"),
            ep("d2", title: "2026-05-08"),
            ep("d3", title: "2026-05-15"),
        ])
        let datedShelf = EpisodeShelf.shelve(items: dated)
        #expect(datedShelf.all.count == 3)
        #expect(datedShelf.singles == true)
        let firstWords = EpisodeShelf.cellWords(for: datedShelf.all[0])
        #expect(firstWords.main == "05-15")
        #expect(firstWords.under == "2026")
        #expect(EpisodeShelf.spanLabel(from: datedShelf.all[0], to: datedShelf.all[2]) == "2026-05")

        let noYear = EpisodeEdition(
            ep: 0,
            day: EpisodeDate(year: 0, month: 11, day: 28),
            items: []
        )
        let noYearWords = EpisodeShelf.cellWords(for: noYear)
        #expect(noYearWords.main == "11-28")
        #expect(noYearWords.under == "")
        #expect(EpisodeShelf.spanLabel(from: noYear, to: noYear) == "11-28")
    }

    // MARK: - 5. Missing / gapped episodes

    @Test("Small missing gap remains numbered while huge gap or mismatched number falls back")
    func missingAndGappedEpisodes() {
        let smallGap = EpisodeParser.parse([
            ep("g1", title: "第1集", number: 1),
            ep("g2", title: "第2集", number: 2),
            ep("g4", title: "第4集", number: 4),
            ep("g5", title: "第5集", number: 5),
        ])
        #expect(EpisodePresentation.isNumbered(kind: .series, items: smallGap) == true)
        let runItems = EpisodePresentation.run(items: smallGap, segmentIndex: 0, flipped: false)
        #expect(runItems.map(\.ep) == [1, 2, 4, 5])

        let hugeGap = EpisodeParser.parse([
            ep("h1", title: "第1集", number: 1),
            ep("h2", title: "第40集", number: 40),
        ])
        #expect(EpisodePresentation.isNumbered(kind: .series, items: hugeGap) == false)

        let mismatched = EpisodeParser.parse([
            ep("m1", title: "第2集", number: 99),
        ])
        #expect(EpisodePresentation.isNumbered(kind: .series, items: mismatched) == false)

        let duplicates = EpisodeParser.parse([
            ep("d1", title: "第1集"),
            ep("d2", title: "第1集"),
        ])
        #expect(EpisodePresentation.isNumbered(kind: .series, items: duplicates) == false)
    }

    // MARK: - Helpers & WatchLogStore.setFinished

    @Test("Presentation helpers format durations, members, and card seed detail")
    func presentationHelpers() {
        #expect(EpisodePresentation.formatClock(0) == "")
        #expect(EpisodePresentation.formatClock(-5) == "")
        #expect(EpisodePresentation.formatClock(75) == "1:15")
        #expect(EpisodePresentation.formatClock(3725) == "1:02:05")

        let fallbackMembers = EpisodePresentation.members(credited: [], names: ["Alice", "", "Bob"])
        #expect(fallbackMembers.map(\.name) == ["Alice", "Bob"])

        let credited = [CastMember(name: "Carol", role: "Lead")]
        #expect(EpisodePresentation.members(credited: credited, names: ["Alice"]) == credited)

        let card = MediaCard(
            ref: ref,
            title: "Sample",
            kind: .series,
            year: 2026,
            area: "JP",
            tags: ["Sci-Fi"],
            remarks: "12 eps",
            overview: "Plot",
            posterURL: "https://cdn.example/p.jpg",
            backdropURL: "https://cdn.example/b.jpg"
        )
        let seeded = EpisodePresentation.detail(from: card)
        #expect(seeded.ref == ref)
        #expect(seeded.title == "Sample")
        #expect(seeded.kind == .series)
        #expect(seeded.posterURL == card.posterURL)
        #expect(seeded.backdropURL == card.backdropURL)

        let item = EpisodeParser.parse([ep("x", title: "第1集", durationSeconds: 0)])[0]
        #expect(EpisodePresentation.duration(of: item, watched: [item.key: WatchEntry(durationSeconds: 180)]) == 180)
        #expect(EpisodePresentation.resumeIndex(in: [], progress: nil) == -1)
    }

    @Test("WatchLogStore toggles finished marks and preserves duration entries")
    func watchLogSetFinished() async throws {
        let tempDir = FileManager.default.temporaryDirectory.appendingPathComponent("luvia-toggle-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: tempDir) }
        let fileURL = tempDir.appendingPathComponent("watchlog.json")

        let log = WatchLogStore(fileURL: fileURL)
        let keyNoDuration = EpisodeParser.key(ep: 1, part: .none, kind: .main)
        let keyWithDuration = EpisodeParser.key(ep: 2, part: .none, kind: .main)

        #expect(try await log.setFinished(true, ref: ref, key: keyNoDuration) == true)
        #expect(try await log.setFinished(true, ref: ref, key: keyWithDuration, durationSeconds: 1500) == true)
        #expect(try await log.setFinished(false, ref: ref, key: keyNoDuration) == true)
        #expect(try await log.setFinished(false, ref: ref, key: keyNoDuration) == false)
        #expect(try await log.setFinished(false, ref: ref, key: keyWithDuration) == true)

        let reopened = WatchLogStore(fileURL: fileURL)
        let seen = await reopened.seen(for: ref)
        #expect(seen[keyNoDuration] == nil)
        #expect(seen[keyWithDuration]?.finished == false)
        #expect(seen[keyWithDuration]?.durationSeconds == 1500)
    }
}
