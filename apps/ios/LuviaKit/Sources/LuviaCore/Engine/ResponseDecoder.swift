import CommonCrypto
import Foundation
import zlib

public enum ResponseDecoder {
    public static let maxWindowBytes = 8 * 1024 * 1024

    public static func decode(
        body: Data,
        responseShape: String,
        extractPattern: String,
        sourceID: String,
        op: String,
        step: String
    ) throws -> JSONValue {
        let payload: Data
        switch responseShape {
        case ResponseShape.routerData:
            guard let extracted = extractRouterData(from: body) else {
                throw SourceError(
                    kind: .invalidResponse,
                    source: sourceID,
                    op: op,
                    step: step,
                    detail: "response carries no router data"
                )
            }
            payload = extracted
        case ResponseShape.extract:
            guard let extracted = extractFirstGroup(from: body, pattern: extractPattern) else {
                throw SourceError(
                    kind: .invalidResponse,
                    source: sourceID,
                    op: op,
                    step: step,
                    detail: "response did not match \"\(extractPattern)\""
                )
            }
            payload = extracted
        case ResponseShape.raw:
            return .string(String(decoding: body, as: UTF8.self))
        default:
            payload = body
        }

        do {
            return try JSONValue.parse(payload)
        } catch {
            throw SourceError(
                kind: .invalidResponse,
                source: sourceID,
                op: op,
                step: step,
                detail: "response is not JSON: \(error)"
            )
        }
    }

    /// Scans for `_ROUTER_DATA = { ... }` and returns the first brace-balanced
    /// JSON object that parses cleanly.
    public static func extractRouterData(from body: Data) -> Data? {
        let marker = Array("_ROUTER_DATA".utf8)
        let bytes = Array(body)
        var searchStart = 0

        while searchStart <= bytes.count - marker.count {
            guard let markerIndex = findSubsequence(marker, in: bytes, from: searchStart) else {
                return nil
            }
            var cursor = markerIndex + marker.count
            searchStart = cursor
            while cursor < bytes.count && isWhitespace(bytes[cursor]) {
                cursor += 1
            }
            guard cursor < bytes.count && bytes[cursor] == UInt8(ascii: "=") else {
                continue
            }
            cursor += 1
            while cursor < bytes.count && isWhitespace(bytes[cursor]) {
                cursor += 1
            }
            guard cursor < bytes.count && bytes[cursor] == UInt8(ascii: "{") else {
                continue
            }
            if let end = scanBalancedObjectEnd(in: bytes, start: cursor) {
                let slice = Data(bytes[cursor...end])
                if (try? JSONSerialization.jsonObject(with: slice, options: [])) != nil {
                    return slice
                }
            }
        }
        return nil
    }

    public static func extractFirstGroup(from body: Data, pattern: String) -> Data? {
        let text = String(decoding: body, as: UTF8.self)
        guard let regex = try? NSRegularExpression(pattern: pattern) else { return nil }
        let fullRange = NSRange(text.startIndex..<text.endIndex, in: text)
        guard let match = regex.firstMatch(in: text, range: fullRange),
              match.numberOfRanges >= 2,
              let range = Range(match.range(at: 1), in: text)
        else {
            return nil
        }
        return Data(text[range].utf8)
    }

    /// Decodes a document that may be gzip-, zlib-, or raw-deflate-compressed
    /// regardless of its declared Content-Encoding header.
    public static func decodeMaybeCompressed(_ body: Data, maxBytes: Int = maxWindowBytes) throws -> JSONValue {
        let bytes = Array(body)
        var payload = body

        if bytes.count >= 2 && bytes[0] == 0x1F && bytes[1] == 0x8B {
            payload = try inflate(body, windowBits: 15 + 16, maxBytes: maxBytes)
        } else if bytes.count >= 2 && bytes[0] == 0x78 && ((0x78 << 8) | Int(bytes[1])) % 31 == 0 {
            payload = try inflate(body, windowBits: 15, maxBytes: maxBytes)
        }

        if let decoded = try? JSONValue.parse(payload) {
            return decoded
        }

        if let first = bytes.first, first != UInt8(ascii: "{"), first != UInt8(ascii: "[") {
            if let unpacked = try? inflate(body, windowBits: -15, maxBytes: maxBytes),
               let decoded = try? JSONValue.parse(unpacked)
            {
                return decoded
            }
        }

        throw RuleError.invalid("document is not JSON")
    }

    public static func decryptAESBase64(raw: String, key: String, iv: String, mode: String) throws -> Data {
        let cleaned = raw
            .replacingOccurrences(of: "\r", with: "")
            .replacingOccurrences(of: "\n", with: "")
            .replacingOccurrences(of: " ", with: "")
            .replacingOccurrences(of: "\t", with: "")
            .trimmingCharacters(in: .whitespacesAndNewlines)

        guard let ciphertext = decodeBase64Flexible(cleaned),
              !ciphertext.isEmpty,
              ciphertext.count % kCCBlockSizeAES128 == 0
        else {
            throw RuleError.invalid("invalid base64 ciphertext")
        }

        let keyData = Data(key.utf8)
        guard keyData.count == kCCKeySizeAES128 || keyData.count == kCCKeySizeAES192 || keyData.count == kCCKeySizeAES256 else {
            throw RuleError.invalid("invalid aes key length \(keyData.count)")
        }

        let normalizedMode = mode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let options: CCOptions
        let useIV: Bool
        switch normalizedMode {
        case "", "cbc", "aes-128-cbc":
            options = CCOptions(kCCOptionPKCS7Padding)
            useIV = true
        case "ecb", "aes-128-ecb":
            options = CCOptions(kCCOptionECBMode | kCCOptionPKCS7Padding)
            useIV = false
        default:
            throw RuleError.invalid("unsupported aes mode \"\(mode)\"")
        }

        let ivData = Data(iv.utf8)
        if useIV && ivData.count != kCCBlockSizeAES128 {
            throw RuleError.invalid("invalid aes cbc iv length \(ivData.count)")
        }

        let outCapacity = ciphertext.count + kCCBlockSizeAES128
        var outBuffer = Data(count: outCapacity)
        var numBytesDecrypted = 0

        let status: CCCryptorStatus = outBuffer.withUnsafeMutableBytes { outBytes in
            ciphertext.withUnsafeBytes { inBytes in
                keyData.withUnsafeBytes { keyBytes in
                    ivData.withUnsafeBytes { ivBytes in
                        CCCrypt(
                            CCOperation(kCCDecrypt),
                            CCAlgorithm(kCCAlgorithmAES),
                            options,
                            keyBytes.baseAddress,
                            keyData.count,
                            useIV ? ivBytes.baseAddress : nil,
                            inBytes.baseAddress,
                            ciphertext.count,
                            outBytes.baseAddress,
                            outCapacity,
                            &numBytesDecrypted
                        )
                    }
                }
            }
        }

        guard status == kCCSuccess else {
            throw RuleError.invalid("aes decrypt failed with status \(status)")
        }
        outBuffer.count = numBytesDecrypted
        return outBuffer
    }

    public static func decodeBase64Flexible(_ text: String) -> Data? {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if let data = Data(base64Encoded: trimmed) {
            return data
        }
        let standard = trimmed
            .replacingOccurrences(of: "-", with: "+")
            .replacingOccurrences(of: "_", with: "/")
        let remainder = standard.count % 4
        let padded = remainder == 0 ? standard : standard + String(repeating: "=", count: 4 - remainder)
        return Data(base64Encoded: padded)
    }

    private static func inflate(_ input: Data, windowBits: Int32, maxBytes: Int) throws -> Data {
        var stream = z_stream()
        let initStatus = inflateInit2_(
            &stream,
            windowBits,
            ZLIB_VERSION,
            Int32(MemoryLayout<z_stream>.size)
        )
        guard initStatus == Z_OK else {
            throw RuleError.invalid("compressed document header is unreadable")
        }
        defer { inflateEnd(&stream) }

        var output = Data()
        let chunkSize = 32 * 1024
        var chunk = [UInt8](repeating: 0, count: chunkSize)

        let inflateStatus: Int32 = input.withUnsafeBytes { rawInput in
            guard let base = rawInput.bindMemory(to: Bytef.self).baseAddress else {
                return Z_DATA_ERROR
            }
            stream.next_in = UnsafeMutablePointer<Bytef>(mutating: base)
            stream.avail_in = uInt(input.count)

            var status: Int32 = Z_OK
            repeat {
                let produced = chunk.withUnsafeMutableBufferPointer { buffer -> Int in
                    stream.next_out = buffer.baseAddress
                    stream.avail_out = uInt(chunkSize)
                    status = zlib.inflate(&stream, Z_NO_FLUSH)
                    return chunkSize - Int(stream.avail_out)
                }
                if produced > 0 {
                    let remaining = max(0, maxBytes - output.count)
                    let take = min(produced, remaining)
                    if take > 0 {
                        output.append(contentsOf: chunk[0..<take])
                    }
                    if output.count >= maxBytes && status != Z_STREAM_END {
                        return Z_BUF_ERROR
                    }
                }
            } while status == Z_OK
            return status
        }

        guard inflateStatus == Z_STREAM_END else {
            throw RuleError.invalid("compressed document is truncated")
        }
        return output
    }

    private static func findSubsequence(_ needle: [UInt8], in haystack: [UInt8], from start: Int) -> Int? {
        guard !needle.isEmpty, start + needle.count <= haystack.count else { return nil }
        let limit = haystack.count - needle.count
        for index in start...limit {
            var matched = true
            for offset in 0..<needle.count {
                if haystack[index + offset] != needle[offset] {
                    matched = false
                    break
                }
            }
            if matched { return index }
        }
        return nil
    }

    private static func scanBalancedObjectEnd(in bytes: [UInt8], start: Int) -> Int? {
        guard start < bytes.count && bytes[start] == UInt8(ascii: "{") else { return nil }
        var depth = 0
        var inString = false
        var escaped = false
        for index in start..<bytes.count {
            let byte = bytes[index]
            if inString {
                if escaped {
                    escaped = false
                } else if byte == UInt8(ascii: "\\") {
                    escaped = true
                } else if byte == UInt8(ascii: "\"") {
                    inString = false
                }
                continue
            }
            if byte == UInt8(ascii: "\"") {
                inString = true
            } else if byte == UInt8(ascii: "{") {
                depth += 1
            } else if byte == UInt8(ascii: "}") {
                depth -= 1
                if depth == 0 {
                    return index
                }
            }
        }
        return nil
    }

    private static func isWhitespace(_ byte: UInt8) -> Bool {
        byte == UInt8(ascii: " ") || byte == UInt8(ascii: "\t")
            || byte == UInt8(ascii: "\r") || byte == UInt8(ascii: "\n")
    }
}
