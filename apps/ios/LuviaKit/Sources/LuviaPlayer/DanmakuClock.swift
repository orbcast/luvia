import CoreGraphics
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
/// `comments` is expected to be sorted ascending by `atSeconds` (guaranteed by `DanmakuLoader`).
public enum DanmakuLayoutEngine {
    public static let pinnedDuration: TimeInterval = 4.5
    public static let referenceWidth: CGFloat = 844

    public static func kind(of mode: Int) -> DanmakuKind {
        switch mode {
        case 4: return .bottom
        case 5: return .top
        default: return .scroll
        }
    }

    /// Computes the aspect-fit display rect matching `AVPlayerLayer.videoGravity = .resizeAspect`,
    /// clamped inside safe-area bounds so notched/portrait screens never draw danmaku in black
    /// letterbox bars or behind system UI.
    public static func fittedVideoRect(
        containerSize: CGSize,
        naturalSize: CGSize,
        safeTop: CGFloat = 0,
        safeBottom: CGFloat = 0,
        safeLeading: CGFloat = 0,
        safeTrailing: CGFloat = 0
    ) -> CGRect {
        guard containerSize.width > 0, containerSize.height > 0 else { return .zero }

        let safeMinX = min(max(0, safeLeading), containerSize.width)
        let safeMaxX = max(safeMinX, containerSize.width - max(0, safeTrailing))
        let safeMinY = min(max(0, safeTop), containerSize.height)
        let safeMaxY = max(safeMinY, containerSize.height - max(0, safeBottom))
        let safeRect = CGRect(
            x: safeMinX,
            y: safeMinY,
            width: max(0, safeMaxX - safeMinX),
            height: max(0, safeMaxY - safeMinY)
        )

        guard naturalSize.width > 0, naturalSize.height > 0 else {
            return safeRect
        }

        let containerAspect = containerSize.width / containerSize.height
        let videoAspect = naturalSize.width / naturalSize.height
        let fitted: CGRect
        if videoAspect > containerAspect {
            let width = containerSize.width
            let height = width / videoAspect
            fitted = CGRect(x: 0, y: (containerSize.height - height) * 0.5, width: width, height: height)
        } else {
            let height = containerSize.height
            let width = height * videoAspect
            fitted = CGRect(x: (containerSize.width - width) * 0.5, y: 0, width: width, height: height)
        }

        let clamped = fitted.intersection(safeRect)
        return clamped.isNull || clamped.width < 1 || clamped.height < 1 ? safeRect : clamped
    }

    /// Scales crossing duration down on narrow portrait screens so scrolling speed stays readable.
    public static func effectiveCrossingSeconds(base: TimeInterval, containerWidth: CGFloat) -> TimeInterval {
        guard containerWidth > 0 else { return base }
        let scale = min(max(Double(containerWidth / referenceWidth), 0.55), 1.2)
        return base * scale
    }

    /// Caps requested lane count to what physically fits inside the band height without vertical overlap.
    public static func effectiveLaneCount(requested: Int, bandHeightPixels: CGFloat, fontSize: Double) -> Int {
        let clampedRequested = max(1, requested)
        guard bandHeightPixels > 0, fontSize > 0 else { return clampedRequested }
        let lineHeight = CGFloat(fontSize * 1.28)
        let maxFitting = max(1, Int(floor(bandHeightPixels / lineHeight)))
        return min(clampedRequested, maxFitting)
    }

    public static func estimatedTextWidth(_ text: String, fontSize: Double) -> CGFloat {
        var width: Double = 0
        for scalar in text.unicodeScalars {
            width += scalar.value >= 0x2E80 ? fontSize : fontSize * 0.56
        }
        return CGFloat(width)
    }

    private static func lowerBound(comments: [DanmakuComment], target: TimeInterval) -> Int {
        var low = 0
        var high = comments.count
        while low < high {
            let mid = low + (high - low) / 2
            if comments[mid].atSeconds < target {
                low = mid + 1
            } else {
                high = mid
            }
        }
        return low
    }

    public static func layout(
        comments: [DanmakuComment],
        at playhead: TimeInterval,
        settings rawSettings: DanmakuSettings,
        containerSize: CGSize = .zero,
        maxVisible: Int = 80
    ) -> [PlacedDanmaku] {
        guard !comments.isEmpty else { return [] }
        let settings = rawSettings.clamped()
        let crossing = effectiveCrossingSeconds(base: settings.crossingSeconds, containerWidth: containerSize.width)
        let maxWindow = max(crossing, pinnedDuration)
        let band = settings.area.verticalBand
        let bandHeight = max(0.1, band.end - band.start)
        let bandHeightPixels = containerSize.height > 0 ? containerSize.height * CGFloat(bandHeight) : 0
        let lanes = effectiveLaneCount(
            requested: settings.lanes,
            bandHeightPixels: bandHeightPixels,
            fontSize: settings.size
        )
        let laneStep = bandHeight / Double(lanes)

        // Collect active comments (comment time is entry time, per ADR 0026).
        let earliest = playhead - maxWindow
        let startIndex = lowerBound(comments: comments, target: earliest)
        var placed: [PlacedDanmaku] = []
        placed.reserveCapacity(min(maxVisible, 32))

        // Simple deterministic lane assignment keeping non-overlapping start slots.
        var scrollLaneUsedUntil = Array(repeating: -Double.infinity, count: lanes)
        var topLaneUsedUntil = Array(repeating: -Double.infinity, count: lanes)
        var bottomLaneUsedUntil = Array(repeating: -Double.infinity, count: lanes)

        for index in startIndex..<comments.count {
            let comment = comments[index]
            if comment.atSeconds > playhead { break }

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
                let cooldown: TimeInterval
                if containerSize.width > 0 {
                    let estWidth = estimatedTextWidth(comment.text, fontSize: settings.size)
                    let gap = CGFloat(max(settings.size * 1.6, 28))
                    let fraction = min(max(Double((estWidth + gap) / max(containerSize.width + estWidth, 1)), 0.16), 0.85)
                    cooldown = crossing * fraction
                } else {
                    cooldown = crossing * 0.22
                }
                let startWindow = comment.atSeconds + cooldown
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
