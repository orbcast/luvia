package appshell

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

// NativeWindowButtons reports whether the system draws the window's buttons over
// the page, as macOS does its traffic lights. Elsewhere the shell draws the set
// the desktop puts in its title bars.
func NativeWindowButtons(goos string) bool { return goos == "darwin" }

// windowButton is one button of a title bar.
type windowButton struct {
	icon  string
	label func(locales.Messages) string
	act   func(*mygo.Window)
}

var windowButtons = map[string]windowButton{
	"minimize": {"minus", locales.Messages.MinimizeWindow, (*mygo.Window).Minimize},
	"maximize": {"square", locales.Messages.MaximizeWindow, (*mygo.Window).ToggleMaximize},
	"close":    {"x", locales.Messages.CloseWindow, (*mygo.Window).Close},
}

// dragStrip is the band along the window's top that moves it. The navigation and
// the window's buttons lie over it.
func (sh *Shell) dragStrip() {
	bar := ui.Current().TitleBar()
	ui.Row().DragWindow().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Height(func() float32 {
		return max(design.TitleStrip, bar.Get().Bottom)
	}))
}

// windowButtons are the minimize, maximize and close buttons, in the corner and
// the order the desktop has them.
func (sh *Shell) windowButtons() {
	names, side := sh.layout.End, s.Right(buttonInset)
	if len(sh.layout.Start) > 0 {
		names, side = sh.layout.Start, s.Left(buttonInset)
	}
	names = slices.DeleteFunc(slices.Clone(names), func(n string) bool { _, ok := windowButtons[n]; return !ok })
	if len(names) == 0 {
		return
	}
	c := ui.Current()
	size := c.Size()
	maximized := func() bool {
		size.Get() // a window changes size as it is maximized
		return sh.window != nil && sh.window.IsMaximized()
	}
	ui.Row().Style(s.Position(s.Absolute), side, s.Top(buttonInset), s.Gap(buttonGap)).Children(func() {
		for _, name := range names {
			w := windowButtons[name]
			label := func() string { return w.label(locales.In(c.Locale())) }
			b := ui.ButtonBase().Group().Label(label).Tooltip(label).OnClick(func() {
				if sh.window != nil {
					w.act(sh.window)
				}
			}).Style(s.Size(buttonWidth, buttonHeight), s.Align(s.Center), s.Justify(s.Center))
			hover, ink := design.VeilStrong, design.Ink
			switch name {
			case "maximize":
				b.MaximizeButton()
			case "close":
				hover, ink = design.Danger, design.OnPicture
			}
			controls.Surface(b, shape.Round(10), controls.Always(design.Clear), controls.Always(hover), design.Fade(design.Quick)).
				Children(func() {
					ui.Box().Style(controls.Words(design.Ink.Alpha(0.8), ink, design.Fade(design.Quick))).
						Children(func() {
							controls.IconOf(func() string {
								if name == "maximize" && maximized() {
									return "copy"
								}
								return w.icon
							}, 16)
						})
				})
		}
	})
}
