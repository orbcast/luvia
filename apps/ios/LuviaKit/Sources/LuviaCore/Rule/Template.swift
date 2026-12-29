import Foundation

/// Interpolation template containing `{selector}` holes.
public struct RuleTemplate: Sendable, Hashable, CustomStringConvertible {
    public enum Part: Sendable, Hashable {
        case literal(String)
        case hole(Selector)
    }

    public let raw: String
    public let parts: [Part]

    public init(raw: String, parts: [Part]) {
        self.raw = raw
        self.parts = parts
    }

    public var isEmpty: Bool { raw.isEmpty }

    public var description: String { raw }

    public var selectors: [Selector] {
        parts.compactMap {
            if case let .hole(selector) = $0 { return selector }
            return nil
        }
    }

    public static func parse(_ text: String) throws -> RuleTemplate {
        if text.isEmpty {
            return RuleTemplate(raw: "", parts: [])
        }
        var parts: [Part] = []
        var index = text.startIndex
        while index < text.endIndex {
            guard let open = text[index...].firstIndex(of: "{") else {
                let rest = text[index...]
                if rest.contains("}") {
                    throw RuleError.invalid("template \"\(text)\": closing brace without an opening one")
                }
                parts.append(.literal(String(rest)))
                break
            }
            if open > index {
                parts.append(.literal(String(text[index..<open])))
            }
            guard let close = text[open...].firstIndex(of: "}") else {
                throw RuleError.invalid("template \"\(text)\": unterminated hole")
            }
            let innerStart = text.index(after: open)
            let inner = text[innerStart..<close].trimmingCharacters(in: .whitespacesAndNewlines)
            do {
                let selector = try Selector.parse(inner)
                parts.append(.hole(selector))
            } catch {
                throw RuleError.invalid("template \"\(text)\": \(error)")
            }
            index = text.index(after: close)
        }
        return RuleTemplate(raw: text, parts: parts)
    }

    public func render(using resolve: (Selector) -> String?) -> String? {
        var out = ""
        for part in parts {
            switch part {
            case let .literal(literal):
                out.append(literal)
            case let .hole(selector):
                guard let value = resolve(selector) else {
                    return nil
                }
                out.append(value)
            }
        }
        return out
    }
}
