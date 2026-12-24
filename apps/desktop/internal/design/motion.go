package design

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Curves.
var (
	// Standard eases color changes, EaseWater the long settles, and Breath the
	// drop's slow change of outline.
	Standard  = ui.CubicBezier(0.4, 0, 0.2, 1)
	EaseWater = ui.CubicBezier(0.22, 1, 0.36, 1)
	Breath    = ui.CubicBezier(0.42, 0, 0.58, 1)
	// EaseOut is the default curve of the design's timed entrances.
	EaseOut = ui.CubicBezier(0, 0, 0.58, 1)
)

// Springs.
var (
	// Water is how the drop travels: quick to leave, soft to arrive.
	Water = ui.Animation{Spring: ui.SpringOptions{Stiffness: 420, Damping: 32, Mass: 0.9}}
	// Slide carries the player's side panel and the controls making room.
	Slide = ui.Animation{Spring: ui.SpringOptions{Stiffness: 260, Damping: 30, Mass: 1}}
	// Drift is the still following the pointer.
	Drift = ui.Animation{Spring: ui.SpringOptions{Stiffness: 60, Damping: 20, Mass: 1}}
)

// WaterAfter is Water starting late, for letters arriving one after another.
func WaterAfter(delay time.Duration) ui.Animation {
	a := Water
	a.Delay = delay
	return a
}

// Fade is a color or an opacity changing along the standard curve. It moves
// nothing, so it still runs while the desktop asks for less motion.
func Fade(d time.Duration) ui.Animation {
	return ui.Animation{Duration: d, Ease: Standard, NonMotion: true}
}

// Timings of the design, in one place because several pages share them.
const (
	// Instant is a change no frame shows halfway. A zero duration would mean a
	// spring to MyGo.
	Instant   = time.Microsecond
	Quick     = 150 * time.Millisecond
	Tone      = 200 * time.Millisecond
	Word      = 300 * time.Millisecond
	ScreenIn  = 280 * time.Millisecond
	TabSwap   = 180 * time.Millisecond
	PanelSwap = 160 * time.Millisecond
	// BarsOut is the player's controls leaving; they return in Tone.
	BarsOut       = 500 * time.Millisecond
	PictureSettle = 1200 * time.Millisecond
	DetailIn      = 300 * time.Millisecond
	NavGlass      = 500 * time.Millisecond
	RoomChange    = 900 * time.Millisecond
	SlideFade     = 900 * time.Millisecond
	BreathTime    = 5500 * time.Millisecond
	// A wait shows after GhostAfter, comes in over GhostIn, and its light
	// passes once in TideTime.
	GhostAfter = 120 * time.Millisecond
	GhostIn    = 300 * time.Millisecond
	TideTime   = 2200 * time.Millisecond
)

// SlowRate is how many frames a second the drop's breath and the slide's time
// are drawn at. They move less than half a pixel in one of those, so more would
// show nothing but cost the same as any other animation.
const SlowRate = 30
