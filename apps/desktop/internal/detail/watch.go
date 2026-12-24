package detail

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/episodes"
	"luvia/apps/desktop/internal/ghost"
	"luvia/apps/desktop/internal/page"
	"luvia/apps/desktop/internal/picker"
	"luvia/apps/desktop/internal/shape"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/titles"
)

const (
	// numberColumns are the numbers across at the design's width, none
	// narrower than numberLeast.
	// From a hundred on they are wider, by wideLeast.
	numberColumns, numberLeast, wideLeast = 9, 84, 108
	numberReach                           = 32 // past the page's gutters
	rowHeight, dateHeight                 = 44, 24
	issueGap, issueWidth                  = 32, 128
)

// watch is where playback starts: which source and line it comes from, and the
// episodes.
func (v *view) watch() {
	ui.Column().Style(s.MarginTop(56), s.NoShrink(true)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Wrap(true), s.GapY(8)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(16)).Children(func() {
				v.episodesTitle()
				quiet(func() string {
					n := len(v.items.Get())
					if n == 0 {
						n = v.detail.Get().EpisodeCount
					}
					return v.m().EpisodeCount(n)
				})
				v.sources()
			})
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.MarginRight(-12), s.Wrap(true)).Children(func() {
				v.playLines()
				ui.Show(func() bool { return len(v.items.Get()) > 1 }, v.order)
			})
		})
		ui.DynamicOn(func() bool { return v.numbered() }, func(numbered bool) {
			switch {
			case len(ui.Untrack(v.items.Get)) == 0:
				ui.Text(func() string { return v.m().EmptyTab() }).
					Style(design.Body(16, 24, design.Regular), s.TextColor(design.Ink.Alpha(0.7)), s.MarginTop(16))
			case numbered:
				v.numbers()
			default:
				v.byIssue()
			}
		})
	})
}

func (v *view) episodesTitle() {
	ui.Text(func() string { return v.m().EpisodesTitle() }).Role(ui.RoleHeading).Level(2).
		Style(design.Title(32, 48, design.Bold), s.TextColor(design.Ink), s.NoWrap(true))
}

// across is how far the numbers reach past the gutters, but for edge, and how
// many of at least least go in a row.
func (v *view) across(least, edge float32) (reach func() float32, count func() int) {
	reach = func() float32 { return min(numberReach, design.PageGutter(v.size.Get().Width)-edge) }
	return reach, func() int { return min(max(int((v.width()+2*reach())/least), 3), numberColumns) }
}

func quiet(text func() string) ui.Element {
	return ui.Text(text).Style(design.Body(15, 22.5, design.Regular), design.Digits, s.TextColor(design.Ink.Alpha(0.75)), s.NoWrap(true))
}

// sources offers the loaded sources, or names the only one.
func (v *view) sources() {
	name := func(src source.Source) string {
		if src == nil {
			return ""
		}
		return src.Name()
	}
	if len(v.deps.Sources) < 2 {
		quiet(func() string { return name(v.source.Get()) })
		return
	}
	controls.WordMenu[string]{FromLeft: true, Label: func() string { return v.m().SourcesLabel() },
		Value: func() string {
			if src := v.source.Get(); src != nil {
				return src.ID()
			}
			return ""
		}, Choose: v.choose, Options: func() []controls.Option[string] {
			var out []controls.Option[string]
			for _, src := range v.deps.Sources {
				out = append(out, controls.Option[string]{Value: src.ID(), Label: name(src)})
			}
			return out
		}}.View()
}

func (v *view) playLines() {
	ui.Show(func() bool { return v.probing.Get() || len(v.lines.Get()) > 0 }, func() {
		quiet(func() string { return v.m().DetailLineLabel() })
	})
	ui.Show(v.probing.Get, func() {
		ghost.Wait(func() string { return v.m().DetailLinesLoading() }, func(t *ghost.Tide) {
			ui.Row().Style(s.Gap(8), s.Height(40), s.Align(s.Center), s.PaddingX(12)).Children(func() {
				t.Shape(shape.Pill()).Style(s.Size(72, 30))
				t.Shape(shape.Pill()).Style(s.Size(72, 30))
			})
		}).Style(s.Width(s.Auto))
	}, func() {
		controls.WordChoice[string]{WordSwitch: controls.WordSwitch[string]{Label: v.m().DetailLineLabel(), Value: v.line.Get, Choose: v.line.Set, Size: controls.Middle},
			Room: v.lineRoom}.View(func() []controls.Word[string] {
			var words []controls.Word[string]
			for _, l := range v.lines.Get() {
				name := l.Label
				if name == "" {
					name = l.ID
				}
				words = append(words, controls.Word[string]{Value: l.ID, Name: name})
			}
			return words
		})
	})
}

// lineRoom is what the lines have between the heading and the order, or on a
// row of their own.
func (v *view) lineRoom() float32 {
	const label, order, heading = 48, 128, 360
	if room := v.width() - label - order; v.narrow() {
		return room
	} else {
		return room - heading
	}
}

// order turns the episodes around.
func (v *view) order() {
	label := func() string {
		if v.flipped.Get() {
			return v.m().SortLatest()
		}
		return v.m().FilterDefaultSort()
	}
	turn := ui.AnimateTo(func() float32 {
		if v.flipped.Get() {
			return 180
		}
		return 0
	}, design.Water)
	controls.Quiet(label, func() { v.flipped.Set(!v.flipped.Peek()) }).
		Style(s.Height(40), s.PaddingX(12), s.Gap(6), s.MarginLeft(12), design.Body(15, 22.5, design.Medium)).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), controls.Words(design.Ink.Alpha(0.8), design.Ink, design.Fade(design.Quick))).Children(func() {
			controls.Icon("arrows-sort", 16).Style(ui.LivePose(ui.AnimatedPose{Rotate: turn}))
			ui.Text(label)
		})
	})
}

func (v *view) state(item episodes.Item) picker.State {
	switch {
	case item.Index == v.selected.Get():
		return picker.Here
	case v.seen(item):
		return picker.Seen
	default:
		return picker.Ahead
	}
}

// numbers is a season as its numbers, a segment of a long one at a time, with
// what has no number under it.
func (v *view) numbers() {
	segments := episodes.Segments(episodes.MaxEP(ui.Untrack(v.items.Get)))
	if len(segments) > 1 {
		var words []controls.Word[int]
		for i, seg := range segments {
			words = append(words, controls.Word[int]{Value: i, Name: seg.String()})
		}
		v.choice(v.segment, v.m().EpisodesTitle(), func() []controls.Word[int] { return words }).Style(s.MarginTop(12))
	}
	byIndex := map[int]episodes.Item{}
	for _, item := range ui.Untrack(v.items.Get) {
		byIndex[item.Index] = item
	}
	least, edge := float32(numberLeast), float32(0)
	if episodes.MaxEP(ui.Untrack(v.items.Get)) >= 100 {
		least, edge = wideLeast, 8 // the tick beside three digits comes near the window's
	}
	reach, count := v.across(least, edge)
	ui.Box().Style(s.MarginTop(16), s.MarginX(func() float32 { return -reach() })).Children(func() {
		picker.Numbers{Large: true,
			Columns: count,
			Items: func() []picker.Number {
				var out []picker.Number
				for _, item := range v.run() {
					out = append(out, picker.Number{Index: item.Index, EP: item.EP})
				}
				return out
			},
			State: func(n picker.Number) picker.State { return v.state(byIndex[n.Index]) },
			Name: func(n picker.Number, at picker.State) string {
				m := v.m()
				name := m.EpisodeNumber(strconv.Itoa(n.EP))
				if at == picker.Seen {
					name += m.ListSeparator() + m.PanelStateWatched()
				}
				return name
			},
			Tip:  func(n picker.Number) string { return byIndex[n.Index].Raw },
			Pick: v.play,
		}.View()
	})
	var specials []episodes.Item
	for _, item := range ui.Untrack(v.items.Get) {
		if item.EP <= 0 {
			specials = append(specials, item)
		}
	}
	if len(specials) == 0 {
		return
	}
	ui.Row().Style(s.Align(s.Baseline), s.Gap(12), s.MarginTop(32), s.MarginBottom(8)).Children(func() {
		page.Heading(func() string { return v.m().PanelSpecials() })
		quiet(func() string { return v.m().PanelIssueVideos(strconv.Itoa(len(specials))) })
	})
	ui.Column().Style(s.MarginX(-12)).Children(func() {
		for _, item := range specials {
			v.row(item)
		}
	})
}

// choice offers what a list is narrowed to, on one line however many there are.
func (v *view) choice(of *ui.Signal[int], label string, words func() []controls.Word[int]) ui.Element {
	return controls.WordChoice[int]{WordSwitch: controls.WordSwitch[int]{Label: label, Value: of.Get, Choose: of.Set, Size: controls.Middle},
		FromLeft: true, Room: v.width}.View(words).Style(s.MarginLeft(-4))
}

// byIssue is a show whose issues carry several videos each: an issue, its days,
// and the cuts of each day.
func (v *view) byIssue() {
	if kinds := ui.Untrack(v.kinds); len(kinds) > 1 {
		controls.WordSwitch[int]{Value: v.kind.Get, Choose: func(k int) {
			v.kind.Set(k)
			v.issue.Set(anyIssue)
		}, Size: controls.Middle}.View(func() []controls.Word[int] {
			m := v.m()
			words := []controls.Word[int]{{Value: anyKind, Name: m.CategoryAll()}}
			for _, k := range kinds {
				words = append(words, controls.Word[int]{Value: int(k), Name: titles.CutName(m, k)})
			}
			return words
		}).Style(s.MarginTop(12), s.MarginLeft(-4))
	}
	ui.Show(func() bool { return len(v.issues()) > 1 }, func() {
		v.choice(v.issue, v.m().EpisodesTitle(), func() []controls.Word[int] {
			m := v.m()
			words := []controls.Word[int]{{Value: anyIssue, Name: m.AllIssues()}}
			for _, i := range v.issues() {
				words = append(words, controls.Word[int]{Value: i.EP, Name: v.issueName(i.EP)})
			}
			return words
		}).Style(s.MarginTop(4))
	})
	ui.Column().Style(s.MarginTop(24), s.Gap(issueGap)).Children(func() {
		type key struct {
			ep, kind int
			flipped  bool
		}
		ui.For(v.shownIssues, func(i episodes.Issue) key { return key{i.EP, v.kind.Peek(), v.flipped.Peek()} }, v.issueOf)
	})
}

func (v *view) issueName(ep int) string {
	if ep > 0 {
		return v.m().PanelIssueLabel(strconv.Itoa(ep))
	}
	return v.m().PanelSpecials()
}

// dayed reports whether a day stands over its videos, which it need not where
// they are named by it.
func dayed(d episodes.Day) bool {
	return !d.Date.IsZero() && !slices.ContainsFunc(d.Items, episodes.Item.Dated)
}

// alone reports whether videos nobody numbered are the whole list, which then
// needs no name for them.
func (v *view) alone(issue episodes.Issue) bool { return issue.EP <= 0 && len(v.issues()) == 1 }

func (v *view) issueOf(issue episodes.Issue) {
	height := 0
	for _, d := range issue.Days {
		height += len(d.Items) * rowHeight
		if dayed(d) {
			height += dateHeight
		}
	}
	slot := ui.Row().Role(ui.RoleGroup).Label(func() string {
		if v.alone(issue) {
			return v.m().EpisodesTitle()
		}
		return v.issueName(issue.EP)
	}).
		Style(s.Gap(32), s.Align(s.Start), s.NoShrink(true), s.MinHeight(s.Length(max(height, 72))))
	near := slot.InView(ui.InViewOptions{Margin: s.Pad(700, 0)})
	slot.Children(func() {
		ui.Show(near.Get, func() {
			ui.Show(func() bool { return !v.alone(issue) }, func() {
				ui.Column().Style(s.Width(issueWidth), s.NoShrink(true), s.NoWrap(true)).Children(func() {
					ui.Text(func() string { return v.issueName(issue.EP) }).Style(design.Title(28, 36, design.Semibold), design.Digits, s.TextColor(design.Ink))
					ui.Text(func() string { return v.m().PanelIssueVideos(strconv.Itoa(issue.Count())) }).
						Style(design.Body(13, 19.5, design.Regular), s.TextColor(design.Ink.Alpha(0.65)), s.MarginTop(4))
				})
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MarginX(-12)).Children(func() {
				for _, d := range issue.Days {
					if dayed(d) {
						ui.Text(episodes.DayName(d.Date)).Style(s.Height(dateHeight), s.PaddingLeft(12),
							design.Body(13, dateHeight, design.Regular), design.Digits, s.TextColor(design.Ink.Alpha(0.65)))
					}
					for _, item := range d.Items {
						v.row(item)
					}
				}
			})
		})
	})
}

func (v *view) row(item episodes.Item) {
	cut := func() string {
		if item.Kind == episodes.KindMain {
			return ""
		}
		return titles.CutName(v.m(), item.Kind)
	}
	title := func() string {
		if item.Dated() {
			return episodes.DayName(item.AirDate)
		}
		if subject := item.Subject(cut()); subject != "" {
			return subject
		}
		return titles.CutName(v.m(), item.Kind)
	}
	kind := func() string {
		part := titles.PartName(v.m(), item.Part)
		// The version is not said twice where it is all the row has to say.
		if cut() == "" || item.Subject(cut()) == "" {
			return part
		}
		return strings.TrimSpace(part + " " + cut())
	}
	clock := func() string {
		if d := v.length(item); d > 0 {
			return titles.Clock(d)
		}
		return ""
	}
	picker.Row{
		State: func() picker.State { return v.state(item) },
		Name: func() string {
			return strings.Join(strings.Fields(kind()+" "+title()+" "+clock()), " ")
		},
		Tip:   func() string { return item.Raw },
		Title: func() { ui.Text(title).Style(s.SingleLine(true)) },
		Kind:  kind, Time: clock, Pick: func() { v.play(item.Index) },
	}.View()
}
