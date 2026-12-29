import Foundation
import Testing
import zlib
@testable import LuviaCore

@Suite("Danmaku Matching, Protobuf & Priority")
struct DanmakuTests {
    @Test("Protobuf parser decodes comments by tag regardless of field order")
    func parseProtobufSegments() throws {
        func varint(_ value: UInt64) -> [UInt8] {
            var v = value
            var out: [UInt8] = []
            while true {
                var byte = UInt8(v & 0x7F)
                v >>= 7
                if v != 0 { byte |= 0x80 }
                out.append(byte)
                if v == 0 { break }
            }
            return out
        }

        func fieldVarint(_ number: UInt64, _ value: UInt64) -> [UInt8] {
            varint((number << 3) | 0) + varint(value)
        }

        func fieldBytes(_ number: UInt64, _ payload: [UInt8]) -> [UInt8] {
            varint((number << 3) | 2) + varint(UInt64(payload.count)) + payload
        }

        // Put text (7) before progress (2), color (5), size (4), mode (3), plus an unknown field 9.
        let comment = fieldBytes(7, Array("hello danmaku".utf8))
            + fieldVarint(9, 99999)
            + fieldVarint(2, 12345)
            + fieldVarint(5, 0xFF00AA)
            + fieldVarint(4, 25)
            + fieldVarint(3, 1)

        let body = Data(fieldBytes(1, comment))
        let items = try DanmakuProtobuf.parseSegments(body)
        #expect(items.count == 1)
        #expect(items[0].progressMs == 12345)
        #expect(items[0].mode == 1)
        #expect(items[0].size == 25)
        #expect(items[0].color == 0xFF00AA)
        #expect(items[0].text == "hello danmaku")
    }

    @Test("Deflate decoder handles both zlib-wrapped and raw deflate")
    func decompressBothFormats() throws {
        let plain = Data(String(repeating: "luvia danmaku segment ", count: 32).utf8)

        func compress(raw: Bool) -> Data {
            var stream = z_stream()
            let windowBits: Int32 = raw ? -MAX_WBITS : MAX_WBITS
            let initRC = deflateInit2_(&stream, Z_DEFAULT_COMPRESSION, Z_DEFLATED, windowBits, 8, Z_DEFAULT_STRATEGY, ZLIB_VERSION, Int32(MemoryLayout<z_stream>.size))
            precondition(initRC == Z_OK)
            defer { deflateEnd(&stream) }
            var out = [UInt8](repeating: 0, count: plain.count + 128)
            let produced: Int = plain.withUnsafeBytes { rawIn in
                stream.next_in = UnsafeMutablePointer<Bytef>(mutating: rawIn.bindMemory(to: Bytef.self).baseAddress!)
                stream.avail_in = uInt(plain.count)
                return out.withUnsafeMutableBytes { rawOut in
                    stream.next_out = rawOut.bindMemory(to: Bytef.self).baseAddress!
                    stream.avail_out = uInt(rawOut.count)
                    _ = deflate(&stream, Z_FINISH)
                    return rawOut.count - Int(stream.avail_out)
                }
            }
            return Data(out.prefix(produced))
        }

        let zlibData = compress(raw: false)
        let rawData = compress(raw: true)
        #expect(try DanmakuProtobuf.decompressDeflate(zlibData) == plain)
        #expect(try DanmakuProtobuf.decompressDeflate(rawData) == plain)
    }

    @Test("Title normalization, matching and candidate ranking prefer series range uploads")
    func titleRanking() {
        let query = BilibiliDanmakuSource.normalizeTitle("【凡人修仙传】")
        #expect(query == "凡人修仙传")
        #expect(BilibiliDanmakuSource.titleMatch(name: "凡人修仙传", query: query) == 3)
        #expect(BilibiliDanmakuSource.titleMatch(name: "凡人修仙传1100", query: query) == 2)
        #expect(BilibiliDanmakuSource.titleMatch(name: "毫不相关的剧", query: query) == 0)

        let reaction = BilibiliDanmakuSource.Candidate(
            bvid: "BV1",
            title: "凡人修仙传 第5集 超燃解析",
            durationSeconds: 600,
            playCount: 500_000,
            uploadedUnix: 1_700_000_000,
            parts: 1
        )
        let series = BilibiliDanmakuSource.Candidate(
            bvid: "BV2",
            title: "凡人修仙传（1-100）",
            durationSeconds: 60_000,
            playCount: 50_000,
            uploadedUnix: 1_600_000_000,
            parts: 100
        )
        let ranked = BilibiliDanmakuSource.rankCandidates([reaction, series], query: query, episode: 5, now: Date(timeIntervalSince1970: 1_760_000_000))
        #expect(ranked.first?.bvid == "BV2")
    }

    @Test("pickPage handles ranges, episode tags, noise qualifiers and unlabelled order")
    func pickPageVariants() {
        let ranged = [
            BilibiliDanmakuSource.Page(cid: 10, page: 1, part: "1-4 4K HDR"),
            BilibiliDanmakuSource.Page(cid: 11, page: 2, part: "5-8 2026-12-01"),
        ]
        #expect(BilibiliDanmakuSource.pickPage(ranged, episode: 3)?.cid == 10)
        #expect(BilibiliDanmakuSource.pickPage(ranged, episode: 6)?.cid == 11)
        #expect(BilibiliDanmakuSource.pickPage(ranged, episode: 9) == nil)

        let tagged = [
            BilibiliDanmakuSource.Page(cid: 20, page: 1, part: "EP01 初遇 45分钟"),
            BilibiliDanmakuSource.Page(cid: 21, page: 2, part: "第2集 重逢"),
        ]
        #expect(BilibiliDanmakuSource.pickPage(tagged, episode: 2)?.cid == 21)

        let unlabelled = [
            BilibiliDanmakuSource.Page(cid: 30, page: 1, part: "开头"),
            BilibiliDanmakuSource.Page(cid: 31, page: 2, part: "尾声"),
        ]
        #expect(BilibiliDanmakuSource.pickPage(unlabelled, episode: 2)?.cid == 31)
    }

    @Test("DanmakuLoader enforces manifest -> external -> comments priority")
    func priorityOrder() async {
        let ep = Episode(media: MediaRef(source: "mock", id: "1"), id: "e1", number: 1)

        let withManifest = StubDanmakuSourceProvider(
            manifestItems: [DanmakuComment(atSeconds: 5, text: "manifest")],
            commentItems: [DanmakuComment(atSeconds: 1, text: "comment")]
        )
        let ext = StubExternalDanmaku(items: [DanmakuComment(atSeconds: 2, text: "external")], reason: .ready)

        let r1 = await DanmakuLoader.load(source: withManifest, external: ext, title: "Show", episode: ep)
        #expect(r1.reason == .ready)
        #expect(r1.items.first?.text == "manifest")

        let noManifest = StubDanmakuSourceProvider(
            manifestItems: [],
            commentItems: [DanmakuComment(atSeconds: 1, text: "comment")]
        )
        let r2 = await DanmakuLoader.load(source: noManifest, external: ext, title: "Show", episode: ep)
        #expect(r2.reason == .ready)
        #expect(r2.items.first?.text == "external")

        let emptyExt = StubExternalDanmaku(items: [], reason: .empty)
        let r3 = await DanmakuLoader.load(source: noManifest, external: emptyExt, title: "Show", episode: ep)
        #expect(r3.reason == .ready)
        #expect(r3.items.first?.text == "comment")

        let emptyAll = StubDanmakuSourceProvider(manifestItems: [], commentItems: [])
        let r4 = await DanmakuLoader.load(source: emptyAll, external: StubExternalDanmaku(items: [], reason: .noEpisode), title: "Show", episode: ep)
        #expect(r4.reason == .noEpisode)
        #expect(r4.items.isEmpty)
    }
}

private struct StubExternalDanmaku: DanmakuSource {
    let items: [DanmakuComment]
    let reason: DanmakuReason

    func lookup(title: String, episode: Int) async -> (result: DanmakuResult, error: (any Error)?) {
        (DanmakuResult(items: items, reason: reason), nil)
    }
}

private struct StubDanmakuSourceProvider: SourceProvider {
    let manifestItems: [DanmakuComment]
    let commentItems: [DanmakuComment]

    var id: String { "mock" }
    var name: String { "Mock" }
    var hasUpdates: Bool { false }
    var supportsComments: Bool { !commentItems.isEmpty }
    var supportsManifest: Bool { !manifestItems.isEmpty }

    func home() async throws -> HomeFeed { HomeFeed() }
    func list(_ query: ListQuery) async throws -> ListPage { ListPage() }
    func updates(day: ScheduleDay) async throws -> [ScheduleUpdate] { [] }
    func detail(for ref: MediaRef) async throws -> MediaDetail { MediaDetail(ref: ref) }
    func episodes(for ref: MediaRef) async throws -> [Episode] { [] }
    func resolve(episode: Episode, lineID: String) async throws -> PlaybackInfo {
        throw SourceError(kind: .unsupported, source: id, op: "resolve")
    }
    func comments(for episode: Episode, limit: Int) async throws -> [DanmakuComment] { commentItems }
    func manifest(for episode: Episode, limit: Int) async throws -> [DanmakuComment] { manifestItems }
    func danmakuWindows(for episode: Episode) async throws -> [DanmakuWindow] { [] }
    func danmakuSegment(for episode: Episode, window: DanmakuWindow) async throws -> [DanmakuComment] { [] }
}
