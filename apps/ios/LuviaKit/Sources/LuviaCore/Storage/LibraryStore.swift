import Foundation

public struct WatchProgress: Sendable, Hashable {
    public var media: MediaRef
    public var title: String
    public var posterURL: String
    public var episode: Episode
    public var positionSeconds: TimeInterval
    public var durationSeconds: TimeInterval
    public var updatedAt: Date

    public init(
        media: MediaRef,
        title: String = "",
        posterURL: String = "",
        episode: Episode,
        positionSeconds: TimeInterval,
        durationSeconds: TimeInterval = 0,
        updatedAt: Date = Date()
    ) {
        self.media = media
        self.title = title
        self.posterURL = posterURL
        self.episode = episode
        self.positionSeconds = positionSeconds
        self.durationSeconds = durationSeconds
        self.updatedAt = updatedAt
    }

    public var remainingSeconds: TimeInterval {
        max(0, durationSeconds - positionSeconds)
    }

    public var card: MediaCard {
        MediaCard(ref: media, title: title, posterURL: posterURL)
    }
}

public struct FollowEntry: Sendable, Hashable {
    public var media: MediaRef
    public var title: String
    public var posterURL: String
    public var updatedAt: Date

    public init(media: MediaRef, title: String = "", posterURL: String = "", updatedAt: Date = Date()) {
        self.media = media
        self.title = title
        self.posterURL = posterURL
        self.updatedAt = updatedAt
    }

    public var card: MediaCard {
        MediaCard(ref: media, title: title, posterURL: posterURL)
    }
}

public struct LibrarySnapshot: Sendable, Hashable {
    public var continues: [WatchProgress]
    public var follows: [FollowEntry]

    public init(continues: [WatchProgress] = [], follows: [FollowEntry] = []) {
        self.continues = continues
        self.follows = follows
    }
}

/// Concurrency-safe local library store compatible with desktop `library.json` v1.
public actor LibraryStore {
    private static let formatVersion = 1

    private struct FileFormat: Codable {
        var version: Int
        var continues: [StoredProgress]?
        var follows: [StoredFollow]?
    }

    private struct StoredEpisode: Codable {
        var media: MediaRef
        var id: String?
        var number: Int?
        var title: String?
        var payload: String?
    }

    private struct StoredProgress: Codable {
        var media: MediaRef
        var title: String?
        var posterUrl: String?
        var episode: StoredEpisode
        var positionMs: Int64
        var durationMs: Int64?
        var updatedAt: String
    }

    private struct StoredFollow: Codable {
        var media: MediaRef
        var title: String?
        var posterUrl: String?
        var updatedAt: String
    }

    private let fileURL: URL?
    private var items: [String: WatchProgress] = [:]
    private var follows: [String: FollowEntry] = [:]

    public init(fileURL: URL? = nil) throws {
        self.fileURL = fileURL
        guard let fileURL else { return }
        guard FileManager.default.fileExists(atPath: fileURL.path) else { return }
        let data = try Data(contentsOf: fileURL)
        let disk = try JSONDecoder().decode(FileFormat.self, from: data)
        guard disk.version == Self.formatVersion else {
            throw RuleError.invalid("library version \(disk.version) is not \(Self.formatVersion)")
        }
        for p in disk.continues ?? [] where !p.media.isEmpty {
            let episode = Episode(
                media: p.episode.media,
                id: p.episode.id ?? "",
                number: p.episode.number ?? 0,
                title: p.episode.title ?? "",
                payload: p.episode.payload ?? ""
            )
            items[p.media.description] = WatchProgress(
                media: p.media,
                title: p.title ?? "",
                posterURL: p.posterUrl ?? "",
                episode: episode,
                positionSeconds: TimeInterval(p.positionMs) / 1000.0,
                durationSeconds: TimeInterval(p.durationMs ?? 0) / 1000.0,
                updatedAt: SessionStore.parseRFC3339(p.updatedAt) ?? Date(timeIntervalSince1970: 0)
            )
        }
        for f in disk.follows ?? [] where !f.media.isEmpty {
            follows[f.media.description] = FollowEntry(
                media: f.media,
                title: f.title ?? "",
                posterURL: f.posterUrl ?? "",
                updatedAt: SessionStore.parseRFC3339(f.updatedAt) ?? Date(timeIntervalSince1970: 0)
            )
        }
    }

    public func snapshot() -> LibrarySnapshot {
        let sortedContinues = items.values.sorted { lhs, rhs in
            if lhs.updatedAt == rhs.updatedAt {
                return lhs.media.description < rhs.media.description
            }
            return lhs.updatedAt > rhs.updatedAt
        }
        let sortedFollows = follows.values.sorted { lhs, rhs in
            if lhs.updatedAt == rhs.updatedAt {
                return lhs.title < rhs.title
            }
            return lhs.updatedAt > rhs.updatedAt
        }
        return LibrarySnapshot(continues: sortedContinues, follows: sortedFollows)
    }

    public func progress(for ref: MediaRef) -> WatchProgress? {
        items[ref.description]
    }

    public func recordProgress(_ input: WatchProgress) throws {
        guard !input.media.isEmpty else {
            throw RuleError.invalid("record progress: media is empty")
        }
        var progress = input
        if progress.positionSeconds < 0 {
            progress.positionSeconds = 0
        }
        if progress.durationSeconds > 0 && progress.positionSeconds > progress.durationSeconds {
            progress.positionSeconds = progress.durationSeconds
        }
        items[progress.media.description] = progress
        try save()
    }

    public func forgetProgress(for ref: MediaRef) throws {
        items.removeValue(forKey: ref.description)
        try save()
    }

    public func follow(_ entry: FollowEntry) throws {
        guard !entry.media.isEmpty else {
            throw RuleError.invalid("follow: media is empty")
        }
        follows[entry.media.description] = entry
        try save()
    }

    public func unfollow(_ ref: MediaRef) throws {
        follows.removeValue(forKey: ref.description)
        try save()
    }

    public func isFollowing(_ ref: MediaRef) -> Bool {
        follows[ref.description] != nil
    }

    private func save() throws {
        guard let fileURL else { return }
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]

        let storedContinues = items.values.map { p in
            StoredProgress(
                media: p.media,
                title: p.title.isEmpty ? nil : p.title,
                posterUrl: p.posterURL.isEmpty ? nil : p.posterURL,
                episode: StoredEpisode(
                    media: p.episode.media,
                    id: p.episode.id.isEmpty ? nil : p.episode.id,
                    number: p.episode.number == 0 ? nil : p.episode.number,
                    title: p.episode.title.isEmpty ? nil : p.episode.title,
                    payload: p.episode.payload.isEmpty ? nil : p.episode.payload
                ),
                positionMs: Int64((p.positionSeconds * 1000.0).rounded(.towardZero)),
                durationMs: p.durationSeconds > 0 ? Int64((p.durationSeconds * 1000.0).rounded(.towardZero)) : nil,
                updatedAt: formatter.string(from: p.updatedAt)
            )
        }
        let storedFollows = follows.values.map { f in
            StoredFollow(
                media: f.media,
                title: f.title.isEmpty ? nil : f.title,
                posterUrl: f.posterURL.isEmpty ? nil : f.posterURL,
                updatedAt: formatter.string(from: f.updatedAt)
            )
        }
        let disk = FileFormat(
            version: Self.formatVersion,
            continues: storedContinues.isEmpty ? nil : storedContinues,
            follows: storedFollows.isEmpty ? nil : storedFollows
        )
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        var data = try encoder.encode(disk)
        data.append(UInt8(ascii: "\n"))
        try AtomicFileWriter.write(data, to: fileURL)
    }
}

enum AtomicFileWriter {
    static func write(_ data: Data, to fileURL: URL) throws {
        let fm = FileManager.default
        let directory = fileURL.deletingLastPathComponent()
        try fm.createDirectory(at: directory, withIntermediateDirectories: true)
        let tempURL = directory.appendingPathComponent(".\(fileURL.lastPathComponent)-\(UUID().uuidString).tmp")
        do {
            try data.write(to: tempURL, options: [])
            if fm.fileExists(atPath: fileURL.path) {
                _ = try fm.replaceItemAt(fileURL, withItemAt: tempURL)
            } else {
                try fm.moveItem(at: tempURL, to: fileURL)
            }
        } catch {
            try? fm.removeItem(at: tempURL)
            throw error
        }
    }
}
