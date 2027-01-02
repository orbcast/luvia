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
    var safeInsets: EdgeInsets = EdgeInsets()

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var clockBox = ClockBox()

    private final class ClockBox {
        var clock = DanmakuClock()
    }

    var body: some View {
        let active = isEnabled && !comments.isEmpty
        if active {
            // Read playhead outside Canvas so seeking while paused still triggers a redraw.
            let sampleTime = controller.currentTime
            let aimTime = controller.aimTime
            let effectiveRate = controller.effectiveRate
            let isPlaying = controller.isPlaying
            let hasRenderedFrame = controller.hasRenderedFrame
            let naturalSize = controller.naturalSize

            GeometryReader { proxy in
                let videoRect = DanmakuLayoutEngine.fittedVideoRect(
                    containerSize: proxy.size,
                    naturalSize: naturalSize,
                    safeTop: safeInsets.top,
                    safeBottom: safeInsets.bottom,
                    safeLeading: safeInsets.leading,
                    safeTrailing: safeInsets.trailing
                )

                TimelineView(.animation(paused: !isPlaying)) { timeline in
                    Canvas { context, size in
                        let now = timeline.date.timeIntervalSinceReferenceDate
                        let playhead: TimeInterval
                        if let aim = aimTime {
                            clockBox.clock.start(sample: aim, now: now, rate: effectiveRate)
                            playhead = aim
                        } else if isPlaying && hasRenderedFrame {
                            playhead = clockBox.clock.read(
                                sample: sampleTime,
                                now: now,
                                rate: effectiveRate
                            )
                        } else {
                            clockBox.clock.syncPaused(
                                sample: sampleTime,
                                now: now,
                                rate: effectiveRate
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
                            settings: effective,
                            containerSize: size
                        )
                        guard !placed.isEmpty else { return }

                        let fontWeight: Font.Weight = clamped.bold ? .bold : .semibold
                        let baseFont = LuviaFonts.body(size: clamped.size, weight: fontWeight)
                        let maxPinWidth = max(size.width - 24, 100)

                        // Flatten all comments into a single shadow pass instead of blurring per comment.
                        var shadowCtx = context
                        shadowCtx.addFilter(.shadow(color: LuviaPalette.pictureTextShadow, radius: 1.5, x: 0, y: 1))
                        shadowCtx.drawLayer { layer in
                            for item in placed {
                                let color = resolveColor(item.color).opacity(clamped.opacity)
                                let text = Text(item.text)
                                    .font(baseFont)
                                    .foregroundStyle(color)
                                let resolved = layer.resolve(text)
                                let measured = resolved.measure(in: CGSize(width: size.width * 2, height: clamped.size * 2))
                                let y = item.normalizedY * size.height

                                switch item.kind {
                                case .scroll:
                                    let travel = size.width + measured.width
                                    let x = size.width - CGFloat(item.progress) * travel + measured.width * 0.5
                                    layer.draw(resolved, at: CGPoint(x: x, y: y), anchor: .center)
                                case .top, .bottom:
                                    let x = size.width * 0.5
                                    if measured.width > maxPinWidth {
                                        let scale = maxPinWidth / max(measured.width, 1)
                                        var pinCtx = layer
                                        pinCtx.translateBy(x: x, y: y)
                                        pinCtx.scaleBy(x: scale, y: scale)
                                        pinCtx.draw(resolved, at: .zero, anchor: .center)
                                    } else {
                                        layer.draw(resolved, at: CGPoint(x: x, y: y), anchor: .center)
                                    }
                                }
                            }
                        }
                    }
                }
                .frame(width: videoRect.width, height: videoRect.height)
                .clipped()
                .position(x: videoRect.midX, y: videoRect.midY)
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
