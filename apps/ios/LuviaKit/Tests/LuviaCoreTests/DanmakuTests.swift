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

    @Test("Bilibili pure matching helpers cover tags, clocks, merges and episode marks")
    func bilibiliPureHelpers() {
        #expect(BilibiliDanmakuSource.stripTags("<em class=\"keyword\">三体</em> &amp; &quot;黑暗森林&quot;&nbsp;&#39;1&#39;") == "三体 & \"黑暗森林\" '1'")
        #expect(BilibiliDanmakuSource.clockSeconds("1:02:03") == 3723)
        #expect(BilibiliDanmakuSource.clockSeconds("12:30") == 750)
        #expect(BilibiliDanmakuSource.clockSeconds("bad") == 0)
        #expect(BilibiliDanmakuSource.clockSeconds("") == 0)

        let c1 = BilibiliDanmakuSource.Candidate(bvid: "BV1", title: "A")
        let c2 = BilibiliDanmakuSource.Candidate(bvid: "BV2", title: "B")
        let merged = BilibiliDanmakuSource.mergeHits(into: [c1], more: [c1, c2])
        #expect(merged.map(\.bvid) == ["BV1", "BV2"])

        #expect(BilibiliDanmakuSource.longestSharedRun(Array("abcdef".unicodeScalars), Array("xxbcdey".unicodeScalars)) == 4)
        #expect(BilibiliDanmakuSource.longestSharedRun([], Array("a".unicodeScalars)) == 0)
        #expect(BilibiliDanmakuSource.namesTheSeries(title: "凡人修仙传（1-100）", query: "凡人修仙传"))
        #expect(!BilibiliDanmakuSource.namesTheSeries(title: "凡人修仙传", query: "凡人修仙传"))
        #expect(BilibiliDanmakuSource.coversEpisode(title: "凡人修仙传（1-12）", episode: 6))
        #expect(!BilibiliDanmakuSource.coversEpisode(title: "凡人修仙传（1-12）", episode: 13))
        #expect(BilibiliDanmakuSource.namesTheEpisode(title: "某剧 第3集", episode: 3))
        #expect(!BilibiliDanmakuSource.namesTheEpisode(title: "某剧 第3集", episode: 4))
        #expect(BilibiliDanmakuSource.namesAnotherEpisode(title: "某剧 第3集", episode: 4))
        #expect(!BilibiliDanmakuSource.namesAnotherEpisode(title: "某剧 第3集", episode: 3))
        #expect(!BilibiliDanmakuSource.namesAnotherEpisode(title: "某剧 合集", episode: 3))
        #expect(BilibiliDanmakuSource.isDrawable(mode: 1))
        #expect(BilibiliDanmakuSource.isDrawable(mode: 4))
        #expect(BilibiliDanmakuSource.isDrawable(mode: 5))
        #expect(!BilibiliDanmakuSource.isDrawable(mode: 7))
        #expect(BilibiliDanmakuSource.pickPage([], episode: 1) == nil)
        #expect(BilibiliDanmakuSource.pickPage([BilibiliDanmakuSource.Page(cid: 1, page: 1, part: "1")], episode: 0) == nil)
        #expect(BilibiliDanmakuSource.pickPage([BilibiliDanmakuSource.Page(cid: 1, page: 1, part: "3")], episode: 1) == nil)
    }

    @Test("BilibiliDanmakuSource lookup decodes deflate segments, sorts and caches results")
    func bilibiliLookupHappyPathAndCache() async throws {
        let segBody = encodeSegment(items: [
            (progressMs: 8000, mode: 1, size: 25, color: 0xFFFFFF, text: "late"),
            (progressMs: 2000, mode: 5, size: 25, color: 0x00FF00, text: "early"),
            (progressMs: 3000, mode: 7, size: 25, color: 0xFFFFFF, text: "advanced-skipped"),
            (progressMs: 4000, mode: 1, size: 25, color: 0xFFFFFF, text: "   "),
        ])
        let deflated = deflatePayload(segBody, raw: true)
        let searchJSON = Data(#"{"code":0,"data":{"result":[{"bvid":"BV100","title":"<em>凡人修仙传</em>（1-10）","duration":"45:00","play":10000,"pubdate":1700000000,"videos":10}]}}"#.utf8)
        let pagesJSON = Data(#"{"code":0,"data":[{"cid":555,"page":1,"part":"第1集","duration":400},{"cid":556,"page":2,"part":"第2集","duration":400}]}"#.utf8)

        let transport = MockDanmakuTransport { request in
            guard let url = request.url else { throw URLError(.badURL) }
            let path = url.path
            let items = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems ?? []
            if path.contains("search/type") {
                let page = items.first(where: { $0.name == "page" })?.value ?? "1"
                return HTTPWireResponse(statusCode: 200, body: page == "1" ? searchJSON : Data(#"{"code":0,"data":{"result":[]}}"#.utf8))
            }
            if path.contains("pagelist") {
                return HTTPWireResponse(statusCode: 200, body: pagesJSON)
            }
            if path.contains("seg.so") {
                let seg = items.first(where: { $0.name == "segment_index" })?.value ?? "1"
                if seg == "1" {
                    return HTTPWireResponse(statusCode: 200, headers: ["Content-Encoding": "deflate"], body: deflated)
                }
                return HTTPWireResponse(statusCode: 200, body: Data())
            }
            return HTTPWireResponse(statusCode: 404, body: Data())
        }

        let source = BilibiliDanmakuSource(transport: transport, timeoutSeconds: 5)
        let first = await source.lookup(title: "凡人修仙传", episode: 1)
        #expect(first.error == nil)
        #expect(first.result.reason == .ready)
        #expect(first.result.items.map(\.text) == ["early", "late"])
        let segHitsAfterFirst = await transport.segmentRequests
        #expect(segHitsAfterFirst == 2)

        // Second lookup hits in-memory cid cache and avoids re-fetching segments.
        let second = await source.lookup(title: "凡人修仙传", episode: 1)
        #expect(second.result.reason == .ready)
        #expect(second.result.items.map(\.text) == ["early", "late"])
        #expect(await transport.segmentRequests == segHitsAfterFirst)
    }

    @Test("BilibiliDanmakuSource handles empty query, failures, noMatch, noEpisode, empty and partial segments")
    func bilibiliLookupEdgeCases() async throws {
        // Empty query never touches transport.
        let idle = MockDanmakuTransport { _ in throw URLError(.notConnectedToInternet) }
        let idleSrc = BilibiliDanmakuSource(transport: idle)
        let emptyRes = await idleSrc.lookup(title: "【】", episode: 1)
        #expect(emptyRes.result.reason == .noMatch)
        #expect(emptyRes.error == nil)
        #expect(await idle.totalRequests == 0)

        // All search requests fail -> .failed with error.
        let failSrc = BilibiliDanmakuSource(transport: idle)
        let failRes = await failSrc.lookup(title: "凡人修仙传", episode: 1)
        #expect(failRes.result.reason == .failed)
        #expect(failRes.error != nil)

        // Search succeeds with zero hits -> .noMatch.
        let noHit = MockDanmakuTransport { _ in
            HTTPWireResponse(statusCode: 200, body: Data(#"{"code":0,"data":{"result":[]}}"#.utf8))
        }
        let noHitRes = await BilibiliDanmakuSource(transport: noHit).lookup(title: "凡人修仙传", episode: 1)
        #expect(noHitRes.result.reason == .noMatch)

        // Candidate matches title, pagelist lacks requested episode -> .noEpisode.
        let searchJSON = Data(#"{"code":0,"data":{"result":[{"bvid":"BV200","title":"凡人修仙传","duration":"20:00","videos":1}]}}"#.utf8)
        let wrongPagesJSON = Data(#"{"code":0,"data":[{"cid":777,"page":1,"part":"第1集","duration":100}]}"#.utf8)
        let noEp = MockDanmakuTransport { request in
            let path = request.url?.path ?? ""
            if path.contains("search/type") { return HTTPWireResponse(statusCode: 200, body: searchJSON) }
            return HTTPWireResponse(statusCode: 200, body: wrongPagesJSON)
        }
        let noEpRes = await BilibiliDanmakuSource(transport: noEp).lookup(title: "凡人修仙传", episode: 5)
        #expect(noEpRes.result.reason == .noEpisode)

        // Matching episode with empty segment -> .empty.
        let emptySeg = MockDanmakuTransport { request in
            let path = request.url?.path ?? ""
            if path.contains("search/type") { return HTTPWireResponse(statusCode: 200, body: searchJSON) }
            if path.contains("pagelist") { return HTTPWireResponse(statusCode: 200, body: wrongPagesJSON) }
            return HTTPWireResponse(statusCode: 200, body: Data())
        }
        let emptySegRes = await BilibiliDanmakuSource(transport: emptySeg).lookup(title: "凡人修仙传", episode: 1)
        #expect(emptySegRes.result.reason == .empty)

        // Segment 1 succeeds, segment 2 returns 500 -> returns partial items without caching.
        let seg1 = encodeSegment(items: [(progressMs: 1000, mode: 1, size: 25, color: 0xFFFFFF, text: "seg1")])
        let longPagesJSON = Data(#"{"code":0,"data":[{"cid":888,"page":1,"part":"第1集","duration":400}]}"#.utf8)
        let partial = MockDanmakuTransport { request in
            guard let url = request.url else { throw URLError(.badURL) }
            if url.path.contains("search/type") { return HTTPWireResponse(statusCode: 200, body: searchJSON) }
            if url.path.contains("pagelist") { return HTTPWireResponse(statusCode: 200, body: longPagesJSON) }
            let seg = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems?.first(where: { $0.name == "segment_index" })?.value
            if seg == "1" { return HTTPWireResponse(statusCode: 200, body: seg1) }
            return HTTPWireResponse(statusCode: 500, body: Data())
        }
        let partialSrc = BilibiliDanmakuSource(transport: partial)
        let p1 = await partialSrc.lookup(title: "凡人修仙传", episode: 1)
        #expect(p1.result.reason == .ready)
        #expect(p1.result.items.map(\.text) == ["seg1"])
        let hitsAfterPartial = await partial.segmentRequests
        _ = await partialSrc.lookup(title: "凡人修仙传", episode: 1)
        #expect(await partial.segmentRequests > hitsAfterPartial)
    }
}

private func encodeSegment(items: [(progressMs: UInt64, mode: UInt64, size: UInt64, color: UInt64, text: String)]) -> Data {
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
    var out: [UInt8] = []
    for item in items {
        let elem = fieldVarint(2, item.progressMs)
            + fieldVarint(3, item.mode)
            + fieldVarint(4, item.size)
            + fieldVarint(5, item.color)
            + fieldBytes(7, Array(item.text.utf8))
        out += fieldBytes(1, elem)
    }
    return Data(out)
}

private func deflatePayload(_ plain: Data, raw: Bool) -> Data {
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

private actor MockDanmakuTransport: HTTPTransport {
    private let handler: @Sendable (URLRequest) async throws -> HTTPWireResponse
    private(set) var totalRequests = 0
    private(set) var segmentRequests = 0

    init(handler: @escaping @Sendable (URLRequest) async throws -> HTTPWireResponse) {
        self.handler = handler
    }

    func send(_ request: URLRequest) async throws -> HTTPWireResponse {
        totalRequests += 1
        if request.url?.path.contains("seg.so") == true {
            segmentRequests += 1
        }
        return try await handler(request)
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
