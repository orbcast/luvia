import SwiftUI

/// Ghost placeholder matching `DESIGN.md` and desktop `ghost/ghost.go`:
/// delays appearance by 0.12s, fades in over 0.30s, then breathes along a 2.2s diagonal tide.
public struct GhostShimmerModifier: ViewModifier {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var startedAt: Date = Date()
    @State private var diagonalOffset: Double = 0

    private static let ebb: Double = 0.4
    private static let tideSpan: Double = 1100.0

    public init() {}

    public func body(content: Content) -> some View {
        TimelineView(.animation(minimumInterval: 1.0 / LuviaMotion.slowFrameRate, paused: false)) { timeline in
            content.opacity(shimmerOpacity(at: timeline.date))
        }
        .onGeometryChange(for: Double.self) { proxy in
            let frame = proxy.frame(in: .global)
            return Double(frame.midX + frame.minY)
        } action: { newValue in
            diagonalOffset = newValue
        }
        .accessibilityHidden(true)
        .onAppear {
            startedAt = Date()
        }
    }

    private func shimmerOpacity(at date: Date) -> Double {
        let elapsed = max(0, date.timeIntervalSince(startedAt))
        let come = min(max((elapsed - LuviaMotion.ghostAfter) / LuviaMotion.ghostIn, 0), 1)
        if reduceMotion {
            return come * (1 + Self.ebb) / 2
        }
        let phase = elapsed / LuviaMotion.tideTime - diagonalOffset / Self.tideSpan
        let crest = 0.5 + 0.5 * cos(2 * .pi * phase)
        let wave = Self.ebb + (1 - Self.ebb) * crest
        return come * wave
    }
}

public extension View {
    func ghostShimmer() -> some View {
        modifier(GhostShimmerModifier())
    }
}

/// Rectangular or rounded ghost placeholder block.
public struct GhostBlock: View {
    private let cornerRadius: CGFloat

    public init(cornerRadius: CGFloat = LuviaMetrics.cardRadius) {
        self.cornerRadius = cornerRadius
    }

    public var body: some View {
        CircularRoundedRect(radius: cornerRadius)
            .fill(LuviaPalette.veilStrong)
            .ghostShimmer()
    }
}

/// Rounded text line placeholder sized relative to a line height.
public struct GhostWords: View {
    private let maxWidth: CGFloat
    private let lineHeight: CGFloat

    public init(maxWidth: CGFloat, lineHeight: CGFloat = 18) {
        self.maxWidth = maxWidth
        self.lineHeight = lineHeight
    }

    public var body: some View {
        CircularRoundedRect(radius: LuviaMetrics.textBarRadius)
            .fill(LuviaPalette.veilStrong)
            .frame(maxWidth: maxWidth, minHeight: lineHeight * 0.55, maxHeight: lineHeight * 0.55)
            .frame(height: lineHeight, alignment: .center)
            .ghostShimmer()
    }
}

/// 3:4 poster card placeholder matching the real poster wall geometry.
public struct GhostPosterCard: View {
    public init() {}

    public var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            GhostBlock(cornerRadius: LuviaMetrics.cardRadius)
                .aspectRatio(LuviaMetrics.posterAspectRatio, contentMode: .fit)
            GhostWords(maxWidth: 140, lineHeight: 18)
            GhostWords(maxWidth: 88, lineHeight: 14)
        }
        .accessibilityHidden(true)
    }
}
