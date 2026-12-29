import Foundation

/// Closed set of media categories understood by the player.
/// Upstream granularity outside this set belongs in `MediaCard.tags`.
public enum MediaKind: String, CaseIterable, Codable, Sendable, Hashable {
    case movie
    case series
    case anime
    case variety
}

/// Identifies one media item inside one upstream source.
/// Encodes with capitalized `Source` and `ID` keys for byte-level compatibility
/// with desktop `library.json` and `watchlog.json`.
public struct MediaRef: Codable, Sendable, Hashable, CustomStringConvertible {
    public var source: String
    public var id: String

    public init(source: String, id: String) {
        self.source = source
        self.id = id
    }

    public var isEmpty: Bool {
        source.isEmpty && id.isEmpty
    }

    public var description: String {
        if source.isEmpty { return id }
        if id.isEmpty { return "\(source):" }
        return "\(source):\(id)"
    }

    private enum CodingKeys: String, CodingKey {
        case source = "Source"
        case id = "ID"
    }
}

public struct MediaCard: Sendable, Hashable {
    public var ref: MediaRef
    public var title: String
    public var kind: MediaKind?
    public var year: Int
    public var area: String
    public var tags: [String]
    public var remarks: String
    public var overview: String
    public var posterURL: String
    public var backdropURL: String

    public init(
        ref: MediaRef,
        title: String = "",
        kind: MediaKind? = nil,
        year: Int = 0,
        area: String = "",
        tags: [String] = [],
        remarks: String = "",
        overview: String = "",
        posterURL: String = "",
        backdropURL: String = ""
    ) {
        self.ref = ref
        self.title = title
        self.kind = kind
        self.year = year
        self.area = area
        self.tags = tags
        self.remarks = remarks
        self.overview = overview
        self.posterURL = posterURL
        self.backdropURL = backdropURL
    }
}

public struct HomeSection: Sendable, Hashable {
    public var id: String
    public var title: String
    public var subtitle: String
    public var cards: [MediaCard]

    public init(id: String, title: String, subtitle: String = "", cards: [MediaCard] = []) {
        self.id = id
        self.title = title
        self.subtitle = subtitle
        self.cards = cards
    }
}

public struct HomeFeed: Sendable, Hashable {
    public var sections: [HomeSection]

    public init(sections: [HomeSection] = []) {
        self.sections = sections
    }
}

public struct ListQuery: Sendable, Hashable {
    public var keyword: String
    public var kind: MediaKind?
    public var page: Int

    public init(keyword: String = "", kind: MediaKind? = nil, page: Int = 1) {
        self.keyword = keyword
        self.kind = kind
        self.page = page
    }
}

public struct ListPage: Sendable, Hashable {
    public var cards: [MediaCard]
    public var page: Int
    public var hasMore: Bool

    public init(cards: [MediaCard] = [], page: Int = 1, hasMore: Bool = false) {
        self.cards = cards
        self.page = page
        self.hasMore = hasMore
    }
}

public struct ScheduleDay: Sendable, Hashable {
    /// Monday-based weekday, 1 through 7.
    public var weekday: Int
    public var kind: MediaKind?

    public init(weekday: Int, kind: MediaKind? = nil) {
        self.weekday = weekday
        self.kind = kind
    }
}

public struct ScheduleUpdate: Sendable, Hashable {
    public var card: MediaCard
    public var note: String

    public init(card: MediaCard, note: String = "") {
        self.card = card
        self.note = note
    }
}

public struct CastMember: Sendable, Hashable {
    public var name: String
    public var role: String
    public var image: String

    public init(name: String, role: String = "", image: String = "") {
        self.name = name
        self.role = role
        self.image = image
    }
}

public struct MediaDetail: Sendable, Hashable {
    public var ref: MediaRef
    public var title: String
    public var kind: MediaKind?
    public var year: Int
    public var area: String
    public var tags: [String]
    public var overview: String
    public var posterURL: String
    public var backdropURL: String
    public var remarks: String
    public var actors: [String]
    public var directors: [String]
    public var cast: [CastMember]
    public var crew: [CastMember]
    public var episodeCount: Int

    public init(
        ref: MediaRef,
        title: String = "",
        kind: MediaKind? = nil,
        year: Int = 0,
        area: String = "",
        tags: [String] = [],
        overview: String = "",
        posterURL: String = "",
        backdropURL: String = "",
        remarks: String = "",
        actors: [String] = [],
        directors: [String] = [],
        cast: [CastMember] = [],
        crew: [CastMember] = [],
        episodeCount: Int = 0
    ) {
        self.ref = ref
        self.title = title
        self.kind = kind
        self.year = year
        self.area = area
        self.tags = tags
        self.overview = overview
        self.posterURL = posterURL
        self.backdropURL = backdropURL
        self.remarks = remarks
        self.actors = actors
        self.directors = directors
        self.cast = cast
        self.crew = crew
        self.episodeCount = episodeCount
    }
}

public struct Episode: Sendable, Hashable {
    public var media: MediaRef
    public var id: String
    public var number: Int
    public var title: String
    public var durationSeconds: TimeInterval
    public var payload: String

    public init(
        media: MediaRef,
        id: String,
        number: Int = 0,
        title: String = "",
        durationSeconds: TimeInterval = 0,
        payload: String = ""
    ) {
        self.media = media
        self.id = id
        self.number = number
        self.title = title
        self.durationSeconds = durationSeconds
        self.payload = payload
    }
}

public struct PlaybackLine: Sendable, Hashable {
    public var id: String
    public var label: String
    public var urlKind: String
    public var isDefault: Bool

    public init(id: String, label: String, urlKind: String = "mp4", isDefault: Bool = false) {
        self.id = id
        self.label = label
        self.urlKind = urlKind
        self.isDefault = isDefault
    }
}

public struct PlaybackInfo: Sendable, Hashable {
    public var url: String
    public var urlKind: String
    public var line: PlaybackLine
    public var lines: [PlaybackLine]
    public var headers: [String: String]
    public var expiresInSeconds: TimeInterval

    public init(
        url: String,
        urlKind: String,
        line: PlaybackLine,
        lines: [PlaybackLine],
        headers: [String: String] = [:],
        expiresInSeconds: TimeInterval = 0
    ) {
        self.url = url
        self.urlKind = urlKind
        self.line = line
        self.lines = lines
        self.headers = headers
        self.expiresInSeconds = expiresInSeconds
    }
}

public struct DanmakuComment: Sendable, Hashable {
    /// Time offset from the start of the episode, in seconds.
    public var atSeconds: TimeInterval
    public var text: String
    public var author: String
    /// RGB color encoded as `0xRRGGBB`, or `0` when unspecified.
    public var color: UInt32
    /// 0 or 1 for scrolling, 4 for bottom, 5 for top.
    public var mode: Int

    public init(atSeconds: TimeInterval = 0, text: String, author: String = "", color: UInt32 = 0, mode: Int = 0) {
        self.atSeconds = atSeconds
        self.text = text
        self.author = author
        self.color = color
        self.mode = mode
    }
}

public struct DanmakuWindow: Sendable, Hashable {
    public var fromSeconds: TimeInterval
    public var toSeconds: TimeInterval
    public var url: String
    /// `-1` when omitted by the manifest.
    public var count: Int

    public init(fromSeconds: TimeInterval = 0, toSeconds: TimeInterval = 0, url: String, count: Int = -1) {
        self.fromSeconds = fromSeconds
        self.toSeconds = toSeconds
        self.url = url
        self.count = count
    }
}

public enum SourceErrorKind: String, Sendable, Hashable {
    case network
    case timeout
    case canceled
    case unauthorized
    case missingCredential = "missing_credential"
    case notFound = "not_found"
    case rateLimited = "rate_limited"
    case invalidResponse = "invalid_response"
    case invalidRule = "invalid_rule"
    case noPlayableLine = "no_playable_line"
    case unsupported
}

public struct SourceError: Error, Sendable, CustomStringConvertible {
    public var kind: SourceErrorKind
    public var source: String
    public var op: String
    public var step: String
    public var detail: String

    public init(kind: SourceErrorKind, source: String, op: String, step: String = "", detail: String = "") {
        self.kind = kind
        self.source = source
        self.op = op
        self.step = step
        self.detail = detail
    }

    public var description: String {
        var message = "source \"\(source)\" \(op): \(kind.rawValue)"
        if !step.isEmpty {
            message += " at \(step)"
        }
        if !detail.isEmpty {
            message += ": \(detail)"
        }
        return message
    }
}

public protocol SourceProvider: Sendable {
    var id: String { get }
    var name: String { get }
    var hasUpdates: Bool { get }
    var supportsComments: Bool { get }
    var supportsManifest: Bool { get }

    func home() async throws -> HomeFeed
    func list(_ query: ListQuery) async throws -> ListPage
    func updates(day: ScheduleDay) async throws -> [ScheduleUpdate]
    func detail(for ref: MediaRef) async throws -> MediaDetail
    func episodes(for ref: MediaRef) async throws -> [Episode]
    func resolve(episode: Episode, lineID: String) async throws -> PlaybackInfo
    func comments(for episode: Episode, limit: Int) async throws -> [DanmakuComment]
    func manifest(for episode: Episode, limit: Int) async throws -> [DanmakuComment]
    func danmakuWindows(for episode: Episode) async throws -> [DanmakuWindow]
    func danmakuSegment(for episode: Episode, window: DanmakuWindow) async throws -> [DanmakuComment]
}
