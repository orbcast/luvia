package playintro

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestIntroMarkValid guards the embedded play-intro sphere: it must decode
// as a square bitmap, so a broken regeneration fails the build instead of
// showing a blank intro.
func TestIntroMarkValid(t *testing.T) {
	bitmap, err := decodeMark()
	if err != nil {
		t.Fatalf("mark.webp does not decode: %v", err)
	}
	w, h := bitmap.Size()
	if w < 128 || h < 128 || w != h {
		t.Fatalf("unexpected mark size: %dx%d", w, h)
	}
}

func TestEaseOutBackEndpoints(t *testing.T) {
	if got := easeOutBack(0); got < -0.001 || got > 0.001 {
		t.Fatalf("easeOutBack(0) = %v, want 0", got)
	}
	if got := easeOutBack(1); got < 0.999 || got > 1.001 {
		t.Fatalf("easeOutBack(1) = %v, want 1", got)
	}
	if got := easeOutBack(0.75); got <= 1 {
		t.Fatalf("easeOutBack(0.75) = %v, want overshoot > 1", got)
	}
}

func TestControllerShowsTheOpeningOnce(t *testing.T) {
	c := New()
	tt := ui.NewTester(c.View, 800, 600)
	t.Cleanup(tt.Close)
	tt.Frame()
	if c.Active() {
		t.Fatal("a fresh controller plays")
	}
	c.Start()
	tt.Frame()
	if !c.Active() {
		t.Fatal("the opening did not start")
	}
	// Another start takes over from the one running.
	c.Start()
	tt.Frame()
	c.Stop()
	c.Stop()
	tt.Frame()
	if c.Active() {
		t.Fatal("the opening plays on after it was stopped")
	}
}
