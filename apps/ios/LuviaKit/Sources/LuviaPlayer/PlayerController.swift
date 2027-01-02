import AVFoundation
import CoreImage
import Foundation
import Observation

#if os(iOS)
import MediaPlayer
#endif

public enum PlaybackStage: Sendable, Hashable {
    case idle
    case preparing
    case playing
    case paused
    case buffering
    case finished
    case failed
}

/// Native `AVPlayer` controller enforcing ADR 0011 (system decoding boundary),
/// ADR 0013 (frame & stall timeout detection for line fallback), ADR 0026 (`aim` seeking),
/// and optional `CIFilter` sharpening only when enabled.
@MainActor
@Observable
public final class PlayerController {
    public static let supportedRates: [Double] = [0.5, 0.75, 1.0, 1.25, 1.5, 2.0]
    public static let frameTimeoutSeconds: TimeInterval = 7.0
    public static let stallTimeoutSeconds: TimeInterval = 10.0
    public static let resumeSeekToleranceSeconds: TimeInterval = 1.0
    public static let skipSeekToleranceSeconds: TimeInterval = 1.0
    public static let preciseSeekToleranceSeconds: TimeInterval = 0.02

    public let player = AVPlayer()
    public let bufferingPolicy: PlayerBufferingPolicy

    public private(set) var stage: PlaybackStage = .idle
    public private(set) var isReady = false
    public private(set) var hasRenderedFrame = false
    public private(set) var isPlaying = false
    public private(set) var currentTime: TimeInterval = 0
    public private(set) var duration: TimeInterval = 0
    public private(set) var naturalSize: CGSize = .zero
    public private(set) var errorMessage: String?
    public private(set) var waitStartedAt: Date?
    public private(set) var aimTime: TimeInterval?
    public private(set) var observedDownloadBytesPerSecond: Double?

    public var rate: Double = 1.0 {
        didSet {
            let clamped = min(max(rate, 0.5), 3.0)
            if clamped != rate {
                rate = clamped
                return
            }
            if isPlaying && !isBoosting {
                player.rate = Float(rate)
            }
            updateNowPlaying()
        }
    }

    public var isBoosting = false {
        didSet {
            guard isBoosting != oldValue else { return }
            if isPlaying {
                player.rate = Float(isBoosting ? 2.0 : rate)
            }
        }
    }

    public var volume: Double = 0.7 {
        didSet {
            let clamped = min(max(volume, 0), 1)
            if clamped != volume {
                volume = clamped
                return
            }
            player.volume = Float(volume)
        }
    }

    public var isMuted: Bool = false {
        didSet {
            player.isMuted = isMuted
        }
    }

    public var sharpenEnabled: Bool = false {
        didSet {
            guard sharpenEnabled != oldValue else { return }
            applySharpenComposition()
        }
    }

    public var effectiveRate: Double {
        isBoosting ? 2.0 : rate
    }

    public var onPlaybackEnded: (() -> Void)?
    public var onStallTimeout: ((String?) -> Void)?

    private var currentItem: AVPlayerItem?
    private var currentTitle: String = ""
    private var currentSubtitle: String = ""
    private var timeObserverToken: Any?
    private var statusObservation: NSKeyValueObservation?
    private var timeControlObservation: NSKeyValueObservation?
    private var sizeObservation: NSKeyValueObservation?
    private var bufferEmptyObservation: NSKeyValueObservation?
    private var likelyToKeepUpObservation: NSKeyValueObservation?
    private var endObserver: NSObjectProtocol?
    private var failObserver: NSObjectProtocol?
    private var stallTimer: Task<Void, Never>?
    private var lastAdvancedPosition: TimeInterval = -1
    private var lastAdvancedAt: Date = .distantPast
    private var pendingResumeSeconds: TimeInterval = 0
    private var hasAppliedInitialSeek = false
    private var didConfigureRemoteCommands = false
    private var currentCompositionGeneration: Int = 0
    private var seekGeneration: UInt64 = 0
    private var bufferingStage = PlayerBufferingStageMachine()
    private var speedSampler = DownloadSpeedSampler()

    public init(bufferingPolicy: PlayerBufferingPolicy = .default) {
        self.bufferingPolicy = bufferingPolicy
        player.automaticallyWaitsToMinimizeStalling = true
        player.volume = Float(volume)
        player.isMuted = isMuted
        installTimeObserver()
        #if os(iOS)
        configureAudioSession()
        configureRemoteCommands()
        #endif
    }

    deinit {
        // Observers are explicitly torn down in `stop()` called before dismissal.
    }

    public func load(
        url: URL,
        title: String,
        subtitle: String,
        resumeSeconds: TimeInterval = 0,
        autoplay: Bool = true
    ) {
        stop()
        currentTitle = title
        currentSubtitle = subtitle
        stage = .preparing
        waitStartedAt = Date()
        errorMessage = nil
        pendingResumeSeconds = max(0, resumeSeconds)
        hasAppliedInitialSeek = false
        lastAdvancedPosition = -1
        lastAdvancedAt = Date()

        let asset = AVURLAsset(url: url)
        let item = AVPlayerItem(asset: asset)
        bufferingStage.restart()
        applyBufferingStage(to: item)
        currentItem = item

        observeItem(item)
        player.replaceCurrentItem(with: item)

        // Dispatch initial resume seek before readyToPlay so AVPlayer starts fetching
        // near the target segment instead of pulling 0s segments first.
        if pendingResumeSeconds > 0.5 {
            hasAppliedInitialSeek = true
            let itemID = ObjectIdentifier(item)
            let target = CMTime(seconds: pendingResumeSeconds, preferredTimescale: 600)
            let tol = CMTime(seconds: Self.resumeSeekToleranceSeconds, preferredTimescale: 600)
            seekGeneration &+= 1
            let gen = seekGeneration
            aimTime = pendingResumeSeconds
            currentTime = pendingResumeSeconds
            item.seek(to: target, toleranceBefore: tol, toleranceAfter: tol) { [weak self] finished in
                Task { @MainActor in
                    guard let self,
                          let active = self.currentItem,
                          ObjectIdentifier(active) == itemID,
                          self.seekGeneration == gen
                    else { return }
                    if finished {
                        self.aimTime = nil
                        self.lastAdvancedAt = Date()
                    } else {
                        self.hasAppliedInitialSeek = false
                    }
                }
            }
        }

        if sharpenEnabled {
            applySharpenComposition()
        }
        if autoplay {
            isPlaying = true
            player.playImmediately(atRate: Float(effectiveRate))
        }
        startStallMonitor()
        updateNowPlaying()
    }

    public func stop() {
        stallTimer?.cancel()
        stallTimer = nil
        if let statusObservation { statusObservation.invalidate() }
        statusObservation = nil
        if let timeControlObservation { timeControlObservation.invalidate() }
        timeControlObservation = nil
        if let sizeObservation { sizeObservation.invalidate() }
        sizeObservation = nil
        if let bufferEmptyObservation { bufferEmptyObservation.invalidate() }
        bufferEmptyObservation = nil
        if let likelyToKeepUpObservation { likelyToKeepUpObservation.invalidate() }
        likelyToKeepUpObservation = nil
        if let endObserver {
            NotificationCenter.default.removeObserver(endObserver)
            self.endObserver = nil
        }
        if let failObserver {
            NotificationCenter.default.removeObserver(failObserver)
            self.failObserver = nil
        }
        player.pause()
        player.replaceCurrentItem(with: nil)
        currentItem = nil
        currentCompositionGeneration += 1
        seekGeneration &+= 1
        bufferingStage.restart()
        speedSampler.reset()
        observedDownloadBytesPerSecond = nil
        isPlaying = false
        isBoosting = false
        isReady = false
        hasRenderedFrame = false
        currentTime = 0
        duration = 0
        naturalSize = .zero
        aimTime = nil
        waitStartedAt = nil
        stage = .idle
    }

    public func play() {
        guard currentItem != nil else { return }
        if stage == .finished {
            seek(to: 0)
        }
        isPlaying = true
        player.rate = Float(effectiveRate)
        if hasRenderedFrame {
            stage = .playing
        }
        lastAdvancedAt = Date()
        updateNowPlaying()
    }

    public func pause() {
        isPlaying = false
        isBoosting = false
        player.pause()
        if stage != .idle && stage != .failed {
            stage = .paused
        }
        waitStartedAt = nil
        updateNowPlaying()
    }

    public func togglePlayPause() {
        if isPlaying {
            pause()
        } else {
            play()
        }
    }

    public func seek(to seconds: TimeInterval, tolerance: TimeInterval = preciseSeekToleranceSeconds) {
        guard let item = currentItem else { return }
        let clamped = duration > 0 ? min(max(seconds, 0), duration) : max(seconds, 0)
        seekGeneration &+= 1
        let gen = seekGeneration
        aimTime = clamped
        currentTime = clamped
        if bufferingStage.restart() {
            applyBufferingStage(to: item)
        }
        let targetCM = CMTime(seconds: clamped, preferredTimescale: 600)
        let tolCM = CMTime(seconds: max(0, tolerance), preferredTimescale: 600)
        item.seek(to: targetCM, toleranceBefore: tolCM, toleranceAfter: tolCM) { [weak self] finished in
            Task { @MainActor in
                guard let self, self.seekGeneration == gen else { return }
                if finished {
                    self.aimTime = nil
                    self.lastAdvancedAt = Date()
                    self.updateNowPlaying()
                }
            }
        }
    }

    public func skip(by deltaSeconds: TimeInterval) {
        let base = aimTime ?? currentTime
        seek(to: base + deltaSeconds, tolerance: Self.skipSeekToleranceSeconds)
    }

    private func applyBufferingStage(to item: AVPlayerItem) {
        let stage = bufferingStage.stage
        item.preferredForwardBufferDuration = bufferingPolicy.forwardBufferSeconds(at: stage)
        item.preferredPeakBitRate = bufferingPolicy.peakBitRate(at: stage)
    }

    private func updateBufferingStageIfNeeded() {
        guard let item = currentItem else { return }
        let running = player.timeControlStatus == .playing
        if bufferingStage.update(isPlaying: running, isLikelyToKeepUp: item.isPlaybackLikelyToKeepUp) {
            applyBufferingStage(to: item)
        }
    }

    private func refreshDownloadSpeed() {
        let now = ProcessInfo.processInfo.systemUptime
        if let event = currentItem?.accessLog()?.events.last,
           event.numberOfBytesTransferred >= 0 || event.observedBitrate > 0
        {
            observedDownloadBytesPerSecond = speedSampler.update(
                bytesTransferred: max(0, event.numberOfBytesTransferred),
                observedBitrate: event.observedBitrate,
                at: now
            )
        } else {
            observedDownloadBytesPerSecond = speedSampler.currentSpeed(at: now)
        }
    }

    public func teardown() {
        stop()
        if let token = timeObserverToken {
            player.removeTimeObserver(token)
            timeObserverToken = nil
        }
    }

    // MARK: - Observers

    private func installTimeObserver() {
        let interval = CMTime(seconds: 1.0 / 30.0, preferredTimescale: 600)
        timeObserverToken = player.addPeriodicTimeObserver(forInterval: interval, queue: .main) { [weak self] time in
            MainActor.assumeIsolated {
                self?.handleTimeTick(time)
            }
        }
    }

    private func handleTimeTick(_ cmTime: CMTime) {
        guard currentItem != nil else { return }
        let seconds = cmTime.seconds
        guard seconds.isFinite && seconds >= 0 else { return }

        if let aim = aimTime {
            if abs(seconds - aim) < 0.25 {
                aimTime = nil
            }
        } else {
            currentTime = seconds
        }

        if let dur = currentItem?.duration.seconds, dur.isFinite && dur > 0 {
            duration = dur
        }

        if seconds > lastAdvancedPosition + 0.01 || (lastAdvancedPosition < 0 && seconds > 0) {
            lastAdvancedPosition = seconds
            lastAdvancedAt = Date()
            if !hasRenderedFrame {
                hasRenderedFrame = true
                waitStartedAt = nil
            }
            if isPlaying && stage == .buffering {
                stage = .playing
                waitStartedAt = nil
            }
        }
    }

    private func observeItem(_ item: AVPlayerItem) {
        let itemID = ObjectIdentifier(item)
        statusObservation = item.observe(\.status, options: [.initial, .new]) { [weak self] observed, _ in
            let status = observed.status
            let errText = observed.error?.localizedDescription
            let dur = observed.duration.seconds
            Task { @MainActor in
                guard let self, let active = self.currentItem, ObjectIdentifier(active) == itemID else { return }
                switch status {
                case .readyToPlay:
                    self.isReady = true
                    if dur.isFinite && dur > 0 {
                        self.duration = dur
                    }
                    if !self.hasAppliedInitialSeek && self.pendingResumeSeconds > 0.5 {
                        self.hasAppliedInitialSeek = true
                        let target = (dur.isFinite && dur > 0)
                            ? min(self.pendingResumeSeconds, max(0, dur - 2))
                            : self.pendingResumeSeconds
                        self.seek(to: target, tolerance: Self.resumeSeekToleranceSeconds)
                    }
                    if self.isPlaying {
                        self.stage = .playing
                        self.player.rate = Float(self.effectiveRate)
                    } else {
                        self.stage = .paused
                    }
                    self.updateNowPlaying()
                case .failed:
                    self.errorMessage = errText
                    self.stage = .failed
                    self.stallTimer?.cancel()
                    self.onStallTimeout?(errText)
                default:
                    break
                }
            }
        }

        sizeObservation = item.observe(\.presentationSize, options: [.initial, .new]) { [weak self] observed, _ in
            let size = observed.presentationSize
            Task { @MainActor in
                guard let self,
                      let active = self.currentItem,
                      ObjectIdentifier(active) == itemID,
                      size.width > 0 && size.height > 0
                else { return }
                self.naturalSize = size
                if !self.hasRenderedFrame {
                    self.hasRenderedFrame = true
                    self.waitStartedAt = nil
                }
            }
        }

        timeControlObservation = player.observe(\.timeControlStatus, options: [.new]) { [weak self] avPlayer, _ in
            let tcStatus = avPlayer.timeControlStatus
            Task { @MainActor in
                guard let self, self.currentItem != nil else { return }
                switch tcStatus {
                case .playing:
                    if self.isPlaying {
                        self.stage = .playing
                        self.waitStartedAt = nil
                    }
                    self.updateBufferingStageIfNeeded()
                case .waitingToPlayAtSpecifiedRate:
                    if self.isPlaying {
                        if self.hasRenderedFrame {
                            self.stage = .buffering
                        } else {
                            self.stage = .preparing
                        }
                        if self.waitStartedAt == nil {
                            self.waitStartedAt = Date()
                        }
                    }
                case .paused:
                    if self.stage != .failed && self.stage != .finished && self.stage != .idle {
                        self.stage = .paused
                    }
                @unknown default:
                    break
                }
            }
        }

        bufferEmptyObservation = item.observe(\.isPlaybackBufferEmpty, options: [.new]) { [weak self] _, _ in
            Task { @MainActor in
                guard let self, let active = self.currentItem, ObjectIdentifier(active) == itemID else { return }
                self.updateBufferingStageIfNeeded()
            }
        }

        likelyToKeepUpObservation = item.observe(\.isPlaybackLikelyToKeepUp, options: [.initial, .new]) { [weak self] _, _ in
            Task { @MainActor in
                guard let self, let active = self.currentItem, ObjectIdentifier(active) == itemID else { return }
                self.updateBufferingStageIfNeeded()
            }
        }

        endObserver = NotificationCenter.default.addObserver(
            forName: .AVPlayerItemDidPlayToEndTime,
            object: item,
            queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self, let active = self.currentItem, ObjectIdentifier(active) == itemID else { return }
                self.isPlaying = false
                self.stage = .finished
                self.waitStartedAt = nil
                self.stallTimer?.cancel()
                self.onPlaybackEnded?()
            }
        }

        failObserver = NotificationCenter.default.addObserver(
            forName: .AVPlayerItemFailedToPlayToEndTime,
            object: item,
            queue: .main
        ) { [weak self] note in
            let errText = (note.userInfo?[AVPlayerItemFailedToPlayToEndTimeErrorKey] as? Error)?.localizedDescription
            MainActor.assumeIsolated {
                guard let self, let active = self.currentItem, ObjectIdentifier(active) == itemID else { return }
                self.errorMessage = errText
                self.stage = .failed
                self.stallTimer?.cancel()
                self.onStallTimeout?(errText)
            }
        }
    }

    private func startStallMonitor() {
        stallTimer?.cancel()
        stallTimer = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 500_000_000)
                guard !Task.isCancelled, let self else { break }
                self.refreshDownloadSpeed()
                guard self.isPlaying, self.stage != .finished, self.stage != .failed else { continue }
                let now = Date()
                if !self.hasRenderedFrame {
                    if let started = self.waitStartedAt, now.timeIntervalSince(started) > Self.frameTimeoutSeconds {
                        self.onStallTimeout?(nil)
                        break
                    }
                } else {
                    let reachedEnd = self.duration > 0 && self.currentTime >= self.duration - 0.5
                    if !reachedEnd && now.timeIntervalSince(self.lastAdvancedAt) > Self.stallTimeoutSeconds {
                        self.onStallTimeout?(nil)
                        break
                    }
                }
            }
        }
    }

    private func applySharpenComposition() {
        guard let item = currentItem else { return }
        guard sharpenEnabled else {
            item.videoComposition = nil
            return
        }
        guard let assetURL = (item.asset as? AVURLAsset)?.url else { return }
        let gen = currentCompositionGeneration
        Task { [weak self] in
            guard let composition = await Self.buildSharpenComposition(url: assetURL) else { return }
            guard let self, self.currentCompositionGeneration == gen, self.sharpenEnabled else { return }
            self.currentItem?.videoComposition = composition
        }
    }

    private nonisolated static func buildSharpenComposition(url: URL) async -> AVMutableVideoComposition? {
        let localAsset = AVURLAsset(url: url)
        return try? await AVMutableVideoComposition.videoComposition(
            with: localAsset,
            applyingCIFiltersWithHandler: { request in
                let source = request.sourceImage.clampedToExtent()
                let filtered = source.applyingFilter(
                    "CISharpenLuminance",
                    parameters: [
                        kCIInputSharpnessKey: 0.45,
                        kCIInputRadiusKey: 1.6,
                    ]
                ).cropped(to: request.sourceImage.extent)
                request.finish(with: filtered, context: nil)
            }
        )
    }

    #if os(iOS)
    private func configureAudioSession() {
        let session = AVAudioSession.sharedInstance()
        try? session.setCategory(.playback, mode: .moviePlayback, options: [.allowAirPlay, .allowBluetoothA2DP])
        try? session.setActive(true)
    }

    private func configureRemoteCommands() {
        guard !didConfigureRemoteCommands else { return }
        didConfigureRemoteCommands = true
        let center = MPRemoteCommandCenter.shared()
        center.playCommand.addTarget { [weak self] _ in
            Task { @MainActor in self?.play() }
            return .success
        }
        center.pauseCommand.addTarget { [weak self] _ in
            Task { @MainActor in self?.pause() }
            return .success
        }
        center.togglePlayPauseCommand.addTarget { [weak self] _ in
            Task { @MainActor in self?.togglePlayPause() }
            return .success
        }
        center.skipForwardCommand.preferredIntervals = [10]
        center.skipForwardCommand.addTarget { [weak self] _ in
            Task { @MainActor in self?.skip(by: 10) }
            return .success
        }
        center.skipBackwardCommand.preferredIntervals = [10]
        center.skipBackwardCommand.addTarget { [weak self] _ in
            Task { @MainActor in self?.skip(by: -10) }
            return .success
        }
        center.changePlaybackPositionCommand.addTarget { [weak self] event in
            guard let posEvent = event as? MPChangePlaybackPositionCommandEvent else {
                return .commandFailed
            }
            Task { @MainActor in self?.seek(to: posEvent.positionTime) }
            return .success
        }
    }
    #endif

    private func updateNowPlaying() {
        #if os(iOS)
        var info: [String: Any] = [
            MPMediaItemPropertyTitle: currentTitle,
            MPMediaItemPropertyAlbumTitle: currentSubtitle,
            MPNowPlayingInfoPropertyElapsedPlaybackTime: currentTime,
            MPNowPlayingInfoPropertyPlaybackRate: isPlaying ? effectiveRate : 0.0,
        ]
        if duration > 0 {
            info[MPMediaItemPropertyPlaybackDuration] = duration
        }
        MPNowPlayingInfoCenter.default().nowPlayingInfo = info
        #endif
    }
}
