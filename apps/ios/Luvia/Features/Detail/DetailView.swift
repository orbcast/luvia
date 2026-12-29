import LuviaCore
import LuviaDesign
import LuviaMedia
import SwiftUI

/// Full `Title page` matching root `DESIGN.md` and desktop `internal/detail/`.
/// Renders known card metadata immediately, holds the header steady while details load,
/// and animates the episodes and footer upward by 14pt on arrival.
struct DetailView: View {
    @State private var model: DetailViewModel
    @State private var roomTone: RoomTone = .default
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Namespace private var episodeDropSpace

    private let appState: AppState

    init(card: MediaCard, appState: AppState) {
        self.appState = appState
        self._model = State(initialValue: DetailViewModel(card: card, appState: appState))
    }

    var body: some View {
        GeometryReader { proxy in
            let width = proxy.size.width
            let gutter = LuviaMetrics.pageGutter(for: width)
            let isNarrow = width < LuviaMetrics.narrowWidth
            let isStackedFooter = width < LuviaMetrics.compactWidth

            ZStack {
                roomTone.swiftUIColor
                    .ignoresSafeArea()
                    .animation(LuviaMotion.roomTransition(), value: roomTone)

                ScrollView {
                    ZStack(alignment: .top) {
                        backdropStill(width: width, isNarrow: isNarrow)

                        VStack(alignment: .leading, spacing: 0) {
                            headerSection(width: width, isNarrow: isNarrow)

                            Group {
                                if let errorMessage = model.errorMessage {
                                    StateNotice(
                                        icon: "alert-circle",
                                        title: appState.tr("detail.loadFailed"),
                                        message: model.errorHint ?? errorMessage,
                                        actionTitle: appState.tr("action.retry")
                                    ) {
                                        model.retry()
                                    }
                                    .padding(.top, 36)
                                } else if model.isLoading {
                                    loadingBodySkeleton(width: width, isNarrow: isNarrow)
                                        .padding(.top, 40)
                                } else {
                                    loadedBody(width: width, isNarrow: isNarrow, isStackedFooter: isStackedFooter)
                                        .transition(bodyArrivalTransition)
                                }
                            }
                            .animation(
                                reduceMotion ? nil : .timingCurve(0, 0, 0.58, 1, duration: LuviaMotion.detailIn),
                                value: model.isLoading
                            )
                        }
                        .padding(.horizontal, gutter)
                        .padding(.top, isNarrow ? 28 : 48)
                        .padding(.bottom, 64)
                    }
                }
                .refreshable {
                    model.load()
                }
            }
        }
        .navigationTitle(model.detail.title.isEmpty ? model.card.title : model.detail.title)
        .navigationBarTitleDisplayMode(.inline)
        .sheet(item: $model.pendingPlayback) { playback in
            PlaybackEntrySheet(playback: playback, appState: appState)
                .presentationDetents([.medium])
                .presentationDragIndicator(.visible)
        }
        .onAppear {
            model.startIfNeeded()
        }
        .onDisappear {
            model.cancel()
        }
    }

    private var bodyArrivalTransition: AnyTransition {
        if reduceMotion {
            return .opacity
        }
        return .asymmetric(
            insertion: .opacity.combined(with: .offset(y: 14)),
            removal: .opacity
        )
    }

    // MARK: - Backdrop Still

    @ViewBuilder
    private func backdropStill(width: CGFloat, isNarrow: Bool) -> some View {
        let backdropURL = resolvedBackdropURL
        let height: CGFloat = isNarrow ? 440 : 560

        if !backdropURL.isEmpty {
            ZStack {
                ArtworkView(
                    urlString: backdropURL,
                    cache: appState.artworkCache,
                    role: .backdrop,
                    cornerRadius: 0,
                    targetSize: CGSize(width: width, height: height)
                ) { loaded in
                    roomTone = loaded.room
                    appState.activeRoomTone = loaded.room
                }
                .frame(width: width, height: height)
                .clipped()

                LinearGradient(
                    stops: [
                        .init(color: roomTone.swiftUIColor.opacity(0.28), location: 0.0),
                        .init(color: roomTone.swiftUIColor.opacity(0.66), location: 0.42),
                        .init(color: roomTone.swiftUIColor, location: 0.78),
                    ],
                    startPoint: .top,
                    endPoint: .bottom
                )
            }
            .frame(width: width, height: height)
            .allowsHitTesting(false)
            .accessibilityHidden(true)
        }
    }

    private var resolvedBackdropURL: String {
        if !model.detail.backdropURL.isEmpty {
            return model.detail.backdropURL
        }
        if !model.isLoading && !model.detail.posterURL.isEmpty {
            return model.detail.posterURL
        }
        return ""
    }

    // MARK: - Header

    private func headerSection(width: CGFloat, isNarrow: Bool) -> some View {
        let coverWidth: CGFloat = isNarrow ? 132 : (width < LuviaMetrics.compactWidth ? 188 : 232)
        let coverHeight = coverWidth / LuviaMetrics.posterAspectRatio
        let posterURL = model.detail.posterURL.isEmpty ? model.detail.backdropURL : model.detail.posterURL

        return Group {
            if isNarrow {
                VStack(alignment: .leading, spacing: 20) {
                    posterButton(url: posterURL, width: coverWidth, height: coverHeight)
                    headerWords(titleSize: headerTitleSize(width: width, coverWidth: coverWidth, isNarrow: true))
                }
            } else {
                HStack(alignment: .bottom, spacing: 36) {
                    posterButton(url: posterURL, width: coverWidth, height: coverHeight)
                    headerWords(titleSize: headerTitleSize(width: width, coverWidth: coverWidth, isNarrow: false))
                    Spacer(minLength: 0)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func headerTitleSize(width: CGFloat, coverWidth: CGFloat, isNarrow: Bool) -> CGFloat {
        let gutter = LuviaMetrics.pageGutter(for: width)
        let available = isNarrow
            ? max(width - 2 * gutter, 200)
            : max(width - 2 * gutter - coverWidth - 36, 260)
        if available < 420 { return 34 }
        if available < 620 { return 48 }
        return 64
    }

    private func posterButton(url: String, width: CGFloat, height: CGFloat) -> some View {
        Button {
            if model.canPlay {
                model.playSelected()
            }
        } label: {
            ArtworkView(
                urlString: url,
                cache: appState.artworkCache,
                role: .poster,
                cornerRadius: LuviaMetrics.cardRadius
            ) { loaded in
                if model.detail.backdropURL.isEmpty {
                    roomTone = loaded.room
                    appState.activeRoomTone = loaded.room
                }
            }
            .frame(width: width, height: height)
        }
        .buttonStyle(.plain)
        .disabled(!model.canPlay)
        .accessibilityLabel(appState.tr("action.playNow"))
    }

    private func headerWords(titleSize: CGFloat) -> some View {
        let detail = model.detail
        let facts = factsLine(for: detail)

        return VStack(alignment: .leading, spacing: 12) {
            Text(detail.title.isEmpty ? model.card.title : detail.title)
                .font(LuviaFonts.display(size: titleSize, weight: .bold))
                .tracking(LuviaFonts.tightTracking(for: titleSize))
                .foregroundStyle(LuviaPalette.ink)
                .lineLimit(2)
                .minimumScaleFactor(0.7)

            if !facts.isEmpty {
                Text(facts)
                    .font(LuviaFonts.body(size: 14, weight: .medium))
                    .foregroundStyle(LuviaPalette.ink.opacity(0.78))
                    .monospacedDigit()
            } else if model.isLoading {
                GhostWords(maxWidth: 220, lineHeight: 18)
            }

            if !detail.overview.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    Text(detail.overview)
                        .font(LuviaFonts.body(size: 15, weight: .regular))
                        .foregroundStyle(LuviaPalette.ink.opacity(0.84))
                        .lineSpacing(4)
                        .lineLimit(model.isOverviewExpanded ? nil : 2)

                    Button {
                        withAnimation(reduceMotion ? nil : LuviaMotion.fade(duration: LuviaMotion.quick)) {
                            model.isOverviewExpanded.toggle()
                        }
                    } label: {
                        Text(appState.tr(model.isOverviewExpanded ? "action.collapse" : "action.expand"))
                            .font(LuviaFonts.body(size: 13, weight: .semibold))
                            .foregroundStyle(LuviaPalette.accent)
                    }
                    .buttonStyle(.plain)
                }
                .frame(maxWidth: 680, alignment: .leading)
            } else if model.isLoading {
                VStack(alignment: .leading, spacing: 4) {
                    GhostWords(maxWidth: 420, lineHeight: 18)
                    GhostWords(maxWidth: 280, lineHeight: 18)
                }
            }

            actionButtons
                .padding(.top, 4)

            if model.hasMatchingProgress, let ep = model.selectedEpisode {
                Text(resumeNotice(episode: ep, clock: model.resumeClock))
                    .font(LuviaFonts.body(size: 13, weight: .medium))
                    .foregroundStyle(LuviaPalette.ink.opacity(0.68))
                    .monospacedDigit()
            }
        }
    }

    private var actionButtons: some View {
        let isFollowed = model.isFollowed

        return HStack(spacing: 12) {
            Button {
                model.playSelected()
            } label: {
                HStack(spacing: 8) {
                    LuviaIcon("player-play-filled", size: 15)
                    Text(appState.tr(model.hasMatchingProgress ? "action.continuePlay" : "action.playNow"))
                        .font(LuviaFonts.body(size: 15, weight: .semibold))
                }
                .foregroundStyle(LuviaPalette.accentOn)
                .padding(.horizontal, 22)
                .padding(.vertical, 12)
                .background {
                    CircularRoundedRect(radius: 999)
                        .fill(LuviaPalette.accent)
                }
            }
            .buttonStyle(.plain)
            .disabled(!model.canPlay)
            .opacity(model.canPlay ? 1.0 : 0.45)

            Button {
                Task { await model.toggleFollow() }
            } label: {
                HStack(spacing: 6) {
                    LuviaIcon(isFollowed ? "bookmark-filled" : "bookmark", size: 16)
                    Text(appState.tr(isFollowed ? "action.following" : "action.follow"))
                        .font(LuviaFonts.body(size: 15, weight: .medium))
                }
                .foregroundStyle(LuviaPalette.ink)
                .padding(.horizontal, 18)
                .padding(.vertical, 12)
                .background {
                    CircularRoundedRect(radius: 999)
                        .fill(LuviaPalette.glass)
                }
            }
            .buttonStyle(.plain)
        }
    }

    // MARK: - Loading Ghost Body

    private func loadingBodySkeleton(width: CGFloat, isNarrow: Bool) -> some View {
        let cellCount = isNarrow ? 8 : 12
        let colCount = isNarrow ? 4 : 6
        let columns = Array(repeating: GridItem(.flexible(), spacing: 12), count: colCount)

        return VStack(alignment: .leading, spacing: 24) {
            HStack(spacing: 14) {
                GhostWords(maxWidth: 96, lineHeight: 28)
                GhostWords(maxWidth: 56, lineHeight: 16)
            }

            LazyVGrid(columns: columns, spacing: 12) {
                ForEach(0..<cellCount, id: \.self) { _ in
                    GhostBlock(cornerRadius: 28)
                        .frame(height: isNarrow ? 52 : 64)
                }
            }

            VStack(alignment: .leading, spacing: 10) {
                GhostWords(maxWidth: 120, lineHeight: 24)
                GhostWords(maxWidth: min(width * 0.8, 560), lineHeight: 16)
                GhostWords(maxWidth: min(width * 0.65, 440), lineHeight: 16)
            }
            .padding(.top, 12)
        }
    }

    // MARK: - Loaded Body

    private func loadedBody(width: CGFloat, isNarrow: Bool, isStackedFooter: Bool) -> some View {
        VStack(alignment: .leading, spacing: 48) {
            episodesSection(width: width, isNarrow: isNarrow)
            aboutSection(isNarrow: isNarrow, isStacked: isStackedFooter)
        }
        .padding(.top, 44)
    }

    // MARK: - Episodes Section

    private func episodesSection(width: CGFloat, isNarrow: Bool) -> some View {
        VStack(alignment: .leading, spacing: 16) {
            episodesHeader(isNarrow: isNarrow)

            if model.isProbingLines || !model.lines.isEmpty {
                linesRow
            }

            if model.items.isEmpty {
                Text(appState.tr("detail.emptyTab"))
                    .font(LuviaFonts.body(size: 15, weight: .regular))
                    .foregroundStyle(LuviaPalette.ink.opacity(0.65))
                    .padding(.top, 4)
            } else if model.isNumbered {
                episodeMatrixSection(width: width, isNarrow: isNarrow)
            } else {
                editionGridSection(width: width, isNarrow: isNarrow)
            }
        }
    }

    private func episodesHeader(isNarrow: Bool) -> some View {
        HStack(alignment: .center, spacing: 12) {
            HStack(alignment: .firstTextBaseline, spacing: 12) {
                Text(appState.tr("detail.episodes"))
                    .font(LuviaFonts.display(size: isNarrow ? 26 : 30, weight: .bold))
                    .foregroundStyle(LuviaPalette.ink)
                    .lineLimit(1)
                    .layoutPriority(1)

                if model.episodeCount > 0 {
                    Text(appState.tr("detail.episodeCount", model.episodeCount))
                        .font(LuviaFonts.body(size: 14, weight: .regular))
                        .foregroundStyle(LuviaPalette.ink.opacity(0.68))
                        .monospacedDigit()
                        .lineLimit(1)
                }

                sourceControl
            }

            Spacer(minLength: 0)

            if model.items.count > 1 {
                sortButton
            }
        }
    }

    @ViewBuilder
    private var sourceControl: some View {
        if appState.sources.count >= 2 {
            Menu {
                Picker(
                    "",
                    selection: Binding(
                        get: { model.activeSource?.id ?? "" },
                        set: { model.selectSource(id: $0) }
                    )
                ) {
                    ForEach(appState.sources, id: \.id) { source in
                        Text(source.name).tag(source.id)
                    }
                }
            } label: {
                HStack(spacing: 4) {
                    Text(model.activeSource?.name ?? "")
                        .font(LuviaFonts.body(size: 14, weight: .medium))
                        .lineLimit(1)
                    LuviaIcon("chevron-down", size: 14)
                }
                .foregroundStyle(LuviaPalette.ink.opacity(0.75))
            }
        } else if let name = model.activeSource?.name, !name.isEmpty {
            Text(name)
                .font(LuviaFonts.body(size: 14, weight: .regular))
                .foregroundStyle(LuviaPalette.ink.opacity(0.62))
                .lineLimit(1)
        }
    }

    private var linesRow: some View {
        HStack(spacing: 12) {
            Text(appState.tr("detail.line"))
                .font(LuviaFonts.body(size: 14, weight: .medium))
                .foregroundStyle(LuviaPalette.ink.opacity(0.65))

            if model.isProbingLines {
                HStack(spacing: 8) {
                    GhostBlock(cornerRadius: 999)
                        .frame(width: 68, height: 28)
                    GhostBlock(cornerRadius: 999)
                        .frame(width: 68, height: 28)
                }
            } else {
                let options = model.lines.map { line in
                    WordSwitch<String>.Option(
                        id: line.id,
                        title: line.label.isEmpty ? line.id : line.label
                    )
                }
                WordSwitch(options: options, selection: $model.selectedLineID)
            }
        }
    }

    private var sortButton: some View {
        Button {
            withAnimation(reduceMotion ? nil : LuviaMotion.water) {
                model.toggleSortOrder()
            }
        } label: {
            HStack(spacing: 5) {
                LuviaIcon("arrows-sort", size: 15)
                    .rotationEffect(.degrees(model.isFlipped ? 180 : 0))
                Text(appState.tr(model.isFlipped ? "detail.sortLatest" : "detail.sortDefault"))
                    .font(LuviaFonts.body(size: 14, weight: .medium))
            }
            .foregroundStyle(LuviaPalette.ink.opacity(0.78))
            .padding(.horizontal, 8)
            .padding(.vertical, 6)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    // MARK: - Episode Matrix

    private func episodeMatrixSection(width: CGFloat, isNarrow: Bool) -> some View {
        let segments = model.segments
        let maxEP = EpisodeParser.maxEP(EpisodeParser.numbered(model.items))
        let minCellWidth: CGFloat = maxEP >= 100 ? (isNarrow ? 72 : 96) : (isNarrow ? 58 : 78)
        let columns = episodeGridColumns(width: width, minCellWidth: minCellWidth)
        let runItems = model.numberedRun
        let specials = model.specials

        return VStack(alignment: .leading, spacing: 18) {
            if segments.count > 1 {
                let options = segments.enumerated().map { index, segment in
                    WordSwitch<Int>.Option(id: index, title: segment.description)
                }
                WordSwitch(options: options, selection: $model.segmentIndex)
            }

            LazyVGrid(columns: columns, spacing: 8) {
                ForEach(runItems, id: \.index) { item in
                    episodeCell(
                        main: "\(item.ep)",
                        under: "",
                        state: model.itemState(item),
                        accessibilityName: episodeAccessibilityName(ep: item.ep, state: model.itemState(item)),
                        cellHeight: isNarrow ? 56 : 70
                    ) {
                        withAnimation(reduceMotion ? nil : LuviaMotion.water) {
                            model.selectEpisode(index: item.index)
                        }
                    }
                    .contextMenu {
                        watchedContextButton(for: item)
                    }
                }
            }

            if !specials.isEmpty {
                specialsSection(items: specials, width: width)
            }
        }
    }

    // MARK: - Edition Grid (Variety & Multi-version Shows)

    private func editionGridSection(width: CGFloat, isNarrow: Bool) -> some View {
        let kinds = model.availableKinds
        let shelf = model.editionShelf
        let columns = episodeGridColumns(width: width, minCellWidth: isNarrow ? 84 : 104)

        return VStack(alignment: .leading, spacing: 18) {
            if kinds.count >= 2 {
                let options = [WordSwitch<Int>.Option(id: DetailViewModel.anyKindValue, title: appState.tr("category.all"))]
                    + kinds.map { kind in
                        WordSwitch<Int>.Option(id: kind.rawValue, title: cutName(kind))
                    }
                WordSwitch(options: options, selection: $model.selectedKindRaw)
            }

            if shelf.pages.count > 1 {
                let pageBinding = Binding<Int>(
                    get: { shelf.activePageID },
                    set: { model.selectedEditionID = $0 }
                )
                let pageOptions = shelf.pages.map { page in
                    WordSwitch<Int>.Option(id: page.id, title: page.label)
                }
                WordSwitch(options: pageOptions, selection: pageBinding)
            }

            if shelf.all.isEmpty {
                episodeRows(items: shelf.rest, width: width, showEditionPrefix: false)
            } else {
                let hasTelling = shelf.all.contains { $0.isTelling }
                if shelf.singles && hasTelling {
                    let pageItems = shelf.page.flatMap { $0.items }
                    episodeRows(items: pageItems, width: width, showEditionPrefix: true)
                } else {
                    LazyVGrid(columns: columns, spacing: 10) {
                        ForEach(shelf.page, id: \.id) { edition in
                            let words = EpisodeShelf.cellWords(for: edition)
                            let cellState = shelf.state(of: edition) { model.itemState($0) }
                            episodeCell(
                                main: words.main,
                                under: words.under,
                                state: cellState,
                                accessibilityName: editionAccessibilityName(edition: edition, state: cellState),
                                cellHeight: isNarrow ? 60 : 74
                            ) {
                                withAnimation(reduceMotion ? nil : LuviaMotion.water) {
                                    if shelf.singles, let first = edition.items.first {
                                        model.selectEpisode(index: first.index)
                                    } else {
                                        model.selectedEditionID = edition.id
                                    }
                                }
                            }
                            .contextMenu {
                                if shelf.singles, let first = edition.items.first {
                                    watchedContextButton(for: first)
                                }
                            }
                        }
                    }
                }

                if !shelf.singles, let openEdition = shelf.open {
                    VStack(alignment: .leading, spacing: 10) {
                        HStack(alignment: .firstTextBaseline, spacing: 10) {
                            Text(editionName(openEdition))
                                .font(LuviaFonts.display(size: 20, weight: .semibold))
                                .foregroundStyle(LuviaPalette.ink)
                            Text(editionFacts(openEdition))
                                .font(LuviaFonts.body(size: 13, weight: .regular))
                                .foregroundStyle(LuviaPalette.ink.opacity(0.65))
                                .monospacedDigit()
                        }
                        .padding(.top, 8)

                        episodeRows(items: openEdition.items, width: width, showEditionPrefix: false)
                    }
                }

                if !shelf.rest.isEmpty {
                    specialsSection(items: shelf.rest, width: width)
                }
            }
        }
    }

    private func specialsSection(items: [EpisodeItem], width: CGFloat) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                Text(appState.tr("detail.specials"))
                    .font(LuviaFonts.display(size: 20, weight: .semibold))
                    .foregroundStyle(LuviaPalette.ink)
                Text(appState.tr("detail.videoCount", items.count))
                    .font(LuviaFonts.body(size: 13, weight: .regular))
                    .foregroundStyle(LuviaPalette.ink.opacity(0.65))
                    .monospacedDigit()
            }
            .padding(.top, 12)

            episodeRows(items: items, width: width, showEditionPrefix: false)
        }
    }

    private func episodeCell(
        main: String,
        under: String,
        state: EpisodePickerState,
        accessibilityName: String,
        cellHeight: CGFloat,
        action: @escaping () -> Void
    ) -> some View {
        let fontSize = cellFontSize(main: main, hasSubtitle: !under.isEmpty, large: cellHeight >= 68)
        let blobSize = cellHeight

        return Button(action: action) {
            ZStack {
                if state == .here {
                    DropShape(phase: 0)
                        .fill(LuviaPalette.accent)
                        .frame(width: blobSize, height: blobSize)
                        .matchedGeometryEffect(id: "detail-episode-drop", in: episodeDropSpace)
                }

                VStack(spacing: 1) {
                    HStack(spacing: 3) {
                        Text(main)
                            .font(LuviaFonts.display(size: fontSize, weight: .semibold))
                            .monospacedDigit()
                            .lineLimit(1)

                        if state == .seen {
                            LuviaIcon("check", size: 12)
                        }
                    }

                    if !under.isEmpty {
                        Text(under)
                            .font(LuviaFonts.body(size: 11, weight: .medium))
                            .monospacedDigit()
                            .opacity(0.72)
                            .lineLimit(1)
                    }
                }
                .foregroundStyle(cellForeground(state: state))
            }
            .frame(maxWidth: .infinity)
            .frame(height: cellHeight)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(state == .missing)
        .accessibilityLabel(accessibilityName)
        .accessibilityAddTraits(state == .here ? .isSelected : [])
    }

    private func episodeRows(items: [EpisodeItem], width: CGFloat, showEditionPrefix: Bool) -> some View {
        let gutter = LuviaMetrics.pageGutter(for: width)
        let contentWidth = width - 2 * gutter
        let useTwoColumns = contentWidth >= 860 && items.count > 1
        let columns = Array(
            repeating: GridItem(.flexible(), spacing: 24, alignment: .top),
            count: useTwoColumns ? 2 : 1
        )

        return LazyVGrid(columns: columns, spacing: 4) {
            ForEach(items, id: \.index) { item in
                episodeRow(item: item, showEditionPrefix: showEditionPrefix)
                    .contextMenu {
                        watchedContextButton(for: item)
                    }
            }
        }
    }

    private func episodeRow(item: EpisodeItem, showEditionPrefix: Bool) -> some View {
        let state = model.itemState(item)
        let cut = item.kind == .main ? "" : cutName(item.kind)
        let subject = item.subject(excluding: cut)
        let displayTitle: String
        if !showEditionPrefix && item.isDatedOnly, let date = item.airDate {
            displayTitle = date.formatted
        } else if !subject.isEmpty && !item.isDatedOnly {
            displayTitle = subject
        } else {
            displayTitle = cutName(item.kind)
        }

        let isSpread = EpisodePresentation.isSpread(item, in: model.items)
        var metaParts: [String] = []
        if (isSpread || (showEditionPrefix && item.ep > 0)), let date = item.airDate {
            metaParts.append(date.formatted)
        }
        let partLabel = partName(item.part)
        if !partLabel.isEmpty {
            metaParts.append(partLabel)
        }
        if !cut.isEmpty && !subject.isEmpty {
            metaParts.append(cut)
        }
        let clock = EpisodePresentation.formatClock(model.itemDuration(item))

        return Button {
            withAnimation(reduceMotion ? nil : LuviaMotion.water) {
                model.selectEpisode(index: item.index)
            }
        } label: {
            HStack(spacing: 12) {
                ZStack {
                    if state == .here {
                        DropShape(phase: 0)
                            .fill(LuviaPalette.accent)
                            .frame(width: 11, height: 11)
                    } else if state == .seen {
                        LuviaIcon("check", size: 14)
                            .foregroundStyle(LuviaPalette.ink.opacity(0.6))
                    }
                }
                .frame(width: 16)

                HStack(spacing: 10) {
                    if showEditionPrefix {
                        let prefix = item.ep > 0 ? editionLabel(ep: "\(item.ep)") : (item.airDate?.formatted ?? "")
                        if !prefix.isEmpty {
                            Text(prefix)
                                .font(LuviaFonts.body(size: 13, weight: .medium))
                                .foregroundStyle(LuviaPalette.ink.opacity(0.62))
                                .monospacedDigit()
                                .frame(minWidth: 72, alignment: .leading)
                        }
                    }

                    Text(displayTitle)
                        .font(LuviaFonts.body(size: 15, weight: state == .here ? .semibold : .regular))
                        .foregroundStyle(rowForeground(state: state))
                        .lineLimit(1)
                }

                Spacer(minLength: 8)

                if !metaParts.isEmpty {
                    Text(metaParts.joined(separator: " "))
                        .font(LuviaFonts.body(size: 12, weight: .regular))
                        .foregroundStyle(LuviaPalette.ink.opacity(0.6))
                        .monospacedDigit()
                        .lineLimit(1)
                }

                if !clock.isEmpty {
                    Text(clock)
                        .font(LuviaFonts.body(size: 12, weight: .regular))
                        .foregroundStyle(LuviaPalette.ink.opacity(0.6))
                        .monospacedDigit()
                }
            }
            .padding(.horizontal, 12)
            .frame(height: 44)
            .background {
                if state == .here {
                    CircularRoundedRect(radius: 18)
                        .fill(LuviaPalette.veil)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(state == .here ? .isSelected : [])
    }

    private func watchedContextButton(for item: EpisodeItem) -> some View {
        let finished = model.isExplicitlyFinished(item)
        return Button {
            Task { await model.toggleWatched(item) }
        } label: {
            Text(appState.tr(finished ? "detail.unmarkWatched" : "detail.markWatched"))
        }
    }

    // MARK: - About Footer (Overview / Cast / Crew)

    private func aboutSection(isNarrow: Bool, isStacked: Bool) -> some View {
        let tabOptions = [
            WordSwitch<DetailTab>.Option(id: .overview, title: appState.tr("detail.tabOverview")),
            WordSwitch<DetailTab>.Option(id: .cast, title: appState.tr("detail.tabCast")),
            WordSwitch<DetailTab>.Option(id: .crew, title: appState.tr("detail.tabCrew")),
        ]

        let mainColumn = VStack(alignment: .leading, spacing: 24) {
            WordSwitch(options: tabOptions, selection: $model.selectedTab)

            Group {
                switch model.selectedTab {
                case .overview:
                    overviewContent
                case .cast:
                    peopleContent(title: appState.tr("detail.tabCast"), members: model.castMembers, isNarrow: isNarrow)
                case .crew:
                    peopleContent(title: appState.tr("detail.tabCrew"), members: model.crewMembers, isNarrow: isNarrow)
                }
            }
            .animation(reduceMotion ? nil : LuviaMotion.fade(duration: LuviaMotion.tabSwap), value: model.selectedTab)
        }
        .frame(maxWidth: .infinity, alignment: .leading)

        return Group {
            if isStacked {
                VStack(alignment: .leading, spacing: 32) {
                    mainColumn
                    metadataRail
                }
            } else {
                HStack(alignment: .top, spacing: 72) {
                    mainColumn
                    metadataRail
                        .frame(width: 320, alignment: .leading)
                }
            }
        }
    }

    private var overviewContent: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(appState.tr("detail.aboutTitle"))
                .font(LuviaFonts.display(size: 24, weight: .bold))
                .foregroundStyle(LuviaPalette.ink)

            if model.detail.overview.isEmpty {
                Text(appState.tr("detail.emptyTab"))
                    .font(LuviaFonts.body(size: 15, weight: .regular))
                    .foregroundStyle(LuviaPalette.ink.opacity(0.65))
            } else {
                Text(model.detail.overview)
                    .font(LuviaFonts.body(size: 15, weight: .regular))
                    .foregroundStyle(LuviaPalette.ink.opacity(0.82))
                    .lineSpacing(6)
                    .frame(maxWidth: 680, alignment: .leading)
            }
        }
    }

    private func peopleContent(title: String, members: [CastMember], isNarrow: Bool) -> some View {
        let columns = Array(
            repeating: GridItem(.flexible(), spacing: 24, alignment: .top),
            count: isNarrow ? 2 : 3
        )

        return VStack(alignment: .leading, spacing: 14) {
            Text(title)
                .font(LuviaFonts.display(size: 24, weight: .bold))
                .foregroundStyle(LuviaPalette.ink)

            if members.isEmpty {
                Text(appState.tr("detail.emptyTab"))
                    .font(LuviaFonts.body(size: 15, weight: .regular))
                    .foregroundStyle(LuviaPalette.ink.opacity(0.65))
            } else {
                LazyVGrid(columns: columns, spacing: 18) {
                    ForEach(Array(members.enumerated()), id: \.offset) { _, member in
                        VStack(alignment: .leading, spacing: 2) {
                            Text(member.name)
                                .font(LuviaFonts.body(size: 16, weight: .semibold))
                                .foregroundStyle(LuviaPalette.ink)
                            if !member.role.isEmpty {
                                Text(member.role)
                                    .font(LuviaFonts.body(size: 13, weight: .regular))
                                    .foregroundStyle(LuviaPalette.ink.opacity(0.68))
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                .frame(maxWidth: 680, alignment: .leading)
            }
        }
    }

    @ViewBuilder
    private var metadataRail: some View {
        let detail = model.detail
        let separator = appState.tr("detail.separator")

        if !detail.directors.isEmpty || !detail.actors.isEmpty || !detail.tags.isEmpty {
            VStack(alignment: .leading, spacing: 18) {
                if !detail.directors.isEmpty {
                    VStack(alignment: .leading, spacing: 4) {
                        Text(appState.tr("detail.directors"))
                            .font(LuviaFonts.body(size: 13, weight: .medium))
                            .foregroundStyle(LuviaPalette.ink.opacity(0.6))
                        Text(detail.directors.joined(separator: separator))
                            .font(LuviaFonts.body(size: 14, weight: .regular))
                            .foregroundStyle(LuviaPalette.ink)
                    }
                }

                if !detail.actors.isEmpty {
                    VStack(alignment: .leading, spacing: 4) {
                        Text(appState.tr("detail.actors"))
                            .font(LuviaFonts.body(size: 13, weight: .medium))
                            .foregroundStyle(LuviaPalette.ink.opacity(0.6))
                        Text(detail.actors.joined(separator: separator))
                            .font(LuviaFonts.body(size: 14, weight: .regular))
                            .foregroundStyle(LuviaPalette.ink)
                    }
                }

                if !detail.tags.isEmpty {
                    FlowTags(tags: detail.tags)
                }
            }
        }
    }

    // MARK: - Formatting Helpers

    private func episodeGridColumns(width: CGFloat, minCellWidth: CGFloat) -> [GridItem] {
        let gutter = LuviaMetrics.pageGutter(for: width)
        let contentWidth = max(width - 2 * gutter, 200)
        let count = min(max(Int(contentWidth / minCellWidth), 3), 9)
        return Array(repeating: GridItem(.flexible(), spacing: 6), count: count)
    }

    private func cellFontSize(main: String, hasSubtitle: Bool, large: Bool) -> CGFloat {
        if hasSubtitle {
            if large {
                return main.count > 3 ? 19 : 22
            }
            return main.count > 3 ? 14 : 17
        }
        if main.count > 4 { return large ? 19 : 14 }
        if main.count > 3 { return large ? 23 : 16 }
        return large ? 28 : 20
    }

    private func cellForeground(state: EpisodePickerState) -> Color {
        switch state {
        case .here: return LuviaPalette.accentOn
        case .seen: return LuviaPalette.ink.opacity(0.55)
        case .missing: return LuviaPalette.ink.opacity(0.3)
        case .ahead: return LuviaPalette.ink
        }
    }

    private func rowForeground(state: EpisodePickerState) -> Color {
        switch state {
        case .here: return LuviaPalette.accent
        case .seen: return LuviaPalette.ink.opacity(0.6)
        case .missing: return LuviaPalette.ink.opacity(0.4)
        case .ahead: return LuviaPalette.ink
        }
    }

    private func factsLine(for detail: MediaDetail) -> String {
        var parts: [String] = []
        if detail.year > 0 { parts.append(String(detail.year)) }
        if let kind = detail.kind { parts.append(kindName(kind)) }
        if !detail.area.isEmpty { parts.append(detail.area) }
        if !detail.remarks.isEmpty {
            parts.append(detail.remarks)
        } else if detail.episodeCount > 0 {
            parts.append(appState.tr("detail.episodeCount", detail.episodeCount))
        }
        return parts.joined(separator: appState.tr("detail.separator"))
    }

    private func resumeNotice(episode: Episode, clock: String) -> String {
        let epName = episode.title.isEmpty ? "\(episode.number)" : episode.title
        return appState.tr("detail.resumeAt", epName, clock)
    }

    private func kindName(_ kind: MediaKind) -> String {
        switch kind {
        case .movie: return appState.tr("category.movie")
        case .series: return appState.tr("category.series")
        case .anime: return appState.tr("category.anime")
        case .variety: return appState.tr("category.variety")
        }
    }

    private func cutName(_ kind: EpisodeCutKind) -> String {
        switch kind {
        case .main: return appState.tr("detail.cutMain")
        case .pure: return appState.tr("detail.cutPure")
        case .extra: return appState.tr("detail.cutExtra")
        case .trailer: return appState.tr("detail.cutTrailer")
        case .behind: return appState.tr("detail.cutBehind")
        }
    }

    private func partName(_ part: EpisodePart) -> String {
        switch part {
        case .none: return ""
        case .top: return appState.tr("detail.partTop")
        case .middle: return appState.tr("detail.partMiddle")
        case .bottom: return appState.tr("detail.partBottom")
        }
    }

    private func editionLabel(ep: String) -> String {
        appState.tr("detail.issueLabel", ep)
    }

    private func editionName(_ edition: EpisodeEdition) -> String {
        if edition.ep > 0 {
            return editionLabel(ep: edition.numberLabel)
        }
        return edition.day?.formatted ?? ""
    }

    private func editionFacts(_ edition: EpisodeEdition) -> String {
        let countText = appState.tr("detail.videoCount", edition.items.count)
        let days = edition.days
        guard edition.ep > 0, let first = days.first else {
            return countText
        }
        var dateText = first.formatted
        if let last = days.last, last != first {
            dateText += " \u{2013} " + String(format: "%02d-%02d", last.month, last.day)
        }
        return dateText + " \u{00b7} " + countText
    }

    private func episodeAccessibilityName(ep: Int, state: EpisodePickerState) -> String {
        let base = appState.tr("detail.episodeNumber", ep)
        if state == .seen {
            return base + appState.tr("detail.separator") + appState.tr("detail.watched")
        }
        return base
    }

    private func editionAccessibilityName(edition: EpisodeEdition, state: EpisodePickerState) -> String {
        let base = editionName(edition)
        if state == .seen {
            return base + appState.tr("detail.separator") + appState.tr("detail.watched")
        }
        return base
    }
}

private struct FlowTags: View {
    let tags: [String]

    var body: some View {
        let columns = [GridItem(.adaptive(minimum: 72), spacing: 8)]
        LazyVGrid(columns: columns, alignment: .leading, spacing: 8) {
            ForEach(tags, id: \.self) { tag in
                Text(tag)
                    .font(LuviaFonts.body(size: 13, weight: .regular))
                    .foregroundStyle(LuviaPalette.ink)
                    .lineLimit(1)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 6)
                    .background {
                        CircularRoundedRect(radius: 16)
                            .fill(LuviaPalette.veil)
                    }
            }
        }
    }
}

/// Phase 4 playback handoff sheet reserving the entry point for `fullScreenCover` AVPlayer.
private struct PlaybackEntrySheet: View {
    let playback: PendingPlayback
    let appState: AppState
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            VStack(alignment: .leading, spacing: 18) {
                HStack(spacing: 10) {
                    BreathingDrop(color: LuviaPalette.accent)
                        .frame(width: 14, height: 11)
                    Text(playback.title)
                        .font(LuviaFonts.display(size: 22, weight: .bold))
                        .foregroundStyle(LuviaPalette.ink)
                        .lineLimit(1)
                }

                VStack(alignment: .leading, spacing: 8) {
                    Text(playback.episodeTitle)
                        .font(LuviaFonts.body(size: 16, weight: .semibold))
                        .foregroundStyle(LuviaPalette.ink)

                    HStack(spacing: 10) {
                        Text(playback.sourceName)
                        if !playback.lineLabel.isEmpty {
                            Text(playback.lineLabel)
                        }
                        if playback.resumeSeconds > 0 {
                            Text(EpisodePresentation.formatClock(playback.resumeSeconds))
                                .monospacedDigit()
                        }
                    }
                    .font(LuviaFonts.body(size: 13, weight: .medium))
                    .foregroundStyle(LuviaPalette.ink.opacity(0.68))
                }

                Text(appState.tr("detail.playerPending"))
                    .font(LuviaFonts.body(size: 14, weight: .regular))
                    .foregroundStyle(LuviaPalette.ink.opacity(0.65))
                    .padding(.top, 8)

                Spacer(minLength: 0)
            }
            .padding(24)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(LuviaPalette.ground.ignoresSafeArea())
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button(appState.tr("action.done")) {
                        dismiss()
                    }
                }
            }
        }
    }
}
