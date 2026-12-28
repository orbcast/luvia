package controls

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestWordMenuScrollsLongList covers a menu longer than the room it opens
// into: the wheel moves its options into reach, as a line list past a short
// window does.
func TestWordMenuScrollsLongList(t *testing.T) {
	value := ui.NewSignal(0)
	picked := -1
	tt := window(t, 300, 220, func() {
		WordMenu[int]{
			Label:  func() string { return "Lines" },
			Value:  value.Get,
			Choose: func(v int) { picked = v },
			Options: func() []Option[int] {
				out := make([]Option[int], 20)
				for i := range out {
					out[i] = Option[int]{Value: i, Label: fmt.Sprintf("Line %02d", i+1)}
				}
				return out
			},
		}.View()
	})
	tt.Advance(time.Second)
	if err := tt.Click("Line 01"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	first, ok := tt.Find("Line 01")
	if !ok {
		t.Fatal("the menu did not open")
	}
	tt.Scroll(ui.Point{X: first.X + first.W/2, Y: first.Y + first.H/2}, 0, 2000)
	tt.Advance(time.Second)
	last, ok := tt.Find("Line 20")
	if !ok || last.Y < 0 || last.Y+last.H > 220 {
		t.Fatalf("the last option is at %v, %v after scrolling", last, ok)
	}
	if err := tt.Click("Line 20"); err != nil {
		t.Fatal(err)
	}
	if picked != 19 {
		t.Fatalf("picked %d", picked)
	}
}
