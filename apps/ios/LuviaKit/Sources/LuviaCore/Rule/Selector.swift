import Foundation

/// Restricted path through decoded JSON: dot-separated field names, numeric
/// indices, call-time keys, `by:field` lookups, quoted keys, and wildcards.
public struct Selector: Sendable, Hashable, CustomStringConvertible {
    public enum Segment: Sendable, Hashable {
        case field(String)
        case index(Int)
        case all
        case key(String)
        case by(String)
        case quoted(String)
    }

    public let segments: [Segment]
    public var keys: [String: Int]
    public var values: [String: Int]

    public init(segments: [Segment], keys: [String: Int] = [:], values: [String: Int] = [:]) {
        self.segments = segments
        self.keys = keys
        self.values = values
    }

    public func withKeys(_ keys: [String: Int]) -> Selector {
        var copy = self
        copy.keys = keys
        return copy
    }

    public func withValues(_ values: [String: Int]) -> Selector {
        var copy = self
        copy.values = values
        return copy
    }

    public var keyNames: [String] {
        segments.compactMap {
            if case let .key(name) = $0 { return name }
            return nil
        }
    }

    public var byFields: [String] {
        segments.compactMap {
            if case let .by(field) = $0 { return field }
            return nil
        }
    }

    public var root: String {
        guard let first = segments.first else { return "" }
        if case let .field(name) = first { return name }
        return ""
    }

    public var isBareItem: Bool {
        segments.count == 1 && segments[0] == .field("item")
    }

    public var readsItem: Bool {
        guard let first = segments.first else { return false }
        if case .index = first { return true }
        return false
    }

    public var description: String {
        var out = ""
        for (idx, segment) in segments.enumerated() {
            switch segment {
            case let .field(name):
                if idx > 0 { out.append(".") }
                out.append(name)
            case let .index(index):
                out.append("[\(index)]")
            case .all:
                out.append("[*]")
            case let .key(name):
                out.append("[\(name)]")
            case let .by(field):
                out.append("[by:\(field)]")
            case let .quoted(name):
                let escaped = name
                    .replacingOccurrences(of: "\\", with: "\\\\")
                    .replacingOccurrences(of: "\"", with: "\\\"")
                out.append("[\"\(escaped)\"]")
            }
        }
        return out
    }

    public static func parse(_ text: String) throws -> Selector {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else {
            throw RuleError.invalid("selector is empty")
        }

        let bytes = Array(trimmed.utf8)
        var pos = 0
        var segments: [Segment] = []

        while pos < bytes.count {
            let start = pos
            while pos < bytes.count && isIdentifierByte(bytes[pos]) {
                pos += 1
            }
            guard pos > start else {
                throw RuleError.invalid("selector \"\(text)\": expected a field name at offset \(start)")
            }
            let name = String(decoding: bytes[start..<pos], as: UTF8.self)
            if segments.isEmpty && isAllDigits(name) {
                guard let index = Int(name), index >= 0 else {
                    throw RuleError.invalid("selector \"\(text)\": bad index \"\(name)\"")
                }
                segments.append(.index(index))
            } else {
                segments.append(.field(name))
            }

            if pos < bytes.count && bytes[pos] == UInt8(ascii: "[") {
                guard let closeOffset = bytes[pos...].firstIndex(of: UInt8(ascii: "]")) else {
                    throw RuleError.invalid("selector \"\(text)\": unterminated index")
                }
                let inner = String(decoding: bytes[(pos + 1)..<closeOffset], as: UTF8.self)
                pos = closeOffset + 1

                if inner == "*" {
                    segments.append(.all)
                } else if inner.count >= 2,
                          let firstChar = inner.first,
                          let lastChar = inner.last,
                          (firstChar == "\"" || firstChar == "'"),
                          firstChar == lastChar
                {
                    let unquoted = try unquote(inner, context: text)
                    guard !unquoted.isEmpty else {
                        throw RuleError.invalid("selector \"\(text)\": bad quoted field \"\(inner)\"")
                    }
                    segments.append(.quoted(unquoted))
                } else if inner.hasPrefix("by:") {
                    let field = inner.dropFirst(3).trimmingCharacters(in: .whitespacesAndNewlines)
                    guard RuleValidator.isName(field) else {
                        throw RuleError.invalid("selector \"\(text)\": bad lookup \"\(inner)\"")
                    }
                    segments.append(.by(field))
                } else if let firstByte = inner.utf8.first, isIdentifierByte(firstByte), !isAllDigits(inner) {
                    guard RuleValidator.isName(inner) else {
                        throw RuleError.invalid("selector \"\(text)\": bad index \"\(inner)\"")
                    }
                    segments.append(.key(inner))
                } else {
                    guard let index = Int(inner), index >= 0 else {
                        throw RuleError.invalid("selector \"\(text)\": bad index \"\(inner)\"")
                    }
                    segments.append(.index(index))
                }
            }

            if pos == bytes.count {
                break
            }
            guard bytes[pos] == UInt8(ascii: ".") else {
                let ch = Character(UnicodeScalar(bytes[pos]))
                throw RuleError.invalid("selector \"\(text)\": unexpected \"\(ch)\" at offset \(pos)")
            }
            pos += 1
            guard pos < bytes.count else {
                throw RuleError.invalid("selector \"\(text)\": trailing dot")
            }
        }

        if let first = segments.first, case .all = first {
            throw RuleError.invalid("selector \"\(text)\": a wildcard cannot name the root")
        }
        return Selector(segments: segments)
    }

    public func resolve(in root: JSONValue) -> JSONValue? {
        var current = root
        for (idx, segment) in segments.enumerated() {
            let isLast = idx == segments.count - 1
            switch segment {
            case let .field(name), let .quoted(name):
                guard case let .object(dict) = current,
                      let next = dict[name],
                      next != .null
                else {
                    return nil
                }
                current = next
            case let .index(index):
                guard case let .array(list) = current, index >= 0, index < list.count else {
                    return nil
                }
                current = list[index]
            case let .key(name):
                guard let position = keys[name],
                      case let .array(list) = current,
                      position >= 0,
                      position < list.count
                else {
                    return nil
                }
                current = list[position]
            case let .by(field):
                guard let wanted = values[field], case let .array(list) = current else {
                    return nil
                }
                var matched: JSONValue?
                for entry in list {
                    if case let .object(dict) = entry,
                       let actual = dict[field]?.asInt(),
                       actual == wanted
                    {
                        matched = entry
                        break
                    }
                }
                guard let found = matched else { return nil }
                current = found
            case .all:
                guard case let .array(list) = current else {
                    return nil
                }
                if isLast {
                    return .array(list)
                }
                let rest = Selector(segments: Array(segments[(idx + 1)...]), keys: keys, values: values)
                var out: [JSONValue] = []
                out.reserveCapacity(list.count)
                for entry in list {
                    if let resolved = rest.resolve(in: entry) {
                        out.append(resolved)
                    }
                }
                return out.isEmpty ? nil : .array(out)
            }
        }
        return current
    }

    private static func isIdentifierByte(_ byte: UInt8) -> Bool {
        (byte >= UInt8(ascii: "a") && byte <= UInt8(ascii: "z"))
            || (byte >= UInt8(ascii: "A") && byte <= UInt8(ascii: "Z"))
            || (byte >= UInt8(ascii: "0") && byte <= UInt8(ascii: "9"))
            || byte == UInt8(ascii: "_")
    }

    private static func isAllDigits(_ text: String) -> Bool {
        !text.isEmpty && text.utf8.allSatisfy { $0 >= UInt8(ascii: "0") && $0 <= UInt8(ascii: "9") }
    }

    private static func unquote(_ text: String, context: String) throws -> String {
        let inner = text.dropFirst().dropLast()
        var out = ""
        var iterator = inner.makeIterator()
        while let ch = iterator.next() {
            if ch == "\\" {
                guard let next = iterator.next() else {
                    throw RuleError.invalid("selector \"\(context)\": bad quoted field \"\(text)\"")
                }
                switch next {
                case "\\": out.append("\\")
                case "\"": out.append("\"")
                case "'": out.append("'")
                case "n": out.append("\n")
                case "t": out.append("\t")
                case "r": out.append("\r")
                default: out.append(next)
                }
            } else {
                out.append(ch)
            }
        }
        return out
    }
}
