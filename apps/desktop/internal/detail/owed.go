package detail

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/ghost"
	"luvia/apps/desktop/internal/shape"
	"luvia/apps/desktop/internal/source"
)

// owed is the page before its source has answered: what the list it was opened
// from said, and the places of the rest.
func (v *view) owed(d source.Detail) {
	if d.Title != "" {
		v.still(d.BackdropURL)
		v.head(d, false)
	}
	ghost.Wait(func() string { return v.m().DetailLoading() }, func(t *ghost.Tide) {
		if d.Title == "" {
			v.owedHead(t)
		}
		ui.Row().Style(s.MarginTop(56), s.Gap(16), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			v.episodesTitle()
			t.Words(120, 22.5)
		})
		switch d.Kind {
		case source.Movie:
			v.owedRows(t, 1)
		case source.Variety:
			v.owedRows(t, 4)
		default:
			v.owedNumbers(t)
		}
		ui.Column().Style(s.MarginTop(64), s.Gap(4)).Children(func() {
			for _, width := range []float32{120, 720, 690, 460} {
				t.Words(width, 29.6)
			}
		})
	})
}

func (v *view) owedHead(t *ghost.Tide) {
	cover := func() float32 {
		if v.size.Get().Width < design.Compact {
			return 180
		}
		return coverWidth
	}
	ui.Box().Style(s.NoShrink(true), s.Dynamic(func() s.Attr {
		if v.narrow() {
			return s.Of(s.Direction(s.Vertical), s.Gap(24))
		}
		return s.Of(s.Direction(s.Horizontal), s.Gap(headGap), s.Align(s.End))
	})).Children(func() {
		t.Shape(shape.Round(design.CardRadius)).Style(s.Width(cover), s.Height(func() float32 { return cover() * 4 / 3 }))
		ui.Column().Style(s.MinWidth(0), s.Grow(1), s.MaxWidth(wordsWidth)).Children(func() {
			t.Shape(shape.Round(24, 19, 23, 20)).Style(s.Width(s.Fill), s.MaxWidth(420), s.Height(84))
			t.Words(320, 24).Style(s.MarginTop(16))
			t.Words(640, 26).Style(s.MarginTop(12))
			t.Words(480, 26)
			t.Shape(shape.Round(32, 27, 31, 28)).Style(s.Size(146, 60), s.MarginTop(24))
		})
	})
}

// owedNumbers are two rows of a season, each number a drop.
func (v *view) owedNumbers(t *ghost.Tide) {
	reach, across := v.across(numberLeast, 0)
	ui.Box().Style(s.MarginTop(16), s.MarginX(func() float32 { return -reach() }), s.Columns(func() s.TrackList { return s.Repeat(across(), s.Fr(1)) })).Children(func() {
		ghost.Repeat(func() int { return 2 * across() }, func() {
			ui.Row().Style(s.Height(80), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				t.Shape(shape.Drop()).Style(s.Size(48))
			})
		})
	})
}

func (v *view) owedRows(t *ghost.Tide, n int) {
	ui.Column().Style(s.MarginTop(24)).Children(func() {
		for i := range n {
			ui.Row().Style(s.Height(rowHeight), s.Gap(12), s.Align(s.Center)).Children(func() {
				t.Shape(shape.Drop()).Style(s.Size(12))
				t.Words([]float32{260, 380, 200, 320}[i%4], 22.5)
			})
		}
	})
}
