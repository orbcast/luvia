package player

import (
	"testing"
	"time"

	"luvia/apps/desktop/internal/source"
)

// TestColoredCommentsPaintInTheirColor covers scrolling, top-pinned and
// bottom-pinned comments: each keeps the color its source asked for.
func TestColoredCommentsPaintInTheirColor(t *testing.T) {
	for _, tc := range []struct {
		name  string
		mode  int
		color uint32
		lit   func(r, g, b uint32) bool
	}{
		{"scrolling green", 1, 0x00e000, func(r, g, b uint32) bool { return g > 150 && r < 100 && b < 100 }},
		{"top-pinned blue", 5, 0x0000ff, func(r, g, b uint32) bool { return b > 150 && r < 100 && g < 100 }},
		{"bottom-pinned purple", 4, 0xc000ff, func(r, g, b uint32) bool { return b > 150 && r > 120 && g < 100 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := []source.Danmaku{{At: time.Second, Text: "COLOR", Mode: tc.mode, Color: tc.color}}
			st := openWith(t, commenting{newFilm(t, season(5)), items, nil}, nil)
			st.tt.SetReduceMotion(true)
			st.pass(2*time.Second, true)
			img := st.tt.Image()
			lit := 0
			for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
				for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
					r, g, b, _ := img.At(x, y).RGBA()
					if tc.lit(r>>8, g>>8, b>>8) {
						lit++
					}
				}
			}
			if lit == 0 {
				t.Fatalf("the comment painted no pixels of its color %#06x", tc.color)
			}
		})
	}
}
