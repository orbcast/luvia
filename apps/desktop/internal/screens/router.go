// Package screens assembles the app's destinations: the title page and the
// player open as screens over the navigation pages, and Back returns to where
// the viewer came from. It is pure assembly; the pages own their own state.
package screens

import (
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/danmaku"
	"luvia/apps/desktop/internal/detail"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/player"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/videocache"
)

// mode is which screen the router currently shows.
const (
	modeNav = iota
	modeDetail
	modePlayer
)

// Deps are the router's collaborators. Base draws the selected navigation page;
// OpenVideo lets tests replace the system media framework.
type Deps struct {
	Source source.Source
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
	// none, such as the player.
	WindowButtons func(bool)
	// SetFullScreen takes the window in and out of full screen, and
	// WindowFullScreen reports where the desktop last put it.
	SetFullScreen    func(bool)
	WindowFullScreen func() bool
	Intro            func()
	OpenVideo        func(string) (*ui.VideoPlayer, error)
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
	deps   Deps
	detail *detail.Page
	player *player.Page
	mode   int
}

// New wires the screens. Callbacks reference the router itself, which is safe
// because they only run once a viewer acts.
func New(deps Deps) *Router {
	r := &Router{deps: deps}
	r.detail = detail.New(detail.Deps{
		Source: deps.Source, Library: deps.Library, Images: deps.Images,
		WatchPath: deps.PlayerWatchPath, Run: deps.Run,
		OnPlay: r.openPlayer, OnBack: r.backFromDetail,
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

// View draws the current screen.
func (r *Router) View(c *ui.Context) ui.Element {
	switch r.mode {
	case modeDetail:
		return r.detail.View(c)
	case modePlayer:
		// The window may have left full screen without the player asking, as
		// Escape does, so the player reads the window before it draws.
		if r.deps.WindowFullScreen != nil {
			r.player.SyncFullScreen(r.deps.WindowFullScreen())
		}
		return r.player.View(c)
	default:
		r.setImmersive(false)
		r.setWindowButtons(false)
		if r.deps.Base != nil {
			return r.deps.Base(c)
		}
		return ui.Box(c).Fill()
	}
}

// OpenDetail opens the title page for ref.
func (r *Router) OpenDetail(ref source.Ref) {
	r.mode = modeDetail
	r.setImmersive(true)
	r.setWindowButtons(false)
	r.detail.Open(ref)
	r.refresh()
}

func (r *Router) openPlayer(d source.Detail, episodes []source.Episode, index int) {
	r.mode = modePlayer
	r.setWindowButtons(true)
	if r.deps.Intro != nil {
		r.deps.Intro()
	}
	r.player.Open(d, episodes, index)
	r.refresh()
}

func (r *Router) backFromDetail() {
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

func (r *Router) backFromPlayer() {
	r.mode = modeDetail
	r.setWindowButtons(false)
	r.detail.RefreshWatch()
	r.refresh()
}

// Reset returns to the navigation pages when the viewer picks a destination.
func (r *Router) Reset() {
	r.mode = modeNav
	r.setImmersive(false)
	r.setWindowButtons(false)
}

// Close releases background resources held by screens the router owns.
func (r *Router) Close() {
	if r == nil {
		return
	}
	r.player.Close()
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
