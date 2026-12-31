import Foundation

struct StoredSession: Codable, Sendable {
    var cookie: String
    var expiresAt: Date?

    enum CodingKeys: String, CodingKey {
        case cookie
        case expiresAt = "expires_at"
    }

    func isAlive(now: Date = Date()) -> Bool {
        guard !cookie.isEmpty else { return false }
        guard let expiresAt else { return true }
        return now < expiresAt
    }
}

actor SessionStore {
    private static let fileName = "sessions.json"

    let spec: SessionConfig
    private let sourceID: String
    private let directory: URL?
    private let anonIDValue: String

    private var current: StoredSession?
    private var loaded = false
    private var reclaiming = false

    init(spec: SessionConfig, sourceID: String, directory: URL?) {
        self.spec = spec
        self.sourceID = sourceID
        self.directory = directory
        self.anonIDValue = "web_\(UUID().uuidString.lowercased())"
    }

    func anonymousID() -> String {
        anonIDValue
    }

    func cookie(
        claim: @Sendable () async throws -> HTTPWireResponse
    ) async throws -> String {
        if !loaded {
            loaded = true
            current = readCache()
        }
        if let current, current.isAlive() {
            return current.cookie
        }
        return try await claimAndStore(claim: claim)
    }

    func reclaim(
        claim: @Sendable () async throws -> HTTPWireResponse
    ) async throws -> String {
        if reclaiming, let current, current.isAlive() {
            return current.cookie
        }
        current = nil
        loaded = true
        removeCache()
        return try await claimAndStore(claim: claim)
    }

    private func claimAndStore(
        claim: @Sendable () async throws -> HTTPWireResponse
    ) async throws -> String {
        reclaiming = true
        defer { reclaiming = false }

        let wire = try await claim()
        let cookieValue = Self.extractSessionCookie(from: wire.setCookies, name: spec.cookie)
        guard !cookieValue.isEmpty else {
            throw SourceError(
                kind: .unauthorized,
                source: sourceID,
                op: "session",
                detail: "session claim refused (status \(wire.statusCode), set-cookie count: \(wire.setCookies.count))"
            )
        }
        let expiry = Self.extractExpiry(answer: wire.body, setCookies: wire.setCookies, cookieName: spec.cookie, ttlPath: spec.ttl)
        let session = StoredSession(cookie: cookieValue, expiresAt: expiry)
        current = session
        writeCache(session)
        return cookieValue
    }

    /// The last non-empty value for `name` wins: upstreams often clear old
    /// Path/Domain variants before emitting the fresh session cookie.
    static func extractSessionCookie(from setCookies: [String], name: String) -> String {
        var value = ""
        for header in setCookies {
            if let found = parseSetCookie(header, name: name) {
                value = found
            }
        }
        return value
    }

    static func parseSetCookie(_ header: String, name: String) -> String? {
        let pair = header.split(separator: ";", maxSplits: 1, omittingEmptySubsequences: false).first ?? ""
        let parts = pair.split(separator: "=", maxSplits: 1, omittingEmptySubsequences: false)
        guard parts.count == 2 else { return nil }
        let key = parts[0].trimmingCharacters(in: .whitespaces)
        let value = parts[1].trimmingCharacters(in: .whitespaces)
        guard key == name, !value.isEmpty else { return nil }
        return value
    }

    static func extractExpiry(
        answer: Data,
        setCookies: [String],
        cookieName: String,
        ttlPath: String,
        now: Date = Date()
    ) -> Date? {
        let trimmedTTL = ttlPath.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmedTTL.isEmpty,
           let json = try? JSONValue.parse(answer),
           let raw = lookupField(in: json, path: trimmedTTL)?.stringValue,
           let instant = parseRFC3339(raw),
           instant > now
        {
            return instant
        }
        var best: Date?
        for header in setCookies {
            if let candidate = parseSetCookieExpiry(header, name: cookieName, now: now) {
                if best == nil || candidate > best! {
                    best = candidate
                }
            }
        }
        return best
    }

    private static func parseSetCookieExpiry(_ header: String, name: String, now: Date) -> Date? {
        guard parseSetCookie(header, name: name) != nil else { return nil }
        let segments = header.split(separator: ";").dropFirst()
        for segment in segments {
            let parts = segment.split(separator: "=", maxSplits: 1, omittingEmptySubsequences: false)
            guard parts.count == 2 else { continue }
            let key = parts[0].trimmingCharacters(in: .whitespaces).lowercased()
            let value = parts[1].trimmingCharacters(in: .whitespaces)
            switch key {
            case "max-age":
                if let seconds = Int(value), seconds > 0 {
                    return now.addingTimeInterval(TimeInterval(seconds))
                }
            case "expires":
                if let date = parseHTTPDate(value) {
                    return date > now ? date : nil
                }
            default:
                continue
            }
        }
        return nil
    }

    private static func lookupField(in root: JSONValue, path: String) -> JSONValue? {
        var current = root
        for part in path.split(separator: ".") {
            guard case let .object(dict) = current, let next = dict[String(part)] else {
                return nil
            }
            current = next
        }
        return current
    }

    static func parseRFC3339(_ text: String) -> Date? {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        let withFrac = ISO8601DateFormatter()
        withFrac.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let date = withFrac.date(from: trimmed) { return date }
        let plain = ISO8601DateFormatter()
        plain.formatOptions = [.withInternetDateTime]
        return plain.date(from: trimmed)
    }

    private static func parseHTTPDate(_ text: String) -> Date? {
        let formats = [
            "EEE, dd MMM yyyy HH:mm:ss zzz",
            "EEEE, dd-MMM-yy HH:mm:ss zzz",
            "EEE MMM d HH:mm:ss yyyy",
        ]
        for format in formats {
            let formatter = DateFormatter()
            formatter.locale = Locale(identifier: "en_US_POSIX")
            formatter.timeZone = TimeZone(secondsFromGMT: 0)
            formatter.dateFormat = format
            if let date = formatter.date(from: text) {
                return date
            }
        }
        return nil
    }

    private func readCache() -> StoredSession? {
        guard let directory else { return nil }
        let fileURL = directory.appendingPathComponent(Self.fileName)
        guard let data = try? Data(contentsOf: fileURL) else { return nil }
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        guard let map = try? decoder.decode([String: StoredSession].self, from: data),
              let entry = map[sourceID],
              entry.isAlive()
        else {
            return nil
        }
        return entry
    }

    private func writeCache(_ entry: StoredSession) {
        guard let directory else { return }
        let fm = FileManager.default
        try? fm.createDirectory(at: directory, withIntermediateDirectories: true)
        let fileURL = directory.appendingPathComponent(Self.fileName)
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        var map = (try? Data(contentsOf: fileURL)).flatMap { try? decoder.decode([String: StoredSession].self, from: $0) } ?? [:]
        map[sourceID] = entry

        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        encoder.dateEncodingStrategy = .iso8601
        guard var data = try? encoder.encode(map) else { return }
        data.append(UInt8(ascii: "\n"))
        let tempURL = directory.appendingPathComponent(".sessions-\(UUID().uuidString).tmp")
        do {
            try data.write(to: tempURL, options: [.atomic])
            if fm.fileExists(atPath: fileURL.path) {
                _ = try fm.replaceItemAt(fileURL, withItemAt: tempURL)
            } else {
                try fm.moveItem(at: tempURL, to: fileURL)
            }
            try? fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: fileURL.path)
        } catch {
            try? fm.removeItem(at: tempURL)
        }
    }

    private func removeCache() {
        guard let directory else { return }
        let fm = FileManager.default
        let fileURL = directory.appendingPathComponent(Self.fileName)
        guard let data = try? Data(contentsOf: fileURL) else { return }
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        guard var map = try? decoder.decode([String: StoredSession].self, from: data),
              map.removeValue(forKey: sourceID) != nil
        else {
            return
        }
        if map.isEmpty {
            try? fm.removeItem(at: fileURL)
            return
        }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        encoder.dateEncodingStrategy = .iso8601
        guard var encoded = try? encoder.encode(map) else { return }
        encoded.append(UInt8(ascii: "\n"))
        try? encoded.write(to: fileURL, options: [.atomic])
    }
}
