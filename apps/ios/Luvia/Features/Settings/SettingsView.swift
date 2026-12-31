import LuviaDesign
import SwiftUI

struct SettingsView: View {
    let appState: AppState
    let isPresentedAsSheet: Bool

    @State private var cacheBytes: Int64 = 0
    @State private var videoCacheBytes: Int64 = 0
    @State private var draftSecrets: [String: String] = [:]

    var body: some View {
        GeometryReader { proxy in
            let gutter = LuviaMetrics.pageGutter(for: proxy.size.width)

            ScrollView {
                VStack(alignment: .leading, spacing: 32) {
                    Text(appState.tr("tab.settings"))
                        .font(LuviaFonts.display(size: min(LuviaMetrics.pageTitleSize(for: proxy.size.width), 44), weight: .bold))
                        .tracking(LuviaFonts.tightTracking(for: min(LuviaMetrics.pageTitleSize(for: proxy.size.width), 44)))
                        .foregroundStyle(LuviaPalette.ink)

                    settingsGroup(title: appState.tr("settings.groupAppearance")) {
                        settingsRow(label: appState.tr("settings.appearance")) {
                            Picker(appState.tr("settings.appearance"), selection: Binding(
                                get: { appState.preferences.appearance },
                                set: { appState.preferences.appearance = $0 }
                            )) {
                                Text(appState.tr("settings.appearanceSystem")).tag(AppearanceMode.system)
                                Text(appState.tr("settings.appearanceLight")).tag(AppearanceMode.light)
                                Text(appState.tr("settings.appearanceDark")).tag(AppearanceMode.dark)
                            }
                            .pickerStyle(.menu)
                            .labelsHidden()
                        }

                        settingsRow(label: appState.tr("settings.language")) {
                            Picker(appState.tr("settings.language"), selection: Binding(
                                get: { appState.preferences.language },
                                set: { appState.preferences.language = $0 }
                            )) {
                                ForEach(AppLanguage.allCases) { lang in
                                    Text(lang.nativeName).tag(lang)
                                }
                            }
                            .pickerStyle(.menu)
                            .labelsHidden()
                        }
                    }

                    settingsGroup(title: appState.tr("settings.groupSource")) {
                        settingsRow(label: appState.tr("settings.dataSource")) {
                            if appState.sources.isEmpty {
                                Text(appState.tr("discover.noSource"))
                                    .font(LuviaFonts.body(size: 14, weight: .regular))
                                    .foregroundStyle(LuviaPalette.ink.opacity(0.55))
                            } else {
                                Picker(appState.tr("settings.dataSource"), selection: Binding(
                                    get: { appState.activeSource?.id ?? "" },
                                    set: { appState.selectSource(id: $0) }
                                )) {
                                    ForEach(appState.sources, id: \.id) { source in
                                        Text(source.name).tag(source.id)
                                    }
                                }
                                .pickerStyle(.menu)
                                .labelsHidden()
                            }
                        }

                        VStack(alignment: .leading, spacing: 12) {
                            Text(appState.tr("settings.accessKeys"))
                                .font(LuviaFonts.body(size: 15, weight: .medium))
                                .foregroundStyle(LuviaPalette.ink)

                            Text(appState.tr("settings.accessKeyHint"))
                                .font(LuviaFonts.body(size: 13, weight: .regular))
                                .foregroundStyle(LuviaPalette.ink.opacity(0.6))

                            if appState.declaredEnvKeys.isEmpty {
                                Text(appState.tr("settings.noKeysDeclared"))
                                    .font(LuviaFonts.body(size: 13, weight: .regular))
                                    .foregroundStyle(LuviaPalette.ink.opacity(0.55))
                            } else {
                                ForEach(appState.declaredEnvKeys, id: \.self) { envKey in
                                    secretEntryRow(envKey: envKey)
                                }
                            }
                        }
                        .padding(.vertical, 6)
                    }

                    settingsGroup(title: appState.tr("settings.cache")) {
                        settingsRow(label: appState.tr("settings.artworkCache")) {
                            HStack(spacing: 14) {
                                Text(formattedBytes(cacheBytes))
                                    .font(LuviaFonts.body(size: 14, weight: .medium))
                                    .monospacedDigit()
                                    .foregroundStyle(LuviaPalette.ink.opacity(0.65))

                                Button(appState.tr("action.clear")) {
                                    Task {
                                        await appState.artworkCache.clearAll()
                                        cacheBytes = await appState.artworkCache.diskUsageBytes()
                                    }
                                }
                                .font(LuviaFonts.body(size: 14, weight: .semibold))
                                .foregroundStyle(LuviaPalette.accent)
                                .buttonStyle(.plain)
                            }
                        }

                        settingsRow(label: appState.tr("settings.videoCache")) {
                            HStack(spacing: 14) {
                                Text(formattedBytes(videoCacheBytes))
                                    .font(LuviaFonts.body(size: 14, weight: .medium))
                                    .monospacedDigit()
                                    .foregroundStyle(LuviaPalette.ink.opacity(0.65))

                                Button(appState.tr("action.clear")) {
                                    Task {
                                        await appState.videoCache.clearCache()
                                        videoCacheBytes = await appState.videoCache.diskUsageBytes()
                                    }
                                }
                                .font(LuviaFonts.body(size: 14, weight: .semibold))
                                .foregroundStyle(LuviaPalette.accent)
                                .buttonStyle(.plain)
                            }
                        }
                    }

                    settingsGroup(title: appState.tr("settings.groupVersion")) {
                        settingsRow(label: appState.tr("settings.version")) {
                            Text(appVersionString)
                                .font(LuviaFonts.body(size: 14, weight: .medium))
                                .monospacedDigit()
                                .foregroundStyle(LuviaPalette.ink.opacity(0.65))
                        }
                    }
                }
                .frame(maxWidth: 680, alignment: .leading)
                .padding(.horizontal, gutter)
                .padding(.vertical, 24)
            }
            .background(LuviaPalette.ground.ignoresSafeArea())
        }
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if isPresentedAsSheet {
                ToolbarItem(placement: .topBarTrailing) {
                    Button(appState.tr("action.done")) {
                        appState.isSettingsSheetPresented = false
                    }
                    .font(LuviaFonts.body(size: 15, weight: .semibold))
                }
            }
        }
        .task {
            cacheBytes = await appState.artworkCache.diskUsageBytes()
            videoCacheBytes = await appState.videoCache.diskUsageBytes()
        }
    }

    private func settingsGroup<Content: View>(title: String, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(title)
                .font(LuviaFonts.display(size: 16, weight: .semibold))
                .foregroundStyle(LuviaPalette.ink.opacity(0.55))

            VStack(alignment: .leading, spacing: 16) {
                content()
            }
        }
    }

    private func settingsRow<Content: View>(label: String, @ViewBuilder trailing: () -> Content) -> some View {
        HStack(alignment: .center, spacing: 16) {
            Text(label)
                .font(LuviaFonts.body(size: 15, weight: .medium))
                .foregroundStyle(LuviaPalette.ink)
            Spacer(minLength: 8)
            trailing()
        }
        .padding(.vertical, 4)
    }

    private func secretEntryRow(envKey: String) -> some View {
        let isSet = appState.hasSecret(for: envKey)
        let binding = Binding(
            get: { draftSecrets[envKey] ?? "" },
            set: { draftSecrets[envKey] = $0 }
        )

        return VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text(envKey)
                    .font(LuviaFonts.body(size: 14, weight: .semibold))
                    .foregroundStyle(LuviaPalette.ink)
                Spacer()
                Text(appState.tr(isSet ? "settings.keySet" : "settings.keyNotSet"))
                    .font(LuviaFonts.body(size: 12, weight: .medium))
                    .foregroundStyle(isSet ? LuviaPalette.accent : LuviaPalette.ink.opacity(0.5))
            }

            HStack(spacing: 10) {
                SecureField(appState.tr("settings.keyPlaceholder"), text: binding)
                    .font(LuviaFonts.body(size: 14, weight: .regular))
                    .padding(.horizontal, 12)
                    .padding(.vertical, 9)
                    .background {
                        CircularRoundedRect(radius: 10)
                            .fill(LuviaPalette.veil)
                    }

                Button(appState.tr("action.save")) {
                    appState.saveSecret(binding.wrappedValue, for: envKey)
                    draftSecrets[envKey] = ""
                }
                .font(LuviaFonts.body(size: 14, weight: .semibold))
                .foregroundStyle(LuviaPalette.inkOn)
                .padding(.horizontal, 14)
                .padding(.vertical, 9)
                .background {
                    CircularRoundedRect(radius: 10)
                        .fill(LuviaPalette.ink)
                }
                .buttonStyle(.plain)

                if isSet {
                    Button(appState.tr("action.clear")) {
                        appState.saveSecret("", for: envKey)
                    }
                    .font(LuviaFonts.body(size: 13, weight: .medium))
                    .foregroundStyle(LuviaPalette.danger)
                    .buttonStyle(.plain)
                }
            }
        }
        .padding(.vertical, 4)
    }

    private var appVersionString: String {
        let short = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "0.1.0"
        let build = Bundle.main.infoDictionary?["CFBundleVersion"] as? String ?? "1"
        return "\(short) (\(build))"
    }

    private func formattedBytes(_ bytes: Int64) -> String {
        if bytes <= 0 {
            return "0 B"
        }
        let formatter = ByteCountFormatter()
        formatter.countStyle = .file
        formatter.allowsNonnumericFormatting = false
        return formatter.string(fromByteCount: bytes)
    }
}
