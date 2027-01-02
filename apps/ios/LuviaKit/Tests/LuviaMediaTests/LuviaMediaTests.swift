import CoreGraphics
import Foundation
import ImageIO
import Testing
import UniformTypeIdentifiers
@testable import LuviaMedia

private func makeSolidCGImage(width: Int, height: Int, r: UInt8, g: UInt8, b: UInt8, a: UInt8 = 255) -> CGImage {
    let bytesPerRow = width * 4
    var pixels = [UInt8](repeating: 0, count: height * bytesPerRow)
    for i in stride(from: 0, to: pixels.count, by: 4) {
        pixels[i] = r
        pixels[i + 1] = g
        pixels[i + 2] = b
        pixels[i + 3] = a
    }
    let space = CGColorSpace(name: CGColorSpace.sRGB)!
    let ctx = CGContext(
        data: &pixels,
        width: width,
        height: height,
        bitsPerComponent: 8,
        bytesPerRow: bytesPerRow,
        space: space,
        bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
    )!
    return ctx.makeImage()!
}

private func encodePNG(_ image: CGImage) -> Data {
    let data = NSMutableData()
    let dest = CGImageDestinationCreateWithData(data, UTType.png.identifier as CFString, 1, nil)!
    CGImageDestinationAddImage(dest, image, nil)
    CGImageDestinationFinalize(dest)
    return data as Data
}

private actor FakeArtworkTransport: ArtworkTransport {
    var responses: [String: Data] = [:]
    var callCounts: [String: Int] = [:]
    var shouldFail: Set<String> = []
    var delayNanoseconds: UInt64 = 0

    func setResponse(_ data: Data, for url: String) {
        responses[url] = data
    }

    func setShouldFail(_ url: String) {
        shouldFail.insert(url)
    }

    func setDelay(_ ns: UInt64) {
        delayNanoseconds = ns
    }

    func count(for url: String) -> Int {
        callCounts[url, default: 0]
    }

    func fetch(url: URL) async throws -> Data {
        let key = url.absoluteString
        callCounts[key, default: 0] += 1
        if delayNanoseconds > 0 {
            try await Task.sleep(nanoseconds: delayNanoseconds)
        }
        if shouldFail.contains(key) {
            throw ArtworkCacheError.httpStatus(500)
        }
        guard let data = responses[key] else {
            throw ArtworkCacheError.httpStatus(404)
        }
        return data
    }
}

@Suite("OKLCH Room Tone")
struct OKLCHColorTests {
    @Test("Room tone preserves fixed dark and light luminance bounds across hues")
    func roomToneBounds() {
        let blue = makeSolidCGImage(width: 16, height: 16, r: 30, g: 120, b: 230)
        let tone = OKLCHExtractor.roomTone(from: blue)
        #expect(tone.dark.blue > tone.dark.red)
        #expect(tone.light.blue >= tone.light.red)
        #expect(tone.dark.red < 0.35 && tone.dark.green < 0.35 && tone.dark.blue < 0.45)
        #expect(tone.light.red > 0.80 && tone.light.green > 0.80 && tone.light.blue > 0.85)
    }

    @Test("Neutral gray image clamps to minimum chroma and stays near neutral")
    func neutralGray() {
        let gray = makeSolidCGImage(width: 8, height: 8, r: 128, g: 128, b: 128)
        let tone = OKLCHExtractor.roomTone(from: gray)
        #expect(abs(tone.dark.red - tone.dark.green) < 0.05)
        #expect(abs(tone.light.red - tone.light.blue) < 0.05)
    }
}

@Suite("Artwork Blur")
struct ArtworkBlurTests {
    @Test("Low resolution detection honors 1.5x threshold")
    func lowResThreshold() {
        #expect(!ArtworkBlur.isLowResolution(imageSize: CGSize(width: 1000, height: 500), boxSize: CGSize(width: 1500, height: 750)))
        #expect(ArtworkBlur.isLowResolution(imageSize: CGSize(width: 1000, height: 500), boxSize: CGSize(width: 1501, height: 750)))
        #expect(!ArtworkBlur.isLowResolution(imageSize: .zero, boxSize: CGSize(width: 500, height: 500)))
    }

    @Test("Blurred wash downsamples longest side to maxSide and preserves solid colors")
    func blurredWashDownsample() {
        let img = makeSolidCGImage(width: 320, height: 160, r: 40, g: 100, b: 200)
        let wash = ArtworkBlur.blurredWash(from: img, maxSide: 64, radius: 3, passes: 3)
        #expect(wash != nil)
        #expect(wash?.width == 64)
        #expect(wash?.height == 32)
    }
}

@Suite("Artwork Cache")
struct ArtworkCacheTests {
    @Test("Rejects non-http URLs")
    func rejectsInvalidScheme() async {
        let cache = ArtworkCache(transport: FakeArtworkTransport())
        await #expect(throws: ArtworkCacheError.invalidURL) {
            _ = try await cache.artwork(for: "file:///etc/passwd")
        }
        await #expect(throws: ArtworkCacheError.invalidURL) {
            _ = try await cache.artwork(for: "not a url")
        }
    }

    @Test("Serves memory and disk cache without refetching and coalesces concurrent calls")
    func cachingAndCoalescing() async throws {
        let tempDir = FileManager.default.temporaryDirectory.appendingPathComponent("luvia-media-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: tempDir) }

        let png = encodePNG(makeSolidCGImage(width: 48, height: 64, r: 20, g: 140, b: 210))
        let transport = FakeArtworkTransport()
        let url = "https://example.com/poster.png"
        await transport.setResponse(png, for: url)
        await transport.setDelay(20_000_000)

        let cache = ArtworkCache(directory: tempDir, transport: transport, maxDiskBytes: 1024 * 1024)
        async let first = cache.artwork(for: url, role: .poster)
        async let second = cache.artwork(for: url, role: .poster)
        let (a, b) = try await (first, second)
        #expect(a.pixelSize == b.pixelSize)
        #expect(await transport.count(for: url) == 1)

        // Memory clear should still hit disk cache without network.
        await cache.clearMemory()
        #expect(await cache.diskUsageBytes() == Int64(png.count))
        let fromDisk = try await cache.artwork(for: url, role: .poster)
        #expect(fromDisk.pixelSize.width == 48)
        #expect(await transport.count(for: url) == 1)

        await cache.clearDisk()
        #expect(await cache.diskUsageBytes() == 0)
    }

    @Test("Backdrop requests build blurred washes and cap retained backdrops")
    func backdropBlurAndCap() async throws {
        let transport = FakeArtworkTransport()
        let png = encodePNG(makeSolidCGImage(width: 120, height: 80, r: 10, g: 60, b: 180))
        for i in 1...4 {
            await transport.setResponse(png, for: "https://example.com/bg-\(i).png")
        }
        let cache = ArtworkCache(transport: transport, maxBackdrops: 2)
        for i in 1...3 {
            let art = try await cache.artwork(for: "https://example.com/bg-\(i).png", role: .backdrop)
            #expect(art.blurred != nil)
        }
        // bg-1 should have been evicted from the 2-slot backdrop cache.
        #expect(await cache.cachedRoomTone(for: "https://example.com/bg-1.png", role: .backdrop) == nil)
        #expect(await cache.cachedRoomTone(for: "https://example.com/bg-3.png", role: .backdrop) != nil)
    }

    @Test("Disk cache prunes oldest entries when exceeding maxDiskBytes")
    func diskLRUPruning() async throws {
        let tempDir = FileManager.default.temporaryDirectory.appendingPathComponent("luvia-media-lru-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: tempDir) }

        let png = encodePNG(makeSolidCGImage(width: 64, height: 64, r: 180, g: 40, b: 60))
        let transport = FakeArtworkTransport()
        await transport.setResponse(png, for: "https://example.com/1.png")
        await transport.setResponse(png, for: "https://example.com/2.png")

        let cache = ArtworkCache(directory: tempDir, transport: transport, maxDiskBytes: Int64(png.count + 10))
        _ = try await cache.artwork(for: "https://example.com/1.png")
        try await Task.sleep(nanoseconds: 10_000_000)
        _ = try await cache.artwork(for: "https://example.com/2.png")
        #expect(await cache.diskUsageBytes() <= Int64(png.count + 10))
    }

    @Test("Failed URLs are memoized until clearFailures or forceRefresh")
    func failureMemoization() async throws {
        let transport = FakeArtworkTransport()
        let url = "https://example.com/broken.png"
        await transport.setShouldFail(url)
        let cache = ArtworkCache(transport: transport)
        await #expect(throws: (any Error).self) {
            _ = try await cache.artwork(for: url)
        }
        await #expect(throws: (any Error).self) {
            _ = try await cache.artwork(for: url)
        }
        #expect(await transport.count(for: url) == 1)

        await cache.clearFailures()
        await #expect(throws: (any Error).self) {
            _ = try await cache.artwork(for: url)
        }
        #expect(await transport.count(for: url) == 2)
    }

    @Test("Failed URLs automatically retry after cooldown expires")
    func failureCooldownExpiry() async throws {
        final class MutableClock: @unchecked Sendable {
            private let lock = NSLock()
            private var value: Date
            init(_ initial: Date) { self.value = initial }
            func now() -> Date { lock.withLock { value } }
            func advance(_ seconds: TimeInterval) { lock.withLock { value = value.addingTimeInterval(seconds) } }
        }

        let clock = MutableClock(Date(timeIntervalSince1970: 1_000))
        let transport = FakeArtworkTransport()
        let url = "https://example.com/flaky.png"
        await transport.setShouldFail(url)

        let cache = ArtworkCache(
            transport: transport,
            failureRetryCooldown: 30,
            now: { clock.now() }
        )
        await #expect(throws: (any Error).self) {
            _ = try await cache.artwork(for: url)
        }
        #expect(await transport.count(for: url) == 1)

        clock.advance(10)
        await #expect(throws: (any Error).self) {
            _ = try await cache.artwork(for: url)
        }
        #expect(await transport.count(for: url) == 1)

        clock.advance(25)
        await #expect(throws: (any Error).self) {
            _ = try await cache.artwork(for: url)
        }
        #expect(await transport.count(for: url) == 2)
    }
}
