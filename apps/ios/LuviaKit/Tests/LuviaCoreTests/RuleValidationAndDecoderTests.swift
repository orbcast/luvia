import CommonCrypto
import Foundation
import LuviaCore
import Testing
import zlib

@Suite("Rule Decoding, Validation & Response Decoding")
struct RuleValidationAndDecoderTests {
    @Test("Rejects unknown top-level rule fields")
    func rejectsUnknownFields() {
        let json = """
        {
          "schemaVersion": 1,
          "id": "demo",
          "name": "Demo",
          "baseURL": "https://example.test",
          "extraField": true
        }
        """
        #expect(throws: (any Error).self) {
            try RuleDecoder.decode(Data(json.utf8))
        }
    }

    @Test("Applies transport defaults when omitted")
    func appliesDefaults() throws {
        let json = """
        {
          "schemaVersion": 1,
          "id": "demo",
          "name": "Demo",
          "baseURL": "https://example.test",
          "home": {
            "steps": [{"op": "request", "as": "res", "path": "/home"}],
            "output": {
              "from": "res.sections[*]",
              "fields": {"title": "title"},
              "cards": {"from": "cards[*]", "fields": {"id": "id", "title": "title"}}
            }
          }
        }
        """
        let rule = try RuleDecoder.decode(Data(json.utf8))
        #expect(rule.http.timeoutMs == RuleDefaults.timeoutMs)
        #expect(rule.http.retries == RuleDefaults.retries)
        #expect(rule.http.concurrency == RuleDefaults.concurrency)
        try RuleValidator.validate(rule)
    }

    @Test("Rejects empty retryWhen matcher")
    func rejectsEmptyRetryWhen() throws {
        let json = """
        {
          "schemaVersion": 1,
          "id": "demo",
          "name": "Demo",
          "baseURL": "https://example.test",
          "http": {"retryWhen": [{"status": 503}]},
          "home": {
            "steps": [{"op": "request", "as": "res", "path": "/home"}],
            "output": {
              "from": "res.sections[*]",
              "fields": {"title": "title"},
              "cards": {"from": "cards[*]", "fields": {"id": "id", "title": "title"}}
            }
          }
        }
        """
        let rule = try RuleDecoder.decode(Data(json.utf8))
        #expect(throws: (any Error).self) {
            try RuleValidator.validate(rule)
        }
    }

    @Test("Extracts _ROUTER_DATA ignoring braces inside strings")
    func extractsRouterDataWithBraces() throws {
        let html = """
        <script>
        if (window._ROUTER_DATA) { console.log("ok"); }
        window._ROUTER_DATA = {"title": "A {B} C", "nested": {"x": 42}};
        </script>
        """
        let decoded = try ResponseDecoder.decode(
            body: Data(html.utf8),
            responseShape: ResponseShape.routerData,
            extractPattern: "",
            sourceID: "demo",
            op: "home",
            step: "home.steps[0]"
        )
        let title = decoded.objectValue?["title"]?.stringValue
        #expect(title == "A {B} C")
        #expect(decoded.objectValue?["nested"]?.objectValue?["x"]?.intValue == 42)
    }

    @Test("Decodes gzip-compressed JSON documents transparently")
    func decodesGzipDocument() throws {
        let plain = Data(#"{"items":[[0,1,16777215,25,"hello"]]}"#.utf8)
        let compressed = try gzipCompress(plain)
        let decoded = try ResponseDecoder.decodeMaybeCompressed(compressed)
        let first = decoded.objectValue?["items"]?.arrayValue?.first?.arrayValue?[4].stringValue
        #expect(first == "hello")
    }

    @Test("Decrypts AES-128-CBC base64 payload")
    func decryptsAESCBC() throws {
        let key = "0123456789abcdef"
        let iv = "abcdef0123456789"
        let plaintext = Data(#"{"url":"https://cdn.example/video.m3u8"}"#.utf8)
        let cipherBase64 = try aesCBCEncryptBase64(plaintext: plaintext, key: key, iv: iv)
        let decrypted = try ResponseDecoder.decryptAESBase64(raw: cipherBase64, key: key, iv: iv, mode: "aes-128-cbc")
        #expect(decrypted == plaintext)
    }

    @Test("RuleLoader discovers sorted environment variable placeholders across rule files")
    func discoversEnvPlaceholders() throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("luvia-env-scan-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: root) }
        let sourceA = root.appendingPathComponent("alpha")
        let sourceB = root.appendingPathComponent("beta")
        let ignored = root.appendingPathComponent("_draft")
        try FileManager.default.createDirectory(at: sourceA, withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: sourceB, withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: ignored, withIntermediateDirectories: true)

        try "{\"secret\":\"${env:BETA_KEY}\",\"alt\":\"${env:ALPHA_KEY}\"}".write(
            to: sourceA.appendingPathComponent("rule.json"), atomically: true, encoding: .utf8
        )
        try "{\"token\":\"${env:ALPHA_KEY}\"}".write(
            to: sourceB.appendingPathComponent("rule.json"), atomically: true, encoding: .utf8
        )
        try "{\"skip\":\"${env:IGNORED_KEY}\"}".write(
            to: ignored.appendingPathComponent("rule.json"), atomically: true, encoding: .utf8
        )

        let discovered = RuleLoader.environmentVariableNames(in: root)
        #expect(discovered == ["ALPHA_KEY", "BETA_KEY"])
    }

    private func gzipCompress(_ input: Data) throws -> Data {
        var stream = z_stream()
        #expect(deflateInit2_(&stream, Z_DEFAULT_COMPRESSION, Z_DEFLATED, 15 + 16, 8, Z_DEFAULT_STRATEGY, ZLIB_VERSION, Int32(MemoryLayout<z_stream>.size)) == Z_OK)
        defer { deflateEnd(&stream) }
        var output = Data()
        var buffer = [UInt8](repeating: 0, count: 1024)
        input.withUnsafeBytes { rawIn in
            stream.next_in = UnsafeMutablePointer<Bytef>(mutating: rawIn.bindMemory(to: Bytef.self).baseAddress)
            stream.avail_in = uInt(input.count)
            repeat {
                let produced = buffer.withUnsafeMutableBufferPointer { rawOut -> Int in
                    stream.next_out = rawOut.baseAddress
                    stream.avail_out = uInt(rawOut.count)
                    _ = deflate(&stream, Z_FINISH)
                    return rawOut.count - Int(stream.avail_out)
                }
                if produced > 0 {
                    output.append(contentsOf: buffer[0..<produced])
                }
            } while stream.avail_out == 0
        }
        return output
    }

    private func aesCBCEncryptBase64(plaintext: Data, key: String, iv: String) throws -> String {
        let keyData = Data(key.utf8)
        let ivData = Data(iv.utf8)
        let outSize = plaintext.count + kCCBlockSizeAES128
        var outBuffer = Data(count: outSize)
        var outLength = 0
        let status = outBuffer.withUnsafeMutableBytes { outBytes in
            plaintext.withUnsafeBytes { inBytes in
                keyData.withUnsafeBytes { keyBytes in
                    ivData.withUnsafeBytes { ivBytes in
                        CCCrypt(
                            CCOperation(kCCEncrypt),
                            CCAlgorithm(kCCAlgorithmAES),
                            CCOptions(kCCOptionPKCS7Padding),
                            keyBytes.baseAddress,
                            keyData.count,
                            ivBytes.baseAddress,
                            inBytes.baseAddress,
                            plaintext.count,
                            outBytes.baseAddress,
                            outSize,
                            &outLength
                        )
                    }
                }
            }
        }
        #expect(status == kCCSuccess)
        outBuffer.count = outLength
        return outBuffer.base64EncodedString()
    }
}
