import Foundation

public struct RuleError: Error, Sendable, CustomStringConvertible {
    public let message: String

    public init(_ message: String) {
        self.message = message
    }

    public static func invalid(_ message: String) -> RuleError {
        RuleError(message)
    }

    public var description: String { message }
}

public enum RuleDefaults {
    public static let schemaVersion = 1
    public static let timeoutMs = 30_000
    public static let retries = 2
    public static let concurrency = 4
    public static let maxPages = 20
    public static let pageSize = 24
    public static let maxAttempts = 12
    public static let nonceBytes = 16
    public static let timestampUnit = "ms"
    public static let encoding = "hex"
}

public enum ResponseShape {
    public static let json = "json"
    public static let routerData = "routerData"
    public static let raw = "raw"
    public static let extract = "extract"
}

public enum StepOp {
    public static let request = "request"
    public static let paginate = "paginate"
}

public struct SourceRule: Sendable, Hashable {
    public var schemaVersion: Int
    public var id: String
    public var name: String
    public var isDefault: Bool
    public var baseURL: String
    public var fallbackBaseURLs: [String]
    public var http: HTTPPolicy
    public var sign: SignConfig?
    public var session: SessionConfig?

    public var home: RuleBlock?
    public var list: ListBlock?
    public var updates: UpdatesBlock?
    public var detail: RuleBlock?
    public var episodes: RuleBlock?
    public var resolve: ResolveBlock?
    public var comments: RuleBlock?
    public var manifest: RuleBlock?
    public var segments: RuleBlock?
}

public struct HTTPPolicy: Sendable, Hashable {
    public var timeoutMs: Int
    public var retries: Int
    public var concurrency: Int
    public var maxPages: Int
    public var minIntervalMs: Int
    public var headers: [RuleHeader]
    public var retryWhen: [RetryWhen]

    public static let `default` = HTTPPolicy(
        timeoutMs: RuleDefaults.timeoutMs,
        retries: RuleDefaults.retries,
        concurrency: RuleDefaults.concurrency,
        maxPages: RuleDefaults.maxPages,
        minIntervalMs: 0,
        headers: [],
        retryWhen: []
    )
}

public struct RetryWhen: Sendable, Hashable {
    public var status: Int
    public var contains: String
    public var empty: Bool
}

public struct RuleHeader: Sendable, Hashable {
    public var name: String
    public var value: String
}

public struct SignConfig: Sendable, Hashable {
    public var secret: String
    public var message: String
    public var encoding: String
    public var timestampUnit: String
    public var nonceBytes: Int
    public var sortQuery: Bool
    public var clockHeader: String
    public var headers: [RuleHeader]
}

public struct SessionConfig: Sendable, Hashable {
    public var request: RequestConfig
    public var cookie: String
    public var ttl: String
}

public struct RuleBlock: Sendable, Hashable {
    public var steps: [RuleStep]
    public var output: OutputMapping
    public var list: ListSpec?
}

public struct ListBlock: Sendable, Hashable {
    public var kindValues: [String: String]
    public var searchIntent: String
    public var steps: [RuleStep]
    public var output: OutputMapping
}

public struct UpdatesBlock: Sendable, Hashable {
    public var kindValues: [String: String]
    public var days: RuleValue
    public var steps: [RuleStep]
    public var output: OutputMapping
}

public struct ResolveBlock: Sendable, Hashable {
    public var steps: [RuleStep]
    public var lines: LinesConfig
}

public struct LinesConfig: Sendable, Hashable {
    public var from: String
    public var fields: [String: RuleValue]
    public var exchange: ExchangeConfig?
    public var expiresIn: RuleValue
    public var maxAttempts: Int
    public var preferURLKind: String
    public var list: ListSpec?
    public var parse: ParseConfig?
    public var playbackHeaders: [RuleHeader]
}

public struct ParseConfig: Sendable, Hashable {
    public var when: RuleValue
    public var steps: [RuleStep]
    public var address: String
    public var urlKind: RuleValue
}

public struct ListSpec: Sendable, Hashable {
    public var from: String
    public var url: RuleValue
    public var count: RuleValue
    public var fromMs: RuleValue
    public var toMs: RuleValue
    public var maxSegments: Int
}

public struct ExchangeConfig: Sendable, Hashable {
    public var ticket: RuleValue
    public var request: RequestConfig
    public var url: String
    public var urlKind: RuleValue
}

public struct RequestConfig: Sendable, Hashable {
    public var method: String
    public var path: String
    public var query: [QueryPair]
    public var headers: [RuleHeader]
    public var body: [String: RuleValue]
    public var sign: Bool?
    public var cookie: Bool?
    public var response: String
    public var extract: String
    public var decrypt: ResponseDecrypt?
}

public struct ResponseDecrypt: Sendable, Hashable {
    public var mode: String
    public var key: String
    public var iv: String
}

public struct QueryPair: Sendable, Hashable {
    public var key: String
    public var value: String
    public var omitWhen: RuleValue
}

public struct RuleStep: Sendable, Hashable {
    public var op: String
    public var `as`: String
    public var request: RequestConfig
    public var when: RuleValue

    // paginate only
    public var mode: String
    public var size: Int
    public var start: Int
    public var maxPages: Int
    public var items: String
    public var hasMore: String
}

public struct OutputMapping: Sendable, Hashable {
    public var from: String
    public var fields: [String: RuleValue]
    public var page: RuleValue
    public var hasMore: RuleValue
    public var cards: CardShape?
}

public struct CardShape: Sendable, Hashable {
    public var from: String
    public var fields: [String: RuleValue]
}

/// Strict rule decoder: rejects unknown fields at every nesting level and applies
/// engine defaults identically to desktop `rule.Decode`.
public enum RuleDecoder {
    public static func decode(_ data: Data) throws -> SourceRule {
        let json: JSONValue
        do {
            json = try JSONValue.parse(data)
        } catch {
            throw RuleError.invalid("decode rule: \(error)")
        }
        guard case let .object(root) = json else {
            throw RuleError.invalid("decode rule: root must be an object")
        }
        try checkAllowedKeys(
            root,
            allowed: [
                "schemaVersion", "id", "name", "default", "baseURL", "fallbackBaseURLs",
                "http", "sign", "session", "home", "list", "updates", "detail",
                "episodes", "resolve", "comments", "manifest", "segments",
            ],
            context: "rule"
        )

        let http = try root["http"].map { try decodeHTTP($0) } ?? .default
        let rule = SourceRule(
            schemaVersion: try intField(root, "schemaVersion", context: "rule") ?? 0,
            id: try stringField(root, "id", context: "rule") ?? "",
            name: try stringField(root, "name", context: "rule") ?? "",
            isDefault: try boolField(root, "default", context: "rule") ?? false,
            baseURL: try stringField(root, "baseURL", context: "rule") ?? "",
            fallbackBaseURLs: try stringArrayField(root, "fallbackBaseURLs", context: "rule"),
            http: http,
            sign: try root["sign"].flatMap { $0 == .null ? nil : try decodeSign($0) },
            session: try root["session"].flatMap { $0 == .null ? nil : try decodeSession($0) },
            home: try root["home"].flatMap { $0 == .null ? nil : try decodeBlock($0, context: "home", httpMaxPages: http.maxPages) },
            list: try root["list"].flatMap { $0 == .null ? nil : try decodeListBlock($0, httpMaxPages: http.maxPages) },
            updates: try root["updates"].flatMap { $0 == .null ? nil : try decodeUpdatesBlock($0, httpMaxPages: http.maxPages) },
            detail: try root["detail"].flatMap { $0 == .null ? nil : try decodeBlock($0, context: "detail", httpMaxPages: http.maxPages) },
            episodes: try root["episodes"].flatMap { $0 == .null ? nil : try decodeBlock($0, context: "episodes", httpMaxPages: http.maxPages) },
            resolve: try root["resolve"].flatMap { $0 == .null ? nil : try decodeResolveBlock($0, httpMaxPages: http.maxPages) },
            comments: try root["comments"].flatMap { $0 == .null ? nil : try decodeBlock($0, context: "comments", httpMaxPages: http.maxPages) },
            manifest: try root["manifest"].flatMap { $0 == .null ? nil : try decodeBlock($0, context: "manifest", httpMaxPages: http.maxPages) },
            segments: try root["segments"].flatMap { $0 == .null ? nil : try decodeBlock($0, context: "segments", httpMaxPages: http.maxPages) }
        )
        return rule
    }

    public static func decodeFile(at url: URL) throws -> SourceRule {
        let data = try Data(contentsOf: url)
        do {
            return try decode(data)
        } catch {
            throw RuleError.invalid("\(url.path): \(error)")
        }
    }

    private static func decodeHTTP(_ json: JSONValue) throws -> HTTPPolicy {
        let dict = try requireObject(json, context: "http")
        try checkAllowedKeys(
            dict,
            allowed: ["timeoutMs", "retries", "concurrency", "maxPages", "minIntervalMs", "headers", "retryWhen"],
            context: "http"
        )
        let timeoutMs = try intField(dict, "timeoutMs", context: "http") ?? 0
        let retries = try intField(dict, "retries", context: "http")
        let concurrency = try intField(dict, "concurrency", context: "http") ?? 0
        let maxPages = try intField(dict, "maxPages", context: "http") ?? 0
        let minIntervalMs = try intField(dict, "minIntervalMs", context: "http") ?? 0
        let headers = try decodeHeaders(dict["headers"], context: "http.headers")
        var retryWhen: [RetryWhen] = []
        if let rwVal = dict["retryWhen"], rwVal != .null {
            let items = try requireArray(rwVal, context: "http.retryWhen")
            retryWhen = try items.enumerated().map { idx, item in
                let obj = try requireObject(item, context: "http.retryWhen[\(idx)]")
                try checkAllowedKeys(obj, allowed: ["status", "contains", "empty"], context: "http.retryWhen[\(idx)]")
                return RetryWhen(
                    status: try intField(obj, "status", context: "http.retryWhen[\(idx)]") ?? 0,
                    contains: try stringField(obj, "contains", context: "http.retryWhen[\(idx)]") ?? "",
                    empty: try boolField(obj, "empty", context: "http.retryWhen[\(idx)]") ?? false
                )
            }
        }
        return HTTPPolicy(
            timeoutMs: timeoutMs == 0 ? RuleDefaults.timeoutMs : timeoutMs,
            retries: retries ?? RuleDefaults.retries,
            concurrency: concurrency == 0 ? RuleDefaults.concurrency : concurrency,
            maxPages: maxPages == 0 ? RuleDefaults.maxPages : maxPages,
            minIntervalMs: minIntervalMs,
            headers: headers,
            retryWhen: retryWhen
        )
    }

    private static func decodeSign(_ json: JSONValue) throws -> SignConfig {
        let dict = try requireObject(json, context: "sign")
        try checkAllowedKeys(
            dict,
            allowed: ["secret", "message", "encoding", "timestampUnit", "nonceBytes", "sortQuery", "clockHeader", "headers"],
            context: "sign"
        )
        let encoding = try stringField(dict, "encoding", context: "sign") ?? ""
        let timestampUnit = try stringField(dict, "timestampUnit", context: "sign") ?? ""
        let nonceBytes = try intField(dict, "nonceBytes", context: "sign") ?? 0
        return SignConfig(
            secret: try stringField(dict, "secret", context: "sign") ?? "",
            message: try stringField(dict, "message", context: "sign") ?? "",
            encoding: encoding.isEmpty ? RuleDefaults.encoding : encoding,
            timestampUnit: timestampUnit.isEmpty ? RuleDefaults.timestampUnit : timestampUnit,
            nonceBytes: nonceBytes == 0 ? RuleDefaults.nonceBytes : nonceBytes,
            sortQuery: try boolField(dict, "sortQuery", context: "sign") ?? false,
            clockHeader: try stringField(dict, "clockHeader", context: "sign") ?? "",
            headers: try decodeHeaders(dict["headers"], context: "sign.headers")
        )
    }

    private static func decodeSession(_ json: JSONValue) throws -> SessionConfig {
        let dict = try requireObject(json, context: "session")
        try checkAllowedKeys(dict, allowed: ["request", "cookie", "ttl"], context: "session")
        guard let reqVal = dict["request"], reqVal != .null else {
            throw RuleError.invalid("session.request is required")
        }
        return SessionConfig(
            request: try decodeRequest(reqVal, context: "session.request"),
            cookie: try stringField(dict, "cookie", context: "session") ?? "",
            ttl: try stringField(dict, "ttl", context: "session") ?? ""
        )
    }

    private static func decodeBlock(_ json: JSONValue, context: String, httpMaxPages: Int) throws -> RuleBlock {
        let dict = try requireObject(json, context: context)
        try checkAllowedKeys(dict, allowed: ["steps", "output", "list"], context: context)
        let steps = try decodeSteps(dict["steps"], context: "\(context).steps", httpMaxPages: httpMaxPages)
        let output = try decodeOutput(dict["output"], context: "\(context).output")
        let list = try dict["list"].flatMap { $0 == .null ? nil : try decodeListSpec($0, context: "\(context).list") }
        return RuleBlock(steps: steps, output: output, list: list)
    }

    private static func decodeListBlock(_ json: JSONValue, httpMaxPages: Int) throws -> ListBlock {
        let dict = try requireObject(json, context: "list")
        try checkAllowedKeys(dict, allowed: ["kindValues", "searchIntent", "steps", "output"], context: "list")
        return ListBlock(
            kindValues: try stringMapField(dict, "kindValues", context: "list"),
            searchIntent: try stringField(dict, "searchIntent", context: "list") ?? "",
            steps: try decodeSteps(dict["steps"], context: "list.steps", httpMaxPages: httpMaxPages),
            output: try decodeOutput(dict["output"], context: "list.output")
        )
    }

    private static func decodeUpdatesBlock(_ json: JSONValue, httpMaxPages: Int) throws -> UpdatesBlock {
        let dict = try requireObject(json, context: "updates")
        try checkAllowedKeys(dict, allowed: ["kindValues", "days", "steps", "output"], context: "updates")
        return UpdatesBlock(
            kindValues: try stringMapField(dict, "kindValues", context: "updates"),
            days: try valueField(dict, "days"),
            steps: try decodeSteps(dict["steps"], context: "updates.steps", httpMaxPages: httpMaxPages),
            output: try decodeOutput(dict["output"], context: "updates.output")
        )
    }

    private static func decodeResolveBlock(_ json: JSONValue, httpMaxPages: Int) throws -> ResolveBlock {
        let dict = try requireObject(json, context: "resolve")
        try checkAllowedKeys(dict, allowed: ["steps", "lines"], context: "resolve")
        guard let linesVal = dict["lines"], linesVal != .null else {
            throw RuleError.invalid("resolve.lines is required")
        }
        return ResolveBlock(
            steps: try decodeSteps(dict["steps"], context: "resolve.steps", httpMaxPages: httpMaxPages),
            lines: try decodeLines(linesVal, httpMaxPages: httpMaxPages)
        )
    }

    private static func decodeLines(_ json: JSONValue, httpMaxPages: Int) throws -> LinesConfig {
        let dict = try requireObject(json, context: "resolve.lines")
        try checkAllowedKeys(
            dict,
            allowed: ["from", "fields", "exchange", "expiresIn", "maxAttempts", "preferUrlKind", "list", "parse", "playbackHeaders"],
            context: "resolve.lines"
        )
        let maxAttempts = try intField(dict, "maxAttempts", context: "resolve.lines") ?? 0
        return LinesConfig(
            from: try stringField(dict, "from", context: "resolve.lines") ?? "",
            fields: try valueMapField(dict, "fields", context: "resolve.lines.fields"),
            exchange: try dict["exchange"].flatMap { $0 == .null ? nil : try decodeExchange($0) },
            expiresIn: try valueField(dict, "expiresIn"),
            maxAttempts: maxAttempts == 0 ? RuleDefaults.maxAttempts : maxAttempts,
            preferURLKind: try stringField(dict, "preferUrlKind", context: "resolve.lines") ?? "",
            list: try dict["list"].flatMap { $0 == .null ? nil : try decodeListSpec($0, context: "resolve.lines.list") },
            parse: try dict["parse"].flatMap { $0 == .null ? nil : try decodeParse($0, httpMaxPages: httpMaxPages) },
            playbackHeaders: try decodeHeaders(dict["playbackHeaders"], context: "resolve.lines.playbackHeaders")
        )
    }

    private static func decodeParse(_ json: JSONValue, httpMaxPages: Int) throws -> ParseConfig {
        let dict = try requireObject(json, context: "resolve.lines.parse")
        try checkAllowedKeys(dict, allowed: ["when", "steps", "address", "urlKind"], context: "resolve.lines.parse")
        return ParseConfig(
            when: try valueField(dict, "when"),
            steps: try decodeSteps(dict["steps"], context: "resolve.lines.parse.steps", httpMaxPages: httpMaxPages),
            address: try stringField(dict, "address", context: "resolve.lines.parse") ?? "",
            urlKind: try valueField(dict, "urlKind")
        )
    }

    private static func decodeListSpec(_ json: JSONValue, context: String) throws -> ListSpec {
        let dict = try requireObject(json, context: context)
        try checkAllowedKeys(dict, allowed: ["from", "url", "count", "fromMs", "toMs", "maxSegments"], context: context)
        return ListSpec(
            from: try stringField(dict, "from", context: context) ?? "",
            url: try valueField(dict, "url"),
            count: try valueField(dict, "count"),
            fromMs: try valueField(dict, "fromMs"),
            toMs: try valueField(dict, "toMs"),
            maxSegments: try intField(dict, "maxSegments", context: context) ?? 0
        )
    }

    private static func decodeExchange(_ json: JSONValue) throws -> ExchangeConfig {
        let dict = try requireObject(json, context: "resolve.lines.exchange")
        try checkAllowedKeys(dict, allowed: ["ticket", "request", "url", "urlKind"], context: "resolve.lines.exchange")
        guard let reqVal = dict["request"], reqVal != .null else {
            throw RuleError.invalid("resolve.lines.exchange.request is required")
        }
        return ExchangeConfig(
            ticket: try valueField(dict, "ticket"),
            request: try decodeRequest(reqVal, context: "resolve.lines.exchange.request"),
            url: try stringField(dict, "url", context: "resolve.lines.exchange") ?? "",
            urlKind: try valueField(dict, "urlKind")
        )
    }

    private static func decodeRequest(_ json: JSONValue, context: String) throws -> RequestConfig {
        let dict = try requireObject(json, context: context)
        try checkAllowedKeys(
            dict,
            allowed: ["method", "path", "query", "headers", "body", "sign", "cookie", "response", "extract", "decrypt"],
            context: context
        )
        return try decodeRequestFields(dict, context: context)
    }

    private static func decodeRequestFields(_ dict: [String: JSONValue], context: String) throws -> RequestConfig {
        var query: [QueryPair] = []
        if let qVal = dict["query"], qVal != .null {
            let items = try requireArray(qVal, context: "\(context).query")
            query = try items.enumerated().map { idx, item in
                let pair = try requireObject(item, context: "\(context).query[\(idx)]")
                try checkAllowedKeys(pair, allowed: ["key", "value", "omitWhen"], context: "\(context).query[\(idx)]")
                return QueryPair(
                    key: try stringField(pair, "key", context: "\(context).query[\(idx)]") ?? "",
                    value: try stringField(pair, "value", context: "\(context).query[\(idx)]") ?? "",
                    omitWhen: try valueField(pair, "omitWhen")
                )
            }
        }
        var decrypt: ResponseDecrypt?
        if let dVal = dict["decrypt"], dVal != .null {
            let d = try requireObject(dVal, context: "\(context).decrypt")
            try checkAllowedKeys(d, allowed: ["mode", "key", "iv"], context: "\(context).decrypt")
            decrypt = ResponseDecrypt(
                mode: try stringField(d, "mode", context: "\(context).decrypt") ?? "",
                key: try stringField(d, "key", context: "\(context).decrypt") ?? "",
                iv: try stringField(d, "iv", context: "\(context).decrypt") ?? ""
            )
        }
        return RequestConfig(
            method: try stringField(dict, "method", context: context) ?? "",
            path: try stringField(dict, "path", context: context) ?? "",
            query: query,
            headers: try decodeHeaders(dict["headers"], context: "\(context).headers"),
            body: try valueMapField(dict, "body", context: "\(context).body"),
            sign: try boolField(dict, "sign", context: context),
            cookie: try boolField(dict, "cookie", context: context),
            response: try stringField(dict, "response", context: context) ?? "",
            extract: try stringField(dict, "extract", context: context) ?? "",
            decrypt: decrypt
        )
    }

    private static func decodeSteps(_ json: JSONValue?, context: String, httpMaxPages: Int) throws -> [RuleStep] {
        guard let json, json != .null else { return [] }
        let items = try requireArray(json, context: context)
        return try items.enumerated().map { idx, item in
            let stepContext = "\(context)[\(idx)]"
            let dict = try requireObject(item, context: stepContext)
            try checkAllowedKeys(
                dict,
                allowed: [
                    "op", "as", "method", "path", "query", "headers", "body",
                    "sign", "cookie", "response", "extract", "decrypt",
                    "when", "mode", "size", "start", "maxPages", "items", "hasMore",
                ],
                context: stepContext
            )
            let op = try stringField(dict, "op", context: stepContext) ?? ""
            var size = try intField(dict, "size", context: stepContext) ?? 0
            var maxPages = try intField(dict, "maxPages", context: stepContext) ?? 0
            if op == StepOp.paginate {
                if size == 0 { size = RuleDefaults.pageSize }
                if maxPages == 0 { maxPages = httpMaxPages }
            }
            return RuleStep(
                op: op,
                as: try stringField(dict, "as", context: stepContext) ?? "",
                request: try decodeRequestFields(dict, context: stepContext),
                when: try valueField(dict, "when"),
                mode: try stringField(dict, "mode", context: stepContext) ?? "",
                size: size,
                start: try intField(dict, "start", context: stepContext) ?? 0,
                maxPages: maxPages,
                items: try stringField(dict, "items", context: stepContext) ?? "",
                hasMore: try stringField(dict, "hasMore", context: stepContext) ?? ""
            )
        }
    }

    private static func decodeOutput(_ json: JSONValue?, context: String) throws -> OutputMapping {
        guard let json, json != .null else {
            return OutputMapping(from: "", fields: [:], page: .unset, hasMore: .unset, cards: nil)
        }
        let dict = try requireObject(json, context: context)
        try checkAllowedKeys(dict, allowed: ["from", "fields", "page", "hasMore", "cards"], context: context)
        var cards: CardShape?
        if let cardsVal = dict["cards"], cardsVal != .null {
            let cDict = try requireObject(cardsVal, context: "\(context).cards")
            try checkAllowedKeys(cDict, allowed: ["from", "fields"], context: "\(context).cards")
            cards = CardShape(
                from: try stringField(cDict, "from", context: "\(context).cards") ?? "",
                fields: try valueMapField(cDict, "fields", context: "\(context).cards.fields")
            )
        }
        return OutputMapping(
            from: try stringField(dict, "from", context: context) ?? "",
            fields: try valueMapField(dict, "fields", context: "\(context).fields"),
            page: try valueField(dict, "page"),
            hasMore: try valueField(dict, "hasMore"),
            cards: cards
        )
    }

    private static func decodeHeaders(_ json: JSONValue?, context: String) throws -> [RuleHeader] {
        guard let json, json != .null else { return [] }
        let items = try requireArray(json, context: context)
        return try items.enumerated().map { idx, item in
            let dict = try requireObject(item, context: "\(context)[\(idx)]")
            try checkAllowedKeys(dict, allowed: ["name", "value"], context: "\(context)[\(idx)]")
            return RuleHeader(
                name: try stringField(dict, "name", context: "\(context)[\(idx)]") ?? "",
                value: try stringField(dict, "value", context: "\(context)[\(idx)]") ?? ""
            )
        }
    }

    private static func checkAllowedKeys(_ dict: [String: JSONValue], allowed: Set<String>, context: String) throws {
        for key in dict.keys.sorted() where !allowed.contains(key) {
            throw RuleError.invalid("decode rule: \(context) has unknown field \"\(key)\"")
        }
    }

    private static func requireObject(_ json: JSONValue, context: String) throws -> [String: JSONValue] {
        guard case let .object(dict) = json else {
            throw RuleError.invalid("decode rule: \(context) must be an object")
        }
        return dict
    }

    private static func requireArray(_ json: JSONValue, context: String) throws -> [JSONValue] {
        guard case let .array(items) = json else {
            throw RuleError.invalid("decode rule: \(context) must be an array")
        }
        return items
    }

    private static func stringField(_ dict: [String: JSONValue], _ key: String, context: String) throws -> String? {
        guard let value = dict[key], value != .null else { return nil }
        guard case let .string(text) = value else {
            throw RuleError.invalid("decode rule: \(context).\(key) must be a string")
        }
        return text
    }

    private static func boolField(_ dict: [String: JSONValue], _ key: String, context: String) throws -> Bool? {
        guard let value = dict[key], value != .null else { return nil }
        guard case let .bool(flag) = value else {
            throw RuleError.invalid("decode rule: \(context).\(key) must be a boolean")
        }
        return flag
    }

    private static func intField(_ dict: [String: JSONValue], _ key: String, context: String) throws -> Int? {
        guard let value = dict[key], value != .null else { return nil }
        guard case let .int(num) = value, let intVal = Int(exactly: num) else {
            throw RuleError.invalid("decode rule: \(context).\(key) must be an integer")
        }
        return intVal
    }

    private static func stringArrayField(_ dict: [String: JSONValue], _ key: String, context: String) throws -> [String] {
        guard let value = dict[key], value != .null else { return [] }
        let items = try requireArray(value, context: "\(context).\(key)")
        return try items.map { item in
            guard case let .string(text) = item else {
                throw RuleError.invalid("decode rule: \(context).\(key) must contain strings")
            }
            return text
        }
    }

    private static func stringMapField(_ dict: [String: JSONValue], _ key: String, context: String) throws -> [String: String] {
        guard let value = dict[key], value != .null else { return [:] }
        let map = try requireObject(value, context: "\(context).\(key)")
        var out: [String: String] = [:]
        for (k, v) in map {
            guard case let .string(text) = v else {
                throw RuleError.invalid("decode rule: \(context).\(key).\(k) must be a string")
            }
            out[k] = text
        }
        return out
    }

    private static func valueField(_ dict: [String: JSONValue], _ key: String) throws -> RuleValue {
        guard let value = dict[key], value != .null else { return .unset }
        return try RuleValue.fromJSON(value)
    }

    private static func valueMapField(_ dict: [String: JSONValue], _ key: String, context: String) throws -> [String: RuleValue] {
        guard let value = dict[key], value != .null else { return [:] }
        let map = try requireObject(value, context: context)
        var out: [String: RuleValue] = [:]
        for (k, v) in map {
            out[k] = try RuleValue.fromJSON(v)
        }
        return out
    }
}
