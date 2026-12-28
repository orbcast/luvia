package controls

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/shape"
)

// Option is one choice of a WordMenu.
type Option[T comparable] struct {
	Value T
	Label string
}

// WordMenu is a drop-down as a word: no box at rest, a pane of glass when open.
type WordMenu[T comparable] struct {
	Label   func() string
	Value   func() T
	Choose  func(T)
	Options func() []Option[T]
	// FromLeft opens the pane from the word's left end rather than its right.
	FromLeft bool
	// Small is the size in the player's pane.
	Small bool
}

// View makes the word and its pane.
func (m WordMenu[T]) View() ui.Element {
	open := ui.NewSignal(false)
	// The select keeps a value of its own; the page's is the one that counts,
	// so a choice goes out through Choose and comes back through Value.
	picked := ui.NewSignal(ui.Untrack(m.Value))
	ui.Watch(m.Value, func(v, _ T) { picked.Set(v) })
	ui.Watch(picked.Get, func(v, _ T) {
		if v != ui.Untrack(m.Value) {
			m.Choose(v)
		}
	})
	height, pad, text := float32(40), float32(14), design.Body(15, 22.5, design.Medium)
	if m.Small {
		height, pad, text = 32, 12, design.Body(13, 19.5, design.Medium)
	}
	sel := ui.SelectBaseOpen(picked, open)
	trigger := sel.Trigger.Label(m.Label).Style(
		s.Height(s.Length(height)), s.PaddingX(pad), s.Gap(6), s.Align(s.Center), s.NoShrink(true),
		text, s.NoWrap(true),
		s.Dynamic(func() s.Attr {
			if open.Get() {
				return s.TextColor(design.Ink)
			}
			return s.TextColor(design.Ink.Alpha(0.8))
		}))
	Surface(trigger, shape.Pill(), func() s.Color {
		if open.Get() {
			return design.Veil
		}
		return design.Clear
	}, Always(design.Veil), design.Fade(design.Tone))
	trigger.Children(func() {
		ui.Text(func() string {
			for _, o := range m.Options() {
				if o.Value == m.Value() {
					return o.Label
				}
			}
			return ""
		})
		turn := ui.AnimateTo(func() float32 {
			if open.Get() {
				return 180
			}
			return 0
		}, design.Water)
		Icon("chevron-down", 16).Style(s.Opacity(0.7), ui.LivePose(ui.AnimatedPose{Rotate: turn}))
	})
	side, origin := s.End, float32(0.85)
	if m.FromLeft {
		side, origin = s.Start, 0.15
	}
	sel.Popup(func(panel ui.Element) { m.pane(panel, sel, origin) }, ui.Placement{Align: side, Offset: 8})
	return trigger
}

// paneMotion opens a pane from its word and closes it a little faster.
var paneMotion = &ui.Transition{Animation: design.Water, Pose: true, Opacity: true}

func (m WordMenu[T]) pane(panel ui.Element, sel *ui.SelectParts[T], origin float32) {
	panel.Style(s.MinWidth(144), s.Padding(8), s.Radius(22), s.Origin(origin, 0),
		ui.Animate(paneMotion), s.Enter(s.Opacity(0), s.Scale(0.86), s.Y(-8)), s.Exit(s.Opacity(0), s.Scale(0.94), s.Y(-4)))
	Raise(panel, shape.Round(22), 22)
	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		for _, o := range ui.Untrack(m.Options) {
			on := func() bool { return m.Value() == o.Value }
			item := sel.Item(o.Value).Label(o.Label).Style(
				s.Height(40), s.PaddingX(14), s.Gap(24), s.Align(s.Center), s.Justify(s.SpaceBetween), s.NoWrap(true),
				s.Dynamic(func() s.Attr {
					if on() {
						return s.Of(design.Body(14, 21, design.Semibold), s.TextColor(design.Ink))
					}
					return s.Of(design.Body(14, 21, design.Regular), s.TextColor(design.Ink.Alpha(0.75)))
				}))
			over := ui.NewSignal(false)
			shape.Paint(item.FocusRing(false).OnHover(over.Set), shape.Round(16), shape.NewTone(func() s.Color {
				if over.Get() || item.FocusVisible() {
					return design.VeilStrong
				}
				return design.Clear
			}, design.Fade(design.Quick)))
			item.Children(func() {
				ui.Text(o.Label)
				ui.Show(on, func() { shape.Plain(ui.Box().Style(s.Size(8)), shape.Drop(), design.Accent) })
			})
		}
	})
}

// Raise makes el an open pane: glass over a blurred backdrop, casting the
// design's one shadow.
func Raise(el ui.Element, o shape.Outline, radius float32) ui.Element {
	return shape.Glaze(el, shape.Pane{Outline: o, Blur: design.BlurPane, Lift: radius,
		Tone: shape.Solid(design.Glass)})
}
