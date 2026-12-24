package player

import (
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/episodes"
	"luvia/apps/desktop/internal/page"
	"luvia/apps/desktop/internal/picker"
	"luvia/apps/desktop/internal/shape"
	"luvia/apps/desktop/internal/titles"
)

const (
	panePad     = 28
	gridColumns = 6 // and more where the pane is wide enough for a gridCell each
	gridCell    = 60
	rowsAhead   = 400 // how far out of sight rows are made ready
	headRoom    = 64  // what a word in front of a row of choices takes
	jumpsUpTo   = 20  // issues to jump to as numbers, more of them as a menu
	// groupFold is how many videos of one issue the grouped list shows before
	// folding the rest behind a count, and gapsUpTo the longest run whose
	// missing numbers keep their places.
	groupFold = 6
	gapsUpTo  = 60
)

// panelKinds are the kinds the filter offers after "all", in the order a show is
// read.
var panelKinds = []episodes.Kind{
	episodes.KindMain, episodes.KindPure, episodes.KindExtra, episodes.KindTrailer, episodes.KindBehind,
}

// layout is the shape the pane takes: the viewer's choice, or what the parser
// read off the titles.
func (p *Page) layout() PanelView {
	view := p.choice.Get().View
	if p.items.Get(); view == PanelGrid && p.reading.MaxEP == 0 {
		return PanelList // no video has a number to show
	}
	if view != PanelAuto {
		return view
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

func (p *Page) choose(c PanelChoice) {
	p.choice.Set(c.clamp())
	p.prefs.setPanel(p.title.Peek().Ref, c)
}

// keptKind is the kind the filter keeps playback to, while the filter shows.
func (p *Page) keptKind() (episodes.Kind, bool) {
	if ui.Untrack(p.layout) != PanelFilter {
		return 0, false
	}
	return kindAt(p.kind.Peek())
}

func kindAt(i int) (episodes.Kind, bool) {
	if i <= 0 || i > len(panelKinds) {
		return 0, false
	}
	return panelKinds[i-1], true
}

// answering are the videos matching the search and the i-th kind.
func (p *Page) answering(i int) []episodes.Item {
	var out []episodes.Item
	kind, only := kindAt(i)
	for _, item := range p.items.Get() {
		if (!only || item.Kind == kind) && episodes.Match(item, p.search.Get()) {
			out = append(out, item)
		}
	}
	return out
}

func (p *Page) seen(item episodes.Item) bool { return p.watched.Get()[item.Key()].Finished }

func (p *Page) state(item episodes.Item) picker.State {
	switch {
	case item.Index == p.index.Get():
		return picker.Here
	case item.Episode.Media.IsZero():
		return picker.Missing
	case p.seen(item):
		return picker.Seen
	default:
		return picker.Ahead
	}
}

func (p *Page) length(item episodes.Item) time.Duration {
	if item.Duration > 0 {
		return item.Duration
	}
	if d := p.watched.Get()[item.Key()].Duration; d > 0 {
		return d
	}
	if item.Index == p.index.Get() {
		return p.duration()
	}
	return 0
}

func issueCount(items []episodes.Item) int {
	all := map[int]bool{}
	for _, item := range items {
		all[item.EP] = true
	}
	return len(all)
}

func byKind(items []episodes.Item) []episodes.Item {
	items = slices.Clone(items)
	slices.SortStableFunc(items, func(a, b episodes.Item) int { return int(a.Kind) - int(b.Kind) })
	return items
}

// The words of the pane.

func dim(share float32) s.Attr { return s.TextColor(design.Ink.Alpha(share)) }

func small(text func() string) ui.Element {
	return ui.Text(text).Style(design.Body(13, 19.5, design.Regular), design.Digits, dim(0.7))
}

// itemName is what a video is called: its topic, its number where the name held
// nothing else, or the name the source gave.
func (v *view) itemName(item episodes.Item) string {
	switch {
	case item.Dated():
		return episodes.DayName(item.AirDate)
	case item.Topic != "":
		return item.Topic
	case item.EP > 0:
		return v.m().EpisodeNumber(strconv.Itoa(item.EP))
	case item.Title() != "":
		return item.Title()
	}
	return v.m().PanelSpecials()
}

// describe is all there is to say of a video.
func (v *view) describe(item episodes.Item) string {
	m := v.m()
	name, long, state := m.PanelSpecials(), "", m.PanelStateUnwatched()
	if item.EP > 0 {
		name = m.EpisodeNumber(strconv.Itoa(item.EP))
	}
	if d := v.length(item); d > 0 {
		long = titles.Clock(d)
	}
	switch v.state(item) {
	case picker.Here:
		state = m.PanelStatePlaying()
	case picker.Seen:
		state = m.PanelStateWatched()
	case picker.Missing:
		state = m.PanelStateMissing()
	}
	return dotted(name, titles.PartName(m, item.Part), item.Topic, titles.CutName(m, item.Kind), long, state)
}

// place is the episode playing over the last one, for a run of numbers.
func (v *view) place() string {
	i := v.index.Get()
	all := v.items.Get()
	if v.layout() != PanelGrid || i < 0 || i >= len(all) || all[i].EP <= 0 {
		return ""
	}
	return strconv.Itoa(all[i].EP) + " / " + strconv.Itoa(max(v.reading.MaxEP, all[i].EP))
}

func (v *view) kindName(i int) string {
	if kind, ok := kindAt(i); ok {
		return titles.CutName(v.m(), kind)
	}
	return v.m().CategoryAll()
}

// listName names what the list holds.
func (v *view) listName() string {
	switch v.layout() {
	case PanelGrouped:
		if i, all := v.index.Get(), v.items.Get(); i >= 0 && i < len(all) {
			if all[i].EP <= 0 {
				return v.m().PanelSpecials()
			}
			return v.m().PanelIssueLabel(strconv.Itoa(all[i].EP))
		}
	case PanelFilter:
		return v.kindName(v.kind.Get())
	}
	return v.m().EpisodesTitle()
}

// pane is the list of episodes, a sheet of glass over the picture.
func (v *view) pane() {
	v.list = ui.NewScrollState()
	sheet := ui.ScrollView().TrackScroll(v.list).Scrollbars(false).Role(ui.RoleGroup).Label(func() string { return v.m().EpisodesTitle() }).
		Style(s.Position(s.Absolute), s.Right(0), s.Bottom(0), s.Width(v.paneRoom), s.Height(v.paneTall), s.TextColor(design.Ink),
			s.Dynamic(func() s.Attr {
				if v.below() {
					return s.Of(s.Enter(s.Y(v.paneTall()), s.Opacity(0.4)), s.Exit(s.Y(v.paneTall()), s.Opacity(0)))
				}
				return s.Of(s.Enter(s.X(v.paneRoom()), s.Opacity(0.4)), s.Exit(s.X(v.paneRoom()), s.Opacity(0)))
			}),
			ui.Animate(&ui.Transition{Animation: design.Slide, Pose: true, Opacity: true}))
	shape.Glaze(sheet, shape.Pane{Outline: shape.Round(0), Blur: design.BlurSheet, Lift: 34,
		Tone: shape.Solid(design.Sheet)})
	sheet.Children(func() {
		ui.Column().Style(s.Padding(panePad), s.PaddingTop(v.paneTop), s.NoShrink(true)).Children(func() {
			v.paneHead()
			ui.Show(func() bool { return len(v.lines.Get()) > 0 }, v.paneLines)
			ui.Show(func() bool { return v.title.Get().Overview != "" }, v.paneOverview)
			ui.Row().Style(s.MarginTop(20), s.Height(40), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(v.paneTools)
			ui.Show(func() bool { return len(v.items.Get()) == 0 }, func() {
				ui.Text(func() string { return v.m().EmptyTab() }).Style(design.Body(15, 22.5, design.Regular), s.MarginTop(20))
			}, func() {
				page.SwapBy(page.Cross{In: 10, Out: 6, For: design.PanelSwap}, v.layout, func(l PanelView) {
					switch l {
					case PanelFilter:
						v.filterBody()
					case PanelGrouped:
						v.groupedBody()
					case PanelList:
						v.rows(func() []episodes.Item {
							if v.choice.Get().Sort == PanelByKind {
								return byKind(v.items.Get())
							}
							return v.items.Get()
						}, nil).Style(s.MarginTop(8))
					default:
						v.gridBody()
					}
				})
			})
		})
	})
}

func (v *view) paneHead() {
	ui.Row().Style(s.Align(s.Start), s.Justify(s.SpaceBetween), s.Gap(12), s.NoShrink(true)).Children(func() {
		ui.Column().Style(s.MinWidth(0), s.Shrink(1)).Children(func() {
			ui.Row().Role(ui.RoleHeading).Level(2).Style(s.Align(s.Baseline), s.Gap(12)).Children(func() {
				ui.Text(func() string { return v.title.Get().Title }).Style(design.Title(28, 35, design.Bold), s.MaxLines(2), s.Shrink(1))
				ui.Show(func() bool { return v.place() != "" }, func() {
					ui.Text(v.place).Style(design.Title(15, 18.75, design.Medium), design.Digits, dim(0.7), s.NoShrink(true))
				})
			})
			ui.Text(func() string {
				d, all, year := v.title.Get(), v.items.Get(), ""
				if d.Year > 0 {
					year = strconv.Itoa(d.Year)
				}
				if len(all) == 0 {
					return dotted(titles.KindName(v.m(), d.Kind), year)
				}
				issues := ""
				if v.reading.MaxEP > 0 {
					issues = v.m().PanelIssueCount(strconv.Itoa(issueCount(all)))
				}
				return dotted(titles.KindName(v.m(), d.Kind), issues,
					v.m().PanelVideoCount(strconv.Itoa(len(all))), year)
			}).Style(design.Body(14, 21, design.Regular), design.Digits, dim(0.7), s.MarginTop(4))
		})
		fold := func() string { return v.m().CollapsePanel() }
		b := ui.ButtonBase().Label(fold).Tooltip(fold).OnClick(v.TogglePanel).Style(s.Size(40), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
			s.Hover(s.Rotate(90)), s.Pressed(s.Scale(0.85)), ui.Animate(&ui.Transition{Animation: design.Water, Pose: true}))
		controls.Surface(b, shape.Drop(), controls.Always(design.Veil), controls.Always(design.VeilStrong), design.Fade(design.Quick)).
			Children(func() { controls.Icon("x", 18) })
	})
}

// paneLines are the lines the episode comes from, on one row.
func (v *view) paneLines() {
	ui.Row().Style(s.MarginTop(20), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		small(func() string { return v.m().PlaybackSource() }).Style(s.NoShrink(true))
		controls.WordChoice[string]{WordSwitch: controls.WordSwitch[string]{Label: v.m().PlaybackSource(), Value: v.line.Get, Choose: v.SelectLine, Size: controls.Small},
			FromLeft: true, Room: func() float32 { return v.paneRoom() - 2*panePad - headRoom }}.View(func() []controls.Word[string] {
			var out []controls.Word[string]
			for _, l := range v.lines.Get() {
				name := l.Label
				if name == "" {
					name = l.ID
				}
				out = append(out, controls.Word[string]{Value: l.ID, Name: name})
			}
			return out
		})
	})
}

func (v *view) paneOverview() {
	hint := func() string {
		if v.expanded.Get() {
			return v.m().CollapseAll()
		}
		return v.m().ExpandAll()
	}
	b := ui.ButtonBase().Label(hint).Tooltip(hint).Expanded(v.expanded.Get).OnClick(func() { v.expanded.Set(!v.expanded.Peek()) }).
		Style(s.MarginTop(12), s.NoShrink(true), s.Justify(s.Start))
	controls.Focused(b, shape.Round(8)).Children(func() {
		ui.Text(func() string { return v.title.Get().Overview }).Style(design.Body(14, 22.75, design.Regular), dim(0.8), s.Shrink(1), s.Dynamic(func() s.Attr {
			if v.expanded.Get() {
				return s.MaxLines(0)
			}
			return s.MaxLines(1)
		}))
	})
}

func (v *view) paneTools() {
	ui.Text(func() string { return strings.TrimSpace(v.listName() + " " + v.place()) }).Role(ui.RoleHeading).Level(3).
		Style(design.Body(16, 24, design.Semibold), design.Digits, s.NoWrap(true))
	ui.Show(func() bool { return v.layout() != PanelGrid && len(v.items.Get()) > 0 }, func() {
		name := func() string {
			if v.choice.Get().Sort == PanelByKind {
				return v.m().PanelSortByKind()
			}
			return v.m().PanelSortByDate()
		}
		controls.Quiet(name, func() {
			c := v.choice.Peek()
			c.Sort = PanelByKind - c.Sort
			v.choose(c)
		}).Tooltip(func() string { return v.m().PanelSortLabel() }).Style(s.Height(32), s.PaddingX(10), design.Body(13, 19.5, design.Regular)).Children(func() {
			ui.Text(name).Style(controls.Words(design.Ink.Alpha(0.7), design.Ink, design.Fade(design.Quick)))
		})
	})
	ui.Spacer()
	ui.Box().Style(s.MarginRight(-8), s.NoShrink(true)).Children(func() {
		controls.WordMenu[PanelView]{Small: true, Label: func() string { return v.m().PanelView() }, Value: func() PanelView { return v.choice.Get().View },
			Choose: func(to PanelView) {
				c := v.choice.Peek()
				c.View = to
				v.choose(c)
			}, Options: func() []controls.Option[PanelView] {
				m := v.m()
				return []controls.Option[PanelView]{{Value: PanelAuto, Label: m.PanelViewAuto()}, {Value: PanelGrid, Label: m.PanelViewGrid()},
					{Value: PanelGrouped, Label: m.PanelViewGrouped()}, {Value: PanelList, Label: m.PanelViewList()}, {Value: PanelFilter, Label: m.PanelViewFilter()}}
			}}.View()
	})
}

// run is one video for each number, the main cut where an issue has several.
func (p *Page) run() []episodes.Item {
	var out []episodes.Item
	at := map[int]int{}
	for _, item := range episodes.Numbered(p.items.Get()) {
		if i, ok := at[item.EP]; ok {
			if item.Index == p.index.Get() || out[i].Index != p.index.Get() && item.Kind < out[i].Kind {
				out[i] = item
			}
			continue
		}
		at[item.EP] = len(out)
		out = append(out, item)
	}
	slices.SortStableFunc(out, func(a, b episodes.Item) int { return a.EP - b.EP })
	return out
}

// gridBody is a season as its numbers, with what stands around them.
func (v *view) gridBody() {
	segments := episodes.Segments(v.reading.MaxEP)
	ui.Row().Style(s.MarginTop(4), s.MarginBottom(8), s.Gap(8), s.Align(s.Center)).Children(func() {
		small(func() string { return v.m().EpisodesTitle() }).Style(s.NoShrink(true))
		controls.WordChoice[int]{WordSwitch: controls.WordSwitch[int]{Label: v.m().EpisodesTitle(), Value: v.segment.Get, Choose: v.segment.Set, Size: controls.Small},
			FromLeft: true, Room: func() float32 { return v.paneRoom() - 2*panePad - headRoom }}.View(func() []controls.Word[int] {
			var out []controls.Word[int]
			for i, seg := range segments {
				out = append(out, controls.Word[int]{Value: i, Name: seg.String()})
			}
			return out
		})
	})
	item := func(n picker.Number) (episodes.Item, bool) {
		if all := v.items.Get(); n.Index >= 0 && n.Index < len(all) {
			return all[n.Index], true
		}
		return episodes.Item{}, false
	}
	ui.Box().Style(s.MarginX(-8)).Children(func() {
		picker.Numbers{
			Columns: func() int { return max(gridColumns, int((v.paneRoom()-2*panePad)/gridCell)) },
			Items: func() []picker.Number {
				seg := segments[min(max(v.segment.Get(), 0), len(segments)-1)]
				var out []picker.Number
				next := seg.From
				for _, x := range v.run() {
					if x.EP < seg.From || x.EP > seg.To {
						continue
					}
					for ; next < x.EP && v.reading.MaxEP <= gapsUpTo; next++ {
						out = append(out, picker.Number{Index: -1, EP: next})
					}
					next = x.EP + 1
					out = append(out, picker.Number{Index: x.Index, EP: x.EP})
				}
				return out
			},
			State: func(n picker.Number) picker.State {
				if x, ok := item(n); ok {
					return v.state(x)
				}
				return picker.Missing
			},
			Name: func(n picker.Number, at picker.State) string {
				m := v.m()
				name, state := m.EpisodeNumber(strconv.Itoa(n.EP)), ""
				switch at {
				case picker.Seen:
					state = m.PanelStateWatched()
				case picker.Missing:
					state = m.PanelStateMissing()
				}
				return dotted(name, state)
			},
			Tip: func(n picker.Number) string {
				if x, ok := item(n); ok {
					return v.describe(x)
				}
				return v.m().PanelStateMissing()
			},
			Pick: v.SelectEpisode, Made: v.reveal,
		}.View()
	})
	ui.Row().Style(s.MarginTop(12), s.Gap(20)).Children(func() {
		mark := func(name func() string, figure func()) {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), dim(0.7)).Children(func() { figure(); small(name) })
		}
		dot := func(c s.Color) func() {
			return func() { shape.Plain(ui.Box().Style(s.Size(8)), shape.Drop(), c) }
		}
		mark(func() string { return v.m().PanelStatePlaying() }, dot(design.Accent))
		mark(func() string { return v.m().PanelStateWatched() }, func() { controls.Icon("check", 14) })
		mark(func() string { return v.m().PanelStateMissing() }, dot(design.Ink.Alpha(0.3)))
	})
	v.nowCard()
	specials := func() []episodes.Item {
		return slices.DeleteFunc(slices.Clone(v.items.Get()), func(i episodes.Item) bool { return i.EP > 0 })
	}
	ui.Show(func() bool { return len(specials()) > 0 }, func() {
		ui.Text(func() string { return v.m().PanelSpecials() }).Role(ui.RoleHeading).Level(3).
			Style(design.Body(16, 24, design.Semibold), s.MarginTop(24), s.MarginBottom(4))
		v.rows(specials, nil)
	})
	small(v.leftLine).Style(s.MarginTop(16))
}

// nowCard says what the episode playing is.
func (v *view) nowCard() {
	now := func() (episodes.Item, bool) {
		i, all := v.index.Get(), v.items.Get()
		if i < 0 || i >= len(all) {
			return episodes.Item{}, false
		}
		return all[i], true
	}
	ui.Show(func() bool { _, ok := now(); return ok }, func() {
		card := ui.Column().Style(s.MarginTop(20), s.Padding(20))
		shape.Plain(card, shape.Round(24, 20, 23, 21), design.Veil).Children(func() {
			facts := func() string {
				item, _ := now()
				number, long := "", ""
				if item.Topic != "" && item.EP > 0 {
					number = v.m().EpisodeNumber(strconv.Itoa(item.EP))
				}
				if d := v.length(item); d > 0 {
					long = titles.Clock(d)
				}
				return dotted(number, long)
			}
			ui.Show(func() bool { return facts() != "" }, func() { small(facts) })
			ui.Text(func() string { item, _ := now(); return v.itemName(item) }).
				Style(design.Body(17, 25.5, design.Semibold), s.MarginTop(2), s.MaxLines(2))
			ui.Show(func() bool { return v.title.Get().Overview != "" }, func() {
				ui.Text(func() string { return v.title.Get().Overview }).
					Style(design.Body(13, 21.125, design.Regular), dim(0.75), s.MarginTop(6), s.MaxLines(2))
			})
		})
	})
}

// leftLine is how much of the show was seen, and how long the rest runs.
func (v *view) leftLine() string {
	seen, left := 0, time.Duration(0)
	run := v.run()
	for _, item := range run {
		if v.seen(item) {
			seen++
		} else {
			left += v.length(item).Truncate(time.Minute)
		}
	}
	line, rest := v.m().PanelWatched(strconv.Itoa(seen), strconv.Itoa(len(run))), ""
	if minutes := int(left / time.Minute); minutes > 0 {
		rest = v.m().TimeLeft(strconv.Itoa(minutes) + " " + v.m().MinutesShort())
	}
	return dotted(line, rest)
}

// rows are videos as their names. Term, when given, is a search whose match each
// name shows.
func (v *view) rows(items func() []episodes.Item, term func() string) ui.Element {
	return ui.Column().Role(ui.RoleList).Style(s.MarginX(-12)).Children(func() {
		ui.For(items, func(i episodes.Item) int { return i.Index }, func(i episodes.Item) {
			slot := ui.Box().Style(s.Height(picker.RowHeight), s.NoShrink(true))
			near := slot.InView(ui.InViewOptions{Margin: s.Pad(rowsAhead, 0)})
			slot.Children(func() { ui.Show(near.Get, func() { v.row(i, term) }) })
			if term == nil && ui.Untrack(v.index.Get) == i.Index {
				v.reveal(slot)
			}
		})
	})
}

// reveal brings the video playing into sight as its list opens.
func (v *view) reveal(el ui.Element) {
	c := ui.Current()
	var cancel, look func()
	look = func() {
		b := el.LayoutBounds()
		if b.H == 0 { // not laid out yet
			cancel = c.After(time.Second/60, look)
			return
		}
		// By the layout, not ScrollIntoView: the pane is still sliding in.
		foot, tall := v.size.Peek().Height, ui.Untrack(v.paneTall)
		if b.Y < foot-tall || b.Y+b.H > foot {
			at := ui.Untrack(v.list.Y)
			v.list.ScrollTo(0, at+b.Y+b.H/2-(foot-tall/2))
		}
	}
	cancel = c.After(0, look)
	ui.OnCleanup(func() { cancel() })
}

func (v *view) row(item episodes.Item, term func() string) {
	name := func() string {
		if item.EP > 0 && item.Topic == "" && v.layout() == PanelGrouped {
			// Its number stands beside the group.
			if subject := item.Subject(""); subject != "" {
				return subject
			}
			return titles.CutName(v.m(), item.Kind)
		}
		return v.itemName(item)
	}
	kind := func() string {
		part, cut := "", ""
		// A group files its videos under their parts already.
		if v.layout() != PanelGrouped || v.choice.Get().Sort == PanelByKind {
			part = titles.PartName(v.m(), item.Part)
		}
		if item.Kind != episodes.KindMain || item.Part != episodes.PartNone {
			cut = titles.CutName(v.m(), item.Kind)
		}
		return dotted(part, cut)
	}
	long := func() string {
		if d := v.length(item); d > 0 {
			return titles.Clock(d)
		}
		return ""
	}
	picker.Row{State: func() picker.State { return v.state(item) },
		Name: name, Tip: func() string { return v.describe(item) }, Kind: kind, Time: long,
		Pick: func() { v.SelectEpisode(item.Index) },
		Title: func() {
			if term == nil {
				ui.Text(name).Style(s.SingleLine(true))
				return
			}
			ui.Spans(func() []ui.Span {
				var out []ui.Span
				for _, piece := range highlight(name(), term()) {
					x := ui.Span{Text: piece.text}
					if piece.hit {
						x.Style = s.TextColor(design.Accent)
					}
					out = append(out, x)
				}
				return out
			}).Style(s.SingleLine(true))
		}}.View()
}

// groupedBody is the show issue by issue, with the numbers to jump by.
func (v *view) groupedBody() {
	groups := ui.NewMemoFunc(func() []episodes.Group { return episodes.Groups(v.items.Get()) }, nil)
	places := map[int]ui.Element{}
	holds := func(g episodes.Group) bool {
		return slices.ContainsFunc(g.Items, func(i episodes.Item) bool { return i.Index == v.index.Get() })
	}
	numbered := func() []episodes.Group {
		return slices.DeleteFunc(slices.Clone(groups.Get()), func(g episodes.Group) bool { return g.Special })
	}
	ui.Show(func() bool { return len(numbered()) > 1 }, func() {
		ui.Row().Style(s.MarginTop(8), s.Gap(8), s.Align(s.Start)).Children(func() {
			small(func() string { return v.m().PanelJumpTo() }).Style(s.MarginTop(6), s.NoShrink(true))
			jump := func(ep int) {
				if el, ok := places[ep]; ok {
					el.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center, Animation: &ui.Animation{Duration: design.Word, Ease: design.Standard}})
				}
			}
			if all := ui.Untrack(numbered); len(all) > jumpsUpTo {
				first := all[0].EP
				if i := slices.IndexFunc(all, func(g episodes.Group) bool { return ui.Untrack(func() bool { return holds(g) }) }); i >= 0 {
					first = all[i].EP
				}
				to := ui.NewSignal(first)
				controls.WordMenu[int]{Small: true, FromLeft: true, Label: func() string { return v.m().PanelJumpTo() }, Value: to.Get,
					Choose: func(ep int) { to.Set(ep); jump(ep) }, Options: func() []controls.Option[int] {
						var out []controls.Option[int]
						for _, g := range numbered() {
							out = append(out, controls.Option[int]{Value: g.EP, Label: v.m().PanelIssueLabel(strconv.Itoa(g.EP))})
						}
						return out
					}}.View()
				return
			}
			ui.Row().Style(s.Wrap(true), s.Shrink(1), s.MinWidth(0)).Children(func() {
				ui.For(numbered, func(g episodes.Group) int { return g.EP }, func(g episodes.Group) {
					on := func() bool { return holds(g) }
					b := ui.ButtonBase().Label(func() string { return v.m().PanelIssueLabel(strconv.Itoa(g.EP)) }).
						OnClick(func() { jump(g.EP) }).Style(s.Size(32), s.Align(s.Center), s.Justify(s.Center), design.Body(13, 19.5, design.Regular), design.Digits,
						s.Dynamic(func() s.Attr {
							if on() {
								return s.TextColor(design.Ink)
							}
							return dim(0.75)
						}))
					controls.Surface(b, shape.Drop(), func() s.Color {
						if on() {
							return design.VeilStrong
						}
						return design.Clear
					}, controls.Always(design.VeilStrong), design.Fade(design.Quick)).
						Children(func() { ui.Text(strconv.Itoa(g.EP)) })
				})
			})
		})
	})
	ui.Column().Style(s.MarginTop(16), s.Gap(16)).Children(func() {
		ui.For(groups.Get, func(g episodes.Group) int { return g.EP }, func(g episodes.Group) { places[g.EP] = v.group(g) })
	})
}

func (v *view) group(g episodes.Group) ui.Element {
	total := len(g.Items)
	return ui.Row().Style(s.Gap(24), s.Align(s.Start), s.NoShrink(true)).Children(func() {
		ui.Column().Style(s.Width(52), s.NoShrink(true), s.NoWrap(true)).Children(func() {
			name, look := func() string { return strconv.Itoa(g.EP) }, design.Title(28, 28, design.Semibold)
			if g.EP >= 1000 {
				look = design.Title(21, 28, design.Semibold)
			}
			count := func() string { return v.m().PanelIssueVideos(strconv.Itoa(total)) }
			if g.Special {
				name, look = func() string { return v.m().PanelSpecials() }, design.Title(16, 28, design.Semibold)
				count = func() string { return v.m().PanelUnnumberedVideos(strconv.Itoa(total)) }
			}
			ui.Text(name).Style(look, design.Digits)
			ui.Text(count).Style(design.Body(11, 16.5, design.Regular), dim(0.65), s.MarginTop(4))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			whole := func() bool { return v.open.Get()[g.EP] }
			ui.DynamicOn(func() [2]bool { return [2]bool{whole(), v.choice.Get().Sort == PanelByKind} }, func(how [2]bool) {
				// The budget runs down the sections as they are read: the point
				// of the fold is the length of the issue.
				budget := total
				if !how[0] {
					budget = min(total, groupFold)
				}
				if how[1] {
					v.rows(func() []episodes.Item { return byKind(g.Items)[:budget] }, nil)
					return
				}
				for _, part := range episodes.Sections(g) {
					items := part.Items[:min(len(part.Items), budget)]
					if len(items) == 0 {
						break
					}
					budget -= len(items)
					day := ""
					if i := slices.IndexFunc(items, func(i episodes.Item) bool { return !i.AirDate.IsZero() }); i >= 0 {
						day = items[i].AirDate.Format("01-02")
					}
					rows := func() ui.Element { return v.rows(func() []episodes.Item { return items }, nil) }
					if total == 1 && day == "" {
						rows().Style(s.MarginTop(-6)) // its name beside the number
						return
					}
					ui.Text(func() string { return strings.TrimSpace(v.sectionName(part.Label) + " " + day) }).
						Style(design.Body(12, 18, design.Regular), design.Digits, dim(0.65))
					rows().Style(s.MarginTop(-2))
				}
			})
			if total <= groupFold {
				return
			}
			label := func() string {
				if whole() {
					return v.m().PanelShowLess()
				}
				return v.m().PanelShowMore(strconv.Itoa(total - groupFold))
			}
			controls.Quiet(label, func() {
				next := map[int]bool{g.EP: !v.open.Peek()[g.EP]}
				for ep, on := range v.open.Peek() {
					if ep != g.EP {
						next[ep] = on
					}
				}
				v.open.Set(next)
			}).Style(s.Height(32), s.PaddingX(12), s.MarginLeft(-12), s.AlignSelf(s.Start), design.Body(13, 19.5, design.Medium)).Children(func() {
				ui.Text(label).Style(controls.Words(design.Ink.Alpha(0.7), design.Ink, design.Fade(design.Quick)))
			})
		})
	})
}

func (v *view) sectionName(label episodes.SectionLabel) string {
	m := v.m()
	switch label {
	case episodes.SectionTrailer:
		return titles.CutName(m, episodes.KindTrailer)
	case episodes.SectionTop:
		return m.PanelPartTop()
	case episodes.SectionBottom:
		return m.PanelPartBottom()
	case episodes.SectionMiddle:
		return m.PanelPartMiddle()
	case episodes.SectionExtra:
		return titles.CutName(m, episodes.KindExtra)
	case episodes.SectionPure:
		return titles.CutName(m, episodes.KindPure)
	case episodes.SectionBehind:
		return titles.CutName(m, episodes.KindBehind)
	}
	return titles.CutName(m, episodes.KindMain)
}

// filterBody finds one video among many: by words, and by kind.
func (v *view) filterBody() {
	label := func() string { return v.m().PanelSearchLabel() }
	input := ui.NewSignal(false)
	field := ui.Row().Style(s.MarginTop(8), s.Height(44), s.PaddingX(16), s.Gap(10), s.Align(s.Center), s.NoShrink(true))
	shape.Paint(field, shape.Round(23, 19, 22, 20), shape.NewTone(func() s.Color {
		if input.Get() {
			return design.VeilStrong
		}
		return design.Veil
	}, design.Fade(design.Quick)))
	field.Children(func() {
		controls.Icon("search", 16).Style(dim(0.65))
		ui.TextInputBase(v.search).Label(label).Placeholder(label).OnFocus(input.Set).FocusRing(false).
			Style(s.Grow(1), s.MinWidth(0), design.Body(15, 22.5, design.Regular), s.TextColor(design.Ink), s.PlaceholderColor(design.Ink.Alpha(0.6)))
	})
	controls.WordSwitch[int]{Value: v.kind.Get, Choose: v.kind.Set, Size: controls.Small}.View(func() []controls.Word[int] {
		var out []controls.Word[int]
		for i := range len(panelKinds) + 1 {
			out = append(out, controls.Word[int]{Value: i, Name: v.kindName(i), Body: func() {
				ui.Text(func() string { return dotted(v.kindName(i), strconv.Itoa(len(v.answering(i)))) })
			}})
		}
		return out
	}).Style(s.MarginTop(12), s.MarginLeft(-4))
	found := ui.NewMemoFunc(func() []episodes.Item {
		items := v.answering(v.kind.Get())
		if v.choice.Get().Sort == PanelByKind {
			return byKind(items)
		}
		return items
	}, nil)
	kind := func() string { return v.kindName(v.kind.Get()) }
	small(func() string { return v.m().PanelFound(strconv.Itoa(len(found.Get())), kind()) }).Style(s.MarginTop(12))
	small(func() string {
		return dotted(kind(), v.m().PanelIssueCount(strconv.Itoa(issueCount(found.Get()))), v.m().PanelVideoCount(strconv.Itoa(len(found.Get()))))
	})
	ui.Show(func() bool { return len(found.Get()) == 0 }, func() {
		ui.Text(func() string { return v.m().PanelNoMatch() }).Style(design.Body(15, 22.5, design.Regular), s.MarginTop(20))
	}, func() {
		v.rows(found.Get, func() string { return strings.TrimSpace(v.search.Get()) }).Style(s.MarginTop(8))
	})
	ui.Row().Style(s.MarginTop(16), s.Gap(8), s.Align(s.Center)).Children(func() {
		shape.Plain(ui.Box().Style(s.Size(8), s.NoShrink(true)), shape.Drop(), design.Accent)
		small(func() string {
			if v.kind.Get() == 0 {
				return v.m().PanelFilterOff()
			}
			return v.m().PanelFilterOn(kind())
		})
	})
}
