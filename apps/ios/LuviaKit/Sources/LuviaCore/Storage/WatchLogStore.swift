import Foundation

public struct WatchEntry: Sendable, Hashable {
    public var durationSeconds: TimeInterval
    public var finished: Bool
    public var updatedAt: Date

    public init(durationSeconds: TimeInterval = 0, finished: Bool = false, updatedAt: Date = Date()) {
        self.durationSeconds = durationSeconds
        self.finished = finished
        self.updatedAt = updatedAt
    }
}

/// Concurrency-safe watch log compatible with desktop `watchlog.json` v1.
/// Missing or unreadable files open as empty instead of blocking playback.
public actor WatchLogStore {
    private static let formatVersion = 1

    private struct FileFormat: Codable {
        var version: Int
        var media: [StoredMedia]?
    }

    private struct StoredMedia: Codable {
        var media: MediaRef
        var entries: [String: StoredEntry]?
    }

    private struct StoredEntry: Codable {
        var durationMs: Int64?
        var finished: Bool?
        var updatedAt: String
    }

    private struct Bucket {
        var ref: MediaRef
        var entries: [String: WatchEntry]
    }

    private let fileURL: URL?
    private var buckets: [String: Bucket] = [:]

    public init(fileURL: URL? = nil) {
        self.fileURL = fileURL
        guard let fileURL,
              let data = try? Data(contentsOf: fileURL),
              let disk = try? JSONDecoder().decode(FileFormat.self, from: data),
              disk.version == Self.formatVersion
        else {
            return
        }
        for stored in disk.media ?? [] {
            let key = stored.media.description
            guard !key.isEmpty, let rawEntries = stored.entries, !rawEntries.isEmpty else { continue }
            var entries: [String: WatchEntry] = [:]
            for (itemKey, entry) in rawEntries {
                entries[itemKey] = WatchEntry(
                    durationSeconds: TimeInterval(entry.durationMs ?? 0) / 1000.0,
                    finished: entry.finished ?? false,
                    updatedAt: SessionStore.parseRFC3339(entry.updatedAt) ?? Date(timeIntervalSince1970: 0)
                )
            }
            buckets[key] = Bucket(ref: stored.media, entries: entries)
        }
    }

    public func seen(for ref: MediaRef) -> [String: WatchEntry] {
        buckets[ref.description]?.entries ?? [:]
    }

    @discardableResult
    public func record(
        ref: MediaRef,
        key: String,
        durationSeconds: TimeInterval,
        finished: Bool,
        at date: Date = Date()
    ) throws -> Bool {
        guard note(ref: ref, key: key, durationSeconds: durationSeconds, finished: finished, at: date) else {
            return false
        }
        try save()
        return true
    }

    public func note(
        ref: MediaRef,
        key: String,
        durationSeconds: TimeInterval,
        finished: Bool,
        at date: Date = Date()
    ) -> Bool {
        guard !ref.isEmpty, !key.isEmpty else { return false }
        let clampedDuration = max(0, durationSeconds)
        let bucketKey = ref.description
        var bucket = buckets[bucketKey] ?? Bucket(ref: ref, entries: [:])
        var entry = bucket.entries[key] ?? WatchEntry(updatedAt: date)
        var changed = false

        if clampedDuration > 0 && clampedDuration != entry.durationSeconds {
            entry.durationSeconds = clampedDuration
            changed = true
        }
        if finished && !entry.finished {
            entry.finished = true
            changed = true
        }
        guard changed else { return false }
        entry.updatedAt = date
        bucket.entries[key] = entry
        buckets[bucketKey] = bucket
        return true
    }

    @discardableResult
    public func setFinished(
        _ finished: Bool,
        ref: MediaRef,
        key: String,
        durationSeconds: TimeInterval = 0,
        at date: Date = Date()
    ) throws -> Bool {
        if finished {
            return try record(ref: ref, key: key, durationSeconds: durationSeconds, finished: true, at: date)
        }
        guard !ref.isEmpty, !key.isEmpty else { return false }
        let bucketKey = ref.description
        guard var bucket = buckets[bucketKey], var entry = bucket.entries[key], entry.finished else {
            return false
        }
        entry.finished = false
        entry.updatedAt = date
        if entry.durationSeconds > 0 {
            bucket.entries[key] = entry
            buckets[bucketKey] = bucket
        } else {
            bucket.entries.removeValue(forKey: key)
            if bucket.entries.isEmpty {
                buckets.removeValue(forKey: bucketKey)
            } else {
                buckets[bucketKey] = bucket
            }
        }
        try save()
        return true
    }

    public func forget(ref: MediaRef) throws {
        guard !ref.isEmpty else { return }
        guard buckets.removeValue(forKey: ref.description) != nil else { return }
        try save()
    }

    public func prune(keeping keepKeys: Set<String>) throws {
        guard !keepKeys.isEmpty else { return }
        var changed = false
        for key in Array(buckets.keys) where !keepKeys.contains(key) {
            buckets.removeValue(forKey: key)
            changed = true
        }
        if changed {
            try save()
        }
    }

    public func save() throws {
        guard let fileURL else { return }
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        var storedMedia: [StoredMedia] = []
        for bucket in buckets.values where !bucket.entries.isEmpty {
            var entries: [String: StoredEntry] = [:]
            for (k, v) in bucket.entries {
                entries[k] = StoredEntry(
                    durationMs: v.durationSeconds > 0 ? Int64((v.durationSeconds * 1000.0).rounded(.towardZero)) : nil,
                    finished: v.finished ? true : nil,
                    updatedAt: formatter.string(from: v.updatedAt)
                )
            }
            storedMedia.append(StoredMedia(media: bucket.ref, entries: entries))
        }
        let disk = FileFormat(version: Self.formatVersion, media: storedMedia.isEmpty ? nil : storedMedia)
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        var data = try encoder.encode(disk)
        data.append(UInt8(ascii: "\n"))
        try AtomicFileWriter.write(data, to: fileURL)
    }
}
