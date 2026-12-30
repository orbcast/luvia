import LuviaDesign
import LuviaPlayer
import SwiftUI

/// `Danmaku popover` opened by 「弹」 on the player bar.
/// Strictly separate from video settings (DESIGN.md & docs/terminology.md).
struct DanmakuPopoverView: View {
    @Bindable var model: PlayerViewModel

    var body: some View {
        let settings = model.danmakuSettings

        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Text(model.appState.tr("player.danmakuSettings"))
                    .font(LuviaFonts.display(size: 16, weight: .bold))
                    .foregroundStyle(LuviaPalette.onPicture)
                Spacer()
                Toggle(
                    "",
                    isOn: Binding(
                        get: { model.prefs.danmakuEnabled },
                        set: { model.setDanmakuEnabled($0) }
                    )
                )
                .labelsHidden()
                .tint(LuviaPalette.pictureMark)
                .accessibilityLabel(model.appState.tr("player.danmakuSettings"))
            }

            if !model.danmakuReasonMessage.isEmpty && model.danmakuComments.isEmpty {
                Text(model.danmakuReasonMessage)
                    .font(LuviaFonts.body(size: 12, weight: .regular))
                    .foregroundStyle(LuviaPalette.onPicture.opacity(0.65))
            }

            VStack(alignment: .leading, spacing: 6) {
                Text(model.appState.tr("player.danmakuArea"))
                    .font(LuviaFonts.body(size: 12, weight: .medium))
                    .foregroundStyle(LuviaPalette.onPicture.opacity(0.7))

                HStack(spacing: 6) {
                    ForEach(DanmakuArea.allCases) { area in
                        let selected = settings.area == area
                        Button {
                            var next = settings
                            next.area = area
                            model.updateDanmakuSettings(next)
                        } label: {
                            Text(areaLabel(area))
                                .font(LuviaFonts.body(size: 12, weight: selected ? .semibold : .regular))
                                .foregroundStyle(selected ? LuviaPalette.pictureMarkOn : LuviaPalette.onPicture.opacity(0.85))
                                .padding(.horizontal, 10)
                                .padding(.vertical, 5)
                                .background {
                                    CircularRoundedRect(radius: 10)
                                        .fill(selected ? LuviaPalette.pictureMark : LuviaPalette.onPicture.opacity(0.12))
                                }
                        }
                        .buttonStyle(.plain)
                        .accessibilityAddTraits(selected ? .isSelected : [])
                    }
                }
            }

            VStack(alignment: .leading, spacing: 6) {
                Text(model.appState.tr("player.danmakuTypes"))
                    .font(LuviaFonts.body(size: 12, weight: .medium))
                    .foregroundStyle(LuviaPalette.onPicture.opacity(0.7))

                HStack(spacing: 8) {
                    typeChip(label: model.appState.tr("player.danmakuScroll"), isOn: settings.scroll) {
                        var next = settings
                        next.scroll.toggle()
                        model.updateDanmakuSettings(next)
                    }
                    typeChip(label: model.appState.tr("player.danmakuTop"), isOn: settings.top) {
                        var next = settings
                        next.top.toggle()
                        model.updateDanmakuSettings(next)
                    }
                    typeChip(label: model.appState.tr("player.danmakuBottom"), isOn: settings.bottom) {
                        var next = settings
                        next.bottom.toggle()
                        model.updateDanmakuSettings(next)
                    }
                    typeChip(label: model.appState.tr("player.danmakuBold"), isOn: settings.bold) {
                        var next = settings
                        next.bold.toggle()
                        model.updateDanmakuSettings(next)
                    }
                }
            }

            sliderRow(
                label: model.appState.tr("player.danmakuOpacity"),
                valueText: "\(Int((settings.opacity * 100).rounded()))%",
                value: Binding(
                    get: { settings.opacity },
                    set: {
                        var next = settings
                        next.opacity = $0
                        model.updateDanmakuSettings(next)
                    }
                ),
                range: 0.1...1.0
            )

            sliderRow(
                label: model.appState.tr("player.danmakuSize"),
                valueText: "\(Int(settings.size.rounded()))pt",
                value: Binding(
                    get: { settings.size },
                    set: {
                        var next = settings
                        next.size = $0
                        model.updateDanmakuSettings(next)
                    }
                ),
                range: 12...30
            )

            sliderRow(
                label: model.appState.tr("player.danmakuSpeed"),
                valueText: "\(Int((settings.speedShare * 100).rounded()))%",
                value: Binding(
                    get: { settings.speedShare },
                    set: {
                        var next = settings
                        next.speed = DanmakuSettings.speed(at: $0)
                        model.updateDanmakuSettings(next)
                    }
                ),
                range: 0...1
            )

            sliderRow(
                label: model.appState.tr("player.danmakuLanes"),
                valueText: "\(settings.lanes)",
                value: Binding(
                    get: { Double(settings.lanes) },
                    set: {
                        var next = settings
                        next.lanes = Int($0.rounded())
                        model.updateDanmakuSettings(next)
                    }
                ),
                range: 1...14
            )
        }
        .padding(18)
        .frame(width: 312)
        .background {
            ZStack {
                CircularRoundedRect(radius: 18).fill(.ultraThinMaterial)
                CircularRoundedRect(radius: 18).fill(LuviaPalette.pictureGlass)
            }
        }
        .shadow(color: LuviaPalette.pictureTextShadow, radius: 18, y: 8)
    }

    private func typeChip(label: String, isOn: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(label)
                .font(LuviaFonts.body(size: 12, weight: isOn ? .semibold : .regular))
                .foregroundStyle(isOn ? LuviaPalette.pictureMarkOn : LuviaPalette.onPicture.opacity(0.82))
                .padding(.horizontal, 10)
                .padding(.vertical, 5)
                .background {
                    CircularRoundedRect(radius: 10)
                        .fill(isOn ? LuviaPalette.pictureMark : LuviaPalette.onPicture.opacity(0.12))
                }
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(isOn ? .isSelected : [])
    }

    private func sliderRow(label: String, valueText: String, value: Binding<Double>, range: ClosedRange<Double>) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack {
                Text(label)
                    .font(LuviaFonts.body(size: 12, weight: .medium))
                    .foregroundStyle(LuviaPalette.onPicture.opacity(0.75))
                Spacer()
                Text(valueText)
                    .font(LuviaFonts.body(size: 12, weight: .semibold))
                    .monospacedDigit()
                    .foregroundStyle(LuviaPalette.onPicture)
            }
            Slider(value: value, in: range)
                .tint(LuviaPalette.pictureMark)
                .accessibilityLabel(label)
                .accessibilityValue(valueText)
        }
    }

    private func areaLabel(_ area: DanmakuArea) -> String {
        switch area {
        case .full: return model.appState.tr("player.areaFull")
        case .top: return model.appState.tr("player.areaTop")
        case .middle: return model.appState.tr("player.areaMiddle")
        case .bottom: return model.appState.tr("player.areaBottom")
        }
    }
}

/// `Video settings popover` opened by the independent settings button on the player bar.
struct VideoSettingsPopoverView: View {
    @Bindable var model: PlayerViewModel

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(model.appState.tr("player.videoSettings"))
                .font(LuviaFonts.display(size: 16, weight: .bold))
                .foregroundStyle(LuviaPalette.onPicture)

            HStack {
                Text(model.appState.tr("player.sharpen"))
                    .font(LuviaFonts.body(size: 14, weight: .medium))
                    .foregroundStyle(LuviaPalette.onPicture.opacity(0.9))
                Spacer(minLength: 16)
                Toggle(
                    "",
                    isOn: Binding(
                        get: { model.prefs.sharpen },
                        set: { model.setSharpenEnabled($0) }
                    )
                )
                .labelsHidden()
                .tint(LuviaPalette.pictureMark)
                .accessibilityLabel(model.appState.tr("player.sharpen"))
            }
        }
        .padding(18)
        .frame(width: 280)
        .background {
            ZStack {
                CircularRoundedRect(radius: 18).fill(.ultraThinMaterial)
                CircularRoundedRect(radius: 18).fill(LuviaPalette.pictureGlass)
            }
        }
        .shadow(color: LuviaPalette.pictureTextShadow, radius: 18, y: 8)
    }
}
