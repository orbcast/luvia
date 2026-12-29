import Foundation

enum RuleFunctions {
    static func mapKind(_ raw: String) -> String {
        switch raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "movie", "film", "documentary", "doc":
            return MediaKind.movie.rawValue
        case "anime", "animation", "donghua", "cartoon":
            return MediaKind.anime.rawValue
        case "variety", "sports", "reality", "show":
            return MediaKind.variety.rawValue
        case "series", "tv", "drama", "short_drama", "shortdrama":
            return MediaKind.series.rawValue
        default:
            return MediaKind.series.rawValue
        }
    }

    static func kindSignal(_ raw: String) -> String {
        let text = raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        switch text {
        case "":
            return ""
        case "hls", "m3u8", "m3u":
            return "hls"
        case "mp4", "m4v", "mov":
            return "mp4"
        default:
            break
        }
        var path = text
        if let comps = URLComponents(string: text), !comps.path.isEmpty {
            path = comps.path.lowercased()
        } else if let cut = path.firstIndex(where: { $0 == "?" || $0 == "#" }) {
            path = String(path[..<cut])
        }
        if path.contains(".m3u8") || path.contains(".m3u") {
            return "hls"
        }
        if path.hasSuffix(".mp4") || path.hasSuffix(".m4v") || path.hasSuffix(".mov") {
            return "mp4"
        }
        return ""
    }

    static func inferURLKind(_ raw: String) -> String {
        let signal = kindSignal(raw)
        return signal.isEmpty ? "mp4" : signal
    }

    /// URL path signal always takes precedence over the declared kind.
    static func playbackURLKind(declared: String, address: String) -> String {
        let fromAddress = kindSignal(address)
        if !fromAddress.isEmpty { return fromAddress }
        let fromDeclared = kindSignal(declared)
        if !fromDeclared.isEmpty { return fromDeclared }
        return "mp4"
    }

    static func call(
        name: String,
        args: [JSONValue?],
        keys: [String],
        expandEnv: (String) -> String
    ) -> JSONValue? {
        func stringArg(_ idx: Int) -> String? {
            guard idx < args.count, let value = args[idx] else { return nil }
            return value.asString()
        }

        switch name {
        case "coalesce":
            for arg in args {
                if let value = arg {
                    let text = value.asString()
                    if !text.isEmpty {
                        return .string(text)
                    }
                }
            }
            return nil
        case "trimPrefix":
            guard let value = stringArg(0), let prefix = stringArg(1) else { return nil }
            if value.hasPrefix(prefix) {
                return .string(String(value.dropFirst(prefix.count)))
            }
            return .string(value)
        case "trimSuffix":
            guard let value = stringArg(0), let suffix = stringArg(1) else { return nil }
            if value.hasSuffix(suffix) {
                return .string(String(value.dropLast(suffix.count)))
            }
            return .string(value)
        case "trim":
            guard let value = stringArg(0) else { return nil }
            return .string(value.trimmingCharacters(in: .whitespacesAndNewlines))
        case "lower":
            guard let value = stringArg(0) else { return nil }
            return .string(value.lowercased())
        case "upper":
            guard let value = stringArg(0) else { return nil }
            return .string(value.uppercased())
        case "int":
            guard let first = args.first, let value = first, let number = value.intValue else { return nil }
            return .int(Int64(number))
        case "seconds":
            guard let first = args.first, let value = first, let ms = value.doubleValue else { return nil }
            return .double(ms / 1000.0)
        case "kind":
            guard let value = stringArg(0) else { return nil }
            return .string(mapKind(value))
        case "urlKind":
            guard let value = stringArg(0) else { return nil }
            return .string(inferURLKind(value))
        case "list":
            guard let first = args.first, let value = first else { return nil }
            return .array(value.asStrings().map { .string($0) })
        case "record":
            var entry: [String: JSONValue] = [:]
            for (index, optionalValue) in args.enumerated() {
                guard let value = optionalValue else { continue }
                if case let .object(fields) = value {
                    for (k, v) in fields {
                        entry[k] = v
                    }
                    continue
                }
                let rawKey = index < keys.count ? keys[index] : ""
                let key = rawKey.isEmpty ? "name" : rawKey
                entry[key] = value
            }
            return entry.isEmpty ? nil : .object(entry)
        case "first":
            guard let list = asList(args) else { return nil }
            return list.first
        case "last":
            guard let list = asList(args) else { return nil }
            return list.last
        case "empty":
            guard let first = args.first, let value = first else { return .bool(true) }
            return .bool(value.isEmpty)
        case "not":
            guard let first = args.first, let value = first else { return nil }
            return .bool(!value.asBool())
        case "regex":
            guard let value = stringArg(0), let pattern = stringArg(1), !pattern.isEmpty else { return nil }
            var group = 1
            if args.count > 2, let gVal = args[2], let parsed = gVal.asInt() {
                group = parsed
            }
            return regexGroup(text: value, pattern: pattern, group: group).map { .string($0) }
        case "replace":
            guard let value = stringArg(0), let old = stringArg(1), let fresh = stringArg(2) else { return nil }
            return .string(value.replacingOccurrences(of: old, with: fresh))
        case "substr":
            guard let value = stringArg(0), args.count >= 2, let startVal = args[1], let start = startVal.asInt() else {
                return nil
            }
            let bytes = Array(value.utf8)
            guard start >= 0 && start <= bytes.count else { return nil }
            if args.count == 2 {
                return .string(String(decoding: bytes[start..<bytes.count], as: UTF8.self))
            }
            guard let endVal = args[2], let end = endVal.asInt(), end >= start, end <= bytes.count else {
                return nil
            }
            return .string(String(decoding: bytes[start..<end], as: UTF8.self))
        case "base64Decode":
            guard let value = stringArg(0), let data = ResponseDecoder.decodeBase64Flexible(value) else { return nil }
            return .string(String(decoding: data, as: UTF8.self))
        case "base64Encode":
            guard let value = stringArg(0) else { return nil }
            return .string(Data(value.utf8).base64EncodedString())
        case "urlDecode":
            guard let value = stringArg(0) else { return nil }
            let plusFixed = value.replacingOccurrences(of: "+", with: " ")
            return plusFixed.removingPercentEncoding.map { .string($0) }
        case "urlEncode":
            guard let value = stringArg(0) else { return nil }
            return .string(urlQueryEncode(value))
        case "aesDecrypt":
            guard let value = stringArg(0) else { return nil }
            let trimmed = value.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed.isEmpty { return .string("") }
            if trimmed.hasPrefix("http://") || trimmed.hasPrefix("https://") {
                return .string(trimmed)
            }
            guard let key = stringArg(1), !key.isEmpty else { return nil }
            let iv = stringArg(2) ?? ""
            let mode = (args.count == 4 ? stringArg(3) : nil).flatMap { $0.isEmpty ? nil : $0 } ?? "cbc"
            guard let plain = try? ResponseDecoder.decryptAESBase64(
                raw: trimmed,
                key: expandEnv(key),
                iv: expandEnv(iv),
                mode: mode
            ) else {
                return nil
            }
            return .string(String(decoding: plain, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines))
        default:
            return nil
        }
    }

    static func urlQueryEncode(_ text: String) -> String {
        var allowed = CharacterSet.alphanumerics
        allowed.insert(charactersIn: "-._~ ")
        let encoded = text.addingPercentEncoding(withAllowedCharacters: allowed) ?? text
        return encoded.replacingOccurrences(of: " ", with: "+")
    }

    private static func asList(_ args: [JSONValue?]) -> [JSONValue]? {
        guard let first = args.first, let value = first else { return nil }
        if case let .array(items) = value {
            return items
        }
        return [value]
    }

    private static func regexGroup(text: String, pattern: String, group: Int) -> String? {
        guard let regex = try? NSRegularExpression(pattern: pattern) else { return nil }
        let fullRange = NSRange(text.startIndex..<text.endIndex, in: text)
        guard let match = regex.firstMatch(in: text, range: fullRange),
              group >= 0,
              group < match.numberOfRanges,
              let range = Range(match.range(at: group), in: text)
        else {
            return nil
        }
        return String(text[range])
    }
}
