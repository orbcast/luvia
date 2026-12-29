import Foundation
import LuviaCore

public enum StreamKind: String, Sendable, Hashable {
    case hls
    case mp4
    case html
    case image
    case unknown

    public var isPlayableMedia: Bool {
        self == .hls || self == .mp4
    }
}

/// Detects true media types from leading bytes before trusting upstream declarations (ADR 0013).
public enum StreamSniffer {
    public static func sniff(data: Data, contentType: String = "", urlString: String = "") -> StreamKind {
        let trimmed = stripLeadingWhitespaceAndBOM(data.prefix(256))
        if trimmed.starts(with: Data("#EXTM3U".utf8)) {
            return .hls
        }
        if trimmed.count >= 8 {
            let boxType = String(decoding: trimmed.dropFirst(4).prefix(4), as: Unicode.ASCII.self)
            if ["ftyp", "moov", "mdat", "wide", "free", "styp"].contains(boxType) {
                return .mp4
            }
        }
        let lowerHead = String(decoding: trimmed.prefix(64), as: UTF8.self).lowercased()
        if lowerHead.hasPrefix("<!doctype html") || lowerHead.hasPrefix("<html") || lowerHead.hasPrefix("<head") || lowerHead.hasPrefix("{") {
            if lowerHead.hasPrefix("{") && contentType.lowercased().contains("mpegurl") {
                return .hls
            }
            if lowerHead.hasPrefix("{") {
                return .unknown
            }
            return .html
        }
        if trimmed.count >= 4 {
            let b = Array(trimmed.prefix(12))
            // PNG
            if b.starts(with: [0x89, 0x50, 0x4E, 0x47]) { return .image }
            // JPEG
            if b.starts(with: [0xFF, 0xD8, 0xFF]) { return .image }
            // GIF
            if b.starts(with: [0x47, 0x49, 0x46, 0x38]) { return .image }
            // WebP (RIFF....WEBP)
            if b.count >= 12 && b.starts(with: [0x52, 0x49, 0x46, 0x46]) && b[8] == 0x57 && b[9] == 0x45 && b[10] == 0x42 && b[11] == 0x50 {
                return .image
            }
        }

        let lowerCT = contentType.lowercased()
        if lowerCT.contains("mpegurl") { return .hls }
        if lowerCT.contains("video/mp4") || lowerCT.contains("video/quicktime") || lowerCT.contains("video/webm") {
            return .mp4
        }
        if lowerCT.contains("text/html") { return .html }
        if lowerCT.contains("image/") { return .image }

        let lowerURL = urlString.lowercased()
        if lowerURL.contains(".m3u8") { return .hls }
        if lowerURL.contains(".mp4") || lowerURL.contains(".mov") { return .mp4 }
        return .unknown
    }

    public static func playbackURLKind(declared: String, urlString: String) -> String {
        let lowerURL = urlString.lowercased()
        if lowerURL.contains(".m3u8") || lowerURL.contains("format=m3u8") {
            return "hls"
        }
        let cleaned = declared.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if !cleaned.isEmpty { return cleaned }
        if lowerURL.contains(".mp4") { return "mp4" }
        return "hls"
    }

    private static func stripLeadingWhitespaceAndBOM(_ data: Data) -> Data {
        var slice = data[...]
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
        return Data(slice)
    }
}

/// Picks the next untried playback line after a failed or stalled line (ADR 0013).
public struct PlaybackLineSelector: Sendable {
    public private(set) var passed: Set<String> = []

    public init() {}

    public mutating func reset() {
        passed.removeAll()
    }

    public mutating func markFailed(_ lineID: String) {
        if !lineID.isEmpty {
            passed.insert(lineID)
        }
    }

    public func nextLine(from lines: [PlaybackLine], excluding currentID: String = "") -> PlaybackLine? {
        var blocked = passed
        if !currentID.isEmpty {
            blocked.insert(currentID)
        }
        return lines.first { !blocked.contains($0.id) }
    }

    public func hasAlternative(in lines: [PlaybackLine], currentID: String) -> Bool {
        nextLine(from: lines, excluding: currentID) != nil
    }
}

/// Short-lived cache coalescing episode playback resolves (ADR 0026).
public actor PlaybackAnswerCache {
    public static let defaultTTL: TimeInterval = 120
    public static let maxEntries = 64

    private struct CacheKey: Hashable {
        let sourceID: String
        let media: MediaRef
        let episodeID: String
        let lineID: String
    }

    private struct Entry {
        let info: PlaybackInfo
        let expiresAt: Date
    }

    private var entries: [CacheKey: Entry] = [:]
    private let now: @Sendable () -> Date

    public init(now: @escaping @Sendable () -> Date = { Date() }) {
        self.now = now
    }

    public func resolve(source: any SourceProvider, episode: Episode, lineID: String = "") async throws -> PlaybackInfo {
        let key = CacheKey(sourceID: source.id, media: episode.media, episodeID: episode.id, lineID: lineID)
        let current = now()
        if let hit = entries[key], current < hit.expiresAt {
            return hit.info
        }

        let info = try await source.resolve(episode: episode, lineID: lineID)
        let life: TimeInterval
        if info.expiresInSeconds > 0 {
            life = min(Self.defaultTTL, info.expiresInSeconds / 2.0)
        } else {
            life = Self.defaultTTL
        }
        if entries.count >= Self.maxEntries {
            entries.removeAll()
        }
        let expiry = now().addingTimeInterval(max(1, life))
        entries[key] = Entry(info: info, expiresAt: expiry)
        if lineID.isEmpty && !info.line.id.isEmpty {
            let resolvedKey = CacheKey(sourceID: source.id, media: episode.media, episodeID: episode.id, lineID: info.line.id)
            entries[resolvedKey] = Entry(info: info, expiresAt: expiry)
        }
        return info
    }

    public func forget(episode: Episode) {
        entries = entries.filter { key, _ in
            !(key.media == episode.media && key.episodeID == episode.id)
        }
    }
}
