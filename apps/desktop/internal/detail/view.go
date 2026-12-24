package detail

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/episodes"
	"luvia/apps/desktop/internal/icons"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/locales"
)

const (
	backButtonSize = 40
	heroMaxCopyW   = 720
)

// View builds the title page on top of a blurred copy of its own artwork.
func (p *Page) View(c *ui.Context) ui.Element {
	p.redraw = c.Invalidate
	t := c.Theme()
	m := locales.In(c.Locale())
	width, _ := c.Size()

	root := ui.Box(c).Fill().Background(t.Background).Clip()
	root.Children(func() {
		p.backdrop(c, t)
		switch {
		case p.loading:
			p.stateView(c, t, m, m.DetailLoading())
		case p.err != nil:
			p.errorView(c, t, m)
		default:
			p.scroll(c, t, m, width, c.TitleBar().Bottom)
		}
		p.backButton(c, t, m, width, c.TitleBar().Bottom)
	})
	return root
}

// backdrop blurs the title's own artwork and washes it towards the page so the
// glass chips and copy read on any frame.
func (p *Page) backdrop(c *ui.Context, t *ui.Theme) {
	url := p.detail.BackdropURL
	if url == "" {
		url = p.detail.PosterURL
	}
	if p.deps.Images != nil && url != "" {
		if bitmap := p.deps.Images.Bitmap(url); bitmap != nil {
			ui.Image(c, bitmap).Absolute().Left(0).Right(0).Top(0).Bottom(0).
				Fit(ui.Cover).Blur(design.ArtworkBlur()).Opacity(0.95).ZIndex(-2)
		}
	}
	scrim := design.DetailBackdrop(t)
	ui.Box(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).ZIndex(-1).LinearGradient(ui.LinearGradient{
		Angle: 180,
		Stops: []ui.GradientStop{
			{Color: scrim, At: 0},
			{Color: scrim, At: 0.35},
			{Color: t.Background, At: 0.92},
			{Color: t.Background, At: 1},
		},
	})
}

// backButton is the page's way out, kept in the window's top-left corner
// outside the scrolling copy. Its top shares the line of the window controls
// the AppShell floats in the other corner, and its left is the page's own
// gutter, so it lines up with the copy it returns to rather than floating on
// a number of its own.
func (p *Page) backButton(c *ui.Context, t *ui.Theme, m locales.Messages, width float32, barBottom float32) {
	back := ui.ButtonBase(c).Key("detail-back").Absolute().Left(pageInset(width)).Top(design.ChromeTop(barBottom)).
		Size(backButtonSize, backButtonSize).Radius(backButtonSize / 2).Material(glass.Glass{}).
		Label(m.Back()).Tooltip(m.Back()).ZIndex(30)
	if back.Hovered() {
		back.Material(glass.Glass{Interactive: true})
	}
	back.Children(func() {
		ui.Icon(c, icons.Parse("alt-arrow-left-linear")).Size(20, 20).TextColor(t.Text)
	})
	if back.Clicked() {
		p.Back()
	}
}

func (p *Page) scroll(c *ui.Context, t *ui.Theme, m locales.Messages, width float32, barBottom float32) {
	inset := pageInset(width)
	// The copy starts below the floating back button rather than at a number of
	// its own: the button hangs from the chrome line, and the copy clears it by
	// one control, so the two line up on every platform and window state.
	top := design.ChromeTop(barBottom) + float32(backButtonSize) + design.PageTop
	scroll := ui.Scroll(c).Fill().ScrollbarAxes(false, true)
	scroll.Children(func() {
		ui.Column(c).FillWidth().Padding(top, inset, 64+design.BottomClearance(width), inset).
			Gap(32).Children(func() {
			p.hero(c, t, m, width)
			p.mainContent(c, t, m, width-2*inset)
		})
	})
}

// hero lays out the top block over the full-bleed backdrop: a crisp 2:3 cover
// poster beside the title, metadata line, synopsis, and primary actions (stacked
// cleanly on narrow docked windows).
func (p *Page) hero(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	copyBlock := func(maxW float32) {
		col := ui.Column(c).Gap(14)
		if maxW > 0 {
			col.MaxWidth(maxW).Grow(1).MinWidth(0)
		} else {
			col.FillWidth()
		}
		col.Children(func() {
			titleSize := clamp(width*0.036, 26, 44)
			ui.Text(c, p.detail.Title).FontSize(titleSize).Bold().TextColor(t.Text).MaxLines(2)

			p.metaLine(c, t, m)

			if p.detail.Overview != "" {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					overview := ui.Text(c, p.detail.Overview).FillWidth().FontSize(14).LineHeight(1.65).
						TextColor(t.TextMuted)
					if !p.expanded {
						overview.MaxLines(3)
					}
					p.expandToggle(c, t, m)
				})
			}

			p.actions(c, t, m)
		})
	}
	if design.Docked(width) {
		ui.Column(c).FillWidth().Gap(18).AlignItems(ui.Start).Children(func() {
			p.coverPoster(c, t, m, 120)
			copyBlock(0)
		})
		return
	}
	posterW := clamp(width*0.18, 170, 210)
	ui.Row(c).FillWidth().Gap(28).AlignItems(ui.End).Children(func() {
		p.coverPoster(c, t, m, posterW)
		copyBlock(heroMaxCopyW)
	})
}

// coverPoster renders the title's 2:3 vertical cover poster over the blurred
// backdrop, clicking it starts playback of the selected episode.
func (p *Page) coverPoster(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	height := width * 1.5
	art := design.OnArtwork(t)
	card := ui.ButtonBase(c).Key("detail-cover").Width(width).Height(height).
		Radius(12).Clip().Background(t.Surface).Label(m.PlayNow()).Tooltip(m.PlayNow()).
		Shrink(0)
	card.Children(func() {
		if p.deps.Images != nil && p.detail.PosterURL != "" {
			if bitmap := p.deps.Images.Bitmap(p.detail.PosterURL); bitmap != nil {
				ui.Image(c, bitmap).Absolute().Left(0).Right(0).Top(0).Bottom(0).
					Fit(ui.Contain).Transition(ui.ElementTransition{Duration: 220 * time.Millisecond, Enter: &ui.Motion{Opacity: 0}})
				return
			}
			p.invalidate()
		}
		ui.Column(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).
			Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Parse("clapperboard-linear")).Size(34, 34).
				TextColor(t.TextMuted).Opacity(0.45)
		})
	})
	card.DrawOver(func(painter *ui.Painter, r ui.Rect) {
		painter.Stroke(r, art.Border, 12, 1)
	})
	if card.Clicked() && len(p.episodes) > 0 {
		p.PlaySelected()
	}
}

// metaLine joins the title's key facts into one quiet borderless line.
func (p *Page) metaLine(c *ui.Context, t *ui.Theme, m locales.Messages) {
	var parts []string
	if p.detail.Year > 0 {
		parts = append(parts, strconv.Itoa(p.detail.Year))
	}
	if label := kindLabel(m, p.detail.Kind); label != "" {
		parts = append(parts, label)
	}
	if p.detail.Area != "" {
		parts = append(parts, p.detail.Area)
	}
	if p.detail.Remarks != "" {
		parts = append(parts, p.detail.Remarks)
	} else if p.detail.EpisodeCount > 0 {
		parts = append(parts, m.EpisodeCount(p.detail.EpisodeCount))
	}
	for i, tag := range p.detail.Tags {
		if i >= 3 {
			break
		}
		parts = append(parts, tag)
	}
	if len(parts) == 0 {
		return
	}
	ui.Text(c, strings.Join(parts, m.ListSeparator())).FontSize(13).TextColor(t.TextMuted).MaxLines(2)
}

// expandToggle shows the rest of the synopsis, or puts it away again. It reads
// as a link at the end of the copy, not as a button of its own: the switch is
// about the text above it.
func (p *Page) expandToggle(c *ui.Context, t *ui.Theme, m locales.Messages) {
	label := m.ExpandAll()
	if p.expanded {
		label = m.CollapseAll()
	}
	toggle := ui.ButtonBase(c).Key("detail-expand").Height(24).Radius(8).PaddingX(0).
		Label(label).Background(ui.Transparent).AlignSelf(ui.Start)
	ink := t.Accent
	if toggle.Hovered() {
		ink = t.Accent.Mix(t.Text, 0.25)
	}
	toggle.Children(func() {
		ui.Text(c, label).FontSize(12).Bold().TextColor(ink)
	})
	if toggle.Clicked() {
		p.ToggleExpanded()
	}
}

func (p *Page) actions(c *ui.Context, t *ui.Theme, m locales.Messages) {
	ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Wrap().Children(func() {
		play := ui.ButtonBase(c).Key("detail-play").Height(48).Radius(12).PaddingX(30).Gap(9).
			Background(t.Inverse).TextColor(t.InverseText).Label(m.PlayNow())
		if play.Hovered() {
			play.Background(t.Inverse.Mix(t.InverseText, 0.08))
		}
		play.Children(func() {
			ui.Icon(c, icons.Parse("play-bold")).Size(16, 16).TextColor(t.InverseText)
			ui.Text(c, m.PlayNow()).FontSize(14).Bold().TextColor(t.InverseText)
		})
		if play.Clicked() {
			p.PlaySelected()
		}

		following := p.IsFollowing()
		label := m.Follow()
		if following {
			label = m.FollowingShow()
		}
		follow := ui.ButtonBase(c).Key("detail-follow").Height(48).Radius(12).PaddingX(24).Gap(9).
			Material(glass.Glass{}).TextColor(t.Text).Label(label)
		if follow.Hovered() {
			follow.Material(glass.Glass{Interactive: true})
		}
		follow.Children(func() {
			icon := "bookmark-linear"
			ink := t.Text
			if following {
				icon, ink = "bookmark-bold", t.Accent
			}
			ui.Icon(c, icons.Parse(icon)).Size(16, 16).TextColor(ink)
			ui.Text(c, label).FontSize(14).TextColor(t.Text)
		})
		if follow.Clicked() {
			p.ToggleFollow()
		}
	})
}

func (p *Page) tabRail(c *ui.Context, t *ui.Theme, m locales.Messages) {
	s := design.DetailSurfaces(t)
	labels := []string{m.TabOverview(), m.TabCast(), m.TabCrew()}
	ui.Row(c).FillWidth().Children(func() {
		rail := ui.Row(c).Radius(999).Padding(4).Gap(2).Background(s.TabBg)
		rail.Children(func() {
			for i, label := range labels {
				index := i
				button := ui.ButtonBase(c).Key("detail-tab:" + strconv.Itoa(i)).Height(34).Radius(999).
					PaddingX(16).Label(label).Background(ui.Transparent)
				ink := s.TabInk
				if index == p.tab {
					button.Background(s.TabSel)
					ink = s.TabSelInk
				}
				button.Children(func() {
					text := ui.Text(c, label).FontSize(13).TextColor(ink)
					if index == p.tab {
						text.Bold()
					}
				})
				if button.Clicked() {
					p.SelectTab(index)
				}
			}
		})
	})
}

// mainContent lays the full-width episode picker, tab rail and borderless about
// footer below the hero.
func (p *Page) mainContent(c *ui.Context, t *ui.Theme, m locales.Messages, contentW float32) {
	ui.Column(c).FillWidth().Gap(28).Children(func() {
		p.watchSection(c, t, m, contentW)
		p.tabRail(c, t, m)
		p.tabContent(c, t, m)
		p.aboutFooter(c, t, m)
	})
}

// watchSection is the episodes, source switcher, and playback line selector,
// with sort and filter controls tailored to series/anime vs variety.
func (p *Page) watchSection(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	s := design.DetailSurfaces(t)
	ui.Column(c).FillWidth().Gap(14).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(12).Children(func() {
			ui.Text(c, m.EpisodesTitle()).FontSize(20).Bold().TextColor(t.Text)
			if n := len(p.episodes); n > 0 {
				ui.Text(c, m.EpisodeCount(n)).FontSize(12).TextColor(t.TextMuted)
			}
			p.sourceSelector(c, t, m, s)
			ui.Spacer(c)
			if len(p.episodes) > 1 {
				p.sortToggle(c, t, m, s)
			}
		})

		p.lineSelector(c, t, m, s)

		if len(p.episodes) == 0 {
			ui.Text(c, m.EmptyTab()).FontSize(13).TextColor(t.TextMuted)
			return
		}
		p.episodeGrid(c, t, m, width)
	})
}

// sourceSelector renders the source chip as an interactive dropdown when more
// than one source is loaded, or a static badge otherwise.
func (p *Page) sourceSelector(c *ui.Context, t *ui.Theme, m locales.Messages, s design.Surfaces) {
	active := p.currentSource()
	if len(p.deps.Sources) <= 1 {
		ui.Row(c).Radius(8).Padding(4, 10).Background(s.Chip).Border(1, s.ChipBorder).Children(func() {
			ui.Text(c, sourceName(active)).FontSize(11.5).Bold().TextColor(t.Text)
		})
		return
	}
	activeIdx := p.sourceIdx
	if activeIdx < 0 || activeIdx >= len(p.deps.Sources) {
		p.syncSourceIdx()
		activeIdx = p.sourceIdx
	}
	labels := make([]string, len(p.deps.Sources))
	for i, src := range p.deps.Sources {
		labels[i] = sourceName(src)
	}
	sel := ui.SelectBase(c.Key("detail-source"), &p.sourceIdx)
	sel.Trigger.Height(30).Radius(8).PaddingX(10).AlignItems(ui.Center).Gap(6).
		Background(s.Chip).Border(1, s.ChipBorder).Label(m.SourcesLabel())
	sel.Trigger.Children(func() {
		ui.Text(c, labels[activeIdx]).FontSize(11.5).Bold().TextColor(t.Text).NoWrap()
		ui.Icon(c, icons.Parse("alt-arrow-down-linear")).Size(12, 12).TextColor(t.TextMuted)
	})
	sel.Popup(func(panel ui.Element) {
		panel.Padding(6).Radius(12).Material(glass.Glass{})
		for i, label := range labels {
			item := sel.Item(i).Padding(7, 12).Radius(8).Label(label)
			if item.Highlighted() {
				item.Background(design.NavigationTint())
			}
			item.Children(func() {
				ui.Text(c, label).FontSize(12.5).TextColor(t.Text).NoWrap()
			})
		}
	})
	if p.sourceIdx != activeIdx && p.sourceIdx >= 0 && p.sourceIdx < len(p.deps.Sources) {
		if target := p.deps.Sources[p.sourceIdx]; target != nil {
			p.SelectSource(target.ID())
		}
	}
}

// lineSelector shows resolved playback lines as selectable chips, or a quiet
// loading placeholder while probing asynchronously.
func (p *Page) lineSelector(c *ui.Context, t *ui.Theme, m locales.Messages, s design.Surfaces) {
	if !p.linesLoading && len(p.lines) == 0 {
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
		ui.Text(c, m.DetailLineLabel()).FontSize(12).TextColor(t.TextMuted).NoWrap()
		if p.linesLoading {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Spinner(c).Size(12, 12).TextColor(t.TextMuted)
				ui.Text(c, m.DetailLinesLoading()).FontSize(11.5).TextColor(t.TextMuted)
			})
			return
		}
		for _, line := range p.lines {
			id := line.ID
			label := line.Label
			if label == "" {
				label = id
			}
			on := id == p.selectedLine
			chip := ui.ButtonBase(c).Key("detail-line:" + id).Height(28).Radius(999).
				PaddingX(11).AlignItems(ui.Center).Gap(5).Label(label).Tooltip(label)
			ink := t.TextMuted
			if on {
				chip.Background(t.Accent)
				ink = t.AccentText
			} else {
				chip.Background(s.Chip).Border(1, s.ChipBorder)
				if chip.Hovered() {
					chip.Background(t.SurfaceHover)
					ink = t.Text
				}
			}
			chip.Children(func() {
				ui.Text(c, label).FontSize(11.5).TextColor(ink).NoWrap()
			})
			if chip.Clicked() {
				p.SelectLine(id)
			}
		}
	})
}

func (p *Page) sortToggle(c *ui.Context, t *ui.Theme, m locales.Messages, s design.Surfaces) {
	label := m.FilterDefaultSort()
	if p.epDesc {
		label = m.SortLatest()
	}
	btn := ui.ButtonBase(c).Key("detail-ep-sort").Height(30).Radius(8).PaddingX(10).
		Background(s.Chip).Border(1, s.ChipBorder).Label(label)
	if btn.Hovered() {
		btn.Background(t.SurfaceHover)
	}
	btn.Children(func() {
		ui.Text(c, label).FontSize(11.5).TextColor(t.TextMuted)
	})
	if btn.Clicked() {
		p.epDesc = !p.epDesc
		p.invalidate()
	}
}

// episodeDay is one day of the title's videos: the issue the day belongs to,
// the day itself, and the versions the source published on it.
type episodeDay struct {
	Issue int
	Date  time.Time
	Items []episodes.Item
}

// episodeDays files the videos by the day the source gave them, newest first,
// keeping the source's own order between videos of one day.
func episodeDays(items []episodes.Item) []episodeDay {
	byDay := map[string]*episodeDay{}
	order := make([]string, 0, len(items))
	for _, item := range items {
		key := item.AirDate.Format("2006-01-02") + ":" + strconv.Itoa(item.EP)
		if item.AirDate.IsZero() {
			key = "undated:" + strconv.Itoa(item.EP)
		}
		if byDay[key] == nil {
			byDay[key] = &episodeDay{Issue: item.EP, Date: item.AirDate}
			order = append(order, key)
		}
		byDay[key].Items = append(byDay[key].Items, item)
	}
	days := make([]episodeDay, 0, len(order))
	for _, key := range order {
		days = append(days, *byDay[key])
	}
	sort.SliceStable(days, func(a, b int) bool {
		if days[a].Date.Equal(days[b].Date) {
			return days[a].Issue > days[b].Issue
		}
		if days[a].Date.IsZero() {
			return false
		}
		if days[b].Date.IsZero() {
			return true
		}
		return days[a].Date.After(days[b].Date)
	})
	return days
}

// The episode grid's own geometry, matching the player panel's matrix so the
// two places a viewer picks an episode read as one shape. Six across is the
// width at which a season of a dozen and a season of three hundred both read as
// a grid; a cell grows into its sixth of the row rather than taking a computed
// width, so the matrix follows the window instead of guessing at it.
const (
	gridCellHeight float32 = 38
	gridGap        float32 = 8
)

func matrixColumns(width float32) int {
	if width < 420 {
		return 4
	}
	return 6
}

// episodeGrid lays out episodes as a segmented number matrix for series/anime,
// or as kind-filtered issue bands for variety shows.
func (p *Page) episodeGrid(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	items := episodes.Parse(p.episodes)
	if p.readsAsMatrix(items) {
		p.episodeMatrix(c, t, m, items, width)
		return
	}
	p.varietyFilterBar(c, t, m, items)
	filtered := p.filterByKind(items)
	days := episodeDays(filtered)
	if p.epDesc {
		for i, j := 0, len(days)-1; i < j; i, j = i+1, j-1 {
			days[i], days[j] = days[j], days[i]
		}
	}
	issues := groupByIssue(days)
	p.issueFilterBar(c, t, m, issues)
	visible := p.filterByIssue(issues)
	ui.Column(c).FillWidth().Gap(14).Children(func() {
		for _, issue := range visible {
			p.issueBand(c, t, m, issue)
		}
	})
}

func (p *Page) varietyFilterBar(c *ui.Context, t *ui.Theme, m locales.Messages, items []episodes.Item) {
	present := map[episodes.Kind]bool{}
	for _, it := range items {
		present[it.Kind] = true
	}
	if len(present) < 2 {
		return
	}
	s := design.DetailSurfaces(t)
	type opt struct {
		kind  int
		label string
	}
	opts := []opt{{-1, m.CategoryAll()}}
	for _, k := range []episodes.Kind{
		episodes.KindMain, episodes.KindPure, episodes.KindExtra,
		episodes.KindTrailer, episodes.KindBehind,
	} {
		if present[k] {
			label := videoKindLabel(m, k)
			if k == episodes.KindMain {
				label = m.PanelKindMain()
			}
			opts = append(opts, opt{int(k), label})
		}
	}
	ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
		for _, o := range opts {
			active := p.kindFilter == o.kind
			btn := ui.ButtonBase(c).Key("detail-kind:" + strconv.Itoa(o.kind)).Height(30).Radius(999).
				PaddingX(12).Label(o.label)
			if active {
				btn.Background(t.Accent).TextColor(t.AccentText)
			} else {
				btn.Background(s.TagBg).Border(1, s.TagBorder).TextColor(t.TextMuted)
			}
			btn.Children(func() {
				ink := t.TextMuted
				if active {
					ink = t.AccentText
				}
				ui.Text(c, o.label).FontSize(12).TextColor(ink)
			})
			if btn.Clicked() {
				p.kindFilter = o.kind
				p.issueFilter = -1
				p.invalidate()
			}
		}
	})
}

func (p *Page) issueFilterBar(c *ui.Context, t *ui.Theme, m locales.Messages, issues []issueGroup) {
	if len(issues) < 2 {
		return
	}
	s := design.DetailSurfaces(t)
	ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
		p.issuePill(c, t, s, -1, m.CategoryAll())
		for _, issue := range issues {
			label := m.PanelSpecials()
			if issue.Issue > 0 {
				label = m.PanelIssueLabel(strconv.Itoa(issue.Issue))
			}
			p.issuePill(c, t, s, issue.Issue, label)
		}
	})
}

func (p *Page) issuePill(c *ui.Context, t *ui.Theme, s design.Surfaces, issue int, label string) {
	active := p.issueFilter == issue
	btn := ui.ButtonBase(c).Key("detail-issue:" + strconv.Itoa(issue)).Height(28).Radius(8).
		PaddingX(10).Label(label)
	if active {
		btn.Background(s.TabSel).Border(1, s.TagBorder).TextColor(s.TabSelInk)
	} else {
		btn.Background(s.Chip).Border(1, s.ChipBorder).TextColor(t.TextMuted)
	}
	btn.Children(func() {
		ink := t.TextMuted
		if active {
			ink = s.TabSelInk
		}
		txt := ui.Text(c, label).FontSize(11.5).TextColor(ink)
		if active {
			txt.Bold()
		}
	})
	if btn.Clicked() {
		p.issueFilter = issue
		p.invalidate()
	}
}

func (p *Page) filterByIssue(issues []issueGroup) []issueGroup {
	if p.issueFilter < 0 {
		return issues
	}
	for _, issue := range issues {
		if issue.Issue == p.issueFilter {
			return []issueGroup{issue}
		}
	}
	return issues
}

func (p *Page) filterByKind(items []episodes.Item) []episodes.Item {
	if p.kindFilter < 0 {
		return items
	}
	out := make([]episodes.Item, 0, len(items))
	for _, it := range items {
		if int(it.Kind) == p.kindFilter {
			out = append(out, it)
		}
	}
	return out
}

// readsAsMatrix is whether this title's videos are a line of numbers rather than
// a set of issues.
func (p *Page) readsAsMatrix(items []episodes.Item) bool {
	switch p.detail.Kind {
	case source.Variety:
		return false
	case source.Series, source.Anime, source.Movie:
		return episodes.Runs(items)
	}
	return episodes.Runs(items)
}

func matrixCellWidth(width float32, cols int) float32 {
	return (width - gridGap*float32(cols-1)) / float32(cols)
}

// episodeMatrix is the season as a segmented matrix of numbers with watched
// indicators and specials separated underneath.
func (p *Page) episodeMatrix(c *ui.Context, t *ui.Theme, m locales.Messages, items []episodes.Item, width float32) {
	numbered := episodes.Numbered(items)
	maxEP := 0
	for _, it := range numbered {
		if it.EP > maxEP {
			maxEP = it.EP
		}
	}
	segments := episodes.Segments(maxEP)
	if len(segments) > 1 {
		if p.segment < 0 || p.segment >= len(segments) {
			p.segment = 0
		}
		p.segmentRail(c, t, segments)
		seg := segments[p.segment]
		kept := make([]episodes.Item, 0, len(numbered))
		for _, it := range numbered {
			if it.EP >= seg.From && it.EP <= seg.To {
				kept = append(kept, it)
			}
		}
		numbered = kept
	}
	if p.epDesc {
		for i, j := 0, len(numbered)-1; i < j; i, j = i+1, j-1 {
			numbered[i], numbered[j] = numbered[j], numbered[i]
		}
	}
	cols := matrixColumns(width)
	cellW := matrixCellWidth(width, cols)
	ui.Row(c).FillWidth().Wrap().Gap(gridGap).Children(func() {
		for _, item := range numbered {
			p.episodeCell(c, t, m, item, cellW)
		}
	})
	specials := make([]episodes.Item, 0)
	for _, item := range items {
		if item.EP <= 0 {
			specials = append(specials, item)
		}
	}
	if len(specials) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, m.PanelSpecials()).FontSize(13).TextColor(t.Text).NoWrap()
			ui.Text(c, m.PanelIssueVideos(strconv.Itoa(len(specials)))).FontSize(11).
				TextColor(design.PlayerPanelQuiet(t)).NoWrap()
		})
		for _, item := range specials {
			p.episodeRow(c, t, m, item)
		}
	})
}

func (p *Page) segmentRail(c *ui.Context, t *ui.Theme, segments []episodes.Segment) {
	s := design.DetailSurfaces(t)
	ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
		for i, seg := range segments {
			index := i
			label := strconv.Itoa(seg.From) + "-" + strconv.Itoa(seg.To)
			on := index == p.segment
			btn := ui.ButtonBase(c).Key("detail-seg:" + strconv.Itoa(index)).Height(30).Radius(8).
				PaddingX(12).Label(label)
			if on {
				btn.Background(t.Accent).TextColor(t.AccentText)
			} else {
				btn.Background(s.Chip).Border(1, s.ChipBorder).TextColor(t.TextMuted)
			}
			btn.Children(func() {
				ink := t.TextMuted
				if on {
					ink = t.AccentText
				}
				ui.Text(c, label).FontSize(12).TextColor(ink).NoWrap()
			})
			if btn.Clicked() {
				p.segment = index
				p.invalidate()
			}
		}
	})
}

func (p *Page) seenEpisode(item episodes.Item) bool {
	if entry, ok := p.watched[item.Key()]; ok && entry.Finished {
		return true
	}
	if p.deps.Library == nil || p.ref.IsZero() {
		return false
	}
	progress, ok := p.deps.Library.ProgressOf(p.ref)
	if !ok {
		return false
	}
	return (item.EP > 0 && progress.Episode.Number > item.EP) ||
		(progress.Episode.ID == item.Episode.ID && progress.Duration > 0 && progress.Position >= progress.Duration)
}

func (p *Page) episodeDuration(item episodes.Item) time.Duration {
	if item.Duration > 0 {
		return item.Duration
	}
	if entry, ok := p.watched[item.Key()]; ok && entry.Duration > 0 {
		return entry.Duration
	}
	return 0
}

// episodeCell is one number in the season, showing selected and watched states.
func (p *Page) episodeCell(c *ui.Context, t *ui.Theme, m locales.Messages, item episodes.Item, width float32) {
	selected := item.Index == p.selected
	seen := p.seenEpisode(item)
	bg, border, ink := design.EpisodeChip(t, selected)
	button := ui.ButtonBase(c).Key("episode:"+item.Episode.ID).
		Width(width).Height(gridCellHeight).Radius(8).
		Background(bg).Border(1, border).
		Label(m.EpisodeNumber(strconv.Itoa(item.EP))).Tooltip(item.Raw)
	if selected {
		button.Background(t.Accent).Border(0, ui.Transparent)
		ink = t.AccentText
	} else if seen {
		ink = design.PlayerPanelQuiet(t)
	}
	button.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
			ui.Text(c, strconv.Itoa(item.EP)).FontSize(13).TextColor(ink).LineHeight(1)
			if seen && !selected {
				ui.Icon(c, icons.Parse("check-linear")).Size(10, 10).TextColor(ink)
			}
		})
	})
	if button.Clicked() {
		p.Play(item.Index)
	}
}

// issueGroup is one issue and the days it published on, newest day first.
type issueGroup struct {
	Issue int
	Days  []episodeDay
}

// groupByIssue folds the days under the issue they belong to, keeping the
// order the days already came in.
func groupByIssue(days []episodeDay) []issueGroup {
	index := map[int]int{}
	groups := make([]issueGroup, 0, len(days))
	for _, day := range days {
		at, ok := index[day.Issue]
		if !ok {
			at = len(groups)
			index[day.Issue] = at
			groups = append(groups, issueGroup{Issue: day.Issue})
		}
		groups[at].Days = append(groups[at].Days, day)
	}
	return groups
}

// issueBand is one issue: its number, then a line per day under it.
func (p *Page) issueBand(c *ui.Context, t *ui.Theme, m locales.Messages, issue issueGroup) {
	s := design.DetailSurfaces(t)
	count := 0
	for _, day := range issue.Days {
		count += len(day.Items)
	}
	ui.Column(c).FillWidth().Radius(14).Padding(14, 16).Gap(10).
		Background(s.Card).Border(1, s.CardBorder).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			name := m.PanelSpecials()
			if issue.Issue > 0 {
				name = m.PanelIssueLabel(strconv.Itoa(issue.Issue))
			}
			ui.Text(c, name).FontSize(14).Bold().TextColor(t.Text).NoWrap()
			ui.Text(c, m.PanelIssueVideos(strconv.Itoa(count))).FontSize(11).
				TextColor(design.PlayerPanelQuiet(t)).NoWrap()
			ui.Box(c).Grow(1).Height(1).Background(s.CardBorder)
		})
		for _, day := range issue.Days {
			p.dayBand(c, t, m, day)
		}
	})
}

// dayBand is one day inside an issue: the day at the left, its versions at the
// right, both scrolled through together.
func (p *Page) dayBand(c *ui.Context, t *ui.Theme, m locales.Messages, day episodeDay) {
	ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(14).Children(func() {
		ui.Column(c).Width(78).Gap(3).Padding(8, 2, 2, 2).Children(func() {
			if !day.Date.IsZero() {
				ui.Text(c, day.Date.Format("2006-01-02")).FontSize(11).
					TextColor(t.TextMuted).NoWrap()
			}
			ui.Text(c, strconv.Itoa(len(day.Items))).FontSize(10).
				TextColor(design.PlayerPanelQuiet(t)).NoWrap()
		})
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			for _, item := range day.Items {
				p.episodeRow(c, t, m, item)
			}
		})
	})
}

// episodeRow is one video: left-aligned version badge and subject, with
// selection and watched state at the edges.
func (p *Page) episodeRow(c *ui.Context, t *ui.Theme, m locales.Messages, item episodes.Item) {
	selected := item.Index == p.selected
	seen := p.seenEpisode(item)
	bg, _, ink := design.EpisodeChip(t, selected)
	if !selected && !seen {
		ink = t.Text
	}
	s := design.DetailSurfaces(t)
	kind := videoKindLabel(m, item.Kind)
	subject := subjectOf(m, item)
	if subject == "" {
		// The version is the whole of what this row says: naming both would
		// print the same word twice.
		kind, subject = "", kind
	}
	duration := p.episodeDuration(item)
	parts := []string{kind, subject}
	if duration > 0 {
		parts = append(parts, episodeClock(duration))
	}
	label := joinWords(parts)
	button := ui.ButtonBase(c).Key("episode:" + item.Episode.ID).FillWidth().Height(36).Radius(8).
		PaddingX(10).Justify(ui.Start).AlignItems(ui.Center).Gap(10).Background(ui.Transparent).
		Label(label)
	if selected {
		button.Background(bg).Border(1, design.PlayerPanelSeat(t))
	} else if button.Hovered() {
		button.Background(bg)
	}
	button.Children(func() {
		barColor := ui.Transparent
		if selected {
			barColor = t.Accent
		}
		ui.Box(c).Width(2).Height(14).Radius(1).Background(barColor)
		if kind != "" {
			kindInk := t.TextMuted
			if item.Kind == episodes.KindMain {
				kindInk = t.Text
			}
			ui.Row(c).Width(48).Justify(ui.Center).Radius(5).Padding(2, 6).
				Background(s.Chip).Border(1, s.ChipBorder).Children(func() {
				ui.Text(c, kind).FontSize(11).TextColor(kindInk).NoWrap()
			})
		}
		ui.Text(c, subject).Grow(1).FontSize(13).TextColor(ink).MaxLines(1)
		if duration > 0 {
			ui.Text(c, episodeClock(duration)).FontSize(11).
				TextColor(design.PlayerPanelQuiet(t)).NoWrap().TextAlign(ui.End)
		}
		if seen {
			ui.Icon(c, icons.Parse("check-linear")).Size(13, 13).TextColor(t.TextMuted)
		}
	})
	if button.Clicked() {
		p.Play(item.Index)
	}
}

// subjectOf is what a video is about, with the markers its row already says
// taken off: the day, the issue and the version word.
func subjectOf(m locales.Messages, item episodes.Item) string {
	raw := strings.TrimSpace(item.Raw)
	name := strings.TrimSpace(item.Topic)
	if name == "" {
		name = raw
	}
	name = bareDatePrefix.ReplaceAllString(name, "")
	name = issuePrefix.ReplaceAllString(name, "")
	for _, word := range versionWords(m, item.Kind) {
		name = strings.TrimSpace(strings.TrimPrefix(name, word))
	}
	name = strings.TrimSpace(strings.Trim(name, cutMarks))
	// The version is already the row's own word: a name left with nothing else
	// says nothing on its line, and the row reads as the version alone.
	if name == "" || name == versionWordsText(m, item.Kind) {
		return ""
	}
	if name != raw {
		return name
	}
	// The name says nothing beyond its own markers: a day written as digits is
	// no subject at all, and anything else is the subject itself.
	if bareDateOnly.MatchString(raw) {
		return ""
	}
	return raw
}

// cutMarks is the spacing and punctuation left between a name's markers and its
// subject.
const cutMarks = " -\u00b7\u3001\uff0c"

// bareDatePrefix is a day written with no punctuation in front of a name: a
// date, not the start of a subject.
var bareDatePrefix = regexp.MustCompile(`^\s*\d{4}[-./]?\d{1,2}[-./]?\d{1,2}\s*`)

// versionWords is what a source writes for one version, so the word can be
// taken off a name the cell already says on its own line.
func versionWords(m locales.Messages, kind episodes.Kind) []string {
	switch kind {
	case episodes.KindPure:
		return []string{m.PanelKindPure()}
	case episodes.KindExtra:
		return []string{m.PanelKindExtra()}
	case episodes.KindTrailer:
		return []string{m.PanelKindTrailer()}
	case episodes.KindBehind:
		return []string{m.PanelKindBehind()}
	}
	return nil
}

// versionWordsText is the one word a version is called.
func versionWordsText(m locales.Messages, kind episodes.Kind) string {
	if words := versionWords(m, kind); len(words) > 0 {
		return words[0]
	}
	return ""
}

// bareDateOnly is a name that is a day and nothing else: a source that writes
// the day as a run of digits and says nothing about the video.
var bareDateOnly = regexp.MustCompile(`^\d{6,8}$`)

// issuePrefix is an issue number in front of a name, with or without the marker
// word and whatever punctuation separates it from the subject.
var issuePrefix = regexp.MustCompile(
	`^\s*(?:\x{7b2c}\s*)?\d+\s*[\x{671f}\x{96c6}\x{8bdd}][\s\x{00b7}\x{3001},:-]*`)

// videoKindLabel names the version a video is, empty for the plain cut: the
// second line of a cell only appears when it says something the first does not.
func videoKindLabel(m locales.Messages, kind episodes.Kind) string {
	switch kind {
	case episodes.KindPure:
		return m.PanelKindPure()
	case episodes.KindExtra:
		return m.PanelKindExtra()
	case episodes.KindTrailer:
		return m.PanelKindTrailer()
	case episodes.KindBehind:
		return m.PanelKindBehind()
	}
	return ""
}

// joinWords puts the pieces of a cell's second line back together.
func joinWords(parts []string) string {
	out := ""
	for _, part := range parts {
		if part == "" {
			continue
		}
		if out != "" {
			out += " "
		}
		out += part
	}
	return out
}

// tabContent is the body under the tab rail; the overview tab shows the full
// synopsis, the others list cast or crew.
func (p *Page) tabContent(c *ui.Context, t *ui.Theme, m locales.Messages) {
	switch p.tab {
	case tabOverview:
		p.synopsis(c, t, m)
	case tabCast:
		p.roster(c, t, m, m.TabCast(), p.cast())
	case tabCrew:
		p.roster(c, t, m, m.TabCrew(), p.crew())
	}
}

// synopsis is the overview tab's body: the long text the title's short blurb
// cuts off. The switch at the end of that blurb already sets how much of it the
// page shows, so this section prints the text without offering the switch again,
// and the page never shows one copy truncated beside another one whole.
func (p *Page) synopsis(c *ui.Context, t *ui.Theme, m locales.Messages) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Text(c, m.AboutEyebrow()).FontSize(10).LetterSpacing(2).TextColor(t.TextMuted)
		ui.Text(c, m.AboutTitle()).FontSize(16).Bold().TextColor(t.Text)
		if p.detail.Overview == "" {
			ui.Text(c, m.EmptyTab()).FontSize(13).TextColor(t.TextMuted)
			return
		}
		ui.Text(c, p.detail.Overview).FontSize(13.5).LineHeight(1.75).TextColor(t.TextMuted)
	})
}

// cast is the roster of actors the title page shows: the source's own roster
// when it published one, and the plain list of actors on a source that names no
// roles. Both paths come out as members, so one renderer covers both.
func (p *Page) cast() []source.CastMember {
	if len(p.detail.Cast) > 0 {
		return p.detail.Cast
	}
	return membersOf(p.detail.Actors)
}

// crew is the same for the people behind the camera: the source's roster with
// the job each of them did, or its plain list of directors.
func (p *Page) crew() []source.CastMember {
	if len(p.detail.Crew) > 0 {
		return p.detail.Crew
	}
	return membersOf(p.detail.Directors)
}

func membersOf(names []string) []source.CastMember {
	out := make([]source.CastMember, 0, len(names))
	for _, name := range names {
		if name != "" {
			out = append(out, source.CastMember{Name: name})
		}
	}
	return out
}

// roster shows the people a tab credits, one card each: the name, and the role
// the source named under it. A source that names no roles still reads, as one
// line of names per card, so the page never invents a role to fill the space.
func (p *Page) roster(c *ui.Context, t *ui.Theme, m locales.Messages, title string, people []source.CastMember) {
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Text(c, title).FontSize(14).Bold().TextColor(t.Text)
		if len(people) == 0 {
			ui.Text(c, m.EmptyTab()).FontSize(13).TextColor(t.TextMuted)
			return
		}
		s := design.DetailSurfaces(t)
		ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
			for _, person := range people {
				ui.Row(c).Radius(999).Padding(6, 14).Background(s.TagBg).Border(1, s.TagBorder).
					Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, person.Name).FontSize(12.5).TextColor(t.Text)
					if person.Role != "" {
						ui.Text(c, person.Role).FontSize(12).TextColor(t.TextMuted)
					}
				})
			}
		})
	})
}

// aboutFooter lays out the title's full metadata and tags as a quiet borderless
// footer under the tabs, replacing the heavy right-hand card rail.
func (p *Page) aboutFooter(c *ui.Context, t *ui.Theme, m locales.Messages) {
	s := design.DetailSurfaces(t)
	ui.Column(c).FillWidth().Padding(18, 0, 0, 0).Gap(12).Children(func() {
		ui.Box(c).FillWidth().Height(1).Background(s.CardBorder)
		ui.Row(c).FillWidth().Wrap().Gap(24).Children(func() {
			if len(p.detail.Directors) > 0 {
				p.fieldRow(c, t, m.FieldDirectors(), strings.Join(p.detail.Directors, m.ListSeparator()))
			}
			if len(p.detail.Actors) > 0 {
				p.fieldRow(c, t, m.FieldActors(), strings.Join(p.detail.Actors, m.ListSeparator()))
			}
		})
		if len(p.detail.Tags) > 0 {
			ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
				for _, tag := range p.detail.Tags {
					ui.Row(c).Radius(999).Padding(4, 11).Background(s.TagBg).Border(1, s.TagBorder).Children(func() {
						ui.Text(c, tag).FontSize(11.5).TextColor(s.TagInk)
					})
				}
			})
		}
	})
}

func (p *Page) fieldRow(c *ui.Context, t *ui.Theme, label, value string) {
	ui.Row(c).AlignItems(ui.Start).Gap(10).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, value).FontSize(12.5).TextColor(t.Text)
	})
}

func (p *Page) stateView(c *ui.Context, t *ui.Theme, m locales.Messages, text string) {
	ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		ui.Text(c, text).FontSize(14).TextColor(t.TextMuted)
	})
}

func (p *Page) errorView(c *ui.Context, t *ui.Theme, m locales.Messages) {
	ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Gap(12).Children(func() {
		ui.Text(c, m.DetailError()).FontSize(18).Bold().TextColor(t.Text)
		if p.err != nil {
			ui.Text(c, p.err.Error()).FontSize(12).TextColor(t.TextMuted).MaxLines(3)
		}
		retry := ui.ButtonBase(c).Height(34).Radius(10).PaddingX(16).Label(m.Retry()).
			Background(t.Inverse).TextColor(t.InverseText)
		if retry.Hovered() {
			retry.Background(t.Inverse.Mix(t.InverseText, 0.08))
		}
		retry.Children(func() { ui.Text(c, m.Retry()).FontSize(12).Bold().TextColor(t.InverseText) })
		if retry.Clicked() {
			p.Retry()
		}
	})
}

// videoCount is how many videos the title page can actually offer: the parsed
// list when it is loaded, and the source's own count before that. A variety
// source numbers its issues in the titles, so its count field is empty and the
// loaded list is the only honest number to print.
func (p *Page) videoCount() int {
	if len(p.episodes) > 0 {
		return len(p.episodes)
	}
	return p.detail.EpisodeCount
}

// kindLabel names a media kind with the words of its category tab.
func kindLabel(m locales.Messages, kind source.Kind) string {
	switch kind {
	case source.Movie:
		return m.CategoryMovie()
	case source.Series:
		return m.CategorySeries()
	case source.Anime:
		return m.CategoryAnime()
	case source.Variety:
		return m.CategoryVariety()
	default:
		return ""
	}
}

func sourceName(src source.Source) string {
	if src == nil {
		return "—"
	}
	return src.Name()
}

func pageInset(width float32) float32 {
	if design.Docked(width) {
		return design.NarrowGutter
	}
	return 48
}

func clamp(value, low, high float32) float32 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

// clock writes a duration in the page's own units: "42 minutes", "1 hour 5
// minutes", as the library measures it.
func clock(m locales.Messages, d time.Duration) string {
	hours := int(d / time.Hour)
	minutes := int(d/time.Minute) % 60
	var parts []string
	if hours > 0 {
		parts = append(parts, strconv.Itoa(hours)+" "+m.HoursShort())
	}
	if minutes > 0 || hours == 0 {
		parts = append(parts, strconv.Itoa(minutes)+" "+m.MinutesShort())
	}
	return strings.Join(parts, m.ListSeparator())
}

// episodeClock formats an episode's runtime as mm:ss, or h:mm:ss past an hour.
func episodeClock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d / time.Second)
	h, m, s := total/3600, (total/60)%60, total%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}
