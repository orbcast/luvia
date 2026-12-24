// Package picker is how an episode is picked, on the title page and in the
// player: bare numbers a drop travels across, or rows of names.
package picker

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/shape"
)

// State is where the viewer stands with one video.
type State int

// The states. A missing one has no video to play.
const (
	Ahead State = iota
	Seen
	Here
	Missing
)

// Number is one episode as its number. A gap in the run has no Index, -1.
type Number struct{ Index, EP int }

// Numbers are episodes as bare numbers. A pale drop follows the pointer across
// them and a solid one rests on the current episode; watched ones step back and
// carry a tick.
type Numbers struct {
	// Large is the title page's size, otherwise the player panel's.
	Large   bool
	Columns func() int
	Items   func() []Number
	State   func(Number) State
	// Words, which may be nil, are what a cell says instead of its number, and
	// the small print under that.
	Words func(Number) (main, under string)
	// Name is what assistive technology reads, Tip the name the source gave.
	Name func(Number, State) string
	Tip  func(Number) string
	Pick func(index int)
	// Made, which may be nil, is told of the current number's cell as it is
	// made.
	Made func(ui.Element)
}

type overDrop struct{ of any }
type hereDrop struct{ of any }

// View makes the numbers.
func (n Numbers) View() ui.Element {
	id, over := new(int), ui.NewSignal(0)
	grid := ui.Box().Role(ui.RoleList).Style(s.Columns(func() s.TrackList { return s.Repeat(n.Columns(), s.Fr(1)) }))
	// The pale drop goes once the pointer leaves them all.
	grid.OnHover(func(in bool) {
		if !in {
			over.Set(0)
		}
	})
	return grid.Children(func() {
		ui.For(n.Items, func(x Number) Number { return x }, func(x Number) { n.cell(id, over, x) })
	})
}

func (n Numbers) cell(id *int, over *ui.Signal[int], x Number) {
	height, blob, tick := float32(56), float32(56), float32(12)
	text := design.Title(21, 31.5, design.Semibold)
	if n.Large {
		height, blob, tick = 80, 80, 16
		text = design.Title(34, 51, design.Semibold)
	}
	main, under := strconv.Itoa(x.EP), ""
	if n.Words != nil {
		main, under = n.Words(x)
	}
	if len(main) > 3 {
		// Four digits stay inside the drop.
		text = design.Title(17, 25.5, design.Semibold)
		if n.Large {
			text = design.Title(27, 40.5, design.Semibold)
		}
	}
	if len(main) > 4 {
		text = design.Title(14, 21, design.Semibold)
		if n.Large {
			text = design.Title(21, 31.5, design.Semibold)
		}
	}
	if under != "" {
		// Two lines share the drop.
		switch {
		case n.Large && len(main) > 3:
			text = design.Title(21, 26, design.Semibold)
		case n.Large:
			text = design.Title(26, 30, design.Semibold)
		case len(main) > 3:
			text = design.Title(15, 19, design.Semibold)
		default:
			text = design.Title(18, 21, design.Semibold)
		}
	}
	state := ui.NewMemo(func() State { return n.State(x) })
	is := func(want State) func() bool { return func() bool { return state.Get() == want } }
	hovered := ui.NewMemo(func() bool { return over.Get() == x.EP })
	drop := func(match any, paint func(ui.Element)) {
		ui.Box().PassThrough(true).Style(controls.Fill, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			paint(ui.Box().Style(s.Size(s.Length(blob)), s.NoShrink(true),
				ui.Animate(&ui.Transition{Animation: design.Water, Position: true, Match: match})))
		})
	}
	b := ui.ButtonBase().Label(func() string { return n.Name(x, state.Get()) }).Tooltip(func() string { return n.Tip(x) }).
		OnHover(func(in bool) {
			if in {
				over.Set(x.EP)
			}
		}).
		OnClick(func() { n.Pick(x.Index) }).Disabled(is(Missing)).
		Style(s.Height(s.Length(height)), s.MinWidth(0), s.Align(s.Center), s.Justify(s.Center), text, design.Digits)
	if n.Made != nil && ui.Untrack(state.Get) == Here {
		n.Made(b)
	}
	ui.Watch(state.Get, func(at, _ State) {
		if at == Here {
			b.Current(ui.CurrentItem)
		} else {
			b.Current(0)
		}
	})
	shape.Paint(b.FocusRing(false), shape.Pill(), shape.NewTone(func() s.Color {
		if b.FocusVisible() {
			return design.FocusVeil
		}
		return design.Clear
	}, design.Fade(design.Instant)))
	b.Children(func() {
		ui.Show(func() bool { return hovered.Get() && state.Get() != Here && state.Get() != Missing }, func() {
			drop(overDrop{id}, func(el ui.Element) { shape.Plain(el, shape.Drop(), design.VeilStrong) })
		})
		ui.Show(is(Here), func() {
			drop(hereDrop{id}, func(el ui.Element) { shape.Alive(el, design.Accent) })
		})
		ui.Column().Style(s.Align(s.Center), s.Dynamic(func() s.Attr {
			switch at := state.Get(); {
			case at == Here:
				return s.TextColor(design.AccentOn)
			case at == Missing:
				return s.TextColor(design.Ink.Alpha(0.3))
			case at == Seen && !hovered.Get():
				return s.TextColor(design.Ink.Alpha(0.55))
			default:
				return s.TextColor(design.Ink)
			}
		}), ui.Animate(&ui.Transition{Animation: design.Fade(design.Tone), Colors: true})).Children(func() {
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				ui.Text(main).Style(s.NoWrap(true))
				ui.Show(is(Seen), func() {
					// Outside the number's own width, so a tick moves no number.
					ui.Box().Style(s.Width(0), s.Height(s.Length(tick))).Children(func() {
						controls.Icon("check", tick).Style(s.Position(s.Absolute), s.Left(4), s.Top(0))
					})
				})
			})
			if under != "" {
				small := design.Body(11, 14, design.Medium)
				if n.Large {
					small = design.Body(12, 16, design.Medium)
				}
				ui.Text(under).Style(small, design.Digits, s.Opacity(0.7), s.NoWrap(true))
			}
		})
	})
}
