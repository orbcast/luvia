package main

import (
	"runtime"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/appshell"
	"luvia/apps/desktop/internal/appwindow"
	"luvia/apps/desktop/internal/design"
)

// playerWindow is the window playback has to itself, beside the one of the
// pages. There is at most one: another title takes the place of the one playing.
type playerWindow struct {
	*appwindow.Main
	// plays counts the titles opened, each shown by a view of its own.
	plays *ui.Signal[int]
}

func newPlayerWindow(create func() appwindow.Window) playerWindow {
	return playerWindow{appwindow.New(create), ui.NewSignal(0)}
}

// show brings the window up on the title the player just opened.
func (w playerWindow) show(title string) {
	w.plays.Update(func(n int) int { return n + 1 })
	w.Open()
	if at := w.Current(); at != nil {
		at.SetTitle(title)
	}
}

// close shuts the window, whose closing stops what plays.
func (w playerWindow) close() {
	if at := w.Current(); at != nil {
		at.Close()
	}
}

// openPlayerWindow makes the native window. The player's own row holds the way
// out, so none of the system's buttons are drawn over it but macOS's lights.
func (a *application) openPlayerWindow() appwindow.Window {
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: "Luvia", Width: design.WindowWidth, Height: design.WindowHeight,
		MinWidth: design.MinWidth, MinHeight: design.MinHeight,
		StateKey: "player", TitleBarStyle: mygo.TitleBarHidden,
		HideWindowButtons: !appshell.NativeWindowButtons(runtime.GOOS), AutoHideMenuBar: true,
		Content: ui.View(a.playerView),
	})
	w.OnEnterFullScreen(func() { a.pages.player.SyncFullScreen(true) })
	w.OnLeaveFullScreen(func() { a.pages.player.SyncFullScreen(false) })
	w.OnClosed(a.playerClosed)
	return w
}

// playerClosed stops what plays, however the window went, and has the title's
// page show what was watched.
func (a *application) playerClosed() {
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
