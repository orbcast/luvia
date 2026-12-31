import Foundation
import LuviaCacheProxy
import LuviaCore
import LuviaMedia
import LuviaPlayer
import SwiftUI

enum AppTab: String, CaseIterable, Identifiable, Hashable, Sendable {
    case discover
    case library
    case following
    case search
    case settings

    var id: String { rawValue }

    /// The four primary tabs shown in the iPhone bottom tab bar.
    static let primaryTabs: [AppTab] = [.discover, .library, .following, .search]

    var titleKey: String {
        switch self {
        case .discover: return "tab.discover"
        case .library: return "tab.library"
        case .following: return "tab.following"
        case .search: return "tab.search"
        case .settings: return "tab.settings"
        }
    }

    var iconName: String {
        switch self {
        case .discover: return "flame"
        case .library: return "layout-grid"
        case .following: return "bookmark"
        case .search: return "search"
        case .settings: return "settings"
        }
    }
}

struct SearchHistoryEntry: Identifiable, Hashable, Sendable {
    let keyword: String
    var posterURL: String
    var count: Int

    var id: String { keyword }
}

@MainActor
@Observable
final class AppState {
    let preferences: AppPreferences
    let secretStore: KeychainSecretStore
    let artworkCache: ArtworkCache
    let videoCache: VideoCacheProxy
    let playerSettings: PlayerSettingsStore
    let playbackAnswerCache: PlaybackAnswerCache
    let danmakuSource: BilibiliDanmakuSource
    let libraryStore: LibraryStore
    let watchLogStore: WatchLogStore

    var selectedTab: AppTab = .discover
    var isSettingsSheetPresented = false

    private(set) var ruleSet: RuleSet?
    private(set) var rulesDirectory: URL?
    private(set) var rulesDiagnostics: [RuleDiagnostic] = []
    private(set) var declaredEnvKeys: [String] = []
    private(set) var keyRevision: Int = 0

    var librarySnapshot = LibrarySnapshot()
    var searchHistory: [SearchHistoryEntry] = []
    var activeRoomTone: RoomTone = .default
    var searchNavigationFocusToken: Int = 0

    init() {
        let prefs = AppPreferences()
        let saltHex = Bundle.main.infoDictionary?["LuviaSeedSalt"] as? String ?? ""
        let bundledSecrets = BundledSeed.load(from: Bundle.main.resourceURL, saltHex: saltHex)
        let secrets = KeychainSecretStore(bundledSecrets: bundledSecrets)
        self.preferences = prefs
        self.secretStore = secrets

        let fm = FileManager.default
        let supportDir = fm.urls(for: .applicationSupportDirectory, in: .userDomainMask).first?
            .appendingPathComponent("Luvia", isDirectory: true)
        let cachesDir = fm.urls(for: .cachesDirectory, in: .userDomainMask).first?
            .appendingPathComponent("Luvia", isDirectory: true)
        let docsDir = fm.urls(for: .documentDirectory, in: .userDomainMask).first

        if let supportDir {
            try? fm.createDirectory(at: supportDir, withIntermediateDirectories: true)
        }
        if let cachesDir {
            try? fm.createDirectory(at: cachesDir, withIntermediateDirectories: true)
        }

        let artworkDir = cachesDir?.appendingPathComponent("artwork", isDirectory: true)
        self.artworkCache = ArtworkCache(directory: artworkDir)

        let videoDir = (cachesDir ?? FileManager.default.temporaryDirectory)
            .appendingPathComponent("video", isDirectory: true)
        self.videoCache = VideoCacheProxy(directory: videoDir)

        let playerURL = supportDir?.appendingPathComponent("player.json")
        self.playerSettings = PlayerSettingsStore(fileURL: playerURL)
        self.playbackAnswerCache = PlaybackAnswerCache()
        self.danmakuSource = BilibiliDanmakuSource()

        let libraryURL = supportDir?.appendingPathComponent("library.json")
        self.libraryStore = (try? LibraryStore(fileURL: libraryURL)) ?? (try! LibraryStore(fileURL: nil))

        let watchLogURL = supportDir?.appendingPathComponent("watchlog.json")
        self.watchLogStore = WatchLogStore(fileURL: watchLogURL)

        let docsRules = docsDir?.appendingPathComponent("rules", isDirectory: true)
        let supportRules = supportDir?.appendingPathComponent("rules", isDirectory: true)
        let bundledRules = Bundle.main.resourceURL?.appendingPathComponent("luvia-rules", isDirectory: true)

        let resolvedDir = RuleLoader.defaultDirectory(
            documentsDir: docsRules,
            userDataDir: supportRules,
            bundledDir: bundledRules
        )
        self.rulesDirectory = resolvedDir
        reloadRules(sessionsDirectory: supportDir?.appendingPathComponent("sessions", isDirectory: true))
    }

    var activeSource: RuleSource? {
        guard let ruleSet else { return nil }
        if !preferences.selectedSourceID.isEmpty,
           let matched = ruleSet.source(id: preferences.selectedSourceID)
        {
            return matched
        }
        return ruleSet.defaultSource ?? ruleSet.sources.first
    }

    var sources: [RuleSource] {
        ruleSet?.sources ?? []
    }

    func tr(_ key: String) -> String {
        L10n.string(key, language: preferences.language)
    }

    func tr(_ key: String, _ arguments: CVarArg...) -> String {
        let format = L10n.string(key, language: preferences.language)
        return String(format: format, locale: preferences.language.locale, arguments: arguments)
    }

    func reloadRules(sessionsDirectory: URL? = nil) {
        guard let directory = rulesDirectory else {
            ruleSet = nil
            rulesDiagnostics = []
            declaredEnvKeys = []
            return
        }
        declaredEnvKeys = RuleLoader.environmentVariableNames(in: directory)
        let sessions = sessionsDirectory ?? FileManager.default.urls(
            for: .applicationSupportDirectory,
            in: .userDomainMask
        ).first?.appendingPathComponent("Luvia/sessions", isDirectory: true)
        let options = RuleEngineOptions(
            environment: secretStore,
            sessionsDirectory: sessions
        )
        do {
            let loaded = try RuleLoader.load(directory: directory, options: options)
            ruleSet = loaded
            rulesDiagnostics = loaded.diagnostics
            if preferences.selectedSourceID.isEmpty || loaded.source(id: preferences.selectedSourceID) == nil {
                preferences.selectedSourceID = loaded.defaultSource?.id ?? loaded.sources.first?.id ?? ""
            }
        } catch {
            ruleSet = nil
            rulesDiagnostics = [RuleDiagnostic(path: directory.path, message: String(describing: error))]
        }
    }

    func selectSource(id: String) {
        guard preferences.selectedSourceID != id else { return }
        preferences.selectedSourceID = id
        activeRoomTone = .default
    }

    func saveSecret(_ value: String, for key: String) {
        secretStore.set(value, for: key)
        keyRevision += 1
        reloadRules()
    }

    func hasSecret(for key: String) -> Bool {
        _ = keyRevision
        return secretStore.hasValue(for: key)
    }

    func refreshLibrary() async {
        librarySnapshot = await libraryStore.snapshot()
    }

    func isFollowing(_ ref: MediaRef) -> Bool {
        librarySnapshot.follows.contains { $0.media == ref }
    }

    func toggleFollow(card: MediaCard) async {
        if isFollowing(card.ref) {
            try? await libraryStore.unfollow(card.ref)
        } else {
            let entry = FollowEntry(
                media: card.ref,
                title: card.title,
                posterURL: card.posterURL,
                updatedAt: Date()
            )
            try? await libraryStore.follow(entry)
        }
        await refreshLibrary()
    }

    func recordSearchHistory(keyword: String, posterURL: String, count: Int) {
        let trimmed = keyword.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        searchHistory.removeAll { $0.keyword.caseInsensitiveCompare(trimmed) == .orderedSame }
        searchHistory.insert(
            SearchHistoryEntry(keyword: trimmed, posterURL: posterURL, count: count),
            at: 0
        )
        if searchHistory.count > 8 {
            searchHistory = Array(searchHistory.prefix(8))
        }
    }

    func clearSearchHistory() {
        searchHistory.removeAll()
    }

    func browseLibraryFromSearch() {
        selectedTab = .library
    }

    func errorHint(for error: Error) -> String? {
        guard let sourceError = error as? SourceError else {
            return nil
        }
        if sourceError.kind == .missingCredential {
            return tr("error.accessKeyNeeded")
        }
        if sourceError.kind == .unauthorized && declaredEnvKeys.contains(where: { !hasSecret(for: $0) }) {
            return tr("error.accessKeyNeeded")
        }
        return nil
    }
}
