import SwiftUI

/// Spring and timing tokens matching root `DESIGN.md` and desktop `motion.go`.
public enum LuviaMotion {
    public struct SpringConfig: Sendable, Hashable {
        public let stiffness: Double
        public let damping: Double
        public let mass: Double

        public init(stiffness: Double, damping: Double, mass: Double) {
            self.stiffness = stiffness
            self.damping = damping
            self.mass = mass
        }

        public var animation: Animation {
            .interpolatingSpring(mass: mass, stiffness: stiffness, damping: damping)
        }
    }

    public static let waterConfig = SpringConfig(stiffness: 420, damping: 32, mass: 0.9)
    public static let slideConfig = SpringConfig(stiffness: 260, damping: 30, mass: 1.0)
    public static let driftConfig = SpringConfig(stiffness: 60, damping: 20, mass: 1.0)

    public static let water: Animation = waterConfig.animation
    public static let slide: Animation = slideConfig.animation
    public static let drift: Animation = driftConfig.animation

    public static let standardCurve = Animation.timingCurve(0.4, 0, 0.2, 1)
    public static let easeWaterCurve = Animation.timingCurve(0.22, 1, 0.36, 1)
    public static let easeOutCurve = Animation.timingCurve(0, 0, 0.58, 1)

    // Shared durations in seconds.
    public static let quick: TimeInterval = 0.15
    public static let tone: TimeInterval = 0.20
    public static let word: TimeInterval = 0.30
    public static let screenIn: TimeInterval = 0.28
    public static let tabSwap: TimeInterval = 0.18
    public static let panelSwap: TimeInterval = 0.16
    public static let barsOut: TimeInterval = 0.50
    public static let detailIn: TimeInterval = 0.30
    public static let roomChange: TimeInterval = 0.90
    public static let slideFade: TimeInterval = 0.90
    public static let breathTime: TimeInterval = 5.50
    public static let ghostAfter: TimeInterval = 0.12
    public static let ghostIn: TimeInterval = 0.30
    public static let tideTime: TimeInterval = 2.20
    public static let slowFrameRate: Double = 30.0

    public static func fade(duration: TimeInterval = tone) -> Animation {
        .timingCurve(0.4, 0, 0.2, 1, duration: duration)
    }

    public static func roomTransition() -> Animation {
        .timingCurve(0.22, 1, 0.36, 1, duration: roomChange)
    }

    /// Cubic Bezier evaluation matching `Breath` `(0.42, 0, 0.58, 1)` for `DropShape`.
    public static func breathEase(_ t: Double) -> Double {
        let clamped = min(max(t, 0), 1)
        return clamped * clamped * (3 - 2 * clamped)
    }
}
