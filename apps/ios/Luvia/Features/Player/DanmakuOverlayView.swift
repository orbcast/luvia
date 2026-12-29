import LuviaCore
import LuviaDesign
import LuviaPlayer
import SwiftUI

/// Smooth vsync-driven danmaku canvas driven by `DanmakuClock` (ADR 0018 / 0026 / 0028).
struct DanmakuOverlayView: View {
    let comments: [DanmakuComment]
    let settings: DanmakuSettings
    let isEnabled: Bool
    let controller: PlayerController

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var clockBox = ClockBox()

    private final class ClockBox {
        var clock = DanmakuClock()
    }

    var body: some View {
        let active = isEnabled && !comments.isEmpty
        if active {
            TimelineView(.animation(paused: !controller.isPlaying)) { timeline in
                Canvas { context, size in
                    let now = timeline.date.timeIntervalSinceReferenceDate
                    let playhead: TimeInterval
                    if let aim = controller.aimTime {
                        clockBox.clock.start(sample: aim, now: now, rate: controller.effectiveRate)
                        playhead = aim
                    } else if controller.isPlaying && controller.hasRenderedFrame {
                        playhead = clockBox.clock.read(
                            sample: controller.currentTime,
                            now: now,
                            rate: controller.effectiveRate
                        )
                    } else {
                        clockBox.clock.syncPaused(
                            sample: controller.currentTime,
                            now: now,
                            rate: controller.effectiveRate
                        )
                        playhead = clockBox.clock.position
                    }

                    let clamped = settings.clamped()
                    var effective = clamped
                    if reduceMotion {
                        // Honor Reduce Motion by keeping pinned comments steady and avoiding fast fly-bys.
                        effective.scroll = false
                    }
                    let placed = DanmakuLayoutEngine.layout(
                        comments: comments,
                        at: playhead,
                        settings: effective
                    )

                    let fontWeight: Font.Weight = clamped.bold ? .bold : .semibold
                    let baseFont = LuviaFonts.body(size: clamped.size, weight: fontWeight)

                    for item in placed {
                        let color = resolveColor(item.color).opacity(clamped.opacity)
                        let text = Text(item.text)
                            .font(baseFont)
                            .foregroundStyle(color)
                        let resolved = context.resolve(text)
                        let measured = resolved.measure(in: CGSize(width: size.width * 2, height: clamped.size * 2))
                        let y = item.normalizedY * size.height

                        let x: CGFloat
                        switch item.kind {
                        case .scroll:
                            let travel = size.width + measured.width
                            x = size.width - CGFloat(item.progress) * travel + measured.width * 0.5
                        case .top, .bottom:
                            x = size.width * 0.5
                        }

                        var shadowCtx = context
                        shadowCtx.addFilter(.shadow(color: LuviaPalette.pictureTextShadow, radius: 2, x: 0, y: 1))
                        shadowCtx.draw(resolved, at: CGPoint(x: x, y: y), anchor: .center)
                    }
                }
            }
            .allowsHitTesting(false)
            .accessibilityHidden(true)
        }
    }

    private func resolveColor(_ rgb: UInt32) -> Color {
        guard rgb != 0 else { return LuviaPalette.onPicture }
        return LuviaPalette.fixed(LuviaPalette.RGBA(hex: rgb, alpha: 1.0))
    }
}
