package controls

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/shape"
)

// Word is one choice of a WordSwitch.
type Word[T comparable] struct {
	Value T
	// Name is what assistive technology calls it, and what it shows unless
	// Body makes something else.
	Name string
	Body func()
}

// Size is how large a row of words is set.
type Size struct {
	height, pad float32
	text        s.Attr
}

// Middle is the size of most switches, Large the one beside a page's title and
// Small the one in the player's pane.
var (
	Small  = Size{32, 14, design.Body(13, 19.5, design.Medium)}
	Middle = Size{40, 18, design.Body(15, 22.5, design.Medium)}
	Large  = Size{56, 24, design.Body(26, 39, design.Medium)}
)

// wordGap is what stands between two words.
const wordGap = 2

// dropID tells the drop of one switch from every other's.
type dropID struct{ of any }

// chosen is the outline of the drop under a chosen word.
var chosen = shape.Round(24, 19, 23, 20)

// WordSwitch is a row of plain words with one drop that slides under the chosen
// one. It stands for tabs, chips and segmented controls everywhere.
type WordSwitch[T comparable] struct {
	Label  string
	Value  func() T
	Choose func(T)
	Size   Size
}

// View makes the switch over words, which may change.
func (w WordSwitch[T]) View(words func() []Word[T]) ui.Element {
	id := new(int)
	row := ui.Row().Role(ui.RoleTabList).Label(w.Label).Style(s.Gap(wordGap), s.Align(s.Center), s.Wrap(true))
	return row.Children(func() {
		ui.For(words, func(x Word[T]) T { return x.Value }, func(x Word[T]) { w.word(id, x) })
	})
}

func (w WordSwitch[T]) word(id *int, x Word[T]) {
	on := ui.NewMemo(func() bool { return w.Value() == x.Value })
	b := ui.ButtonBase().Group().Role(ui.RoleTab).Label(x.Name).Checked(on).FocusRing(false).
		OnClick(func() { w.Choose(x.Value) }).
		Style(s.Height(s.Length(w.Size.height)), s.PaddingX(w.Size.pad), s.Align(s.Center), s.NoShrink(true), w.Size.text)
	shape.Paint(b, shape.Pill(), shape.NewTone(func() s.Color {
		if b.FocusVisible() {
			return design.FocusVeil
		}
		return design.Clear
	}, design.Fade(design.Instant)))
	b.Children(func() {
		Slide(on.Get, dropID{id}, chosen, design.Ink)
		ui.Row().Style(s.Align(s.Baseline), s.Gap(6), s.NoWrap(true), Picked(on.Get, 0.7)).Children(func() {
			if x.Body != nil {
				x.Body()
				return
			}
			ui.Text(x.Name)
		})
	})
}

// Picked colors a word: InkOn on the drop, quiet off it and full under the
// pointer.
func Picked(on func() bool, quiet float32) s.Attr {
	return s.Of(
		s.Dynamic(func() s.Attr {
			if on() {
				return s.TextColor(design.InkOn)
			}
			return s.Of(s.TextColor(design.Ink.Alpha(quiet)), s.GroupHover(s.TextColor(design.Ink)))
		}),
		ui.Animate(&ui.Transition{Animation: design.Fade(design.Word), Colors: true}))
}

// Slide puts a drop behind the content of the element being made while on
// holds. The drop travels there from the element of the same id that had it.
func Slide(on func() bool, id any, o shape.Outline, c s.Color) {
	ui.Show(on, func() {
		shape.Plain(ui.Box().PassThrough(true).Style(Fill, ui.Animate(&ui.Transition{
			Animation: design.Water, Position: true, Size: true, Match: id,
		})), o, c)
	})
}

// Switch turns a preference on or off, telling change of the choice.
func Switch(on *ui.Signal[bool], label func() string, change func(bool)) ui.Element {
	el := ui.SwitchBase(on).Label(label).FocusRing(false).Style(s.Size(48, 28), s.NoShrink(true))
	pick := func(yes, no s.Color) shape.Tone {
		return shape.NewTone(func() s.Color {
			if on.Get() {
				return yes
			}
			return no
		}, design.Fade(design.Tone))
	}
	slot, knob := pick(design.Accent, design.VeilStrong), pick(design.AccentOn, design.Ink)
	at := ui.AnimateTo(func() float32 {
		if on.Get() {
			return 20
		}
		return 0
	}, ui.Animation{Duration: design.Tone, Ease: design.Standard})
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		shape.Fill(p, shape.Pill(), r, slot.Now())
		if el.FocusVisible() {
			shape.Fill(p, shape.Pill(), r, design.FocusVeil)
		}
		shape.Fill(p, shape.Pill(), ui.Rect{X: r.X + 4 + at.Peek(), Y: r.Y + 4, W: 20, H: 20}, knob.Now())
	})
	slot.On(el)
	knob.On(el)
	ui.Watch(at.Get, func(_, _ float32) { el.Repaint() })
	ui.Watch(el.FocusVisible, func(_, _ bool) { el.Repaint() })
	first := true
	ui.Watch(on.Get, func(v, _ bool) {
		if !first {
			change(v)
		}
		first = false
	})
	return el
}
