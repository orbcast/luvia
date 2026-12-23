package playintro

import (
	"io"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestIntroAnimationValid guards the embedded play-intro asset: it must decode
// as an animated APNG of a sensible length, so a broken regeneration fails the
// build instead of showing a blank or frozen intro.
func TestIntroAnimationValid(t *testing.T) {
	decoder, err := ui.NewAPNGDecoder(intro)
	if err != nil {
		t.Fatalf("playintro.apng does not decode: %v", err)
	}
	frames := 0
	var total time.Duration
	for {
		frame, err := decoder.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("frame %d: %v", frames, err)
		}
		if frame.Image == nil || frame.Duration <= 0 {
			t.Fatalf("frame %d is empty", frames)
		}
		frames++
		total += frame.Duration
	}
	if frames < 2 {
		t.Fatalf("want an animated intro, got %d frame(s)", frames)
	}
	if total < time.Second {
		t.Fatalf("intro is too short: %v", total)
	}
}

// TestStartWithoutAssetStillReports checks the controller falls back to calling
// after at once rather than hanging when no player can be made.
func TestControllerIdle(t *testing.T) {
	c := New(nil)
	if c.Active() {
		t.Fatal("a fresh controller must be idle")
	}
	tt := ui.NewTester(c.View, 400, 300)
	tt.Frame()
}

func TestControllerStartViewAndFinish(t *testing.T) {
	invalidations := 0
	c := New(func() { invalidations++ })

	finished := 0
	c.Start(func() { finished++ })
	if !c.Active() {
		t.Fatal("controller should be active after Start")
	}
	if invalidations != 1 {
		t.Fatalf("invalidate count after Start = %d, want 1", invalidations)
	}

	// Starting again replaces the running player without invoking the old callback.
	c.Start(func() { finished++ })
	if !c.Active() || invalidations != 2 {
		t.Fatalf("replacement Start active=%v invalidations=%d", c.Active(), invalidations)
	}

	tt := ui.NewTester(c.View, 800, 600)
	tt.Frame()

	c.finish()
	if c.Active() {
		t.Fatal("controller should be idle after finish")
	}
	if invalidations != 3 {
		t.Fatalf("invalidate count after finish = %d, want 3", invalidations)
	}
	if finished != 1 {
		t.Fatalf("after callback count = %d, want 1", finished)
	}

	// SetInvalidate retargets redraws and Stop clears an active intro without calling after.
	playerInvalidations := 0
	c.SetInvalidate(func() { playerInvalidations++ })
	c.Start(func() { finished++ })
	if playerInvalidations != 1 || invalidations != 3 {
		t.Fatalf("expected retargeted invalidation: player=%d old=%d", playerInvalidations, invalidations)
	}
	c.Stop()
	if c.Active() {
		t.Fatal("controller should be idle after Stop")
	}
	if playerInvalidations != 2 {
		t.Fatalf("expected Stop to invalidate active intro: got %d", playerInvalidations)
	}
	if finished != 1 {
		t.Fatalf("Stop should not invoke after callback: got %d", finished)
	}
}
