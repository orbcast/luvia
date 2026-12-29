import Foundation

/// Matches a show title and episode number against Bilibili's public search,
/// pagelist, and protobuf danmaku segment endpoints (ADR 0015).
public actor BilibiliDanmakuSource: DanmakuSource {
    public struct Candidate: Sendable, Hashable {
        public var bvid: String
        public var title: String
        public var durationSeconds: Int
        public var playCount: Int
        public var uploadedUnix: Int64
        public var parts: Int

        public init(
            bvid: String,
            title: String,
            durationSeconds: Int = 0,
            playCount: Int = 0,
            uploadedUnix: Int64 = 0,
            parts: Int = 0
        ) {
            self.bvid = bvid
            self.title = title
            self.durationSeconds = durationSeconds
            self.playCount = playCount
            self.uploadedUnix = uploadedUnix
            self.parts = parts
        }
    }

    public struct Page: Sendable, Hashable {
        public var cid: Int64
        public var page: Int
        public var part: String
        public var durationSeconds: Int

        public init(cid: Int64, page: Int, part: String, durationSeconds: Int = 0) {
            self.cid = cid
            self.page = page
            self.part = part
            self.durationSeconds = durationSeconds
        }
    }

    private static let searchEndpoint = "https://api.bilibili.com/x/web-interface/wbi/search/type"
    private static let pagesEndpoint = "https://api.bilibili.com/x/player/pagelist"
    private static let segmentsEndpoint = "https://api.bilibili.com/x/v2/dm/web/seg.so"
    private static let browserUA =
        "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
    private static let referer = "https://www.bilibili.com"

    private static let maxBodyBytes = 8 * 1024 * 1024
    private static let maxCandidates = 40
    private static let searchPageSize = 20
    private static let maxSearchPages = 3
    private static let maxCachedPages = 24
    private static let maxSegments = 24
    private static let segmentSpanSeconds = 360
    private static let maxProbes = 5
    private static let maxTries = 5
    private static let seriesRange = 100
    private static let minSharedScalars = 4
    private static let episodeBonus = 1 << 16
    private static let exactNameBonus = 1 << 24

    private let transport: any HTTPTransport
    private let timeoutSeconds: TimeInterval
    private var cache: [Int64: [DanmakuComment]] = [:]
    private var cacheOrder: [Int64] = []

    public init(transport: any HTTPTransport = URLSessionHTTPTransport(), timeoutSeconds: TimeInterval = 15) {
        self.transport = transport
        self.timeoutSeconds = timeoutSeconds
    }

    public func lookup(title: String, episode: Int) async -> (result: DanmakuResult, error: (any Error)?) {
        let query = Self.normalizeTitle(title)
        guard !query.isEmpty else {
            return (DanmakuResult(reason: .noMatch), nil)
        }

        var queries = [query]
        if episode > 0 {
            queries.append("\(query) 第\(episode)集")
            queries.append("\(query)（1-\(Self.seriesRange)）")
        }

        var found: [Candidate] = []
        var anySearchOK = false
        var lastError: (any Error)?

        for one in queries {
            do {
                let hits = try await search(query: one)
                anySearchOK = true
                found = Self.mergeHits(into: found, more: hits)
            } catch {
                lastError = error
            }
        }
        guard anySearchOK else {
            return (DanmakuResult(reason: .failed), lastError)
        }

        let ordered = Self.rankCandidates(found, query: query, episode: episode)
        guard !ordered.isEmpty else {
            return (DanmakuResult(reason: .noMatch), nil)
        }

        let width = min(ordered.count, Self.maxProbes)
        var probes: [(hit: Candidate, pages: [Page]?)] = []
        for idx in 0..<width {
            if let pageList = try? await pages(bvid: ordered[idx].bvid) {
                probes.append((ordered[idx], pageList))
            }
        }
        for hit in ordered[width...] {
            probes.append((hit, nil))
        }

        var reason: DanmakuReason = .noMatch
        for entry in probes.prefix(Self.maxTries) {
            if reason == .noMatch {
                reason = .noEpisode
            }
            let pageList: [Page]
            if let cached = entry.pages {
                pageList = cached
            } else {
                do {
                    pageList = try await pages(bvid: entry.hit.bvid)
                } catch {
                    lastError = error
                    continue
                }
            }
            guard let target = Self.pickPage(pageList, episode: episode) else {
                continue
            }
            do {
                let items = try await comments(cid: target.cid, durationSeconds: target.durationSeconds)
                if items.isEmpty {
                    reason = .empty
                    continue
                }
                return (DanmakuResult(items: items, reason: .ready), nil)
            } catch {
                lastError = error
                reason = .failed
            }
        }
        if reason == .failed, let lastError {
            return (DanmakuResult(reason: .failed), lastError)
        }
        return (DanmakuResult(reason: reason), nil)
    }

    // MARK: - Networking

    private func search(query: String) async throws -> [Candidate] {
        var out: [Candidate] = []
        for page in 1...Self.maxSearchPages {
            do {
                let hits = try await searchPage(query: query, page: page)
                if hits.isEmpty { break }
                out.append(contentsOf: hits)
                if out.count >= Self.maxCandidates { break }
            } catch {
                if page == 1 { throw error }
                break
            }
        }
        return out
    }

    private func searchPage(query: String, page: Int) async throws -> [Candidate] {
        var components = URLComponents(string: Self.searchEndpoint)!
        components.queryItems = [
            URLQueryItem(name: "search_type", value: "video"),
            URLQueryItem(name: "keyword", value: query),
            URLQueryItem(name: "page", value: String(page)),
            URLQueryItem(name: "page_size", value: String(Self.searchPageSize)),
        ]
        guard let url = components.url else { return [] }
        let body = try await fetchBody(url: url)
        struct Payload: Decodable {
            struct DataBlock: Decodable {
                struct Hit: Decodable {
                    let bvid: String?
                    let title: String?
                    let duration: String?
                    let play: Int?
                    let pubdate: Int64?
                    let videos: Int?
                }
                let result: [Hit]?
            }
            let code: Int
            let data: DataBlock?
        }
        let decoded = try JSONDecoder().decode(Payload.self, from: body)
        guard decoded.code == 0 else {
            throw RuleError.invalid("search answered \(decoded.code)")
        }
        var out: [Candidate] = []
        for hit in decoded.data?.result ?? [] {
            guard let bvid = hit.bvid, !bvid.isEmpty else { continue }
            out.append(Candidate(
                bvid: bvid,
                title: Self.stripTags(hit.title ?? ""),
                durationSeconds: Self.clockSeconds(hit.duration ?? ""),
                playCount: hit.play ?? 0,
                uploadedUnix: hit.pubdate ?? 0,
                parts: hit.videos ?? 0
            ))
            if out.count >= Self.maxCandidates { break }
        }
        return out
    }

    private func pages(bvid: String) async throws -> [Page] {
        var components = URLComponents(string: Self.pagesEndpoint)!
        components.queryItems = [URLQueryItem(name: "bvid", value: bvid)]
        guard let url = components.url else { return [] }
        let body = try await fetchBody(url: url)
        struct Payload: Decodable {
            struct Entry: Decodable {
                let cid: Int64
                let page: Int
                let part: String?
                let duration: Int?
            }
            let code: Int
            let data: [Entry]?
        }
        let decoded = try JSONDecoder().decode(Payload.self, from: body)
        guard decoded.code == 0 else {
            throw RuleError.invalid("pagelist answered \(decoded.code)")
        }
        return (decoded.data ?? []).map {
            Page(cid: $0.cid, page: $0.page, part: $0.part ?? "", durationSeconds: $0.duration ?? 0)
        }
    }

    private func comments(cid: Int64, durationSeconds: Int) async throws -> [DanmakuComment] {
        if let hit = cache[cid] {
            return hit
        }
        let reach: Int
        if durationSeconds <= 0 {
            reach = 1
        } else {
            reach = min(Self.maxSegments, max(1, 1 + durationSeconds / Self.segmentSpanSeconds))
        }
        var items: [DanmakuComment] = []
        var partial = false

        for index in 1...reach {
            var components = URLComponents(string: Self.segmentsEndpoint)!
            components.queryItems = [
                URLQueryItem(name: "type", value: "1"),
                URLQueryItem(name: "oid", value: String(cid)),
                URLQueryItem(name: "pid", value: String(cid)),
                URLQueryItem(name: "segment_index", value: String(index)),
            ]
            guard let url = components.url else { break }
            let raw: Data
            let parsed: [RawDanmakuSegmentItem]
            do {
                raw = try await fetchBody(url: url)
                parsed = try DanmakuProtobuf.parseSegments(raw)
            } catch {
                if index > 1 {
                    partial = true
                    break
                }
                throw error
            }
            for entry in parsed where Self.isDrawable(mode: entry.mode) && !entry.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                items.append(DanmakuComment(
                    atSeconds: TimeInterval(entry.progressMs) / 1000.0,
                    text: entry.text,
                    color: entry.color,
                    mode: Int(entry.mode)
                ))
            }
            if parsed.isEmpty {
                break
            }
        }
        items.sort { $0.atSeconds < $1.atSeconds }
        if !partial {
            remember(cid: cid, items: items)
        }
        return items
    }

    private func remember(cid: Int64, items: [DanmakuComment]) {
        guard cache[cid] == nil else { return }
        cache[cid] = items
        cacheOrder.append(cid)
        while cacheOrder.count > Self.maxCachedPages {
            let oldest = cacheOrder.removeFirst()
            cache.removeValue(forKey: oldest)
        }
    }

    private func fetchBody(url: URL) async throws -> Data {
        let request = HTTPRequest(
            method: "GET",
            url: url,
            headers: [
                "User-Agent": Self.browserUA,
                "Referer": Self.referer,
            ],
            body: nil,
            timeout: timeoutSeconds
        )
        let response = try await transport.send(request)
        guard response.statusCode == 200 else {
            throw RuleError.invalid("upstream answered \(response.statusCode)")
        }
        let encoding = response.header("Content-Encoding")?.lowercased() ?? ""
        let decoded: Data
        if encoding.contains("deflate") {
            decoded = try DanmakuProtobuf.decompressDeflate(response.body, maxBytes: Self.maxBodyBytes)
        } else {
            decoded = response.body
        }
        guard decoded.count <= Self.maxBodyBytes else {
            throw RuleError.invalid("response exceeds \(Self.maxBodyBytes) bytes")
        }
        return decoded
    }

    // MARK: - Pure Matching & Ranking Helpers

    public static func isDrawable(mode: Int32) -> Bool {
        mode == 1 || mode == 4 || mode == 5
    }

    public static func mergeHits(into existing: [Candidate], more: [Candidate]) -> [Candidate] {
        var seen = Set(existing.map(\.bvid))
        var out = existing
        for hit in more where seen.insert(hit.bvid).inserted {
            out.append(hit)
        }
        return out
    }

    public static func normalizeTitle(_ title: String) -> String {
        let stripped = stripTags(title)
        var out = ""
        out.reserveCapacity(stripped.count)
        for scalar in stripped.unicodeScalars {
            if CharacterSet.letters.contains(scalar) || CharacterSet.decimalDigits.contains(scalar) {
                out.append(String(scalar).lowercased())
            }
        }
        return out
    }

    public static func stripTags(_ text: String) -> String {
        let noTags = text.replacingOccurrences(of: "<[^>]*>", with: "", options: .regularExpression)
        return noTags
            .replacingOccurrences(of: "&amp;", with: "&")
            .replacingOccurrences(of: "&lt;", with: "<")
            .replacingOccurrences(of: "&gt;", with: ">")
            .replacingOccurrences(of: "&quot;", with: "\"")
            .replacingOccurrences(of: "&#39;", with: "'")
            .replacingOccurrences(of: "&apos;", with: "'")
            .replacingOccurrences(of: "&nbsp;", with: " ")
            .trimmingCharacters(in: .whitespacesAndNewlines)
    }

    public static func clockSeconds(_ text: String) -> Int {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return 0 }
        var total = 0
        for part in trimmed.split(separator: ":") {
            guard let value = Int(part.trimmingCharacters(in: .whitespaces)) else { return 0 }
            total = total * 60 + value
        }
        return total
    }

    public static func titleMatch(name: String, query: String) -> Int {
        guard !name.isEmpty, !query.isEmpty else { return 0 }
        if name == query { return 3 }
        let nameScalars = Array(name.unicodeScalars)
        let queryScalars = Array(query.unicodeScalars)
        let short = nameScalars.count <= queryScalars.count ? nameScalars : queryScalars
        let longString = nameScalars.count <= queryScalars.count ? query : name
        let shortString = nameScalars.count <= queryScalars.count ? name : query
        if short.count >= minSharedScalars && longString.contains(shortString) {
            return 2
        }
        let shared = longestSharedRun(nameScalars, queryScalars)
        if shared >= minSharedScalars && shared * 2 >= short.count {
            return 1
        }
        return 0
    }

    public static func longestSharedRun(_ a: [Unicode.Scalar], _ b: [Unicode.Scalar]) -> Int {
        guard !a.isEmpty, !b.isEmpty else { return 0 }
        var best = 0
        var previous = Array(repeating: 0, count: b.count + 1)
        var current = Array(repeating: 0, count: b.count + 1)
        for i in 1...a.count {
            for j in 1...b.count {
                if a[i - 1] == b[j - 1] {
                    current[j] = previous[j - 1] + 1
                    if current[j] > best { best = current[j] }
                } else {
                    current[j] = 0
                }
            }
            swap(&previous, &current)
        }
        return best
    }

    private static let seriesRegex = try! NSRegularExpression(pattern: "[（(]\\s*(\\d+)\\s*[-–~]\\s*(\\d+)\\s*[）)]")
    private static let partMarkRegex = try! NSRegularExpression(pattern: "第?\\s*(\\d+)\\s*[集话話期]")
    private static let partDateRegex = try! NSRegularExpression(pattern: "\\d{4}[-/.年]\\d{1,2}[-/.月]\\d{1,2}日?")
    private static let partNoiseUnitRegex = try! NSRegularExpression(
        pattern: "\\d+\\s*(?:[kKpP]|fps|分钟|分|小时|秒|季|年|bit)",
        options: [.caseInsensitive]
    )
    private static let partRangeRegex = try! NSRegularExpression(pattern: "(\\d+)\\s*[-–~]\\s*(\\d+)")
    private static let partEpisodeRegex = try! NSRegularExpression(
        pattern: "(?:第\\s*(\\d+)\\s*[集话話期]|ep\\s*(\\d+))",
        options: [.caseInsensitive]
    )
    private static let partNumberRegex = try! NSRegularExpression(pattern: "\\d+")

    public static func namesTheSeries(title: String, query: String) -> Bool {
        let range = NSRange(title.startIndex..., in: title)
        guard seriesRegex.firstMatch(in: title, range: range) != nil else { return false }
        let stripped = seriesRegex.stringByReplacingMatches(in: title, range: range, withTemplate: "")
        return normalizeTitle(stripped) == query
    }

    public static func coversEpisode(title: String, episode: Int) -> Bool {
        let range = NSRange(title.startIndex..., in: title)
        for match in seriesRegex.matches(in: title, range: range) {
            guard let lowRange = Range(match.range(at: 1), in: title),
                  let highRange = Range(match.range(at: 2), in: title),
                  let low = Int(title[lowRange]),
                  let high = Int(title[highRange])
            else { continue }
            if low <= episode && episode <= high { return true }
        }
        return false
    }

    public static func namesTheEpisode(title: String, episode: Int) -> Bool {
        let range = NSRange(title.startIndex..., in: title)
        for match in partMarkRegex.matches(in: title, range: range) {
            if let numRange = Range(match.range(at: 1), in: title), Int(title[numRange]) == episode {
                return true
            }
        }
        return false
    }

    public static func namesAnotherEpisode(title: String, episode: Int) -> Bool {
        let range = NSRange(title.startIndex..., in: title)
        var named = false
        for match in partMarkRegex.matches(in: title, range: range) {
            guard let numRange = Range(match.range(at: 1), in: title),
                  let value = Int(title[numRange])
            else { continue }
            named = true
            if value == episode { return false }
        }
        return named
    }

    public static func rankCandidates(_ hits: [Candidate], query: String, episode: Int, now: Date = Date()) -> [Candidate] {
        var ranked: [(hit: Candidate, score: Int, index: Int)] = []
        for (idx, hit) in hits.enumerated() {
            let strength = titleMatch(name: normalizeTitle(hit.title), query: query)
            guard strength > 0 else { continue }
            var score = strength << 30
            if normalizeTitle(hit.title) == query {
                score += exactNameBonus
            }
            if namesTheSeries(title: hit.title, query: query) {
                score += exactNameBonus << 2
            }
            score += min(hit.durationSeconds / 60, 9999) << 12
            score += min(hit.parts, 200) << 14
            score += min(hit.playCount / 1000, 999) << 4
            score += ageBonus(uploadedUnix: hit.uploadedUnix, now: now)
            if episode > 0 {
                if namesTheSeries(title: hit.title, query: query) && coversEpisode(title: hit.title, episode: episode) {
                    score += exactNameBonus << 1
                } else if namesTheEpisode(title: hit.title, episode: episode) {
                    score += episodeBonus << 2
                } else if namesAnotherEpisode(title: hit.title, episode: episode) {
                    score -= episodeBonus
                }
            }
            ranked.append((hit, score, idx))
        }
        ranked.sort { lhs, rhs in
            if lhs.score != rhs.score { return lhs.score > rhs.score }
            return lhs.index < rhs.index
        }
        return ranked.map(\.hit)
    }

    private static func ageBonus(uploadedUnix: Int64, now: Date) -> Int {
        guard uploadedUnix > 0 else { return 0 }
        let years = min(max(now.timeIntervalSince1970 - Double(uploadedUnix), 0) / (365 * 24 * 3600), 6)
        return Int(years * Double(1 << 10))
    }

    public static func pickPage(_ pages: [Page], episode: Int) -> Page? {
        guard !pages.isEmpty, episode >= 1 else { return nil }
        var labelled = false
        for page in pages {
            let fullRange = NSRange(page.part.startIndex..., in: page.part)
            let noDate = partDateRegex.stringByReplacingMatches(in: page.part, range: fullRange, withTemplate: " ")
            let cleanedRange = NSRange(noDate.startIndex..., in: noDate)
            let cleaned = partNoiseUnitRegex.stringByReplacingMatches(in: noDate, range: cleanedRange, withTemplate: " ")
            let nsRange = NSRange(cleaned.startIndex..., in: cleaned)

            let ranges = partRangeRegex.matches(in: cleaned, range: nsRange)
            if !ranges.isEmpty {
                labelled = true
                for match in ranges {
                    guard let lowR = Range(match.range(at: 1), in: cleaned),
                          let highR = Range(match.range(at: 2), in: cleaned),
                          let low = Int(cleaned[lowR]),
                          let high = Int(cleaned[highR])
                    else { continue }
                    if low <= episode && episode <= high { return page }
                }
                continue
            }

            let marks = partEpisodeRegex.matches(in: cleaned, range: nsRange)
            if !marks.isEmpty {
                labelled = true
                for match in marks {
                    let r1 = Range(match.range(at: 1), in: cleaned)
                    let r2 = Range(match.range(at: 2), in: cleaned)
                    let raw = r1.map { String(cleaned[$0]) } ?? r2.map { String(cleaned[$0]) } ?? ""
                    if Int(raw) == episode { return page }
                }
                continue
            }

            let numbers = partNumberRegex.matches(in: cleaned, range: nsRange)
            if numbers.isEmpty { continue }
            labelled = true
            if numbers.count == 1, let r = Range(numbers[0].range, in: cleaned), Int(cleaned[r]) == episode {
                return page
            }
        }
        if labelled { return nil }
        if episode <= pages.count {
            return pages[episode - 1]
        }
        return nil
    }
}
