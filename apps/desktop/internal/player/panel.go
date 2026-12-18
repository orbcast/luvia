package player

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/episodes"
	"luvia/apps/desktop/internal/icons"
	"luvia/apps/desktop/locales"
)

// The episode panel's own geometry. The matrix is six across because a season
// of a dozen or of three hundred both read as a grid at that width, and the
// rows are shallow enough that a whole season sits under the header without
// pushing the summary off the panel.
const (
	gridColumns            = 6
	gridCellHeight float32 = 34
	gridGap        float32 = 6
	// groupFold is how many videos of one issue the grouped list shows before
	// folding the rest behind a count: an issue with ten cuts would otherwise
	// bury the issue after it.
	groupFold = 6
)

// panelKinds is the order the kind filter offers, after "all". It is the order
// the panel reads a show in, not the order the parser ranks them.
// kindEvery is the filter position that keeps every kind.
const kindEvery episodes.Kind = 255

var panelKinds = []episodes.Kind{
	episodes.KindMain, episodes.KindPure, episodes.KindExtra,
	episodes.KindTrailer, episodes.KindBehind,
}

// choice is the way the viewer last asked this title to be read, or the zero
// choice, which follows whatever the parser read.
func (p *Page) choice() PanelChoice {
	if p.panelChoice == nil {
		return PanelChoice{}
	}
	return p.panelChoice[p.detail.Ref.String()]
}

// setChoice remembers how the viewer reads this title, and writes it out with
// the frame that follows.
func (p *Page) setChoice(choice PanelChoice) {
	if p.detail.Ref.IsZero() {
		return
	}
	choice = choice.clamp()
	if p.choice() == choice {
		return
	}
	if p.panelChoice == nil {
		p.panelChoice = map[string]PanelChoice{}
	}
	p.panelChoice[p.detail.Ref.String()] = choice
	p.panelDirty = true
	p.invalidate()
}

// view is the shape the panel takes now: the viewer's own choice when they made
// one, and otherwise what the parser read off the titles.
func (p *Page) view() PanelView {
	if choice := p.choice(); choice.View != PanelAuto {
		return choice.View
	}
	switch p.reading.Layout {
	case episodes.LayoutGrouped:
		return PanelGrouped
	case episodes.LayoutList:
		return PanelList
	default:
		return PanelGrid
	}
}

// sort is how the videos inside one issue are ordered.
func (p *Page) sort() PanelSort { return p.choice().Sort }

// episodePanel is the episode picker: the line that names what the list holds,
// the way the panel reads this title when the viewer asks, and the list itself.
// The ways to read it sit in a menu beside the close button, so the list starts
// where the panel does.
func (p *Page) episodePanel(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	head := p.listHeading(m)
	if at := p.positionText(m); at != "" {
		head += " " + at
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Height(30).Gap(8).Children(func() {
		ui.Text(c, head).FontSize(12).TextColor(t.TextMuted).NoWrap()
		// The order inside an issue is only a choice for a list that holds
		// whole issues; a matrix counts in order and has nothing to sort. It
		// sits beside what it orders rather than on a line of its own.
		if len(p.items) > 0 && p.sortable() {
			p.sortButton(c, t, m)
		}
		ui.Box(c).Grow(1)
		p.viewMenu(c, t, m)
	})
	if len(p.items) == 0 {
		ui.Text(c, m.EmptyTab()).FontSize(13).TextColor(t.TextMuted)
		return
	}
	switch p.view() {
	case PanelFilter:
		p.filterBody(c, t, m, width)
	case PanelGrouped:
		p.groupedBody(c, t, m, width)
	case PanelList:
		p.listBody(c, t, m, width)
	default:
		p.gridBody(c, t, m, width)
	}
}

// listHeading names what the list under it holds: the issue the viewer is on
// for a grouped list, the kind kept for a filter, and otherwise the show's own
// run of videos.
func (p *Page) listHeading(m locales.Messages) string {
	switch p.view() {
	case PanelGrouped:
		for _, group := range episodes.Groups(p.items) {
			for _, item := range group.Items {
				if item.Index == p.index {
					if group.Special {
						return m.PanelSpecials()
					}
					return m.PanelIssueLabel(strconv.Itoa(group.EP))
				}
			}
		}
	case PanelFilter:
		return p.kindFilterText(m, p.kindValue())
	}
	return m.EpisodesTitle()
}

// positionText is where the matrix stands in the show: the issue the panel is
// showing over the highest one, so a hundred and seventy numbers still read as
// a place in a series rather than as an endless wall of blocks.
func (p *Page) positionText(m locales.Messages) string {
	if p.view() != PanelGrid {
		return ""
	}
	episode, ok := p.current()
	if !ok {
		return ""
	}
	ep := episode.Number
	if ep <= 0 {
		return ""
	}
	last := p.reading.MaxEP
	if last < ep {
		last = ep
	}
	return strconv.Itoa(ep) + " / " + strconv.Itoa(last)
}

// sortable reports whether the current view runs videos of one issue past each
// other, which is the only case where the order between them is a choice.
func (p *Page) sortable() bool {
	switch p.view() {
	case PanelList, PanelFilter, PanelGrouped:
		return true
	}
	return false
}

// sortButton flips the order of the videos inside one issue between the date
// the source gave and the kind of video it is. It sits beside the list heading,
// where the order it changes is what the heading names.
func (p *Page) sortButton(c *ui.Context, t *ui.Theme, m locales.Messages) {
	byKind := p.sort() == PanelByKind
	label := m.PanelSortByDate()
	if byKind {
		label = m.PanelSortByKind()
	}
	// The label carries the order the button switches to rather than the one
	// the list is in: it says what pressing it does, and the rows below
	// already read in their own order.
	button := ui.ButtonBase(c).Key("panel-sort").Height(20).Gap(4).Radius(6).
		Label(label).Background(ui.Transparent)
	if button.Hovered() {
		button.Background(design.PlayerPanelSeat(t))
	}
	button.Children(func() {
		ui.Text(c, label).FontSize(10.5).TextColor(design.PlayerPanelQuiet(t)).NoWrap()
	})
	if button.Clicked() {
		choice := p.choice()
		if byKind {
			choice.Sort = PanelByDate
		} else {
			choice.Sort = PanelByKind
		}
		p.setChoice(choice)
	}
}

// itemAt finds the parsed video behind an episode index.
func (p *Page) itemAt(index int) (episodes.Item, bool) {
	for _, item := range p.items {
		if item.Index == index {
			return item, true
		}
	}
	return episodes.Item{}, false
}

// seenBefore reports whether the viewer has been through this video. A video
// the playback merely opened is not seen: only a run to the end counts.
func (p *Page) seenBefore(item episodes.Item) bool {
	entry, ok := p.watched[item.Key()]
	return ok && entry.Finished
}

// numbered is every video the source numbered, in issue order: the matrix and
// the jump bar only make sense over these.
func (p *Page) numbered() []episodes.Item {
	out := make([]episodes.Item, 0, len(p.items))
	for _, item := range p.items {
		if item.EP > 0 {
			out = append(out, item)
		}
	}
	sortByIssue(out)
	return out
}

// sortByIssue orders videos by issue and then by the panel's own kind rank, so
// a grid cell shows the main cut of an issue rather than whichever came first.
func sortByIssue(items []episodes.Item) {
	// episodes.Groups already sorts within an issue; a flat pass keeps the
	// matrix stable when a source lists its cuts out of order.
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j].EP < items[j-1].EP; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

// partText names the part a video is, empty for a whole video.
func (p *Page) partText(m locales.Messages, part episodes.Part) string {
	switch part {
	case episodes.PartTop:
		return m.PanelPartTop()
	case episodes.PartMiddle:
		return m.PanelPartMiddle()
	case episodes.PartBottom:
		return m.PanelPartBottom()
	}
	return ""
}

// kindText names the kind of video.
func (p *Page) kindText(m locales.Messages, kind episodes.Kind) string {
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
	return m.PanelKindMain()
}

// stateText names how far the viewer is through a video.
func (p *Page) stateText(m locales.Messages, item episodes.Item) string {
	switch {
	case item.Episode.Media.IsZero():
		return m.PanelStateMissing()
	case p.seenBefore(item):
		return m.PanelStateWatched()
	}
	return m.PanelStateUnwatched()
}

// describe is what assistive technology reads for a cell or a row: the issue,
// the part, the topic, the kind, how long it runs and whether it was watched.
func (p *Page) describe(m locales.Messages, item episodes.Item) string {
	parts := make([]string, 0, 6)
	if item.EP > 0 {
		parts = append(parts, m.EpisodeNumber(strconv.Itoa(item.EP)))
	} else {
		parts = append(parts, m.PanelSpecials())
	}
	if part := p.partText(m, item.Part); part != "" {
		parts = append(parts, part)
	}
	if item.Topic != "" {
		parts = append(parts, item.Topic)
	}
	parts = append(parts, p.kindText(m, item.Kind))
	if item.Duration > 0 {
		parts = append(parts, clock(item.Duration))
	}
	parts = append(parts, p.stateText(m, item))
	return joinMeta(parts)
}

// cellTitle is what a cell or a row is called: the topic the parser found, the
// number when the name carried nothing but the issue, and the raw name only for
// a video the numbering does not reach.
func cellTitle(m locales.Messages, item episodes.Item) string {
	if item.Topic != "" {
		return item.Topic
	}
	if item.EP > 0 {
		return m.EpisodeNumber(strconv.Itoa(item.EP))
	}
	if title := item.Title(); title != "" {
		return title
	}
	return m.PanelSpecials()
}

// cell is one video in the matrix: the number alone, tinted by what the viewer
// has done with it, with the accent under the one playing.
func (p *Page) cell(c *ui.Context, t *ui.Theme, m locales.Messages, item episodes.Item, width float32) {
	number := strconv.Itoa(item.EP)
	if item.EP == 0 {
		number = "·"
	}
	current := item.Index == p.index
	seen := p.seenBefore(item)
	missing := item.Episode.Media.IsZero()
	title := cellTitle(m, item)
	label := title
	if seen && !current && !missing {
		// A number the viewer has been through is ticked in its corner, so a
		// season read at a glance says how far in they are.
		label = joinMeta([]string{title, m.PanelStateWatched()})
	}
	button := ui.ButtonBase(c).Key("panel-ep:" + strconv.Itoa(item.Index)).
		Width(width).Height(gridCellHeight).Radius(4).
		Label(label).Tooltip(p.describe(m, item)).
		Background(design.PlayerPanelSeat(t))
	ink := t.Text
	switch {
	case current:
		button.Background(t.Accent).Border(0, ui.Transparent)
		ink = t.AccentText
		button.Current(ui.CurrentItem)
	case missing:
		button.Background(ui.Transparent).Border(1, design.PlayerPanelRule(t)).
			BorderStyle(ui.BorderDashed)
		ink = design.PlayerPanelQuiet(t)
	case seen:
		ink = design.PlayerPanelQuiet(t)
	}
	button.Children(func() {
		ui.Text(c, number).FontSize(13).TextColor(ink).LineHeight(1)
		if seen && !current && !missing {
			ui.Icon(c, icons.Parse("check-linear")).Size(8, 8).
				TextColor(design.PlayerPanelQuiet(t))
		}
	})
	if button.Clicked() {
		p.SelectEpisode(item.Index)
	}
}

// gapCell holds the place of a number the source does not offer, so the rest of
// the season keeps its own positions instead of closing up around the hole.
func (p *Page) gapCell(c *ui.Context, t *ui.Theme, number int, width float32) {
	ui.Box(c).Width(width).Height(gridCellHeight).Radius(4).
		Border(1, design.PlayerPanelRule(t)).BorderStyle(ui.BorderDashed).
		AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ui.Text(c, strconv.Itoa(number)).FontSize(12).TextColor(design.PlayerPanelQuiet(t)).LineHeight(1)
	})
}

// gridBody is the numbered matrix of a show that runs in a line. A long run
// carries the segment rail, always: a season is read by knowing where in it one
// stands, whether it takes one screen or four.
func (p *Page) gridBody(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	items := p.numbered()
	items = p.segmentRail(c, t, m, items, width)
	body := width - 40
	cellW := (body - gridGap*(gridColumns-1)) / gridColumns
	ui.Row(c).FillWidth().Wrap().Gap(gridGap).Children(func() {
		next := 1
		for _, item := range items {
			for ; next < item.EP && p.reading.MaxEP <= 60; next++ {
				p.gapCell(c, t, next, cellW)
			}
			if item.EP >= next {
				next = item.EP + 1
			}
			p.cell(c, t, m, item, cellW)
		}
	})
	p.legend(c, t, m)
	p.nowCard(c, t, m, width)
	p.summary(c, t, m, len(items))
}

// legend names the states a cell can be in, as a line of small words under the
// matrix: three colour blocks would only repeat what the cells already look
// like, and the word is what a reader can search for.
func (p *Page) legend(c *ui.Context, t *ui.Theme, m locales.Messages) {
	states := []struct {
		colour ui.Color
		label  string
	}{
		{t.Accent, m.PanelStatePlaying()},
		{design.PlayerPanelQuiet(t), m.PanelStateWatched()},
		{design.PlayerPanelQuiet(t), m.PanelStateMissing()},
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(14).Children(func() {
		for _, state := range states {
			ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
				ui.Box(c).Size(3, 3).Radius(1.5).Background(state.colour)
				ui.Text(c, state.label).FontSize(10).TextColor(design.PlayerPanelQuiet(t)).NoWrap()
			})
		}
	})
}

// segmentRail splits a long run into blocks of numbers and shows which block
// the matrix holds. The rail is words with an underline rather than a filled
// button, so it reads as a place in the show instead of another action; the
// block holding the viewer is marked even while it is not the block on screen.
func (p *Page) segmentRail(c *ui.Context, t *ui.Theme, m locales.Messages, items []episodes.Item, width float32) []episodes.Item {
	// Every run carries the rail, even when it fits one block: the words say
	// which block the matrix holds, and a season that never says so leaves a
	// viewer counting rows to find out.
	segments := episodes.Segments(p.reading.MaxEP)
	if p.panelSegment < 0 || p.panelSegment >= len(segments) {
		p.panelSegment = 0
	}
	heading := p.listHeading(m)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
		ui.Text(c, heading).FontSize(11).TextColor(t.TextMuted).NoWrap()
		for i, segment := range segments {
			index := i
			label := strconv.Itoa(segment.From) + "-" + strconv.Itoa(segment.To)
			on := index == p.panelSegment
			button := ui.ButtonBase(c).Key("panel-seg:" + strconv.Itoa(index)).
				Grow(1).Height(26).Radius(6).Label(label)
			button.Children(func() {
				ui.Column(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ink := t.TextMuted
					if on {
						ink = t.Text
					}
					ui.Text(c, label).FontSize(11).TextColor(ink).NoWrap()
					bar := ui.Box(c).FillWidth().Height(1.5)
					if on {
						bar.Background(t.Accent)
					}
				})
			})
			if button.Clicked() {
				p.panelSegment = index
				p.invalidate()
			}
		}
	})
	segment := segments[p.panelSegment]
	kept := make([]episodes.Item, 0, len(items))
	for _, item := range items {
		if item.EP >= segment.From && item.EP <= segment.To {
			kept = append(kept, item)
		}
	}
	return kept
}

// nowCard says what the episode on screen is, under the matrix: the number, how
// long it runs and what it is about, so a grid of numbers still names one.
func (p *Page) nowCard(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	item, ok := p.itemAt(p.index)
	if !ok {
		return
	}
	title := cellTitle(m, item)
	var meta []string
	if item.EP > 0 {
		epLabel := m.EpisodeNumber(strconv.Itoa(item.EP))
		if title != epLabel {
			meta = append(meta, epLabel)
		}
	}
	if item.Duration > 0 {
		meta = append(meta, clock(item.Duration))
	}
	ui.Column(c).FillWidth().Radius(8).Padding(12).Gap(4).
		Background(design.PlayerPanelSeat(t)).Children(func() {
		if len(meta) > 0 {
			ui.Text(c, joinMeta(meta)).FontSize(11).TextColor(t.TextMuted)
		}
		ui.Text(c, title).FontSize(12.5).TextColor(t.Text).MaxLines(2)
		if p.detail.Overview != "" {
			ui.Text(c, p.detail.Overview).FontSize(10.5).LineHeight(1.6).
				TextColor(t.TextMuted).MaxLines(2)
		}
	})
}

// summary closes the matrix with how much of the show the viewer has been
// through, and how much time that leaves.
func (p *Page) summary(c *ui.Context, t *ui.Theme, m locales.Messages, total int) {
	watched, minutes := 0, 0
	for _, item := range p.items {
		entry, seen := p.watched[item.Key()]
		if seen && entry.Finished {
			watched++
			continue
		}
		// What is left is what is not seen yet, timed by whatever the log or
		// the source said about each video.
		runs := entry.Duration
		if runs == 0 {
			runs = item.Duration
		}
		if runs > 0 {
			minutes += int(runs / time.Minute)
		}
	}
	line := m.PanelWatched(strconv.Itoa(watched), strconv.Itoa(total))
	if minutes > 0 {
		left := m.TimeLeft(strconv.Itoa(minutes) + " " + m.MinutesShort())
		line = joinMeta([]string{line, left})
	}
	ui.Box(c).FillWidth().PaddingY(6).Border(0, ui.Transparent).Children(func() {
		ui.Text(c, line).FontSize(11).TextColor(t.TextMuted)
	})
}

// groupedBody lists the show issue by issue: the number in a spine at the
// left, the parts and cuts of that issue beside it, in one order on every
// issue so the eye can follow a column down the list.
func (p *Page) groupedBody(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	groups := episodes.Groups(p.items)
	p.jumpBar(c, t, m, groups)
	for _, group := range groups {
		p.group(c, t, m, group, width)
	}
}

// jumpBar is the run of issue numbers the viewer can jump to. It scrolls the
// list to the issue instead of replacing it, so the list keeps one shape.
func (p *Page) jumpBar(c *ui.Context, t *ui.Theme, m locales.Messages, groups []episodes.Group) {
	numbered := make([]episodes.Group, 0, len(groups))
	for _, group := range groups {
		if !group.Special {
			numbered = append(numbered, group)
		}
	}
	if len(numbered) < 2 {
		return
	}
	ui.Row(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, m.PanelJumpTo()).FontSize(10.5).TextColor(t.TextMuted)
		for _, group := range numbered {
			ep := group.EP
			on := false
			for _, item := range group.Items {
				if item.Index == p.index {
					on = true
					break
				}
			}
			button := ui.ButtonBase(c).Key("panel-jump:" + strconv.Itoa(ep)).
				Grow(1).Height(20).Radius(4).Label(strconv.Itoa(ep)).
				TextColor(t.TextMuted)
			if on {
				button.Background(design.PlayerPanelSeat(t)).TextColor(t.Text)
			}
			button.Children(func() {
				ui.Text(c, strconv.Itoa(ep)).FontSize(11).TextColor(t.TextMuted)
			})
			if button.Clicked() {
				p.scrollTo = ep
				p.invalidate()
			}
		}
	})
}

// group is one issue: its number in the spine, its sections beside it.
func (p *Page) group(c *ui.Context, t *ui.Theme, m locales.Messages, group episodes.Group, width float32) {
	folded := p.folded(group)
	spine := strconv.Itoa(group.EP)
	// The count under the number says what it counts. Bare beside a number it
	// read as a place in a series rather than as the videos of this one issue.
	count := m.PanelIssueVideos(strconv.Itoa(len(group.Items)))
	if group.Special {
		spine = m.PanelSpecials()
		count = m.PanelUnnumberedVideos(strconv.Itoa(len(group.Items)))
	}
	box := ui.Row(c).FillWidth().Key("panel-group:" + strconv.Itoa(group.EP)).Gap(10).AlignItems(ui.Start)
	if p.scrollTo == group.EP && group.EP != 0 {
		box.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
		p.scrollTo = 0
	}
	box.Children(func() {
		ui.Column(c).Width(46).Gap(1).AlignItems(ui.End).Children(func() {
			size := float32(24)
			if group.Special {
				size = 12
			}
			ui.Text(c, spine).FontSize(size).FontWeight(500).TextColor(t.Text).LineHeight(1.1)
			ui.Text(c, count).FontSize(9).
				TextColor(design.PlayerPanelQuiet(t)).NoWrap()
		})
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			// The budget is spent down the sections in the order they are read,
			// so an issue folded to six videos shows six and not six of each
			// section: the point of the fold is the length of the issue.
			budget := len(group.Items)
			if folded {
				budget = groupFold
			}
			for _, section := range episodes.Sections(group) {
				if budget <= 0 {
					break
				}
				rows := section.Items
				if len(rows) > budget {
					rows = rows[:budget]
				}
				budget -= len(rows)
				p.section(c, t, m, section.Label, rows)
			}
			if folded && len(group.Items) > groupFold {
				// The count is what this press adds to this issue, not what the
				// whole show still holds: the button sits under one issue.
				rest := strconv.Itoa(len(group.Items) - groupFold)
				more := ui.ButtonBase(c).Key("panel-more:" + strconv.Itoa(group.EP)).
					FillWidth().Height(24).Radius(6).Label(m.PanelShowMore(rest)).
					TextColor(t.TextMuted).Background(ui.Transparent)
				more.Children(func() {
					ui.Text(c, m.PanelShowMore(rest)).FontSize(10.5).TextColor(t.TextMuted)
				})
				if more.Clicked() {
					if p.open == nil {
						p.open = map[int]bool{}
					}
					p.open[group.EP] = true
					p.invalidate()
				}
			}
			if !folded && len(group.Items) > groupFold {
				more := ui.ButtonBase(c).Key("panel-less:" + strconv.Itoa(group.EP)).
					FillWidth().Height(24).Radius(6).Label(m.PanelShowLess()).
					TextColor(t.TextMuted).Background(ui.Transparent)
				more.Children(func() {
					ui.Text(c, m.PanelShowLess()).FontSize(10.5).TextColor(t.TextMuted)
				})
				if more.Clicked() {
					p.open[group.EP] = false
					p.invalidate()
				}
			}
		})
	})
}

// folded reports whether an issue keeps its extra cuts behind a count.
func (p *Page) folded(group episodes.Group) bool {
	if p.open[group.EP] {
		return false
	}
	return len(group.Items) > groupFold
}

// section is one part of an issue: the small heading with its date and a
// hairline, then the videos themselves.
func (p *Page) section(c *ui.Context, t *ui.Theme, m locales.Messages, label episodes.SectionLabel, items []episodes.Item) {
	if len(items) == 0 {
		return
	}
	heading := p.sectionText(m, label)
	date := ""
	for _, item := range items {
		if !item.AirDate.IsZero() {
			date = item.AirDate.Format("01-02")
			break
		}
	}
	ui.Column(c).FillWidth().Gap(1).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, heading).FontSize(10).TextColor(t.TextMuted)
			if date != "" {
				ui.Text(c, date).FontSize(10).TextColor(design.PlayerPanelQuiet(t))
			}
			ui.Box(c).Grow(1).Height(1).Background(design.PlayerPanelRule(t))
		})
		for _, item := range items {
			p.row(c, t, m, item)
		}
	})
}

// sectionText names a section of an issue.
func (p *Page) sectionText(m locales.Messages, label episodes.SectionLabel) string {
	switch label {
	case episodes.SectionTrailer:
		return m.PanelKindTrailer()
	case episodes.SectionTop:
		return m.PanelPartTop()
	case episodes.SectionBottom:
		return m.PanelPartBottom()
	case episodes.SectionMiddle:
		return m.PanelPartMiddle()
	case episodes.SectionExtra:
		return m.PanelKindExtra()
	case episodes.SectionPure:
		return m.PanelKindPure()
	case episodes.SectionBehind:
		return m.PanelKindBehind()
	}
	return m.PanelKindMain()
}

// metaColumn is the fixed width the kind and the length of a row hold at the
// right, so the two read down the list as columns rather than as words that
// stop wherever they end.
const metaColumn float32 = 64

// row is one video inside a section: the topic takes the room, the kind and the
// length sit at the right where they can be read down the column.
func (p *Page) row(c *ui.Context, t *ui.Theme, m locales.Messages, item episodes.Item) {
	p.rowOf(c, t, m, item, "")
}

// rowOf is the same row with the part of what it says that answers a search
// set in the accent, so a hit list shows where the word landed instead of
// leaving the viewer to find it.
func (p *Page) rowOf(c *ui.Context, t *ui.Theme, m locales.Messages, item episodes.Item, term string) {
	title := cellTitle(m, item)
	current := item.Index == p.index
	seen := p.seenBefore(item)
	missing := item.Episode.Media.IsZero()
	// The name is drawn in pieces when the search lands on it, so the row is
	// announced by the mattering part it puts first: the topic, or the whole
	// name when the word was not found inside it.
	name := title
	if term != "" {
		if topic := piecesText(highlight(item.Topic, term), true); topic != "" {
			name = topic
		} else if raw := piecesText(highlight(item.Raw, term), true); raw != "" {
			name = raw
		}
	}
	button := ui.ButtonBase(c).Key("panel-ep:" + strconv.Itoa(item.Index)).
		FillWidth().Height(28).Radius(6).PaddingX(8).AlignItems(ui.Center).Gap(8).
		Label(name).Tooltip(p.describe(m, item)).
		Background(ui.Transparent)
	ink := t.Text
	switch {
	case current:
		button.Background(design.PlayerPanelSeat(t)).Border(0, ui.Transparent)
		button.Current(ui.CurrentItem)
		ink = t.Accent
	case missing:
		ink = design.PlayerPanelQuiet(t)
	case seen:
		ink = design.PlayerPanelQuiet(t)
	}
	button.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			p.mark(c, t, item, current, seen, missing)
			p.title(c, t, title, ink, term)
			if item.Part != episodes.PartNone || item.Kind != episodes.KindMain {
				ui.Text(c, p.kindText(m, item.Kind)).FontSize(9.5).
					TextColor(design.PlayerPanelQuiet(t)).NoWrap().
					Width(metaColumn).TextAlign(ui.End)
			}
			duration := item.Duration
			if duration == 0 {
				if entry, ok := p.watched[item.Key()]; ok {
					duration = entry.Duration
				}
			}
			if duration > 0 {
				ui.Text(c, clock(duration)).FontSize(10.5).
					TextColor(design.PlayerPanelQuiet(t)).NoWrap().
					Width(metaColumn).TextAlign(ui.End)
			}
		})
	})
	if button.Clicked() {
		p.SelectEpisode(item.Index)
	}
}

// piecesText is what a name's pieces say, or nothing when none of them is the
// part the search landed on: a name highlighted into one plain run marks
// nothing, and the row would be announced by a word it does not hold.
func piecesText(pieces []span, onlyHits bool) string {
	out := ""
	for _, piece := range pieces {
		if onlyHits && !piece.hit {
			continue
		}
		out += piece.text
	}
	return out
}

// searchTerm is what the viewer typed, trimmed, or nothing when the field is
// empty.
func (p *Page) searchTerm() string { return strings.TrimSpace(p.panelSearch) }

// title draws a row's name on one line and tints the part of it that answers
// the search.
func (p *Page) title(c *ui.Context, t *ui.Theme, text string, ink ui.Color, term string) {
	ui.Row(c).Grow(1).MaxLines(1).Clip().AlignItems(ui.Center).Children(func() {
		for _, span := range highlight(text, term) {
			colour := ink
			if span.hit {
				colour = t.Accent
			}
			ui.Text(c, span.text).FontSize(12).TextColor(colour).NoWrap()
		}
	})
}

// mark is the narrow slot at the left of a row that says what the viewer did
// with the video: three bars while it plays, a check once it is through, and
// nothing before that.
func (p *Page) mark(c *ui.Context, t *ui.Theme, item episodes.Item, current, seen, missing bool) {
	ui.Box(c).Width(10).Height(12).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		switch {
		case current:
			ui.Row(c).Gap(1.5).AlignItems(ui.Center).Children(func() {
				for _, h := range []float32{5, 9, 4} {
					ui.Box(c).Width(1.5).Height(h).Radius(0.75).Background(t.Accent)
				}
			})
		case seen:
			ui.Icon(c, icons.Parse("check-linear")).Size(11, 11).
				TextColor(design.PlayerPanelQuiet(t))
		}
	})
}

// listBody is the row-per-video list for a show whose names carry a topic but
// which is neither a clean run of numbers nor a clean set of issues.
func (p *Page) listBody(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	items := p.items
	if p.sort() == PanelByKind {
		items = append([]episodes.Item(nil), items...)
		sortByKind(items)
	}
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		for _, item := range items {
			p.row(c, t, m, item)
		}
	})
}

// sortByKind groups a list by kind, keeping the order inside each kind.
func sortByKind(items []episodes.Item) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j].Kind < items[j-1].Kind; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

// filterBody is the searchable list: a field, the kinds with their counts, and
// the videos that answer both. It is the way to a single cut of one issue when
// the show hangs ten of them off every issue.
func (p *Page) filterBody(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	c.Key("panel-search")
	field := ui.SearchField(c, &p.panelSearch).FillWidth().Height(32).
		Label(m.PanelSearchLabel()).Placeholder(m.PanelSearchLabel()).
		FontSize(12).TextColor(t.Text).Background(design.PlayerPanelSeat(t)).
		Radius(8)
	if field.Changed() {
		p.invalidate()
	}
	p.kindPills(c, t, m)
	items := p.filtered()
	ui.Text(c, p.filterSummary(m, items)).FontSize(10.5).TextColor(t.TextMuted)
	if len(items) == 0 {
		ui.Text(c, m.PanelNoMatch()).FontSize(12).TextColor(t.TextMuted)
		return
	}
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		for _, item := range items {
			p.rowOf(c, t, m, item, p.searchTerm())
		}
	})
	// What the filter does to playback is stated, not left to be guessed: a
	// kind kept is a run of that kind only, and clearing it goes back to the
	// order the source gave.
	p.filterLine(c, t, m)
}

// filterSummary is the line over the hits: the kind kept, how many issues the
// hits belong to and how many videos they are, so the list is read with its
// size known before the rows start.
func (p *Page) filterSummary(m locales.Messages, items []episodes.Item) string {
	issues := map[int]bool{}
	for _, item := range items {
		issues[item.EP] = true
	}
	return joinMeta([]string{
		p.kindFilterText(m, p.kindValue()),
		m.PanelIssueCount(strconv.Itoa(len(issues))),
		m.PanelVideoCount(strconv.Itoa(len(items))),
	})
}

// kindPills are the kinds with how many videos of each answer the search, so
// the counts follow the words typed rather than the whole show.
func (p *Page) kindPills(c *ui.Context, t *ui.Theme, m locales.Messages) {
	options := append([]episodes.Kind{kindEvery}, panelKinds...)
	ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
		for i, kind := range options {
			index := i
			value := kind
			count := len(p.filteredBy(value))
			label := joinMeta([]string{p.kindFilterText(m, value), strconv.Itoa(count)})
			on := p.panelKind == index
			button := ui.ButtonBase(c).Key("panel-kind:"+strconv.Itoa(index)).
				Height(24).Radius(12).PaddingX(10).Label(label).
				TextColor(t.TextMuted).Background(ui.Transparent).
				Border(1, design.PlayerPanelRule(t))
			if on {
				button.Background(design.PlayerPanelSeat(t)).TextColor(t.Text).Border(0, ui.Transparent)
			}
			button.Children(func() {
				ui.Text(c, label).FontSize(11).TextColor(t.TextMuted)
			})
			if button.Clicked() {
				p.panelKind = index
				p.invalidate()
			}
		}
	})
	chosen := p.kindFilterText(m, p.kindValue())
	ui.Text(c, m.PanelFound(strconv.Itoa(len(p.filtered())), chosen)).
		FontSize(10.5).TextColor(t.TextMuted)
}

// kindFilterText names one kind filter, or every kind.
func (p *Page) kindFilterText(m locales.Messages, kind episodes.Kind) string {
	if kind == kindEvery {
		return m.CategoryAll()
	}
	return p.kindText(m, kind)
}

// kindValue is the kind the filter names, or kindEvery for every kind.
func (p *Page) kindValue() episodes.Kind {
	if p.panelKind <= 0 || p.panelKind > len(panelKinds) {
		return kindEvery
	}
	return panelKinds[p.panelKind-1]
}

// filtered is the videos that answer the search and the kind at once.
func (p *Page) filtered() []episodes.Item {
	return p.filteredBy(p.kindValue())
}

// filteredBy is the same answer for one kind, which the pills count with.
func (p *Page) filteredBy(kind episodes.Kind) []episodes.Item {
	out := make([]episodes.Item, 0, len(p.items))
	for _, item := range p.items {
		if kind != kindEvery && item.Kind != kind {
			continue
		}
		if !episodes.Match(item, p.panelSearch) {
			continue
		}
		out = append(out, item)
	}
	return out
}

// filterLine closes the filtered list with what playback will do with the
// choice: keep to the kind, or go back to episode order.
func (p *Page) filterLine(c *ui.Context, t *ui.Theme, m locales.Messages) {
	kind := p.kindValue()
	line := m.PanelFilterOff()
	if kind != kindEvery {
		line = m.PanelFilterOn(p.kindFilterText(m, kind))
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Icon(c, icons.Parse("list-linear")).Size(12, 12).TextColor(t.Accent)
		ui.Text(c, line).FontSize(11).TextColor(t.TextMuted).Grow(1).MaxLines(1)
	})
}
