import Foundation

public enum RuleValidator {
    public struct FunctionSpec: Sendable {
        public let minArgs: Int
        public let maxArgs: Int // 0 means unbounded
    }

    public static let knownFunctions: [String: FunctionSpec] = [
        "coalesce": FunctionSpec(minArgs: 1, maxArgs: 0),
        "anonId": FunctionSpec(minArgs: 0, maxArgs: 0),
        "trimPrefix": FunctionSpec(minArgs: 2, maxArgs: 2),
        "trimSuffix": FunctionSpec(minArgs: 2, maxArgs: 2),
        "trim": FunctionSpec(minArgs: 1, maxArgs: 1),
        "lower": FunctionSpec(minArgs: 1, maxArgs: 1),
        "upper": FunctionSpec(minArgs: 1, maxArgs: 1),
        "int": FunctionSpec(minArgs: 1, maxArgs: 1),
        "seconds": FunctionSpec(minArgs: 1, maxArgs: 1),
        "kind": FunctionSpec(minArgs: 1, maxArgs: 1),
        "urlKind": FunctionSpec(minArgs: 1, maxArgs: 1),
        "list": FunctionSpec(minArgs: 1, maxArgs: 1),
        "first": FunctionSpec(minArgs: 1, maxArgs: 1),
        "last": FunctionSpec(minArgs: 1, maxArgs: 1),
        "empty": FunctionSpec(minArgs: 1, maxArgs: 1),
        "not": FunctionSpec(minArgs: 1, maxArgs: 1),
        "each": FunctionSpec(minArgs: 2, maxArgs: 2),
        "record": FunctionSpec(minArgs: 1, maxArgs: 0),
        "regex": FunctionSpec(minArgs: 2, maxArgs: 3),
        "replace": FunctionSpec(minArgs: 3, maxArgs: 3),
        "substr": FunctionSpec(minArgs: 2, maxArgs: 3),
        "base64Decode": FunctionSpec(minArgs: 1, maxArgs: 1),
        "base64Encode": FunctionSpec(minArgs: 1, maxArgs: 1),
        "urlDecode": FunctionSpec(minArgs: 1, maxArgs: 1),
        "urlEncode": FunctionSpec(minArgs: 1, maxArgs: 1),
        "aesDecrypt": FunctionSpec(minArgs: 3, maxArgs: 4),
    ]

    private enum OutputKind: String {
        case sections
        case page
        case detail
        case episodes
        case updates
        case comments
        case manifest
    }

    private static let cardFields: Set<String> = [
        "id", "title", "kind", "year", "area", "tags", "remarks", "overview", "posterUrl", "backdropUrl",
    ]
    private static let detailFields: Set<String> = cardFields.union([
        "actors", "directors", "cast", "crew", "episodeCount",
    ])
    private static let episodeFields: Set<String> = ["id", "number", "title", "duration", "payload"]
    private static let sectionFields: Set<String> = ["id", "title", "subtitle"]
    private static let updateFields: Set<String> = cardFields.union(["note"])
    private static let lineFields: Set<String> = ["id", "label", "urlKind", "url", "ticket", "default"]
    private static let commentFields: Set<String> = ["at", "text", "author", "color", "mode", "episode"]
    private static let manifestFields: Set<String> = ["source"]
    private static let signVars: Set<String> = ["method", "path", "timestamp", "nonce"]
    private static let signHeaderVars: Set<String> = signVars.union(["signature"])

    private static let builtinVars: [String: Set<String>] = [
        "home": [],
        "list": ["page", "keyword", "kind"],
        "updates": ["weekday", "kind"],
        "detail": ["id"],
        "episodes": ["id"],
        "resolve": ["id", "payload", "media", "lineId"],
        "comments": ["id", "payload"],
        "manifest": ["id", "payload"],
        "segments": ["id", "payload", "source", "document"],
    ]

    private static func allowedFields(for kind: OutputKind) -> Set<String> {
        switch kind {
        case .sections: return sectionFields
        case .page: return cardFields
        case .detail: return detailFields
        case .episodes: return episodeFields
        case .updates: return updateFields
        case .comments: return commentFields
        case .manifest: return manifestFields
        }
    }

    public static func validate(_ rule: SourceRule) throws {
        guard rule.schemaVersion == RuleDefaults.schemaVersion else {
            throw RuleError.invalid("schemaVersion must be \(RuleDefaults.schemaVersion), got \(rule.schemaVersion)")
        }
        guard isName(rule.id) else {
            throw RuleError.invalid("id \"\(rule.id)\" is not a usable source identifier")
        }
        guard !rule.name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
            throw RuleError.invalid("name is required")
        }
        try validateBaseURL(rule.baseURL)
        for fallback in rule.fallbackBaseURLs {
            do {
                try validateBaseURL(fallback)
            } catch {
                throw RuleError.invalid("fallbackBaseURLs: \(error)")
            }
        }
        guard rule.http.minIntervalMs >= 0 else {
            throw RuleError.invalid("http.minIntervalMs must be >= 0, got \(rule.http.minIntervalMs)")
        }
        if let sign = rule.sign {
            try validateSign(sign)
        }
        if let session = rule.session {
            try validateSession(session)
        }
        try validateRetryWhen(rule.http.retryWhen)

        guard rule.home != nil || rule.list != nil || rule.updates != nil || rule.detail != nil
            || rule.episodes != nil || rule.resolve != nil || rule.comments != nil || rule.manifest != nil
        else {
            throw RuleError.invalid("rule declares no operation block")
        }

        if let home = rule.home {
            try validateBlock(name: "home", steps: home.steps, output: home.output, kind: .sections, requireSteps: true)
        }
        if let list = rule.list {
            try validateKindValues(list.kindValues)
            try validateBlock(name: "list", steps: list.steps, output: list.output, kind: .page, requireSteps: true)
        }
        if let updates = rule.updates {
            try validateKindValues(updates.kindValues)
            if updates.days.isUnset {
                throw RuleError.invalid("updates.days is required")
            }
            try validateBlock(name: "updates", steps: updates.steps, output: updates.output, kind: .updates, requireSteps: true)
        }
        if let detail = rule.detail {
            try validateBlock(name: "detail", steps: detail.steps, output: detail.output, kind: .detail, requireSteps: true)
        }
        if let episodes = rule.episodes {
            try validateBlock(name: "episodes", steps: episodes.steps, output: episodes.output, kind: .episodes, requireSteps: true)
            if episodes.list != nil {
                throw RuleError.invalid("episodes must not declare list; only segments runs per window")
            }
        }
        if let resolve = rule.resolve {
            try validateResolve(resolve)
        }
        if let comments = rule.comments {
            try validateBlock(name: "comments", steps: comments.steps, output: comments.output, kind: .comments, requireSteps: true)
        }
        try validateManifest(rule.manifest, segments: rule.segments)
    }

    public static func isName(_ text: String) -> Bool {
        guard !text.isEmpty, text.count <= 64 else { return false }
        let bytes = Array(text.utf8)
        guard let first = bytes.first, !(first >= UInt8(ascii: "0") && first <= UInt8(ascii: "9")) else {
            return false
        }
        return bytes.allSatisfy { b in
            b == UInt8(ascii: "_")
                || (b >= UInt8(ascii: "a") && b <= UInt8(ascii: "z"))
                || (b >= UInt8(ascii: "A") && b <= UInt8(ascii: "Z"))
                || (b >= UInt8(ascii: "0") && b <= UInt8(ascii: "9"))
        }
    }

    private static func validateRetryWhen(_ entries: [RetryWhen]) throws {
        for (idx, entry) in entries.enumerated() {
            let label = "http.retryWhen[\(idx)]"
            if entry.status != 0 && (entry.status < 100 || entry.status > 599) {
                throw RuleError.invalid("\(label).status \(entry.status) is not an HTTP status")
            }
            if entry.contains.isEmpty && !entry.empty {
                throw RuleError.invalid("\(label) must name what to retry with contains or empty")
            }
        }
    }

    private static func validateManifest(_ manifest: RuleBlock?, segments: RuleBlock?) throws {
        if manifest == nil && segments == nil { return }
        guard let manifest else {
            throw RuleError.invalid("segments is declared without a manifest block to point at its windows")
        }
        guard let segments else {
            throw RuleError.invalid("manifest is declared without a segments block to read its windows")
        }
        try validateBlock(name: "manifest", steps: manifest.steps, output: manifest.output, kind: .manifest, requireSteps: true)
        try validateBlock(name: "segments", steps: segments.steps, output: segments.output, kind: .comments, requireSteps: false)
        try validateList(label: "segments.list", list: segments.list)
    }

    private static func validateList(label: String, list: ListSpec?) throws {
        guard let list else {
            throw RuleError.invalid("\(label) is required")
        }
        _ = try Selector.parse(list.from.trimmingCharacters(in: .whitespacesAndNewlines))
        guard !list.url.isUnset else {
            throw RuleError.invalid("\(label).url is required")
        }
        try validateValue(label: "\(label).url", value: list.url, vars: nil)
        if !list.count.isUnset {
            try validateValue(label: "\(label).count", value: list.count, vars: nil)
        }
        if !list.fromMs.isUnset {
            try validateValue(label: "\(label).fromMs", value: list.fromMs, vars: nil)
        }
        if !list.toMs.isUnset {
            try validateValue(label: "\(label).toMs", value: list.toMs, vars: nil)
        }
        guard list.maxSegments >= 0 else {
            throw RuleError.invalid("\(label).maxSegments must not be negative")
        }
    }

    private static func validateBaseURL(_ raw: String) throws {
        guard let url = URL(string: raw), let comps = URLComponents(url: url, resolvingAgainstBaseURL: false) else {
            throw RuleError.invalid("baseURL: invalid URL \"\(raw)\"")
        }
        guard let scheme = comps.scheme?.lowercased(), scheme == "http" || scheme == "https" else {
            throw RuleError.invalid("baseURL must be http or https, got \"\(raw)\"")
        }
        guard let host = comps.host, !host.isEmpty else {
            throw RuleError.invalid("baseURL needs a host, got \"\(raw)\"")
        }
        guard comps.query == nil && comps.fragment == nil else {
            throw RuleError.invalid("baseURL must not carry a query or fragment")
        }
    }

    private static func validateKindValues(_ values: [String: String]) throws {
        for key in values.keys {
            guard MediaKind(rawValue: key) != nil else {
                throw RuleError.invalid("list.kindValues: \"\(key)\" is not a player kind")
            }
        }
    }

    private static func namesWholeAddress(_ path: String) -> Bool {
        let trimmed = path.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.hasPrefix("{") || trimmed.hasPrefix("http://") || trimmed.hasPrefix("https://")
    }

    private static func validateSign(_ sign: SignConfig) throws {
        guard !sign.secret.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
            throw RuleError.invalid("sign.secret is required")
        }
        try checkTemplate(label: "sign.message", text: sign.message, vars: signVars)
        guard sign.timestampUnit == "ms" || sign.timestampUnit == "s" else {
            throw RuleError.invalid("sign.timestampUnit must be ms or s, got \"\(sign.timestampUnit)\"")
        }
        guard sign.encoding == "hex" || sign.encoding == "base64" else {
            throw RuleError.invalid("sign.encoding must be hex or base64, got \"\(sign.encoding)\"")
        }
        guard sign.nonceBytes >= 1 && sign.nonceBytes <= 64 else {
            throw RuleError.invalid("sign.nonceBytes must be between 1 and 64, got \(sign.nonceBytes)")
        }
        guard !sign.headers.isEmpty else {
            throw RuleError.invalid("sign.headers must declare the signature headers")
        }
        for header in sign.headers {
            guard !header.name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
                throw RuleError.invalid("sign.headers: header name is required")
            }
            try checkTemplate(label: "sign.headers.\(header.name)", text: header.value, vars: signHeaderVars)
        }
    }

    private static func validateResponseDecrypt(label: String, decrypt: ResponseDecrypt) throws {
        switch decrypt.mode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "aes-128-ecb":
            break
        case "aes-128-cbc":
            guard !decrypt.iv.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
                throw RuleError.invalid("\(label).iv is required for aes-128-cbc")
            }
        default:
            throw RuleError.invalid("\(label).mode must be aes-128-ecb or aes-128-cbc, got \"\(decrypt.mode)\"")
        }
        guard !decrypt.key.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
            throw RuleError.invalid("\(label).key is required")
        }
    }

    private static func validateSession(_ session: SessionConfig) throws {
        let req = session.request
        guard !req.path.isEmpty else {
            throw RuleError.invalid("session.request.path is required")
        }
        guard req.path.hasPrefix("/") else {
            throw RuleError.invalid("session.request.path must start with / and stay within the baseURL, got \"\(req.path)\"")
        }
        if req.sign == false {
            throw RuleError.invalid("session.request must be signed; omit sign to sign with the rule's own block")
        }
        if req.cookie == false {
            throw RuleError.invalid("session.request is the claim itself and cannot be sent without the session")
        }
        guard !session.cookie.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
            throw RuleError.invalid("session.cookie is required")
        }
        try validateRequest(label: "session.request", req: req, vars: [])
    }

    private static func validateBlock(
        name: String,
        steps: [RuleStep],
        output: OutputMapping,
        kind: OutputKind,
        requireSteps: Bool
    ) throws {
        if requireSteps && steps.isEmpty {
            throw RuleError.invalid("\(name).steps must not be empty")
        }
        var declared = builtinVars[name] ?? []
        for (idx, step) in steps.enumerated() {
            try validateStep(block: name, index: idx, step: step, declared: declared)
            if declared.contains(step.as) && step.when.isUnset {
                throw RuleError.invalid("\(name).steps[\(idx)]: variable \"\(step.as)\" is already bound")
            }
            declared.insert(step.as)
        }
        try validateOutput(label: "\(name).output", output: output, kind: kind, vars: declared)
    }

    private static func validateStep(block: String, index: Int, step: RuleStep, declared: Set<String>) throws {
        let label = "\(block).steps[\(index)]"
        switch step.op {
        case StepOp.request:
            break
        case StepOp.paginate:
            guard step.mode == "offset" || step.mode == "page" else {
                throw RuleError.invalid("\(label): paginate mode must be offset or page, got \"\(step.mode)\"")
            }
            guard step.size > 0 else {
                throw RuleError.invalid("\(label): paginate size must be positive")
            }
            guard step.maxPages > 0 else {
                throw RuleError.invalid("\(label): paginate maxPages must be positive")
            }
            guard !step.items.isEmpty else {
                throw RuleError.invalid("\(label): paginate needs items")
            }
            _ = try Selector.parse(step.items)
            if !step.hasMore.isEmpty {
                _ = try Selector.parse(step.hasMore)
            }
        default:
            throw RuleError.invalid("\(label): unknown op \"\(step.op)\"")
        }
        guard isName(step.as) else {
            throw RuleError.invalid("\(label): as \"\(step.as)\" is not a usable variable name")
        }
        var scope = declared
        if step.op == StepOp.paginate {
            scope.insert("page")
            scope.insert("offset")
        }
        if !step.when.isUnset {
            try validateValue(label: "\(label).when", value: step.when, vars: scope)
        }
        try validateRequest(label: label, req: step.request, vars: scope)
    }

    private static func validateRequest(label: String, req: RequestConfig, vars: Set<String>) throws {
        guard !req.path.isEmpty else {
            throw RuleError.invalid("\(label): path is required")
        }
        guard req.path.hasPrefix("/") || namesWholeAddress(req.path) else {
            throw RuleError.invalid("\(label): path must start with / or be an absolute address, got \"\(req.path)\"")
        }
        switch req.method {
        case "", "GET", "POST", "PUT", "PATCH", "DELETE":
            break
        default:
            throw RuleError.invalid("\(label): unsupported method \"\(req.method)\"")
        }
        switch req.response {
        case "", ResponseShape.json, ResponseShape.routerData, ResponseShape.raw:
            if !req.extract.isEmpty {
                throw RuleError.invalid("\(label): extract needs response \"extract\"")
            }
        case ResponseShape.extract:
            guard !req.extract.isEmpty else {
                throw RuleError.invalid("\(label): extract pattern is required")
            }
            let regex: NSRegularExpression
            do {
                regex = try NSRegularExpression(pattern: req.extract)
            } catch {
                throw RuleError.invalid("\(label): extract pattern is invalid: \(error)")
            }
            guard regex.numberOfCaptureGroups > 0 else {
                throw RuleError.invalid("\(label): extract pattern must capture a group")
            }
        default:
            throw RuleError.invalid("\(label): unsupported response \"\(req.response)\"")
        }
        if let decrypt = req.decrypt {
            try validateResponseDecrypt(label: "\(label).decrypt", decrypt: decrypt)
        }
        try checkTemplate(label: "\(label).path", text: req.path, vars: vars)
        for (idx, pair) in req.query.enumerated() {
            guard !pair.key.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
                throw RuleError.invalid("\(label).query[\(idx)]: key is required")
            }
            guard !pair.value.isEmpty else {
                throw RuleError.invalid("\(label).query[\(idx)]: value is required")
            }
            try checkTemplate(label: "\(label).query[\(idx)]", text: pair.value, vars: vars)
            if !pair.omitWhen.isUnset {
                try validateValue(label: "\(label).query[\(idx)].omitWhen", value: pair.omitWhen, vars: vars)
            }
        }
        for header in req.headers {
            guard !header.name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
                throw RuleError.invalid("\(label).headers: header name is required")
            }
            try checkTemplate(label: "\(label).headers.\(header.name)", text: header.value, vars: vars)
        }
        for (key, value) in req.body {
            guard !key.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
                throw RuleError.invalid("\(label).body: field name is required")
            }
            try validateValue(label: "\(label).body.\(key)", value: value, vars: vars)
        }
    }

    private static func validateFrom(label: String, from: String, vars: Set<String>?) throws {
        for rawCandidate in from.split(separator: "|", omittingEmptySubsequences: false) {
            let candidate = rawCandidate.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !candidate.isEmpty else {
                throw RuleError.invalid("\(label).from: empty candidate in \"\(from)\"")
            }
            let selector = try Selector.parse(candidate)
            if selector.readsItem { continue }
            if let vars, !vars.contains(selector.root) {
                throw RuleError.invalid("\(label).from: unknown variable \"\(selector.root)\"")
            }
        }
    }

    private static func checkTemplate(label: String, text: String, vars: Set<String>) throws {
        let template = try RuleTemplate.parse(text)
        for selector in template.selectors {
            if selector.readsItem { continue }
            if !vars.contains(selector.root) {
                throw RuleError.invalid("\(label): unknown variable \"\(selector.root)\" in {\(selector)}")
            }
        }
    }

    private static func validateOutput(label: String, output: OutputMapping, kind: OutputKind, vars: Set<String>) throws {
        try validateFrom(label: label, from: output.from, vars: vars)
        let allowed = allowedFields(for: kind)
        for (key, value) in output.fields {
            guard allowed.contains(key) else {
                throw RuleError.invalid("\(label).fields: \"\(key)\" is not a \(kind.rawValue) field")
            }
            try validateValue(label: "\(label).fields.\(key)", value: value, vars: nil)
        }
        switch kind {
        case .sections:
            guard let cards = output.cards else {
                throw RuleError.invalid("\(label): sections need a cards mapping")
            }
            guard output.fields["title"] != nil else {
                throw RuleError.invalid("\(label).fields: title is required")
            }
            guard output.page.isUnset && output.hasMore.isUnset else {
                throw RuleError.invalid("\(label): sections must not declare page or hasMore")
            }
            try validateShape(label: "\(label).cards", shape: cards, allowed: cardFields)
        case .page:
            guard let cards = output.cards else {
                throw RuleError.invalid("\(label): page needs a cards mapping")
            }
            guard output.fields.isEmpty else {
                throw RuleError.invalid("\(label).fields: page maps cards, so fields belong under cards")
            }
            if !output.page.isUnset {
                try validateValue(label: "\(label).page", value: output.page, vars: vars)
            }
            if !output.hasMore.isUnset {
                try validateValue(label: "\(label).hasMore", value: output.hasMore, vars: vars)
            }
            try validateShape(label: "\(label).cards", shape: cards, allowed: cardFields)
        case .updates:
            guard let cards = output.cards else {
                throw RuleError.invalid("\(label): updates need a cards mapping")
            }
            guard output.fields.isEmpty else {
                throw RuleError.invalid("\(label).fields: updates map cards, so fields belong under cards")
            }
            guard output.page.isUnset && output.hasMore.isUnset else {
                throw RuleError.invalid("\(label): updates must not declare page or hasMore")
            }
            try validateShape(label: "\(label).cards", shape: cards, allowed: updateFields)
        case .detail, .episodes, .comments, .manifest:
            guard output.cards == nil else {
                throw RuleError.invalid("\(label): \(kind.rawValue) must not declare cards")
            }
            guard output.page.isUnset && output.hasMore.isUnset else {
                throw RuleError.invalid("\(label): \(kind.rawValue) must not declare page or hasMore")
            }
            let required: String
            switch kind {
            case .episodes: required = "id"
            case .comments: required = "text"
            case .manifest: required = "source"
            default: required = "title"
            }
            guard output.fields[required] != nil else {
                throw RuleError.invalid("\(label).fields: \(required) is required")
            }
        }
    }

    private static func validateShape(label: String, shape: CardShape, allowed: Set<String>) throws {
        try validateFrom(label: label, from: shape.from, vars: nil)
        guard !shape.fields.isEmpty else {
            throw RuleError.invalid("\(label).fields must not be empty")
        }
        for (key, value) in shape.fields {
            guard allowed.contains(key) else {
                throw RuleError.invalid("\(label).fields: \"\(key)\" is not a card field")
            }
            try validateValue(label: "\(label).fields.\(key)", value: value, vars: nil)
        }
        for required in ["id", "title"] {
            guard shape.fields[required] != nil else {
                throw RuleError.invalid("\(label).fields: \(required) is required")
            }
        }
    }

    private static func validateResolve(_ block: ResolveBlock) throws {
        var declared = builtinVars["resolve"] ?? []
        for (idx, step) in block.steps.enumerated() {
            try validateStep(block: "resolve", index: idx, step: step, declared: declared)
            declared.insert(step.as)
        }
        let lines = block.lines
        try validateFrom(label: "resolve.lines", from: lines.from, vars: declared)
        for (key, value) in lines.fields {
            guard lineFields.contains(key) else {
                throw RuleError.invalid("resolve.lines.fields: \"\(key)\" is not a line field")
            }
            try validateValue(label: "resolve.lines.fields.\(key)", value: value, vars: nil)
        }
        for required in ["id", "url"] {
            guard lines.fields[required] != nil else {
                throw RuleError.invalid("resolve.lines.fields: \(required) is required")
            }
        }
        if !lines.expiresIn.isUnset {
            try validateValue(label: "resolve.lines.expiresIn", value: lines.expiresIn, vars: declared)
        }
        guard lines.maxAttempts > 0 else {
            throw RuleError.invalid("resolve.lines.maxAttempts must be positive")
        }
        if !lines.preferURLKind.isEmpty && lines.preferURLKind != "mp4" && lines.preferURLKind != "hls" {
            throw RuleError.invalid("resolve.lines.preferUrlKind: \"\(lines.preferURLKind)\" is not mp4 or hls")
        }
        try validatePlaybackHeaders(lines.playbackHeaders, declared: declared)
        if let exchange = lines.exchange {
            try validateValue(label: "resolve.lines.exchange.ticket", value: exchange.ticket, vars: nil)
            var exchangeVars = declared
            exchangeVars.insert("ticket")
            try validateRequest(label: "resolve.lines.exchange", req: exchange.request, vars: exchangeVars)
            _ = try Selector.parse(exchange.url)
            if !exchange.urlKind.isUnset {
                try validateValue(label: "resolve.lines.exchange.urlKind", value: exchange.urlKind, vars: nil)
            }
        }
        if let parse = lines.parse {
            try validateParse(parse, declared: declared)
        }
    }

    private static func validatePlaybackHeaders(_ headers: [RuleHeader], declared: Set<String>) throws {
        if headers.isEmpty { return }
        let scope = declared.union(["item", "index", "ticket"])
        for (idx, header) in headers.enumerated() {
            let label = "resolve.lines.playbackHeaders[\(idx)]"
            guard !header.name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
                throw RuleError.invalid("\(label): header name is required")
            }
            guard !header.value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
                throw RuleError.invalid("\(label): value is required")
            }
            try checkTemplate(label: label, text: header.value, vars: scope)
        }
    }

    private static func validateParse(_ block: ParseConfig, declared: Set<String>) throws {
        guard !block.steps.isEmpty else {
            throw RuleError.invalid("resolve.lines.parse: steps must not be empty")
        }
        var scope = declared
        scope.insert("target")
        if !block.when.isUnset {
            try validateValue(label: "resolve.lines.parse.when", value: block.when, vars: scope)
        }
        for (idx, step) in block.steps.enumerated() {
            try validateStep(block: "resolve.lines.parse", index: idx, step: step, declared: scope)
            scope.insert(step.as)
        }
        guard !block.address.isEmpty else {
            throw RuleError.invalid("resolve.lines.parse: address is required")
        }
        let address = try Selector.parse(block.address)
        guard !address.readsItem else {
            throw RuleError.invalid("resolve.lines.parse.address: \"\(block.address)\" must name a variable, not an item")
        }
        guard scope.contains(address.root) else {
            throw RuleError.invalid("resolve.lines.parse.address: unknown variable \"\(address.root)\"")
        }
        if !block.urlKind.isUnset {
            try validateValue(label: "resolve.lines.parse.urlKind", value: block.urlKind, vars: nil)
        }
    }

    private static func validateValue(label: String, value: RuleValue, vars: Set<String>?) throws {
        switch value {
        case let .selector(sel):
            if sel.readsItem { return }
            if let vars, !vars.contains(sel.root) {
                throw RuleError.invalid("\(label): unknown variable \"\(sel.root)\"")
            }
        case let .template(tpl):
            guard let vars else { return }
            for sel in tpl.selectors {
                if sel.readsItem { continue }
                if !vars.contains(sel.root) {
                    throw RuleError.invalid("\(label): unknown variable \"\(sel.root)\" in {\(sel)}")
                }
            }
        case let .function(name, args, _):
            guard let spec = knownFunctions[name] else {
                throw RuleError.invalid("\(label): unknown function \"\(name)\"")
            }
            if args.count < spec.minArgs {
                throw RuleError.invalid("\(label): \(name) needs at least \(spec.minArgs) arguments")
            }
            if spec.maxArgs > 0 && args.count > spec.maxArgs {
                throw RuleError.invalid("\(label): \(name) takes at most \(spec.maxArgs) arguments")
            }
            for (idx, arg) in args.enumerated() {
                try validateValue(label: "\(label).args[\(idx)]", value: arg, vars: vars)
            }
        case .literal, .unset:
            break
        }
    }
}
