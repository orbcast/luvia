import LuviaDesign
import SwiftUI
import UIKit

@main
struct LuviaApp: App {
    @State private var appState: AppState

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
