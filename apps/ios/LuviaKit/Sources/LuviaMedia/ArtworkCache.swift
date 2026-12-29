import CoreGraphics
import CryptoKit
import Foundation
import ImageIO

public enum ArtworkRole: Sendable, Hashable {
    case poster
    case backdrop

    public var maxPixelSide: Int {
        switch self {
        case .poster: return 640
        case .backdrop: return 1920
        }
    }
}

public struct CachedArtwork: Sendable {
    public let image: CGImage
    public let blurred: CGImage?
    public let room: RoomTone

    public var pixelSize: CGSize {
        CGSize(width: image.width, height: image.height)
    }

    public init(image: CGImage, blurred: CGImage?, room: RoomTone) {
        self.image = image
        self.blurred = blurred
        self.room = room
    }
}

public enum ArtworkCacheError: Error, Sendable, Equatable {
    case invalidURL
    case downloadTooLarge
    case httpStatus(Int)
    case decodeFailed
}

public protocol ArtworkTransport: Sendable {
    func fetch(url: URL) async throws -> Data
}

public struct URLSessionArtworkTransport: ArtworkTransport, Sendable {
    private static let maxDownloadBytes = 12 * 1024 * 1024
    private let session: URLSession

    public init(timeout: TimeInterval = 30) {
        let config = URLSessionConfiguration.default
        config.timeoutIntervalForRequest = timeout
        config.timeoutIntervalForResource = timeout
        config.urlCache = nil
        self.session = URLSession(configuration: config)
    }

    public func fetch(url: URL) async throws -> Data {
        let (data, response) = try await session.data(from: url)
        if let http = response as? HTTPURLResponse, !(200..<300).contains(http.statusCode) {
            throw ArtworkCacheError.httpStatus(http.statusCode)
        }
        guard data.count <= Self.maxDownloadBytes else {
            throw ArtworkCacheError.downloadTooLarge
        }
        return data
    }
}

/// Concurrency-safe artwork loader with in-memory LRU cache, disk LRU cache,
/// request coalescing, ImageIO downsampling, blurred washes, and OKLCH extraction.
public actor ArtworkCache {
    public static let defaultDiskBytes: Int64 = 96 * 1024 * 1024
    public static let defaultMemoryBytes: Int64 = 32 * 1024 * 1024
    public static let defaultMaxBackdrops: Int = 3
    private static let fileSuffix = ".img"

    private struct CacheKey: Hashable {
        let url: String
        let role: ArtworkRole
    }

    private struct MemoryRecord {
        let artwork: CachedArtwork
        let byteCost: Int64
        var lastUsed: UInt64
    }

    private let directory: URL?
    private let transport: any ArtworkTransport
    private let maxDiskBytes: Int64
    private let maxMemoryBytes: Int64
    private let maxBackdrops: Int

    private var clock: UInt64 = 0
    private var memoryPosters: [CacheKey: MemoryRecord] = [:]
    private var memoryBackdrops: [CacheKey: MemoryRecord] = [:]
    private var posterMemoryBytes: Int64 = 0
    private var failedKeys: Set<CacheKey> = []
    private var inFlight: [CacheKey: Task<CachedArtwork, any Error>] = [:]

    public init(
        directory: URL? = nil,
        transport: any ArtworkTransport = URLSessionArtworkTransport(),
        maxDiskBytes: Int64 = defaultDiskBytes,
        maxMemoryBytes: Int64 = defaultMemoryBytes,
        maxBackdrops: Int = defaultMaxBackdrops
    ) {
        self.directory = directory
        self.transport = transport
        self.maxDiskBytes = max(0, maxDiskBytes)
        self.maxMemoryBytes = max(0, maxMemoryBytes)
        self.maxBackdrops = max(1, maxBackdrops)
        if let directory {
            try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        }
    }

    public func artwork(
        for urlString: String,
        role: ArtworkRole = .poster,
        forceRefresh: Bool = false
    ) async throws -> CachedArtwork {
        let trimmed = urlString.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let url = URL(string: trimmed),
              let scheme = url.scheme?.lowercased(),
              scheme == "http" || scheme == "https",
              url.host != nil
        else {
            throw ArtworkCacheError.invalidURL
        }

        let key = CacheKey(url: trimmed, role: role)
        if !forceRefresh {
            if let hit = getMemory(key: key) {
                return hit
            }
            if failedKeys.contains(key) {
                throw ArtworkCacheError.decodeFailed
            }
        } else {
            failedKeys.remove(key)
        }

        if let existing = inFlight[key] {
            return try await existing.value
        }

        let task = Task<CachedArtwork, any Error> { [transport, directory, maxDiskBytes] in
            let data: Data
            if !forceRefresh, let cachedData = Self.readDisk(directory: directory, url: trimmed) {
                data = cachedData
            } else {
                let fetched = try await transport.fetch(url: url)
                data = fetched
                Self.writeDisk(directory: directory, url: trimmed, data: fetched, maxDiskBytes: maxDiskBytes)
            }
            return try Self.decode(data: data, role: role)
        }

        inFlight[key] = task
        do {
            let decoded = try await task.value
            inFlight.removeValue(forKey: key)
            setMemory(decoded, for: key)
            return decoded
        } catch {
            inFlight.removeValue(forKey: key)
            if !Task.isCancelled {
                failedKeys.insert(key)
            }
            throw error
        }
    }

    public func cachedRoomTone(for urlString: String, role: ArtworkRole = .backdrop) -> RoomTone? {
        let key = CacheKey(url: urlString.trimmingCharacters(in: .whitespacesAndNewlines), role: role)
        return memoryBackdrops[key]?.artwork.room ?? memoryPosters[key]?.artwork.room
    }

    public func clearMemory() {
        memoryPosters.removeAll()
        memoryBackdrops.removeAll()
        posterMemoryBytes = 0
    }

    public func clearFailures() {
        failedKeys.removeAll()
    }

    public func clearDisk() {
        guard let directory else { return }
        let fm = FileManager.default
        guard let entries = try? fm.contentsOfDirectory(at: directory, includingPropertiesForKeys: nil) else {
            return
        }
        for url in entries where url.lastPathComponent.hasSuffix(Self.fileSuffix) {
            try? fm.removeItem(at: url)
        }
    }

    public func clearAll() {
        clearMemory()
        clearFailures()
        clearDisk()
    }

    public func diskUsageBytes() -> Int64 {
        guard let directory else { return 0 }
        let fm = FileManager.default
        guard let entries = try? fm.contentsOfDirectory(
            at: directory,
            includingPropertiesForKeys: [.fileSizeKey]
        ) else {
            return 0
        }
        var total: Int64 = 0
        for url in entries where url.lastPathComponent.hasSuffix(Self.fileSuffix) {
            if let size = (try? url.resourceValues(forKeys: [.fileSizeKey]))?.fileSize {
                total += Int64(size)
            }
        }
        return total
    }

    private func tick() -> UInt64 {
        clock += 1
        return clock
    }

    private func getMemory(key: CacheKey) -> CachedArtwork? {
        switch key.role {
        case .poster:
            guard var record = memoryPosters[key] else { return nil }
            record.lastUsed = tick()
            memoryPosters[key] = record
            return record.artwork
        case .backdrop:
            guard var record = memoryBackdrops[key] else { return nil }
            record.lastUsed = tick()
            memoryBackdrops[key] = record
            return record.artwork
        }
    }

    private func setMemory(_ artwork: CachedArtwork, for key: CacheKey) {
        let cost = Int64(artwork.image.width * artwork.image.height * 4)
        let record = MemoryRecord(artwork: artwork, byteCost: cost, lastUsed: tick())
        switch key.role {
        case .poster:
            if let old = memoryPosters.removeValue(forKey: key) {
                posterMemoryBytes -= old.byteCost
            }
            memoryPosters[key] = record
            posterMemoryBytes += cost
            while posterMemoryBytes > maxMemoryBytes,
                  let oldest = memoryPosters.min(by: { $0.value.lastUsed < $1.value.lastUsed })
            {
                memoryPosters.removeValue(forKey: oldest.key)
                posterMemoryBytes -= oldest.value.byteCost
            }
        case .backdrop:
            memoryBackdrops[key] = record
            while memoryBackdrops.count > maxBackdrops,
                  let oldest = memoryBackdrops.min(by: { $0.value.lastUsed < $1.value.lastUsed })
            {
                memoryBackdrops.removeValue(forKey: oldest.key)
            }
        }
    }

    private static func decode(data: Data, role: ArtworkRole) throws -> CachedArtwork {
        let options: [CFString: Any] = [
            kCGImageSourceShouldCache: false,
        ]
        guard let source = CGImageSourceCreateWithData(data as CFData, options as CFDictionary) else {
            throw ArtworkCacheError.decodeFailed
        }
        let thumbOptions: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceShouldCacheImmediately: true,
            kCGImageSourceThumbnailMaxPixelSize: role.maxPixelSide,
        ]
        guard let image = CGImageSourceCreateThumbnailAtIndex(source, 0, thumbOptions as CFDictionary) else {
            throw ArtworkCacheError.decodeFailed
        }
        let blurred: CGImage? = role == .backdrop ? ArtworkBlur.blurredWash(from: image) : nil
        let room = OKLCHExtractor.roomTone(from: image)
        return CachedArtwork(image: image, blurred: blurred, room: room)
    }

    private static func cacheFileURL(directory: URL, url: String) -> URL {
        let digest = SHA256.hash(data: Data(url.utf8))
        let hex = digest.map { String(format: "%02x", $0) }.joined()
        return directory.appendingPathComponent(hex + fileSuffix)
    }

    private static func readDisk(directory: URL?, url: String) -> Data? {
        guard let directory else { return nil }
        let fileURL = cacheFileURL(directory: directory, url: url)
        guard let data = try? Data(contentsOf: fileURL) else { return nil }
        try? FileManager.default.setAttributes([.modificationDate: Date()], ofItemAtPath: fileURL.path)
        return data
    }

    private static func writeDisk(directory: URL?, url: String, data: Data, maxDiskBytes: Int64) {
        guard let directory, maxDiskBytes > 0, !data.isEmpty else { return }
        let fm = FileManager.default
        try? fm.createDirectory(at: directory, withIntermediateDirectories: true)
        let target = cacheFileURL(directory: directory, url: url)
        let temp = directory.appendingPathComponent(".\(target.lastPathComponent)-\(UUID().uuidString).tmp")
        do {
            try data.write(to: temp, options: [])
            if fm.fileExists(atPath: target.path) {
                _ = try fm.replaceItemAt(target, withItemAt: temp)
            } else {
                try fm.moveItem(at: temp, to: target)
            }
            pruneDisk(directory: directory, maxBytes: maxDiskBytes)
        } catch {
            try? fm.removeItem(at: temp)
        }
    }

    private static func pruneDisk(directory: URL, maxBytes: Int64) {
        let fm = FileManager.default
        guard let entries = try? fm.contentsOfDirectory(
            at: directory,
            includingPropertiesForKeys: [.fileSizeKey, .contentModificationDateKey]
        ) else {
            return
        }
        struct DiskFile {
            let url: URL
            let size: Int64
            let modified: Date
        }
        var files: [DiskFile] = []
        var total: Int64 = 0
        for url in entries where url.lastPathComponent.hasSuffix(fileSuffix) {
            let values = try? url.resourceValues(forKeys: [.fileSizeKey, .contentModificationDateKey])
            let size = Int64(values?.fileSize ?? 0)
            let modified = values?.contentModificationDate ?? .distantPast
            files.append(DiskFile(url: url, size: size, modified: modified))
            total += size
        }
        guard total > maxBytes else { return }
        files.sort { $0.modified < $1.modified }
        for file in files {
            guard total > maxBytes else { break }
            try? fm.removeItem(at: file.url)
            total -= file.size
        }
    }
}
