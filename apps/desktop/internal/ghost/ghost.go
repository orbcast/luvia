// Package ghost holds the places of what a source still owes: the outlines of
// the content to come, with a slow tide of light through all of them. An answer
// that comes at once shows none.
package ghost

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/shape"
)

const (
	// tideSpan is how far apart two crests are, and ebb what is left of the
	// tone between them.
	tideSpan, ebb = 1100, 0.4
	// barRadius rounds a line of words.
	barRadius = 7
)

// Tide is the clock the ghosts of one wait share. The zero value starts at the
// first paint.
type Tide struct{ since time.Time }

// tone is how strongly a place shows now, asking for the next frame.
func (t *Tide) tone(p *ui.Painter, r ui.Rect) float32 {
	if t.since.IsZero() {
		t.since = p.Now()
	}
	past := p.Now().Sub(t.since)
	come := float32(min(max(float64(past-design.GhostAfter)/float64(design.GhostIn), 0), 1))
	if p.ReduceMotion() {
		if come < 1 {
			p.AnimationFrameRate(design.SlowRate)
		}
		return come * (1 + ebb) / 2
	}
	p.AnimationFrameRate(design.SlowRate)
	at := past.Seconds()/design.TideTime.Seconds() - float64(r.X+r.W/2+r.Y)/tideSpan
	crest := float32(0.5 + 0.5*math.Cos(2*math.Pi*at))
	return come * (ebb + (1-ebb)*crest)
}

// Shape is a place of one outline. Its size is the caller's to give.
func (t *Tide) Shape(o shape.Outline) ui.Element {
	return ui.Box().AccessHidden(true).PassThrough(true).Style(s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		c := p.Theme().Resolve(design.VeilStrong)
		c.A = uint8(float32(c.A) * t.tone(p, r))
		shape.Fill(p, o, r, c)
	})
}

// Words is the place of a line of words, width long at most, within a line of
// this height.
func (t *Tide) Words(width, line float32) ui.Element {
	return ui.Row().AccessHidden(true).Style(s.Width(s.Fill), s.MaxWidth(s.Length(width)), s.Height(s.Length(line)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		t.Shape(shape.Round(barRadius)).Style(s.Width(s.Fill), s.Height(s.Length(line*0.55)))
	})
}

// Wait is what stands in for a part of a page, told to assistive technology as
// label.
func Wait(label func() string, places func(t *Tide)) ui.Element {
	return ui.Column().Role(ui.RoleStatus).Label(label).Style(s.Width(s.Fill), s.NoShrink(true)).Children(func() { places(&Tide{}) })
}

// Repeat makes n places alike.
func Repeat(n func() int, place func()) {
	ui.For(func() []int {
		all := make([]int, n())
		for i := range all {
			all[i] = i
		}
		return all
	}, func(i int) int { return i }, func(int) { place() })
}
