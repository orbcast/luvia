import LuviaDesign
import SwiftUI

struct MainShellView: View {
    @Bindable var appState: AppState
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass

    var body: some View {
        Group {
            if horizontalSizeClass == .regular {
                iPadShell
            } else {
                iPhoneShell
            }
        }
        .sheet(isPresented: $appState.isSettingsSheetPresented) {
            NavigationStack {
                SettingsView(appState: appState, isPresentedAsSheet: true)
            }
            .presentationDragIndicator(.visible)
        }
    }

    private var iPhoneShell: some View {
        TabView(selection: $appState.selectedTab) {
            Tab(value: AppTab.discover) {
                NavigationStack {
                    DiscoverView(appState: appState, showSettingsButton: true)
                }
            } label: {
                Label {
                    Text(appState.tr(AppTab.discover.titleKey))
                } icon: {
                    LuviaIcon(AppTab.discover.iconName, size: 22)
                }
            }

            Tab(value: AppTab.library) {
                NavigationStack {
                    LibraryView(appState: appState, showSettingsButton: true)
                }
            } label: {
                Label {
                    Text(appState.tr(AppTab.library.titleKey))
                } icon: {
                    LuviaIcon(AppTab.library.iconName, size: 22)
                }
            }

            Tab(value: AppTab.following) {
                NavigationStack {
                    FollowingView(appState: appState, showSettingsButton: true)
                }
            } label: {
                Label {
                    Text(appState.tr(AppTab.following.titleKey))
                } icon: {
                    LuviaIcon(AppTab.following.iconName, size: 22)
                }
            }

            Tab(value: AppTab.search, role: .search) {
                NavigationStack {
                    SearchView(appState: appState, showSettingsButton: true)
                }
            } label: {
                Label {
                    Text(appState.tr(AppTab.search.titleKey))
                } icon: {
                    LuviaIcon(AppTab.search.iconName, size: 22)
                }
            }
        }
    }

    private var iPadShell: some View {
        TabView(selection: $appState.selectedTab) {
            Tab(value: AppTab.discover) {
                NavigationStack {
                    DiscoverView(appState: appState, showSettingsButton: false)
                }
            } label: {
                Label {
                    Text(appState.tr(AppTab.discover.titleKey))
                } icon: {
                    LuviaIcon(AppTab.discover.iconName, size: 20)
                }
            }

            Tab(value: AppTab.library) {
                NavigationStack {
                    LibraryView(appState: appState, showSettingsButton: false)
                }
            } label: {
                Label {
                    Text(appState.tr(AppTab.library.titleKey))
                } icon: {
                    LuviaIcon(AppTab.library.iconName, size: 20)
                }
            }

            Tab(value: AppTab.following) {
                NavigationStack {
                    FollowingView(appState: appState, showSettingsButton: false)
                }
            } label: {
                Label {
                    Text(appState.tr(AppTab.following.titleKey))
                } icon: {
                    LuviaIcon(AppTab.following.iconName, size: 20)
                }
            }

            Tab(value: AppTab.search) {
                NavigationStack {
                    SearchView(appState: appState, showSettingsButton: false)
                }
            } label: {
                Label {
                    Text(appState.tr(AppTab.search.titleKey))
                } icon: {
                    LuviaIcon(AppTab.search.iconName, size: 20)
                }
            }

            Tab(value: AppTab.settings) {
                NavigationStack {
                    SettingsView(appState: appState, isPresentedAsSheet: false)
                }
            } label: {
                Label {
                    Text(appState.tr(AppTab.settings.titleKey))
                } icon: {
                    LuviaIcon(AppTab.settings.iconName, size: 20)
                }
            }
        }
        .tabViewStyle(.sidebarAdaptable)
    }
}

struct SettingsToolbarButton: View {
    let appState: AppState

    var body: some View {
        Button {
            appState.isSettingsSheetPresented = true
        } label: {
            LuviaIcon("settings", size: 21, label: appState.tr("action.openSettings"))
                .foregroundStyle(LuviaPalette.ink)
                .frame(width: 36, height: 36)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}
