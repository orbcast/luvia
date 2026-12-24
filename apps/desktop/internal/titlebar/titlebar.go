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

// Bottom is how much of a window's top the drawn buttons take, with their
// margin.
const Bottom = buttonInset + buttonHeight + buttonInset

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
func Buttons(layout mygo.WindowButtons, window func() Window, look Look) {
	names, side := layout.End, s.Right(buttonInset)
	if len(layout.Start) > 0 {
		names, side = layout.Start, s.Left(buttonInset)
	}
	names = slices.DeleteFunc(slices.Clone(names), func(n string) bool { _, ok := known[n]; return !ok })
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
	ui.Row().Style(s.Position(s.Absolute), side, s.Top(buttonInset), s.Gap(buttonGap)).Children(func() {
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
