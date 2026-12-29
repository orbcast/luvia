import LuviaCore
import LuviaDesign
import SwiftUI

struct FollowingView: View {
    let appState: AppState
    let showSettingsButton: Bool

    var body: some View {
        GeometryReader { proxy in
            let width = proxy.size.width
            let gutter = LuviaMetrics.pageGutter(for: width)
            let isNarrow = width < LuviaMetrics.narrowWidth
            let columns = Array(
                repeating: GridItem(.flexible(), spacing: LuviaMetrics.posterSpacing, alignment: .top),
                count: LuviaMetrics.posterColumns(for: width)
            )
            let continues = appState.librarySnapshot.continues
            let follows = appState.librarySnapshot.follows

            ScrollView {
                VStack(alignment: .leading, spacing: 32) {
                    Text(appState.tr("tab.following"))
                        .font(LuviaFonts.display(size: min(LuviaMetrics.pageTitleSize(for: width), 44), weight: .bold))
                        .tracking(LuviaFonts.tightTracking(for: min(LuviaMetrics.pageTitleSize(for: width), 44)))
                        .foregroundStyle(LuviaPalette.ink)
                        .padding(.horizontal, gutter)

                    if continues.isEmpty && follows.isEmpty {
                        StateNotice(
                            icon: "bookmark",
                            title: appState.tr("following.empty"),
                            message: appState.tr("following.emptyHint"),
                            actionTitle: appState.tr("search.browseLibrary")
                        ) {
                            appState.selectedTab = .library
                        }
                        .padding(.top, 36)
                    } else {
                        if !continues.isEmpty {
                            continueSpotlight(items: Array(continues.prefix(5)), gutter: gutter, isNarrow: isNarrow)
                        }

                        if !follows.isEmpty {
                            VStack(alignment: .leading, spacing: 16) {
                                Text(appState.tr("following.allShows"))
                                    .font(LuviaFonts.display(size: 22, weight: .semibold))
                                    .foregroundStyle(LuviaPalette.ink)
                                    .padding(.horizontal, gutter)

                                LazyVGrid(columns: columns, spacing: LuviaMetrics.posterRowSpacing) {
                                    ForEach(follows, id: \.media) { entry in
                                        NavigationLink(value: entry.card) {
                                            MediaPosterTile(card: entry.card, cache: appState.artworkCache)
                                        }
                                        .buttonStyle(.plain)
                                    }
                                }
                                .padding(.horizontal, gutter)
                            }
                        }
                    }
                }
                .padding(.top, 16)
                .padding(.bottom, 48)
            }
            .background(LuviaPalette.ground.ignoresSafeArea())
            .refreshable {
                await appState.refreshLibrary()
            }
        }
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if showSettingsButton {
                ToolbarItem(placement: .topBarTrailing) {
                    SettingsToolbarButton(appState: appState)
                }
            }
        }
        .navigationDestination(for: MediaCard.self) { card in
            DetailPlaceholderView(card: card, appState: appState)
        }
        .task {
            await appState.refreshLibrary()
        }
    }

    private func continueSpotlight(items: [WatchProgress], gutter: CGFloat, isNarrow: Bool) -> some View {
        VStack(alignment: .leading, spacing: 16) {
            Text(appState.tr("following.continue"))
                .font(LuviaFonts.display(size: 22, weight: .semibold))
                .foregroundStyle(LuviaPalette.ink)
                .padding(.horizontal, gutter)

            if isNarrow {
                let gridCols = Array(repeating: GridItem(.flexible(), spacing: 16, alignment: .top), count: 2)
                LazyVGrid(columns: gridCols, spacing: 20) {
                    ForEach(items, id: \.media) { progress in
                        NavigationLink(value: progress.card) {
                            spotlightTile(progress: progress, height: 120)
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal, gutter)
            } else if let lead = items.first {
                HStack(alignment: .top, spacing: 20) {
                    NavigationLink(value: lead.card) {
                        spotlightTile(progress: lead, height: 260)
                    }
                    .buttonStyle(.plain)
                    .frame(maxWidth: .infinity)

                    if items.count > 1 {
                        let gridCols = Array(repeating: GridItem(.flexible(), spacing: 16, alignment: .top), count: 2)
                        LazyVGrid(columns: gridCols, spacing: 16) {
                            ForEach(items.dropFirst(), id: \.media) { progress in
                                NavigationLink(value: progress.card) {
                                    spotlightTile(progress: progress, height: 122)
                                }
                                .buttonStyle(.plain)
                            }
                        }
                        .frame(maxWidth: .infinity)
                    }
                }
                .padding(.horizontal, gutter)
            }
        }
    }

    private func spotlightTile(progress: WatchProgress, height: CGFloat) -> some View {
        ZStack(alignment: .bottomLeading) {
            ArtworkView(
                urlString: progress.posterURL,
                cache: appState.artworkCache,
                role: .poster,
                cornerRadius: LuviaMetrics.cardRadius
            )
            .frame(height: height)

            LinearGradient(
                colors: [.clear, LuviaPalette.pictureInk.opacity(0.75)],
                startPoint: .center,
                endPoint: .bottom
            )
            .clipShape(CircularRoundedRect(radius: LuviaMetrics.cardRadius))

            VStack(alignment: .leading, spacing: 3) {
                Text(progress.title)
                    .font(LuviaFonts.display(size: 16, weight: .semibold))
                    .foregroundStyle(LuviaPalette.onPicture)
                    .lineLimit(1)
                if !progress.episode.title.isEmpty {
                    Text(progress.episode.title)
                        .font(LuviaFonts.body(size: 12, weight: .medium))
                        .foregroundStyle(LuviaPalette.onPicture.opacity(0.8))
                        .lineLimit(1)
                }
            }
            .padding(14)
        }
    }
}
