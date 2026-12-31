import CryptoKit
import Foundation

public struct RuleEngineOptions: Sendable {
    public var transport: any HTTPTransport
    public var environment: any EnvironmentProvider
    public var sessionsDirectory: URL?

    public init(
        transport: any HTTPTransport = URLSessionHTTPTransport(),
        environment: any EnvironmentProvider = ProcessEnvironmentProvider(),
        sessionsDirectory: URL? = nil
    ) {
        self.transport = transport
        self.environment = environment
        self.sessionsDirectory = sessionsDirectory
    }
}

private actor ConcurrencyGate {
    private let maxConcurrent: Int
    private let minIntervalSeconds: TimeInterval
    private var active = 0
    private var waiters: [CheckedContinuation<Void, any Error>] = []
    private var nextRequestAt: Date = .distantPast

    private var clockOffsetMs: Int64 = 0
    private var clockSyncedAt: Date?
    private static let clockOffsetTTL: TimeInterval = 5 * 60

    init(maxConcurrent: Int, minIntervalMs: Int) {
        self.maxConcurrent = max(1, maxConcurrent)
        self.minIntervalSeconds = TimeInterval(max(0, minIntervalMs)) / 1000.0
    }

    func acquire() async throws {
        if active < maxConcurrent {
            active += 1
        } else {
            try await withCheckedThrowingContinuation { continuation in
                waiters.append(continuation)
            }
        }
        try Task.checkCancellation()
        if minIntervalSeconds > 0 {
            let now = Date()
            let wait: TimeInterval
            if now < nextRequestAt {
                wait = nextRequestAt.timeIntervalSince(now)
                nextRequestAt = nextRequestAt.addingTimeInterval(minIntervalSeconds)
            } else {
                wait = 0
                nextRequestAt = now.addingTimeInterval(minIntervalSeconds)
            }
            if wait > 0 {
                try await Task.sleep(nanoseconds: UInt64(wait * 1_000_000_000))
            }
        }
    }

    func release() {
        if let next = waiters.first {
            waiters.removeFirst()
            next.resume()
        } else {
            active = max(0, active - 1)
        }
    }

    func adjustedTimestampMs() -> Int64 {
        let now = Date()
        let rawMs = Int64((now.timeIntervalSince1970 * 1000.0).rounded())
        if let synced = clockSyncedAt, now.timeIntervalSince(synced) < Self.clockOffsetTTL {
            return rawMs + clockOffsetMs
        }
        return rawMs
    }

    func recordClockOffset(headerValue: String?) {
        guard let raw = headerValue?.trimmingCharacters(in: .whitespacesAndNewlines),
              !raw.isEmpty,
              let serverMs = Int64(raw),
              serverMs > 0
        else {
            return
        }
        let now = Date()
        let localMs = Int64((now.timeIntervalSince1970 * 1000.0).rounded())
        clockOffsetMs = serverMs - localMs
        clockSyncedAt = now
    }
}

/// Pure Swift interpreter executing a validated `SourceRule` against the
/// `SourceProvider` contract.
public final class RuleSource: SourceProvider, Sendable {
    private static let defaultCommentLimit = 400
    private static let maxResponseBytes = 8 * 1024 * 1024
    private static let defaultPlaybackUserAgent =
        "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
    private static let mediaHeaderNames = ["User-Agent", "Referer", "Origin", "Accept-Language"]

    public let rule: SourceRule
    private let transport: any HTTPTransport
    private let environment: any EnvironmentProvider
    private let gate: ConcurrencyGate
    private let sessionStore: SessionStore?
    private let timeoutSeconds: TimeInterval
    private let retries: Int

    public init(rule: SourceRule, options: RuleEngineOptions = RuleEngineOptions()) throws {
        try RuleValidator.validate(rule)
        self.rule = rule
        self.transport = options.transport
        self.environment = options.environment
        self.gate = ConcurrencyGate(maxConcurrent: rule.http.concurrency, minIntervalMs: rule.http.minIntervalMs)
        self.timeoutSeconds = TimeInterval(rule.http.timeoutMs) / 1000.0
        self.retries = rule.http.retries
        if let sessionSpec = rule.session {
            self.sessionStore = SessionStore(spec: sessionSpec, sourceID: rule.id, directory: options.sessionsDirectory)
        } else {
            self.sessionStore = nil
        }
    }

    public var id: String { rule.id }
    public var name: String { rule.name }
    public var hasUpdates: Bool { rule.updates != nil }
    public var supportsComments: Bool { rule.comments != nil }
    public var supportsManifest: Bool { rule.manifest != nil && rule.segments != nil }

    private struct CallSite: Sendable {
        let op: String
        let step: String
    }

    private struct EvalScope {
        var item: JSONValue?
        var vars: [String: JSONValue]
        var overrides: [String: String] = [:]

        static func itemScope(item: JSONValue, index: Int, vars: [String: JSONValue], overrides: [String: String] = [:]) -> EvalScope {
            var bound = vars
            bound["item"] = item
            bound["index"] = .int(Int64(index))
            return EvalScope(item: item, vars: bound, overrides: overrides)
        }
    }

    private struct LineOption {
        var id: String
        var label: String
        var urlKind: String
        var lineURL: String
        var ticket: String
        var isDefault: Bool
        var item: JSONValue
        var index: Int
    }

    // MARK: - SourceProvider Operations

    public func home() async throws -> HomeFeed {
        guard let block = rule.home else {
            throw unsupported("home")
        }
        let vars = try await runSteps(op: "home", steps: block.steps, vars: [:])
        let items = try collect(op: "home", from: block.output.from, vars: vars)
        let anonID = await sessionStore?.anonymousID()
        var sections: [HomeSection] = []
        sections.reserveCapacity(items.count)
        for (idx, item) in items.enumerated() {
            let sc = EvalScope.itemScope(item: item, index: idx + 1, vars: vars)
            var section = HomeSection(
                id: evalString(block.output.fields["id"], scope: sc, anonID: anonID),
                title: evalString(block.output.fields["title"], scope: sc, anonID: anonID),
                subtitle: evalString(block.output.fields["subtitle"], scope: sc, anonID: anonID)
            )
            if let cardsShape = block.output.cards {
                section.cards = mapCards(shape: cardsShape, root: item, vars: vars, anonID: anonID)
            }
            sections.append(section)
        }
        return HomeFeed(sections: sections)
    }

    public func list(_ query: ListQuery) async throws -> ListPage {
        guard let block = rule.list else {
            throw unsupported("list")
        }
        let page = max(1, query.page)
        let kindValue = query.kind.flatMap { block.kindValues[$0.rawValue] } ?? ""
        let keyword = query.keyword.trimmingCharacters(in: .whitespacesAndNewlines)
        let overrides = intentOverride(searchIntent: block.searchIntent, keyword: keyword)

        let vars = try await runSteps(
            op: "list",
            steps: block.steps,
            vars: [
                "page": .int(Int64(page)),
                "keyword": .string(keyword),
                "kind": .string(kindValue),
            ],
            overrides: overrides
        )
        guard let cardsShape = block.output.cards else {
            throw fail(CallSite(op: "list", step: "list.output"), .invalidRule, "list output has no cards mapping")
        }
        let anonID = await sessionStore?.anonymousID()
        var result = ListPage(
            cards: mapCards(shape: cardsShape, root: .object(vars), vars: vars, anonID: anonID),
            page: page
        )
        if !block.output.page.isUnset,
           let value = eval(block.output.page, scope: EvalScope(vars: vars), anonID: anonID),
           let num = value.asInt()
        {
            result.page = num
        }
        if !block.output.hasMore.isUnset,
           let value = eval(block.output.hasMore, scope: EvalScope(vars: vars), anonID: anonID)
        {
            result.hasMore = value.asBool()
        }
        return result
    }

    public func updates(day: ScheduleDay) async throws -> [ScheduleUpdate] {
        guard let block = rule.updates else {
            throw unsupported("updates")
        }
        guard (1...7).contains(day.weekday) else {
            throw fail(CallSite(op: "updates", step: ""), .invalidRule, "weekday \(day.weekday) is not 1 through 7")
        }
        let kindValue = day.kind.flatMap { block.kindValues[$0.rawValue] } ?? ""
        let vars = try await runSteps(
            op: "updates",
            steps: block.steps,
            vars: [
                "weekday": .int(Int64(day.weekday)),
                "kind": .string(kindValue),
            ]
        )
        guard let shape = block.output.cards else {
            throw fail(CallSite(op: "updates", step: "updates.output"), .invalidRule, "updates output has no cards mapping")
        }
        let selector: Selector
        do {
            selector = try Selector.parse(shape.from)
        } catch {
            throw fail(CallSite(op: "updates", step: "updates.output"), .invalidRule, "bad cards selector: \(error)")
        }
        let items = dayItems(selector: selector, vars: vars, weekday: day.weekday)
        let anonID = await sessionStore?.anonymousID()
        var updates: [ScheduleUpdate] = []
        updates.reserveCapacity(items.count)
        for (idx, item) in items.enumerated() {
            let sc = EvalScope.itemScope(item: item, index: idx + 1, vars: vars)
            let note = evalString(shape.fields["note"], scope: sc, anonID: anonID)
            let card = cardOf(fields: shape.fields, scope: sc, anonID: anonID)
            if card.ref.id.isEmpty { continue }
            updates.append(ScheduleUpdate(card: card, note: note))
        }
        return updates
    }

    public func detail(for ref: MediaRef) async throws -> MediaDetail {
        guard let block = rule.detail else {
            throw unsupported("detail")
        }
        let vars = try await runSteps(op: "detail", steps: block.steps, vars: ["id": .string(ref.id)])
        let object = try collectOne(op: "detail", from: block.output.from, vars: vars)
        let sc = EvalScope.itemScope(item: object, index: 1, vars: vars)
        let fields = block.output.fields
        let anonID = await sessionStore?.anonymousID()

        let resolvedID = evalString(fields["id"], scope: sc, anonID: anonID)
        var detail = MediaDetail(
            ref: MediaRef(source: rule.id, id: resolvedID.isEmpty ? ref.id : resolvedID),
            title: evalString(fields["title"], scope: sc, anonID: anonID),
            kind: parseMediaKind(evalString(fields["kind"], scope: sc, anonID: anonID)),
            area: evalString(fields["area"], scope: sc, anonID: anonID),
            tags: evalList(fields["tags"], scope: sc, anonID: anonID),
            overview: evalString(fields["overview"], scope: sc, anonID: anonID),
            posterURL: evalString(fields["posterUrl"], scope: sc, anonID: anonID),
            backdropURL: evalString(fields["backdropUrl"], scope: sc, anonID: anonID),
            remarks: evalString(fields["remarks"], scope: sc, anonID: anonID),
            actors: evalList(fields["actors"], scope: sc, anonID: anonID),
            directors: evalList(fields["directors"], scope: sc, anonID: anonID),
            cast: evalPeople(fields["cast"], scope: sc, anonID: anonID),
            crew: evalPeople(fields["crew"], scope: sc, anonID: anonID),
            episodeCount: 0
        )
        if let yearVal = eval(fields["year"], scope: sc, anonID: anonID), let year = yearVal.asInt() {
            detail.year = year
        }
        if let countVal = eval(fields["episodeCount"], scope: sc, anonID: anonID), let count = countVal.asInt() {
            detail.episodeCount = count
        }
        return detail
    }

    public func episodes(for ref: MediaRef) async throws -> [Episode] {
        guard let block = rule.episodes else {
            throw unsupported("episodes")
        }
        let vars = try await runSteps(op: "episodes", steps: block.steps, vars: ["id": .string(ref.id)])
        let items = try collect(op: "episodes", from: block.output.from, vars: vars)
        let media = MediaRef(source: rule.id, id: ref.id)
        let anonID = await sessionStore?.anonymousID()
        var list: [Episode] = []
        list.reserveCapacity(items.count)
        for (idx, item) in items.enumerated() {
            let sc = EvalScope.itemScope(item: item, index: idx + 1, vars: vars)
            let epID = evalString(block.output.fields["id"], scope: sc, anonID: anonID)
            guard !epID.isEmpty else { continue }
            var episode = Episode(
                media: media,
                id: epID,
                title: evalString(block.output.fields["title"], scope: sc, anonID: anonID),
                payload: evalString(block.output.fields["payload"], scope: sc, anonID: anonID)
            )
            if let numVal = eval(block.output.fields["number"], scope: sc, anonID: anonID), let num = numVal.asInt() {
                episode.number = num
            }
            if let durVal = eval(block.output.fields["duration"], scope: sc, anonID: anonID) {
                episode.durationSeconds = Self.parseEpisodeDuration(durVal)
            }
            list.append(episode)
        }
        return list
    }

    public func resolve(episode: Episode, lineID: String = "") async throws -> PlaybackInfo {
        guard let block = rule.resolve else {
            throw unsupported("resolve")
        }
        let vars = try await runSteps(
            op: "resolve",
            steps: block.steps,
            vars: [
                "id": .string(episode.id),
                "payload": .string(episode.payload),
                "media": .string(episode.media.id),
                "lineId": .string(lineID),
            ]
        )
        let site = CallSite(op: "resolve", step: "resolve.lines")
        let anonID = await sessionStore?.anonymousID()
        let options = mapLines(block.lines, vars: vars, anonID: anonID)
        let candidates = try orderLines(options, lineID: lineID, site: site)

        let prefer = block.lines.preferURLKind
        var reasons: [String] = []
        var fallback: PlaybackInfo?

        for (idx, option) in candidates.enumerated() {
            if idx >= block.lines.maxAttempts { break }
            do {
                let (address, urlKind) = try await lineAddress(site: site, block: block, option: option, vars: vars, anonID: anonID)
                guard !address.isEmpty else {
                    reasons.append("\(option.id): no playable address")
                    continue
                }
                let lines = options.map { entry in
                    PlaybackLine(
                        id: entry.id,
                        label: entry.label.isEmpty ? entry.id : entry.label,
                        urlKind: RuleFunctions.playbackURLKind(declared: entry.urlKind, address: entry.lineURL),
                        isDefault: entry.isDefault
                    )
                }
                let chosen = PlaybackLine(
                    id: option.id,
                    label: option.label.isEmpty ? option.id : option.label,
                    urlKind: urlKind,
                    isDefault: option.isDefault
                )
                let headers = await playbackHeaders(
                    site: site,
                    lines: block.lines,
                    option: option,
                    vars: vars,
                    address: address,
                    anonID: anonID
                )
                let expiresIn = resolveExpires(block.lines, vars: vars, anonID: anonID)
                let info = PlaybackInfo(
                    url: address,
                    urlKind: urlKind,
                    line: chosen,
                    lines: lines,
                    headers: headers,
                    expiresInSeconds: expiresIn
                )
                if prefer.isEmpty || urlKind == prefer {
                    return info
                }
                if fallback == nil {
                    fallback = info
                }
            } catch {
                reasons.append("\(option.id): \(Self.reasonText(error))")
            }
        }
        if let fallback {
            return fallback
        }
        throw fail(site, .noPlayableLine, "no line produced a playable address: \(reasons.joined(separator: "; "))")
    }

    public func comments(for episode: Episode, limit: Int = 0) async throws -> [DanmakuComment] {
        guard let block = rule.comments else {
            throw unsupported("comments")
        }
        let maxCount = limit <= 0 ? Self.defaultCommentLimit : limit
        let vars = try await runSteps(
            op: "comments",
            steps: block.steps,
            vars: [
                "id": .string(episode.media.id),
                "payload": .string(episode.id),
            ]
        )
        let items = try collect(op: "comments", from: block.output.from, vars: vars)
        let anonID = await sessionStore?.anonymousID()
        return parseComments(items: items, fields: block.output.fields, vars: vars, episodeID: episode.id, limit: maxCount, anonID: anonID)
    }

    public func manifest(for episode: Episode, limit: Int = 0) async throws -> [DanmakuComment] {
        guard supportsManifest else {
            throw unsupported("manifest")
        }
        let maxCount = limit <= 0 ? Self.defaultCommentLimit : limit
        let windows = try await danmakuWindows(for: episode)
        var out: [DanmakuComment] = []
        for window in windows {
            if out.count >= maxCount { break }
            if window.count == 0 { continue }
            guard let items = try? await danmakuSegment(for: episode, window: window) else {
                continue
            }
            let remaining = maxCount - out.count
            out.append(contentsOf: items.prefix(remaining))
        }
        return out.sorted { $0.atSeconds < $1.atSeconds }
    }

    public func danmakuWindows(for episode: Episode) async throws -> [DanmakuWindow] {
        guard let manifestBlock = rule.manifest, let segmentsBlock = rule.segments, let spec = segmentsBlock.list else {
            throw unsupported("manifest")
        }
        let manifestURL = try await resolveManifestAddress(block: manifestBlock, episode: episode)
        let site = CallSite(op: "segments", step: "segments.list")
        let document = try await fetchDocument(site: site, address: manifestURL, label: "segments.list")
        let vars: [String: JSONValue] = ["document": document, "source": .string(manifestURL)]
        guard let rawValue = resolveCandidates(spec.from, in: .object(vars)) else {
            throw fail(CallSite(op: "segments", step: "segments.list.from"), .invalidResponse, "\"\(spec.from)\" is missing from the manifest")
        }
        var raw = asItems(rawValue)
        if spec.maxSegments > 0 && raw.count > spec.maxSegments {
            raw = Array(raw.prefix(spec.maxSegments))
        }

        let anonID = await sessionStore?.anonymousID()
        var windows: [DanmakuWindow] = []
        var timed = false
        for (idx, entry) in raw.enumerated() {
            let sc = EvalScope.itemScope(item: entry, index: idx + 1, vars: ["source": .string(manifestURL)])
            guard let addrVal = eval(spec.url, scope: sc, anonID: anonID) else { continue }
            let windowURL = Self.resolveURL(base: manifestURL, relative: addrVal.asString().trimmingCharacters(in: .whitespacesAndNewlines))
            guard !windowURL.isEmpty else { continue }
            var window = DanmakuWindow(url: windowURL, count: -1)
            if !spec.count.isUnset, let cVal = eval(spec.count, scope: sc, anonID: anonID), let c = cVal.asInt() {
                window.count = c
            }
            if !spec.fromMs.isUnset, let fVal = eval(spec.fromMs, scope: sc, anonID: anonID), let ms = fVal.doubleValue {
                window.fromSeconds = ms / 1000.0
            }
            if !spec.toMs.isUnset, let tVal = eval(spec.toMs, scope: sc, anonID: anonID), let ms = tVal.doubleValue {
                window.toSeconds = ms / 1000.0
            }
            if window.toSeconds > window.fromSeconds {
                timed = true
            }
            windows.append(window)
        }
        if timed {
            windows.sort { $0.fromSeconds < $1.fromSeconds }
        }
        return windows
    }

    public func danmakuSegment(for episode: Episode, window: DanmakuWindow) async throws -> [DanmakuComment] {
        guard supportsManifest, let block = rule.segments else {
            throw unsupported("manifest")
        }
        let site = CallSite(op: "segments", step: "segments.list")
        guard !window.url.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
            throw fail(site, .invalidResponse, "window names an empty address")
        }
        let body = try await fetchDocument(site: site, address: window.url, label: "segments.list")
        let vars = try await runSteps(
            op: "segments",
            steps: block.steps,
            vars: [
                "id": .string(episode.media.id),
                "payload": .string(episode.id),
                "source": .string(window.url),
                "document": body,
            ]
        )
        guard let rawValue = resolveCandidates(block.output.from, in: .object(vars)) else {
            throw fail(CallSite(op: "segments", step: "segments.output.from"), .invalidResponse, "\"\(block.output.from)\" is missing from the window")
        }
        let items: [JSONValue]
        if case let .array(arr) = rawValue {
            items = arr
        } else {
            items = [rawValue]
        }
        let anonID = await sessionStore?.anonymousID()
        return parseComments(items: items, fields: block.output.fields, vars: vars, episodeID: episode.id, limit: Int.max, anonID: anonID)
    }

    // MARK: - Steps & HTTP Execution

    private func runSteps(
        op: String,
        steps: [RuleStep],
        vars initialVars: [String: JSONValue],
        overrides: [String: String] = [:]
    ) async throws -> [String: JSONValue] {
        var vars = initialVars
        let anonID = await sessionStore?.anonymousID()
        for (idx, step) in steps.enumerated() {
            let site = CallSite(op: op, step: "\(op).steps[\(idx)]")
            if !step.when.isUnset {
                let sc = EvalScope(vars: vars, overrides: overrides)
                guard let value = eval(step.when, scope: sc, anonID: anonID), value.asBool() else {
                    continue
                }
            }
            switch step.op {
            case StepOp.request:
                let result = try await fetch(site: site, req: step.request, scope: EvalScope(vars: vars, overrides: overrides))
                vars[step.as] = result
            case StepOp.paginate:
                let items = try await runPaginate(site: site, step: step, vars: vars, overrides: overrides)
                vars[step.as] = .array(items)
            default:
                throw fail(site, .invalidRule, "unknown op \(step.op)")
            }
        }
        return vars
    }

    private func runPaginate(
        site: CallSite,
        step: RuleStep,
        vars: [String: JSONValue],
        overrides: [String: String]
    ) async throws -> [JSONValue] {
        var all: [JSONValue] = []
        let start = max(1, step.start)
        for index in 0..<step.maxPages {
            var local = vars
            local["page"] = .int(Int64(start + index))
            local["offset"] = .int(Int64(index * step.size))
            let response = try await fetch(site: site, req: step.request, scope: EvalScope(vars: local, overrides: overrides))
            let items = resolveText(step.items, in: response)
            if items.isEmpty { break }
            all.append(contentsOf: items)
            if step.hasMore.isEmpty { continue }
            let selector: Selector
            do {
                selector = try Selector.parse(step.hasMore)
            } catch {
                throw fail(site, .invalidRule, "bad hasMore selector: \(error)")
            }
            guard let moreVal = selector.resolve(in: response), moreVal.asBool() else {
                break
            }
        }
        return all
    }

    private func fetch(site: CallSite, req: RequestConfig, scope: EvalScope) async throws -> JSONValue {
        let wire = try await sendBody(site: site, req: req, scope: scope, wantSession: true)
        var body = wire.body
        if body.isEmpty || body.allSatisfy({ $0 == 32 || $0 == 9 || $0 == 10 || $0 == 13 }) {
            return .null
        }
        if let decrypt = req.decrypt {
            body = try decryptBody(site: site, body: body, config: decrypt)
            if body.isEmpty || body.allSatisfy({ $0 == 32 || $0 == 9 || $0 == 10 || $0 == 13 }) {
                return .null
            }
        }
        return try ResponseDecoder.decode(
            body: body,
            responseShape: req.response,
            extractPattern: req.extract,
            sourceID: rule.id,
            op: site.op,
            step: site.step
        )
    }

    private func fetchDocument(site: CallSite, address: String, label: String) async throws -> JSONValue {
        let req = RequestConfig(
            method: "GET",
            path: address,
            query: [],
            headers: [],
            body: [:],
            sign: false,
            cookie: nil,
            response: "",
            extract: "",
            decrypt: nil
        )
        let wire = try await sendBody(site: site, req: req, scope: EvalScope(vars: [:]), wantSession: true)
        guard wire.body.count <= ResponseDecoder.maxWindowBytes else {
            throw fail(site, .invalidResponse, "\(label): document is larger than \(ResponseDecoder.maxWindowBytes) bytes")
        }
        do {
            return try ResponseDecoder.decodeMaybeCompressed(wire.body)
        } catch {
            throw fail(site, .invalidResponse, "\(label): \(error)")
        }
    }

    private func sendBody(site: CallSite, req: RequestConfig, scope: EvalScope, wantSession: Bool) async throws -> HTTPWireResponse {
        let anonID = await sessionStore?.anonymousID()
        guard let path = render(req.path, scope: scope, anonID: anonID), !path.isEmpty else {
            throw fail(site, .invalidRule, "path \"\(req.path)\" did not resolve")
        }
        let base = Self.trimTrailingSlash(rule.baseURL)
        var bases = [base]
        let ownPath: Bool
        if path.hasPrefix("/") {
            ownPath = true
            for fb in rule.fallbackBaseURLs {
                let trimmed = Self.trimTrailingSlash(fb)
                if !trimmed.isEmpty && trimmed != base {
                    bases.append(trimmed)
                }
            }
        } else if Self.isAbsoluteURL(path) {
            ownPath = path.hasPrefix(base + "/")
            bases = [""]
        } else {
            throw fail(site, .invalidRule, "path \"\(path)\" is neither rooted at the baseURL nor absolute")
        }

        var queryPairs: [(String, String)] = []
        for pair in req.query {
            if let overrideVal = scope.overrides[pair.key] {
                if overrideVal.isEmpty { continue }
                queryPairs.append((pair.key, overrideVal))
                continue
            }
            if !pair.omitWhen.isUnset,
               let omit = eval(pair.omitWhen, scope: scope, anonID: anonID),
               omit.asBool()
            {
                continue
            }
            guard let text = render(pair.value, scope: scope, anonID: anonID), !text.isEmpty else {
                continue
            }
            queryPairs.append((pair.key, text))
        }
        let pathWithQuery = Self.appendQuery(path: path, pairs: queryPairs)

        let wantSign = rule.sign != nil && (req.sign ?? true) && ownPath
        let method = req.method.isEmpty ? "GET" : req.method
        let payload = try encodeBody(req.body, scope: scope, anonID: anonID, site: site)

        var headers: [String: String] = [:]
        for header in rule.http.headers {
            let text = expandEnv(header.value)
            if let rendered = render(text, scope: scope, anonID: anonID) {
                headers[header.name] = rendered
            }
        }
        for header in req.headers {
            let text = expandEnv(header.value)
            if let rendered = render(text, scope: scope, anonID: anonID) {
                headers[header.name] = rendered
            }
        }

        if wantSession, let sessionStore, ownPath, (req.cookie ?? true) {
            let cookie = try await sessionStore.cookie {
                try await self.performSessionClaim(site: site, anonID: anonID)
            }
            if !cookie.isEmpty {
                headers["Cookie"] = "\(sessionStore.spec.cookie)=\(cookie)"
            }
        }

        var lastError: SourceError?
        for (idx, candidateBase) in bases.enumerated() {
            var attemptHeaders = headers
            if wantSign {
                let signed = try await signHeaders(site: site, method: method, pathWithQuery: pathWithQuery)
                for (name, value) in signed {
                    attemptHeaders[name] = value
                }
            }
            let target = candidateBase.isEmpty ? pathWithQuery : candidateBase + pathWithQuery
            do {
                return try await send(site: site, method: method, target: target, payload: payload, headers: attemptHeaders)
            } catch let err as SourceError {
                lastError = err
                if let sessionStore,
                   attemptHeaders["Cookie"]?.isEmpty == false,
                   err.kind == .unauthorized
                {
                    let freshCookie = try await sessionStore.reclaim {
                        try await self.performSessionClaim(site: site, anonID: anonID)
                    }
                    var retryHeaders = attemptHeaders
                    retryHeaders["Cookie"] = "\(sessionStore.spec.cookie)=\(freshCookie)"
                    return try await send(site: site, method: method, target: target, payload: payload, headers: retryHeaders)
                }
                if idx + 1 < bases.count && (err.kind == .network || err.kind == .timeout) {
                    continue
                }
                throw err
            }
        }
        throw lastError ?? fail(site, .network, "request failed")
    }

    private func performSessionClaim(site: CallSite, anonID: String?) async throws -> HTTPWireResponse {
        guard let spec = rule.session else {
            throw fail(site, .invalidRule, "session not configured")
        }
        let sc = EvalScope(vars: [:])
        guard let path = render(spec.request.path, scope: sc, anonID: anonID), !path.isEmpty else {
            throw fail(site, .invalidRule, "session.request.path \"\(spec.request.path)\" did not resolve")
        }
        let target = Self.trimTrailingSlash(rule.baseURL) + path
        let payload = try encodeBody(spec.request.body, scope: sc, anonID: anonID, site: site)
        var headers: [String: String] = [:]
        for header in rule.http.headers {
            if let rendered = render(expandEnv(header.value), scope: sc, anonID: anonID) {
                headers[header.name] = rendered
            }
        }
        for header in spec.request.headers {
            if let rendered = render(expandEnv(header.value), scope: sc, anonID: anonID) {
                headers[header.name] = rendered
            }
        }
        let method = spec.request.method.isEmpty ? "POST" : spec.request.method
        if rule.sign != nil && (spec.request.sign ?? true) {
            let signed = try await signHeaders(site: site, method: method, pathWithQuery: path)
            for (name, value) in signed {
                headers[name] = value
            }
        }
        do {
            return try await send(site: site, method: method, target: target, payload: payload, headers: headers)
        } catch let err as SourceError where err.kind == .unauthorized || err.kind == .notFound {
            throw fail(site, .unauthorized, "session claim refused: \(err.detail)")
        }
    }

    private func send(
        site: CallSite,
        method: String,
        target: String,
        payload: Data?,
        headers: [String: String]
    ) async throws -> HTTPWireResponse {
        try await gate.acquire()
        defer {
            Task { await gate.release() }
        }

        let retryable = method == "GET" || method == "HEAD"
        let attempts = retryable ? (1 + retries) : 1
        var lastError: SourceError?

        for attempt in 0..<attempts {
            if attempt > 0 {
                let delayMs = UInt64(200) << UInt64(attempt - 1)
                do {
                    try await Task.sleep(nanoseconds: delayMs * 1_000_000)
                } catch {
                    throw fail(site, .canceled, "request canceled")
                }
            }
            let (wire, shouldRetry, error) = await singleAttempt(
                site: site,
                method: method,
                target: target,
                payload: payload,
                headers: headers
            )
            if let wire {
                return wire
            }
            if let error {
                lastError = error
                if !shouldRetry {
                    throw error
                }
            }
        }
        throw lastError ?? fail(site, .network, "request failed")
    }

    private func singleAttempt(
        site: CallSite,
        method: String,
        target: String,
        payload: Data?,
        headers: [String: String]
    ) async -> (HTTPWireResponse?, Bool, SourceError?) {
        guard let url = URL(string: target) else {
            return (nil, false, fail(site, .invalidRule, "cannot build request URL \"\(target)\""))
        }
        var request = URLRequest(url: url, timeoutInterval: timeoutSeconds)
        request.httpMethod = method
        if let payload, !payload.isEmpty {
            request.httpBody = payload
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        for (name, value) in headers {
            request.setValue(value, forHTTPHeaderField: name)
        }

        let wire: HTTPWireResponse
        do {
            wire = try await transport.send(request)
        } catch is CancellationError {
            return (nil, false, fail(site, .canceled, "request canceled"))
        } catch let urlError as URLError {
            if urlError.code == .timedOut {
                return (nil, false, fail(site, .timeout, "request timed out"))
            }
            if urlError.code == .cancelled {
                return (nil, false, fail(site, .canceled, "request canceled"))
            }
            return (nil, true, fail(site, .network, "request failed: \(urlError.localizedDescription)"))
        } catch {
            return (nil, true, fail(site, .network, "request failed: \(error)"))
        }

        if let clockHeader = rule.sign?.clockHeader, !clockHeader.isEmpty {
            await gate.recordClockOffset(headerValue: wire.headerValue(for: clockHeader))
        }
        if wire.body.count > Self.maxResponseBytes {
            return (nil, false, fail(site, .invalidResponse, "response exceeds \(Self.maxResponseBytes) bytes"))
        }

        if (200..<300).contains(wire.statusCode) {
            if retryableBody(status: wire.statusCode, body: wire.body) {
                let err = fail(site, .network, "\(method) \(site.step) answered \(wire.statusCode): \(Self.excerpt(wire.body))")
                return (nil, true, err)
            }
            return (wire, false, nil)
        }

        let detail = "\(method) \(site.step) returned \(wire.statusCode): \(Self.excerpt(wire.body))"
        switch wire.statusCode {
        case 401, 403:
            return (nil, false, fail(site, .unauthorized, detail))
        case 404:
            return (nil, false, fail(site, .notFound, detail))
        case 429:
            return (nil, true, fail(site, .rateLimited, detail))
        case 500...599:
            return (nil, true, fail(site, .network, detail))
        default:
            return (nil, false, fail(site, .invalidResponse, detail))
        }
    }

    private func retryableBody(status: Int, body: Data) -> Bool {
        guard !rule.http.retryWhen.isEmpty else { return false }
        let text = String(decoding: body, as: UTF8.self)
        let isEmpty = body.allSatisfy { $0 == 32 || $0 == 9 || $0 == 10 || $0 == 13 }
        for entry in rule.http.retryWhen {
            if entry.status != 0 && entry.status != status { continue }
            if !entry.contains.isEmpty && !text.contains(entry.contains) { continue }
            if entry.empty && !isEmpty { continue }
            return true
        }
        return false
    }

    // MARK: - Signing & Crypto

    private func signHeaders(site: CallSite, method: String, pathWithQuery: String) async throws -> [String: String] {
        guard let sign = rule.sign else { return [:] }
        let nowMs = await gate.adjustedTimestampMs()
        let timestamp = sign.timestampUnit == "s" ? (nowMs / 1000) : nowMs
        let stamp = String(timestamp)
        let nonce = Self.randomHex(byteCount: sign.nonceBytes)
        let signedPath = sign.sortQuery ? Self.sortQuery(in: pathWithQuery) : pathWithQuery

        let vars: [String: JSONValue] = [
            "method": .string(method),
            "path": .string(signedPath),
            "timestamp": .string(stamp),
            "nonce": .string(nonce),
        ]
        guard let message = render(sign.message, scope: EvalScope(vars: vars), anonID: nil) else {
            throw fail(site, .invalidRule, "sign.message did not resolve")
        }
        let (secret, resolved) = expandEnvStrict(sign.secret)
        guard resolved else {
            throw fail(site, .missingCredential, "sign.secret \"\(sign.secret)\" is not set in the environment")
        }
        let key = SymmetricKey(data: Data(secret.utf8))
        let digest = HMAC<SHA256>.authenticationCode(for: Data(message.utf8), using: key)
        let digestData = Data(digest)
        let signature = sign.encoding == "base64"
            ? digestData.base64EncodedString()
            : digestData.map { String(format: "%02x", $0) }.joined()

        var out: [String: String] = [:]
        let headerVars: [String: JSONValue] = [
            "signature": .string(signature),
            "method": .string(method),
            "path": .string(pathWithQuery),
            "timestamp": .string(stamp),
            "nonce": .string(nonce),
        ]
        for header in sign.headers {
            let expanded = expandEnv(header.value)
            guard let rendered = render(expanded, scope: EvalScope(vars: headerVars), anonID: nil) else {
                throw fail(site, .invalidRule, "sign header \"\(header.name)\" did not resolve")
            }
            out[header.name] = rendered
        }
        return out
    }

    private func decryptBody(site: CallSite, body: Data, config: ResponseDecrypt) throws -> Data {
        let trimmed = String(decoding: body, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty || trimmed.hasPrefix("{") || trimmed.hasPrefix("[") {
            return body
        }
        let (key, keyOK) = expandEnvStrict(config.key)
        guard keyOK else {
            throw fail(site, .missingCredential, "decrypt.key \"\(config.key)\" is not set in the environment")
        }
        var iv = ""
        if !config.iv.isEmpty {
            let (expandedIV, ivOK) = expandEnvStrict(config.iv)
            guard ivOK else {
                throw fail(site, .missingCredential, "decrypt.iv \"\(config.iv)\" is not set in the environment")
            }
            iv = expandedIV
        }
        let cleaned = trimmed.trimmingCharacters(in: CharacterSet(charactersIn: "\""))
        do {
            return try ResponseDecoder.decryptAESBase64(raw: cleaned, key: key, iv: iv, mode: config.mode)
        } catch {
            throw fail(site, .invalidResponse, "response decryption failed: \(error)")
        }
    }

    // MARK: - Resolve Helpers

    private func mapLines(_ lines: LinesConfig, vars: [String: JSONValue], anonID: String?) -> [LineOption] {
        let items = resolveText(lines.from, in: .object(vars))
        var seen = Set<String>()
        var options: [LineOption] = []
        for (idx, item) in items.enumerated() {
            let sc = EvalScope.itemScope(item: item, index: idx + 1, vars: vars)
            let id = evalString(lines.fields["id"], scope: sc, anonID: anonID)
            guard !id.isEmpty, seen.insert(id).inserted else { continue }
            let isDefault = eval(lines.fields["default"], scope: sc, anonID: anonID)?.asBool() ?? false
            options.append(LineOption(
                id: id,
                label: evalString(lines.fields["label"], scope: sc, anonID: anonID),
                urlKind: evalString(lines.fields["urlKind"], scope: sc, anonID: anonID),
                lineURL: evalString(lines.fields["url"], scope: sc, anonID: anonID),
                ticket: evalString(lines.fields["ticket"], scope: sc, anonID: anonID),
                isDefault: isDefault,
                item: item,
                index: idx + 1
            ))
        }
        return options
    }

    private func orderLines(_ options: [LineOption], lineID: String, site: CallSite) throws -> [LineOption] {
        if !lineID.isEmpty {
            if let match = options.first(where: { $0.id == lineID }) {
                return [match]
            }
            throw fail(site, .notFound, "line \"\(lineID)\" is not offered")
        }
        return options.filter(\.isDefault) + options.filter { !$0.isDefault }
    }

    private func lineAddress(
        site: CallSite,
        block: ResolveBlock,
        option: LineOption,
        vars: [String: JSONValue],
        anonID: String?
    ) async throws -> (String, String) {
        let (rawAddress, declaredKind) = try await rawLineAddress(site: site, block: block, option: option, vars: vars, anonID: anonID)
        if rawAddress.isEmpty {
            return ("", RuleFunctions.playbackURLKind(declared: declaredKind, address: rawAddress))
        }
        return try await settleAddress(site: site, parse: block.lines.parse, address: rawAddress, declaredKind: declaredKind, vars: vars, anonID: anonID)
    }

    private func rawLineAddress(
        site: CallSite,
        block: ResolveBlock,
        option: LineOption,
        vars: [String: JSONValue],
        anonID: String?
    ) async throws -> (String, String) {
        if Self.isAbsoluteURL(option.lineURL) {
            return (option.lineURL, option.urlKind)
        }
        var ticket = option.ticket
        if ticket.isEmpty {
            ticket = Self.stripResolvePrefix(option.lineURL)
        }
        guard let exchange = block.lines.exchange else {
            return ("", "")
        }
        if ticket.isEmpty {
            if let value = eval(exchange.ticket, scope: EvalScope.itemScope(item: option.item, index: 1, vars: vars), anonID: anonID) {
                ticket = value.asString()
            }
        }
        guard !ticket.isEmpty else {
            return ("", "")
        }
        var local = vars
        local["ticket"] = .string(ticket)
        let response = try await fetch(site: site, req: exchange.request, scope: EvalScope(vars: local))
        let selector: Selector
        do {
            selector = try Selector.parse(exchange.url)
        } catch {
            throw fail(site, .invalidRule, "bad exchange url selector: \(error)")
        }
        guard let value = selector.resolve(in: response) else {
            throw fail(site, .invalidResponse, "exchange response has no address")
        }
        let address = value.asString()
        guard Self.isAbsoluteURL(address) else {
            return ("", "")
        }
        var kind = option.urlKind
        if !exchange.urlKind.isUnset,
           let kindVal = eval(exchange.urlKind, scope: EvalScope.itemScope(item: option.item, index: 1, vars: vars), anonID: anonID)
        {
            kind = kindVal.asString()
        }
        return (address, kind)
    }

    private func settleAddress(
        site: CallSite,
        parse: ParseConfig?,
        address: String,
        declaredKind: String,
        vars: [String: JSONValue],
        anonID: String?
    ) async throws -> (String, String) {
        guard let parse else {
            return (address, RuleFunctions.playbackURLKind(declared: declaredKind, address: address))
        }
        var local = vars
        local["target"] = .string(address)
        let sc = EvalScope(vars: local)
        if !parse.when.isUnset {
            guard let cond = eval(parse.when, scope: sc, anonID: anonID), cond.asBool() else {
                return (address, RuleFunctions.playbackURLKind(declared: declaredKind, address: address))
            }
        } else if !RuleFunctions.kindSignal(address).isEmpty {
            return (address, RuleFunctions.playbackURLKind(declared: declaredKind, address: address))
        }
        let parseSite = CallSite(op: site.op, step: "resolve.lines.parse")
        let answer = try await runSteps(op: "resolve.lines.parse", steps: parse.steps, vars: local)
        let selector: Selector
        do {
            selector = try Selector.parse(parse.address)
        } catch {
            throw fail(parseSite, .invalidRule, "bad parse address selector: \(error)")
        }
        guard let value = selector.resolve(in: .object(answer)) else {
            throw fail(parseSite, .invalidResponse, "parse response has no address")
        }
        let settled = value.asString()
        guard Self.isAbsoluteURL(settled) else {
            throw fail(parseSite, .invalidResponse, "parse response address is not absolute")
        }
        var settledKind = declaredKind
        if !parse.urlKind.isUnset, let kindVal = eval(parse.urlKind, scope: sc, anonID: anonID) {
            settledKind = kindVal.asString()
        }
        return (settled, RuleFunctions.playbackURLKind(declared: settledKind, address: settled))
    }

    private func playbackHeaders(
        site: CallSite,
        lines: LinesConfig,
        option: LineOption,
        vars: [String: JSONValue],
        address: String,
        anonID: String?
    ) async -> [String: String] {
        var headers: [String: String] = [:]
        for name in Self.mediaHeaderNames {
            for header in rule.http.headers where header.name.caseInsensitiveCompare(name) == .orderedSame {
                if let rendered = render(expandEnv(header.value), scope: EvalScope(vars: vars), anonID: anonID),
                   !rendered.isEmpty
                {
                    headers[name] = rendered
                }
            }
        }
        if let sessionStore, Self.sameHost(rule.baseURL, address) {
            if let cookie = try? await sessionStore.cookie(claim: {
                try await self.performSessionClaim(site: site, anonID: anonID)
            }), !cookie.isEmpty {
                headers["Cookie"] = "\(sessionStore.spec.cookie)=\(cookie)"
            }
        }
        var sc = EvalScope.itemScope(item: option.item, index: option.index, vars: vars)
        sc.vars["ticket"] = .string(option.ticket)
        for header in lines.playbackHeaders {
            let name = header.name.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !name.isEmpty else { continue }
            if let rendered = render(expandEnv(header.value), scope: sc, anonID: anonID) {
                headers[name] = rendered
            }
        }
        if headers["User-Agent"]?.isEmpty ?? true {
            headers["User-Agent"] = Self.defaultPlaybackUserAgent
        }
        return headers
    }

    private func resolveExpires(_ lines: LinesConfig, vars: [String: JSONValue], anonID: String?) -> TimeInterval {
        guard !lines.expiresIn.isUnset,
              let value = eval(lines.expiresIn, scope: EvalScope(vars: vars), anonID: anonID),
              let seconds = value.asInt(),
              seconds > 0
        else {
            return 0
        }
        return TimeInterval(seconds)
    }

    // MARK: - Manifest & Comment Helpers

    private func resolveManifestAddress(block: RuleBlock, episode: Episode) async throws -> String {
        let site = CallSite(op: "manifest", step: "manifest.output.fields.source")
        let vars = try await runSteps(
            op: "manifest",
            steps: block.steps,
            vars: [
                "id": .string(episode.media.id),
                "payload": .string(episode.id),
            ]
        )
        let anonID = await sessionStore?.anonymousID()
        guard let value = eval(block.output.fields["source"], scope: EvalScope(vars: vars), anonID: anonID) else {
            throw fail(site, .invalidResponse, "manifest names no address")
        }
        let address = value.asString().trimmingCharacters(in: .whitespacesAndNewlines)
        guard !address.isEmpty else {
            throw fail(site, .invalidResponse, "manifest names an empty address")
        }
        return address
    }

    private func parseComments(
        items: [JSONValue],
        fields: [String: RuleValue],
        vars: [String: JSONValue],
        episodeID: String,
        limit: Int,
        anonID: String?
    ) -> [DanmakuComment] {
        var out: [DanmakuComment] = []
        for (idx, item) in items.enumerated() {
            if out.count >= limit { break }
            let sc = EvalScope.itemScope(item: item, index: idx + 1, vars: vars)
            let text = evalString(fields["text"], scope: sc, anonID: anonID).trimmingCharacters(in: .whitespacesAndNewlines)
            guard !text.isEmpty else { continue }
            let wantEpisode = evalString(fields["episode"], scope: sc, anonID: anonID)
            if !wantEpisode.isEmpty && wantEpisode != episodeID { continue }
            var comment = DanmakuComment(
                text: text,
                author: evalString(fields["author"], scope: sc, anonID: anonID)
            )
            if let atVal = eval(fields["at"], scope: sc, anonID: anonID), let seconds = atVal.doubleValue {
                comment.atSeconds = seconds
            }
            if let colorVal = eval(fields["color"], scope: sc, anonID: anonID), let color = colorVal.asInt() {
                comment.color = UInt32(bitPattern: Int32(truncatingIfNeeded: color)) & 0xFFFFFF
            }
            if let modeVal = eval(fields["mode"], scope: sc, anonID: anonID), let mode = modeVal.asInt() {
                comment.mode = mode
            }
            out.append(comment)
        }
        return out.sorted { $0.atSeconds < $1.atSeconds }
    }

    // MARK: - Selector / Expression Evaluation

    private func resolveSelector(_ selector: Selector, scope: EvalScope) -> JSONValue? {
        if selector.readsItem {
            return scope.item.flatMap { selector.resolve(in: $0) }
        }
        if selector.isBareItem, let item = scope.item {
            return item
        }
        if let item = scope.item, case .object = item, let found = selector.resolve(in: item) {
            return found
        }
        if let item = scope.item, selector.root.isEmpty, let found = selector.resolve(in: item) {
            return found
        }
        return selector.resolve(in: .object(scope.vars))
    }

    private func render(_ text: String, scope: EvalScope, anonID: String?) -> String? {
        guard let template = try? RuleTemplate.parse(text) else { return nil }
        return template.render { selector in
            resolveSelector(selector, scope: scope)?.asString()
        }
    }

    private func eval(_ value: RuleValue?, scope: EvalScope, anonID: String?) -> JSONValue? {
        guard let value else { return nil }
        switch value {
        case .unset:
            return nil
        case let .selector(selector):
            return resolveSelector(selector, scope: scope)
        case let .template(template):
            return template.render { selector in
                resolveSelector(selector, scope: scope)?.asString()
            }.map { .string($0) }
        case let .literal(literal):
            return literal
        case let .function(name, args, keys):
            if name == "each" {
                guard args.count == 2,
                      let firstVal = eval(args[0], scope: scope, anonID: anonID),
                      case let .array(entries) = firstVal
                else {
                    return nil
                }
                var out: [JSONValue] = []
                for entry in entries {
                    var inner = scope
                    inner.item = entry
                    if let mapped = eval(args[1], scope: inner, anonID: anonID), mapped != .null {
                        out.append(mapped)
                    }
                }
                return out.isEmpty ? nil : .array(out)
            }
            if name == "anonId" {
                return anonID.map { .string($0) }
            }
            let evaluated = args.map { eval($0, scope: scope, anonID: anonID) }
            return RuleFunctions.call(name: name, args: evaluated, keys: keys) { self.expandEnv($0) }
        }
    }

    private func evalString(_ value: RuleValue?, scope: EvalScope, anonID: String?) -> String {
        eval(value, scope: scope, anonID: anonID)?.asString() ?? ""
    }

    private func evalList(_ value: RuleValue?, scope: EvalScope, anonID: String?) -> [String] {
        eval(value, scope: scope, anonID: anonID)?.asStrings() ?? []
    }

    private func evalPeople(_ value: RuleValue?, scope: EvalScope, anonID: String?) -> [CastMember] {
        guard let resolved = eval(value, scope: scope, anonID: anonID),
              case let .array(entries) = resolved
        else {
            return []
        }
        var out: [CastMember] = []
        for entry in entries {
            if case let .object(dict) = entry {
                let member = CastMember(
                    name: dict["name"]?.asString() ?? "",
                    role: dict["role"]?.asString() ?? "",
                    image: dict["image"]?.asString() ?? ""
                )
                if !member.name.isEmpty {
                    out.append(member)
                }
            } else {
                let name = entry.asString()
                if !name.isEmpty {
                    out.append(CastMember(name: name))
                }
            }
        }
        return out
    }

    private func collect(op: String, from: String, vars: [String: JSONValue]) throws -> [JSONValue] {
        guard let value = resolveCandidates(from, in: .object(vars)) else {
            throw fail(CallSite(op: op, step: "\(op).output.from"), .invalidResponse, "\"\(from)\" is missing from the response")
        }
        return asItems(value)
    }

    private func collectOne(op: String, from: String, vars: [String: JSONValue]) throws -> JSONValue {
        let items = try collect(op: op, from: from, vars: vars)
        guard let first = items.first else {
            throw fail(CallSite(op: op, step: "\(op).output.from"), .invalidResponse, "\"\(from)\" resolved to nothing")
        }
        return first
    }

    private func resolveCandidates(_ selectorText: String, in root: JSONValue) -> JSONValue? {
        for rawCandidate in selectorText.split(separator: "|") {
            let candidate = rawCandidate.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !candidate.isEmpty, let selector = try? Selector.parse(candidate) else { continue }
            if let value = selector.resolve(in: root) {
                return value
            }
        }
        return nil
    }

    private func resolveText(_ selectorText: String, in root: JSONValue) -> [JSONValue] {
        guard let value = resolveCandidates(selectorText, in: root) else { return [] }
        return asItems(value)
    }

    private func asItems(_ value: JSONValue) -> [JSONValue] {
        if case let .array(list) = value {
            let allNested = !list.isEmpty && list.allSatisfy {
                if case .array = $0 { return true }
                return false
            }
            if !allNested { return list }
            var flat: [JSONValue] = []
            for entry in list {
                if case let .array(sub) = entry {
                    flat.append(contentsOf: sub)
                }
            }
            return flat
        }
        if value == .null { return [] }
        return [value]
    }

    private func dayItems(selector: Selector, vars: [String: JSONValue], weekday: Int) -> [JSONValue] {
        let root = JSONValue.object(vars)
        for field in selector.byFields {
            if let value = selector.withValues([field: weekday]).resolve(in: root) {
                let items = asItems(value)
                if !items.isEmpty { return items }
            }
        }
        let keyNames = selector.keyNames
        if !keyNames.isEmpty {
            var keys: [String: Int] = [:]
            for (idx, name) in keyNames.enumerated() {
                keys[name] = idx == 0 ? (weekday - 1) : 0
            }
            if let value = selector.withKeys(keys).resolve(in: root) {
                return asItems(value)
            }
            return []
        }
        return selector.resolve(in: root).map(asItems) ?? []
    }

    private func mapCards(shape: CardShape, root: JSONValue, vars: [String: JSONValue], anonID: String?) -> [MediaCard] {
        let items = resolveText(shape.from, in: root)
        var cards: [MediaCard] = []
        cards.reserveCapacity(items.count)
        for (idx, item) in items.enumerated() {
            let card = cardOf(fields: shape.fields, scope: EvalScope.itemScope(item: item, index: idx + 1, vars: vars), anonID: anonID)
            if card.ref.id.isEmpty { continue }
            cards.append(card)
        }
        return cards
    }

    private func cardOf(fields: [String: RuleValue], scope: EvalScope, anonID: String?) -> MediaCard {
        var card = MediaCard(
            ref: MediaRef(source: rule.id, id: evalString(fields["id"], scope: scope, anonID: anonID)),
            title: evalString(fields["title"], scope: scope, anonID: anonID),
            kind: parseMediaKind(evalString(fields["kind"], scope: scope, anonID: anonID)),
            area: evalString(fields["area"], scope: scope, anonID: anonID),
            tags: evalList(fields["tags"], scope: scope, anonID: anonID),
            remarks: evalString(fields["remarks"], scope: scope, anonID: anonID),
            overview: evalString(fields["overview"], scope: scope, anonID: anonID),
            posterURL: evalString(fields["posterUrl"], scope: scope, anonID: anonID),
            backdropURL: evalString(fields["backdropUrl"], scope: scope, anonID: anonID)
        )
        if let yearVal = eval(fields["year"], scope: scope, anonID: anonID), let year = yearVal.asInt() {
            card.year = year
        }
        return card
    }

    private func parseMediaKind(_ raw: String) -> MediaKind? {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        return MediaKind(rawValue: RuleFunctions.mapKind(trimmed))
    }

    private func intentOverride(searchIntent: String, keyword: String) -> [String: String] {
        guard !searchIntent.isEmpty else { return [:] }
        return keyword.isEmpty ? ["intent": ""] : ["intent": searchIntent]
    }

    // MARK: - Environment & URL Utilities

    private func expandEnv(_ text: String) -> String {
        expandEnvStrict(text).0
    }

    private func expandEnvStrict(_ raw: String) -> (String, Bool) {
        let marker = "${env:"
        var text = raw
        var resolved = true
        while let start = text.range(of: marker) {
            guard let end = text[start.upperBound...].firstIndex(of: "}") else {
                return (text, resolved)
            }
            let name = String(text[start.upperBound..<end])
            let closeEnd = text.index(after: end)
            if name.isEmpty {
                resolved = false
                text.removeSubrange(start.lowerBound..<closeEnd)
            } else if let value = environment.value(for: name) {
                text.replaceSubrange(start.lowerBound..<closeEnd, with: value)
            } else {
                resolved = false
                text.removeSubrange(start.lowerBound..<closeEnd)
            }
        }
        return (text, resolved)
    }

    private func encodeBody(_ fields: [String: RuleValue], scope: EvalScope, anonID: String?, site: CallSite) throws -> Data? {
        guard !fields.isEmpty else { return nil }
        var object: [String: JSONValue] = [:]
        for key in fields.keys.sorted() {
            if let value = eval(fields[key], scope: scope, anonID: anonID) {
                object[key] = value
            }
        }
        do {
            return try JSONValue.object(object).toJSONData()
        } catch {
            throw fail(site, .invalidRule, "request body is not encodable: \(error)")
        }
    }

    private func unsupported(_ op: String) -> SourceError {
        fail(CallSite(op: op, step: ""), .unsupported, "rule has no \(op) block")
    }

    private func fail(_ site: CallSite, _ kind: SourceErrorKind, _ detail: String) -> SourceError {
        SourceError(kind: kind, source: rule.id, op: site.op, step: site.step, detail: detail)
    }

    private static func trimTrailingSlash(_ text: String) -> String {
        var result = text
        while result.hasSuffix("/") {
            result.removeLast()
        }
        return result
    }

    private static func isAbsoluteURL(_ raw: String) -> Bool {
        guard !raw.isEmpty,
              let comps = URLComponents(string: raw),
              let scheme = comps.scheme?.lowercased(),
              let host = comps.host,
              !host.isEmpty
        else {
            return false
        }
        return scheme == "http" || scheme == "https"
    }

    private static func sameHost(_ baseURL: String, _ address: String) -> Bool {
        guard let baseHost = URLComponents(string: baseURL)?.host,
              !baseHost.isEmpty,
              let targetHost = URLComponents(string: address)?.host,
              !targetHost.isEmpty
        else {
            return false
        }
        return baseHost.caseInsensitiveCompare(targetHost) == .orderedSame
    }

    private static func stripResolvePrefix(_ raw: String) -> String {
        let prefix = "resolve://"
        guard raw.lowercased().hasPrefix(prefix) else { return "" }
        return String(raw.dropFirst(prefix.count))
    }

    private static func appendQuery(path: String, pairs: [(String, String)]) -> String {
        guard !pairs.isEmpty else { return path }
        let sorted = pairs.sorted { $0.0 < $1.0 }
        let encoded = sorted
            .map { "\(RuleFunctions.urlQueryEncode($0.0))=\(RuleFunctions.urlQueryEncode($0.1))" }
            .joined(separator: "&")
        return path + "?" + encoded
    }

    private static func sortQuery(in pathWithQuery: String) -> String {
        guard let question = pathWithQuery.firstIndex(of: "?") else {
            return pathWithQuery
        }
        let path = String(pathWithQuery[..<question])
        let rawQuery = String(pathWithQuery[pathWithQuery.index(after: question)...])
        guard !rawQuery.isEmpty else { return pathWithQuery }
        var pairs: [(String, String)] = []
        for item in rawQuery.split(separator: "&") {
            let parts = item.split(separator: "=", maxSplits: 1, omittingEmptySubsequences: false)
            let key = String(parts[0])
            let val = parts.count == 2 ? String(parts[1]) : ""
            pairs.append((key, val))
        }
        pairs.sort { $0.0 < $1.0 }
        return path + "?" + pairs.map { "\($0.0)=\($0.1)" }.joined(separator: "&")
    }

    private static func resolveURL(base: String, relative: String) -> String {
        guard !relative.isEmpty else { return "" }
        if isAbsoluteURL(relative) { return relative }
        guard let baseURL = URL(string: base),
              let resolved = URL(string: relative, relativeTo: baseURL)
        else {
            return ""
        }
        return resolved.absoluteString
    }

    private static func randomHex(byteCount: Int) -> String {
        var bytes = [UInt8](repeating: 0, count: byteCount)
        for idx in bytes.indices {
            bytes[idx] = UInt8.random(in: 0...255)
        }
        return bytes.map { String(format: "%02x", $0) }.joined()
    }

    private static func excerpt(_ body: Data) -> String {
        let collapsed = String(decoding: body, as: UTF8.self)
            .split(whereSeparator: { $0.isWhitespace })
            .joined(separator: " ")
        if collapsed.isEmpty { return "(empty body)" }
        if collapsed.count > 240 {
            return String(collapsed.prefix(240)) + "..."
        }
        return collapsed
    }

    private static func reasonText(_ error: Error) -> String {
        if let sourceError = error as? SourceError {
            return sourceError.detail.isEmpty
                ? sourceError.kind.rawValue
                : "\(sourceError.kind.rawValue) (\(sourceError.detail))"
        }
        return "failed"
    }

    static func parseEpisodeDuration(_ value: JSONValue) -> TimeInterval {
        if let seconds = value.doubleValue, seconds > 0 {
            return seconds
        }
        guard case let .string(raw) = value else { return 0 }
        let parts = raw.trimmingCharacters(in: .whitespacesAndNewlines).split(separator: ":")
        guard parts.count == 2 || parts.count == 3 else { return 0 }
        var total: TimeInterval = 0
        for (idx, part) in parts.enumerated() {
            let trimmed = part.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !trimmed.isEmpty else { return 0 }
            if idx == parts.count - 1 {
                guard let sec = Double(trimmed), sec >= 0, sec < 60 else { return 0 }
                total += sec
            } else {
                guard let unit = Int(trimmed), unit >= 0 else { return 0 }
                if parts.count == 3 && idx == 1 && unit >= 60 { return 0 }
                total = (total + Double(unit)) * 60
            }
        }
        return total > 0 ? total : 0
    }
}
