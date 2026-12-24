package ghost

import (
	"image"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/shape"
)

func waiting(t *testing.T) *ui.Tester {
	t.Helper()
	tt := ui.NewTesterWith(func() {
		ui.Current().SetThemes(design.Themes())
		Wait(func() string { return "Loading" }, func(tide *Tide) {
			tide.Shape(shape.Round(0)).Style(s.Size(40))
		})
	}, 40, 40, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	return tt
}

func level(m image.Image) uint32 {
	r, _, _, _ := m.At(m.Bounds().Dx()/2, m.Bounds().Dy()/2).RGBA()
	return r >> 8
}

// TestGhostsWaitBeforeTheyShow covers an answer that comes at once: nothing
// flashes in its place.
func TestGhostsWaitBeforeTheyShow(t *testing.T) {
	tt := waiting(t)
	tt.Frame()
	ground := level(tt.Image())
	tt.Advance(design.GhostAfter / 2)
	if got := level(tt.Image()); got != ground {
		t.Fatalf("a ghost shows at once: %d on %d", got, ground)
	}
	tt.Advance(design.GhostAfter + design.GhostIn)
	if got := level(tt.Image()); got <= ground {
		t.Fatalf("no ghost shows: %d on %d", got, ground)
	}
	if !tt.HasText("Loading") {
		t.Fatal("assistive technology is not told of the wait")
	}
}

func TestTheTideMovesUnlessMotionIsUnwanted(t *testing.T) {
	for _, still := range []bool{false, true} {
		tt := waiting(t)
		tt.SetReduceMotion(still)
		tt.Advance(time.Second)
		low, high := uint32(255), uint32(0)
		for range 11 {
			tt.Advance(design.TideTime / 10)
			now := level(tt.Image())
			low, high = min(low, now), max(high, now)
		}
		if moved := high-low > 4; moved == still {
			t.Fatalf("less motion %v: the light runs from %d to %d", still, low, high)
		}
	}
}
