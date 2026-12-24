package detail

import (
	"strconv"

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
)

const (
	// numberColumns are the numbers across at the design's width, none
	// narrower than numberLeast.
	// From a hundred on they are wider, by wideLeast.
	numberColumns, numberLeast, wideLeast = 9, 84, 108
	numberReach                           = 32 // past the page's gutters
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
				v.byEdition()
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
	v.specials(func() []episodes.Item { return specials })
}

// specials are the videos under no number, below those that have one.
func (v *view) specials(items func() []episodes.Item) {
	ui.Show(func() bool { return len(items()) > 0 }, func() {
		v.over(func() string { return v.m().PanelSpecials() }, func() string { return v.m().PanelIssueVideos(strconv.Itoa(len(items()))) })
		v.rows(items)
	})
}

// over heads a list of videos.
func (v *view) over(name, aside func() string) {
	ui.Row().Style(s.Align(s.Baseline), s.Gap(12), s.MarginTop(32), s.MarginBottom(8)).Children(func() {
		page.Heading(name)
		quiet(aside)
	})
}

// choice offers what a list is narrowed to, on one line however many there are.
func (v *view) choice(of *ui.Signal[int], label string, words func() []controls.Word[int]) ui.Element {
	return controls.WordChoice[int]{WordSwitch: controls.WordSwitch[int]{Label: label, Value: of.Get, Choose: of.Set, Size: controls.Middle},
		FromLeft: true, Room: v.width}.View(words).Style(s.MarginLeft(-4))
}
