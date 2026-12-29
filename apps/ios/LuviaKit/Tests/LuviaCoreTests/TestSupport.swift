import CryptoKit
import Foundation
import LuviaCore
import Testing

struct RecordedRequest: Sendable {
    let method: String
    let url: URL
    let path: String
    let queryItems: [URLQueryItem]
    let headers: [String: String]
    let body: Data

    var requestURI: String {
        guard let comps = URLComponents(url: url, resolvingAgainstBaseURL: false) else {
            return path
        }
        if let query = comps.percentEncodedQuery, !query.isEmpty {
            return "\(comps.percentEncodedPath)?\(query)"
        }
        return comps.percentEncodedPath
    }

    func header(_ name: String) -> String? {
        let target = name.lowercased()
        for (key, value) in headers where key.lowercased() == target {
            return value
        }
        return nil
    }

    func query(_ name: String) -> String? {
        queryItems.first(where: { $0.name == name })?.value
    }
}

actor StubHTTPTransport: HTTPTransport {
    typealias Handler = @Sendable (RecordedRequest) async throws -> HTTPWireResponse

    private let handler: Handler
    private var recorded: [RecordedRequest] = []

    init(handler: @escaping Handler) {
        self.handler = handler
    }

    func send(_ request: URLRequest) async throws -> HTTPWireResponse {
        guard let url = request.url else {
            throw URLError(.badURL)
        }
        let comps = URLComponents(url: url, resolvingAgainstBaseURL: false)
        let record = RecordedRequest(
            method: request.httpMethod ?? "GET",
            url: url,
            path: comps?.path ?? "",
            queryItems: comps?.queryItems ?? [],
            headers: request.allHTTPHeaderFields ?? [:],
            body: request.httpBody ?? Data()
        )
        recorded.append(record)
        return try await handler(record)
    }

    func requests() -> [RecordedRequest] {
        recorded
    }

    func nonSessionRequests() -> [RecordedRequest] {
        recorded.filter { $0.path != "/v1/users/anonymous" }
    }
}

enum FixtureLoader {
    /// Resolves `<repo>/apps/luvia-rules` relative to this test file.
    static var rulesDirectory: URL {
        var url = URL(fileURLWithPath: #filePath)
        // .../apps/ios/LuviaKit/Tests/LuviaCoreTests/TestSupport.swift -> repo root
        for _ in 0..<6 {
            url.deleteLastPathComponent()
        }
        return url.appendingPathComponent("apps/luvia-rules")
    }

    static func data(source: String, fixture: String) throws -> Data {
        let url = rulesDirectory
            .appendingPathComponent(source)
            .appendingPathComponent("fixtures")
            .appendingPathComponent(fixture)
        return try Data(contentsOf: url)
    }

    static func verifyHMACSignature(request: RecordedRequest, secret: String) -> Bool {
        guard let timestamp = request.header("x-ai-movie-timestamp"),
              let nonce = request.header("x-ai-movie-nonce"),
              let gotSignature = request.header("x-ai-movie-signature"),
              nonce.count == 32
        else {
            return false
        }
        let message = "\(request.method)\n\(request.requestURI)\n\(timestamp)\n\(nonce)"
        let key = SymmetricKey(data: Data(secret.utf8))
        let digest = HMAC<SHA256>.authenticationCode(for: Data(message.utf8), using: key)
        let expected = digest.map { String(format: "%02x", $0) }.joined()
        return gotSignature == expected
    }
}
