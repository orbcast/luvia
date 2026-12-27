package shape

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
)

// LowRes reports whether filling box with b would magnify b beyond
// design.MaxImageUpscale in logical pixels.
func LowRes(b *ui.Bitmap, box ui.Rect) bool {
	if b == nil || box.W <= 0 || box.H <= 0 {
		return false
	}
	bw, bh := b.Size()
	if bw <= 0 || bh <= 0 {
		return false
	}
	return max(box.W/float32(bw), box.H/float32(bh)) > design.MaxImageUpscale
}

// Pick returns blurred when filling box with sharp would exceed
// design.MaxImageUpscale in logical pixels, and sharp otherwise.
func Pick(sharp, blurred *ui.Bitmap, box ui.Rect) *ui.Bitmap {
	if blurred != nil && LowRes(sharp, box) {
		return blurred
	}
	return sharp
}

// Cover returns the part of b, in its pixels, that fills box whole, keeping its
// proportions: the middle, or as far along each axis as x and y say from 0 to 1.
func Cover(b *ui.Bitmap, box ui.Rect, x, y float32) ui.Rect {
	bw, bh := b.Size()
	w, h := float32(bw), float32(bh)
	if box.W <= 0 || box.H <= 0 || w <= 0 || h <= 0 {
		return ui.Rect{}
	}
	k := min(w/box.W, h/box.H)
	cw, ch := box.W*k, box.H*k
	return ui.Rect{X: (w - cw) * x, Y: (h - ch) * y, W: cw, H: ch}
}

// Card paints a picture covering r, its corners rounded by radius.
//
// Only the four corner squares go through a path's mask; the rest is clipped to
// plain boxes. The masks stay a few pixels large and are the same for every
// card, so a page of covers scrolls without making a mask of each one.
func Card(p *ui.Painter, b *ui.Bitmap, r ui.Rect, radius float32) {
	r = Whole(p, r)
	src := Cover(b, r, 0.5, 0.5)
	draw := func() { p.ImageRegion(b, src, r) }
	Rounded(p, r, radius, draw)
}

// Whole is r with its edges on whole pixels, where MyGo puts a box's own fill.
func Whole(p *ui.Painter, r ui.Rect) ui.Rect {
	scale := p.Scale()
	on := func(v float32) float32 { return float32(math.Round(float64(v*scale))) / scale }
	x, y := on(r.X), on(r.Y)
	return ui.Rect{X: x, Y: y, W: on(r.X+r.W) - x, H: on(r.Y+r.H) - y}
}

// Rounded runs draw clipped to r with circular corners of radius.
func Rounded(p *ui.Painter, r ui.Rect, radius float32, draw func()) {
	if radius <= 0 {
		p.Clip(r, 0, draw)
		return
	}
	// Every edge lies on whole pixels, so no seam is antialiased twice.
	r = Whole(p, r)
	scale := p.Scale()
	c := float32(int(radius*scale+0.999)) / scale
	p.Clip(ui.Rect{X: r.X, Y: r.Y + c, W: r.W, H: r.H - 2*c}, 0, draw)
	p.Clip(ui.Rect{X: r.X + c, Y: r.Y, W: r.W - 2*c, H: c}, 0, draw)
	p.Clip(ui.Rect{X: r.X + c, Y: r.Y + r.H - c, W: r.W - 2*c, H: c}, 0, draw)
	for i, at := range [4]ui.Point{
		{X: r.X, Y: r.Y}, {X: r.X + r.W - c, Y: r.Y},
		{X: r.X + r.W - c, Y: r.Y + r.H - c}, {X: r.X, Y: r.Y + r.H - c},
	} {
		var radii [4]float32
		radii[i] = radius
		var path ui.Path
		Round(radii[0], radii[1], radii[2], radii[3])(&path, ui.Rect{X: at.X, Y: at.Y, W: c, H: c})
		p.ClipPath(&path, draw)
	}
}

// FillCard paints a solid rounded card using Rounded's four tiny corner masks,
// avoiding a full-card path mask in the rasterizer atlas.
func FillCard(p *ui.Painter, r ui.Rect, radius float32, c s.Color) {
	c = p.Theme().Resolve(c)
	if c.A == 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	r = Whole(p, r)
	Rounded(p, r, radius, func() { p.Fill(r, c, 0) })
}

// Dim lays black over a picture to make it k times as bright, k below one.
func Dim(p *ui.Painter, o Outline, r ui.Rect, k float32) {
	if k < 1 {
		Fill(p, o, r, s.RGBA(0, 0, 0, 1-k))
	}
}

// DimCard lays black over a rounded card using Rounded's four tiny corner
// masks, avoiding a full-card path mask in the rasterizer atlas.
func DimCard(p *ui.Painter, r ui.Rect, radius, k float32) {
	if k >= 1 || r.W <= 0 || r.H <= 0 {
		return
	}
	r = Whole(p, r)
	c := s.RGBA(0, 0, 0, 1-k)
	Rounded(p, r, radius, func() { p.Fill(r, c, 0) })
}
