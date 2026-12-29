import Foundation

/// Selection state for a single episode cell or row on the Title page and player.
public enum EpisodePickerState: Sendable, Hashable {
    case ahead
    case seen
    case here
    case missing
}

/// One page range in a long `Edition grid`.
public struct EpisodeEditionPage: Sendable, Hashable, Identifiable {
    public let id: Int
    public let first: EpisodeEdition
    public let last: EpisodeEdition
    public let label: String

    public init(id: Int, first: EpisodeEdition, last: EpisodeEdition, label: String) {
        self.id = id
        self.first = first
        self.last = last
        self.label = label
    }
}

/// Groups parsed episodes into editions (by issue number, or by air date when unnumbered),
/// tracking the opened edition and visible page window. Mirrors desktop `picker.Shelf`.
public struct EpisodeShelf: Sendable, Hashable {
    /// Four rows of nine columns at desktop width.
    public static let defaultPageSize = 36

    public let all: [EpisodeEdition]
    public let rest: [EpisodeItem]
    public let singles: Bool
    public let pageSize: Int
    public let activeIndex: Int

    public init(
        all: [EpisodeEdition],
        rest: [EpisodeItem],
        singles: Bool,
        pageSize: Int = EpisodeShelf.defaultPageSize,
        activeIndex: Int = 0
    ) {
        self.all = all
        self.rest = rest
        self.singles = singles
        self.pageSize = max(pageSize, 1)
        self.activeIndex = all.isEmpty ? 0 : min(max(activeIndex, 0), all.count - 1)
    }

    public static func shelve(
        items: [EpisodeItem],
        pageSize: Int = defaultPageSize,
        chosenID: Int = 0,
        currentIndex: Int = -1,
        flipped: Bool = false
    ) -> EpisodeShelf {
        var (all, rest) = EpisodeParser.editions(items)
        if flipped {
            all.reverse()
        }
        var active = -1
        if chosenID != 0 {
            active = all.firstIndex { $0.id == chosenID } ?? -1
        }
        if active < 0 && currentIndex >= 0 {
            active = all.firstIndex { edition in
                edition.items.contains { $0.index == currentIndex }
            } ?? -1
        }
        if active < 0 {
            active = 0
        }
        return EpisodeShelf(
            all: all,
            rest: rest,
            singles: EpisodeParser.singles(all),
            pageSize: pageSize,
            activeIndex: active
        )
    }

    public var open: EpisodeEdition? {
        guard activeIndex < all.count else { return nil }
        return all[activeIndex]
    }

    public var page: [EpisodeEdition] {
        guard !all.isEmpty else { return [] }
        let start = (activeIndex / pageSize) * pageSize
        let end = min(start + pageSize, all.count)
        return Array(all[start..<end])
    }

    public var activePageID: Int {
        page.first?.id ?? 0
    }

    public var pages: [EpisodeEditionPage] {
        guard !all.isEmpty else { return [] }
        var result: [EpisodeEditionPage] = []
        var start = 0
        while start < all.count {
            let end = min(start + pageSize, all.count)
            let first = all[start]
            let last = all[end - 1]
            result.append(EpisodeEditionPage(
                id: first.id,
                first: first,
                last: last,
                label: Self.spanLabel(from: first, to: last)
            ))
            start = end
        }
        return result
    }

    public func find(id: Int) -> EpisodeEdition? {
        all.first { $0.id == id }
    }

    public func state(
        of edition: EpisodeEdition,
        stateForItem: (EpisodeItem) -> EpisodePickerState
    ) -> EpisodePickerState {
        guard let first = edition.items.first else {
            return .ahead
        }
        if singles {
            return stateForItem(first)
        }
        if open?.id == edition.id {
            return .here
        }
        if Self.isThrough(edition, stateForItem: stateForItem) {
            return .seen
        }
        return .ahead
    }

    /// True when the viewer has finished every full cut in an edition,
    /// or every item when the edition has no main cut.
    public static func isThrough(
        _ edition: EpisodeEdition,
        stateForItem: (EpisodeItem) -> EpisodePickerState
    ) -> Bool {
        guard !edition.items.isEmpty else { return false }
        let hasMain = edition.items.contains { $0.kind == .main }
        return !edition.items.contains { item in
            (!hasMain || item.kind == .main) && stateForItem(item) != .seen
        }
    }

    /// Text displayed inside an edition grid cell: primary number or month-day,
    /// and subtle secondary day or year underneath.
    public static func cellWords(for edition: EpisodeEdition) -> (main: String, under: String) {
        if edition.ep == 0 {
            guard let day = edition.day else {
                return ("", "")
            }
            let main = String(format: "%02d-%02d", day.month, day.day)
            let under = day.year > 1 ? String(format: "%04d", day.year) : ""
            return (main, under)
        }
        let under: String
        if let firstDay = edition.days.first {
            under = String(format: "%02d-%02d", firstDay.month, firstDay.day)
        } else {
            under = ""
        }
        return (edition.numberLabel, under)
    }

    public static func spanLabel(from first: EpisodeEdition, to last: EpisodeEdition) -> String {
        let fromText = edgeLabel(for: first)
        let toText = edgeLabel(for: last)
        if fromText == toText {
            return fromText
        }
        return "\(fromText) \u{2013} \(toText)"
    }

    private static func edgeLabel(for edition: EpisodeEdition) -> String {
        if edition.ep > 0 {
            return edition.numberLabel
        }
        guard let day = edition.day else { return "" }
        if day.year > 1 {
            return String(format: "%04d-%02d", day.year, day.month)
        }
        return String(format: "%02d-%02d", day.month, day.day)
    }
}

/// Pure presentation helpers for the Title page shared between UI and offline tests.
public enum EpisodePresentation {
    private static let canonicalKinds: [EpisodeCutKind] = [.main, .pure, .extra, .trailer, .behind]

    /// Variety shows always render as an `Edition grid`, never an `Episode matrix`.
    public static func isNumbered(kind: MediaKind?, items: [EpisodeItem]) -> Bool {
        guard kind != .variety else { return false }
        return EpisodeParser.runs(items)
    }

    /// Picks the episode to resume from, or the first episode, or `-1` if none exist.
    public static func resumeIndex(in episodes: [Episode], progress: WatchProgress?) -> Int {
        guard !episodes.isEmpty else { return -1 }
        guard let progress else { return 0 }
        let matched = episodes.firstIndex { episode in
            episode.id == progress.episode.id
                || (episode.number != 0 && episode.number == progress.episode.number)
        }
        return matched ?? 0
    }

    /// Reports whether an item has been finished directly or passed by later progress.
    public static func isSeen(
        _ item: EpisodeItem,
        watched: [String: WatchEntry],
        progress: WatchProgress?
    ) -> Bool {
        if watched[item.key]?.finished == true {
            return true
        }
        guard let progress else { return false }
        if item.ep > 0 && progress.episode.number > item.ep {
            return true
        }
        if !item.episode.id.isEmpty
            && progress.episode.id == item.episode.id
            && progress.durationSeconds > 0
            && progress.positionSeconds >= progress.durationSeconds
        {
            return true
        }
        return false
    }

    public static func state(
        of item: EpisodeItem,
        selectedIndex: Int,
        watched: [String: WatchEntry],
        progress: WatchProgress?
    ) -> EpisodePickerState {
        if item.index == selectedIndex {
            return .here
        }
        if isSeen(item, watched: watched, progress: progress) {
            return .seen
        }
        return .ahead
    }

    public static func duration(of item: EpisodeItem, watched: [String: WatchEntry]) -> TimeInterval {
        if item.durationSeconds > 0 {
            return item.durationSeconds
        }
        return watched[item.key]?.durationSeconds ?? 0
    }

    /// Numbered episodes within the selected 50-episode segment, respecting sort order.
    public static func run(items: [EpisodeItem], segmentIndex: Int, flipped: Bool) -> [EpisodeItem] {
        let all = EpisodeParser.numbered(items)
        let segments = EpisodeParser.segments(maxEP: EpisodeParser.maxEP(all))
        var result: [EpisodeItem] = []
        if !segments.isEmpty {
            let safeIndex = min(max(segmentIndex, 0), segments.count - 1)
            let segment = segments[safeIndex]
            result = all.filter { $0.ep >= segment.from && $0.ep <= segment.to }
        }
        if flipped {
            result.reverse()
        }
        return result
    }

    public static func specials(in items: [EpisodeItem]) -> [EpisodeItem] {
        items.filter { $0.ep <= 0 }
    }

    public static func availableKinds(in items: [EpisodeItem]) -> [EpisodeCutKind] {
        canonicalKinds.filter { kind in
            items.contains { $0.kind == kind }
        }
    }

    public static func filter(items: [EpisodeItem], kind: EpisodeCutKind?) -> [EpisodeItem] {
        guard let kind else { return items }
        return items.filter { $0.kind == kind }
    }

    /// Reports whether items sharing the same issue number span multiple air dates.
    public static func isSpread(_ item: EpisodeItem, in items: [EpisodeItem]) -> Bool {
        guard item.ep > 0, let day = item.airDate else { return false }
        return items.contains { other in
            other.ep == item.ep && other.airDate != nil && other.airDate != day
        }
    }

    public static func formatClock(_ seconds: TimeInterval) -> String {
        guard seconds.isFinite && seconds > 0 else { return "" }
        let total = Int(seconds.rounded(.towardZero))
        let hours = total / 3600
        let minutes = (total % 3600) / 60
        let secs = total % 60
        if hours > 0 {
            return String(format: "%d:%02d:%02d", hours, minutes, secs)
        }
        return String(format: "%d:%02d", minutes, secs)
    }

    /// Prefers structured credited members, falling back to plain name strings.
    public static func members(credited: [CastMember], names: [String]) -> [CastMember] {
        if !credited.isEmpty {
            return credited
        }
        return names.compactMap { name in
            name.isEmpty ? nil : CastMember(name: name)
        }
    }

    /// Seeds a `MediaDetail` immediately from list-card data while full detail loads.
    public static func detail(from card: MediaCard) -> MediaDetail {
        MediaDetail(
            ref: card.ref,
            title: card.title,
            kind: card.kind,
            year: card.year,
            area: card.area,
            tags: card.tags,
            overview: card.overview,
            posterURL: card.posterURL,
            backdropURL: card.backdropURL,
            remarks: card.remarks
        )
    }
}
