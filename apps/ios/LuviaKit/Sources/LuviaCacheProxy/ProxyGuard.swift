import Darwin
import Foundation
import Security

public enum ProxyGuardError: Error, Sendable, Equatable {
    case badURL
    case emptyHost
    case privateHostBlocked
    case privateIPBlocked
    case invalidToken
}

/// Token verification and SSRF target protection matching desktop `videocache/guard.go`.
public enum ProxyGuard {
    public static func generateToken() -> String {
        var bytes = [UInt8](repeating: 0, count: 16)
        let status = SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes)
        if status != errSecSuccess {
            let fallback = UUID().uuidString.replacingOccurrences(of: "-", with: "").lowercased()
            return fallback
        }
        return bytes.map { String(format: "%02x", $0) }.joined()
    }

    public static func constantTimeEqual(_ lhs: String, _ rhs: String) -> Bool {
        let a = Array(lhs.utf8)
        let b = Array(rhs.utf8)
        guard !a.isEmpty, a.count == b.count else { return false }
        var diff: UInt8 = 0
        for idx in 0..<a.count {
            diff |= a[idx] ^ b[idx]
        }
        return diff == 0
    }

    public static func validateTarget(_ url: URL?, allowPrivate: Bool) throws {
        guard let url,
              let scheme = url.scheme?.lowercased(),
              (scheme == "http" || scheme == "https"),
              let host = url.host,
              !host.isEmpty
        else {
            throw ProxyGuardError.badURL
        }
        if allowPrivate { return }

        var normalized = host.lowercased()
        while normalized.hasSuffix(".") {
            normalized.removeLast()
        }
        if normalized.hasPrefix("[") && normalized.hasSuffix("]") {
            normalized = String(normalized.dropFirst().dropLast())
        }
        guard !normalized.isEmpty else {
            throw ProxyGuardError.emptyHost
        }
        if normalized == "localhost" || normalized.hasSuffix(".localhost") {
            throw ProxyGuardError.privateHostBlocked
        }
        if isIPLiteral(normalized) && isBlockedIPLiteral(normalized) {
            throw ProxyGuardError.privateIPBlocked
        }
    }

    /// Validates an HTTP redirect target against SSRF rules, blocks HTTPS-to-HTTP
    /// downgrades, and strips credential headers when crossing origins.
    public static func sanitizeRedirectRequest(
        response: HTTPURLResponse,
        newRequest: URLRequest,
        allowPrivate: Bool
    ) -> URLRequest? {
        guard let target = newRequest.url,
              (try? validateTarget(target, allowPrivate: allowPrivate)) != nil
        else {
            return nil
        }
        if let origin = response.url,
           origin.scheme?.lowercased() == "https",
           target.scheme?.lowercased() == "http"
        {
            return nil
        }
        var sanitized = newRequest
        if let origin = response.url, !sameOrigin(origin, target) {
            sanitized.setValue(nil, forHTTPHeaderField: "Cookie")
            sanitized.setValue(nil, forHTTPHeaderField: "Authorization")
        }
        return sanitized
    }

    public static func sameOrigin(_ lhs: URL, _ rhs: URL) -> Bool {
        lhs.scheme?.lowercased() == rhs.scheme?.lowercased()
            && lhs.host?.lowercased() == rhs.host?.lowercased()
            && effectivePort(lhs) == effectivePort(rhs)
    }

    public static func effectivePort(_ url: URL) -> Int? {
        if let port = url.port { return port }
        switch url.scheme?.lowercased() {
        case "http": return 80
        case "https": return 443
        default: return nil
        }
    }

    public static func isIPLiteral(_ host: String) -> Bool {
        var addr4 = in_addr()
        if inet_pton(AF_INET, host, &addr4) == 1 { return true }
        var addr6 = in6_addr()
        if inet_pton(AF_INET6, host, &addr6) == 1 { return true }
        return false
    }

    public static func isBlockedIPLiteral(_ rawHost: String) -> Bool {
        var host = rawHost
        if host.hasPrefix("[") && host.hasSuffix("]") {
            host = String(host.dropFirst().dropLast())
        }
        if let zoneIndex = host.firstIndex(of: "%") {
            host = String(host[..<zoneIndex])
        }

        var addr4 = in_addr()
        if inet_pton(AF_INET, host, &addr4) == 1 {
            let value = UInt32(bigEndian: addr4.s_addr)
            return isBlockedIPv4(value)
        }

        var addr6 = in6_addr()
        if inet_pton(AF_INET6, host, &addr6) == 1 {
            let bytes = withUnsafeBytes(of: &addr6) { Array($0) }
            guard bytes.count == 16 else { return true }
            // Unspecified ::
            if bytes.allSatisfy({ $0 == 0 }) { return true }
            // Loopback ::1
            if bytes.prefix(15).allSatisfy({ $0 == 0 }) && bytes[15] == 1 { return true }
            // IPv4-mapped ::ffff:a.b.c.d
            if bytes.prefix(10).allSatisfy({ $0 == 0 }) && bytes[10] == 0xFF && bytes[11] == 0xFF {
                let v4 = (UInt32(bytes[12]) << 24)
                    | (UInt32(bytes[13]) << 16)
                    | (UInt32(bytes[14]) << 8)
                    | UInt32(bytes[15])
                return isBlockedIPv4(v4)
            }
            // Unique local fc00::/7
            if (bytes[0] & 0xFE) == 0xFC { return true }
            // Link-local fe80::/10
            if bytes[0] == 0xFE && (bytes[1] & 0xC0) == 0x80 { return true }
            // Multicast ff00::/8
            if bytes[0] == 0xFF { return true }
            return false
        }

        return false
    }

    private static func isBlockedIPv4(_ value: UInt32) -> Bool {
        let a = (value >> 24) & 0xFF
        let b = (value >> 16) & 0xFF
        // Unspecified 0.0.0.0/8
        if a == 0 { return true }
        // Loopback 127.0.0.0/8
        if a == 127 { return true }
        // Private 10.0.0.0/8
        if a == 10 { return true }
        // Private 172.16.0.0/12
        if a == 172 && (16...31).contains(b) { return true }
        // Private 192.168.0.0/16
        if a == 192 && b == 168 { return true }
        // Link-local 169.254.0.0/16
        if a == 169 && b == 254 { return true }
        // Multicast 224.0.0.0/4
        if (224...239).contains(a) { return true }
        return false
    }
}
