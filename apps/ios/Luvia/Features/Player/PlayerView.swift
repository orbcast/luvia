import LuviaCore
import LuviaDesign
import LuviaPlayer
import SwiftUI
import UIKit

/// Full-screen native playback view matching root `DESIGN.md`.
/// Controls on the dark picture use constant `onPicture` / `pictureGlass` / `pictureMark` tokens;
/// the `Episode pane` follows the active light/dark theme.
struct PlayerView: View {
    @State private var model: PlayerViewModel
    @State private var pipState = PiPStateController()
    @State private var dragMode: DragGestureMode = .none
    @State private var dragStartValue: Double = 0
    @State private var scrubBaseTime: TimeInterval = 0
    @State private var initialScreenBrightness: CGFloat?
    @Environment(\.dismiss) private var dismiss
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private enum DragGestureMode {
        case none
        case scrub
        case brightness
        case volume
    }

    init(request: PlayerLaunchRequest, appState: AppState) {
        self._model = State(initialValue: PlayerViewModel(request: request, appState: appState))
    }

    var body: some View {
        GeometryReader { proxy in
            let size = proxy.size
            let isPortrait = size.height >= size.width
            let paneWidth = min(
                LuviaMetrics.episodePaneWidth,
                max(LuviaMetrics.episodePaneMinWidth, size.width * 0.5)
            )
            let paneHeight = size.height * 0.46

            ZStack {
                Color.black.ignoresSafeArea()

                VideoSurfaceView(player: model.controller.player, pipState: pipState)
                    .ignoresSafeArea()

                DanmakuOverlayView(
                    comments: model.danmakuComments,
                    settings: model.danmakuSettings,
                    isEnabled: model.prefs.danmakuEnabled,
                    controller: model.controller,
                    safeInsets: proxy.safeAreaInsets
                )
                .ignoresSafeArea()

                gestureSurface

                if model.areControlsVisible {
                    chromeScrims
                        .allowsHitTesting(false)
                        .transition(.opacity)
                }

                centerStatusOverlay
                    .allowsHitTesting(model.errorMessage != nil)

                if model.areControlsVisible {
                    controlsOverlay(isPortrait: isPortrait)
                        .transition(.opacity)
                }

                if model.activePopover != .none {
                    Color.black.opacity(0.001)
                        .ignoresSafeArea()
                        .onTapGesture {
                            model.activePopover = .none
                            model.scheduleControlsAutoHide()
                        }

                    VStack {
                        Spacer()
                        HStack {
                            Spacer()
                            switch model.activePopover {
                            case .danmaku:
                                DanmakuPopoverView(model: model)
                            case .videoSettings:
                                VideoSettingsPopoverView(model: model)
                            case .none:
                                EmptyView()
                            }
                        }
                        .padding(.trailing, isPortrait ? 16 : 36)
                        .padding(.bottom, isPortrait ? 92 : 84)
                    }
                    .transition(.opacity.combined(with: .scale(scale: 0.96, anchor: .bottomTrailing)))
                }

                if model.isPaneOpen {
                    Color.black.opacity(0.28)
                        .ignoresSafeArea()
                        .onTapGesture {
                            withAnimation(reduceMotion ? nil : LuviaMotion.slide) {
                                model.togglePane()
                            }
                        }

                    if isPortrait {
                        VStack(spacing: 0) {
                            Spacer(minLength: 0)
                            EpisodePaneView(model: model, isPortrait: true)
                                .frame(maxWidth: .infinity)
                                .frame(height: paneHeight)
                        }
                        .ignoresSafeArea(edges: .bottom)
                        .transition(reduceMotion ? .opacity : .move(edge: .bottom))
                    } else {
                        HStack(spacing: 0) {
                            Spacer(minLength: 0)
                            EpisodePaneView(model: model, isPortrait: false)
                                .frame(width: paneWidth)
                                .frame(maxHeight: .infinity)
                        }
                        .ignoresSafeArea(edges: [.top, .bottom, .trailing])
                        .transition(reduceMotion ? .opacity : .move(edge: .trailing))
                    }
                }
            }
            .animation(reduceMotion ? nil : LuviaMotion.fade(duration: LuviaMotion.barsOut), value: model.areControlsVisible)
            .animation(reduceMotion ? nil : LuviaMotion.slide, value: model.isPaneOpen)
            .animation(reduceMotion ? nil : LuviaMotion.water, value: model.activePopover)
        }
        .statusBarHidden(!model.areControlsVisible)
        .persistentSystemOverlays(model.areControlsVisible ? .automatic : .hidden)
        .task {
            initialScreenBrightness = currentScreen()?.brightness
            await model.start()
        }
        .onDisappear {
            if let initialScreenBrightness {
                currentScreen()?.brightness = initialScreenBrightness
                self.initialScreenBrightness = nil
            }
            pipState.detach()
            model.shutdown()
        }
    }

    // MARK: - Touch Gestures

    private var gestureSurface: some View {
        PlayerGestureSurface(
            onSingleTap: {
                if model.isPaneOpen {
                    withAnimation(reduceMotion ? nil : LuviaMotion.slide) {
                        model.togglePane()
                    }
                } else {
                    model.toggleControls()
                }
            },
            onDoubleTap: { locationX, width in
                let delta: TimeInterval = locationX < width * 0.5 ? -10 : 10
                model.skip(by: delta)
            },
            onLongPressBegan: {
                model.beginBoost()
            },
            onLongPressEnded: {
                model.endBoost()
            },
            onDragChanged: { translation, startLocation, bounds in
                if dragMode == .none {
                    guard hypot(Double(translation.width), Double(translation.height)) >= 16 else { return }
                    let dx = abs(translation.width)
                    let dy = abs(translation.height)
                    if dx > dy {
                        dragMode = .scrub
                        scrubBaseTime = model.controller.currentTime
                        model.isScrubbing = true
                        model.scrubSeconds = scrubBaseTime
                        model.revealControls()
                    } else if startLocation.x < bounds.width * 0.5 {
                        dragMode = .brightness
                        dragStartValue = Double(currentScreen()?.brightness ?? 0.5)
                    } else {
                        dragMode = .volume
                        dragStartValue = model.prefs.volume
                    }
                }

                switch dragMode {
                case .scrub:
                    let span = max(model.controller.duration, 120)
                    let ratio = Double(translation.width / max(bounds.width, 1))
                    let target = min(max(scrubBaseTime + ratio * min(span, 240), 0), max(model.controller.duration, 0))
                    model.scrubSeconds = target
                    model.showFeedback(EpisodePresentation.formatClock(target))
                case .brightness:
                    let delta = Double(-translation.height / max(bounds.height * 0.6, 1))
                    let next = min(max(dragStartValue + delta, 0.05), 1.0)
                    currentScreen()?.brightness = CGFloat(next)
                    model.showFeedback("\(model.appState.tr("player.brightness")) \(Int((next * 100).rounded()))%")
                case .volume:
                    let delta = Double(-translation.height / max(bounds.height * 0.6, 1))
                    let next = min(max(dragStartValue + delta, 0), 1)
                    model.setVolume(next)
                    model.showFeedback("\(model.appState.tr("player.volume")) \(Int((next * 100).rounded()))%")
                case .none:
                    break
                }
            },
            onDragEnded: { committed in
                if dragMode == .scrub {
                    let target = model.scrubSeconds
                    model.isScrubbing = false
                    if committed {
                        model.controller.seek(to: target)
                    }
                    model.scheduleControlsAutoHide()
                }
                dragMode = .none
            }
        )
        .ignoresSafeArea()
    }

    private func currentScreen() -> UIScreen? {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        return (scenes.first { $0.activationState == .foregroundActive } ?? scenes.first)?.screen
    }

    // MARK: - Scrims & Center Overlay

    private var chromeScrims: some View {
        VStack(spacing: 0) {
            LinearGradient(
                colors: [LuviaPalette.pictureTextShadow, .clear],
                startPoint: .top,
                endPoint: .bottom
            )
            .frame(height: 112)
            Spacer(minLength: 0)
            LinearGradient(
                colors: [.clear, LuviaPalette.pictureTextShadow],
                startPoint: .top,
                endPoint: .bottom
            )
            .frame(height: 168)
        }
        .ignoresSafeArea()
    }

    @ViewBuilder
    private var centerStatusOverlay: some View {
        if let error = model.errorMessage {
            VStack(spacing: 14) {
                LuviaIcon("alert-circle", size: 32)
                    .foregroundStyle(LuviaPalette.onPicture)
                Text(model.appState.tr("player.playbackFailed"))
                    .font(LuviaFonts.display(size: 20, weight: .bold))
                    .foregroundStyle(LuviaPalette.onPicture)
                Text(error)
                    .font(LuviaFonts.body(size: 13, weight: .regular))
                    .foregroundStyle(LuviaPalette.onPicture.opacity(0.78))
                    .multilineTextAlignment(.center)
                    .frame(maxWidth: 340)
                HStack(spacing: 12) {
                    Button {
                        model.retry()
                    } label: {
                        Text(model.appState.tr("action.retry"))
                            .font(LuviaFonts.body(size: 14, weight: .semibold))
                            .foregroundStyle(LuviaPalette.pictureInk)
                            .padding(.horizontal, 20)
                            .padding(.vertical, 10)
                            .background { CircularRoundedRect(radius: 999).fill(LuviaPalette.onPicture) }
                    }
                    .buttonStyle(.plain)

                    if model.lines.count > 1 {
                        Button {
                            withAnimation(reduceMotion ? nil : LuviaMotion.slide) {
                                model.togglePane()
                            }
                        } label: {
                            Text(model.appState.tr("detail.line"))
                                .font(LuviaFonts.body(size: 14, weight: .semibold))
                                .foregroundStyle(LuviaPalette.onPicture)
                                .padding(.horizontal, 18)
                                .padding(.vertical, 10)
                                .background { CircularRoundedRect(radius: 999).fill(LuviaPalette.pictureGlass) }
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
            .padding(24)
            .background {
                CircularRoundedRect(radius: 20)
                    .fill(LuviaPalette.pictureGlass)
            }
        } else if let feedback = model.feedbackLabel {
            Text(feedback)
                .font(LuviaFonts.display(size: 18, weight: .bold))
                .monospacedDigit()
                .foregroundStyle(LuviaPalette.onPicture)
                .padding(.horizontal, 18)
                .padding(.vertical, 9)
                .background {
                    CircularRoundedRect(radius: 999)
                        .fill(LuviaPalette.pictureGlass)
                }
        } else if model.isResolving || model.controller.stage == .preparing || model.controller.stage == .buffering {
            HStack(spacing: 10) {
                BreathingDrop(color: LuviaPalette.pictureMark)
                    .frame(width: 14, height: 11)
                Text(waitingLabel)
                    .font(LuviaFonts.body(size: 14, weight: .medium))
                    .foregroundStyle(LuviaPalette.onPicture)
                    .monospacedDigit()
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 9)
            .background {
                CircularRoundedRect(radius: 999)
                    .fill(LuviaPalette.pictureGlass)
            }
        }
    }

    private var waitingLabel: String {
        let base = model.controller.hasRenderedFrame
            ? model.appState.tr("player.buffering")
            : model.appState.tr("player.preparing")
        if model.transferText.isEmpty {
            return base
        }
        return "\(base) · \(model.transferText)"
    }

    // MARK: - Controls Overlay

    private func controlsOverlay(isPortrait: Bool) -> some View {
        VStack(spacing: 0) {
            topBar(isPortrait: isPortrait)
            Spacer(minLength: 0)
            bottomBar(isPortrait: isPortrait)
        }
        .padding(.horizontal, isPortrait ? 18 : 36)
        .padding(.top, isPortrait ? 12 : 16)
        .padding(.bottom, isPortrait ? 20 : 28)
    }

    private func topBar(isPortrait: Bool) -> some View {
        HStack(alignment: .center, spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                Text(model.request.title)
                    .font(LuviaFonts.display(size: isPortrait ? 16 : 18, weight: .bold))
                    .foregroundStyle(LuviaPalette.onPicture)
                    .lineLimit(1)
                Text(model.episodeDisplayTitle)
                    .font(LuviaFonts.body(size: 12, weight: .medium))
                    .foregroundStyle(LuviaPalette.onPicture.opacity(0.76))
                    .lineLimit(1)
            }
            .shadow(color: LuviaPalette.pictureTextShadow, radius: 4, y: 1)

            Spacer(minLength: 12)

            AirPlayRoutePicker()
                .frame(width: 34, height: 34)
                .accessibilityLabel(model.appState.tr("player.airplay"))

            if pipState.isPossible {
                Button {
                    pipState.toggle()
                } label: {
                    LuviaIcon(
                        pipState.isActive ? "picture-in-picture-off" : "picture-in-picture",
                        size: 20,
                        label: model.appState.tr("player.pip")
                    )
                    .foregroundStyle(LuviaPalette.onPicture)
                    .frame(width: 36, height: 36)
                    .background { Circle().fill(LuviaPalette.pictureGlass) }
                }
                .buttonStyle(.plain)
            }

            Button {
                dismiss()
            } label: {
                LuviaIcon("x", size: 20, label: model.appState.tr("action.close"))
                    .foregroundStyle(LuviaPalette.onPicture)
                    .frame(width: 36, height: 36)
                    .background { Circle().fill(LuviaPalette.pictureGlass) }
            }
            .buttonStyle(.plain)
        }
    }

    private func bottomBar(isPortrait: Bool) -> some View {
        let duration = max(model.controller.duration, 0)
        let current = min(max(model.displayTime, 0), max(duration, model.displayTime))

        return VStack(spacing: 10) {
            HStack(spacing: 10) {
                Text(formatClock(current))
                    .font(LuviaFonts.body(size: 12, weight: .medium))
                    .foregroundStyle(LuviaPalette.onPicture)
                    .monospacedDigit()
                    .frame(minWidth: 44, alignment: .leading)

                Slider(
                    value: Binding(
                        get: { duration > 0 ? current / duration : 0 },
                        set: { fraction in
                            model.isScrubbing = true
                            model.scrubSeconds = fraction * duration
                            model.revealControls()
                        }
                    ),
                    in: 0...1,
                    onEditingChanged: { editing in
                        if !editing {
                            let target = model.scrubSeconds
                            model.isScrubbing = false
                            model.controller.seek(to: target)
                            model.scheduleControlsAutoHide()
                        }
                    }
                )
                .tint(LuviaPalette.pictureMark)
                .disabled(duration <= 0)
                .accessibilityValue("\(formatClock(current)) / \(formatClock(duration))")

                Text(formatClock(duration))
                    .font(LuviaFonts.body(size: 12, weight: .medium))
                    .foregroundStyle(LuviaPalette.onPicture.opacity(0.76))
                    .monospacedDigit()
                    .frame(minWidth: 44, alignment: .trailing)
            }

            HStack(spacing: isPortrait ? 10 : 14) {
                if !isPortrait {
                    Button { model.playPrevious() } label: {
                        LuviaIcon("player-skip-back", size: 18, label: model.appState.tr("player.previous"))
                            .foregroundStyle(LuviaPalette.onPicture.opacity(model.hasPrevious ? 1 : 0.35))
                    }
                    .buttonStyle(.plain)
                    .disabled(!model.hasPrevious)
                }

                Button {
                    model.controller.togglePlayPause()
                    model.scheduleControlsAutoHide()
                } label: {
                    LuviaIcon(
                        model.controller.isPlaying ? "player-pause-filled" : "player-play-filled",
                        size: 20,
                        label: model.appState.tr(model.controller.isPlaying ? "player.pause" : "player.play")
                    )
                    .foregroundStyle(LuviaPalette.pictureInk)
                    .frame(width: 40, height: 40)
                    .background { Circle().fill(LuviaPalette.onPicture) }
                }
                .buttonStyle(.plain)

                if model.hasNext {
                    Button { model.playNext() } label: {
                        LuviaIcon("player-skip-forward", size: 18, label: model.appState.tr("player.next"))
                            .foregroundStyle(LuviaPalette.onPicture)
                    }
                    .buttonStyle(.plain)
                }

                Button {
                    model.toggleMute()
                } label: {
                    LuviaIcon(
                        model.prefs.muted || model.prefs.volume <= 0.01 ? "volume-off" : "volume",
                        size: 19,
                        label: model.appState.tr(model.prefs.muted ? "player.unmute" : "player.mute")
                    )
                    .foregroundStyle(LuviaPalette.onPicture)
                    .frame(width: 34, height: 34)
                }
                .buttonStyle(.plain)

                Spacer(minLength: 4)

                Menu {
                    ForEach(PlayerController.supportedRates, id: \.self) { rate in
                        Button {
                            model.setRate(rate)
                        } label: {
                            HStack {
                                Text(String(format: "%.2gx", rate))
                                if abs(model.controller.rate - rate) < 0.01 {
                                    LuviaIcon("check", size: 14)
                                }
                            }
                        }
                    }
                } label: {
                    Text(String(format: "%.2gx", model.controller.rate))
                        .font(LuviaFonts.body(size: 13, weight: .semibold))
                        .monospacedDigit()
                        .foregroundStyle(LuviaPalette.onPicture)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 6)
                        .background { CircularRoundedRect(radius: 10).fill(LuviaPalette.pictureGlass) }
                }

                // 「弹」 danmaku popover toggle (solid inverted active state per ADR 0015).
                Button {
                    model.togglePopover(.danmaku)
                } label: {
                    Text(model.appState.tr("player.danmakuShort"))
                        .font(LuviaFonts.body(size: 13, weight: .bold))
                        .foregroundStyle(model.prefs.danmakuEnabled ? LuviaPalette.pictureInk : LuviaPalette.onPicture)
                        .frame(minWidth: 34, minHeight: 32)
                        .background {
                            CircularRoundedRect(radius: 10)
                                .fill(model.prefs.danmakuEnabled ? LuviaPalette.onPicture : LuviaPalette.pictureGlass)
                        }
                }
                .buttonStyle(.plain)
                .accessibilityLabel(model.appState.tr("player.danmakuSettings"))
                .accessibilityAddTraits(model.prefs.danmakuEnabled ? .isSelected : [])

                Button {
                    model.togglePopover(.videoSettings)
                } label: {
                    LuviaIcon("settings", size: 19, label: model.appState.tr("player.videoSettings"))
                        .foregroundStyle(model.activePopover == .videoSettings ? LuviaPalette.pictureInk : LuviaPalette.onPicture)
                        .frame(width: 34, height: 32)
                        .background {
                            CircularRoundedRect(radius: 10)
                                .fill(model.activePopover == .videoSettings ? LuviaPalette.onPicture : LuviaPalette.pictureGlass)
                        }
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(model.activePopover == .videoSettings ? .isSelected : [])

                if !model.items.isEmpty {
                    Button {
                        withAnimation(reduceMotion ? nil : LuviaMotion.slide) {
                            model.togglePane()
                        }
                    } label: {
                        LuviaIcon("list", size: 19, label: model.appState.tr("player.episodes"))
                            .foregroundStyle(model.isPaneOpen ? LuviaPalette.pictureInk : LuviaPalette.onPicture)
                            .frame(width: 34, height: 32)
                            .background {
                                CircularRoundedRect(radius: 10)
                                    .fill(model.isPaneOpen ? LuviaPalette.onPicture : LuviaPalette.pictureGlass)
                            }
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(model.isPaneOpen ? .isSelected : [])
                }
            }
        }
        .shadow(color: LuviaPalette.pictureTextShadow, radius: 6, y: 2)
    }

    private func formatClock(_ seconds: TimeInterval) -> String {
        let clock = EpisodePresentation.formatClock(seconds)
        return clock.isEmpty ? "0:00" : clock
    }
}

/// UIKit-backed gesture surface so long-press 2x only begins after `minimumPressDuration`,
/// stays active until touch up or cancellation, and never competes erratically with taps or pans.
private struct PlayerGestureSurface: UIViewRepresentable {
    let onSingleTap: () -> Void
    let onDoubleTap: (CGFloat, CGFloat) -> Void
    let onLongPressBegan: () -> Void
    let onLongPressEnded: () -> Void
    let onDragChanged: (CGSize, CGPoint, CGSize) -> Void
    let onDragEnded: (Bool) -> Void

    func makeCoordinator() -> Coordinator {
        Coordinator(parent: self)
    }

    func makeUIView(context: Context) -> UIView {
        let view = UIView()
        view.backgroundColor = .clear

        let doubleTap = UITapGestureRecognizer(
            target: context.coordinator,
            action: #selector(Coordinator.handleDoubleTap(_:))
        )
        doubleTap.numberOfTapsRequired = 2
        doubleTap.numberOfTouchesRequired = 1

        let singleTap = UITapGestureRecognizer(
            target: context.coordinator,
            action: #selector(Coordinator.handleSingleTap(_:))
        )
        singleTap.numberOfTapsRequired = 1
        singleTap.numberOfTouchesRequired = 1
        singleTap.require(toFail: doubleTap)

        let longPress = UILongPressGestureRecognizer(
            target: context.coordinator,
            action: #selector(Coordinator.handleLongPress(_:))
        )
        longPress.minimumPressDuration = 0.35
        longPress.allowableMovement = 10
        longPress.numberOfTouchesRequired = 1

        let pan = UIPanGestureRecognizer(
            target: context.coordinator,
            action: #selector(Coordinator.handlePan(_:))
        )
        pan.minimumNumberOfTouches = 1
        pan.maximumNumberOfTouches = 1

        view.addGestureRecognizer(doubleTap)
        view.addGestureRecognizer(singleTap)
        view.addGestureRecognizer(longPress)
        view.addGestureRecognizer(pan)
        return view
    }

    func updateUIView(_ uiView: UIView, context: Context) {
        context.coordinator.parent = self
    }

    static func dismantleUIView(_ uiView: UIView, coordinator: Coordinator) {
        coordinator.cancelActiveGestures()
    }

    @MainActor
    final class Coordinator: NSObject {
        var parent: PlayerGestureSurface
        private var isLongPressActive = false
        private var isPanActive = false
        private var panStartLocation: CGPoint = .zero

        init(parent: PlayerGestureSurface) {
            self.parent = parent
        }

        func cancelActiveGestures() {
            if isLongPressActive {
                isLongPressActive = false
                parent.onLongPressEnded()
            }
            if isPanActive {
                isPanActive = false
                parent.onDragEnded(false)
            }
        }

        @objc func handleSingleTap(_ recognizer: UITapGestureRecognizer) {
            guard recognizer.state == .ended else { return }
            parent.onSingleTap()
        }

        @objc func handleDoubleTap(_ recognizer: UITapGestureRecognizer) {
            guard recognizer.state == .ended, let view = recognizer.view else { return }
            parent.onDoubleTap(recognizer.location(in: view).x, view.bounds.width)
        }

        @objc func handleLongPress(_ recognizer: UILongPressGestureRecognizer) {
            switch recognizer.state {
            case .began:
                isLongPressActive = true
                parent.onLongPressBegan()
            case .ended, .cancelled, .failed:
                guard isLongPressActive else { return }
                isLongPressActive = false
                parent.onLongPressEnded()
            default:
                break
            }
        }

        @objc func handlePan(_ recognizer: UIPanGestureRecognizer) {
            guard let view = recognizer.view else { return }
            switch recognizer.state {
            case .began:
                let translation = recognizer.translation(in: view)
                let location = recognizer.location(in: view)
                isPanActive = true
                panStartLocation = CGPoint(
                    x: location.x - translation.x,
                    y: location.y - translation.y
                )
                parent.onDragChanged(
                    CGSize(width: translation.x, height: translation.y),
                    panStartLocation,
                    view.bounds.size
                )
            case .changed:
                guard isPanActive else { return }
                let translation = recognizer.translation(in: view)
                parent.onDragChanged(
                    CGSize(width: translation.x, height: translation.y),
                    panStartLocation,
                    view.bounds.size
                )
            case .ended, .cancelled, .failed:
                guard isPanActive else { return }
                isPanActive = false
                parent.onDragEnded(recognizer.state == .ended)
            default:
                break
            }
        }
    }
}
