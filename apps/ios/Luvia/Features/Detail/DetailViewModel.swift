import Foundation
import LuviaCore
import SwiftUI

enum DetailTab: Int, CaseIterable, Identifiable, Hashable, Sendable {
    case overview
    case cast
    case crew

    var id: Int { rawValue }
}

struct PendingPlayback: Identifiable, Sendable {
    let id = UUID()
    let title: String
    let episodeTitle: String
    let sourceName: String
    let lineLabel: String
    let resumeSeconds: TimeInterval
}

@MainActor
@Observable
final class DetailViewModel {
    static let anyKindValue = -1

    let card: MediaCard
    let appState: AppState

    private(set) var activeSource: RuleSource?
    private(set) var ref: MediaRef
    private(set) var isLoading = false
    private(set) var errorMessage: String?
    private(set) var errorHint: String?
    private(set) var detail: MediaDetail
    private(set) var episodes: [Episode] = []
    private(set) var items: [EpisodeItem] = []
    private(set) var watched: [String: WatchEntry] = [:]
    private(set) var progress: WatchProgress?

    var selectedIndex: Int = -1
    private(set) var isProbingLines = false
    private(set) var lines: [PlaybackLine] = []
    var selectedLineID: String = ""

    var selectedTab: DetailTab = .overview
    var isOverviewExpanded = false
    var isFlipped = false
    var segmentIndex = 0
    var selectedKindRaw: Int = DetailViewModel.anyKindValue
    var selectedEditionID: Int = 0
    var pendingPlayback: PendingPlayback?

    private var loadTask: Task<Void, Never>?
    private var probeTask: Task<Void, Never>?
    private var hasStarted = false

    init(card: MediaCard, appState: AppState) {
        self.card = card
        self.appState = appState
        self.ref = card.ref
        self.activeSource = Self.resolveSource(id: card.ref.source, in: appState)
        self.detail = EpisodePresentation.detail(from: card)
    }

    func startIfNeeded() {
        guard !hasStarted else { return }
        hasStarted = true
        load()
    }

    func cancel() {
        loadTask?.cancel()
        loadTask = nil
        probeTask?.cancel()
        probeTask = nil
    }

    func retry() {
        load()
    }

    func selectSource(id: String) {
        guard let next = appState.sources.first(where: { $0.id == id }),
              next.id != activeSource?.id
        else {
            return
        }
        activeSource = next
        ref = MediaRef(source: next.id, id: ref.id)
        load()
    }

    func refreshLocalState() async {
        let currentRef = ref
        let seen = await appState.watchLogStore.seen(for: currentRef)
        let savedProgress = await appState.libraryStore.progress(for: currentRef)
        guard ref == currentRef else { return }
        watched = seen
        progress = savedProgress
    }

    func load() {
        cancel()
        let currentRef = ref
        let source = activeSource
        isLoading = source != nil
        errorMessage = nil
        errorHint = nil
        detail = EpisodePresentation.detail(from: card)
        applyEpisodes([])

        guard let source else {
            errorMessage = appState.tr("discover.noSource")
            errorHint = appState.tr("discover.noSourceHint")
            return
        }

        loadTask = Task { [weak self] in
            guard let self else { return }
            await self.refreshLocalState()
            guard !Task.isCancelled else { return }
            do {
                let foundDetail = try await source.detail(for: currentRef)
                guard !Task.isCancelled else { return }
                let foundEpisodes = try await source.episodes(for: currentRef)
                guard !Task.isCancelled else { return }
                await self.refreshLocalState()
                guard !Task.isCancelled else { return }
                self.detail = foundDetail
                self.applyEpisodes(foundEpisodes)
                self.isLoading = false
                self.probeLines(source: source)
            } catch {
                guard !Task.isCancelled else { return }
                self.errorMessage = String(describing: error)
                self.errorHint = self.appState.errorHint(for: error)
                self.isLoading = false
            }
        }
    }

    var isNumbered: Bool {
        EpisodePresentation.isNumbered(kind: detail.kind, items: items)
    }

    var isFollowed: Bool {
        appState.isFollowing(ref)
    }

    var canPlay: Bool {
        !isLoading && selectedIndex >= 0 && selectedIndex < episodes.count
    }

    var episodeCount: Int {
        episodes.isEmpty ? detail.episodeCount : episodes.count
    }

    var selectedEpisode: Episode? {
        guard selectedIndex >= 0 && selectedIndex < episodes.count else { return nil }
        return episodes[selectedIndex]
    }

    var hasMatchingProgress: Bool {
        guard let progress, let episode = selectedEpisode else { return false }
        let sameEpisode = (!episode.id.isEmpty && episode.id == progress.episode.id)
            || (episode.number != 0 && episode.number == progress.episode.number)
        return sameEpisode && progress.positionSeconds > 0
    }

    var resumeClock: String {
        guard hasMatchingProgress, let progress else { return "" }
        return EpisodePresentation.formatClock(progress.positionSeconds)
    }

    var segments: [EpisodeSegment] {
        EpisodeParser.segments(maxEP: EpisodeParser.maxEP(EpisodeParser.numbered(items)))
    }

    var numberedRun: [EpisodeItem] {
        EpisodePresentation.run(items: items, segmentIndex: segmentIndex, flipped: isFlipped)
    }

    var specials: [EpisodeItem] {
        EpisodePresentation.specials(in: items)
    }

    var availableKinds: [EpisodeCutKind] {
        EpisodePresentation.availableKinds(in: items)
    }

    var editionShelf: EpisodeShelf {
        let selectedKind = selectedKindRaw == Self.anyKindValue ? nil : EpisodeCutKind(rawValue: selectedKindRaw)
        let filtered = EpisodePresentation.filter(items: items, kind: selectedKind)
        return EpisodeShelf.shelve(
            items: filtered,
            chosenID: selectedEditionID,
            currentIndex: selectedIndex,
            flipped: isFlipped
        )
    }

    var castMembers: [CastMember] {
        EpisodePresentation.members(credited: detail.cast, names: detail.actors)
    }

    var crewMembers: [CastMember] {
        EpisodePresentation.members(credited: detail.crew, names: detail.directors)
    }

    func itemState(_ item: EpisodeItem) -> EpisodePickerState {
        EpisodePresentation.state(
            of: item,
            selectedIndex: selectedIndex,
            watched: watched,
            progress: progress
        )
    }

    func itemDuration(_ item: EpisodeItem) -> TimeInterval {
        EpisodePresentation.duration(of: item, watched: watched)
    }

    func isExplicitlyFinished(_ item: EpisodeItem) -> Bool {
        watched[item.key]?.finished == true
    }

    func toggleFollow() async {
        let followCard = MediaCard(
            ref: ref,
            title: detail.title.isEmpty ? card.title : detail.title,
            kind: detail.kind ?? card.kind,
            year: detail.year > 0 ? detail.year : card.year,
            area: detail.area.isEmpty ? card.area : detail.area,
            tags: detail.tags.isEmpty ? card.tags : detail.tags,
            remarks: detail.remarks.isEmpty ? card.remarks : detail.remarks,
            overview: detail.overview.isEmpty ? card.overview : detail.overview,
            posterURL: detail.posterURL.isEmpty ? card.posterURL : detail.posterURL,
            backdropURL: detail.backdropURL.isEmpty ? card.backdropURL : detail.backdropURL
        )
        await appState.toggleFollow(card: followCard)
    }

    func toggleWatched(_ item: EpisodeItem) async {
        let nextFinished = !isExplicitlyFinished(item)
        let currentRef = ref
        let duration = itemDuration(item)
        _ = try? await appState.watchLogStore.setFinished(
            nextFinished,
            ref: currentRef,
            key: item.key,
            durationSeconds: duration
        )
        let updated = await appState.watchLogStore.seen(for: currentRef)
        guard ref == currentRef else { return }
        watched = updated
    }

    func selectEpisode(index: Int) {
        guard index >= 0 && index < episodes.count else { return }
        selectedIndex = index
        selectedEditionID = 0
        let episode = episodes[index]
        let lineLabel = lines.first(where: { $0.id == selectedLineID })?.label ?? selectedLineID
        let resumeSeconds: TimeInterval
        if let progress,
           progress.episode.id == episode.id || (episode.number != 0 && episode.number == progress.episode.number)
        {
            resumeSeconds = progress.positionSeconds
        } else {
            resumeSeconds = 0
        }
        pendingPlayback = PendingPlayback(
            title: detail.title.isEmpty ? card.title : detail.title,
            episodeTitle: episode.title.isEmpty ? "\(episode.number)" : episode.title,
            sourceName: activeSource?.name ?? ref.source,
            lineLabel: lineLabel,
            resumeSeconds: resumeSeconds
        )
    }

    func playSelected() {
        selectEpisode(index: selectedIndex)
    }

    func toggleSortOrder() {
        isFlipped.toggle()
    }

    private func applyEpisodes(_ list: [Episode]) {
        episodes = list
        items = EpisodeParser.parse(list)
        let resume = EpisodePresentation.resumeIndex(in: list, progress: progress)
        selectedIndex = resume
        if resume >= 0 && resume < items.count {
            segmentIndex = EpisodeParser.segmentOf(ep: items[resume].ep)
        } else {
            segmentIndex = 0
        }
        selectedKindRaw = Self.anyKindValue
        selectedEditionID = 0
        lines = []
        selectedLineID = ""
        isProbingLines = false
    }

    private func probeLines(source: RuleSource) {
        guard let episode = selectedEpisode else { return }
        isProbingLines = true
        probeTask?.cancel()
        probeTask = Task { [weak self] in
            guard let self else { return }
            do {
                let playback = try await source.resolve(episode: episode, lineID: "")
                guard !Task.isCancelled else { return }
                self.isProbingLines = false
                guard !playback.lines.isEmpty else { return }
                self.lines = playback.lines
                if !playback.line.id.isEmpty {
                    self.selectedLineID = playback.line.id
                } else if let defaultLine = playback.lines.first(where: { $0.isDefault }) ?? playback.lines.first {
                    self.selectedLineID = defaultLine.id
                }
            } catch {
                guard !Task.isCancelled else { return }
                self.isProbingLines = false
            }
        }
    }

    private static func resolveSource(id: String, in appState: AppState) -> RuleSource? {
        if let matched = appState.sources.first(where: { $0.id == id }) {
            return matched
        }
        return appState.activeSource
    }
}
