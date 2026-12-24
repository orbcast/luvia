// Package controls holds the controls every page shares: the drop that slides
// under a chosen word, the word that opens a menu, and the two buttons over a
// picture.
package controls

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/icons"
	"luvia/apps/desktop/internal/shape"
)

// Fill covers the parent's box.
var Fill = s.Of(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0))

// pressing scales a control while it is held, along the water spring.
func pressing(scale float32) s.Attr {
	return s.Of(s.Pressed(s.Scale(scale)), ui.Animate(&ui.Transition{Animation: design.Water, Pose: true}))
}

// Icon is one figure at a size, in the color of the text around it.
func Icon(name string, size float32) ui.Element {
	return ui.Icon(icons.Parse(name)).Style(s.Size(s.Length(size)), s.NoShrink(true))
}

// IconOf is Icon following a name that changes.
func IconOf(name func() string, size float32) ui.Element {
	return ui.Icon(func() *ui.SVG { return icons.Parse(name()) }).Style(s.Size(s.Length(size)), s.NoShrink(true))
}

// surface follows how a button is touched, for its painted fill.
type surface struct {
	el    ui.Element
	hover *ui.Signal[bool]
}

func surfaceOf(el ui.Element) surface {
	h := ui.NewSignal(false)
	el.FocusRing(false).OnHover(h.Set)
	return surface{el, h}
}

// tone is the surface's color: rest, or hover under the pointer, or the focus
// tone once the keyboard rests on it.
func (f surface) tone(rest, hover func() s.Color, a ui.Animation) shape.Tone {
	return shape.NewTone(func() s.Color {
		switch {
		case f.el.FocusVisible():
			return design.FocusVeil
		case f.hover.Get():
			return hover()
		default:
			return rest()
		}
	}, a)
}

// Always is a color that never changes.
func Always(c s.Color) func() s.Color { return func() s.Color { return c } }

// Surface paints a button's fill: rest, hover while the pointer is over it, and
// the focus tone. It returns the button.
func Surface(el ui.Element, o shape.Outline, rest, hover func() s.Color, a ui.Animation) ui.Element {
	f := surfaceOf(el)
	return shape.Paint(el, o, f.tone(rest, hover, a))
}

// Focused is Surface for a button without a fill of its own: only the keyboard
// focus gives it one.
func Focused(el ui.Element, o shape.Outline) ui.Element {
	return Surface(el, o, Always(design.Clear), Always(design.Clear), design.Fade(design.Quick))
}

// GlassSurface is Surface over a blurred backdrop.
func GlassSurface(el ui.Element, o shape.Outline, blur float32, rest, hover func() s.Color, a ui.Animation) ui.Element {
	f := surfaceOf(el)
	return shape.Glaze(el, shape.Pane{Outline: o, Blur: blur, Tone: f.tone(rest, hover, a)})
}

// Words lights a button's words up under the pointer: from rest to hover, or on
// while chosen.
func Words(rest, hover s.Color, a ui.Animation) s.Attr {
	return s.Of(s.TextColor(rest), s.GroupHover(s.TextColor(hover)), ui.Animate(&ui.Transition{Animation: a, Colors: true}))
}

// Play is the one primary action: the drop swells out of the button's left end.
func Play[V ui.StringValue](label V, click func()) ui.Element {
	over := func(a ...s.Attr) s.Attr {
		return s.Of(s.GroupHover(a...), ui.Animate(&ui.Transition{Animation: design.Water, Pose: true}))
	}
	b := ui.ButtonBase().Group().Label(label).OnClick(click).Style(
		s.Height(60), s.PaddingLeft(8), s.PaddingRight(32), s.Gap(16), s.Align(s.Center), s.NoShrink(true),
		design.Body(17, 25.5, design.Semibold), s.TextColor(design.InkOn), pressing(0.96))
	Surface(b, shape.Round(32, 27, 31, 28), Always(design.Ink), Always(design.Ink), design.Fade(design.Quick))
	return b.Children(func() {
		drop := ui.Box().Style(s.Size(44), s.Align(s.Center), s.Justify(s.Center),
			s.TextColor(design.Ink), over(s.Scale(1.12), s.Rotate(14)))
		shape.Alive(drop, design.InkOn)
		drop.Children(func() { Icon("player-play-filled", 20).Style(over(s.Rotate(-14))) })
		ui.Text(label).Style(s.NoWrap(true))
	})
}

// PaneButton is a secondary action over a picture: a dark pane, never an
// outline.
type PaneButton struct {
	// Icon and Label follow On when the button switches something.
	Icon  func() string
	Label func() string
	On    func() bool
	// Compact shows the icon alone.
	Compact bool
	Click   func()
}

// View makes the button.
func (g PaneButton) View() ui.Element {
	on := g.On
	if on == nil {
		on = func() bool { return false }
	}
	b := ui.ButtonBase().Label(g.Label).OnClick(g.Click).Style(
		s.Height(60), s.Gap(10), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		design.Body(17, 25.5, design.Medium), s.TextColor(design.Ink), pressing(0.94))
	if g.Compact {
		b.Style(s.Width(60)).Tooltip(g.Label)
	} else {
		b.Style(s.PaddingX(28))
	}
	GlassSurface(b, shape.Round(30), design.BlurBar, Always(design.Glass), Always(design.VeilStrong), design.Fade(design.Tone))
	return b.Children(func() {
		ui.DynamicOn(on, func(on bool) {
			ink := design.Ink
			if on {
				ink = design.Accent
			}
			Pop(ui.Icon(icons.Parse(ui.Untrack(g.Icon))).Style(s.Size(22), s.TextColor(ink)), 0.4)
		})
		if !g.Compact {
			ui.Text(g.Label).Style(s.NoWrap(true))
		}
	})
}

// Pop brings an element in from a smaller scale along the water spring. One
// that shows as its page does stands still.
func Pop(el ui.Element, from float32) ui.Element {
	return el.Style(s.Enter(s.Scale(from)), ui.Animate(&ui.Transition{Animation: design.Water, Pose: true}))
}

// Quiet is a word that is a button: a veil under the pointer, nothing at rest.
func Quiet[V ui.StringValue](label V, click func()) ui.Element {
	b := ui.ButtonBase().Group().Label(label).OnClick(click).Style(s.Align(s.Center), s.NoShrink(true))
	return Surface(b, shape.Pill(), Always(design.Clear), Always(design.Veil), design.Fade(design.Quick))
}

// Solid is the page's plain filled button, in Ink.
func Solid[V ui.StringValue](label V, o shape.Outline, click func()) ui.Element {
	b := ui.ButtonBase().Label(label).OnClick(click).Style(s.Align(s.Center), s.NoShrink(true), s.TextColor(design.InkOn))
	return Surface(b, o, Always(design.Ink), Always(design.Ink), design.Fade(design.Quick))
}

// Back is the drop in the corner that leaves a screen: a pane of glass with a
// figure in ink.
func Back(label func() string, click func(), glass, ink s.Color) ui.Element {
	b := ui.ButtonBase().Label(label).Tooltip(label).OnClick(click).Style(s.Size(52), s.Align(s.Center), s.Justify(s.Center),
		s.NoShrink(true), s.TextColor(ink))
	shape.Glaze(b.FocusRing(false), shape.Pane{Outline: shape.Drop(), Blur: design.BlurBar, Tone: shape.NewTone(func() s.Color {
		if b.FocusVisible() {
			return design.FocusVeil
		}
		return glass
	}, design.Fade(design.Instant))})
	b.Style(s.Hover(s.X(-4)), s.Pressed(s.Scale(0.9)), ui.Animate(&ui.Transition{Animation: design.Water, Pose: true}))
	return b.Children(func() { Icon("chevron-left", 24) })
}
