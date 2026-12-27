package shape

import (
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
)

// Fill paints the inside of o over r.
func Fill(p *ui.Painter, o Outline, r ui.Rect, c s.Color) {
	c = p.Theme().Resolve(c)
	if c.A == 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	var path ui.Path
	o(&path, r)
	p.FillPath(&path, c)
}

// Tone is a color that changes over time as the state it reads does. Make one
// in the component whose element shows it.
type Tone struct {
	color func() s.Color
	ink   *ui.AnimatedColor
}

// NewTone follows color, a function of signals, along a.
func NewTone(color func() s.Color, a ui.Animation) Tone {
	return Tone{color: color, ink: ui.AnimateColorTo(color, a)}
}

// Solid is a tone that never changes.
func Solid(c s.Color) Tone { return Tone{color: func() s.Color { return c }} }

// Now is the color as it shows, for a drawing.
func (t Tone) Now() s.Color {
	if t.ink == nil {
		return t.color()
	}
	return t.ink.Peek()
}

// On paints el again as the color changes.
func (t Tone) On(el ui.Element) {
	if t.ink == nil {
		return
	}
	ui.Watch(t.ink.Get, func(_, _ s.Color) { el.Repaint() })
}

// Paint fills el with o in a changing color.
func Paint(el ui.Element, o Outline, t Tone) ui.Element {
	el.Draw(func(p *ui.Painter, r ui.Rect) { Fill(p, o, r, t.Now()) })
	t.On(el)
	return el
}

// Plain fills el with o in one color.
func Plain(el ui.Element, o Outline, c s.Color) ui.Element {
	return el.Draw(func(p *ui.Painter, r ui.Rect) { Fill(p, o, r, c) })
}

// Alive fills el with a drop that breathes while its window is the active one.
// The pages lie open behind the player, where it would cost frames unseen.
func Alive(el ui.Element, c s.Color) ui.Element {
	b, active := &Breath{}, ui.Current().WindowActive()
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		o := b.Hold
		if active.Peek() {
			o = b.Outline
		}
		Fill(p, o(p), r, c)
	})
	ui.Watch(active.Get, func(_, _ bool) { el.Repaint() })
	return el
}

// Busy fills el with a drop that breathes in any window, as something is
// waited for.
func Busy(el ui.Element, c s.Color) ui.Element {
	b := &Breath{}
	return el.Draw(func(p *ui.Painter, r ui.Rect) { Fill(p, b.Outline(p), r, c) })
}

// Pane is a surface over a picture: what is under it shows through blurred and
// tinted by a color.
type Pane struct {
	Outline Outline
	Tone    Tone
	// Blur is the standard deviation of the backdrop's blur, and On, when
	// set, tells whether it blurs at all just now.
	Blur float32
	On   func() bool
	// Lift, the radius of the outline's corners, casts the shadow of an open
	// pane when it is set.
	Lift float32
}

// PaintMaterial implements ui.Material. A nil Outline paints a plain rectangle
// without allocating a path mask or running the vector rasterizer.
func (g Pane) PaintMaterial(p *ui.Painter, box ui.Rect, _ [4]float32) {
	if g.Lift > 0 {
		p.Shadow(box, g.Lift, 0, 28, 60, -18, p.Theme().Resolve(design.Lift))
	}
	c := p.Theme().Resolve(g.Tone.Now())
	if p.Preferences().ReduceTransparency && c.A > 0 {
		c = c.Over(p.Theme().Background)
	}
	if g.Outline == nil {
		if g.On == nil || g.On() {
			glass.Blur{Radius: g.Blur}.PaintMaterial(p, box, [4]float32{})
		}
		if c.A > 0 {
			p.Fill(box, c, 0)
		}
		return
	}
	var path ui.Path
	g.Outline(&path, box)
	if g.On == nil || g.On() {
		p.ClipPath(&path, func() { glass.Blur{Radius: g.Blur}.PaintMaterial(p, box, [4]float32{}) })
	}
	p.FillPath(&path, c)
}

// Glaze puts a pane under el's content.
func Glaze(el ui.Element, g Pane) ui.Element {
	el.Material(g)
	g.Tone.On(el)
	return el
}
