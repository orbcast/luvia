package main

import (
	"runtime"
	"runtime/debug"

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
	native playerNative
	shape  playerShape
	// plays counts the titles opened, each shown by a view of its own.
	plays *ui.Signal[int]
}

// playerNative is the native window behavior the player needs of its own.
type playerNative interface {
	titlebar.Window
	shapedWindow
}

// follow gives the window the shape of the picture that plays.
func (w *playerWindow) follow(ratio float64) {
	if w.native != nil {
		w.shape.follow(w.native, ratio, roomOnScreen)
	}
}

// setFullScreen takes the window in and out of full screen, free of the
// picture's shape before it goes in.
func (w *playerWindow) setFullScreen(on bool) {
	at := w.Current()
	if at == nil {
		return
	}
	if on && w.native != nil {
		w.shape.release(w.native)
	}
	at.SetFullScreen(on)
}

// setMini toggles always-on-top mini-window playback.
func (w *playerWindow) setMini(on bool) {
	if w.native == nil {
		return
	}
	if on {
		if at := w.Current(); at != nil && w.native.IsFullScreen() {
			w.shape.enterMini(w.native, roomOnScreen)
			at.SetFullScreen(false)
			return
		}
		w.shape.enterMini(w.native, roomOnScreen)
		return
	}
	w.shape.leaveMini(w.native, roomOnScreen)
}

// setPinned toggles manual always-on-top independently of mini mode.
func (w *playerWindow) setPinned(on bool) {
	if w.native == nil {
		return
	}
	w.shape.setPinned(w.native, on)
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
	width, height := newPlayerSize(mygo.Screen.PrimaryDisplay().WorkArea)
	w := mygo.NewWindow(mygo.WindowOptions{
		// The key is not the one of the window before it had the picture's
		// shape, whose size says nothing for this one.
		Title: "Luvia", Width: width, Height: height, StateKey: "picture", TitleBarStyle: mygo.TitleBarHidden,
		HideWindowButtons: !titlebar.Native(runtime.GOOS), AutoHideMenuBar: true,
		TrafficLightPosition: &mygo.Point{X: player.LightsX, Y: player.LightsY},
		Content:              ui.View(a.playerView),
	})
	w.OnEnterFullScreen(func() {
		a.player.shape.release(w)
		a.player.shape.syncAlwaysOnTop(w)
		a.pages.player.SyncFullScreen(true)
	})
	w.OnLeaveFullScreen(func() {
		a.pages.player.SyncFullScreen(false)
		titlebar.GrowLights(w.NativeHandle())
		if !a.player.shape.finishPendingMini(w, roomOnScreen) {
			a.player.shape.again(w, roomOnScreen)
		}
		a.player.shape.syncAlwaysOnTop(w)
	})
	w.OnUnmaximize(func() { a.player.shape.again(w, roomOnScreen) })
	titlebar.GrowLights(w.NativeHandle())
	w.OnClosed(a.playerClosed)
	a.player.native, a.player.shape = w, playerShape{}
	a.player.follow(16.0 / 9)
	if main, ok := a.window.Current().(interface {
		Bounds() mygo.Rectangle
		IsMinimized() bool
	}); ok && !main.IsMinimized() {
		a.player.shape.aside(w, main.Bounds(), roomOnScreen)
	}
	return w
}

// playerClosed stops what plays, however the window went, and has the title's
// page show what was watched.
func (a *application) playerClosed() {
	a.player.native = nil
	a.player.shape = playerShape{}
	a.intro.Stop()
	a.pages.player.Close()
	a.pages.detail.RefreshWatch()
	// Return freed playback/danmaku/intro heap pages to the OS right away
	// instead of waiting minutes for the background scavenger.
	go debug.FreeOSMemory()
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
