import Foundation

/// One declarative field mapping in a source rule:
/// - selector string: `"title"` or `"res.cards[*]"`
/// - function call: `{"fn": "coalesce", "args": [...], "keys": [...]}`
/// - template: `{"template": "ep {number}"}`
/// - literal: `{"literal": 7}`
public indirect enum RuleValue: Sendable, Hashable {
    case unset
    case selector(Selector)
    case function(name: String, args: [RuleValue], keys: [String])
    case template(RuleTemplate)
    case literal(JSONValue)

    public var isUnset: Bool {
        if case .unset = self { return true }
        return false
    }

    public static func fromJSON(_ json: JSONValue) throws -> RuleValue {
        switch json {
        case .null:
            return .unset
        case let .string(text):
            return .selector(try Selector.parse(text))
        case let .object(dict):
            var forms = 0
            for key in dict.keys {
                switch key {
                case "fn", "template", "literal":
                    forms += 1
                case "args", "keys":
                    guard dict["fn"] != nil else {
                        throw RuleError.invalid("\"\(key)\" needs \"fn\"")
                    }
                default:
                    throw RuleError.invalid("mapping object has unknown key \"\(key)\"")
                }
            }
            guard forms <= 1 else {
                throw RuleError.invalid("mapping object mixes \"fn\", \"template\" and \"literal\"")
            }
            if let fnVal = dict["fn"] {
                guard case let .string(name) = fnVal, !name.isEmpty else {
                    throw RuleError.invalid("\"fn\" must be a non-empty string")
                }
                let args: [RuleValue]
                if let argsVal = dict["args"], argsVal != .null {
                    guard case let .array(items) = argsVal else {
                        throw RuleError.invalid("fn \"\(name)\": \"args\" must be an array")
                    }
                    args = try items.map { try RuleValue.fromJSON($0) }
                } else {
                    args = []
                }
                let keys: [String]
                if let keysVal = dict["keys"], keysVal != .null {
                    guard case let .array(items) = keysVal else {
                        throw RuleError.invalid("fn \"\(name)\": \"keys\" must be an array")
                    }
                    if !args.isEmpty && items.count != args.count {
                        throw RuleError.invalid("fn \"\(name)\": \"keys\" must name every argument: \(items.count) keys for \(args.count) args")
                    }
                    var parsedKeys: [String] = []
                    parsedKeys.reserveCapacity(items.count)
                    for item in items {
                        guard case let .string(k) = item, !k.isEmpty else {
                            throw RuleError.invalid("fn \"\(name)\": \"keys\" must hold non-empty strings")
                        }
                        parsedKeys.append(k)
                    }
                    keys = parsedKeys
                } else {
                    keys = Array(repeating: "name", count: args.count)
                }
                return .function(name: name, args: args, keys: keys)
            }
            if let tplVal = dict["template"] {
                guard case let .string(text) = tplVal else {
                    throw RuleError.invalid("\"template\" must be a string")
                }
                return .template(try RuleTemplate.parse(text))
            }
            if let litVal = dict["literal"] {
                return .literal(litVal)
            }
            throw RuleError.invalid("mapping object needs \"fn\", \"template\" or \"literal\"")
        default:
            throw RuleError.invalid("mapping must be a selector string or an object")
        }
    }

    public func toJSON() -> JSONValue {
        switch self {
        case .unset:
            return .null
        case let .selector(selector):
            return .string(selector.description)
        case let .template(template):
            return .object(["template": .string(template.raw)])
        case let .literal(value):
            return .object(["literal": value])
        case let .function(name, args, keys):
            var dict: [String: JSONValue] = [
                "fn": .string(name),
                "args": .array(args.map { $0.toJSON() }),
            ]
            if !keys.isEmpty && keys.contains(where: { $0 != "name" }) {
                dict["keys"] = .array(keys.map { .string($0) })
            }
            return .object(dict)
        }
    }
}

extension RuleValue: Codable {
    public init(from decoder: Decoder) throws {
        let json = try JSONValue(from: decoder)
        self = try RuleValue.fromJSON(json)
    }

    public func encode(to encoder: Encoder) throws {
        try toJSON().encode(to: encoder)
    }
}
