import Foundation
import LuviaCore

/// Interpolated danmaku playhead clock matching desktop `layerclock.go`
/// (ADR 0018, ADR 0026, ADR 0028). Walks smoothly between player position
/// reports, rides out transient stalls during playback-rate changes, and
/// catches up using a bounded slip rate so comments never jerk backward.
public struct DanmakuClock: Sendable, Hashable {
    public static let jumpThreshold: TimeInterval = 0.120
    public static let easeDuration: TimeInterval = 0.250
    public static let reportLead: TimeInterval = 0.100
    public static let seekThreshold: TimeInterval = 2.000
    public static let settleDuration: TimeInterval = 0.500
    public static let maxSlipRatio: Double = 0.25

    public private(set) var position: TimeInterval = 0
    public private(set) var sampledAt: TimeInterval = 0
    public private(set) var lastReport: TimeInterval = 0
    public private(set) var lastMovedAt: TimeInterval = 0
    public private(set) var settleUntil: TimeInterval = -.infinity
    public private(set) var rate: Double = 1.0
    public private(set) var isStarted = false

    public init() {}

    public static func jumpThreshold(for rate: Double) -> TimeInterval {
        rate <= 1.0 ? jumpThreshold : jumpThreshold * rate
    }

    public mutating func reset() {
        self = DanmakuClock()
    }

    public mutating func start(sample: TimeInterval, now: TimeInterval, rate: Double) {
        let effectiveRate = rate > 0 ? rate : 1.0
        self.position = max(0, sample)
        self.sampledAt = now
        self.lastReport = max(0, sample)
        self.lastMovedAt = now
        self.settleUntil = -.infinity
        self.rate = effectiveRate
        self.isStarted = true
    }

    public mutating func syncPaused(sample: TimeInterval, now: TimeInterval, rate: Double) {
        let effectiveRate = rate > 0 ? rate : 1.0
        let jump = max(Self.jumpThreshold(for: self.rate), Self.jumpThreshold(for: effectiveRate))
        if !isStarted || abs(sample - position) > jump {
            start(sample: sample, now: now, rate: effectiveRate)
        } else {
            sampledAt = now
            lastMovedAt = now
            self.rate = effectiveRate
        }
    }

    public mutating func read(sample rawSample: TimeInterval, now: TimeInterval, rate rawRate: Double) -> TimeInterval {
        let sample = max(0, rawSample)
        let newRate = rawRate > 0 ? rawRate : 1.0
        if !isStarted {
            start(sample: sample, now: now, rate: newRate)
            return position
        }

        let prevRate = rate
        let step = max(0, now - sampledAt)
        let moved = sample != lastReport
        if moved {
            lastReport = sample
            lastMovedAt = now
        }
        let stood = max(0, now - lastMovedAt)
        sampledAt = now

        var walkRate = newRate
        var leadRate = newRate
        if newRate != prevRate {
            walkRate = prevRate
            if !moved {
                leadRate = prevRate
            }
            if stood <= Self.reportLead {
                settleUntil = now + Self.settleDuration
            }
        }
        rate = newRate

        let settling = now < settleUntil
        let walked = position + step * walkRate

        // Freeze when the picture has genuinely stopped past lead (and outside settle window).
        if !settling && stood > Self.reportLead && sample <= walked {
            return position
        }

        let target = sample + min(stood, Self.reportLead) * leadRate
        let off = target - walked
        if abs(off) > Self.seekThreshold {
            start(sample: sample, now: now, rate: newRate)
            return position
        }
        if settling {
            position = walked
            return position
        }

        let easeShare = min(1.0, step / Self.easeDuration)
        let adjust = off * easeShare
        let maxSlip = step * newRate * Self.maxSlipRatio
        let clampedAdjust = min(max(adjust, -maxSlip), maxSlip)
        position = max(0, walked + clampedAdjust)
        return position
    }
}

public enum DanmakuKind: Sendable, Hashable {
    case scroll
    case top
    case bottom
}

public struct PlacedDanmaku: Sendable, Hashable, Identifiable {
    public let id: Int
    public let text: String
    public let color: UInt32
    public let kind: DanmakuKind
    public let lane: Int
    /// Normalized Y center within `[0, 1]`.
    public let normalizedY: Double
    /// For `.scroll`: progress `0` (right edge entering) to `1` (left edge exiting).
    /// For `.top`/`.bottom`: `0...1` life fraction.
    public let progress: Double

    public init(id: Int, text: String, color: UInt32, kind: DanmakuKind, lane: Int, normalizedY: Double, progress: Double) {
        self.id = id
        self.text = text
        self.color = color
        self.kind = kind
        self.lane = lane
        self.normalizedY = normalizedY
        self.progress = progress
    }
}

/// Deterministic lane layout engine positioning comments for a given playhead timestamp.
public enum DanmakuLayoutEngine {
    public static let pinnedDuration: TimeInterval = 4.5

    public static func kind(of mode: Int) -> DanmakuKind {
        switch mode {
        case 4: return .bottom
        case 5: return .top
        default: return .scroll
        }
    }

    public static func layout(
        comments: [DanmakuComment],
        at playhead: TimeInterval,
        settings rawSettings: DanmakuSettings,
        maxVisible: Int = 80
    ) -> [PlacedDanmaku] {
        guard !comments.isEmpty else { return [] }
        let settings = rawSettings.clamped()
        let crossing = settings.crossingSeconds
        let maxWindow = max(crossing, pinnedDuration)
        let lanes = max(1, settings.lanes)
        let band = settings.area.verticalBand
        let bandHeight = max(0.1, band.end - band.start)
        let laneStep = bandHeight / Double(lanes)

        // Collect active comments (comment time is entry time, per ADR 0026).
        let earliest = playhead - maxWindow
        var placed: [PlacedDanmaku] = []
        placed.reserveCapacity(min(maxVisible, 32))

        // Simple deterministic lane assignment keeping non-overlapping start slots.
        var scrollLaneUsedUntil = Array(repeating: -Double.infinity, count: lanes)
        var topLaneUsedUntil = Array(repeating: -Double.infinity, count: lanes)
        var bottomLaneUsedUntil = Array(repeating: -Double.infinity, count: lanes)

        for (index, comment) in comments.enumerated() {
            if comment.atSeconds > playhead { break }
            if comment.atSeconds < earliest { continue }

            let commentKind = kind(of: comment.mode)
            let span: TimeInterval
            switch commentKind {
            case .scroll:
                guard settings.scroll else { continue }
                span = crossing
            case .top:
                guard settings.top else { continue }
                span = pinnedDuration
            case .bottom:
                guard settings.bottom else { continue }
                span = pinnedDuration
            }
            let age = playhead - comment.atSeconds
            guard age >= 0, age <= span else { continue }
            let progress = age / span

            let lane: Int
            let normalizedY: Double
            switch commentKind {
            case .scroll:
                let startWindow = comment.atSeconds + crossing * 0.22
                let slot = scrollLaneUsedUntil.firstIndex { $0 <= comment.atSeconds } ?? (index % lanes)
                scrollLaneUsedUntil[slot] = startWindow
                lane = slot
                normalizedY = band.start + (Double(slot) + 0.5) * laneStep
            case .top:
                let slot = topLaneUsedUntil.firstIndex { $0 <= comment.atSeconds } ?? (index % lanes)
                topLaneUsedUntil[slot] = comment.atSeconds + pinnedDuration
                lane = slot
                normalizedY = band.start + (Double(slot) + 0.5) * laneStep
            case .bottom:
                let slot = bottomLaneUsedUntil.firstIndex { $0 <= comment.atSeconds } ?? (index % lanes)
                bottomLaneUsedUntil[slot] = comment.atSeconds + pinnedDuration
                lane = slot
                normalizedY = band.end - (Double(slot) + 0.5) * laneStep
            }

            placed.append(PlacedDanmaku(
                id: index,
                text: comment.text,
                color: comment.color,
                kind: commentKind,
                lane: lane,
                normalizedY: normalizedY,
                progress: progress
            ))
            if placed.count >= maxVisible {
                break
            }
        }
        return placed
    }
}
