import Foundation
import LuviaCore
import Testing

@Suite("Kanju Rule Contract")
struct KanjuRuleTests {
    private static let testSecret = "fixture-secret"

    private func makeKanjuSource(
        handler: @escaping StubHTTPTransport.Handler
    ) throws -> (RuleSource, StubHTTPTransport) {
        let transport = StubHTTPTransport { request in
            if request.path == "/v1/users/anonymous" {
                return HTTPWireResponse(
                    statusCode: 201,
                    headers: [:],
                    setCookies: ["ai_movie_session=ums_test_session; Path=/; HttpOnly; Max-Age=31535999; Secure"],
                    body: Data(#"{"user":{"authenticated":false}}"#.utf8)
                )
            }
            return try await handler(request)
        }
        let options = RuleEngineOptions(
            transport: transport,
            environment: DictionaryEnvironmentProvider(["KANJU_SECRET": Self.testSecret])
        )
        let set = try RuleLoader.load(directory: FixtureLoader.rulesDirectory, options: options)
        #expect(set.diagnostics.isEmpty)
        let source = try #require(set.source(id: "kanju"))
        return (source, transport)
    }

    @Test("Home maps sections, cards, and signs requests")
    func homeMapsSectionsAndCards() async throws {
        let body = try FixtureLoader.data(source: "kanju", fixture: "home.json")
        let (kanju, transport) = try makeKanjuSource { _ in
            HTTPWireResponse(statusCode: 200, body: body)
        }

        let feed = try await kanju.home()
        #expect(feed.sections.count == 2)
        let featured = feed.sections[0]
        #expect(featured.id == "featured")
        #expect(featured.title == "精选推荐")
        #expect(featured.subtitle == "本周热播")
        #expect(featured.cards.count == 2)

        let movie = featured.cards[0]
        #expect(movie.ref == MediaRef(source: "kanju", id: "sample-movie"))
        #expect(movie.kind == .movie)
        #expect(movie.year == 2024)
        #expect(movie.area == "内地")
        #expect(movie.tags.count == 2)
        #expect(movie.posterURL == "https://cdn.example/poster-movie.jpg")
        #expect(featured.cards[1].kind == .series)
        #expect(feed.sections[1].cards[0].kind == .anime)

        let steps = await transport.nonSessionRequests()
        #expect(steps.count == 1)
        let req = steps[0]
        #expect(req.path == "/v1/feed/home")
        #expect(req.header("x-ai-movie-client-name") == "dianyingtiantang-frontend")
        #expect(req.header("Cookie") == "ai_movie_session=ums_test_session")
        #expect(FixtureLoader.verifyHMACSignature(request: req, secret: Self.testSecret))
    }

    @Test("List switches intent between browse and search")
    func listSwitchesIntent() async throws {
        let body = try FixtureLoader.data(source: "kanju", fixture: "list.json")
        let (kanju, transport) = try makeKanjuSource { _ in
            HTTPWireResponse(statusCode: 200, body: body)
        }

        let browsePage = try await kanju.list(ListQuery(kind: .movie))
        #expect(browsePage.page == 1)
        #expect(browsePage.hasMore == true)
        #expect(browsePage.cards.count == 2)
        #expect(browsePage.cards[1].kind == .movie)

        _ = try await kanju.list(ListQuery(keyword: "星际世界", page: 2))

        let steps = await transport.nonSessionRequests()
        #expect(steps.count == 2)
        #expect(steps[0].query("kind") == "movie")
        #expect(steps[0].query("q") == nil)
        #expect(steps[0].query("intent") == nil)
        #expect(steps[1].query("q") == "星际世界")
        #expect(steps[1].query("page") == "2")
        #expect(steps[1].query("intent") == "search")
    }

    @Test("Updates select weekday via by:weekday")
    func updatesSelectWeekday() async throws {
        let body = try FixtureLoader.data(source: "kanju", fixture: "updates.json")
        let (kanju, _) = try makeKanjuSource { _ in
            HTTPWireResponse(statusCode: 200, body: body)
        }
        #expect(kanju.hasUpdates == true)

        let updates = try await kanju.updates(day: ScheduleDay(weekday: 2))
        #expect(!updates.isEmpty)
        #expect(updates[0].card.title == "谷雨")
        #expect(updates[0].note == "更新至第30集")
    }

    @Test("Episodes paginate across multiple offset pages")
    func episodesPaginate() async throws {
        let page1 = try FixtureLoader.data(source: "kanju", fixture: "episodes-page-1.json")
        let page2 = try FixtureLoader.data(source: "kanju", fixture: "episodes-page-2.json")
        let (kanju, _) = try makeKanjuSource { req in
            if req.query("offset") == "0" {
                return HTTPWireResponse(statusCode: 200, body: page1)
            }
            return HTTPWireResponse(statusCode: 200, body: page2)
        }

        let episodes = try await kanju.episodes(for: MediaRef(source: "kanju", id: "show-1"))
        #expect(episodes.count == 3)
        #expect(episodes.map(\.id) == ["ep-1", "ep-2", "ep-3"])
        #expect(episodes[0].payload == "token-1")
    }

    @Test("Resolve exchanges ticket and prefers mp4")
    func resolvePrefersMP4() async throws {
        let resolveDoc = try FixtureLoader.data(source: "kanju", fixture: "resolve.json")
        let mp4Doc = try FixtureLoader.data(source: "kanju", fixture: "resolve-line-mp4.json")
        let hlsDoc = try FixtureLoader.data(source: "kanju", fixture: "resolve-line-hls.json")
        let (kanju, _) = try makeKanjuSource { req in
            if req.path == "/v1/playback/resolve-line" {
                let text = String(decoding: req.body, as: UTF8.self)
                if text.contains("ticket-mp4") {
                    return HTTPWireResponse(statusCode: 200, body: mp4Doc)
                }
                return HTTPWireResponse(statusCode: 200, body: hlsDoc)
            }
            return HTTPWireResponse(statusCode: 200, body: resolveDoc)
        }

        let ep = Episode(media: MediaRef(source: "kanju", id: "s1"), id: "ep-1", number: 1, payload: "token-1")
        let playback = try await kanju.resolve(episode: ep)
        #expect(playback.urlKind == "mp4")
        #expect(playback.url == "https://cdn.example/ep-1.mp4?sign=mp4")
        #expect(playback.line.id == "line-mp4")
        #expect(playback.headers["Referer"] == "https://kanju1.com/")
        #expect(playback.headers["Cookie"] == nil) // CDN host differs from baseURL
    }

    @Test("Manifest and segments resolve relative window URLs")
    func manifestAndSegments() async throws {
        let sourceDoc = try FixtureLoader.data(source: "kanju", fixture: "danmuku-source.json")
        let manifestDoc = try FixtureLoader.data(source: "kanju", fixture: "danmuku-manifest.json")
        let seg1 = try FixtureLoader.data(source: "kanju", fixture: "danmuku-segment-1.json")
        let seg2 = try FixtureLoader.data(source: "kanju", fixture: "danmuku-segment-2.json")

        let (kanju, _) = try makeKanjuSource { req in
            if req.path.contains("/danmuku/episodes/") {
                return HTTPWireResponse(statusCode: 200, body: sourceDoc)
            }
            if req.url.absoluteString.hasSuffix("/manifests/19.json") {
                return HTTPWireResponse(statusCode: 200, body: manifestDoc)
            }
            if req.url.absoluteString.contains("0-300000") {
                return HTTPWireResponse(statusCode: 200, body: seg1)
            }
            return HTTPWireResponse(statusCode: 200, body: seg2)
        }

        let ep = Episode(media: MediaRef(source: "kanju", id: "s1"), id: "av_sample_episode_1", number: 1)
        let windows = try await kanju.danmakuWindows(for: ep)
        #expect(windows.count == 2)
        #expect(windows[0].url == "https://files.example/dmu_sample/segments/0-300000.sample.json.gz")
        #expect(windows[0].fromSeconds == 0)
        #expect(windows[0].toSeconds == 300)

        let comments = try await kanju.danmakuSegment(for: ep, window: windows[0])
        #expect(comments.count == 2)
        #expect(comments[0].atSeconds == 0)
        #expect(comments[0].text == "左上角笑死我了!!")
        #expect(comments[1].atSeconds == 17)
    }

    @Test("Missing secret fails with missingCredential before sending")
    func missingSecretRefusesRequest() async throws {
        let transport = StubHTTPTransport { _ in
            HTTPWireResponse(statusCode: 200, body: Data("{}".utf8))
        }
        let set = try RuleLoader.load(
            directory: FixtureLoader.rulesDirectory,
            options: RuleEngineOptions(transport: transport, environment: DictionaryEnvironmentProvider([:]))
        )
        let kanju = try #require(set.source(id: "kanju"))
        do {
            _ = try await kanju.home()
            Issue.record("Expected missingCredential error")
        } catch let error as SourceError {
            #expect(error.kind == .missingCredential)
        }
        let sent = await transport.requests()
        #expect(sent.isEmpty)
    }
}
