import LuviaDesign
import SwiftUI
import UIKit

@main
struct LuviaApp: App {
    @State private var appState: AppState
    @Environment(\.scenePhase) private var scenePhase

    init() {
        LuviaFonts.registerBundledFonts(in: .main)
        _appState = State(initialValue: AppState())
    }

    var body: some Scene {
        WindowGroup {
            MainShellView(appState: appState)
                .tint(LuviaPalette.accent)
                .preferredColorScheme(appState.preferences.appearance.colorScheme)
                .environment(\.locale, appState.preferences.language.locale)
                .task {
                    await appState.refreshLibrary()
                    await appState.videoCache.restartIfNeeded()
                }
                .onChange(of: scenePhase) { _, phase in
                    if phase == .active {
                        Task {
                            await appState.videoCache.restartIfNeeded()
                        }
                    }
                }
                .onReceive(
                    NotificationCenter.default.publisher(for: UIApplication.didReceiveMemoryWarningNotification)
                ) { _ in
                    Task {
                        await appState.artworkCache.clearMemory()
                    }
                }
        }
    }
}
