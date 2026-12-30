import LuviaCore
import LuviaDesign
import LuviaPlayer
import SwiftUI

/// Glass episode panel following `DESIGN.md` and `docs/player-episode-panel.md`.
/// Landscape slides from the right edge (416pt, or half width >= 320pt when narrow).
/// Portrait rises from the bottom edge (~46% height). Flush corners with zero radius.
struct EpisodePaneView: View {
    @Bindable var model: PlayerViewModel
    let isPortrait: Bool
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Namespace private var paneDropSpace

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            headerRow
            metaSummary
            if !model.lines.isEmpty {
                lineSwitcher
            }
            if !model.request.overview.isEmpty {
                overviewRow
            }
            toolRow

            ScrollView {
                paneContent
                    .padding(.bottom, 20)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .padding(.horizontal, 18)
        .padding(.top, 16)
        .padding(.bottom, 8)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .background {
            ZStack {
                Rectangle().fill(.ultraThinMaterial)
                LuviaPalette.sheet
            }
            .ignoresSafeArea(edges: isPortrait ? [.bottom, .horizontal] : [.top, .bottom, .trailing])
        }
    }

    private var headerRow: some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Text(model.request.title)
                .font(LuviaFonts.display(size: 19, weight: .bold))
                .foregroundStyle(LuviaPalette.ink)
                .lineLimit(1)

            if !model.items.isEmpty {
                Text("\(model.currentIndex + 1) / \(model.items.count)")
                    .font(LuviaFonts.body(size: 13, weight: .medium))
                    .foregroundStyle(LuviaPalette.ink.opacity(0.6))
                    .monospacedDigit()
            }

            Spacer(minLength: 8)

            Button {
                withAnimation(reduceMotion ? nil : LuviaMotion.slide) {
                    model.togglePane()
                }
            } label: {
                LuviaIcon("x", size: 18, label: model.appState.tr("action.close"))
                    .foregroundStyle(LuviaPalette.ink.opacity(0.75))
                    .frame(width: 32, height: 32)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        }
    }

    private var metaSummary: some View {
        var parts: [String] = []
        if let kind = model.request.kind {
            parts.append(kindName(kind))
        }
        if !model.items.isEmpty {
            parts.append(model.appState.tr("detail.videoCount", model.items.count))
        }
        if model.request.year > 0 {
            parts.append(String(model.request.year))
        }
        return Group {
            if !parts.isEmpty {
                Text(parts.joined(separator: model.appState.tr("detail.separator")))
                    .font(LuviaFonts.body(size: 12, weight: .medium))
                    .foregroundStyle(LuviaPalette.ink.opacity(0.6))
                    .monospacedDigit()
            }
        }
    }

    @ViewBuilder
    private var lineSwitcher: some View {
        if model.lines.count <= 4 {
            let options = model.lines.map { line in
                WordSwitch<String>.Option(
                    id: line.id,
                    title: line.label.isEmpty ? line.id : line.label
                )
            }
            WordSwitch(
                options: options,
                selection: Binding(
                    get: { model.selectedLineID },
                    set: { model.selectLine(id: $0) }
                )
            )
        } else {
            Menu {
                Picker(
                    model.appState.tr("detail.line"),
                    selection: Binding(
                        get: { model.selectedLineID },
                        set: { model.selectLine(id: $0) }
                    )
                ) {
                    ForEach(model.lines, id: \.id) { line in
                        Text(line.label.isEmpty ? line.id : line.label).tag(line.id)
                    }
                }
            } label: {
                HStack(spacing: 6) {
                    Text(model.lines.first(where: { $0.id == model.selectedLineID })?.label ?? model.selectedLineID)
                        .font(LuviaFonts.body(size: 13, weight: .semibold))
                        .foregroundStyle(LuviaPalette.accent)
                    LuviaIcon("chevron-down", size: 13)
                        .foregroundStyle(LuviaPalette.accent)
                }
                .padding(.vertical, 4)
            }
        }
    }

    private var overviewRow: some View {
        Button {
            withAnimation(reduceMotion ? nil : LuviaMotion.fade(duration: LuviaMotion.quick)) {
                model.isOverviewExpanded.toggle()
            }
        } label: {
            Text(model.request.overview)
                .font(LuviaFonts.body(size: 12, weight: .regular))
                .foregroundStyle(LuviaPalette.ink.opacity(0.68))
                .lineLimit(model.isOverviewExpanded ? 6 : 1)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .buttonStyle(.plain)
    }

    private var toolRow: some View {
        HStack(spacing: 10) {
            Text(viewTitle(model.effectivePanelView))
                .font(LuviaFonts.body(size: 13, weight: .semibold))
                .foregroundStyle(LuviaPalette.ink)

            if model.effectivePanelView == .grouped {
                Button {
                    model.togglePanelSort()
                } label: {
                    HStack(spacing: 4) {
                        LuviaIcon("arrows-sort", size: 13)
                        Text(model.appState.tr(model.panelChoice.sort == .byDate ? "player.sortDate" : "player.sortKind"))
                            .font(LuviaFonts.body(size: 12, weight: .medium))
                    }
                    .foregroundStyle(LuviaPalette.ink.opacity(0.72))
                }
                .buttonStyle(.plain)
            }

            Spacer(minLength: 0)

            Menu {
                ForEach(PanelViewMode.allCases) { mode in
                    Button {
                        model.setPanelView(mode)
                    } label: {
                        HStack {
                            Text(viewOptionLabel(mode))
                            if model.panelChoice.view == mode {
                                LuviaIcon("check", size: 14)
                            }
                        }
                    }
                }
            } label: {
                HStack(spacing: 4) {
                    Text(viewOptionLabel(model.panelChoice.view))
                        .font(LuviaFonts.body(size: 12, weight: .medium))
                    LuviaIcon("chevron-down", size: 12)
                }
                .foregroundStyle(LuviaPalette.ink.opacity(0.78))
                .padding(.horizontal, 8)
                .padding(.vertical, 5)
                .background {
                    CircularRoundedRect(radius: 10)
                        .fill(LuviaPalette.veil)
                }
            }
        }
    }

    @ViewBuilder
    private var paneContent: some View {
        switch model.effectivePanelView {
        case .auto, .grid:
            gridContent
        case .grouped:
            groupedContent
        case .list:
            listContent(items: model.items)
        case .filter:
            filterContent
        }
    }

    private var gridContent: some View {
        let segments = EpisodeParser.segments(maxEP: EpisodeParser.maxEP(EpisodeParser.numbered(model.items)))
        let runItems = EpisodePresentation.run(items: model.items, segmentIndex: model.segmentIndex, flipped: false)
        let specials = EpisodePresentation.specials(in: model.items)
        let columns = Array(repeating: GridItem(.flexible(), spacing: 6), count: isPortrait ? 6 : 6)

        return VStack(alignment: .leading, spacing: 14) {
            if !segments.isEmpty {
                let options = segments.enumerated().map { idx, seg in
                    WordSwitch<Int>.Option(id: idx, title: seg.description)
                }
                WordSwitch(options: options, selection: $model.segmentIndex)
            }

            LazyVGrid(columns: columns, spacing: 6) {
                ForEach(runItems, id: \.index) { item in
                    let isCurrent = item.index == model.currentIndex
                    let isSeen = model.watched[item.key]?.finished == true
                    Button {
                        model.selectEpisode(index: item.index)
                    } label: {
                        ZStack {
                            if isCurrent {
                                DropShape(phase: 0)
                                    .fill(LuviaPalette.accent)
                                    .frame(width: 44, height: 44)
                                    .matchedGeometryEffect(id: "pane-drop", in: paneDropSpace)
                            }
                            HStack(spacing: 2) {
                                Text("\(item.ep)")
                                    .font(LuviaFonts.display(size: item.ep >= 1000 ? 13 : 16, weight: .semibold))
                                    .monospacedDigit()
                                if isSeen && !isCurrent {
                                    LuviaIcon("check", size: 10)
                                }
                            }
                            .foregroundStyle(isCurrent ? LuviaPalette.accentOn : (isSeen ? LuviaPalette.ink.opacity(0.5) : LuviaPalette.ink))
                        }
                        .frame(maxWidth: .infinity)
                        .frame(height: 44)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(model.appState.tr("detail.episodeNumber", item.ep))
                    .accessibilityValue(isSeen ? model.appState.tr("detail.watched") : "")
                    .accessibilityAddTraits(isCurrent ? .isSelected : [])
                }
            }

            if !specials.isEmpty {
                Text(model.appState.tr("detail.specials"))
                    .font(LuviaFonts.body(size: 12, weight: .semibold))
                    .foregroundStyle(LuviaPalette.ink.opacity(0.6))
                    .padding(.top, 4)
                listContent(items: specials)
            }
        }
    }

    private var groupedContent: some View {
        let shelf = EpisodeShelf.shelve(
            items: model.items,
            pageSize: 24,
            chosenID: model.selectedEditionID,
            currentIndex: model.currentIndex,
            flipped: false
        )
        let columns = Array(repeating: GridItem(.flexible(), spacing: 6), count: isPortrait ? 5 : 4)

        return VStack(alignment: .leading, spacing: 12) {
            if shelf.pages.count > 1 {
                let pageOptions = shelf.pages.map { WordSwitch<Int>.Option(id: $0.id, title: $0.label) }
                WordSwitch(
                    options: pageOptions,
                    selection: Binding(
                        get: { shelf.activePageID },
                        set: { model.selectedEditionID = $0 }
                    )
                )
            }

            LazyVGrid(columns: columns, spacing: 6) {
                ForEach(shelf.page, id: \.id) { edition in
                    let words = EpisodeShelf.cellWords(for: edition)
                    let isOpen = shelf.open?.id == edition.id
                    Button {
                        if shelf.singles, let first = edition.items.first {
                            model.selectEpisode(index: first.index)
                        } else {
                            model.selectedEditionID = edition.id
                        }
                    } label: {
                        VStack(spacing: 1) {
                            Text(words.main)
                                .font(LuviaFonts.display(size: 14, weight: .semibold))
                                .monospacedDigit()
                                .lineLimit(1)
                            if !words.under.isEmpty {
                                Text(words.under)
                                    .font(LuviaFonts.body(size: 10, weight: .medium))
                                    .monospacedDigit()
                                    .opacity(0.72)
                                    .lineLimit(1)
                            }
                        }
                        .foregroundStyle(isOpen ? LuviaPalette.accentOn : LuviaPalette.ink)
                        .frame(maxWidth: .infinity)
                        .frame(height: 46)
                        .background {
                            if isOpen {
                                CircularRoundedRect(radius: 14)
                                    .fill(LuviaPalette.accent)
                            } else {
                                CircularRoundedRect(radius: 14)
                                    .fill(LuviaPalette.veil)
                            }
                        }
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(isOpen ? .isSelected : [])
                }
            }

            if !shelf.singles, let openEdition = shelf.open {
                let sorted = model.panelChoice.sort == .byKind
                    ? openEdition.items.sorted { lhs, rhs in
                        if lhs.kind.rawValue != rhs.kind.rawValue { return lhs.kind.rawValue < rhs.kind.rawValue }
                        return lhs.index < rhs.index
                    }
                    : openEdition.items
                listContent(items: sorted)
            }

            if !shelf.rest.isEmpty {
                Text(model.appState.tr("detail.specials"))
                    .font(LuviaFonts.body(size: 12, weight: .semibold))
                    .foregroundStyle(LuviaPalette.ink.opacity(0.6))
                listContent(items: shelf.rest)
            }
        }
    }

    private var filterContent: some View {
        let normalizedQuery = model.filterQuery
            .lowercased()
            .replacingOccurrences(of: " ", with: "")
        let matchingQuery = normalizedQuery.isEmpty ? model.items : model.items.filter { item in
            let haystack = (item.raw + item.topic).lowercased().replacingOccurrences(of: " ", with: "")
            return haystack.contains(normalizedQuery)
        }
        let kinds = EpisodePresentation.availableKinds(in: matchingQuery)
        let selectedKind = model.filterKindRaw == -1 ? nil : EpisodeCutKind(rawValue: model.filterKindRaw)
        let filtered = selectedKind == nil ? matchingQuery : matchingQuery.filter { $0.kind == selectedKind }

        return VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 8) {
                LuviaIcon("search", size: 15)
                    .foregroundStyle(LuviaPalette.ink.opacity(0.55))
                TextField(model.appState.tr("player.filterPlaceholder"), text: $model.filterQuery)
                    .font(LuviaFonts.body(size: 14, weight: .regular))
                    .foregroundStyle(LuviaPalette.ink)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .background {
                CircularRoundedRect(radius: 12)
                    .fill(LuviaPalette.veil)
            }

            if !kinds.isEmpty {
                let options = [WordSwitch<Int>.Option(id: -1, title: model.appState.tr("category.all"), count: matchingQuery.count)]
                    + kinds.map { kind in
                        WordSwitch<Int>.Option(
                            id: kind.rawValue,
                            title: cutName(kind),
                            count: matchingQuery.filter { $0.kind == kind }.count
                        )
                    }
                WordSwitch(options: options, selection: $model.filterKindRaw)
            }

            listContent(items: filtered)
        }
    }

    private func listContent(items: [EpisodeItem]) -> some View {
        LazyVStack(alignment: .leading, spacing: 4) {
            ForEach(items, id: \.index) { item in
                let isCurrent = item.index == model.currentIndex
                let isSeen = model.watched[item.key]?.finished == true
                let cut = item.kind == .main ? "" : cutName(item.kind)
                let subject = item.subject(excluding: cut)
                let label = !subject.isEmpty ? subject : (!item.raw.isEmpty ? item.raw : "\(item.ep)")
                let clock = EpisodePresentation.formatClock(EpisodePresentation.duration(of: item, watched: model.watched))

                Button {
                    model.selectEpisode(index: item.index)
                } label: {
                    HStack(spacing: 10) {
                        ZStack {
                            if isCurrent {
                                DropShape(phase: 0)
                                    .fill(LuviaPalette.accent)
                                    .frame(width: 9, height: 9)
                            } else if isSeen {
                                LuviaIcon("check", size: 12)
                                    .foregroundStyle(LuviaPalette.ink.opacity(0.55))
                            }
                        }
                        .frame(width: 14)

                        Text(label)
                            .font(LuviaFonts.body(size: 13, weight: isCurrent ? .semibold : .regular))
                            .foregroundStyle(isCurrent ? LuviaPalette.accent : (isSeen ? LuviaPalette.ink.opacity(0.6) : LuviaPalette.ink))
                            .lineLimit(1)

                        Spacer(minLength: 6)

                        if !cut.isEmpty {
                            Text(cut)
                                .font(LuviaFonts.body(size: 11, weight: .medium))
                                .foregroundStyle(LuviaPalette.ink.opacity(0.55))
                        }
                        if !clock.isEmpty {
                            Text(clock)
                                .font(LuviaFonts.body(size: 11, weight: .regular))
                                .foregroundStyle(LuviaPalette.ink.opacity(0.55))
                                .monospacedDigit()
                        }
                    }
                    .padding(.horizontal, 10)
                    .frame(height: 38)
                    .background {
                        if isCurrent {
                            CircularRoundedRect(radius: 12)
                                .fill(LuviaPalette.veil)
                        }
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityValue(isSeen ? model.appState.tr("detail.watched") : "")
                .accessibilityAddTraits(isCurrent ? .isSelected : [])
            }
        }
    }

    private func viewTitle(_ mode: PanelViewMode) -> String {
        switch mode {
        case .auto, .grid: return model.appState.tr("player.viewGrid")
        case .grouped: return model.appState.tr("player.viewGrouped")
        case .list: return model.appState.tr("player.viewList")
        case .filter: return model.appState.tr("player.viewFilter")
        }
    }

    private func viewOptionLabel(_ mode: PanelViewMode) -> String {
        switch mode {
        case .auto: return model.appState.tr("player.viewAuto")
        case .filter: return model.appState.tr("player.viewFilter")
        case .grid: return model.appState.tr("player.viewGrid")
        case .grouped: return model.appState.tr("player.viewGrouped")
        case .list: return model.appState.tr("player.viewList")
        }
    }

    private func kindName(_ kind: MediaKind) -> String {
        switch kind {
        case .movie: return model.appState.tr("category.movie")
        case .series: return model.appState.tr("category.series")
        case .anime: return model.appState.tr("category.anime")
        case .variety: return model.appState.tr("category.variety")
        }
    }

    private func cutName(_ kind: EpisodeCutKind) -> String {
        switch kind {
        case .main: return model.appState.tr("detail.cutMain")
        case .pure: return model.appState.tr("detail.cutPure")
        case .extra: return model.appState.tr("detail.cutExtra")
        case .trailer: return model.appState.tr("detail.cutTrailer")
        case .behind: return model.appState.tr("detail.cutBehind")
        }
    }
}
