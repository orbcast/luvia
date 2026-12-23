// Package screens assembles the app's destinations: the title page and the
// player open as screens over the navigation pages, and Back returns to where
// the viewer came from. It is pure assembly; the pages own their own state.
package screens

import (
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/danmaku"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/detail"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/player"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/videocache"
)

// mode is which screen the router currently shows in the main window.
const (
	modeNav = iota
	modeDetail
	modePlayer
)

// Directional transitions between list pages and the title detail page.
var (
	detailForwardMotion = ui.ElementTransition{
		Duration: 220 * time.Millisecond,
		Enter:    &ui.Motion{Opacity: 0, Y: 14},
		Exit:     &ui.Motion{Opacity: 0, Scale: 0.98},
	}
	detailBackMotion = ui.ElementTransition{
		Duration: 220 * time.Millisecond,
		Enter:    &ui.Motion{Opacity: 0, Scale: 0.98},
		Exit:     &ui.Motion{Opacity: 0, Y: 14},
	}
	fadeOnlyMotion = ui.ElementTransition{
		Duration: 180 * time.Millisecond,
		Enter:    &ui.Motion{Opacity: 0},
		Exit:     &ui.Motion{Opacity: 0},
	}
)

// Deps are the router's collaborators. Base draws the selected navigation page;
// OpenVideo lets tests replace the system media framework.
type Deps struct {
	Source  source.Source
	Sources []source.Source
	// Danmaku finds comments on a site that pins them to a moment, which is
	// what lets the layer over the picture carry more than the rule's own
	// reviews. A nil lookup leaves the layer to the rule.
	Danmaku   danmaku.Source
	Library   *library.Store
	Images    *media.Loader
	Cache     *videocache.Cache
	Base      func(*ui.Context) ui.Element
	Refresh   func()
	Run       func(func())
	Immersive func(bool)
	// WindowButtons hides the window's own buttons on screens that bring
	// none, such as an in-window player.
	WindowButtons func(bool)
	// SetFullScreen takes the player window (or main window in fallback mode)
	// in and out of full screen, and WindowFullScreen reports its state.
	SetFullScreen    func(bool)
	WindowFullScreen func() bool
	// OpenPlayerWindow, when set, hosts the player in an independent native
	// window instead of replacing the main window content.
	OpenPlayerWindow  func(title string, view func(*ui.Context))
	ClosePlayerWindow func()
	PlayerWindowTitle func(title string)
	Intro             func()
	IntroView         func(*ui.Context)
	StopIntro         func()
	OpenVideo         func(string) (*ui.VideoPlayer, error)
	// PlayerSettingsPath is the file the player keeps its own preferences
	// (the comment layer's setup, and how each title's episodes are read) in,
	// so they outlive a session.
	PlayerSettingsPath string
	// PlayerWatchPath is the file the player keeps the videos a viewer has
	// been through in. It is its own file: a mark is earned by watching, while
	// a preference is chosen, and neither should be able to lose the other.
	PlayerWatchPath string
}

// Router owns the title and player screens and switches between them and the
// navigation pages.
type Router struct {
	deps      Deps
	detail    *detail.Page
	player    *player.Page
	mode      int
	goingBack bool
	lastTitle string
}

// New wires the screens. Callbacks reference the router itself, which is safe
// because they only run once a viewer acts.
func New(deps Deps) *Router {
	r := &Router{deps: deps}
	r.detail = detail.New(detail.Deps{
		Source: deps.Source, Sources: deps.Sources,
		Library: deps.Library, Images: deps.Images,
		WatchPath: deps.PlayerWatchPath, Run: deps.Run,
		OnPlay:     r.openPlayer,
		OnPlayLine: r.openPlayerWithLine,
		OnBack:     r.backFromDetail,
	})
	r.player = player.New(player.Deps{
		Source: deps.Source, Danmaku: deps.Danmaku,
		Library: deps.Library, Images: deps.Images, Cache: deps.Cache, Run: deps.Run,
		OnBack: r.backFromPlayer, OpenVideo: deps.OpenVideo,
		SetFullScreen: deps.SetFullScreen,
		SettingsPath:  deps.PlayerSettingsPath,
		WatchPath:     deps.PlayerWatchPath,
	})
	return r
}

// View draws the current main-window screen with directional transitions
// between list views and the title detail view.
func (r *Router) View(c *ui.Context) ui.Element {
	if r.mode == modePlayer {
		if r.deps.WindowFullScreen != nil {
			r.player.SyncFullScreen(r.deps.WindowFullScreen())
		}
		el := r.player.View(c)
		if r.deps.IntroView != nil {
			r.deps.IntroView(c)
		}
		return el
	}
	motion := detailForwardMotion
	if r.goingBack {
		motion = detailBackMotion
	}
	if c.Preferences().ReduceMotion {
		motion = fadeOnlyMotion
	}
	container := ui.Box(c).Fill()
	container.Children(func() {
		switch r.mode {
		case modeDetail:
			ui.Box(c).Key("screen:detail").Absolute().Left(0).Right(0).Top(0).Bottom(0).
				Transition(motion).Children(func() {
				r.detail.View(c)
			})
		default:
			r.setImmersive(false)
			r.setWindowButtons(false)
			ui.Box(c).Key("screen:nav").Absolute().Left(0).Right(0).Top(0).Bottom(0).
				Transition(motion).Children(func() {
				if r.deps.Base != nil {
					r.deps.Base(c)
				}
			})
		}
	})
	return container
}

// playerView renders the independent native player window content with the
// shared Luvia theme and accessibility preferences.
func (r *Router) playerView(c *ui.Context) {
	theme := design.Theme(c.Theme())
	theme = *theme.WithPreferences(c.Preferences())
	c.SetTheme(&theme)
	if r.deps.WindowFullScreen != nil {
		r.player.SyncFullScreen(r.deps.WindowFullScreen())
	}
	title := formatPlayerTitle(r.player.Title().Title, r.player.CurrentEpisodeTitle())
	if title != r.lastTitle && r.deps.PlayerWindowTitle != nil {
		r.lastTitle = title
		r.deps.PlayerWindowTitle(title)
	}
	r.player.View(c)
	if r.deps.IntroView != nil {
		r.deps.IntroView(c)
	}
}

func formatPlayerTitle(show, episode string) string {
	switch {
	case show != "" && episode != "":
		return show + " — " + episode
	case show != "":
		return show
	case episode != "":
		return episode
	default:
		return "Luvia"
	}
}

// OpenDetail opens the title page for ref.
func (r *Router) OpenDetail(ref source.Ref) {
	r.goingBack = false
	r.mode = modeDetail
	r.setImmersive(true)
	r.setWindowButtons(false)
	r.detail.Open(ref)
	r.refresh()
}

func (r *Router) openPlayer(d source.Detail, episodes []source.Episode, index int) {
	r.openPlayerWithLine(r.deps.Source, d, episodes, index, "")
}

func (r *Router) openPlayerWithLine(src source.Source, d source.Detail, episodes []source.Episode, index int, lineID string) {
	if src != nil {
		r.player.SetSource(src)
	}
	r.player.OpenWithLine(d, episodes, index, lineID)
	epTitle := ""
	if index >= 0 && index < len(episodes) {
		epTitle = episodes[index].Title
	}
	title := formatPlayerTitle(d.Title, epTitle)
	r.lastTitle = title
	if r.deps.OpenPlayerWindow != nil {
		r.deps.OpenPlayerWindow(title, r.playerView)
		if r.deps.Intro != nil {
			r.deps.Intro()
		}
		return
	}
	r.mode = modePlayer
	r.setWindowButtons(true)
	if r.deps.Intro != nil {
		r.deps.Intro()
	}
	r.refresh()
}

func (r *Router) backFromDetail() {
	r.goingBack = true
	r.mode = modeNav
	r.setImmersive(false)
	r.setWindowButtons(false)
	r.refresh()
}

// Back leaves the player screen, which returns the viewer to the title it
// played. The player draws its own way out; the shell's back control and the
// window's own go through here.
func (r *Router) Back() {
	if r.mode == modePlayer {
		r.backFromPlayer()
		return
	}
	if r.mode == modeDetail {
		r.backFromDetail()
	}
}

// PlayerWindowClosed cleans up playback when the independent player window is
// closed by the user or window manager.
func (r *Router) PlayerWindowClosed() {
	if r.deps.StopIntro != nil {
		r.deps.StopIntro()
	}
	r.player.Close()
	r.detail.RefreshWatch()
	r.refresh()
}

func (r *Router) backFromPlayer() {
	if r.deps.StopIntro != nil {
		r.deps.StopIntro()
	}
	if r.deps.ClosePlayerWindow != nil {
		r.player.Close()
		r.deps.ClosePlayerWindow()
		r.detail.RefreshWatch()
		r.refresh()
		return
	}
	r.mode = modeDetail
	r.setWindowButtons(false)
	r.detail.RefreshWatch()
	r.refresh()
}

// Reset returns to the navigation pages when the viewer picks a destination.
func (r *Router) Reset() {
	r.goingBack = true
	r.mode = modeNav
	r.setImmersive(false)
	r.setWindowButtons(false)
}

// Close releases background resources held by screens the router owns.
func (r *Router) Close() {
	if r == nil {
		return
	}
	if r.deps.StopIntro != nil {
		r.deps.StopIntro()
	}
	r.player.Close()
	if r.deps.ClosePlayerWindow != nil {
		r.deps.ClosePlayerWindow()
	}
}

func (r *Router) setImmersive(on bool) {
	if r.deps.Immersive != nil {
		r.deps.Immersive(on)
	}
}

// setWindowButtons hides the window's minimize, maximize and close buttons
// while a screen that brings its own controls owns the window.
func (r *Router) setWindowButtons(hidden bool) {
	if r.deps.WindowButtons != nil {
		r.deps.WindowButtons(hidden)
	}
}

func (r *Router) refresh() {
	if r.deps.Refresh != nil {
		r.deps.Refresh()
	}
}
