import Foundation

public enum EpisodePart: Int, Sendable, Hashable {
    case none = 0
    case top = 1
    case middle = 2
    case bottom = 3
}

public enum EpisodeCutKind: Int, Sendable, Hashable {
    case main = 0
    case pure = 1
    case extra = 2
    case trailer = 3
    case behind = 4
}

public struct EpisodeDate: Sendable, Hashable, Comparable {
    /// Year `0` means the upstream omitted the year (e.g. `"11-28"`).
    public var year: Int
    public var month: Int
    public var day: Int

    public init(year: Int, month: Int, day: Int) {
        self.year = year
        self.month = month
        self.day = day
    }

    public var formatted: String {
        if year == 0 {
            return String(format: "%02d-%02d", month, day)
        }
        return String(format: "%04d-%02d-%02d", year, month, day)
    }

    public static func < (lhs: EpisodeDate, rhs: EpisodeDate) -> Bool {
        if lhs.year != rhs.year { return lhs.year < rhs.year }
        if lhs.month != rhs.month { return lhs.month < rhs.month }
        return lhs.day < rhs.day
    }
}

public struct EpisodeItem: Sendable, Hashable {
    public var index: Int
    public var episode: Episode
    public var ep: Int
    public var part: EpisodePart
    public var kind: EpisodeCutKind
    public var topic: String
    public var airDate: EpisodeDate?
    public var durationSeconds: TimeInterval
    public var raw: String

    public init(
        index: Int,
        episode: Episode,
        ep: Int,
        part: EpisodePart,
        kind: EpisodeCutKind,
        topic: String,
        airDate: EpisodeDate?,
        durationSeconds: TimeInterval,
        raw: String
    ) {
        self.index = index
        self.episode = episode
        self.ep = ep
        self.part = part
        self.kind = kind
        self.topic = topic
        self.airDate = airDate
        self.durationSeconds = durationSeconds
        self.raw = raw
    }

    public var title: String {
        topic.isEmpty ? raw : topic
    }

    public var key: String {
        EpisodeParser.key(ep: ep, part: part, kind: kind)
    }

    public var isDatedOnly: Bool {
        let (_, rest, ok) = EpisodeParser.takeDate(EpisodeParser.unissued(raw))
        return ok && ep <= 0 && rest.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    public func subject(excluding cut: String = "") -> String {
        let rawTrimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        var name = topic.trimmingCharacters(in: .whitespacesAndNewlines)
        if name.isEmpty { name = rawTrimmed }
        name = EpisodeParser.stripSubjectDate(name)
        name = EpisodeParser.stripSubjectIssue(name)
        if !cut.isEmpty {
            let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed.hasPrefix(cut) {
                name = String(trimmed.dropFirst(cut.count))
            } else {
                name = trimmed
            }
        }
        name = EpisodeParser.trimCharacters(name, from: EpisodeParser.cutMarks)
        if name.isEmpty || name == cut {
            return ""
        }
        if name == rawTrimmed && EpisodeParser.matchesOnlyDate(rawTrimmed) {
            return ""
        }
        return name
    }

    fileprivate var runSpan: String {
        EpisodeParser.matchRunOnly(topic)
    }
}

public struct ParsedEpisodeTitle: Sendable, Hashable {
    public var ep: Int
    public var spanEnd: Int
    public var part: EpisodePart
    public var kind: EpisodeCutKind
    public var topic: String
    public var airDate: EpisodeDate?
}

public struct EpisodeSegment: Sendable, Hashable, CustomStringConvertible {
    public var from: Int
    public var to: Int

    public init(from: Int, to: Int) {
        self.from = from
        self.to = to
    }

    public var description: String {
        from == to ? "\(from)" : "\(from)-\(to)"
    }
}

public struct EpisodeEdition: Sendable, Hashable {
    public var ep: Int
    public var day: EpisodeDate?
    public var items: [EpisodeItem]

    public init(ep: Int, day: EpisodeDate? = nil, items: [EpisodeItem] = []) {
        self.ep = ep
        self.day = day
        self.items = items
    }

    public var id: Int {
        if ep > 0 { return ep }
        guard let day else { return 0 }
        return (day.year * 100 + day.month) * 100 + day.day
    }

    public var numberLabel: String {
        if ep == 0 { return "" }
        if items.count == 1 {
            let span = items[0].runSpan
            if !span.isEmpty { return span }
        }
        return String(ep)
    }

    public var days: [EpisodeDate] {
        var unique: [EpisodeDate] = []
        for item in items {
            if let date = item.airDate, !unique.contains(date) {
                unique.append(date)
            }
        }
        return unique.sorted()
    }

    public var isTelling: Bool {
        items.contains { item in
            !item.topic.isEmpty && !item.isDatedOnly && item.runSpan.isEmpty && !item.subject().isEmpty
        }
    }
}

public enum EpisodeLayout: Sendable, Hashable {
    case grid
    case grouped
    case list
}

public struct EpisodeReading: Sendable, Hashable {
    public var layout: EpisodeLayout
    public var multiVersion: Bool
    public var continuous: Bool
    public var isLong: Bool
    public var hasTopics: Bool
    public var maxEP: Int
}

public enum EpisodeParser {
    public static let segmentSize = 50

    // Unicode-escaped markers matching desktop `episodes.go` to keep literals
    // free of UI copy CJK characters.
    private static let hanDi = "\u{7b2c}"
    private static let hanQi = "\u{671f}"
    private static let hanJi = "\u{96c6}"
    private static let hanHua = "\u{8bdd}"
    private static let hanShang = "\u{4e0a}"
    private static let hanXia = "\u{4e0b}"
    private static let hanZhong = "\u{4e2d}"
    private static let hanZheng = "\u{6b63}\u{7247}"
    private static let hanQuanP = "\u{5168}\u{7247}"
    private static let hanWanZ = "\u{5b8c}\u{6574}\u{7248}"
    private static let hanChunX = "\u{7eaf}\u{4eab}"
    private static let hanJiaG = "\u{52a0}\u{66f4}"
    private static let hanCaiD = "\u{8d85}\u{524d}\u{5f69}\u{86cb}"
    private static let hanCaiD2 = "\u{5f69}\u{86cb}"
    private static let hanXianD = "\u{5148}\u{5bfc}"
    private static let hanYuG = "\u{9884}\u{544a}"
    private static let hanHuaX = "\u{82b1}\u{7d6e}"
    private static let hanTeJi = "\u{7279}\u{8f91}"
    private static let hanFanW = "\u{756a}\u{5916}"
    private static let hanShangJ = "\u{4e0a}\u{96c6}"
    private static let hanXiaJ = "\u{4e0b}\u{96c6}"
    private static let hanJianJi = "\u{526a}\u{8f91}"
    private static let hanZhengP2 = "\u{6b63}\u{5f0f}\u{7247}"

    private static let compactDay = "(?:19|20)\\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\\d|3[01])"

    private static let datePrefixRegex = compile("^\\s*(?:\\d{4}[-./]\\d{1,2}[-./]\\d{1,2}|\(compactDay)\\b|\\d{1,2}[-/.]\\d{1,2})\\s*")
    private static let spanPrefixRegex = compile("\(hanDi)?\\s*(\\d+)\\s*[-~\u{2013}\u{2014}]\\s*(\\d+)\\s*[\(hanQi)\(hanJi)\(hanHua)]?")
    private static let issuePrefixRegex = compile("\(hanDi)\\s*(\\d+)\\s*[\(hanQi)\(hanJi)\(hanHua)]")
    private static let seasonEpisodeRegex = compile("(?i)\\bS\\s*\\d+\\s*E\\s*(\\d+)")
    private static let episodePrefixRegex = compile("(?i)(?:^|[^A-Za-z])E\\s*P?\\s*(\\d+)")
    private static let bareEpisodeRegex = compile("^\\s*(\\d{1,4})\\s*([\(hanQi)\(hanJi)\(hanHua)]?)\\s*$")
    private static let releaseNameRegex = compile("(?i)[. _-](?:\\d{3,4}p|web-?dl|web-?rip|blu-?ray|hdtv|[xh]\\.?26[45]|hevc)(?:[. _-]|$)")
    private static let dayIssueRegex = compile("^\\s*(?:\(hanDi)\\s*)?(\(compactDay))\\s*[\(hanQi)\(hanJi)\(hanHua)]")
    private static let onlySpanRegex = compile("^\\s*\\d+\\s*[-~\u{2013}\u{2014}]\\s*\\d+\\s*$")
    private static let partPrefixRegex = compile("^\\s*[.\u{00b7}\u{3001},:-]*\\s*([\(hanShang)\(hanXia)\(hanZhong)])")
    private static let runOnlyRegex = compile("^\\s*(?:\(hanDi)\\s*)?(\\d+)\\s*[-~\u{2013}]\\s*(\\d+)\\s*[\(hanQi)\(hanJi)\(hanHua)]?\\s*$")
    private static let subjectDateRegex = compile("^\\s*\\d{4}[-./]?\\d{1,2}[-./]?\\d{1,2}\\s*")
    private static let subjectIssueRegex = compile("^\\s*(?:\(hanDi)\\s*)?\\d+\\s*[\(hanQi)\(hanJi)\(hanHua)][\\s\u{00b7}\u{3001},:-]*")
    private static let onlyDateRegex = compile("^\\d{6,8}$")

    private static let punctCJK = "\u{00b7}\u{3001}\u{2014}\u{3008}\u{3009}\u{3010}\u{3011}\u{ff08}\u{ff09}\u{ff0c}\u{ff1a}\u{ff1b}\u{3002}\u{201c}\u{201d}"
    private static let trimCutSet = Set(".,:;\"'`-_/\\()[]{}" + punctCJK)
    private static let nameEndsSet = Set(" \t.,:;-_\u{00b7}\u{3001}\u{ff0c}\u{ff1a}")
    fileprivate static let cutMarks = Set(" -\u{00b7}\u{3001}\u{ff0c}")

    private static let kindWords: [(String, EpisodeCutKind)] = [
        (hanCaiD, .extra),
        (hanWanZ, .main),
        (hanZhengP2, .main),
        (hanTeJi, .extra),
        (hanHuaX, .behind),
        (hanXianD, .trailer),
        (hanYuG, .trailer),
        (hanCaiD2, .extra),
        (hanJiaG, .extra),
        (hanChunX, .pure),
        (hanQuanP, .main),
        (hanZheng, .main),
        (hanFanW, .extra),
        (hanJianJi, .behind),
    ]

    private static let genericTopics: Set<String> = [
        hanZheng, hanChunX, hanFanW, hanYuG, hanHuaX,
        hanShangJ + hanWanZ, hanXiaJ + hanWanZ, hanJiaG, hanXianD,
    ]

    public static func key(ep: Int, part: EpisodePart, kind: EpisodeCutKind) -> String {
        "\(ep):\(part.rawValue):\(kind.rawValue)"
    }

    public static func parseTitle(_ name: String) -> ParsedEpisodeTitle {
        let raw = unissued(name.trimmingCharacters(in: .whitespacesAndNewlines))
        var out = ParsedEpisodeTitle(ep: 0, spanEnd: 0, part: .none, kind: .main, topic: "", airDate: nil)
        var rest = raw

        let (date, afterDate, hasDate) = takeDate(rest)
        if hasDate {
            out.airDate = date
            rest = afterDate
        }

        if let (ep, spanEnd, afterNum) = takeNumber(rest) {
            out.ep = ep
            out.spanEnd = spanEnd
            rest = afterNum
        }

        if let (part, afterPart) = takePart(rest) {
            out.part = part
            let trimmedAfter = afterPart.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmedAfter.hasPrefix(hanJi) {
                rest = String(trimmedAfter.dropFirst(hanJi.count))
            } else {
                rest = trimmedAfter
            }
        }

        let (topic, kind) = takeKind(rest)
        out.topic = topic
        out.kind = kind

        if out.ep > 0 && matches(releaseNameRegex, in: rest) {
            out.topic = ""
        }
        if out.ep == 0 {
            out.topic = raw
            out.part = .none
        }
        return out
    }

    public static func parse(_ list: [Episode]) -> [EpisodeItem] {
        let hasStandaloneSpan = list.contains { episode in
            let (_, _, isDate) = takeDate(episode.title)
            return matches(onlySpanRegex, in: episode.title) && !isDate
        }

        var items: [EpisodeItem] = []
        items.reserveCapacity(list.count)
        for (index, episode) in list.enumerated() {
            var title = episode.title
            if hasStandaloneSpan && matches(onlySpanRegex, in: title) {
                title = hanDi + title.trimmingCharacters(in: .whitespacesAndNewlines) + hanJi
            }
            var parsed = parseTitle(title)
            if parsed.spanEnd > 0 && parsed.topic.isEmpty {
                parsed.topic = episode.title.trimmingCharacters(in: .whitespacesAndNewlines)
            }
            if let bare = bareNumber(title, listCount: list.count),
               parsed.ep == 0,
               episode.number == 0 || episode.number == bare
            {
                parsed.ep = bare
                parsed.topic = ""
            }
            if parsed.ep == 0 && episode.number > 0 && !matches(onlyDateRegex, in: String(episode.number)) {
                parsed.ep = episode.number
                parsed.topic = episode.title.trimmingCharacters(in: .whitespacesAndNewlines)
            }
            items.append(EpisodeItem(
                index: index,
                episode: episode,
                ep: parsed.ep,
                part: parsed.part,
                kind: parsed.kind,
                topic: parsed.topic,
                airDate: parsed.airDate,
                durationSeconds: episode.durationSeconds,
                raw: episode.title
            ))
        }
        return items
    }

    public static func maxEP(_ items: [EpisodeItem]) -> Int {
        items.reduce(0) { max($0, $1.ep) }
    }

    public static func read(_ items: [EpisodeItem]) -> EpisodeReading {
        let maxIssue = maxEP(items)
        guard !items.isEmpty else {
            return EpisodeReading(layout: .grid, multiVersion: false, continuous: false, isLong: false, hasTopics: false, maxEP: 0)
        }
        var byIssue: [Int: Set<String>] = [:]
        var unique = Set<Int>()
        var numbered = 0
        for item in items where item.ep > 0 {
            numbered += 1
            unique.insert(item.ep)
            byIssue[item.ep, default: []].insert("\(item.part.rawValue):\(item.kind.rawValue)")
        }
        let multiVersion = byIssue.values.contains { $0.count > 1 }
        let continuous = numbered >= 10 && Double(unique.count) >= 0.9 * Double(numbered)
        let isLong = maxIssue >= 100
        let withTopic = items.filter { isTopic($0.topic) }.count
        let hasTopics = Double(withTopic) >= 0.6 * Double(items.count)

        let layout: EpisodeLayout
        if numbered == 0 && !items.contains(where: { !$0.isDatedOnly }) {
            layout = .grouped
        } else if numbered == 0 {
            layout = .list
        } else if continuous && !multiVersion {
            layout = .grid
        } else if !continuous && multiVersion {
            layout = .grouped
        } else if hasTopics {
            layout = .list
        } else if multiVersion {
            layout = .grouped
        } else {
            layout = .grid
        }

        return EpisodeReading(
            layout: layout,
            multiVersion: multiVersion,
            continuous: continuous,
            isLong: isLong,
            hasTopics: hasTopics,
            maxEP: maxIssue
        )
    }

    public static func numbered(_ items: [EpisodeItem]) -> [EpisodeItem] {
        items.filter { $0.ep > 0 }
    }

    public static func runs(_ items: [EpisodeItem]) -> Bool {
        let nums = numbered(items)
        guard !nums.isEmpty else { return false }
        var seen = Set<Int>()
        var low = nums[0].ep
        var high = nums[0].ep
        for item in nums {
            if item.episode.number > 0 && item.episode.number != item.ep {
                return false
            }
            if !seen.insert(item.ep).inserted {
                return false
            }
            low = min(low, item.ep)
            high = max(high, item.ep)
        }
        return high - low + 1 <= nums.count * 2 + 2
    }

    public static func segments(maxEP: Int) -> [EpisodeSegment] {
        guard maxEP > 0 else { return [] }
        var out: [EpisodeSegment] = []
        var from = 1
        while from <= maxEP {
            out.append(EpisodeSegment(from: from, to: min(from + segmentSize - 1, maxEP)))
            from += segmentSize
        }
        return out
    }

    public static func segmentOf(ep: Int) -> Int {
        max(ep - 1, 0) / segmentSize
    }

    public static func editions(_ items: [EpisodeItem]) -> (all: [EpisodeEdition], rest: [EpisodeItem]) {
        let byDay = maxEP(items) == 0
        var all: [EpisodeEdition] = []
        var rest: [EpisodeItem] = []
        var indexByID: [Int: Int] = [:]

        for item in items {
            let ep = max(item.ep, 0)
            let day = byDay ? item.airDate : nil
            if ep == 0 && day == nil {
                rest.append(item)
                continue
            }
            let edition = EpisodeEdition(ep: ep, day: day, items: [])
            let id = edition.id
            if let existing = indexByID[id] {
                all[existing].items.append(item)
            } else {
                indexByID[id] = all.count
                var created = edition
                created.items = [item]
                all.append(created)
            }
        }

        all.sort { lhs, rhs in
            if lhs.ep != rhs.ep { return lhs.ep > rhs.ep }
            switch (lhs.day, rhs.day) {
            case let (l?, r?): return l > r
            case (_?, nil): return true
            default: return false
            }
        }

        for idx in all.indices {
            all[idx].items.sort { lhs, rhs in
                if lhs.kind != rhs.kind { return lhs.kind.rawValue < rhs.kind.rawValue }
                return partRank(lhs.part) < partRank(rhs.part)
            }
        }
        return (all, rest)
    }

    public static func singles(_ editions: [EpisodeEdition]) -> Bool {
        !editions.contains { $0.items.count != 1 }
    }

    public static func match(_ item: EpisodeItem, term: String) -> Bool {
        let needle = normalize(term)
        if needle.isEmpty { return true }
        return normalize(item.topic).contains(needle) || normalize(item.raw).contains(needle)
    }

    public static func normalize(_ text: String) -> String {
        var out = ""
        for scalar in text.unicodeScalars {
            if CharacterSet.whitespacesAndNewlines.contains(scalar) || scalar.value == 0x3000 {
                continue
            }
            if scalar.value >= 0xFF01 && scalar.value <= 0xFF5E,
               let half = UnicodeScalar(scalar.value - 0xFEE0)
            {
                out.append(String(half).lowercased())
            } else {
                out.append(String(scalar).lowercased())
            }
        }
        return out
    }

    // MARK: - Internal Helpers

    fileprivate static func unissued(_ name: String) -> String {
        let range = NSRange(name.startIndex..<name.endIndex, in: name)
        return dayIssueRegex
            .stringByReplacingMatches(in: name, range: range, withTemplate: "$1 ")
            .trimmingCharacters(in: .whitespacesAndNewlines)
    }

    fileprivate static func takeDate(_ name: String) -> (EpisodeDate?, String, Bool) {
        let nsRange = NSRange(name.startIndex..<name.endIndex, in: name)
        guard let match = datePrefixRegex.firstMatch(in: name, range: nsRange),
              let matchedRange = Range(match.range, in: name)
        else {
            return (nil, name, false)
        }
        let text = name[matchedRange].trimmingCharacters(in: .whitespacesAndNewlines)
        guard let date = parseDate(text) else {
            return (nil, name, false)
        }
        let rest = String(name[matchedRange.upperBound...])
        return (date, rest, true)
    }

    private static func parseDate(_ text: String) -> EpisodeDate? {
        let parts = text.split { $0 == "-" || $0 == "." || $0 == "/" }.map(String.init)
        if parts.count == 1 {
            let digits = parts[0]
            guard digits.count == 8,
                  let year = Int(digits.prefix(4)),
                  let month = Int(digits.dropFirst(4).prefix(2)),
                  let day = Int(digits.suffix(2))
            else {
                return nil
            }
            return EpisodeDate(year: year, month: month, day: day)
        }
        let nums = parts.compactMap { Int($0.trimmingCharacters(in: .whitespaces)) }
        guard nums.count == parts.count else { return nil }
        if nums.count == 3 {
            return EpisodeDate(year: nums[0], month: nums[1], day: nums[2])
        }
        if nums.count == 2 {
            guard (1...12).contains(nums[0]), (1...31).contains(nums[1]) else { return nil }
            return EpisodeDate(year: 0, month: nums[0], day: nums[1])
        }
        return nil
    }

    private static func takeNumber(_ name: String) -> (Int, Int, String)? {
        let nsRange = NSRange(name.startIndex..<name.endIndex, in: name)
        if let m = spanPrefixRegex.firstMatch(in: name, range: nsRange),
           let full = Range(m.range, in: name),
           let r1 = Range(m.range(at: 1), in: name),
           let r2 = Range(m.range(at: 2), in: name),
           let first = Int(name[r1]),
           let second = Int(name[r2])
        {
            return (first, second, String(name[full.upperBound...]))
        }
        if let m = issuePrefixRegex.firstMatch(in: name, range: nsRange),
           let full = Range(m.range, in: name),
           let r1 = Range(m.range(at: 1), in: name),
           let ep = Int(name[r1])
        {
            return (ep, 0, String(name[full.upperBound...]))
        }
        if let m = seasonEpisodeRegex.firstMatch(in: name, range: nsRange),
           let full = Range(m.range, in: name),
           let r1 = Range(m.range(at: 1), in: name),
           let ep = Int(name[r1])
        {
            let rest = String(name[..<full.lowerBound]) + " " + String(name[full.upperBound...])
            return (ep, 0, rest)
        }
        if let m = episodePrefixRegex.firstMatch(in: name, range: nsRange),
           let full = Range(m.range, in: name),
           let r1 = Range(m.range(at: 1), in: name),
           let ep = Int(name[r1])
        {
            let rest = String(name[..<full.lowerBound]) + " " + String(name[full.upperBound...])
            return (ep, 0, rest)
        }
        return nil
    }

    private static func takePart(_ name: String) -> (EpisodePart, String)? {
        let nsRange = NSRange(name.startIndex..<name.endIndex, in: name)
        guard let m = partPrefixRegex.firstMatch(in: name, range: nsRange),
              let full = Range(m.range, in: name),
              let r1 = Range(m.range(at: 1), in: name)
        else {
            return nil
        }
        let mark = String(name[r1])
        let rest = String(name[full.upperBound...])
        if mark == hanShang { return (.top, rest) }
        if mark == hanXia { return (.bottom, rest) }
        if mark == hanZhong { return (.middle, rest) }
        return nil
    }

    private static func takeKind(_ name: String) -> (String, EpisodeCutKind) {
        var kind: EpisodeCutKind = .main
        var rest = name.trimmingCharacters(in: .whitespacesAndNewlines)
        var seen = false

        for pass in 0..<2 {
            while true {
                var trimmed = trimCharacters(rest, from: trimCutSet, includeWhitespace: true)
                if let (word, matchedKind) = trailingKindWord(trimmed) {
                    trimmed = String(trimmed.dropLast(word.count)).trimmingCharacters(in: .whitespacesAndNewlines)
                    kind = matchedKind
                    seen = true
                    rest = trimmed
                    continue
                }
                if pass == 1, let (word, matchedKind) = leadingKindWord(trimmed) {
                    trimmed = String(trimmed.dropFirst(word.count)).trimmingCharacters(in: .whitespacesAndNewlines)
                    kind = matchedKind
                    seen = true
                    rest = trimmed
                    continue
                }
                rest = trimmed
                break
            }
        }
        if !seen {
            return (trimCharacters(name, from: nameEndsSet), .main)
        }
        return (rest, kind)
    }

    private static func trailingKindWord(_ text: String) -> (String, EpisodeCutKind)? {
        kindWords.first { text.hasSuffix($0.0) }
    }

    private static func leadingKindWord(_ text: String) -> (String, EpisodeCutKind)? {
        kindWords.first { text.hasPrefix($0.0) }
    }

    private static func bareNumber(_ name: String, listCount: Int) -> Int? {
        let nsRange = NSRange(name.startIndex..<name.endIndex, in: name)
        guard let m = bareEpisodeRegex.firstMatch(in: name, range: nsRange),
              let r1 = Range(m.range(at: 1), in: name),
              let r2 = Range(m.range(at: 2), in: name),
              let n = Int(name[r1]),
              n > 0
        else {
            return nil
        }
        let hasCounter = !name[r2].isEmpty
        return (hasCounter || n <= listCount * 2 + 2) ? n : nil
    }

    private static func isTopic(_ topic: String) -> Bool {
        let trimmed = topic.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !genericTopics.contains(trimmed) else { return false }
        return trimmed.count >= 4
    }

    private static func partRank(_ part: EpisodePart) -> Int {
        switch part {
        case .none: return 0
        case .top: return 1
        case .middle: return 2
        case .bottom: return 3
        }
    }

    fileprivate static func trimCharacters(_ text: String, from set: Set<Character>, includeWhitespace: Bool = false) -> String {
        var chars = Array(text)
        while let first = chars.first, set.contains(first) || (includeWhitespace && first.isWhitespace) {
            chars.removeFirst()
        }
        while let last = chars.last, set.contains(last) || (includeWhitespace && last.isWhitespace) {
            chars.removeLast()
        }
        return String(chars)
    }

    fileprivate static func stripSubjectDate(_ text: String) -> String {
        let range = NSRange(text.startIndex..<text.endIndex, in: text)
        return subjectDateRegex.stringByReplacingMatches(in: text, range: range, withTemplate: "")
    }

    fileprivate static func stripSubjectIssue(_ text: String) -> String {
        let range = NSRange(text.startIndex..<text.endIndex, in: text)
        return subjectIssueRegex.stringByReplacingMatches(in: text, range: range, withTemplate: "")
    }

    fileprivate static func matchesOnlyDate(_ text: String) -> Bool {
        matches(onlyDateRegex, in: text)
    }

    fileprivate static func matchRunOnly(_ text: String) -> String {
        let range = NSRange(text.startIndex..<text.endIndex, in: text)
        guard let m = runOnlyRegex.firstMatch(in: text, range: range),
              let r1 = Range(m.range(at: 1), in: text),
              let r2 = Range(m.range(at: 2), in: text)
        else {
            return ""
        }
        return "\(text[r1])-\(text[r2])"
    }

    private static func matches(_ regex: NSRegularExpression, in text: String) -> Bool {
        let range = NSRange(text.startIndex..<text.endIndex, in: text)
        return regex.firstMatch(in: text, range: range) != nil
    }

    private static func compile(_ pattern: String) -> NSRegularExpression {
        // Patterns are compile-time constants.
        try! NSRegularExpression(pattern: pattern)
    }
}
