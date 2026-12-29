import LuviaCore
import LuviaDesign
import SwiftUI

struct SearchView: View {
    let appState: AppState
    let showSettingsButton: Bool

    private static let shelfOrder: [MediaKind] = [.series, .movie, .anime, .variety]

    @State private var queryText = ""
    @State private var submittedKeyword = ""
    @State private var allResults: [MediaCard] = []
    @State private var selectedKind: MediaKind? = nil
    @State private var filteredResults: [MediaCard] = []
    @State private var currentPage = 1
    @State private var hasMore = false
    @State private var isSearching = false
    @State private var isLoadingMore = false
    @State private var searchError: String?
    @State private var errorHint: String?
    @State private var debounceTask: Task<Void, Never>?
    @FocusState private var isInputFocused: Bool

    private var availableShelves: [(kind: MediaKind, count: Int)] {
        Self.shelfOrder.compactMap { kind in
            let count = allResults.filter { $0.kind == kind }.count
            return count > 0 ? (kind, count) : nil
        }
    }

    var body: some View {
        GeometryReader { proxy in
            let width = proxy.size.width
            let gutter = LuviaMetrics.pageGutter(for: width)
            let columns = Array(
                repeating: GridItem(.flexible(), spacing: LuviaMetrics.posterSpacing, alignment: .top),
                count: LuviaMetrics.posterColumns(for: width)
            )

            ScrollView {
                VStack(alignment: .leading, spacing: 28) {
                    inputRow
                        .padding(.horizontal, gutter)
                        .padding(.top, 16)

                    if trimmedQuery.isEmpty {
                        idleContent(gutter: gutter, columns: columns)
                    } else if isSearching && filteredResults.isEmpty && allResults.isEmpty {
                        loadingState(gutter: gutter)
                    } else if let searchError, filteredResults.isEmpty && allResults.isEmpty {
                        StateNotice(
                            icon: "alert-circle",
                            title: appState.tr("error.searchFailed"),
                            message: errorHint ?? searchError,
                            actionTitle: appState.tr("action.retry")
                        ) {
                            Task { await performSearch(keyword: trimmedQuery, kind: selectedKind) }
                        }
                    } else if !submittedKeyword.isEmpty && displayedResults.isEmpty && !isSearching {
                        emptyResultState(gutter: gutter)
                    } else {
                        resultsContent(gutter: gutter, columns: columns)
                    }
                }
                .padding(.bottom, 48)
            }
            .background(LuviaPalette.ground.ignoresSafeArea())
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
        .onChange(of: queryText) { _, newValue in
            scheduleDebouncedSearch(for: newValue)
        }
        .onDisappear {
            debounceTask?.cancel()
        }
    }

    private var trimmedQuery: String {
        queryText.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private var displayedResults: [MediaCard] {
        let base = selectedKind == nil ? allResults : filteredResults
        return base.sorted { lhs, rhs in
            if lhs.year != rhs.year {
                return lhs.year > rhs.year
            }
            return lhs.title < rhs.title
        }
    }

    private var inputRow: some View {
        HStack(spacing: 14) {
            LuviaIcon("search", size: 24)
                .foregroundStyle(LuviaPalette.ink.opacity(0.6))

            TextField(appState.tr("search.placeholder"), text: $queryText)
                .font(LuviaFonts.display(size: 26, weight: .semibold))
                .foregroundStyle(LuviaPalette.ink)
                .submitLabel(.search)
                .autocorrectionDisabled()
                .textInputAutocapitalization(.never)
                .focused($isInputFocused)
                .onSubmit {
                    debounceTask?.cancel()
                    Task { await performSearch(keyword: trimmedQuery, kind: nil) }
                }

            if !queryText.isEmpty {
                Button {
                    debounceTask?.cancel()
                    queryText = ""
                    submittedKeyword = ""
                    allResults = []
                    filteredResults = []
                    selectedKind = nil
                    searchError = nil
                    errorHint = nil
                    isInputFocused = true
                } label: {
                    LuviaIcon("x", size: 20, label: appState.tr("search.clear"))
                        .foregroundStyle(LuviaPalette.ink.opacity(0.65))
                        .frame(width: 34, height: 34)
                        .background {
                            Circle().fill(LuviaPalette.veil)
                        }
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.vertical, 6)
        .contentShape(Rectangle())
        .onTapGesture {
            isInputFocused = true
        }
    }

    private func idleContent(gutter: CGFloat, columns: [GridItem]) -> some View {
        VStack(alignment: .leading, spacing: 28) {
            if !appState.searchHistory.isEmpty {
                VStack(alignment: .leading, spacing: 14) {
                    Text(appState.tr("search.recent"))
                        .font(LuviaFonts.display(size: 18, weight: .semibold))
                        .foregroundStyle(LuviaPalette.ink)
                        .padding(.horizontal, gutter)

                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 12) {
                            ForEach(appState.searchHistory.prefix(5)) { entry in
                                Button {
                                    queryText = entry.keyword
                                    debounceTask?.cancel()
                                    Task { await performSearch(keyword: entry.keyword, kind: nil) }
                                } label: {
                                    HStack(spacing: 10) {
                                        if !entry.posterURL.isEmpty {
                                            ArtworkView(
                                                urlString: entry.posterURL,
                                                cache: appState.artworkCache,
                                                role: .poster,
                                                cornerRadius: 8
                                            )
                                            .frame(width: 30, height: 40)
                                        }
                                        VStack(alignment: .leading, spacing: 2) {
                                            Text(entry.keyword)
                                                .font(LuviaFonts.body(size: 14, weight: .semibold))
                                                .foregroundStyle(LuviaPalette.ink)
                                            Text(appState.tr("search.resultCount", entry.count))
                                                .font(LuviaFonts.body(size: 11, weight: .regular))
                                                .monospacedDigit()
                                                .foregroundStyle(LuviaPalette.ink.opacity(0.6))
                                        }
                                    }
                                    .padding(.horizontal, 12)
                                    .padding(.vertical, 8)
                                    .background {
                                        CircularRoundedRect(radius: 12)
                                            .fill(LuviaPalette.veil)
                                    }
                                }
                                .buttonStyle(.plain)
                            }
                        }
                        .padding(.horizontal, gutter)
                    }
                }
            }

            if !appState.librarySnapshot.follows.isEmpty {
                VStack(alignment: .leading, spacing: 14) {
                    Text(appState.tr("search.following"))
                        .font(LuviaFonts.display(size: 18, weight: .semibold))
                        .foregroundStyle(LuviaPalette.ink)
                        .padding(.horizontal, gutter)

                    LazyVGrid(columns: columns, spacing: LuviaMetrics.posterRowSpacing) {
                        ForEach(appState.librarySnapshot.follows.prefix(12), id: \.media) { entry in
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

    private func loadingState(gutter: CGFloat) -> some View {
        HStack(spacing: 12) {
            BreathingDrop(color: LuviaPalette.accent)
                .frame(width: 18, height: 14)
            Text(appState.tr("search.loading"))
                .font(LuviaFonts.body(size: 15, weight: .medium))
                .foregroundStyle(LuviaPalette.ink.opacity(0.7))
        }
        .padding(.horizontal, gutter)
        .padding(.top, 24)
    }

    private func emptyResultState(gutter: CGFloat) -> some View {
        VStack(spacing: 20) {
            StateNotice(
                icon: "search",
                title: appState.tr("search.noResults", submittedKeyword),
                message: appState.tr("search.noResultsHint")
            )

            HStack(spacing: 12) {
                Button(appState.tr("search.browseLibrary")) {
                    appState.browseLibraryFromSearch()
                }
                .font(LuviaFonts.body(size: 14, weight: .semibold))
                .foregroundStyle(LuviaPalette.inkOn)
                .padding(.horizontal, 18)
                .padding(.vertical, 10)
                .background {
                    CircularRoundedRect(radius: 999).fill(LuviaPalette.ink)
                }
                .buttonStyle(.plain)

                Button(appState.tr("action.retry")) {
                    Task { await performSearch(keyword: submittedKeyword, kind: selectedKind) }
                }
                .font(LuviaFonts.body(size: 14, weight: .medium))
                .foregroundStyle(LuviaPalette.ink)
                .padding(.horizontal, 18)
                .padding(.vertical, 10)
                .background {
                    CircularRoundedRect(radius: 999).fill(LuviaPalette.veilStrong)
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.horizontal, gutter)
    }

    private func resultsContent(gutter: CGFloat, columns: [GridItem]) -> some View {
        VStack(alignment: .leading, spacing: 20) {
            if !availableShelves.isEmpty {
                let options: [WordSwitch<MediaKind?>.Option] =
                    [WordSwitch<MediaKind?>.Option(id: nil, title: appState.tr("category.all"), count: allResults.count)] +
                    availableShelves.map { shelf in
                        WordSwitch<MediaKind?>.Option(
                            id: shelf.kind,
                            title: appState.tr("category.\(shelf.kind.rawValue)"),
                            count: shelf.count
                        )
                    }

                WordSwitch(options: options, selection: $selectedKind)
                    .padding(.horizontal, gutter)
                    .onChange(of: selectedKind) { _, newKind in
                        guard !submittedKeyword.isEmpty else { return }
                        if let newKind {
                            Task { await performSearch(keyword: submittedKeyword, kind: newKind) }
                        } else {
                            filteredResults = allResults
                        }
                    }
            }

            LazyVGrid(columns: columns, spacing: LuviaMetrics.posterRowSpacing) {
                ForEach(displayedResults, id: \.ref) { card in
                    NavigationLink(value: card) {
                        MediaPosterTile(
                            card: card,
                            cache: appState.artworkCache,
                            highlightKeyword: submittedKeyword
                        )
                    }
                    .buttonStyle(.plain)
                    .onAppear {
                        if hasMore && !isLoadingMore && card.ref == displayedResults.last?.ref {
                            Task { await loadMoreResults() }
                        }
                    }
                }
            }
            .padding(.horizontal, gutter)

            if isLoadingMore {
                HStack {
                    Spacer()
                    BreathingDrop(color: LuviaPalette.accent)
                        .frame(width: 16, height: 12)
                    Spacer()
                }
            }
        }
    }

    private func scheduleDebouncedSearch(for text: String) {
        debounceTask?.cancel()
        let keyword = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !keyword.isEmpty else {
            submittedKeyword = ""
            allResults = []
            filteredResults = []
            selectedKind = nil
            searchError = nil
            errorHint = nil
            return
        }
        debounceTask = Task {
            try? await Task.sleep(nanoseconds: 300_000_000)
            guard !Task.isCancelled else { return }
            await performSearch(keyword: keyword, kind: nil)
        }
    }

    private func performSearch(keyword: String, kind: MediaKind?) async {
        guard !keyword.isEmpty, let source = appState.activeSource else { return }
        isSearching = true
        searchError = nil
        errorHint = nil
        submittedKeyword = keyword
        currentPage = 1
        do {
            let page = try await source.list(ListQuery(keyword: keyword, kind: kind, page: 1))
            guard !Task.isCancelled else { return }
            if kind == nil {
                allResults = page.cards
                selectedKind = nil
                filteredResults = page.cards
                appState.recordSearchHistory(
                    keyword: keyword,
                    posterURL: page.cards.first?.posterURL ?? "",
                    count: page.cards.count
                )
            } else {
                filteredResults = page.cards
            }
            currentPage = page.page
            hasMore = page.hasMore
        } catch {
            guard !Task.isCancelled else { return }
            searchError = String(describing: error)
            errorHint = appState.errorHint(for: error)
        }
        isSearching = false
    }

    private func loadMoreResults() async {
        guard let source = appState.activeSource, hasMore, !isLoadingMore else { return }
        isLoadingMore = true
        do {
            let page = try await source.list(ListQuery(keyword: submittedKeyword, kind: selectedKind, page: currentPage + 1))
            guard !Task.isCancelled else { return }
            if selectedKind == nil {
                var seen = Set(allResults.map(\.ref))
                let fresh = page.cards.filter { seen.insert($0.ref).inserted }
                allResults.append(contentsOf: fresh)
                filteredResults = allResults
                hasMore = page.hasMore && !fresh.isEmpty
            } else {
                var seen = Set(filteredResults.map(\.ref))
                let fresh = page.cards.filter { seen.insert($0.ref).inserted }
                filteredResults.append(contentsOf: fresh)
                hasMore = page.hasMore && !fresh.isEmpty
            }
            currentPage = page.page
        } catch {
            guard !Task.isCancelled else { return }
        }
        isLoadingMore = false
    }
}
