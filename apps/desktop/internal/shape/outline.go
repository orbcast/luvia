// Package shape draws the design's outlines: rounded boxes whose four corners
// differ, and the drop. MyGo rounds corners as Core Animation does on macOS, a
// continuous curve; the design rounds them by circles and ellipses, so the
// outlines here are paths, the same on every platform.
package shape

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
)

// arc is how far a cubic curve's handles reach to draw a quarter of an ellipse.
const arc = 0.5522847498

// Outline adds an outline filling r to p.
type Outline func(p *ui.Path, r ui.Rect)

// Round is a box with corners of the given radii, from the top left clockwise,
// or of one radius. Radii too large for the box shrink together, as CSS's do.
func Round(radii ...float32) Outline {
	var c [4]float32
	for i := range c {
		c[i] = radii[i%len(radii)]
	}
	return func(p *ui.Path, r ui.Rect) {
		if r.W <= 0 || r.H <= 0 {
			return
		}
		k := min(1, r.W/max(c[0]+c[1], 0.01), r.H/max(c[1]+c[2], 0.01),
			r.W/max(c[2]+c[3], 0.01), r.H/max(c[3]+c[0], 0.01))
		corners(p, r, [4]ui.Point{
			{X: c[0] * k, Y: c[0] * k}, {X: c[1] * k, Y: c[1] * k},
			{X: c[2] * k, Y: c[2] * k}, {X: c[3] * k, Y: c[3] * k},
		})
	}
}

// Pill is a box with half-round ends.
func Pill() Outline { return Round(1 << 14) }

// corners traces r with elliptical corners from the top left clockwise.
func corners(p *ui.Path, r ui.Rect, c [4]ui.Point) {
	x0, y0, x1, y1 := r.X, r.Y, r.X+r.W, r.Y+r.H
	const k = 1 - arc
	p.MoveTo(x0+c[0].X, y0)
	p.LineTo(x1-c[1].X, y0)
	p.CubeTo(x1-c[1].X*k, y0, x1, y0+c[1].Y*k, x1, y0+c[1].Y)
	p.LineTo(x1, y1-c[2].Y)
	p.CubeTo(x1, y1-c[2].Y*k, x1-c[2].X*k, y1, x1-c[2].X, y1)
	p.LineTo(x0+c[3].X, y1)
	p.CubeTo(x0+c[3].X*k, y1, x0, y1-c[3].Y*k, x0, y1-c[3].Y)
	p.LineTo(x0, y0+c[0].Y)
	p.CubeTo(x0, y0+c[0].Y*k, x0+c[0].X*k, y0, x0+c[0].X, y0)
	p.Close()
}

// pebble is the drop's outline as shares of its box: the horizontal radii of
// its corners from the top left clockwise, then the vertical ones.
type pebble [8]float32

// breath is the drop at rest and the two shapes it breathes through.
var breath = [3]pebble{
	{0.57, 0.43, 0.48, 0.52, 0.50, 0.47, 0.53, 0.50},
	{0.47, 0.53, 0.55, 0.45, 0.54, 0.44, 0.56, 0.46},
	{0.52, 0.48, 0.42, 0.58, 0.45, 0.55, 0.47, 0.53},
}

// breathStops are when each shape is reached, as shares of a breath.
var breathStops = [4]float32{0, 0.33, 0.66, 1}

// at is the drop's shape a share of the way through a breath.
func at(share float32) pebble {
	share -= float32(math.Floor(float64(share)))
	for i := range 3 {
		if from, to := breathStops[i], breathStops[i+1]; share < to {
			t := design.Breath((share - from) / (to - from))
			a, b := breath[i], breath[(i+1)%3]
			for j := range a {
				a[j] += (b[j] - a[j]) * t
			}
			return a
		}
	}
	return breath[0]
}

// Drop is Luvia's mark as a flat shape: a pebble pulled to the upper right.
func Drop() Outline { return breathing(0) }

func breathing(share float32) Outline {
	b := at(share)
	return func(p *ui.Path, r ui.Rect) {
		if r.W <= 0 || r.H <= 0 {
			return
		}
		corners(p, r, [4]ui.Point{
			{X: b[0] * r.W, Y: b[4] * r.H}, {X: b[1] * r.W, Y: b[5] * r.H},
			{X: b[2] * r.W, Y: b[6] * r.H}, {X: b[3] * r.W, Y: b[7] * r.H},
		})
	}
}

// Breath is a drop's own clock. The zero value starts at the first paint.
type Breath struct {
	since time.Time
	// held is how far the drop had come when Hold stopped it.
	held time.Duration
}

// Hold is the drop as it stands, for a window at the back. Outline goes on
// from there.
func (b *Breath) Hold(p *ui.Painter) Outline {
	if !b.since.IsZero() {
		b.held, b.since = p.Now().Sub(b.since), time.Time{}
	}
	return breathing(float32(b.held.Seconds() / design.BreathTime.Seconds()))
}

// Outline is the drop's outline now, asking for the next frame unless the
// desktop wants less motion, when the drop rests.
func (b *Breath) Outline(p *ui.Painter) Outline {
	if p.ReduceMotion() {
		*b = Breath{}
		return Drop()
	}
	if b.since.IsZero() {
		b.since = p.Now().Add(-b.held)
	}
	p.AnimationFrameRate(design.SlowRate)
	return breathing(float32(p.Now().Sub(b.since).Seconds() / design.BreathTime.Seconds()))
}

// Settle is Outline for a resting indicator: it breathes for one full cycle and
// then lands on Drop without requesting more frames, letting MyGo's TrimIdle
// reclaim GPU render targets and driver buffers on idle windows.
func (b *Breath) Settle(p *ui.Painter) Outline {
	if p.ReduceMotion() {
		*b = Breath{}
		return Drop()
	}
	if b.since.IsZero() {
		b.since = p.Now().Add(-b.held)
	}
	elapsed := p.Now().Sub(b.since)
	if elapsed >= design.BreathTime {
		b.held = design.BreathTime
		return Drop()
	}
	p.AnimationFrameRate(design.SlowRate)
	return breathing(float32(elapsed.Seconds() / design.BreathTime.Seconds()))
}
