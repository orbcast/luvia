import LuviaCore
import LuviaDesign
import LuviaMedia
import SwiftUI

/// Poster wall tile matching `DESIGN.md`: 3:4 artwork with circular radius 14,
/// optional quality/remarks badge in corner, single-line title and footnote below.
/// Never overlays the title on the poster.
struct MediaPosterTile: View {
    let card: MediaCard
    let cache: ArtworkCache
    var footnote: String? = nil
    var highlightKeyword: String = ""
    var badgeText: String? = nil

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ZStack(alignment: .topTrailing) {
                ArtworkView(
                    urlString: card.posterURL.isEmpty ? card.backdropURL : card.posterURL,
                    cache: cache,
                    role: .poster,
                    cornerRadius: LuviaMetrics.cardRadius
                )
                .aspectRatio(LuviaMetrics.posterAspectRatio, contentMode: .fit)

                if let badge = badgeText ?? (card.remarks.isEmpty ? nil : card.remarks) {
                    ArtworkBadge(badge, emphasized: badge.uppercased().contains("4K"))
                        .padding(8)
                }
            }

            VStack(alignment: .leading, spacing: 3) {
                highlightedTitle
                    .font(LuviaFonts.body(size: 15, weight: .semibold))
                    .foregroundStyle(LuviaPalette.ink)
                    .lineLimit(1)

                if let line = footnote ?? defaultFootnote {
                    Text(line)
                        .font(LuviaFonts.body(size: 12, weight: .regular))
                        .foregroundStyle(LuviaPalette.ink.opacity(0.62))
                        .lineLimit(1)
                }
            }
        }
    }

    private var defaultFootnote: String? {
        var parts: [String] = []
        if card.year > 0 { parts.append(String(card.year)) }
        if !card.area.isEmpty { parts.append(card.area) }
        if parts.isEmpty && !card.remarks.isEmpty { return card.remarks }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    private var highlightedTitle: Text {
        let query = highlightKeyword.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !query.isEmpty,
              let range = card.title.range(of: query, options: [.caseInsensitive, .diacriticInsensitive])
        else {
            return Text(card.title)
        }
        var attributed = AttributedString(card.title)
        if let attrRange = Range(range, in: attributed) {
            attributed[attrRange].foregroundColor = LuviaPalette.accent
        }
        return Text(attributed)
    }
}

/// 112pt list row used when Library switches to list presentation.
struct MediaListRow: View {
    let card: MediaCard
    let cache: ArtworkCache

    var body: some View {
        HStack(spacing: 16) {
            ArtworkView(
                urlString: card.posterURL.isEmpty ? card.backdropURL : card.posterURL,
                cache: cache,
                role: .poster,
                cornerRadius: LuviaMetrics.cardRadius
            )
            .frame(width: 68, height: 90)

            VStack(alignment: .leading, spacing: 6) {
                Text(card.title)
                    .font(LuviaFonts.display(size: 17, weight: .semibold))
                    .foregroundStyle(LuviaPalette.ink)
                    .lineLimit(1)

                HStack(spacing: 8) {
                    if card.year > 0 {
                        Text(String(card.year))
                            .monospacedDigit()
                    }
                    if !card.area.isEmpty {
                        Text(card.area)
                    }
                    if !card.remarks.isEmpty {
                        Text(card.remarks)
                    }
                }
                .font(LuviaFonts.body(size: 13, weight: .medium))
                .foregroundStyle(LuviaPalette.ink.opacity(0.62))
                .lineLimit(1)

                if !card.overview.isEmpty {
                    Text(card.overview)
                        .font(LuviaFonts.body(size: 13, weight: .regular))
                        .foregroundStyle(LuviaPalette.ink.opacity(0.55))
                        .lineLimit(2)
                }
            }

            Spacer(minLength: 0)

            LuviaIcon("chevron-right", size: 18)
                .foregroundStyle(LuviaPalette.ink.opacity(0.35))
        }
        .frame(height: LuviaMetrics.listRowHeight)
        .contentShape(Rectangle())
    }
}

/// Lightweight destination for Phase 2 before Phase 3 introduces the full Title page.
/// Displays known card metadata immediately and supports toggling Follow in `LibraryStore`.
struct DetailPlaceholderView: View {
    let card: MediaCard
    let appState: AppState

    var body: some View {
        GeometryReader { proxy in
            let gutter = LuviaMetrics.pageGutter(for: proxy.size.width)
            let isFollowed = appState.isFollowing(card.ref)

            ScrollView {
                VStack(alignment: .leading, spacing: 24) {
                    HStack(alignment: .top, spacing: 20) {
                        ArtworkView(
                            urlString: card.posterURL.isEmpty ? card.backdropURL : card.posterURL,
                            cache: appState.artworkCache,
                            role: .poster,
                            cornerRadius: LuviaMetrics.cardRadius
                        )
                        .frame(width: 112, height: 150)

                        VStack(alignment: .leading, spacing: 10) {
                            Text(card.title)
                                .font(LuviaFonts.display(size: 26, weight: .bold))
                                .foregroundStyle(LuviaPalette.ink)
                                .tracking(LuviaFonts.tightTracking(for: 26))

                            HStack(spacing: 8) {
                                if card.year > 0 {
                                    Text(String(card.year)).monospacedDigit()
                                }
                                if !card.area.isEmpty {
                                    Text(card.area)
                                }
                                if !card.remarks.isEmpty {
                                    Text(card.remarks)
                                }
                            }
                            .font(LuviaFonts.body(size: 13, weight: .medium))
                            .foregroundStyle(LuviaPalette.ink.opacity(0.65))

                            Button {
                                Task {
                                    await appState.toggleFollow(card: card)
                                }
                            } label: {
                                HStack(spacing: 6) {
                                    LuviaIcon(isFollowed ? "bookmark-filled" : "bookmark", size: 16)
                                    Text(appState.tr(isFollowed ? "action.following" : "action.follow"))
                                        .font(LuviaFonts.body(size: 14, weight: .semibold))
                                }
                                .foregroundStyle(isFollowed ? LuviaPalette.accentOn : LuviaPalette.inkOn)
                                .padding(.horizontal, 16)
                                .padding(.vertical, 9)
                                .background {
                                    CircularRoundedRect(radius: 999)
                                        .fill(isFollowed ? LuviaPalette.accent : LuviaPalette.ink)
                                }
                            }
                            .buttonStyle(.plain)
                            .padding(.top, 4)
                        }
                        Spacer(minLength: 0)
                    }

                    if !card.overview.isEmpty {
                        Text(card.overview)
                            .font(LuviaFonts.body(size: 15, weight: .regular))
                            .foregroundStyle(LuviaPalette.ink.opacity(0.8))
                            .lineSpacing(5)
                    }

                    Text(appState.tr("detail.comingSoon"))
                        .font(LuviaFonts.body(size: 14, weight: .medium))
                        .foregroundStyle(LuviaPalette.ink.opacity(0.55))
                        .padding(.top, 8)
                }
                .padding(.horizontal, gutter)
                .padding(.vertical, 24)
            }
        }
        .background(LuviaPalette.ground.ignoresSafeArea())
        .navigationTitle(card.title)
        .navigationBarTitleDisplayMode(.inline)
    }
}
