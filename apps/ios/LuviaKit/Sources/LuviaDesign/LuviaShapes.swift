import SwiftUI

/// Circular / elliptical rounded rectangle drawn with cubic Bezier arcs instead
/// of SwiftUI's continuous squircle, matching `DESIGN.md` and desktop `shape/outline.go`.
public struct CircularRoundedRect: Shape {
    private static let arcFactor: CGFloat = 0.5522847498

    public var topLeft: CGFloat
    public var topRight: CGFloat
    public var bottomRight: CGFloat
    public var bottomLeft: CGFloat

    public init(radius: CGFloat) {
        self.topLeft = radius
        self.topRight = radius
        self.bottomRight = radius
        self.bottomLeft = radius
    }

    public init(topLeft: CGFloat, topRight: CGFloat, bottomRight: CGFloat, bottomLeft: CGFloat) {
        self.topLeft = topLeft
        self.topRight = topRight
        self.bottomRight = bottomRight
        self.bottomLeft = bottomLeft
    }

    public func path(in rect: CGRect) -> Path {
        var path = Path()
        guard rect.width > 0, rect.height > 0 else { return path }

        let kScale = min(
            1,
            rect.width / max(topLeft + topRight, 0.01),
            rect.height / max(topRight + bottomRight, 0.01),
            rect.width / max(bottomRight + bottomLeft, 0.01),
            rect.height / max(bottomLeft + topLeft, 0.01)
        )
        let r0 = topLeft * kScale
        let r1 = topRight * kScale
        let r2 = bottomRight * kScale
        let r3 = bottomLeft * kScale

        let x0 = rect.minX
        let y0 = rect.minY
        let x1 = rect.maxX
        let y1 = rect.maxY
        let k = 1 - Self.arcFactor

        path.move(to: CGPoint(x: x0 + r0, y: y0))
        path.addLine(to: CGPoint(x: x1 - r1, y: y0))
        path.addCurve(
            to: CGPoint(x: x1, y: y0 + r1),
            control1: CGPoint(x: x1 - r1 * k, y: y0),
            control2: CGPoint(x: x1, y: y0 + r1 * k)
        )
        path.addLine(to: CGPoint(x: x1, y: y1 - r2))
        path.addCurve(
            to: CGPoint(x: x1 - r2, y: y1),
            control1: CGPoint(x: x1, y: y1 - r2 * k),
            control2: CGPoint(x: x1 - r2 * k, y: y1)
        )
        path.addLine(to: CGPoint(x: x0 + r3, y: y1))
        path.addCurve(
            to: CGPoint(x: x0, y: y1 - r3),
            control1: CGPoint(x: x0 + r3 * k, y: y1),
            control2: CGPoint(x: x0, y: y1 - r3 * k)
        )
        path.addLine(to: CGPoint(x: x0, y: y0 + r0))
        path.addCurve(
            to: CGPoint(x: x0 + r0, y: y0),
            control1: CGPoint(x: x0, y: y0 + r0 * k),
            control2: CGPoint(x: x0 + r0 * k, y: y0)
        )
        path.closeSubpath()
        return path
    }
}

/// Luvia's asymmetric breathing pebble mark (`Drop`), mirroring desktop `shape/outline.go`.
public struct DropShape: Shape {
    private static let arcFactor: CGFloat = 0.5522847498
    private static let keyframes: [[CGFloat]] = [
        [0.57, 0.43, 0.48, 0.52, 0.50, 0.47, 0.53, 0.50],
        [0.47, 0.53, 0.55, 0.45, 0.54, 0.44, 0.56, 0.46],
        [0.52, 0.48, 0.42, 0.58, 0.45, 0.55, 0.47, 0.53],
    ]
    private static let stops: [Double] = [0, 0.33, 0.66, 1.0]

    public var phase: Double

    public var animatableData: Double {
        get { phase }
        set { phase = newValue }
    }

    public init(phase: Double = 0) {
        self.phase = phase
    }

    public static func radii(at share: Double) -> [CGFloat] {
        let wrapped = share - floor(share)
        for i in 0..<3 {
            let from = stops[i]
            let to = stops[i + 1]
            if wrapped < to {
                let t = CGFloat(LuviaMotion.breathEase((wrapped - from) / (to - from)))
                let a = keyframes[i]
                let b = keyframes[(i + 1) % 3]
                return zip(a, b).map { $0 + ($1 - $0) * t }
            }
        }
        return keyframes[0]
    }

    public func path(in rect: CGRect) -> Path {
        var path = Path()
        guard rect.width > 0, rect.height > 0 else { return path }
        let b = Self.radii(at: phase)
        let k = 1 - Self.arcFactor

        let x0 = rect.minX
        let y0 = rect.minY
        let x1 = rect.maxX
        let y1 = rect.maxY

        let rx0 = b[0] * rect.width
        let rx1 = b[1] * rect.width
        let rx2 = b[2] * rect.width
        let rx3 = b[3] * rect.width
        let ry0 = b[4] * rect.height
        let ry1 = b[5] * rect.height
        let ry2 = b[6] * rect.height
        let ry3 = b[7] * rect.height

        path.move(to: CGPoint(x: x0 + rx0, y: y0))
        path.addLine(to: CGPoint(x: x1 - rx1, y: y0))
        path.addCurve(
            to: CGPoint(x: x1, y: y0 + ry1),
            control1: CGPoint(x: x1 - rx1 * k, y: y0),
            control2: CGPoint(x: x1, y: y0 + ry1 * k)
        )
        path.addLine(to: CGPoint(x: x1, y: y1 - ry2))
        path.addCurve(
            to: CGPoint(x: x1 - rx2, y: y1),
            control1: CGPoint(x: x1, y: y1 - ry2 * k),
            control2: CGPoint(x: x1 - rx2 * k, y: y1)
        )
        path.addLine(to: CGPoint(x: x0 + rx3, y: y1))
        path.addCurve(
            to: CGPoint(x: x0, y: y1 - ry3),
            control1: CGPoint(x: x0 + rx3 * k, y: y1),
            control2: CGPoint(x: x0, y: y1 - ry3 * k)
        )
        path.addLine(to: CGPoint(x: x0, y: y0 + ry0))
        path.addCurve(
            to: CGPoint(x: x0 + rx0, y: y0),
            control1: CGPoint(x: x0, y: y0 + ry0 * k),
            control2: CGPoint(x: x0 + rx0 * k, y: y0)
        )
        path.closeSubpath()
        return path
    }
}

/// Slowly breathing `Drop` indicator that stops automatically when Reduce Motion is enabled.
public struct BreathingDrop: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    private let color: Color
    private let isActive: Bool

    public init(color: Color = LuviaPalette.accent, isActive: Bool = true) {
        self.color = color
        self.isActive = isActive
    }

    public var body: some View {
        if reduceMotion || !isActive {
            DropShape(phase: 0)
                .fill(color)
        } else {
            TimelineView(.animation(minimumInterval: 1.0 / LuviaMotion.slowFrameRate)) { context in
                let phase = context.date.timeIntervalSinceReferenceDate / LuviaMotion.breathTime
                DropShape(phase: phase)
                    .fill(color)
            }
        }
    }
}
