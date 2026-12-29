import Foundation

/// Closed set explaining why an external danmaku lookup returned no items.
/// The lookup owns the finding; the player owns the localized copy.
public enum DanmakuReason: Sendable, Hashable {
    case ready
    case noMatch
    case noEpisode
    case empty
    case failed
}

public struct DanmakuResult: Sendable, Hashable {
    public var items: [DanmakuComment]
    public var reason: DanmakuReason

    public init(items: [DanmakuComment] = [], reason: DanmakuReason) {
        self.items = items
        self.reason = reason
    }
}

public protocol DanmakuSource: Sendable {
    func lookup(title: String, episode: Int) async -> (result: DanmakuResult, error: (any Error)?)
}

/// Three-tier danmaku loader enforcing ADR 0015 & ADR 0017:
/// 1. Source's own timeline (`manifest` + `segments`)
/// 2. External lookup (e.g. Bilibili title match)
/// 3. Source's rule `comments` fallback
public enum DanmakuLoader {
    public static func load(
        source: any SourceProvider,
        external: (any DanmakuSource)?,
        title: String,
        episode: Episode,
        limit: Int = 400
    ) async -> DanmakuResult {
        if source.supportsManifest {
            if let items = try? await source.manifest(for: episode, limit: limit), !items.isEmpty {
                return DanmakuResult(items: items.sorted { $0.atSeconds < $1.atSeconds }, reason: .ready)
            }
        }

        var externalReason: DanmakuReason = .empty
        if let external {
            let trimmedTitle = title.trimmingCharacters(in: .whitespacesAndNewlines)
            if !trimmedTitle.isEmpty {
                let lookup = await external.lookup(title: trimmedTitle, episode: episode.number)
                if lookup.result.reason == .ready, !lookup.result.items.isEmpty {
                    return DanmakuResult(
                        items: lookup.result.items.sorted { $0.atSeconds < $1.atSeconds },
                        reason: .ready
                    )
                }
                externalReason = lookup.result.reason
            } else {
                externalReason = .noMatch
            }
        }

        if source.supportsComments {
            if let items = try? await source.comments(for: episode, limit: limit), !items.isEmpty {
                return DanmakuResult(items: items.sorted { $0.atSeconds < $1.atSeconds }, reason: .ready)
            }
        }

        if external != nil {
            return DanmakuResult(items: [], reason: externalReason)
        }
        return DanmakuResult(items: [], reason: .empty)
    }
}
