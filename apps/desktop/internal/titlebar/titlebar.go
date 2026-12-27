// Package titlebar draws the window buttons where the system draws none, the
// same set in every window of the app.
package titlebar

import (
	"slices"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/shape"
	"luvia/apps/desktop/locales"
)

// Drawn window buttons' measures.
const (
	buttonWidth, buttonHeight = 40, 32
	buttonGap, buttonInset    = 2, 6
)

// Native reports whether the system draws the window's buttons over
// the page, as macOS does its traffic lights. Elsewhere the app draws the set
// the desktop puts in its title bars.
func Native(goos string) bool { return goos == "darwin" }

// LightSize is how large the lights are on macOS, and LightsX and LightsY where
// they stand in the main window, clear of its corner.
const (
	LightSize        = 16
	LightsX, LightsY = 24, 22
)

// Corner is the distance of the buttons from the window's corner.
type Corner struct{ X, Y float32 }

// Edge is the corner of a window with nothing else along its top.
var Edge = Corner{buttonInset, buttonInset}

// Middle is the corner that centers the buttons on a row from top on, height
// high.
func Middle(x, top, height float32) Corner { return Corner{x, top + (height-buttonHeight)/2} }

// Room is how wide the buttons of layout are, at the left and at the right.
func Room(layout mygo.WindowButtons) (left, right float32) {
	wide := func(names []string) float32 {
		n := len(drawn(names))
		if n == 0 {
			return 0
		}
		return float32(n*(buttonWidth+buttonGap) - buttonGap)
	}
	if left = wide(layout.Start); left > 0 {
		return left, 0
	}
	return 0, wide(layout.End)
}

// Bottom is the lower edge of the buttons drawn at corner at, or 0 when layout
// draws none.
func Bottom(layout mygo.WindowButtons, at Corner) float32 {
	if left, right := Room(layout); left == 0 && right == 0 {
		return 0
	}
	return at.Y + buttonHeight
}

func drawn(names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool { _, ok := known[n]; return !ok })
}

// Window is what the buttons act on. *mygo.Window is one.
type Window interface {
	Minimize()
	ToggleMaximize()
	Close()
	IsMaximized() bool
}

type button struct {
	icon  string
	label func(locales.Messages) string
	act   func(Window)
}

var known = map[string]button{
	"minimize": {"minus", locales.Messages.MinimizeWindow, Window.Minimize},
	"maximize": {"square", locales.Messages.MaximizeWindow, Window.ToggleMaximize},
	"close":    {"x", locales.Messages.CloseWindow, Window.Close},
}

// Look is the color of the figures and of what lies under a hovered one. The
// close button has its own.
type Look struct{ Ink, Hover s.Color }

// Buttons are the minimize, maximize and close buttons, in the corner and the
// order the desktop has them: none where layout names none. window may report
// nil while there is none.
func Buttons(layout mygo.WindowButtons, window func() Window, look Look, at Corner) {
	names, side := drawn(layout.End), s.Right(s.Length(at.X))
	if len(layout.Start) > 0 {
		names, side = drawn(layout.Start), s.Left(s.Length(at.X))
	}
	if len(names) == 0 {
		return
	}
	c := ui.Current()
	size := c.Size()
	maximized := func() bool {
		size.Get() // a window changes size as it is maximized
		w := window()
		return w != nil && w.IsMaximized()
	}
	ui.Row().Style(s.Position(s.Absolute), side, s.Top(s.Length(at.Y)), s.Gap(buttonGap)).Children(func() {
		for _, name := range names {
			k := known[name]
			label := func() string { return k.label(locales.In(c.Locale())) }
			b := ui.ButtonBase().Group().Label(label).Tooltip(label).OnClick(func() {
				if w := window(); w != nil {
					k.act(w)
				}
			}).Style(s.Size(buttonWidth, buttonHeight), s.Align(s.Center), s.Justify(s.Center))
			hover, ink := look.Hover, look.Ink
			switch name {
			case "maximize":
				b.MaximizeButton()
			case "close":
				hover, ink = design.Danger, design.OnPicture
			}
			controls.Surface(b, shape.Round(10), controls.Always(design.Clear), controls.Always(hover), design.Fade(design.Quick)).
				Children(func() {
					ui.Box().Style(controls.Words(look.Ink.Alpha(0.8), ink, design.Fade(design.Quick))).
						Children(func() {
							controls.IconOf(func() string {
								if name == "maximize" && maximized() {
									return "copy"
								}
								return k.icon
							}, 16)
						})
				})
		}
	})
}
