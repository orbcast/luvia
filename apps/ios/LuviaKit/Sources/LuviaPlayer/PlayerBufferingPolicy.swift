import Foundation

/// Buffering phase shared by initial startup and seek recovery.
public enum PlayerBufferingStage: Sendable, Equatable {
    /// Waiting for the first frame after load or seek. Prioritizes time-to-first-frame.
    case startup
    /// Playing steadily with sufficient buffer. Prioritizes stall avoidance and adaptive bitrate.
    case steady
}

/// Two-stage buffering policy for `AVPlayerItem`.
///
/// Requesting a large forward buffer or uncapped initial bitrate delays the first frame
/// on load and after every seek. Using tighter startup limits gets frames on screen sooner,
/// then returning `0` hands control back to `AVPlayer`'s own adaptive algorithm once playback stabilizes.
public struct PlayerBufferingPolicy: Sendable, Equatable {
    public var startupForwardBufferSeconds: TimeInterval
    public var steadyForwardBufferSeconds: TimeInterval
    public var startupPeakBitRate: Double
    public var steadyPeakBitRate: Double

    public init(
        startupForwardBufferSeconds: TimeInterval = 5.0,
        steadyForwardBufferSeconds: TimeInterval = 0.0,
        startupPeakBitRate: Double = 4_000_000,
        steadyPeakBitRate: Double = 0.0
    ) {
        self.startupForwardBufferSeconds = max(0, startupForwardBufferSeconds)
        self.steadyForwardBufferSeconds = max(0, steadyForwardBufferSeconds)
        self.startupPeakBitRate = max(0, startupPeakBitRate)
        self.steadyPeakBitRate = max(0, steadyPeakBitRate)
    }

    public static let `default` = PlayerBufferingPolicy()

    public func forwardBufferSeconds(at stage: PlayerBufferingStage) -> TimeInterval {
        switch stage {
        case .startup: startupForwardBufferSeconds
        case .steady: steadyForwardBufferSeconds
        }
    }

    public func peakBitRate(at stage: PlayerBufferingStage) -> Double {
        switch stage {
        case .startup: startupPeakBitRate
        case .steady: steadyPeakBitRate
        }
    }
}

/// Transitions from `.startup` to `.steady` once playback is running and likely to keep up.
/// Only explicit load/seek restarts move back to `.startup`.
public struct PlayerBufferingStageMachine: Sendable, Equatable {
    public private(set) var stage: PlayerBufferingStage = .startup

    public init() {}

    @discardableResult
    public mutating func restart() -> Bool {
        guard stage != .startup else { return false }
        stage = .startup
        return true
    }

    @discardableResult
    public mutating func update(isPlaying: Bool, isLikelyToKeepUp: Bool) -> Bool {
        guard stage == .startup, isPlaying, isLikelyToKeepUp else { return false }
        stage = .steady
        return true
    }
}

/// Smooths downstream transfer speed (bytes/sec) from `AVPlayerItemAccessLogEvent` samples.
/// Complements `VideoCacheProxy` transfer metrics when playing directly or waiting on stalled buffers.
public struct DownloadSpeedSampler: Sendable, Equatable {
    public static let defaultStaleSeconds: TimeInterval = 4.0
    public static let defaultAlpha: Double = 0.35

    private let staleSeconds: TimeInterval
    private let alpha: Double
    private var lastBytes: Int64?
    private var lastSampleAt: TimeInterval?
    private var smoothedBytesPerSecond: Double?

    public init(staleSeconds: TimeInterval = defaultStaleSeconds, alpha: Double = defaultAlpha) {
        self.staleSeconds = max(0.5, staleSeconds)
        self.alpha = min(max(alpha, 0.05), 1.0)
    }

    public mutating func reset() {
        lastBytes = nil
        lastSampleAt = nil
        smoothedBytesPerSecond = nil
    }

    public mutating func update(bytesTransferred: Int64, observedBitrate: Double, at now: TimeInterval) -> Double? {
        var instant: Double?
        if let prevBytes = lastBytes,
           let prevAt = lastSampleAt,
           bytesTransferred >= prevBytes
        {
            let elapsed = now - prevAt
            let delta = bytesTransferred - prevBytes
            if elapsed > 0.05 && delta > 0 {
                instant = Double(delta) / elapsed
            }
        }
        if instant == nil, observedBitrate > 0, observedBitrate.isFinite {
            instant = observedBitrate / 8.0
        }

        if bytesTransferred >= 0 {
            lastBytes = bytesTransferred
            lastSampleAt = now
        }

        guard let sample = instant, sample.isFinite, sample > 0 else {
            return currentSpeed(at: now)
        }

        if let prev = smoothedBytesPerSecond {
            smoothedBytesPerSecond = prev * (1.0 - alpha) + sample * alpha
        } else {
            smoothedBytesPerSecond = sample
        }
        return smoothedBytesPerSecond
    }

    public func currentSpeed(at now: TimeInterval) -> Double? {
        guard let lastAt = lastSampleAt, now - lastAt <= staleSeconds else {
            return nil
        }
        return smoothedBytesPerSecond
    }
}
