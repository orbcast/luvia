import LuviaCore
import LuviaDesign
import LuviaMedia
import SwiftUI

struct DiscoverView: View {
    let appState: AppState
    let showSettingsButton: Bool

    @State private var feed: HomeFeed?
    @State private var isLoading = false
    @State private var loadError: String?
    @State private var errorHint: String?
    @State private var selectedHeroIndex = 0
    @State private var selectedWeekday = DiscoverView.currentWeekday()
    @State private var scheduleUpdates: [ScheduleUpdate] = []
    @State private var isLoadingSchedule = false
    @State private var roomTone: RoomTone = .default

    private var heroCards: [MediaCard] {
        guard let sections = feed?.sections else { return [] }
        for section in sections where !section.cards.isEmpty {
            return Array(section.cards.prefix(6))
        }
        return []
    }

    private var activeHero: MediaCard? {
        guard !heroCards.isEmpty else { return nil }
        let safeIndex = min(max(selectedHeroIndex, 0), heroCards.count - 1)
        return heroCards[safeIndex]
    }

    var body: some View {
        GeometryReader { proxy in
            let width = proxy.size.width
            let gutter = LuviaMetrics.pageGutter(for: width)
            let isNarrow = width < LuviaMetrics.narrowWidth

            ZStack {
                roomTone.swiftUIColor
                    .ignoresSafeArea()
                    .animation(LuviaMotion.roomTransition(), value: roomTone)

                ScrollView {
                    VStack(alignment: .leading, spacing: 36) {
                        if let activeSource = appState.activeSource {
                            if let hero = activeHero {
                                heroSection(hero: hero, width: width, gutter: gutter, isNarrow: isNarrow)
                            } else if isLoading {
                                heroSkeleton(gutter: gutter, isNarrow: isNarrow)
                            } else if let loadError {
                                StateNotice(
                                    icon: "alert-circle",
                                    title: appState.tr("error.discoverFailed"),
                                    message: errorHint ?? loadError,
                                    actionTitle: appState.tr("action.retry")
                                ) {
                                    Task { await loadHome(force: true) }
                                }
                                .padding(.top, 48)
                            } else {
                                StateNotice(
                                    icon: "info-circle",
                                    title: appState.tr("discover.empty")
                                )
                                .padding(.top, 48)
                            }

                            if !appState.librarySnapshot.continues.isEmpty {
                                continueWatchingSection(gutter: gutter)
                            }

                            if activeSource.hasUpdates {
                                weeklySection(gutter: gutter, width: width)
                            }

                            if let sections = feed?.sections, sections.count > 1 {
                                ForEach(sections.dropFirst(), id: \.id) { section in
                                    if !section.cards.isEmpty {
                                        shelfSection(section: section, gutter: gutter, width: width)
                                    }
                                }
                            }
                        } else {
                            StateNotice(
                                icon: "info-circle",
                                title: appState.tr("discover.noSource"),
                                message: appState.tr("discover.noSourceHint"),
                                actionTitle: appState.tr("action.openSettings")
                            ) {
                                if showSettingsButton {
                                    appState.isSettingsSheetPresented = true
                                } else {
                                    appState.selectedTab = .settings
                                }
                            }
                            .padding(.top, 64)
                        }
                    }
                    .padding(.bottom, 48)
                }
                .refreshable {
                    await loadHome(force: true)
                    await loadSchedule()
                }
            }
        }
        .navigationTitle(appState.tr("tab.discover"))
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
        .task(id: "\(appState.activeSource?.id ?? "")|\(appState.keyRevision)") {
            selectedHeroIndex = 0
            await loadHome(force: false)
            await loadSchedule()
        }
    }

    private func heroSection(hero: MediaCard, width: CGFloat, gutter: CGFloat, isNarrow: Bool) -> some View {
        let backdropURL = hero.backdropURL.isEmpty ? hero.posterURL : hero.backdropURL
        let posterURL = hero.posterURL.isEmpty ? hero.backdropURL : hero.posterURL

        return ZStack(alignment: .bottomLeading) {
            ArtworkView(
                urlString: backdropURL,
                cache: appState.artworkCache,
                role: .backdrop,
                cornerRadius: 0,
                targetSize: CGSize(width: width, height: isNarrow ? 520 : 460)
            ) { loaded in
                if hero.ref == activeHero?.ref {
                    roomTone = loaded.room
                    appState.activeRoomTone = loaded.room
                }
            }
            .frame(maxWidth: .infinity)
            .frame(height: isNarrow ? 520 : 460)
            .clipped()

            LinearGradient(
                stops: [
                    .init(color: roomTone.swiftUIColor.opacity(0.25), location: 0.0),
                    .init(color: roomTone.swiftUIColor.opacity(0.62), location: 0.55),
                    .init(color: roomTone.swiftUIColor, location: 1.0),
                ],
                startPoint: .top,
                endPoint: .bottom
            )

            VStack(alignment: .leading, spacing: 20) {
                if isNarrow {
                    VStack(alignment: .leading, spacing: 18) {
                        ArtworkView(
                            urlString: posterURL,
                            cache: appState.artworkCache,
                            role: .poster,
                            cornerRadius: LuviaMetrics.cardRadius
                        )
                        .frame(width: 112, height: 150)

                        heroCopy(hero: hero, width: width)
                    }
                } else {
                    HStack(alignment: .bottom, spacing: 28) {
                        ArtworkView(
                            urlString: posterURL,
                            cache: appState.artworkCache,
                            role: .poster,
                            cornerRadius: LuviaMetrics.cardRadius
                        )
                        .frame(width: 168, height: 224)

                        heroCopy(hero: hero, width: width)
                        Spacer(minLength: 0)
                    }
                }

                if heroCards.count > 1 {
                    HStack(spacing: 10) {
                        ForEach(heroCards.indices, id: \.self) { index in
                            let isActive = index == selectedHeroIndex
                            Button {
                                withAnimation(LuviaMotion.water) {
                                    selectedHeroIndex = index
                                }
                            } label: {
                                if isActive {
                                    BreathingDrop(color: LuviaPalette.accent)
                                        .frame(width: 14, height: 10)
                                } else {
                                    Circle()
                                        .fill(LuviaPalette.ink.opacity(0.3))
                                        .frame(width: 7, height: 7)
                                }
                            }
                            .buttonStyle(.plain)
                            .accessibilityLabel(heroCards[index].title)
                        }
                    }
                }
            }
            .padding(.horizontal, gutter)
            .padding(.top, 36)
            .padding(.bottom, 20)
        }
    }

    private func heroCopy(hero: MediaCard, width: CGFloat) -> some View {
        let titleSize = min(LuviaMetrics.pageTitleSize(for: width), 56)
        let isFollowed = appState.isFollowing(hero.ref)

        return VStack(alignment: .leading, spacing: 10) {
            Text(hero.title)
                .font(LuviaFonts.display(size: titleSize, weight: .bold))
                .tracking(LuviaFonts.tightTracking(for: titleSize))
                .foregroundStyle(LuviaPalette.ink)
                .lineLimit(2)

            HStack(spacing: 10) {
                if hero.year > 0 {
                    Text(String(hero.year)).monospacedDigit()
                }
                if !hero.area.isEmpty {
                    Text(hero.area)
                }
                if !hero.remarks.isEmpty {
                    Text(hero.remarks)
                }
            }
            .font(LuviaFonts.body(size: 14, weight: .medium))
            .foregroundStyle(LuviaPalette.ink.opacity(0.72))

            if !hero.overview.isEmpty {
                Text(hero.overview)
                    .font(LuviaFonts.body(size: 14, weight: .regular))
                    .foregroundStyle(LuviaPalette.ink.opacity(0.76))
                    .lineLimit(2)
                    .frame(maxWidth: 520, alignment: .leading)
            }

            HStack(spacing: 12) {
                NavigationLink(value: hero) {
                    HStack(spacing: 8) {
                        LuviaIcon("player-play-filled", size: 14)
                        Text(appState.tr("action.details"))
                            .font(LuviaFonts.body(size: 15, weight: .semibold))
                    }
                    .foregroundStyle(LuviaPalette.accentOn)
                    .padding(.horizontal, 20)
                    .padding(.vertical, 11)
                    .background {
                        CircularRoundedRect(radius: 999)
                            .fill(LuviaPalette.accent)
                    }
                }
                .buttonStyle(.plain)

                Button {
                    Task { await appState.toggleFollow(card: hero) }
                } label: {
                    HStack(spacing: 6) {
                        LuviaIcon(isFollowed ? "bookmark-filled" : "bookmark", size: 16)
                        Text(appState.tr(isFollowed ? "action.following" : "action.follow"))
                            .font(LuviaFonts.body(size: 15, weight: .medium))
                    }
                    .foregroundStyle(LuviaPalette.ink)
                    .padding(.horizontal, 16)
                    .padding(.vertical, 11)
                    .background {
                        CircularRoundedRect(radius: 999)
                            .fill(LuviaPalette.glass)
                    }
                }
                .buttonStyle(.plain)
            }
            .padding(.top, 4)
        }
    }

    private func heroSkeleton(gutter: CGFloat, isNarrow: Bool) -> some View {
        VStack(alignment: .leading, spacing: 18) {
            if isNarrow {
                GhostBlock(cornerRadius: LuviaMetrics.cardRadius)
                    .frame(width: 112, height: 150)
                GhostWords(maxWidth: 240, lineHeight: 36)
                GhostWords(maxWidth: 160, lineHeight: 16)
            } else {
                HStack(alignment: .bottom, spacing: 28) {
                    GhostBlock(cornerRadius: LuviaMetrics.cardRadius)
                        .frame(width: 168, height: 224)
                    VStack(alignment: .leading, spacing: 12) {
                        GhostWords(maxWidth: 320, lineHeight: 42)
                        GhostWords(maxWidth: 180, lineHeight: 16)
                        GhostWords(maxWidth: 420, lineHeight: 16)
                    }
                }
            }
        }
        .padding(.horizontal, gutter)
        .padding(.top, 64)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func continueWatchingSection(gutter: CGFloat) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(appState.tr("discover.continueWatching"))
                .font(LuviaFonts.display(size: 22, weight: .semibold))
                .foregroundStyle(LuviaPalette.ink)
                .padding(.horizontal, gutter)

            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: LuviaMetrics.posterSpacing) {
                    ForEach(appState.librarySnapshot.continues.prefix(12), id: \.media) { item in
                        NavigationLink(value: item.card) {
                            MediaPosterTile(
                                card: item.card,
                                cache: appState.artworkCache,
                                footnote: item.episode.title.isEmpty ? nil : item.episode.title
                            )
                            .frame(width: 148)
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal, gutter)
            }
        }
    }

    private func weeklySection(gutter: CGFloat, width: CGFloat) -> some View {
        let options = (1...7).map { day in
            WordSwitch<Int>.Option(id: day, title: appState.tr("weekday.\(day)"))
        }
        let columns = Array(
            repeating: GridItem(.flexible(), spacing: LuviaMetrics.posterSpacing, alignment: .top),
            count: LuviaMetrics.posterColumns(for: width)
        )

        return VStack(alignment: .leading, spacing: 16) {
            Text(appState.tr("discover.thisWeek"))
                .font(LuviaFonts.display(size: 22, weight: .semibold))
                .foregroundStyle(LuviaPalette.ink)
                .padding(.horizontal, gutter)

            WordSwitch(options: options, selection: $selectedWeekday)
                .padding(.horizontal, gutter)
                .onChange(of: selectedWeekday) { _, _ in
                    Task { await loadSchedule() }
                }

            if isLoadingSchedule {
                LazyVGrid(columns: columns, spacing: LuviaMetrics.posterRowSpacing) {
                    ForEach(0..<min(columns.count, 4), id: \.self) { _ in
                        GhostPosterCard()
                    }
                }
                .padding(.horizontal, gutter)
            } else if scheduleUpdates.isEmpty {
                Text(appState.tr("discover.emptyWeek"))
                    .font(LuviaFonts.body(size: 14, weight: .regular))
                    .foregroundStyle(LuviaPalette.ink.opacity(0.6))
                    .padding(.horizontal, gutter)
            } else {
                LazyVGrid(columns: columns, spacing: LuviaMetrics.posterRowSpacing) {
                    ForEach(scheduleUpdates.prefix(12), id: \.card.ref) { entry in
                        NavigationLink(value: entry.card) {
                            MediaPosterTile(
                                card: entry.card,
                                cache: appState.artworkCache,
                                footnote: entry.note.isEmpty ? nil : entry.note
                            )
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal, gutter)
            }
        }
    }

    private func shelfSection(section: HomeSection, gutter: CGFloat, width: CGFloat) -> some View {
        let columns = Array(
            repeating: GridItem(.flexible(), spacing: LuviaMetrics.posterSpacing, alignment: .top),
            count: LuviaMetrics.posterColumns(for: width)
        )

        return VStack(alignment: .leading, spacing: 16) {
            HStack(alignment: .firstTextBaseline) {
                Text(section.title)
                    .font(LuviaFonts.display(size: 22, weight: .semibold))
                    .foregroundStyle(LuviaPalette.ink)
                Spacer(minLength: 0)
                Button(appState.tr("action.viewAll")) {
                    appState.selectedTab = .library
                }
                .font(LuviaFonts.body(size: 14, weight: .medium))
                .foregroundStyle(LuviaPalette.ink.opacity(0.62))
                .buttonStyle(.plain)
            }
            .padding(.horizontal, gutter)

            LazyVGrid(columns: columns, spacing: LuviaMetrics.posterRowSpacing) {
                ForEach(section.cards, id: \.ref) { card in
                    NavigationLink(value: card) {
                        MediaPosterTile(card: card, cache: appState.artworkCache)
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, gutter)
        }
    }

    private func loadHome(force: Bool) async {
        guard let source = appState.activeSource else {
            feed = nil
            loadError = nil
            errorHint = nil
            return
        }
        if !force && feed != nil && !isLoading {
            return
        }
        isLoading = true
        loadError = nil
        errorHint = nil
        do {
            let result = try await source.home()
            guard !Task.isCancelled else { return }
            feed = result
            selectedHeroIndex = 0
        } catch {
            guard !Task.isCancelled else { return }
            if feed == nil {
                loadError = String(describing: error)
                errorHint = appState.errorHint(for: error)
            }
        }
        isLoading = false
    }

    private func loadSchedule() async {
        guard let source = appState.activeSource, source.hasUpdates else {
            scheduleUpdates = []
            return
        }
        isLoadingSchedule = true
        do {
            let items = try await source.updates(day: ScheduleDay(weekday: selectedWeekday))
            guard !Task.isCancelled else { return }
            scheduleUpdates = items
        } catch {
            guard !Task.isCancelled else { return }
            scheduleUpdates = []
        }
        isLoadingSchedule = false
    }

    private static func currentWeekday() -> Int {
        let appleWeekday = Calendar.current.component(.weekday, from: Date())
        return appleWeekday == 1 ? 7 : appleWeekday - 1
    }
}
