import CommonCrypto
import CryptoKit
import Foundation
import Testing
@testable import LuviaCore

@Suite("Engine Helpers (Functions, SessionStore & RuleLoader)")
struct EngineHelpersTests {
    @Test("RuleFunctions maps kinds, detects URL signals and evaluates every built-in function")
    func ruleFunctionsCoverage() throws {
        // Kind & URL signal helpers
        #expect(RuleFunctions.mapKind("film") == MediaKind.movie.rawValue)
        #expect(RuleFunctions.mapKind("donghua") == MediaKind.anime.rawValue)
        #expect(RuleFunctions.mapKind("reality") == MediaKind.variety.rawValue)
        #expect(RuleFunctions.mapKind("short_drama") == MediaKind.series.rawValue)
        #expect(RuleFunctions.mapKind("mystery") == MediaKind.series.rawValue)

        #expect(RuleFunctions.kindSignal("") == "")
        #expect(RuleFunctions.kindSignal("m3u8") == "hls")
        #expect(RuleFunctions.kindSignal("mov") == "mp4")
        #expect(RuleFunctions.kindSignal("https://cdn.example/a/index.m3u8?token=1") == "hls")
        #expect(RuleFunctions.kindSignal("https://cdn.example/a/video.m4v#t=5") == "mp4")
        #expect(RuleFunctions.kindSignal("https://cdn.example/a/stream") == "")
        #expect(RuleFunctions.inferURLKind("https://cdn.example/a/stream") == "mp4")
        #expect(RuleFunctions.playbackURLKind(declared: "mp4", address: "https://cdn.example/live.m3u8") == "hls")
        #expect(RuleFunctions.playbackURLKind(declared: "hls", address: "https://cdn.example/play?id=1") == "hls")
        #expect(RuleFunctions.playbackURLKind(declared: "", address: "https://cdn.example/play?id=1") == "mp4")

        func run(_ name: String, _ args: [JSONValue?], keys: [String] = []) -> JSONValue? {
            RuleFunctions.call(name: name, args: args, keys: keys) { raw in
                raw == "${env:KEY}" ? "0123456789abcdef" : raw
            }
        }

        // String & numeric helpers
        #expect(run("coalesce", [nil, .string(""), .string("ok"), .string("later")]) == .string("ok"))
        #expect(run("coalesce", [nil, .string("")]) == nil)
        #expect(run("trimPrefix", [.string("pre-val"), .string("pre-")]) == .string("val"))
        #expect(run("trimPrefix", [.string("val"), .string("x-")]) == .string("val"))
        #expect(run("trimSuffix", [.string("val.mp4"), .string(".mp4")]) == .string("val"))
        #expect(run("trimSuffix", [.string("val"), .string(".mp4")]) == .string("val"))
        #expect(run("trim", [.string("  hi \n")]) == .string("hi"))
        #expect(run("lower", [.string("AbC")]) == .string("abc"))
        #expect(run("upper", [.string("AbC")]) == .string("ABC"))
        #expect(run("int", [.string("42")]) == .int(42))
        #expect(run("int", [.string("bad")]) == nil)
        #expect(run("seconds", [.int(2500)]) == .double(2.5))
        #expect(run("kind", [.string("anime")]) == .string("anime"))
        #expect(run("urlKind", [.string("https://a.example/x.m3u8")]) == .string("hls"))
        #expect(run("list", [.string("solo")]) == .array([.string("solo")]))
        #expect(run("list", [nil]) == nil)

        // Collections, record merging & logic
        #expect(run("record", [.object(["a": .int(1)]), .string("bob"), .int(7)], keys: ["", "user", ""]) == .object([
            "a": .int(1),
            "user": .string("bob"),
            "name": .int(7),
        ]))
        #expect(run("record", [nil]) == nil)
        #expect(run("first", [.array([.int(1), .int(2)])]) == .int(1))
        #expect(run("last", [.array([.int(1), .int(2)])]) == .int(2))
        #expect(run("first", [.string("one")]) == .string("one"))
        #expect(run("empty", [nil]) == .bool(true))
        #expect(run("empty", [.string("")]) == .bool(true))
        #expect(run("empty", [.array([.int(1)])]) == .bool(false))
        #expect(run("not", [.bool(false)]) == .bool(true))
        #expect(run("not", [nil]) == nil)

        // Regex, replace & substr
        #expect(run("regex", [.string("ep=12&x=1"), .string("ep=(\\d+)")]) == .string("12"))
        #expect(run("regex", [.string("ep=12"), .string("ep=(\\d+)"), .int(0)]) == .string("ep=12"))
        #expect(run("regex", [.string("ep=12"), .string("[unclosed")]) == nil)
        #expect(run("replace", [.string("a-b-c"), .string("-"), .string("_")]) == .string("a_b_c"))
        #expect(run("substr", [.string("abcdef"), .int(2)]) == .string("cdef"))
        #expect(run("substr", [.string("abcdef"), .int(1), .int(4)]) == .string("bcd"))
        #expect(run("substr", [.string("abc"), .int(5)]) == nil)
        #expect(run("substr", [.string("abc"), .int(2), .int(1)]) == nil)

        // Base64 & URL encoding
        let encoded = run("base64Encode", [.string("hello world")])
        #expect(encoded == .string("aGVsbG8gd29ybGQ="))
        #expect(run("base64Decode", [encoded]) == .string("hello world"))
        #expect(run("urlEncode", [.string("a b&c")]) == .string("a+b%26c"))
        #expect(run("urlDecode", [.string("a+b%26c")]) == .string("a b&c"))

        // AES decrypt paths
        #expect(run("aesDecrypt", [.string("  "), .string("${env:KEY}"), .string("")]) == .string(""))
        #expect(run("aesDecrypt", [.string("https://cdn.example/a.m3u8"), .string("${env:KEY}"), .string("")]) == .string("https://cdn.example/a.m3u8"))
        #expect(run("aesDecrypt", [.string("cipher"), .string(""), .string("")]) == nil)
        #expect(run("aesDecrypt", [.string("not-base64!!!"), .string("${env:KEY}"), .string("abcdef0123456789")]) == nil)

        let iv = "abcdef0123456789"
        let cipher = try aesCBCEncrypt(plaintext: Data("https://cdn.example/ok.m3u8".utf8), key: "0123456789abcdef", iv: iv)
        #expect(run("aesDecrypt", [.string(cipher), .string("${env:KEY}"), .string(iv), .string("cbc")]) == .string("https://cdn.example/ok.m3u8"))
        #expect(run("unknownFn", [.string("x")]) == nil)
    }

    @Test("SessionStore parses cookies, expiries, persists sessions, reclaims and reports refusals")
    func sessionStoreLifecycle() async throws {
        // Cookie & expiry parsing helpers
        let headers = [
            "sid=; Path=/; Max-Age=0",
            "other=1; Path=/",
            "sid=first; Path=/",
            "sid=fresh; Path=/; Max-Age=3600",
        ]
        #expect(SessionStore.extractSessionCookie(from: headers, name: "sid") == "fresh")
        #expect(SessionStore.parseSetCookie("malformed", name: "sid") == nil)
        #expect(SessionStore.parseSetCookie("sid=", name: "sid") == nil)

        let now = Date(timeIntervalSince1970: 1_700_000_000)
        let futureISO = ISO8601DateFormatter().string(from: now.addingTimeInterval(600))
        let ttlBody = Data(#"{"session":{"expires":"\#(futureISO)"}}"#.utf8)
        let fromBody = SessionStore.extractExpiry(
            answer: ttlBody,
            setCookies: headers,
            cookieName: "sid",
            ttlPath: "session.expires",
            now: now
        )
        #expect(fromBody != nil && abs(fromBody!.timeIntervalSince(now) - 600) < 2)

        let fromMaxAge = SessionStore.extractExpiry(
            answer: Data("{}".utf8),
            setCookies: ["sid=ok; Max-Age=120"],
            cookieName: "sid",
            ttlPath: "",
            now: now
        )
        #expect(fromMaxAge != nil && abs(fromMaxAge!.timeIntervalSince(now) - 120) < 2)

        let fromHTTPDate = SessionStore.extractExpiry(
            answer: Data("{}".utf8),
            setCookies: ["sid=ok; Expires=Wed, 21 Oct 2035 07:28:00 GMT"],
            cookieName: "sid",
            ttlPath: "",
            now: now
        )
        #expect(fromHTTPDate != nil && fromHTTPDate! > now)
        #expect(SessionStore.parseRFC3339("") == nil)
        #expect(SessionStore.parseRFC3339("2026-12-30T01:02:03.456Z") != nil)

        // End-to-end actor persistence & reclaim
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("luvia-sess-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: dir) }
        let spec = SessionConfig(
            request: RequestConfig(method: "POST", path: "/session", query: [], headers: [], body: [:], sign: nil, cookie: nil, response: "json", extract: "", decrypt: nil),
            cookie: "sid",
            ttl: ""
        )

        let counter = ClaimCounter()
        let store = SessionStore(spec: spec, sourceID: "demo", directory: dir)
        #expect(await store.anonymousID().hasPrefix("web_"))

        let firstCookie = try await store.cookie {
            let n = await counter.next()
            return HTTPWireResponse(
                statusCode: 200,
                setCookies: ["sid=tok-\(n); Max-Age=3600"],
                body: Data("{}".utf8)
            )
        }
        #expect(firstCookie == "tok-1")

        // Second store instance loads cached session from disk without claiming again.
        let reopened = SessionStore(spec: spec, sourceID: "demo", directory: dir)
        let cachedCookie = try await reopened.cookie {
            let n = await counter.next()
            return HTTPWireResponse(statusCode: 200, setCookies: ["sid=tok-\(n); Max-Age=3600"], body: Data("{}".utf8))
        }
        #expect(cachedCookie == "tok-1")
        #expect(await counter.value == 1)

        // Reclaim clears cache and claims a fresh session cookie.
        let freshCookie = try await reopened.reclaim {
            let n = await counter.next()
            return HTTPWireResponse(statusCode: 200, setCookies: ["sid=tok-\(n); Max-Age=3600"], body: Data("{}".utf8))
        }
        #expect(freshCookie == "tok-2")
        #expect(await counter.value == 2)

        // Missing cookie raises unauthorized SourceError.
        do {
            _ = try await reopened.reclaim {
                HTTPWireResponse(statusCode: 200, setCookies: ["other=x"], body: Data("{}".utf8))
            }
            Issue.record("expected unauthorized error when claim omits session cookie")
        } catch let error as SourceError {
            #expect(error.kind == .unauthorized)
        }
    }

    @Test("RuleLoader isolates malformed, mismatched and duplicate rules and resolves default directory priority")
    func ruleLoaderDiagnosticsAndPriority() throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("luvia-loader-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: root) }

        #expect(throws: (any Error).self) {
            try RuleLoader.load(directory: root.appendingPathComponent("missing"))
        }

        let validDir = root.appendingPathComponent("alpha")
        let missingRuleDir = root.appendingPathComponent("empty")
        let corruptDir = root.appendingPathComponent("broken")
        let mismatchDir = root.appendingPathComponent("wrong_name")
        let ignoredDir = root.appendingPathComponent("_ignored")
        for dir in [validDir, missingRuleDir, corruptDir, mismatchDir, ignoredDir] {
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        }

        let validJSON = """
        {
          "schemaVersion": 1,
          "id": "alpha",
          "name": "Alpha",
          "default": true,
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
        try validJSON.write(to: validDir.appendingPathComponent("rule.json"), atomically: true, encoding: .utf8)
        try "{not json".write(to: corruptDir.appendingPathComponent("rule.json"), atomically: true, encoding: .utf8)
        try validJSON.write(to: mismatchDir.appendingPathComponent("rule.json"), atomically: true, encoding: .utf8)
        try validJSON.write(to: ignoredDir.appendingPathComponent("rule.json"), atomically: true, encoding: .utf8)

        let loaded = try RuleLoader.load(directory: root)
        #expect(loaded.sources.count == 1)
        #expect(loaded.source(id: "alpha") != nil)
        #expect(loaded.defaultSource?.id == "alpha")
        #expect(loaded.diagnostics.count == 3)
        #expect(loaded.diagnostics.allSatisfy { !$0.description.isEmpty })

        let reloaded = try loaded.reload()
        #expect(reloaded.sources.count == 1)

        // defaultDirectory priority: env override -> documentsDir -> userDataDir -> bundledDir
        let docsDir = root.appendingPathComponent("docs")
        let userDir = root.appendingPathComponent("user")
        let bundledDir = root.appendingPathComponent("bundle")
        try FileManager.default.createDirectory(at: docsDir.appendingPathComponent("one"), withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: userDir.appendingPathComponent("two"), withIntermediateDirectories: true)

        let envOverride = DictionaryEnvironmentProvider([RuleLoader.envDirectoryKey: "/custom/rules"])
        #expect(RuleLoader.defaultDirectory(documentsDir: docsDir, userDataDir: userDir, bundledDir: bundledDir, environment: envOverride)?.path == "/custom/rules")
        #expect(RuleLoader.defaultDirectory(documentsDir: docsDir, userDataDir: userDir, bundledDir: bundledDir, environment: DictionaryEnvironmentProvider([:])) == docsDir)
        let emptyDocs = root.appendingPathComponent("empty-docs")
        try FileManager.default.createDirectory(at: emptyDocs, withIntermediateDirectories: true)
        #expect(RuleLoader.defaultDirectory(documentsDir: emptyDocs, userDataDir: userDir, bundledDir: bundledDir, environment: DictionaryEnvironmentProvider([:])) == userDir)
        #expect(RuleLoader.defaultDirectory(documentsDir: emptyDocs, userDataDir: emptyDocs, bundledDir: bundledDir, environment: DictionaryEnvironmentProvider([:])) == bundledDir)
    }

    @Test("BundledSeed opens desktop-compatible AES-256-GCM seed files and rejects bad inputs")
    func bundledSeedOpening() throws {
        let saltHex = String(repeating: "ab", count: BundledSeed.saltSize)
        let wrongSaltHex = String(repeating: "cd", count: BundledSeed.saltSize)
        #expect(BundledSeed.decodeSalt("short") == nil)
        #expect(BundledSeed.decodeSalt(String(repeating: "zz", count: BundledSeed.saltSize)) == nil)

        let salt = try #require(BundledSeed.decodeSalt(saltHex))
        let keyData = try #require(BundledSeed.deriveKey(salt: salt))
        #expect(keyData.count == 32)
        // Verify prefix XOR matches desktop internal/preferences/seed.go ("luvia.seed.v1").
        #expect(keyData[0] == (UInt8(ascii: "l") ^ 0xAB))
        #expect(keyData[13] == 0xAB)

        let payload = Data(#"{"secrets":{"KANJU_SECRET":" secret-value ","EMPTY":"  "}}"#.utf8)
        let nonce = try AES.GCM.Nonce(data: Data(repeating: 7, count: 12))
        let sealed = try AES.GCM.seal(payload, using: SymmetricKey(data: keyData), nonce: nonce)
        var blob = Data([1])
        blob.append(contentsOf: sealed.nonce)
        blob.append(sealed.ciphertext)
        blob.append(sealed.tag)

        let opened = try #require(BundledSeed.open(data: blob, saltHex: saltHex))
        #expect(opened == ["KANJU_SECRET": "secret-value"])
        #expect(BundledSeed.open(data: blob, saltHex: wrongSaltHex) == nil)
        #expect(BundledSeed.open(data: Data([2, 0, 0]), saltHex: saltHex) == nil)
        #expect(BundledSeed.open(data: blob.prefix(10), saltHex: saltHex) == nil)

        // File loader prefers access.seed over legacy kanju.seed.
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("luvia-seed-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: dir) }
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        #expect(BundledSeed.load(from: dir, saltHex: saltHex).isEmpty)

        try blob.write(to: dir.appendingPathComponent(BundledSeed.legacyFileName))
        #expect(BundledSeed.load(from: dir, saltHex: saltHex)["KANJU_SECRET"] == "secret-value")

        let overridePayload = Data(#"{"secrets":{"KANJU_SECRET":"primary-value"}}"#.utf8)
        let overrideSealed = try AES.GCM.seal(overridePayload, using: SymmetricKey(data: keyData), nonce: nonce)
        var overrideBlob = Data([1])
        overrideBlob.append(contentsOf: overrideSealed.nonce)
        overrideBlob.append(overrideSealed.ciphertext)
        overrideBlob.append(overrideSealed.tag)
        try overrideBlob.write(to: dir.appendingPathComponent(BundledSeed.fileName))
        #expect(BundledSeed.load(from: dir, saltHex: saltHex)["KANJU_SECRET"] == "primary-value")
    }

    private func aesCBCEncrypt(plaintext: Data, key: String, iv: String) throws -> String {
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

private actor ClaimCounter {
    private var count = 0

    func next() -> Int {
        count += 1
        return count
    }

    var value: Int { count }
}
