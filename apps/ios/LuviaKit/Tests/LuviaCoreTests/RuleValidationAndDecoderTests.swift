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

    @Test("JSONValue preserves numbers, converts types and round-trips Codable and JSON bytes")
    func jsonValueConversions() throws {
        #expect(JSONValue.null.asString() == "")
        #expect(JSONValue.null.isEmpty)
        #expect(JSONValue.null.asStrings().isEmpty)
        #expect(JSONValue.bool(true).asString() == "true")
        #expect(JSONValue.bool(false).asBool() == false)
        #expect(JSONValue.int(42).doubleValue == 42.0)
        #expect(JSONValue.int(42).asBool() == true)
        #expect(JSONValue.int(0).asBool() == false)
        #expect(JSONValue.double(3.0).asString() == "3")
        #expect(JSONValue.double(3.25).asString() == "3.25")
        #expect(JSONValue.double(3.25).doubleValue == 3.25)
        #expect(JSONValue.double(3.0).intValue == 3)
        #expect(JSONValue.double(3.25).intValue == nil)
        #expect(JSONValue.double(3.9).asInt() == 3)
        #expect(JSONValue.double(.infinity).asInt() == nil)
        #expect(JSONValue.string("yes").asBool() == true)
        #expect(JSONValue.string(" 12 ").intValue == 12)
        #expect(JSONValue.string(" 1.5 ").doubleValue == 1.5)
        #expect(JSONValue.string(" 7 ").asInt() == 7)
        #expect(JSONValue.array([.string("a"), .string(""), .int(2)]).asString() == "a,,2")
        #expect(JSONValue.array([.string("a"), .string(""), .int(2)]).asStrings() == ["a", "2"])
        #expect(JSONValue.array([]).isEmpty)
        #expect(JSONValue.object(["k": .int(1)]).asString() == "[object]")
        #expect(JSONValue.string("solo").asStrings() == ["solo"])

        let original: JSONValue = .object([
            "n": .int(7),
            "f": .double(1.5),
            "b": .bool(true),
            "s": .string("hi"),
            "nil": .null,
            "a": .array([.int(1), .string("x")]),
        ])
        let encoded = try original.toJSONData()
        #expect(try JSONValue.parse(encoded) == original)

        let codableData = try JSONEncoder().encode(original)
        let decoded = try JSONDecoder().decode(JSONValue.self, from: codableData)
        #expect(decoded == original)
    }

    @Test("RuleValue decodes, serializes and rejects malformed forms")
    func ruleValueFormsAndErrors() throws {
        #expect(try RuleValue.fromJSON(.null).isUnset)
        #expect(try RuleValue.fromJSON(.null).toJSON() == .null)

        let sel = try RuleValue.fromJSON(.string("res.cards[*]"))
        #expect(sel.toJSON() == .string("res.cards[*]"))

        let tpl = try RuleValue.fromJSON(.object(["template": .string("ep-{id}")]))
        #expect(tpl.toJSON() == .object(["template": .string("ep-{id}")]))

        let lit = try RuleValue.fromJSON(.object(["literal": .int(9)]))
        #expect(lit.toJSON() == .object(["literal": .int(9)]))

        let fnJSON: JSONValue = .object([
            "fn": .string("record"),
            "args": .array([.string("a"), .string("b")]),
            "keys": .array([.string("first"), .string("second")]),
        ])
        let fnVal = try RuleValue.fromJSON(fnJSON)
        #expect(fnVal.toJSON() == fnJSON)

        let badForms: [JSONValue] = [
            .int(5),
            .object([:]),
            .object(["extra": .int(1)]),
            .object(["args": .array([])]),
            .object(["fn": .string("trim"), "template": .string("x")]),
            .object(["fn": .string("")]),
            .object(["fn": .string("trim"), "args": .string("bad")]),
            .object(["fn": .string("record"), "args": .array([.string("a")]), "keys": .array([.string("k1"), .string("k2")])]),
            .object(["fn": .string("record"), "args": .array([.string("a")]), "keys": .array([.string("")])]),
            .object(["template": .int(1)]),
        ]
        for bad in badForms {
            #expect(throws: (any Error).self) {
                try RuleValue.fromJSON(bad)
            }
        }
    }

    @Test("Selector parses, resolves wildcards, keys, lookups and rejects bad syntax")
    func selectorParsingAndResolution() throws {
        let doc = try JSONValue.parse(Data(#"""
        {
          "items": [
            {"id": 10, "name": "First", "weird\"key": "ok"},
            {"id": 20, "name": "Second"}
          ]
        }
        """#.utf8))

        let wildcard = try Selector.parse("items[*].name")
        #expect(wildcard.description == "items[*].name")
        #expect(wildcard.root == "items")
        #expect(wildcard.resolve(in: doc) == .array([.string("First"), .string("Second")]))

        let keyed = try Selector.parse("items[idx].name").withKeys(["idx": 1])
        #expect(keyed.keyNames == ["idx"])
        #expect(keyed.description == "items[idx].name")
        #expect(keyed.resolve(in: doc) == .string("Second"))

        let lookup = try Selector.parse("items[by:id].name").withValues(["id": 20])
        #expect(lookup.byFields == ["id"])
        #expect(lookup.description == "items[by:id].name")
        #expect(lookup.resolve(in: doc) == .string("Second"))

        let quoted = try Selector.parse("item[\"weird\\\"key\"]")
        let firstItem = try #require(doc.objectValue?["items"]?.arrayValue?.first)
        #expect(quoted.resolve(in: .object(["item": firstItem])) == .string("ok"))

        let leadingIndex = try Selector.parse("0.name")
        #expect(leadingIndex.readsItem)
        #expect(leadingIndex.resolve(in: .array([.object(["name": .string("Zero")])])) == .string("Zero"))

        #expect(try Selector.parse("item").isBareItem)

        let badSelectors = [
            "",
            "items[0",
            "items.",
            "items[*",
            "items[\"unclosed]",
            "items[\"\"]",
            "items[by:1bad]",
            "items[1bad]",
            "a!b",
        ]
        for bad in badSelectors {
            #expect(throws: (any Error).self) {
                try Selector.parse(bad)
            }
        }
    }

    @Test("RuleValidator catches invalid schemas, auth, session, paginate, extract and manifest configs")
    func validatorErrorPaths() {
        let cases: [String] = [
            // Wrong schemaVersion
            #"{"schemaVersion":2,"id":"d","name":"D","baseURL":"https://e.test"}"#,
            // Bad id
            #"{"schemaVersion":1,"id":"1bad","name":"D","baseURL":"https://e.test"}"#,
            // Empty name
            #"{"schemaVersion":1,"id":"d","name":" ","baseURL":"https://e.test"}"#,
            // Non-http baseURL
            #"{"schemaVersion":1,"id":"d","name":"D","baseURL":"ftp://e.test"}"#,
            // Query in baseURL
            #"{"schemaVersion":1,"id":"d","name":"D","baseURL":"https://e.test?a=1"}"#,
            // No operation block
            #"{"schemaVersion":1,"id":"d","name":"D","baseURL":"https://e.test"}"#,
            // Negative minIntervalMs
            #"{"schemaVersion":1,"id":"d","name":"D","baseURL":"https://e.test","http":{"minIntervalMs":-1},"home":{"steps":[{"op":"request","as":"r","path":"/h"}],"output":{"from":"r[*]","fields":{"title":"t"},"cards":{"from":"c[*]","fields":{"id":"id","title":"t"}}}}}"#,
            // Invalid sign timestampUnit
            #"{"schemaVersion":1,"id":"d","name":"D","baseURL":"https://e.test","sign":{"secret":"s","message":"{path}","timestampUnit":"ns","encoding":"hex","nonceBytes":8,"headers":[{"name":"X-Sig","value":"{signature}"}]},"home":{"steps":[{"op":"request","as":"r","path":"/h"}],"output":{"from":"r[*]","fields":{"title":"t"},"cards":{"from":"c[*]","fields":{"id":"id","title":"t"}}}}}"#,
            // Session path not starting with /
            #"{"schemaVersion":1,"id":"d","name":"D","baseURL":"https://e.test","session":{"cookie":"sid","request":{"path":"https://other.test/s"}},"home":{"steps":[{"op":"request","as":"r","path":"/h"}],"output":{"from":"r[*]","fields":{"title":"t"},"cards":{"from":"c[*]","fields":{"id":"id","title":"t"}}}}}"#,
            // Session with cookie:false
            #"{"schemaVersion":1,"id":"d","name":"D","baseURL":"https://e.test","session":{"cookie":"sid","request":{"path":"/s","cookie":false}},"home":{"steps":[{"op":"request","as":"r","path":"/h"}],"output":{"from":"r[*]","fields":{"title":"t"},"cards":{"from":"c[*]","fields":{"id":"id","title":"t"}}}}}"#,
            // Manifest without segments
            #"{"schemaVersion":1,"id":"d","name":"D","baseURL":"https://e.test","manifest":{"steps":[{"op":"request","as":"r","path":"/m"}],"output":{"from":"r","fields":{"source":"s"}}}}"#,
            // Segments without manifest
            #"{"schemaVersion":1,"id":"d","name":"D","baseURL":"https://e.test","segments":{"steps":[],"output":{"from":"document[*]","fields":{"text":"t"}},"list":{"from":"r[*]","url":"u"}}}"#,
            // Paginate invalid mode
            #"{"schemaVersion":1,"id":"d","name":"D","baseURL":"https://e.test","home":{"steps":[{"op":"paginate","as":"r","path":"/h","mode":"cursor","size":10,"maxPages":2,"items":"r[*]"}],"output":{"from":"r[*]","fields":{"title":"t"},"cards":{"from":"c[*]","fields":{"id":"id","title":"t"}}}}}"#,
            // Extract missing capture group
            #"{"schemaVersion":1,"id":"d","name":"D","baseURL":"https://e.test","home":{"steps":[{"op":"request","as":"r","path":"/h","response":"extract","extract":"abc"}],"output":{"from":"r[*]","fields":{"title":"t"},"cards":{"from":"c[*]","fields":{"id":"id","title":"t"}}}}}"#,
            // Decrypt CBC missing IV
            #"{"schemaVersion":1,"id":"d","name":"D","baseURL":"https://e.test","home":{"steps":[{"op":"request","as":"r","path":"/h","decrypt":{"mode":"aes-128-cbc","key":"k"}}],"output":{"from":"r[*]","fields":{"title":"t"},"cards":{"from":"c[*]","fields":{"id":"id","title":"t"}}}}}"#,
            // Updates missing days
            #"{"schemaVersion":1,"id":"d","name":"D","baseURL":"https://e.test","updates":{"steps":[{"op":"request","as":"r","path":"/u"}],"output":{"from":"r[*]","cards":{"from":"c[*]","fields":{"id":"id","title":"t"}}}}}"#,
            // Duplicate step variable
            #"{"schemaVersion":1,"id":"d","name":"D","baseURL":"https://e.test","home":{"steps":[{"op":"request","as":"r","path":"/h"},{"op":"request","as":"r","path":"/h2"}],"output":{"from":"r[*]","fields":{"title":"t"},"cards":{"from":"c[*]","fields":{"id":"id","title":"t"}}}}}"#,
        ]

        for json in cases {
            #expect(throws: (any Error).self) {
                let rule = try RuleDecoder.decode(Data(json.utf8))
                try RuleValidator.validate(rule)
            }
        }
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
