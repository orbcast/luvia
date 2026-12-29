import CryptoKit
import Foundation

public struct TransferSnapshot: Sendable, Hashable {
    public var startedAt: Date
    public var lastByteAt: Date
    public var bytesReceived: Int64

    public init(startedAt: Date, lastByteAt: Date, bytesReceived: Int64) {
        self.startedAt = startedAt
        self.lastByteAt = lastByteAt
        self.bytesReceived = bytesReceived
    }

    public var elapsedSeconds: TimeInterval {
        max(0, lastByteAt.timeIntervalSince(startedAt))
    }

    public var bytesPerSecond: Double {
        let elapsed = elapsedSeconds
        guard elapsed > 0.05 else { return 0 }
        return Double(bytesReceived) / elapsed
    }
}

public struct DiskCacheMetadata: Codable, Sendable, Hashable {
    public var contentType: String
    public var statusCode: Int
    public var totalLength: Int64
    public var isPlaylist: Bool
    public var isComplete: Bool
    public var watched: Bool
    public var lastAccessUnix: TimeInterval
    public var storedBytes: Int64

    public init(
        contentType: String,
        statusCode: Int = 200,
        totalLength: Int64 = -1,
        isPlaylist: Bool = false,
        isComplete: Bool = true,
        watched: Bool = true,
        lastAccessUnix: TimeInterval = Date().timeIntervalSince1970,
        storedBytes: Int64 = 0
    ) {
        self.contentType = contentType
        self.statusCode = statusCode
        self.totalLength = totalLength
        self.isPlaylist = isPlaylist
        self.isComplete = isComplete
        self.watched = watched
        self.lastAccessUnix = lastAccessUnix
        self.storedBytes = storedBytes
    }
}

public struct CachedDiskObject: Sendable {
    public let key: String
    public let fileURL: URL
    public let metadata: DiskCacheMetadata
}

/// Bounded on-disk cache with SHA-256 keys, LRU eviction, separate quarter-budget
/// quota for unwatched prefetched objects (ADR 0010), and bounded header inheritance.
public actor DiskCacheStore {
    public static let defaultMaxBytes: Int64 = 512 * 1024 * 1024
    public static let prefetchShare: Int64 = 4
    public static let maxHeaderEntries = 4096
    public static let progressQuietSeconds: TimeInterval = 2.0

    public let directory: URL
    public let maxBytes: Int64

    private var entries: [String: DiskCacheMetadata] = [:]
    private var totalBytes: Int64 = 0
    private var unwatchedBytes: Int64 = 0

    private var headersMap: [String: [String: String]] = [:]
    private var headerOrder: [String] = []

    private var activeTransfer: TransferSnapshot?
    private var activeTransferSeq: UInt64 = 0
    private var begunSeq: UInt64 = 0
    private let now: @Sendable () -> Date

    public init(
        directory: URL,
        maxBytes: Int64 = defaultMaxBytes,
        now: @escaping @Sendable () -> Date = { Date() }
    ) {
        self.directory = directory
        self.maxBytes = max(1, maxBytes)
        self.now = now
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        let loaded = Self.scanDisk(directory: directory)
        self.entries = loaded.entries
        self.totalBytes = loaded.totalBytes
        self.unwatchedBytes = loaded.unwatchedBytes
    }

    public static func key(for rawURL: String) -> String {
        let digest = SHA256.hash(data: Data(rawURL.utf8))
        return digest.map { String(format: "%02x", $0) }.joined()
    }

    public func dataURL(for key: String) -> URL {
        directory.appendingPathComponent("\(key).data")
    }

    private func metaURL(for key: String) -> URL {
        directory.appendingPathComponent("\(key).meta")
    }

    public func diskUsageBytes() -> Int64 {
        totalBytes
    }

    public func unwatchedUsageBytes() -> Int64 {
        unwatchedBytes
    }

    public func hasPrefetchRoom() -> Bool {
        unwatchedBytes < maxBytes / Self.prefetchShare
    }

    public func lookup(rawURL: String, markWatched: Bool) -> CachedDiskObject? {
        let k = Self.key(for: rawURL)
        guard var meta = entries[k] else { return nil }
        let file = dataURL(for: k)
        guard FileManager.default.fileExists(atPath: file.path) else {
            entries.removeValue(forKey: k)
            recalculateTotals()
            return nil
        }
        meta.lastAccessUnix = now().timeIntervalSince1970
        if markWatched && !meta.watched {
            meta.watched = true
            unwatchedBytes = max(0, unwatchedBytes - meta.storedBytes)
        }
        entries[k] = meta
        writeMeta(meta, for: k)
        return CachedDiskObject(key: k, fileURL: file, metadata: meta)
    }

    /// Reads a cached byte slice if the requested range fits within the stored prefix.
    public func readSlice(key: String, start: Int64, length: Int64) -> Data? {
        guard start >= 0, length >= 0, let meta = entries[key], start + length <= meta.storedBytes else {
            return nil
        }
        let file = dataURL(for: key)
        guard let handle = try? FileHandle(forReadingFrom: file) else { return nil }
        defer { try? handle.close() }
        do {
            try handle.seek(toOffset: UInt64(start))
            return try handle.read(upToCount: Int(length)) ?? Data()
        } catch {
            return nil
        }
    }

    /// Stores a full or prefix object atomically and enforces the byte budget via LRU eviction.
    @discardableResult
    public func store(
        rawURL: String,
        data: Data,
        contentType: String,
        statusCode: Int = 200,
        totalLength: Int64 = -1,
        isPlaylist: Bool = false,
        isComplete: Bool = true,
        watched: Bool = true
    ) -> CachedDiskObject? {
        let size = Int64(data.count)
        guard size > 0, size <= maxBytes else { return nil }
        let k = Self.key(for: rawURL)
        let target = dataURL(for: k)
        let temp = directory.appendingPathComponent(".\(k)-\(UUID().uuidString).tmp")
        do {
            try data.write(to: temp, options: [])
            let fm = FileManager.default
            if fm.fileExists(atPath: target.path) {
                _ = try fm.replaceItemAt(target, withItemAt: temp)
            } else {
                try fm.moveItem(at: temp, to: target)
            }
        } catch {
            try? FileManager.default.removeItem(at: temp)
            return nil
        }

        let effectiveWatched: Bool
        if let existing = entries[k], existing.watched {
            effectiveWatched = true
        } else {
            effectiveWatched = watched
        }

        let resolvedTotal = totalLength >= 0 ? totalLength : (isComplete ? size : -1)
        let meta = DiskCacheMetadata(
            contentType: contentType,
            statusCode: statusCode,
            totalLength: resolvedTotal,
            isPlaylist: isPlaylist,
            isComplete: isComplete,
            watched: effectiveWatched,
            lastAccessUnix: now().timeIntervalSince1970,
            storedBytes: size
        )
        entries[k] = meta
        writeMeta(meta, for: k)
        recalculateTotals()
        evictIfNeeded(protecting: k)
        return CachedDiskObject(key: k, fileURL: target, metadata: meta)
    }

    public func markWatched(rawURL: String) {
        let k = Self.key(for: rawURL)
        guard var meta = entries[k], !meta.watched else { return }
        meta.watched = true
        meta.lastAccessUnix = now().timeIntervalSince1970
        entries[k] = meta
        writeMeta(meta, for: k)
        recalculateTotals()
    }

    public func clearAll() {
        let fm = FileManager.default
        if let items = try? fm.contentsOfDirectory(at: directory, includingPropertiesForKeys: nil) {
            for item in items {
                try? fm.removeItem(at: item)
            }
        }
        entries.removeAll()
        totalBytes = 0
        unwatchedBytes = 0
        headersMap.removeAll()
        headerOrder.removeAll()
        activeTransfer = nil
    }

    // MARK: - Header Inheritance

    public func rememberHeaders(_ headers: [String: String], for rawURL: String) {
        guard !headers.isEmpty else { return }
        let k = Self.key(for: rawURL)
        if headersMap[k] == nil {
            headerOrder.append(k)
        }
        headersMap[k] = headers
        while headerOrder.count > Self.maxHeaderEntries {
            let oldest = headerOrder.removeFirst()
            headersMap.removeValue(forKey: oldest)
        }
    }

    public func inheritHeaders(_ headers: [String: String], for rawURL: String) {
        guard !headers.isEmpty else { return }
        let k = Self.key(for: rawURL)
        if headersMap[k] != nil { return }
        rememberHeaders(headers, for: rawURL)
    }

    public func headers(for rawURL: String) -> [String: String] {
        headersMap[Self.key(for: rawURL)] ?? [:]
    }

    // MARK: - Transfer Progress

    public func beginTransfer() -> UInt64 {
        begunSeq &+= 1
        activeTransferSeq = begunSeq
        let ts = now()
        activeTransfer = TransferSnapshot(startedAt: ts, lastByteAt: ts, bytesReceived: 0)
        return begunSeq
    }

    public func recordTransferBytes(_ count: Int64, seq: UInt64) {
        guard seq == activeTransferSeq, var snapshot = activeTransfer, count > 0 else { return }
        snapshot.bytesReceived += count
        snapshot.lastByteAt = now()
        activeTransfer = snapshot
    }

    public func currentTransfer() -> TransferSnapshot? {
        guard let snapshot = activeTransfer else { return nil }
        if now().timeIntervalSince(snapshot.lastByteAt) > Self.progressQuietSeconds {
            return nil
        }
        return snapshot
    }

    // MARK: - Eviction

    private func evictIfNeeded(protecting protectedKey: String?) {
        let fm = FileManager.default
        let unwatchedBudget = maxBytes / Self.prefetchShare

        if unwatchedBytes > unwatchedBudget {
            let unwatchedCandidates = entries
                .filter { !$0.value.watched && $0.key != protectedKey }
                .sorted { $0.value.lastAccessUnix < $1.value.lastAccessUnix }
            for (k, _) in unwatchedCandidates {
                if unwatchedBytes <= unwatchedBudget { break }
                removeEntry(key: k, fm: fm)
            }
        }

        if totalBytes <= maxBytes { return }

        // Evict unwatched objects first, then watched objects by LRU (ADR 0010).
        let candidates = entries
            .filter { $0.key != protectedKey }
            .sorted { lhs, rhs in
                if lhs.value.watched != rhs.value.watched {
                    return !lhs.value.watched
                }
                return lhs.value.lastAccessUnix < rhs.value.lastAccessUnix
            }
        for (k, _) in candidates {
            if totalBytes <= maxBytes { break }
            removeEntry(key: k, fm: fm)
        }
    }

    private func removeEntry(key: String, fm: FileManager) {
        try? fm.removeItem(at: dataURL(for: key))
        try? fm.removeItem(at: metaURL(for: key))
        entries.removeValue(forKey: key)
        recalculateTotals()
    }

    private func recalculateTotals() {
        var total: Int64 = 0
        var unwatched: Int64 = 0
        for meta in entries.values {
            total += meta.storedBytes
            if !meta.watched {
                unwatched += meta.storedBytes
            }
        }
        totalBytes = total
        unwatchedBytes = unwatched
    }

    private func writeMeta(_ meta: DiskCacheMetadata, for key: String) {
        guard let encoded = try? JSONEncoder().encode(meta) else { return }
        try? encoded.write(to: metaURL(for: key), options: .atomic)
    }

    private static func scanDisk(directory: URL) -> (entries: [String: DiskCacheMetadata], totalBytes: Int64, unwatchedBytes: Int64) {
        let fm = FileManager.default
        guard let urls = try? fm.contentsOfDirectory(at: directory, includingPropertiesForKeys: [.fileSizeKey]) else {
            return ([:], 0, 0)
        }
        var entries: [String: DiskCacheMetadata] = [:]
        var total: Int64 = 0
        var unwatched: Int64 = 0

        for url in urls where url.pathExtension == "meta" {
            let key = url.deletingPathExtension().lastPathComponent
            let dataFile = directory.appendingPathComponent("\(key).data")
            guard fm.fileExists(atPath: dataFile.path),
                  let raw = try? Data(contentsOf: url),
                  var meta = try? JSONDecoder().decode(DiskCacheMetadata.self, from: raw)
            else {
                try? fm.removeItem(at: url)
                continue
            }
            if let fileSize = try? dataFile.resourceValues(forKeys: [.fileSizeKey]).fileSize {
                meta.storedBytes = Int64(fileSize)
            }
            entries[key] = meta
            total += meta.storedBytes
            if !meta.watched {
                unwatched += meta.storedBytes
            }
        }
        return (entries, total, unwatched)
    }
}
