import Foundation
import LuviaCore
import Testing

@Suite("Hongguo Rule Contract")
struct HongguoRuleTests {
    private func makeHongguoSource(
        handler: @escaping StubHTTPTransport.Handler
    ) throws -> (RuleSource, StubHTTPTransport) {
        let transport = StubHTTPTransport(handler: handler)
        let set = try RuleLoader.load(
            directory: FixtureLoader.rulesDirectory,
            options: RuleEngineOptions(transport: transport, environment: DictionaryEnvironmentProvider([:]))
        )
        #expect(set.diagnostics.isEmpty)
        let source = try #require(set.source(id: "hongguo"))
        return (source, transport)
    }

    @Test("Home extracts sections from SSR _ROUTER_DATA HTML")
    func homeFromRouterData() async throws {
        let body = try FixtureLoader.data(source: "hongguo", fixture: "home.page.txt")
        let (hongguo, _) = try makeHongguoSource { _ in
            HTTPWireResponse(statusCode: 200, body: body)
        }

        let feed = try await hongguo.home()
        #expect(feed.sections.count == 4)
        #expect(feed.sections.map(\.id) == ["all", "human", "comic", "ai"])
        let first = feed.sections[0].cards[0]
        #expect(first.ref == MediaRef(source: "hongguo", id: "7698351941423729689"))
        #expect(first.title == "莞城往事：八十五块闯出亿万身家")
        #expect(first.kind == .series)
        #expect(first.tags == ["逆袭", "剧情"])
        #expect(first.remarks.contains("全150集"))
    }

    @Test("List branches between category HTML and JSON search")
    func listBranches() async throws {
        let categoryBody = try FixtureLoader.data(source: "hongguo", fixture: "category.page.txt")
        let searchBody = try FixtureLoader.data(source: "hongguo", fixture: "search.json")
        let (hongguo, transport) = try makeHongguoSource { req in
            if req.path == "/api/search/result" {
                return HTTPWireResponse(statusCode: 200, body: searchBody)
            }
            return HTTPWireResponse(statusCode: 200, body: categoryBody)
        }

        let browse = try await hongguo.list(ListQuery(page: 2))
        #expect(browse.cards.count == 2)
        #expect(browse.page == 2)
        #expect(browse.cards[0].title == "二婚嫁对人，前夫悔破防")

        let search = try await hongguo.list(ListQuery(keyword: "逆袭", page: 1))
        #expect(search.cards.count == 2)
        #expect(search.page == 1)
        #expect(search.cards[0].title == "莞城往事：八十五块闯出亿万身家")

        let reqs = await transport.requests()
        #expect(reqs.count == 2)
        #expect(reqs[0].path == "/category")
        #expect(reqs[1].path == "/api/search/result")
    }

    @Test("Detail maps cast roles via each + record")
    func detailMapsCast() async throws {
        let body = try FixtureLoader.data(source: "hongguo", fixture: "detail.page.txt")
        let (hongguo, _) = try makeHongguoSource { _ in
            HTTPWireResponse(statusCode: 200, body: body)
        }

        let detail = try await hongguo.detail(for: MediaRef(source: "hongguo", id: "7706512650816982040"))
        #expect(detail.title == "少夫人来自东北3")
        #expect(detail.episodeCount == 3)
        #expect(detail.cast.count == 2)
        #expect(detail.cast[0].name == "梁雯晶")
        #expect(detail.cast[0].role == "饰 钱小卉")
    }

    @Test("Episodes number bare vid_list entries using index")
    func episodesUseIndex() async throws {
        let body = try FixtureLoader.data(source: "hongguo", fixture: "detail.page.txt")
        let (hongguo, _) = try makeHongguoSource { _ in
            HTTPWireResponse(statusCode: 200, body: body)
        }

        let episodes = try await hongguo.episodes(for: MediaRef(source: "hongguo", id: "7706512650816982040"))
        #expect(episodes.count == 3)
        #expect(episodes.map(\.number) == [1, 2, 3])
        #expect(episodes[0].id == episodes[0].payload)
    }

    @Test("Resolve reads direct main_url")
    func resolveDirectURL() async throws {
        let body = try FixtureLoader.data(source: "hongguo", fixture: "play.json")
        let (hongguo, _) = try makeHongguoSource { _ in
            HTTPWireResponse(statusCode: 200, body: body)
        }

        let ep = Episode(media: MediaRef(source: "hongguo", id: "s1"), id: "v1", number: 1, payload: "v1")
        let playback = try await hongguo.resolve(episode: ep)
        #expect(playback.url == "https://v11-hgweb.qznovelvod.com/fixture/video")
        #expect(playback.urlKind == "mp4")
    }
}
