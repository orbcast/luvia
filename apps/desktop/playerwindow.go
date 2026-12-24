package main

import (
	"runtime"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/appwindow"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/player"
	"luvia/apps/desktop/internal/titlebar"
)

// playerWindow is the window playback has to itself, beside the one of the
// pages. There is at most one: another title takes the place of the one playing.
type playerWindow struct {
	*appwindow.Main
	// native is what the drawn buttons act on, nil while there is none.
	native titlebar.Window
	// plays counts the titles opened, each shown by a view of its own.
	plays *ui.Signal[int]
}

func newPlayerWindow(create func() appwindow.Window) *playerWindow {
	return &playerWindow{Main: appwindow.New(create), plays: ui.NewSignal(0)}
}

// show brings the window up on the title the player just opened.
func (w *playerWindow) show(title string) {
	w.plays.Update(func(n int) int { return n + 1 })
	w.Open()
	if at := w.Current(); at != nil {
		at.SetTitle(title)
	}
}

// close shuts the window, whose closing stops what plays.
func (w *playerWindow) close() {
	if at := w.Current(); at != nil {
		at.Close()
	}
}

// buttons draws the window's buttons over the picture, the same as the main
// window's: nil where the system has its own or the desktop asks for none.
func (w *playerWindow) buttons(layout mygo.WindowButtons) func() {
	if len(layout.Start)+len(layout.End) == 0 {
		return nil
	}
	return func() {
		titlebar.Buttons(layout, func() titlebar.Window { return w.native }, titlebar.Look{Ink: design.OnPicture, Hover: design.OnPicture.Alpha(0.16)})
	}
}

// drawnButtons are the buttons the app draws itself, at the ends the desktop has
// them: none on macOS, which keeps its lights, and none where the desktop asks
// for none, as under a tiling compositor.
func drawnButtons() mygo.WindowButtons {
	if titlebar.Native(runtime.GOOS) {
		return mygo.WindowButtons{}
	}
	return mygo.Theme.WindowButtons()
}

// openPlayerWindow makes the native window. macOS's lights stand in the player's
// first row, with the words after them.
func (a *application) openPlayerWindow() appwindow.Window {
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: "Luvia", Width: design.WindowWidth, Height: design.WindowHeight,
		MinWidth: design.MinWidth, MinHeight: design.MinHeight,
		StateKey: "player", TitleBarStyle: mygo.TitleBarHidden,
		HideWindowButtons: !titlebar.Native(runtime.GOOS), AutoHideMenuBar: true,
		TrafficLightPosition: &mygo.Point{X: player.LightsX, Y: player.LightsY},
		Content:              ui.View(a.playerView),
	})
	w.OnEnterFullScreen(func() { a.pages.player.SyncFullScreen(true) })
	w.OnLeaveFullScreen(func() { a.pages.player.SyncFullScreen(false) })
	w.OnClosed(a.playerClosed)
	a.player.native = w
	return w
}

// playerClosed stops what plays, however the window went, and has the title's
// page show what was watched.
func (a *application) playerClosed() {
	a.player.native = nil
	a.intro.Stop()
	a.pages.player.Close()
	a.pages.detail.RefreshWatch()
}

func (a *application) playerView() {
	c := ui.Current()
	c.SetThemes(design.Themes())
	c.SetTooltipStyle(design.Tooltip)
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip), s.Font(design.Text), s.Background(design.PictureInk)).Children(func() {
		ui.DynamicOn(a.player.plays.Get, func(int) { a.pages.player.View() })
		a.intro.View()
	})
}
