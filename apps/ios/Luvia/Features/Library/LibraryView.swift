import LuviaCore
import LuviaDesign
import SwiftUI

enum LibraryCategory: String, CaseIterable, Identifiable, Hashable, Sendable {
    case all
    case movie
    case series
    case anime
    case variety

    var id: String { rawValue }

    var mediaKind: MediaKind? {
        switch self {
        case .all: return nil
        case .movie: return .movie
        case .series: return .series
        case .anime: return .anime
        case .variety: return .variety
        }
    }

    var titleKey: String {
        "category.\(rawValue)"
    }
}

struct LibraryView: View {
    let appState: AppState
    let showSettingsButton: Bool

    @State private var category: LibraryCategory = .all
    @State private var isListMode = false
    @State private var cards: [MediaCard] = []
    @State private var currentPage = 1
    @State private var hasMore = false
    @State private var isLoading = false
    @State private var isLoadingMore = false
    @State private var loadError: String?
    @State private var errorHint: String?

    var body: some View {
        GeometryReader { proxy in
            let width = proxy.size.width
            let gutter = LuviaMetrics.pageGutter(for: width)
            let columns = Array(
                repeating: GridItem(.flexible(), spacing: LuviaMetrics.posterSpacing, alignment: .top),
                count: LuviaMetrics.posterColumns(for: width)
            )
            let options = LibraryCategory.allCases.map { item in
                WordSwitch<LibraryCategory>.Option(id: item, title: appState.tr(item.titleKey))
            }

            ScrollView {
                VStack(alignment: .leading, spacing: 24) {
                    HStack(alignment: .center) {
                        Text(appState.tr("tab.library"))
                            .font(LuviaFonts.display(size: min(LuviaMetrics.pageTitleSize(for: width), 44), weight: .bold))
                            .tracking(LuviaFonts.tightTracking(for: min(LuviaMetrics.pageTitleSize(for: width), 44)))
                            .foregroundStyle(LuviaPalette.ink)

                        Spacer(minLength: 0)

                        Button {
                            withAnimation(LuviaMotion.fade(duration: LuviaMotion.tabSwap)) {
                                isListMode.toggle()
                            }
                        } label: {
                            LuviaIcon(
                                isListMode ? "layout-grid" : "list",
                                size: 20,
                                label: appState.tr(isListMode ? "action.gridView" : "action.listView")
                            )
                            .foregroundStyle(LuviaPalette.ink)
                            .frame(width: 38, height: 38)
                            .background {
                                CircularRoundedRect(radius: 10)
                                    .fill(LuviaPalette.veil)
                            }
                        }
                        .buttonStyle(.plain)
                    }
                    .padding(.horizontal, gutter)

                    WordSwitch(options: options, selection: $category)
                        .padding(.horizontal, gutter)

                    if isLoading && cards.isEmpty {
                        LazyVGrid(columns: columns, spacing: LuviaMetrics.posterRowSpacing) {
                            ForEach(0..<8, id: \.self) { _ in
                                GhostPosterCard()
                            }
                        }
                        .padding(.horizontal, gutter)
                    } else if let loadError, cards.isEmpty {
                        StateNotice(
                            icon: "alert-circle",
                            title: appState.tr("error.libraryFailed"),
                            message: errorHint ?? loadError,
                            actionTitle: appState.tr("action.retry")
                        ) {
                            Task { await reload() }
                        }
                    } else if cards.isEmpty {
                        StateNotice(
                            icon: "info-circle",
                            title: appState.tr("library.empty")
                        )
                    } else {
                        if isListMode {
                            LazyVStack(spacing: 4) {
                                ForEach(cards, id: \.ref) { card in
                                    NavigationLink(value: card) {
                                        MediaListRow(card: card, cache: appState.artworkCache)
                                    }
                                    .buttonStyle(.plain)
                                    .onAppear {
                                        triggerPaginationIfNeeded(for: card)
                                    }
                                }
                            }
                            .padding(.horizontal, gutter)
                        } else {
                            LazyVGrid(columns: columns, spacing: LuviaMetrics.posterRowSpacing) {
                                ForEach(cards, id: \.ref) { card in
                                    NavigationLink(value: card) {
                                        MediaPosterTile(card: card, cache: appState.artworkCache)
                                    }
                                    .buttonStyle(.plain)
                                    .onAppear {
                                        triggerPaginationIfNeeded(for: card)
                                    }
                                }
                            }
                            .padding(.horizontal, gutter)
                        }

                        if hasMore {
                            HStack {
                                Spacer()
                                if isLoadingMore {
                                    HStack(spacing: 10) {
                                        BreathingDrop(color: LuviaPalette.accent)
                                            .frame(width: 16, height: 12)
                                        Text(appState.tr("library.loadingMore"))
                                            .font(LuviaFonts.body(size: 14, weight: .medium))
                                            .foregroundStyle(LuviaPalette.ink.opacity(0.65))
                                    }
                                } else {
                                    Button(appState.tr("action.loadMore")) {
                                        Task { await loadNextPage() }
                                    }
                                    .font(LuviaFonts.body(size: 14, weight: .semibold))
                                    .foregroundStyle(LuviaPalette.ink)
                                    .padding(.horizontal, 18)
                                    .padding(.vertical, 10)
                                    .background {
                                        CircularRoundedRect(radius: 999)
                                            .fill(LuviaPalette.veilStrong)
                                    }
                                    .buttonStyle(.plain)
                                }
                                Spacer()
                            }
                            .padding(.vertical, 12)
                        }
                    }
                }
                .padding(.top, 16)
                .padding(.bottom, 48)
            }
            .background(LuviaPalette.ground.ignoresSafeArea())
            .refreshable {
                await reload()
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
        .task(id: "\(appState.activeSource?.id ?? "")|\(category.rawValue)|\(appState.keyRevision)") {
            await reload()
        }
    }

    private func reload() async {
        guard let source = appState.activeSource else {
            cards = []
            hasMore = false
            loadError = nil
            errorHint = nil
            return
        }
        isLoading = true
        loadError = nil
        errorHint = nil
        currentPage = 1
        do {
            let page = try await source.list(ListQuery(kind: category.mediaKind, page: 1))
            guard !Task.isCancelled else { return }
            cards = page.cards
            hasMore = page.hasMore
            currentPage = page.page
        } catch {
            guard !Task.isCancelled else { return }
            cards = []
            hasMore = false
            loadError = String(describing: error)
            errorHint = appState.errorHint(for: error)
        }
        isLoading = false
    }

    private func triggerPaginationIfNeeded(for card: MediaCard) {
        guard hasMore, !isLoadingMore, card.ref == cards.last?.ref else { return }
        Task { await loadNextPage() }
    }

    private func loadNextPage() async {
        guard let source = appState.activeSource, hasMore, !isLoadingMore else { return }
        isLoadingMore = true
        let nextPage = currentPage + 1
        do {
            let page = try await source.list(ListQuery(kind: category.mediaKind, page: nextPage))
            guard !Task.isCancelled else { return }
            var seen = Set(cards.map(\.ref))
            let newItems = page.cards.filter { seen.insert($0.ref).inserted }
            cards.append(contentsOf: newItems)
            currentPage = page.page
            hasMore = page.hasMore && !newItems.isEmpty
        } catch {
            guard !Task.isCancelled else { return }
        }
        isLoadingMore = false
    }
}
