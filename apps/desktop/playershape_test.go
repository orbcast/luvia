package main

import (
	"math"
	"testing"

	"github.com/egoist/mygo"
)

// shaped is a window that takes what it is given.
type shaped struct {
	at          mygo.Rectangle
	ratio       float64
	minW, minH  int
	filled      bool
	alwaysOnTop bool
	moves       int
}

func (w *shaped) ContentBounds() mygo.Rectangle { return w.at }
func (w *shaped) SetContentBounds(r mygo.Rectangle) {
	w.at = r
	w.moves++
}
func (w *shaped) SetAspectRatio(r float64)       { w.ratio = r }
func (w *shaped) SetMinimumSize(width, high int) { w.minW, w.minH = width, high }
func (w *shaped) SetAlwaysOnTop(on bool)         { w.alwaysOnTop = on }
func (w *shaped) IsFullScreen() bool             { return w.filled }
func (*shaped) IsMaximized() bool                { return false }

// TestTheWindowHasThePicturesShape covers pictures of every shape on one screen:
// the window has theirs, stays on the screen and in its place, and keeps the size
// the viewer chose.
func TestTheWindowHasThePicturesShape(t *testing.T) {
	screen := mygo.Rectangle{X: 0, Y: 30, Width: 1800, Height: 1050}
	room := func(mygo.Rectangle) mygo.Rectangle { return screen }
	w := &shaped{at: mygo.Rectangle{X: 180, Y: 100, Width: 1440, Height: 810}}
	var s playerShape
	check := func(ratio float64) {
		t.Helper()
		s.follow(w, ratio, room)
		if off := math.Abs(float64(w.at.Width) - float64(w.at.Height)*ratio); off > math.Max(1, ratio) {
			t.Fatalf("a picture of %v is in a window of %v", ratio, w.at)
		}
		if w.ratio != ratio || w.at.X < screen.X || w.at.Y < screen.Y || w.at.X+w.at.Width > screen.X+screen.Width || w.at.Y+w.at.Height > screen.Y+screen.Height {
			t.Fatalf("a picture of %v is held at %v, at %v", ratio, w.ratio, w.at)
		}
		if w.minW < leastPlayerWidth || w.minH < leastPlayerHeight || w.minW > w.at.Width || w.minH > w.at.Height {
			t.Fatalf("a window of %v is at least %d by %d", w.at, w.minW, w.minH)
		}
	}
	first := w.at
	check(16.0 / 9)
	if w.at != first || w.moves != 0 {
		t.Fatalf("a window of the right shape went to %v", w.at)
	}
	for _, ratio := range []float64{9.0 / 16, 2.39, 4.0 / 3, 1} {
		check(ratio)
	}
	check(16.0 / 9)
	if d := w.at.Width - first.Width; d < -2 || d > 2 {
		t.Fatalf("after other shapes the window is %v, want it as large as %v", w.at, first)
	}
	// One the viewer made small stays small.
	w.at.Width, w.at.Height = 800, 450
	check(4.0 / 3)
	if got := w.at.Width * w.at.Height; got > 380_000 {
		t.Fatalf("a small window grew to %v", w.at)
	}
	// One that fills the screen is shaped as it leaves.
	w.filled = true
	before := w.at
	s.release(w)
	s.follow(w, 2.39, room)
	if w.at != before || w.ratio != 0 {
		t.Fatalf("in full screen the window went to %v, held at %v", w.at, w.ratio)
	}
	w.filled = false
	s.again(w, room)
	check(2.39)
	s.follow(w, 0, room)
	if w.ratio != 2.39 {
		t.Fatal("no picture has no shape")
	}
}

// TestThePlayerOpensAsideOfTheMainWindow covers a new window: as large as its
// screen allows, over the main one but never hiding it, and level with it.
func TestThePlayerOpensAsideOfTheMainWindow(t *testing.T) {
	for name, tc := range map[string]struct {
		screen, main mygo.Rectangle
		width        int
		right        bool
	}{
		"a large screen":    {mygo.Rectangle{Y: 30, Width: 3360, Height: 1760}, mygo.Rectangle{X: 960, Y: 245, Width: 1440, Height: 900}, 2016, true},
		"a laptop":          {mygo.Rectangle{Y: 30, Width: 1800, Height: 1050}, mygo.Rectangle{X: 180, Y: 60, Width: 1440, Height: 900}, 1440, true},
		"main at the right": {mygo.Rectangle{Y: 30, Width: 2560, Height: 1350}, mygo.Rectangle{X: 1100, Y: 100, Width: 1440, Height: 900}, 1536, false},
		"a small main":      {mygo.Rectangle{Y: 30, Width: 2560, Height: 1350}, mygo.Rectangle{X: 1000, Y: 400, Width: 500, Height: 500}, 1536, true},
	} {
		t.Run(name, func(t *testing.T) {
			width, height := newPlayerSize(tc.screen)
			if width != tc.width {
				t.Fatalf("a new window is %d wide, want %d", width, tc.width)
			}
			middle := tc.main
			middle.X, middle.Y = tc.main.X+(tc.main.Width-width)/2, tc.main.Y+(tc.main.Height-height)/2
			middle.Width, middle.Height = width, height
			w, s := &shaped{at: middle}, playerShape{}
			s.aside(w, tc.main, func(mygo.Rectangle) mygo.Rectangle { return tc.screen })
			if overlap(w.at, tc.screen) != w.at.Width*w.at.Height || w.at.Width != width {
				t.Fatalf("%v leaves the screen, or its size", w.at)
			}
			if tc.main.Width < 1000 {
				if hidden := overlap(w.at, tc.main); hidden*5 > tc.main.Width*tc.main.Height*4 {
					t.Fatalf("at %v it hides a small main window", w.at)
				}
				return
			}
			strip := max(w.at.X-tc.main.X, tc.main.X+tc.main.Width-w.at.X-w.at.Width)
			if strip < tc.main.Width/9 || (w.at.X > tc.main.X) != tc.right {
				t.Fatalf("at %v it leaves %d of the main window", w.at, strip)
			}
			if off := (w.at.Y + w.at.Height/2) - (tc.main.Y + tc.main.Height/2); off < -90 || off > 90 {
				t.Fatalf("at %v it is %d off the height of the main window", w.at, off)
			}
		})
	}
	// Where the main window shows already, it stays.
	w, s := &shaped{at: mygo.Rectangle{X: 1000, Y: 100, Width: 1440, Height: 810}}, playerShape{}
	if s.aside(w, mygo.Rectangle{X: 100, Y: 100, Width: 1440, Height: 900}, nil); w.moves != 0 {
		t.Fatalf("it went to %v", w.at)
	}
}

func TestMiniWindowPinsAndRestoresBounds(t *testing.T) {
	screen := mygo.Rectangle{X: 0, Y: 30, Width: 1920, Height: 1050}
	room := func(mygo.Rectangle) mygo.Rectangle { return screen }
	start := mygo.Rectangle{X: 200, Y: 120, Width: 1280, Height: 720}
	w := &shaped{at: start}
	var s playerShape
	s.follow(w, 16.0/9, room)

	s.enterMini(w, room)
	if !w.alwaysOnTop || !s.mini {
		t.Fatalf("enterMini did not pin window: alwaysOnTop=%v mini=%v", w.alwaysOnTop, s.mini)
	}
	if w.at.Width != miniWidth || w.at.X+w.at.Width != screen.X+screen.Width-miniMargin || w.at.Y+w.at.Height != screen.Y+screen.Height-miniMargin {
		t.Fatalf("mini bounds = %v, want %d wide in bottom-right of %v", w.at, miniWidth, screen)
	}
	if w.minW > leastMiniWidth+1 || w.minH > leastMiniHeight+1 {
		t.Fatalf("mini min size = %dx%d too large", w.minW, w.minH)
	}

	// Changing video ratio in mini mode stays compact and pinned.
	dragged := mygo.Rectangle{X: 40, Y: 60, Width: w.at.Width, Height: w.at.Height}
	w.at = dragged
	movesBefore := w.moves
	s.follow(w, 16.0/9, room)
	if w.at != dragged || w.moves != movesBefore {
		t.Fatalf("follow with same ratio teleported dragged mini window from %v to %v", dragged, w.at)
	}
	s.follow(w, 4.0/3, room)
	if !w.alwaysOnTop || w.at.X > 200 {
		t.Fatalf("follow in mini with new ratio moved away from dragged spot to %v alwaysOnTop=%v", w.at, w.alwaysOnTop)
	}

	s.leaveMini(w, room)
	if w.alwaysOnTop || s.mini {
		t.Fatalf("leaveMini left window pinned: alwaysOnTop=%v mini=%v", w.alwaysOnTop, s.mini)
	}
	if w.minW < leastPlayerWidth || w.minH < leastPlayerHeight {
		t.Fatalf("restored min size = %dx%d too small", w.minW, w.minH)
	}
	if off := math.Abs(float64(w.at.Width) - float64(w.at.Height)*(4.0/3)); off > 2 {
		t.Fatalf("restored window %v does not match current ratio 4/3", w.at)
	}

	// Entering mini from fullscreen defers until OnLeaveFullScreen and keeps normal bounds.
	w.filled = true
	w.at = screen
	s.enterMini(w, room)
	if !s.pendingMini || s.mini || w.alwaysOnTop {
		t.Fatalf("enterMini during fullscreen should defer: pending=%v mini=%v top=%v", s.pendingMini, s.mini, w.alwaysOnTop)
	}
	w.filled = false
	if !s.finishPendingMini(w, room) || !s.mini || !w.alwaysOnTop {
		t.Fatalf("finishPendingMini failed: mini=%v top=%v", s.mini, w.alwaysOnTop)
	}
	if w.at.Width != miniWidth {
		t.Fatalf("deferred mini width = %d, want %d", w.at.Width, miniWidth)
	}
	s.leaveMini(w, room)
	if w.at.Width == screen.Width && w.at.Height == screen.Height {
		t.Fatalf("leaving mini restored fullscreen bounds %v instead of normal size", w.at)
	}
}

func TestManualPinIsIndependentOfMiniAndFullScreen(t *testing.T) {
	screen := mygo.Rectangle{X: 0, Y: 30, Width: 1920, Height: 1050}
	room := func(mygo.Rectangle) mygo.Rectangle { return screen }
	w := &shaped{at: mygo.Rectangle{X: 200, Y: 120, Width: 1280, Height: 720}}
	var s playerShape
	s.follow(w, 16.0/9, room)

	// Pinning keeps normal window on top.
	s.setPinned(w, true)
	if !w.alwaysOnTop {
		t.Fatal("setPinned(true) did not pin window")
	}

	// Entering and leaving mini preserves manual pin.
	s.enterMini(w, room)
	if !w.alwaysOnTop {
		t.Fatal("enterMini dropped alwaysOnTop")
	}
	s.leaveMini(w, room)
	if !w.alwaysOnTop {
		t.Fatal("leaveMini cleared manual pin")
	}

	// Unpinning while in mini keeps mini on top until mini exits.
	s.enterMini(w, room)
	s.setPinned(w, false)
	if !w.alwaysOnTop {
		t.Fatal("unpinning while in mini dropped mini's alwaysOnTop")
	}
	s.leaveMini(w, room)
	if w.alwaysOnTop {
		t.Fatal("leaveMini after unpinning left window on top")
	}

	// Fullscreen yields alwaysOnTop and restores manual pin upon leaving.
	s.setPinned(w, true)
	w.filled = true
	s.syncAlwaysOnTop(w)
	if w.alwaysOnTop {
		t.Fatal("fullscreen should release alwaysOnTop")
	}
	w.filled = false
	s.syncAlwaysOnTop(w)
	if !w.alwaysOnTop {
		t.Fatal("leaving fullscreen did not restore manual pin")
	}
}
