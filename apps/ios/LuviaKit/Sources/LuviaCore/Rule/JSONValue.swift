import Foundation

/// Untyped JSON value that preserves integer vs floating-point distinction,
/// mirroring Go's `json.Decoder.UseNumber()`.
public enum JSONValue: Sendable, Hashable {
    case null
    case bool(Bool)
    case int(Int64)
    case double(Double)
    case string(String)
    case array([JSONValue])
    case object([String: JSONValue])

    public var stringValue: String? {
        if case let .string(value) = self { return value }
        return nil
    }

    public var intValue: Int? {
        switch self {
        case let .int(value):
            return Int(exactly: value)
        case let .double(value):
            return Int(exactly: value)
        case let .string(value):
            return Int(value.trimmingCharacters(in: .whitespacesAndNewlines))
        default:
            return nil
        }
    }

    public var doubleValue: Double? {
        switch self {
        case let .double(value):
            return value
        case let .int(value):
            return Double(value)
        case let .string(value):
            return Double(value.trimmingCharacters(in: .whitespacesAndNewlines))
        default:
            return nil
        }
    }

    public var arrayValue: [JSONValue]? {
        if case let .array(value) = self { return value }
        return nil
    }

    public var objectValue: [String: JSONValue]? {
        if case let .object(value) = self { return value }
        return nil
    }

    public func asString() -> String {
        switch self {
        case .null:
            return ""
        case let .string(value):
            return value
        case let .bool(value):
            return value ? "true" : "false"
        case let .int(value):
            return String(value)
        case let .double(value):
            if value.rounded(.towardZero) == value, value.isFinite, abs(value) < 1e15 {
                return String(Int64(value))
            }
            return String(value)
        case let .array(items):
            return items.map { $0.asString() }.joined(separator: ",")
        case .object:
            return "[object]"
        }
    }

    public func asBool() -> Bool {
        switch self {
        case let .bool(value):
            return value
        case let .string(value):
            switch value.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
            case "true", "1", "yes":
                return true
            default:
                return false
            }
        case let .int(value):
            return value != 0
        case let .double(value):
            return value != 0
        default:
            return false
        }
    }

    public func asInt() -> Int? {
        switch self {
        case let .int(value):
            return Int(exactly: value)
        case let .double(value):
            guard value.isFinite else { return nil }
            return Int(value)
        case let .string(value):
            return Int(value.trimmingCharacters(in: .whitespacesAndNewlines))
        default:
            return nil
        }
    }

    public func asStrings() -> [String] {
        switch self {
        case let .array(items):
            return items.compactMap {
                let text = $0.asString()
                return text.isEmpty ? nil : text
            }
        case .null:
            return []
        default:
            let text = asString()
            return text.isEmpty ? [] : [text]
        }
    }

    public var isEmpty: Bool {
        switch self {
        case .null:
            return true
        case let .array(items):
            return items.isEmpty
        case let .string(text):
            return text.isEmpty
        default:
            return asString().isEmpty
        }
    }

    /// Parses JSON bytes using a strict, number-preserving decoder.
    public static func parse(_ data: Data) throws -> JSONValue {
        let object = try JSONSerialization.jsonObject(with: data, options: [.fragmentsAllowed])
        return fromFoundation(object)
    }

    /// Converts Foundation JSON objects (`NSNumber`, `NSNull`, `String`, `Array`, `Dictionary`).
    public static func fromFoundation(_ any: Any) -> JSONValue {
        if any is NSNull {
            return .null
        }
        if let string = any as? String {
            return .string(string)
        }
        if let number = any as? NSNumber {
            if CFGetTypeID(number) == CFBooleanGetTypeID() {
                return .bool(number.boolValue)
            }
            let objCType = String(cString: number.objCType)
            if objCType == "f" || objCType == "d" {
                return .double(number.doubleValue)
            }
            return .int(number.int64Value)
        }
        if let array = any as? [Any] {
            return .array(array.map(fromFoundation))
        }
        if let dict = any as? [String: Any] {
            var out: [String: JSONValue] = [:]
            out.reserveCapacity(dict.count)
            for (key, value) in dict {
                out[key] = fromFoundation(value)
            }
            return .object(out)
        }
        return .null
    }

    public func toFoundation() -> Any {
        switch self {
        case .null:
            return NSNull()
        case let .bool(value):
            return value
        case let .int(value):
            return NSNumber(value: value)
        case let .double(value):
            return NSNumber(value: value)
        case let .string(value):
            return value
        case let .array(items):
            return items.map { $0.toFoundation() }
        case let .object(dict):
            var out: [String: Any] = [:]
            out.reserveCapacity(dict.count)
            for (key, value) in dict {
                out[key] = value.toFoundation()
            }
            return out
        }
    }

    /// Encodes as canonical JSON bytes with sorted object keys.
    public func toJSONData() throws -> Data {
        try JSONSerialization.data(withJSONObject: toFoundation(), options: [.sortedKeys, .fragmentsAllowed])
    }
}

extension JSONValue: Codable {
    public init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        if container.decodeNil() {
            self = .null
        } else if let bool = try? container.decode(Bool.self) {
            self = .bool(bool)
        } else if let int = try? container.decode(Int64.self) {
            self = .int(int)
        } else if let double = try? container.decode(Double.self) {
            self = .double(double)
        } else if let string = try? container.decode(String.self) {
            self = .string(string)
        } else if let array = try? container.decode([JSONValue].self) {
            self = .array(array)
        } else if let object = try? container.decode([String: JSONValue].self) {
            self = .object(object)
        } else {
            throw DecodingError.dataCorruptedError(in: container, debugDescription: "Unsupported JSON value")
        }
    }

    public func encode(to encoder: Encoder) throws {
        var container = encoder.singleValueContainer()
        switch self {
        case .null:
            try container.encodeNil()
        case let .bool(value):
            try container.encode(value)
        case let .int(value):
            try container.encode(value)
        case let .double(value):
            try container.encode(value)
        case let .string(value):
            try container.encode(value)
        case let .array(items):
            try container.encode(items)
        case let .object(dict):
            try container.encode(dict)
        }
    }
}
