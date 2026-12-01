package detail

import (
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
	posterRatio    = 1.5
	railWidth      = 340
	episodeRatio   = 1.55
	minEpisodeWide = 96
	backButtonSize = 40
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
		ui.Column(c).FillWidth().Padding(top, inset, 48+design.BottomClearance(width), inset).
			Gap(26).Children(func() {
			p.hero(c, t, m, width)
			p.mainAndRail(c, t, m, width)
		})
	})
}

// hero is the poster beside the title block.
func (p *Page) hero(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	posterW := clamp(width*0.26, 200, 320)
	if design.Docked(width) {
		posterW = clamp(width*0.55, 160, 240)
		ui.Column(c).FillWidth().Gap(22).Children(func() {
			p.poster(c, t, posterW)
			p.titleBlock(c, t, m, width, false)
		})
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(34).Children(func() {
		p.poster(c, t, posterW)
		p.titleBlock(c, t, m, width, true)
	})
}

func (p *Page) poster(c *ui.Context, t *ui.Theme, w float32) {
	frame := ui.Box(c).Width(w).Height(w*posterRatio).Radius(16).Clip().
		Background(t.Surface).Shadow(0, 20, 44, 0, design.PosterShadow())
	frame.Children(func() {
		if p.deps.Images != nil {
			if bitmap := p.deps.Images.Bitmap(p.detail.PosterURL); bitmap != nil {
				ui.Image(c, bitmap).Fill().Fit(ui.Cover)
			}
		}
	})
}

func (p *Page) titleBlock(c *ui.Context, t *ui.Theme, m locales.Messages, width float32, grow bool) {
	s := design.DetailSurfaces(t)
	column := ui.Column(c).Gap(14)
	if grow {
		column.Grow(1)
	} else {
		column.FillWidth()
	}
	column.Children(func() {
		p.tagRow(c, t, s, p.detail.Tags, 6)

		titleSize := clamp(width*0.032, 30, 48)
		ui.Text(c, p.detail.Title).FontSize(titleSize).Bold().TextColor(t.Text).MaxLines(2)

		p.metaChips(c, t, m, s)

		if p.detail.Overview != "" {
			// The synopsis is cut to a few lines here, and the switch that gives
			// the rest sits at the end of the copy it expands, so the reader
			// never has to hunt for it further down the page.
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				overview := ui.Text(c, p.detail.Overview).FillWidth().FontSize(13.5).LineHeight(1.7).
					TextColor(t.TextMuted)
				if !p.expanded {
					overview.MaxLines(3)
				}
				// The switch sits on the copy's own line, at its left, so it
				// reads as the end of the text instead of a link pushed aside.
				p.expandToggle(c, t, m)
			})
		}

		p.actions(c, t, m)
	})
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

// tagRow lays the leading tags out as outlined pills.
func (p *Page) tagRow(c *ui.Context, t *ui.Theme, s design.Surfaces, tags []string, limit int) {
	if len(tags) == 0 {
		return
	}
	if limit > 0 && len(tags) > limit {
		tags = tags[:limit]
	}
	ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
		for _, tag := range tags {
			ui.Row(c).Radius(7).Padding(4, 11).Background(s.TagBg).Border(1, s.TagBorder).Children(func() {
				ui.Text(c, tag).FontSize(12).TextColor(s.TagInk)
			})
		}
	})
}

// metaChips are the quiet metric pills under the title.
func (p *Page) metaChips(c *ui.Context, t *ui.Theme, m locales.Messages, s design.Surfaces) {
	type metric struct{ icon, text string }
	var items []metric
	if p.detail.Year > 0 {
		items = append(items, metric{"calendar-linear", strconv.Itoa(p.detail.Year)})
	}
	if label := kindLabel(m, p.detail.Kind); label != "" {
		items = append(items, metric{"clapperboard-linear", label})
	}
	if p.detail.Area != "" {
		items = append(items, metric{"map-point-linear", p.detail.Area})
	}
	if p.detail.Remarks != "" {
		items = append(items, metric{"fire-linear", p.detail.Remarks})
	}
	if p.detail.EpisodeCount > 0 && p.detail.Remarks == "" {
		items = append(items, metric{"playlist-linear", m.EpisodeCount(p.detail.EpisodeCount)})
	}
	if len(items) == 0 {
		return
	}
	ui.Row(c).FillWidth().Wrap().Gap(10).Children(func() {
		for _, item := range items {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Radius(8).Padding(5, 11).
				Background(s.Chip).Border(1, s.ChipBorder).Children(func() {
				ui.Icon(c, icons.Parse(item.icon)).Size(14, 14).TextColor(s.ChipInk)
				ui.Text(c, item.text).FontSize(12).TextColor(s.ChipInk)
			})
		}
	})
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

func (p *Page) mainAndRail(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	content := width - 2*pageInset(width)
	if design.Docked(width) {
		ui.Column(c).FillWidth().Gap(28).Children(func() {
			p.leftColumn(c, t, m, content)
			p.rail(c, t, m, 0)
		})
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(32).Children(func() {
		left := ui.Column(c).Grow(1).Gap(28)
		left.Children(func() { p.leftColumn(c, t, m, content-railWidth-32) })
		p.rail(c, t, m, railWidth)
	})
}

// leftColumn is the watching half of the page: the episodes, then the tab rail
// and the body it switches. The rail sits at the foot of the episode grid and
// touches the body, so a switch changes the text immediately below it instead of
// far above it.
func (p *Page) leftColumn(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	ui.Column(c).FillWidth().Gap(22).Children(func() {
		p.watchSection(c, t, m, width)
		p.tabRail(c, t, m)
		p.tabContent(c, t, m)
	})
}

// watchSection is the episodes and the one line that says where they come
// from. The source is named once, here, beside the episodes it serves; the copy
// above the episodes no longer repeats it.
func (p *Page) watchSection(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	ui.Column(c).FillWidth().Gap(16).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.End).Children(func() {
			ui.Column(c).Gap(3).Children(func() {
				ui.Text(c, m.WatchEyebrow()).FontSize(10).LetterSpacing(2).TextColor(t.TextMuted)
				ui.Text(c, m.EpisodesTitle()).FontSize(20).Bold().TextColor(t.Text)
			})
			ui.Spacer(c)
			if n := len(p.episodes); n > 0 {
				ui.Text(c, m.EpisodeCount(n)).FontSize(12).TextColor(t.TextMuted)
			}
		})

		p.sourceRow(c, t, m)

		if len(p.episodes) == 0 {
			ui.Text(c, m.EmptyTab()).FontSize(13).TextColor(t.TextMuted)
			return
		}
		p.episodeGrid(c, t, m, width)
	})
}

// sourceRow names the source serving these episodes and, under it, the title
// the player would open. It is the page's only source line, so the name and its
// caption read as one statement about the episode grid beside them.
func (p *Page) sourceRow(c *ui.Context, t *ui.Theme, m locales.Messages) {
	s := design.DetailSurfaces(t)
	ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Text(c, m.PlaybackSource()).FontSize(12).TextColor(t.TextMuted)
		ui.Row(c).Radius(8).Padding(5, 12).Background(s.Chip).Border(1, s.ChipBorder).Children(func() {
			ui.Text(c, sourceName(p.deps.Source)).FontSize(12).Bold().TextColor(t.Text)
		})
		ui.Text(c, m.CurrentPlaying(p.detail.Title)).FontSize(12).TextColor(t.TextMuted)
	})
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
	gridColumns            = 6
	gridCellHeight float32 = 34
	gridGap        float32 = 6
)

// episodeGrid is the list of a title's videos, in the shape the title itself
// calls for. A variety show hangs several videos off each issue, so it gets one
// band per issue with the days under it; everything else is a season that counts
// up one video per number, which reads as a matrix of numbers. A series is never
// put in bands, whether or not its names happen to carry dates: the issue and the
// day have nothing to tell apart there, and every band would print the same word.
func (p *Page) episodeGrid(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	items := episodes.Parse(p.episodes)
	if p.readsAsMatrix(items) {
		p.episodeMatrix(c, t, m, items, width)
		return
	}
	issues := groupByIssue(episodeDays(items))
	ui.Column(c).FillWidth().Gap(22).Children(func() {
		for _, issue := range issues {
			p.issueBand(c, t, m, issue)
		}
	})
}

// readsAsMatrix is whether this title's videos are a line of numbers rather than
// a set of issues. The media kind settles it where the source states one, since
// the bands exist for the variety show and nothing else is shaped that way; where
// the source states no kind, or a kind this page has no opinion on, the items
// themselves are asked whether they count up.
func (p *Page) readsAsMatrix(items []episodes.Item) bool {
	switch p.detail.Kind {
	case source.Variety:
		return false
	case source.Series, source.Anime, source.Movie:
		return episodes.Runs(items)
	}
	return episodes.Runs(items)
}

// matrixCellWidth is one cell's width in a grid of gridColumns: the width the
// grid is laid out in, less the gaps between the columns, split evenly. The width
// is computed here rather than given to the cells as a percentage, because a
// wrapping row does not break where a percentage says: it breaks on the size the
// cells measure at, and a percentage basis is not part of that size, so a season
// of six would put five cells on the first line and the sixth alone on the next.
func matrixCellWidth(width float32) float32 {
	return (width - gridGap*(gridColumns-1)) / gridColumns
}

// episodeMatrix is the season as a matrix of numbers. A video numbered off the
// run (a special the source tagged 0) is not an episode and has no cell of its
// own: it sits under the matrix as a row, named by what it is.
func (p *Page) episodeMatrix(c *ui.Context, t *ui.Theme, m locales.Messages, items []episodes.Item, width float32) {
	numbered := episodes.Numbered(items)
	cellW := matrixCellWidth(width)
	ui.Row(c).FillWidth().Wrap().Gap(gridGap).Children(func() {
		for _, item := range numbered {
			p.episodeCell(c, t, m, item, cellW)
		}
	})
	specials := make([]episodes.Item, 0, len(items)-len(numbered))
	for _, item := range items {
		if item.EP <= 0 {
			specials = append(specials, item)
		}
	}
	if len(specials) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(2).Children(func() {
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

// episodeCell is one number in the season: the number alone is what a viewer
// counts by, so the name and the cut stay reachable from the tooltip instead of
// crowding the cell.
func (p *Page) episodeCell(c *ui.Context, t *ui.Theme, m locales.Messages, item episodes.Item, width float32) {
	selected := item.Index == p.selected
	bg, border, ink := design.EpisodeChip(t, selected)
	button := ui.ButtonBase(c).Key("episode:"+item.Episode.ID).
		Width(width).Height(gridCellHeight).Radius(6).
		Background(bg).Border(1, border).
		Label(m.EpisodeNumber(strconv.Itoa(item.EP))).Tooltip(item.Raw)
	if selected {
		button.Border(1, design.PlayerPanelSeat(t))
	}
	button.Children(func() {
		ui.Text(c, strconv.Itoa(item.EP)).FontSize(13).TextColor(ink).LineHeight(1)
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
	ui.Column(c).FillWidth().Gap(6).Children(func() {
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
		ui.Column(c).Width(74).Gap(3).Padding(0, 2, 2, 2).Children(func() {
			if !day.Date.IsZero() {
				ui.Text(c, day.Date.Format("2006-01-02")).FontSize(11).
					TextColor(t.TextMuted).NoWrap()
			}
			ui.Text(c, strconv.Itoa(len(day.Items))).FontSize(10).
				TextColor(design.PlayerPanelQuiet(t)).NoWrap()
		})
		ui.Column(c).Grow(1).Gap(1).Children(func() {
			for _, item := range day.Items {
				p.episodeRow(c, t, m, item)
			}
		})
	})
}

// episodeRow is one video: its version on the left where the eye can compare
// them down the band, its subject taking the rest of the line and giving up a
// word only when the line runs out.
func (p *Page) episodeRow(c *ui.Context, t *ui.Theme, m locales.Messages, item episodes.Item) {
	selected := item.Index == p.selected
	bg, _, ink := design.EpisodeChip(t, selected)
	kind := videoKindLabel(m, item.Kind)
	subject := subjectOf(m, item)
	if subject == "" {
		// The version is the whole of what this row says: naming both would
		// print the same word twice.
		kind, subject = "", kind
	}
	label := joinWords([]string{kind, subject})
	button := ui.ButtonBase(c).Key("episode:" + item.Episode.ID).FillWidth().Height(34).Radius(8).
		PaddingX(10).AlignItems(ui.Center).Gap(10).Background(ui.Transparent).
		Label(label)
	if selected {
		button.Border(1, design.PlayerPanelSeat(t))
	}
	if button.Hovered() {
		button.Background(bg)
	}
	button.Children(func() {
		ui.Box(c).Width(2).Height(14).Radius(1).Background(ui.Transparent)
		// The version holds a fixed slot so the subjects start on one line: a
		// column of words read down tells the cuts apart at a glance.
		ui.Row(c).Width(52).Justify(ui.End).Children(func() {
			if kind != "" {
				ui.Text(c, kind).FontSize(11).TextColor(design.PlayerPanelQuiet(t)).NoWrap()
			}
		})
		ui.Text(c, subject).FontSize(12.5).TextColor(ink).MaxLines(1)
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

// rail is the right-hand collection, profile and tag cards.
func (p *Page) rail(c *ui.Context, t *ui.Theme, m locales.Messages, w float32) {
	column := ui.Column(c).Gap(18)
	if w > 0 {
		column.Width(w)
	} else {
		column.FillWidth()
	}
	column.Children(func() {
		p.collectionCard(c, t, m)
		p.profileCard(c, t, m)
		p.tagCard(c, t, m)
	})
}

func (p *Page) card(c *ui.Context, t *ui.Theme) ui.Element {
	s := design.DetailSurfaces(t)
	box := ui.Column(c).FillWidth().Gap(12).Radius(16).Padding(18).
		Background(s.Card).Border(1, s.CardBorder)
	return box
}

// collectionCard is the rail's account of the title in the viewer's own
// collection: how many episodes it has and where they left off. Following is
// the page's decision, taken once in the action row above, so this card does
// not offer it a second time.
func (p *Page) collectionCard(c *ui.Context, t *ui.Theme, m locales.Messages) {
	p.card(c, t).Children(func() {
		ui.Text(c, m.Collection()).FontSize(14).Bold().TextColor(t.Text)
		if n := p.videoCount(); n > 0 {
			p.fieldRow(c, t, m.FieldEpisodes(), strconv.Itoa(n))
		}
		if p.deps.Library != nil {
			if progress, ok := p.deps.Library.ProgressOf(p.ref); ok && progress.Episode.Number > 0 {
				p.fieldRow(c, t, m.TabOverview(), m.EpisodeNumber(strconv.Itoa(progress.Episode.Number)))
				if left := progress.Remaining(); left > 0 {
					p.fieldRow(c, t, m.CollectionLeft(), clock(m, left))
				}
				return
			}
		}
		ui.Text(c, m.CollectionNothing()).FontSize(12).TextColor(t.TextMuted)
	})
}

func (p *Page) profileCard(c *ui.Context, t *ui.Theme, m locales.Messages) {
	p.card(c, t).Children(func() {
		ui.Text(c, m.ProfileInfo()).FontSize(14).Bold().TextColor(t.Text)
		if label := kindLabel(m, p.detail.Kind); label != "" {
			p.fieldRow(c, t, m.FieldType(), label)
		}
		if p.detail.Area != "" {
			p.fieldRow(c, t, m.FieldArea(), p.detail.Area)
		}
		if p.detail.Year > 0 {
			p.fieldRow(c, t, m.FieldYear(), strconv.Itoa(p.detail.Year))
		}
		if p.detail.Remarks != "" {
			p.fieldRow(c, t, m.FieldStatus(), p.detail.Remarks)
		}
		if len(p.detail.Directors) > 0 {
			p.fieldRow(c, t, m.FieldDirectors(), strings.Join(p.detail.Directors, m.ListSeparator()))
		}
		if len(p.detail.Actors) > 0 {
			p.fieldRow(c, t, m.FieldActors(), strings.Join(p.detail.Actors, m.ListSeparator()))
		}
	})
}

func (p *Page) tagCard(c *ui.Context, t *ui.Theme, m locales.Messages) {
	if len(p.detail.Tags) == 0 {
		return
	}
	s := design.DetailSurfaces(t)
	p.card(c, t).Children(func() {
		ui.Text(c, m.TagsLabel()).FontSize(14).Bold().TextColor(t.Text)
		ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
			for _, tag := range p.detail.Tags {
				ui.Row(c).Radius(999).Padding(4, 11).Background(s.TagBg).Border(1, s.TagBorder).Children(func() {
					ui.Text(c, tag).FontSize(11.5).TextColor(s.TagInk)
				})
			}
		})
	})
}

func (p *Page) fieldRow(c *ui.Context, t *ui.Theme, label, value string) {
	ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(12).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).Width(64)
		ui.Text(c, value).FontSize(12.5).TextColor(t.Text).Grow(1)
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
