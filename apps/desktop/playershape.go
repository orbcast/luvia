package main

import (
	"math"

	"github.com/egoist/mygo"
)

// The least the player's window shows, whichever way the picture stands.
const (
	leastPlayerWidth  = 400
	leastPlayerHeight = 320
	// playerShare is how much of the screen's width a new window takes, and
	// playerWidth what it has where that is less, room given.
	playerShare = 0.6
	playerWidth = 1440
	// asideShare is how much of the main window's width the player leaves
	// showing beside it, and hidesShare how much it may cover without being
	// moved.
	asideShare = 0.3
	hidesShare = 0.75
	// thinShare is how little of its width may show before the player leaves
	// its height too, as beside a small main window.
	thinShare = 0.1
)

// leastPlayer is the smallest window of a ratio that holds the controls.
func leastPlayer(ratio float64) (width, height int) {
	w := max(leastPlayerWidth, leastPlayerHeight*ratio)
	return int(math.Ceil(w)), int(math.Ceil(w / ratio))
}

// shapedTo is the window at now given the picture's ratio: about surface large,
// in the same middle, and inside room.
func shapedTo(ratio, surface float64, now, room mygo.Rectangle) mygo.Rectangle {
	least, _ := leastPlayer(ratio)
	w := max(math.Sqrt(surface*ratio), float64(least))
	w = min(w, float64(room.Width), float64(room.Height)*ratio)
	out := mygo.Rectangle{Width: int(math.Round(w)), Height: int(math.Round(w / ratio))}
	within := func(middle, size, from, length int) int {
		return min(max(middle-size/2, from), from+max(length-size, 0))
	}
	out.X = within(now.X+now.Width/2, out.Width, room.X, room.Width)
	out.Y = within(now.Y+now.Height/2, out.Height, room.Y, room.Height)
	return out
}

// The player's window in mini mode: compact, always on top, parked in the
// screen's bottom-right corner.
const (
	miniWidth       = 420
	leastMiniWidth  = 240
	leastMiniHeight = 135
	miniMargin      = 24
)

// leastMini is the smallest mini window of a ratio.
func leastMini(ratio float64) (width, height int) {
	w := max(leastMiniWidth, leastMiniHeight*ratio)
	return int(math.Ceil(w)), int(math.Ceil(w / ratio))
}

// miniBounds places a compact window of ratio in the bottom-right corner of room.
func miniBounds(ratio float64, room mygo.Rectangle) mygo.Rectangle {
	if ratio <= 0 {
		ratio = 16.0 / 9
	}
	maxW := max(float64(room.Width-2*miniMargin), float64(leastMiniWidth))
	maxH := max(float64(room.Height-2*miniMargin), float64(leastMiniHeight))
	w := min(float64(miniWidth), maxW, maxH*ratio)
	h := w / ratio
	width := int(math.Round(w))
	height := int(math.Round(h))
	x := room.X + max(room.Width-width-miniMargin, 0)
	y := room.Y + max(room.Height-height-miniMargin, 0)
	return mygo.Rectangle{X: x, Y: y, Width: width, Height: height}
}

// shapedWindow is what giving a window a shape needs of it.
type shapedWindow interface {
	ContentBounds() mygo.Rectangle
	SetContentBounds(mygo.Rectangle)
	SetAspectRatio(float64)
	SetMinimumSize(width, height int)
	SetAlwaysOnTop(bool)
	IsFullScreen() bool
	IsMaximized() bool
}

// playerShape keeps the player's window in the shape of its picture, so that
// neither has bars.
type playerShape struct {
	ratio float64
	// surface is how large the viewer has the window, and given the size this
	// last gave it: a portrait picture that did not fit leaves the next
	// landscape one as large as before.
	surface float64
	given   mygo.Rectangle
	// mini records whether the window is in always-on-top mini mode,
	// pendingMini waits for fullscreen exit to finish before shrinking,
	// pinned records manual always-on-top independent of mini mode, and
	// beforeMini holds the last normal bounds to restore when leaving mini.
	mini        bool
	pendingMini bool
	pinned      bool
	beforeMini  mygo.Rectangle
}

// syncAlwaysOnTop keeps the window above others whenever either manual pin or
// mini mode is active (unless the window is currently full screen).
func (s *playerShape) syncAlwaysOnTop(w shapedWindow) {
	w.SetAlwaysOnTop(!w.IsFullScreen() && (s.pinned || s.mini))
}

// setPinned toggles manual always-on-top independently of mini mode.
func (s *playerShape) setPinned(w shapedWindow, on bool) {
	s.pinned = on
	s.syncAlwaysOnTop(w)
}

// follow gives the window the picture's ratio. One that fills the screen gets it
// as it leaves.
func (s *playerShape) follow(w shapedWindow, ratio float64, room func(mygo.Rectangle) mygo.Rectangle) {
	if ratio <= 0 {
		return
	}
	s.ratio = ratio
	if w.IsFullScreen() {
		return
	}
	w.SetAspectRatio(ratio)
	if w.IsMaximized() {
		return
	}
	now := w.ContentBounds()
	if s.mini {
		w.SetMinimumSize(leastMini(ratio))
		if off := float64(now.Width) - float64(now.Height)*ratio; math.Abs(off) <= math.Max(1, ratio) {
			return
		}
		target := room(now)
		surface := float64(now.Width) * float64(now.Height)
		least, _ := leastMini(ratio)
		cw := max(math.Sqrt(surface*ratio), float64(least))
		cw = min(cw, float64(target.Width), float64(target.Height)*ratio)
		ch := cw / ratio
		within := func(middle, size, from, length int) int {
			return min(max(middle-size/2, from), from+max(length-size, 0))
		}
		wNum, hNum := int(math.Round(cw)), int(math.Round(ch))
		s.given = mygo.Rectangle{
			X:      within(now.X+now.Width/2, wNum, target.X, target.Width),
			Y:      within(now.Y+now.Height/2, hNum, target.Y, target.Height),
			Width:  wNum,
			Height: hNum,
		}
		w.SetContentBounds(s.given)
		return
	}
	s.beforeMini = now
	if now.Width != s.given.Width || now.Height != s.given.Height {
		s.surface = float64(now.Width) * float64(now.Height)
	}
	w.SetMinimumSize(leastPlayer(ratio))
	if off := float64(now.Width) - float64(now.Height)*ratio; math.Abs(off) <= math.Max(1, ratio) {
		return
	}
	s.given = shapedTo(ratio, s.surface, now, room(now))
	w.SetContentBounds(s.given)
}

// enterMini shrinks the window to a compact floating corner and pins it on top.
// If the window is still exiting full screen, it defers applying bounds until
// finishPendingMini runs from OnLeaveFullScreen so normal bounds are preserved.
func (s *playerShape) enterMini(w shapedWindow, room func(mygo.Rectangle) mygo.Rectangle) {
	if s.mini {
		return
	}
	ratio := s.ratio
	if ratio <= 0 {
		ratio = 16.0 / 9
		s.ratio = ratio
	}
	if w.IsFullScreen() {
		s.pendingMini = true
		return
	}
	now := w.ContentBounds()
	s.beforeMini = now
	s.surface = float64(now.Width) * float64(now.Height)
	s.applyMini(w, ratio, room(now))
}

func (s *playerShape) applyMini(w shapedWindow, ratio float64, room mygo.Rectangle) {
	s.pendingMini = false
	s.mini = true
	s.syncAlwaysOnTop(w)
	w.SetMinimumSize(leastMini(ratio))
	w.SetAspectRatio(ratio)
	s.given = miniBounds(ratio, room)
	w.SetContentBounds(s.given)
}

// finishPendingMini applies a deferred mini transition after leaving full screen.
func (s *playerShape) finishPendingMini(w shapedWindow, room func(mygo.Rectangle) mygo.Rectangle) bool {
	if !s.pendingMini {
		return false
	}
	ratio := s.ratio
	if ratio <= 0 {
		ratio = 16.0 / 9
		s.ratio = ratio
	}
	ref := s.beforeMini
	if ref.Width <= 0 || ref.Height <= 0 {
		ref = w.ContentBounds()
	}
	s.applyMini(w, ratio, room(ref))
	return true
}

// leaveMini unpins the window and restores its previous size and position,
// adapting to the current video ratio if it changed while in mini mode.
func (s *playerShape) leaveMini(w shapedWindow, room func(mygo.Rectangle) mygo.Rectangle) {
	if s.pendingMini {
		s.pendingMini = false
		return
	}
	if !s.mini {
		return
	}
	s.mini = false
	s.syncAlwaysOnTop(w)
	ratio := s.ratio
	if ratio <= 0 {
		ratio = 16.0 / 9
	}
	w.SetMinimumSize(leastPlayer(ratio))
	w.SetAspectRatio(ratio)
	target := s.beforeMini
	if target.Width <= 0 || target.Height <= 0 {
		target = w.ContentBounds()
	}
	surface := s.surface
	if surface <= 0 {
		surface = float64(target.Width) * float64(target.Height)
	}
	s.given = shapedTo(ratio, surface, target, room(target))
	w.SetContentBounds(s.given)
}

// newPlayerSize is how large the window is before the viewer sized one: by the
// screen, whatever the main window is.
func newPlayerSize(screen mygo.Rectangle) (width, height int) {
	const ratio = 16.0 / 9
	w := max(playerShare*float64(screen.Width), min(playerWidth, 0.85*float64(screen.Width)))
	w = min(w, 0.85*float64(screen.Height)*ratio)
	return int(math.Round(w)), int(math.Round(w / ratio))
}

// aside moves a window just opened off the middle of main when it would hide it:
// to the side with more room, on the same height, so that main shows beside it.
// Where the screen leaves neither side enough, it goes to its top or bottom.
func (s *playerShape) aside(w shapedWindow, main mygo.Rectangle, room func(mygo.Rectangle) mygo.Rectangle) {
	now := w.ContentBounds()
	covers := func(r mygo.Rectangle) float64 {
		return float64(overlap(r, main)) / float64(max(main.Width*main.Height, 1))
	}
	if w.IsFullScreen() || w.IsMaximized() || covers(now) <= hidesShare {
		return
	}
	screen, step := room(main), int(asideShare*float64(main.Width))
	at := func(x int) mygo.Rectangle {
		r := now
		r.X = min(max(x, screen.X), screen.X+max(screen.Width-r.Width, 0))
		r.Y = min(max(main.Y+(main.Height-r.Height)/2, screen.Y), screen.Y+max(screen.Height-r.Height, 0))
		return r
	}
	right, left := at(main.X+step), at(main.X+main.Width-step-now.Width)
	best := right
	if covers(left) < covers(right) {
		best = left
	}
	if shows := max(best.X-main.X, main.X+main.Width-best.X-best.Width); float64(shows) < thinShare*float64(main.Width) {
		low, high := best, best
		low.Y, high.Y = screen.Y+max(screen.Height-best.Height, 0), screen.Y
		if best = low; covers(high) < covers(low) {
			best = high
		}
	}
	if s.given.Width == now.Width && s.given.Height == now.Height {
		s.given = best
	}
	w.SetContentBounds(best)
}

// overlap is how much two windows cover of each other.
func overlap(a, b mygo.Rectangle) int {
	w := min(a.X+a.Width, b.X+b.Width) - max(a.X, b.X)
	h := min(a.Y+a.Height, b.Y+b.Height) - max(a.Y, b.Y)
	return max(w, 0) * max(h, 0)
}

// release lets the window have any shape, so that full screen is the whole of
// the screen, with the controls at its edges and bars beside the picture.
func (*playerShape) release(w shapedWindow) { w.SetAspectRatio(0) }

// again shapes the window once more, after it filled the screen.
func (s *playerShape) again(w shapedWindow, room func(mygo.Rectangle) mygo.Rectangle) {
	s.follow(w, s.ratio, room)
}

// roomOnScreen is what the display a window is on leaves it.
func roomOnScreen(at mygo.Rectangle) mygo.Rectangle { return mygo.Screen.DisplayMatching(at).WorkArea }
