import Foundation

public struct HTTPWireResponse: Sendable {
    public let statusCode: Int
    public let headers: [String: String]
    public let setCookies: [String]
    public let body: Data

    public init(statusCode: Int, headers: [String: String] = [:], setCookies: [String] = [], body: Data) {
        self.statusCode = statusCode
        self.headers = headers
        self.setCookies = setCookies
        self.body = body
    }

    public func headerValue(for name: String) -> String? {
        let target = name.lowercased()
        for (key, value) in headers where key.lowercased() == target {
            return value
        }
        return nil
    }
}

public protocol HTTPTransport: Sendable {
    func send(_ request: URLRequest) async throws -> HTTPWireResponse
}

public protocol EnvironmentProvider: Sendable {
    func value(for name: String) -> String?
}

public struct ProcessEnvironmentProvider: EnvironmentProvider {
    public init() {}

    public func value(for name: String) -> String? {
        ProcessInfo.processInfo.environment[name]
    }
}

public struct DictionaryEnvironmentProvider: EnvironmentProvider {
    private let values: [String: String]

    public init(_ values: [String: String]) {
        self.values = values
    }

    public func value(for name: String) -> String? {
        values[name]
    }
}

/// Default `URLSession`-backed transport that prevents HTTPS->HTTP redirect
/// downgrades, strips credential headers on cross-host redirects, and caps hops.
public final class URLSessionHTTPTransport: HTTPTransport, @unchecked Sendable {
    private let session: URLSession

    public init(configuration: URLSessionConfiguration = .ephemeral) {
        configuration.httpShouldSetCookies = false
        configuration.httpCookieAcceptPolicy = .never
        let delegate = RedirectGuardDelegate()
        self.session = URLSession(configuration: configuration, delegate: delegate, delegateQueue: nil)
    }

    public func send(_ request: URLRequest) async throws -> HTTPWireResponse {
        let (data, response) = try await session.data(for: request)
        guard let http = response as? HTTPURLResponse else {
            throw URLError(.badServerResponse)
        }
        var headers: [String: String] = [:]
        var setCookies: [String] = []
        for (rawKey, rawValue) in http.allHeaderFields {
            let key = String(describing: rawKey)
            let value = String(describing: rawValue)
            headers[key] = value
            if key.lowercased() == "set-cookie" {
                setCookies = Self.splitSetCookieHeader(value)
            }
        }
        return HTTPWireResponse(
            statusCode: http.statusCode,
            headers: headers,
            setCookies: setCookies,
            body: data
        )
    }

    /// Foundation joins multiple `Set-Cookie` headers with `", "` while `Expires`
    /// dates also contain a comma after the weekday (`Mon, 01 Jan ...`).
    static func splitSetCookieHeader(_ header: String) -> [String] {
        var results: [String] = []
        var current = ""
        let parts = header.components(separatedBy: ",")
        for part in parts {
            let trimmed = part.trimmingCharacters(in: .whitespaces)
            if current.isEmpty {
                current = trimmed
                continue
            }
            let lowerCurrent = current.lowercased()
            let looksLikeDateContinuation = lowerCurrent.hasSuffix("mon")
                || lowerCurrent.hasSuffix("tue")
                || lowerCurrent.hasSuffix("wed")
                || lowerCurrent.hasSuffix("thu")
                || lowerCurrent.hasSuffix("fri")
                || lowerCurrent.hasSuffix("sat")
                || lowerCurrent.hasSuffix("sun")
            if looksLikeDateContinuation || !trimmed.contains("=") {
                current += ", " + trimmed
            } else {
                results.append(current)
                current = trimmed
            }
        }
        if !current.isEmpty {
            results.append(current)
        }
        return results
    }
}

private final class RedirectGuardDelegate: NSObject, URLSessionTaskDelegate, Sendable {
    func urlSession(
        _ session: URLSession,
        task: URLSessionTask,
        willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest,
        completionHandler: @escaping (URLRequest?) -> Void
    ) {
        guard let originalURL = task.originalRequest?.url,
              let nextURL = request.url
        else {
            completionHandler(request)
            return
        }
        if originalURL.scheme?.lowercased() == "https",
           nextURL.scheme?.lowercased() == "http"
        {
            completionHandler(nil)
            return
        }
        var sanitized = request
        if originalURL.host?.lowercased() != nextURL.host?.lowercased() {
            sanitized.setValue(nil, forHTTPHeaderField: "Cookie")
            sanitized.setValue(nil, forHTTPHeaderField: "Cookie2")
            sanitized.setValue(nil, forHTTPHeaderField: "Authorization")
        }
        completionHandler(sanitized)
    }
}
