package shape

import (
	"bytes"
	"image"
	"image/draw"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
)

func pixels(m image.Image) []byte {
	out := image.NewRGBA(m.Bounds())
	draw.Draw(out, out.Bounds(), m, m.Bounds().Min, draw.Src)
	return out.Pix
}

// moving reports whether tt draws anything more by itself.
func moving(tt *ui.Tester) bool {
	before := tt.Stats().Frames
	tt.Advance(500 * time.Millisecond)
	return tt.Stats().Frames > before
}

// TestADropRestsBehindAnotherWindow covers the drop of a title left open
// behind its player: it asks for no frames there, and goes on where it was.
func TestADropRestsBehindAnotherWindow(t *testing.T) {
	tt := ui.NewTester(func() { Alive(ui.Box().Style(s.Size(90)), s.RGB(0, 0, 0)) }, 100, 100)
	defer tt.Close()
	tt.Advance(time.Second)
	if !moving(tt) {
		t.Fatal("the drop does not breathe in front")
	}
	tt.SetWindowActive(false)
	tt.Frame()
	still := pixels(tt.Image())
	tt.Advance(2 * time.Second)
	if moving(tt) || !bytes.Equal(still, pixels(tt.Image())) {
		t.Fatal("the drop breathes behind another window")
	}
	tt.SetWindowActive(true)
	tt.Frame()
	if !bytes.Equal(still, pixels(tt.Image())) {
		t.Fatal("the drop jumped as its window came back")
	}
	tt.Advance(time.Second)
	if !moving(tt) || bytes.Equal(still, pixels(tt.Image())) {
		t.Fatal("the drop did not go on")
	}
}

// TestABusyDropBreathesAnywhere covers the word of something waited for.
func TestABusyDropBreathesAnywhere(t *testing.T) {
	tt := ui.NewTester(func() { Busy(ui.Box().Style(s.Size(90)), s.RGB(0, 0, 0)) }, 100, 100)
	defer tt.Close()
	tt.SetWindowActive(false)
	tt.Advance(time.Second)
	if !moving(tt) {
		t.Fatal("what is waited for looks stuck")
	}
}

// TestADropSettlesAfterOneBreath ensures idle Alive drops stop requesting
// frames after one full breath cycle so MyGo's TrimIdle can reclaim GPU memory.
func TestADropSettlesAfterOneBreath(t *testing.T) {
	tt := ui.NewTester(func() { Alive(ui.Box().Style(s.Size(90)), s.RGB(0, 0, 0)) }, 100, 100)
	defer tt.Close()
	tt.Advance(design.BreathTime + 200*time.Millisecond)
	if moving(tt) {
		t.Fatal("idle drop kept requesting frames past one breath cycle")
	}
}
