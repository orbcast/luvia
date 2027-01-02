import Foundation
import LuviaCacheProxy
import LuviaCore
import LuviaPlayer
import SwiftUI

enum PlayerPopoverKind: Sendable, Hashable {
    case none
    case danmaku
    case videoSettings
}

struct PlayerLaunchRequest: Identifiable, Sendable {
    let id = UUID()
    let ref: MediaRef
    let title: String
    let posterURL: String
    let overview: String
    let kind: MediaKind?
    let year: Int
    let source: RuleSource?
    let episodes: [Episode]
    let initialIndex: Int
    let initialLineID: String
    let resumeSeconds: TimeInterval
}

@MainActor
@Observable
final class PlayerViewModel {
    static let controlsHideDelay: TimeInterval = 2.6
    static let nextPrefetchDelay: TimeInterval = 5.0
    static let progressSaveInterval: TimeInterval = 10.0

    let request: PlayerLaunchRequest
    let appState: AppState
    let controller = PlayerController()

    private(set) var items: [EpisodeItem] = []
    private(set) var currentIndex: Int
    private(set) var lines: [PlaybackLine] = []
    var selectedLineID: String = ""
    private(set) var isResolving = false
    private(set) var errorMessage: String?
    private(set) var transferText: String = ""
    private(set) var danmakuComments: [DanmakuComment] = []
    private(set) var danmakuReason: DanmakuReason = .empty
    private(set) var watched: [String: WatchEntry] = [:]

    var danmakuSettings = DanmakuSettings()
    var prefs = PlayerPrefs()
    var panelChoice = PanelChoice()
    var isPaneOpen = false
    var activePopover: PlayerPopoverKind = .none
    var areControlsVisible = true
    var isScrubbing = false
    var scrubSeconds: TimeInterval = 0
    var feedbackLabel: String?
    var isOverviewExpanded = false
    var filterQuery = ""
    var filterKindRaw: Int = -1
    var selectedEditionID = 0
    var segmentIndex = 0

    private var lineSelector = PlaybackLineSelector()
    private var resolveGeneration: UInt64 = 0
    private var resolveTask: Task<Void, Never>?
    private var danmakuTask: Task<Void, Never>?
    private var hideControlsTask: Task<Void, Never>?
    private var prefetchTask: Task<Void, Never>?
    private var monitorTask: Task<Void, Never>?
    private var feedbackTask: Task<Void, Never>?
    private var lastSavedAt: Date = .distantPast
    private var hasStarted = false

    init(request: PlayerLaunchRequest, appState: AppState) {
        self.request = request
        self.appState = appState
        self.currentIndex = min(max(request.initialIndex, 0), max(request.episodes.count - 1, 0))
        self.selectedLineID = request.initialLineID
        self.items = EpisodeParser.parse(request.episodes)
        if currentIndex >= 0 && currentIndex < items.count {
            self.segmentIndex = EpisodeParser.segmentOf(ep: items[currentIndex].ep)
        }
        controller.onStallTimeout = { [weak self] reason in
            Task { @MainActor in
                self?.handleStreamFailure(reason: reason)
            }
        }
        controller.onPlaybackEnded = { [weak self] in
            Task { @MainActor in
                await self?.handleEpisodeFinished()
            }
        }
    }

    var currentEpisode: Episode? {
        guard currentIndex >= 0 && currentIndex < request.episodes.count else { return nil }
        return request.episodes[currentIndex]
    }

    var currentItem: EpisodeItem? {
        guard currentIndex >= 0 && currentIndex < items.count else { return nil }
        return items[currentIndex]
    }

    var hasPrevious: Bool { currentIndex > 0 }
    var hasNext: Bool { currentIndex + 1 < request.episodes.count }

    var episodeDisplayTitle: String {
        guard let ep = currentEpisode else { return "" }
        if !ep.title.isEmpty { return ep.title }
        return appState.tr("detail.episodeNumber", ep.number)
    }

    var displayTime: TimeInterval {
        if isScrubbing { return scrubSeconds }
        return controller.aimTime ?? controller.currentTime
    }

    var shouldAutoHideControls: Bool {
        controller.isPlaying
            && !isScrubbing
            && !isPaneOpen
            && activePopover == .none
            && errorMessage == nil
            && controller.stage != .preparing
            && controller.stage != .failed
    }

    var effectivePanelView: PanelViewMode {
        if panelChoice.view != .auto {
            return panelChoice.view
        }
        if EpisodePresentation.isNumbered(kind: request.kind, items: items) {
            return .grid
        }
        let maxEP = EpisodeParser.maxEP(EpisodeParser.numbered(items))
        let hasMultiVersion = items.contains { $0.part != .none || $0.kind != .main }
        if maxEP > 0 && hasMultiVersion {
            return .grouped
        }
        if items.allSatisfy({ $0.ep == 0 }) {
            return .list
        }
        return .grouped
    }

    var danmakuReasonMessage: String {
        switch danmakuReason {
        case .ready: return ""
        case .noMatch: return appState.tr("player.danmakuNoMatch")
        case .noEpisode: return appState.tr("player.danmakuNoEpisode")
        case .empty: return appState.tr("player.danmakuEmpty")
        case .failed: return appState.tr("player.danmakuFailed")
        }
    }

    func start() async {
        guard !hasStarted else { return }
        hasStarted = true

        let state = await appState.playerSettings.current()
        danmakuSettings = state.danmaku
        prefs = state.prefs
        panelChoice = await appState.playerSettings.panelChoice(for: request.ref)
        watched = await appState.watchLogStore.seen(for: request.ref)

        controller.volume = prefs.volume
        controller.isMuted = prefs.muted
        controller.sharpenEnabled = prefs.sharpen

        await appState.videoCache.restartIfNeeded()
        startMonitorLoop()
        openEpisode(at: currentIndex, lineID: selectedLineID, resumeSeconds: request.resumeSeconds)
    }

    func shutdown() {
        resolveTask?.cancel()
        danmakuTask?.cancel()
        hideControlsTask?.cancel()
        prefetchTask?.cancel()
        monitorTask?.cancel()
        feedbackTask?.cancel()

        let snapshotIndex = currentIndex
        let snapshotPos = controller.currentTime
        let snapshotDur = controller.duration
        endBoost()
        controller.teardown()

        Task {
            await persistProgress(index: snapshotIndex, position: snapshotPos, duration: snapshotDur, forceFinished: false)
        }
    }

    func selectEpisode(index: Int) {
        guard index >= 0 && index < request.episodes.count else { return }
        let oldIndex = currentIndex
        let oldPos = controller.currentTime
        let oldDur = controller.duration
        Task {
            await persistProgress(index: oldIndex, position: oldPos, duration: oldDur, forceFinished: false)
        }
        lineSelector.reset()
        selectedEditionID = 0
        openEpisode(at: index, lineID: selectedLineID, resumeSeconds: 0)
    }

    func playPrevious() {
        guard hasPrevious else { return }
        selectEpisode(index: currentIndex - 1)
    }

    func playNext() {
        guard hasNext else { return }
        selectEpisode(index: currentIndex + 1)
    }

    func selectLine(id: String) {
        guard id != selectedLineID else { return }
        let resume = controller.currentTime
        selectedLineID = id
        openEpisode(at: currentIndex, lineID: id, resumeSeconds: resume)
    }

    func retry() {
        lineSelector.reset()
        openEpisode(at: currentIndex, lineID: selectedLineID, resumeSeconds: controller.currentTime)
    }

    func toggleControls() {
        areControlsVisible.toggle()
        if areControlsVisible {
            scheduleControlsAutoHide()
        } else {
            hideControlsTask?.cancel()
            activePopover = .none
        }
    }

    func revealControls() {
        areControlsVisible = true
        scheduleControlsAutoHide()
    }

    func scheduleControlsAutoHide() {
        hideControlsTask?.cancel()
        guard shouldAutoHideControls else { return }
        hideControlsTask = Task { [weak self] in
            try? await Task.sleep(nanoseconds: UInt64(Self.controlsHideDelay * 1_000_000_000))
            guard !Task.isCancelled, let self, self.shouldAutoHideControls else { return }
            self.areControlsVisible = false
        }
    }

    func togglePane() {
        activePopover = .none
        isPaneOpen.toggle()
        if isPaneOpen {
            areControlsVisible = true
            hideControlsTask?.cancel()
        } else {
            scheduleControlsAutoHide()
        }
    }

    func togglePopover(_ target: PlayerPopoverKind) {
        if activePopover == target {
            activePopover = .none
            scheduleControlsAutoHide()
        } else {
            isPaneOpen = false
            areControlsVisible = true
            activePopover = target
            hideControlsTask?.cancel()
        }
    }

    func setDanmakuEnabled(_ enabled: Bool) {
        prefs.danmakuEnabled = enabled
        Task { await appState.playerSettings.updatePrefs(prefs) }
    }

    func updateDanmakuSettings(_ next: DanmakuSettings) {
        danmakuSettings = next.clamped()
        Task { await appState.playerSettings.updateDanmaku(danmakuSettings) }
    }

    func setSharpenEnabled(_ enabled: Bool) {
        prefs.sharpen = enabled
        controller.sharpenEnabled = enabled
        Task { await appState.playerSettings.updatePrefs(prefs) }
    }

    func setVolume(_ value: Double) {
        let clamped = min(max(value, 0), 1)
        prefs.volume = clamped
        controller.volume = clamped
        if clamped > 0 && prefs.muted {
            prefs.muted = false
            controller.isMuted = false
        }
        Task { await appState.playerSettings.updatePrefs(prefs) }
    }

    func toggleMute() {
        prefs.muted.toggle()
        controller.isMuted = prefs.muted
        Task { await appState.playerSettings.updatePrefs(prefs) }
    }

    func setPanelView(_ mode: PanelViewMode) {
        panelChoice.view = mode
        Task { await appState.playerSettings.setPanelChoice(panelChoice, for: request.ref) }
    }

    func togglePanelSort() {
        panelChoice.sort = panelChoice.sort == .byDate ? .byKind : .byDate
        Task { await appState.playerSettings.setPanelChoice(panelChoice, for: request.ref) }
    }

    func setRate(_ newRate: Double) {
        controller.rate = newRate
        showFeedback(String(format: "%.2gx", newRate))
        scheduleControlsAutoHide()
    }

    func skip(by seconds: TimeInterval) {
        controller.skip(by: seconds)
        let label = seconds > 0 ? "+\(Int(seconds))s" : "\(Int(seconds))s"
        showFeedback(label)
        scheduleControlsAutoHide()
    }

    func beginBoost() {
        guard controller.isPlaying,
              !isPaneOpen,
              activePopover == .none,
              errorMessage == nil,
              !controller.isBoosting
        else { return }
        controller.isBoosting = true
        feedbackTask?.cancel()
        feedbackTask = nil
        feedbackLabel = "2x"
    }

    func endBoost() {
        guard controller.isBoosting || (feedbackLabel == "2x" && feedbackTask == nil) else { return }
        controller.isBoosting = false
        if feedbackLabel == "2x" && feedbackTask == nil {
            feedbackLabel = nil
        }
    }

    func showFeedback(_ text: String) {
        feedbackLabel = text
        feedbackTask?.cancel()
        feedbackTask = Task { [weak self] in
            try? await Task.sleep(nanoseconds: 1_100_000_000)
            guard !Task.isCancelled, let self else { return }
            self.feedbackLabel = nil
        }
    }

    // MARK: - Resolution & Playback

    private func openEpisode(at index: Int, lineID: String, resumeSeconds: TimeInterval) {
        guard index >= 0 && index < request.episodes.count else {
            errorMessage = appState.tr("player.noEpisode")
            return
        }
        resolveGeneration &+= 1
        let gen = resolveGeneration
        resolveTask?.cancel()
        danmakuTask?.cancel()
        prefetchTask?.cancel()

        currentIndex = index
        segmentIndex = EpisodeParser.segmentOf(ep: items[index].ep)
        errorMessage = nil
        isResolving = true
        transferText = ""
        danmakuComments = []
        controller.stop()

        guard let source = request.source else {
            isResolving = false
            errorMessage = appState.tr("discover.noSource")
            return
        }

        let episode = request.episodes[index]
        loadDanmaku(source: source, episode: episode, gen: gen)

        resolveTask = Task { [weak self] in
            guard let self else { return }
            do {
                let info = try await self.appState.playbackAnswerCache.resolve(
                    source: source,
                    episode: episode,
                    lineID: lineID
                )
                guard !Task.isCancelled, self.resolveGeneration == gen else { return }
                self.lines = info.lines
                self.selectedLineID = info.line.id

                guard !info.url.isEmpty else {
                    self.isResolving = false
                    self.handleStreamFailure(reason: self.appState.tr("player.noPlayableLine"))
                    return
                }

                if let probeURL = URL(string: info.url) {
                    let probe = await StreamSniffer.probe(url: probeURL, headers: info.headers)
                    guard !Task.isCancelled, self.resolveGeneration == gen else { return }
                    if case let .rejected(kind, statusCode) = probe {
                        self.isResolving = false
                        let detail: String
                        if let statusCode, statusCode >= 400 {
                            detail = "HTTP \(statusCode)"
                        } else {
                            detail = kind.rawValue
                        }
                        self.handleStreamFailure(reason: detail)
                        return
                    }
                }

                await self.appState.videoCache.restartIfNeeded()
                let proxied = self.appState.videoCache.proxyURL(for: info.url, headers: info.headers)
                guard let mediaURL = URL(string: proxied) else {
                    self.handleStreamFailure(reason: self.appState.tr("player.noPlayableLine"))
                    return
                }
                self.isResolving = false
                self.controller.load(
                    url: mediaURL,
                    title: self.request.title,
                    subtitle: self.episodeDisplayTitle,
                    resumeSeconds: resumeSeconds,
                    autoplay: true
                )
                self.scheduleNextEpisodePrefetch(gen: gen)
            } catch {
                guard !Task.isCancelled, self.resolveGeneration == gen else { return }
                self.isResolving = false
                if self.lineSelector.hasAlternative(in: self.lines, currentID: lineID) {
                    self.handleStreamFailure(reason: String(describing: error))
                } else {
                    self.errorMessage = self.appState.errorHint(for: error) ?? String(describing: error)
                }
            }
        }
    }

    private func handleStreamFailure(reason: String?) {
        guard let episode = currentEpisode else { return }
        let failedLine = selectedLineID
        lineSelector.markFailed(failedLine)
        Task { await appState.playbackAnswerCache.forget(episode: episode) }

        if let next = lineSelector.nextLine(from: lines, excluding: failedLine) {
            showFeedback(appState.tr("player.switchingLine", next.label.isEmpty ? next.id : next.label))
            openEpisode(at: currentIndex, lineID: next.id, resumeSeconds: controller.currentTime)
        } else {
            controller.stop()
            errorMessage = reason ?? appState.tr("player.playbackFailed")
            areControlsVisible = true
            hideControlsTask?.cancel()
        }
    }

    private func loadDanmaku(source: RuleSource, episode: Episode, gen: UInt64) {
        let external = appState.danmakuSource
        let title = request.title
        danmakuTask = Task { [weak self] in
            let result = await DanmakuLoader.load(
                source: source,
                external: external,
                title: title,
                episode: episode
            )
            guard !Task.isCancelled, let self, self.resolveGeneration == gen else { return }
            self.danmakuComments = result.items
            self.danmakuReason = result.reason
        }
    }

    private func scheduleNextEpisodePrefetch(gen: UInt64) {
        prefetchTask?.cancel()
        guard hasNext, let source = request.source else { return }
        let nextEpisode = request.episodes[currentIndex + 1]
        let preferredLine = selectedLineID

        prefetchTask = Task { [weak self] in
            try? await Task.sleep(nanoseconds: UInt64(Self.nextPrefetchDelay * 1_000_000_000))
            guard !Task.isCancelled, let self, self.resolveGeneration == gen else { return }
            guard self.controller.hasRenderedFrame && self.controller.isPlaying else { return }
            if let nextInfo = try? await self.appState.playbackAnswerCache.resolve(
                source: source,
                episode: nextEpisode,
                lineID: preferredLine
            ), !Task.isCancelled, self.resolveGeneration == gen {
                self.appState.videoCache.prefetch(url: nextInfo.url, headers: nextInfo.headers)
            }
        }
    }

    private func handleEpisodeFinished() async {
        await persistProgress(
            index: currentIndex,
            position: controller.duration,
            duration: controller.duration,
            forceFinished: true
        )
        if hasNext {
            selectEpisode(index: currentIndex + 1)
        } else {
            areControlsVisible = true
        }
    }

    private func startMonitorLoop() {
        monitorTask?.cancel()
        monitorTask = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 500_000_000)
                guard !Task.isCancelled, let self else { break }

                if self.controller.stage == .preparing || self.controller.stage == .buffering || self.isResolving {
                    if let transfer = await self.appState.videoCache.currentTransfer(), transfer.bytesPerSecond > 0 {
                        self.transferText = Self.formatSpeed(transfer.bytesPerSecond)
                    } else if let observed = self.controller.observedDownloadBytesPerSecond, observed > 0 {
                        self.transferText = Self.formatSpeed(observed)
                    } else {
                        self.transferText = ""
                    }
                } else {
                    self.transferText = ""
                }

                if self.controller.isPlaying && Date().timeIntervalSince(self.lastSavedAt) >= Self.progressSaveInterval {
                    await self.persistProgress(
                        index: self.currentIndex,
                        position: self.controller.currentTime,
                        duration: self.controller.duration,
                        forceFinished: false
                    )
                }
            }
        }
    }

    private func persistProgress(index: Int, position: TimeInterval, duration: TimeInterval, forceFinished: Bool) async {
        guard index >= 0 && index < request.episodes.count else { return }
        let episode = request.episodes[index]
        let clampedPos = max(0, position)
        let validDuration = max(0, duration)
        guard clampedPos > 1 || forceFinished else { return }
        lastSavedAt = Date()

        let progress = WatchProgress(
            media: request.ref,
            title: request.title,
            posterURL: request.posterURL,
            episode: episode,
            positionSeconds: clampedPos,
            durationSeconds: validDuration,
            updatedAt: Date()
        )
        try? await appState.libraryStore.recordProgress(progress)

        let finished = forceFinished || (validDuration > 0 && clampedPos / validDuration >= 0.9)
        if index < items.count {
            let key = items[index].key
            _ = try? await appState.watchLogStore.record(
                ref: request.ref,
                key: key,
                durationSeconds: validDuration > 0 ? validDuration : episode.durationSeconds,
                finished: finished,
                at: Date()
            )
            watched = await appState.watchLogStore.seen(for: request.ref)
        }
        await appState.refreshLibrary()
    }

    private static func formatSpeed(_ bytesPerSecond: Double) -> String {
        if bytesPerSecond >= 1_048_576 {
            return String(format: "%.1f MB/s", bytesPerSecond / 1_048_576)
        }
        return String(format: "%.0f KB/s", bytesPerSecond / 1024)
    }
}
