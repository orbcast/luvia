import Foundation

/// HLS playlist detection, URI rewriting, and proxy URL helpers matching desktop `videocache/hls.go`.
public enum HLSRewriter {
    public static let playlistTag = "#EXTM3U"
    public static let playlistContentType = "application/vnd.apple.mpegurl"

    private static let uriAttrRegex = try! NSRegularExpression(pattern: #"URI="([^"]*)""#)
    private static let cachedProxyRegex = try! NSRegularExpression(pattern: #"http://127\.0\.0\.1:\d+/media\?[^"'\s]+"#)

    public static func isPlaylistAddress(_ raw: String) -> Bool {
        raw.lowercased().contains("m3u8")
    }

    public static func hasPlaylistTag(_ data: Data) -> Bool {
        let prefix = data.prefix(64)
        var slice = prefix[...]
        // Skip optional UTF-8 BOM and leading whitespace.
        if slice.count >= 3 {
            let b0 = slice[slice.startIndex]
            let b1 = slice[slice.index(slice.startIndex, offsetBy: 1)]
            let b2 = slice[slice.index(slice.startIndex, offsetBy: 2)]
            if b0 == 0xEF && b1 == 0xBB && b2 == 0xBF {
                slice = slice.dropFirst(3)
            }
        }
        while let first = slice.first, first == 0x20 || first == 0x09 || first == 0x0A || first == 0x0D {
            slice = slice.dropFirst()
        }
        let tagBytes = Array(playlistTag.utf8)
        return slice.count >= tagBytes.count && zip(slice, tagBytes).allSatisfy(==)
    }

    /// Lists media URIs in playback order (master variants or variant segments), skipping tag lines.
    public static func playlistRefs(_ playlist: String) -> [String] {
        var refs: [String] = []
        for rawLine in playlist.split(omittingEmptySubsequences: false, whereSeparator: { $0.isNewline }) {
            let trimmed = rawLine.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed.isEmpty || trimmed.hasPrefix("#") {
                continue
            }
            refs.append(trimmed)
        }
        return refs
    }

    /// Resolves a possibly-relative playlist reference against `base`, undoing prior proxy wrapping if present.
    public static func resolveRef(base: URL, ref: String, proxyBaseURL: String?) -> URL? {
        let unproxied = originURL(from: ref, proxyBaseURL: proxyBaseURL)
        guard let target = URL(string: unproxied) else { return nil }
        let resolved: URL?
        if target.scheme != nil {
            resolved = target
        } else {
            resolved = URL(string: unproxied, relativeTo: base)?.absoluteURL
        }
        guard let final = resolved,
              let scheme = final.scheme?.lowercased(),
              scheme == "http" || scheme == "https"
        else {
            return nil
        }
        return final
    }

    public static func originURL(from ref: String, proxyBaseURL: String?) -> String {
        guard let proxyBaseURL,
              let base = URL(string: proxyBaseURL),
              let parsed = URL(string: ref),
              parsed.scheme?.lowercased() == base.scheme?.lowercased(),
              parsed.host?.lowercased() == base.host?.lowercased(),
              parsed.port == base.port,
              parsed.path == "/media",
              let components = URLComponents(url: parsed, resolvingAgainstBaseURL: false),
              let original = components.queryItems?.first(where: { $0.name == "u" })?.value,
              !original.isEmpty
        else {
            return ref
        }
        return original
    }

    /// Rewrites every segment, variant, `EXT-X-KEY`, and `EXT-X-MAP` URI to point at the loopback proxy.
    public static func rewritePlaylist(
        body: String,
        baseURL: URL,
        proxyURLBuilder: (String) -> String
    ) -> String {
        let lines = body.components(separatedBy: "\n")
        let output = lines.map { line -> String in
            let hasCR = line.hasSuffix("\r")
            let core = hasCR ? String(line.dropLast()) : line
            let trimmed = core.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed.isEmpty || trimmed.hasPrefix(playlistTag) {
                return line
            }
            if trimmed.hasPrefix("#") {
                let nsRange = NSRange(core.startIndex..., in: core)
                let matches = uriAttrRegex.matches(in: core, range: nsRange)
                guard !matches.isEmpty else { return line }
                var rewritten = core
                for match in matches.reversed() {
                    guard let valueRange = Range(match.range(at: 1), in: rewritten),
                          let fullRange = Range(match.range, in: rewritten)
                    else { continue }
                    let ref = String(rewritten[valueRange])
                    let absolute = URL(string: ref, relativeTo: baseURL)?.absoluteURL.absoluteString ?? ref
                    let proxied = proxyURLBuilder(absolute)
                    rewritten.replaceSubrange(fullRange, with: "URI=\"\(proxied)\"")
                }
                return hasCR ? rewritten + "\r" : rewritten
            }
            let absolute = URL(string: trimmed, relativeTo: baseURL)?.absoluteURL.absoluteString ?? trimmed
            let proxied = proxyURLBuilder(absolute)
            return hasCR ? proxied + "\r" : proxied
        }
        return output.joined(separator: "\n")
    }

    /// Rebinds previously cached proxy URLs inside a stored playlist when the loopback port or token changed.
    public static func rebindPlaylist(_ body: String, proxyURLBuilder: (String) -> String) -> String {
        let nsRange = NSRange(body.startIndex..., in: body)
        let matches = cachedProxyRegex.matches(in: body, range: nsRange)
        guard !matches.isEmpty else { return body }
        var output = body
        for match in matches.reversed() {
            guard let range = Range(match.range, in: output) else { continue }
            let rawMatch = String(output[range])
            guard let components = URLComponents(string: rawMatch),
                  let upstream = components.queryItems?.first(where: { $0.name == "u" })?.value,
                  !upstream.isEmpty
            else { continue }
            output.replaceSubrange(range, with: proxyURLBuilder(upstream))
        }
        return output
    }
}
