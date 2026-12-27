// Package appshell is the window around the pages: the ground they dye, the five
// words of the navigation, the window's own buttons where the system draws none,
// and the menu.
package appshell

import (
	"slices"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/room"
	"luvia/apps/desktop/internal/shape"
	"luvia/apps/desktop/internal/titlebar"
	"luvia/apps/desktop/locales"
)

//go:generate python3 -B ../../../../scripts/generate-desktop-icons.py

// Page is a destination of the navigation.
type Page int

// The destinations, in the navigation's order.
const (
	Discover Page = iota
	Library
	Following
	Search
	Settings
)

var pages = [...]Page{Discover, Library, Following, Search, Settings}

// Pages returns the destinations in order.
func Pages() [5]Page { return pages }

// Label names the destination.
func (p Page) Label(m locales.Messages) string {
	switch p {
	case Discover:
		return m.Discover()
	case Library:
		return m.Library()
	case Following:
		return m.Following()
	case Search:
		return m.Search()
	case Settings:
		return m.Settings()
	default:
		return ""
	}
}

// Screen is what covers the window.
type Screen int

// The screens: the navigation's pages, and a title's page over them.
const (
	ScreenPages Screen = iota
	ScreenTitle
)

// Content shows the window's screens. A switch of source brings another.
type Content struct {
	Pages func(Page)
	Title func()
}

// Shell is the state of the main window. It outlives the window, which macOS
// lets close and open again.
type Shell struct {
	page    *ui.Signal[Page]
	screen  *ui.Signal[Screen]
	content *ui.Signal[*Content]

	images     *media.Loader
	room       *room.Room
	onNavigate func(Page)
	onSearch   func()

	window *mygo.Window
	layout *ui.Signal[mygo.WindowButtons]
}

func sameButtons(a, b mygo.WindowButtons) bool {
	return slices.Equal(a.Start, b.Start) && slices.Equal(a.End, b.End)
}

// New makes a shell whose ground takes its colors from images.
func New(images *media.Loader) *Shell {
	return &Shell{
		images: images, page: ui.NewSignal(Discover), screen: ui.NewSignal(ScreenPages),
		content: ui.NewSignal[*Content](nil),
		layout:  ui.NewSignalFunc(mygo.WindowButtons{}, sameButtons),
	}
}

// Room is the room of the window showing now.
func (sh *Shell) Room() *room.Room { return sh.room }

// SetWindow names the window the drawn buttons act on, and the buttons to draw:
// none where the system draws its own.
func (sh *Shell) SetWindow(w *mygo.Window, layout mygo.WindowButtons) {
	sh.window = w
	sh.layout.Set(mygo.WindowButtons{
		Start: slices.Clone(layout.Start),
		End:   slices.Clone(layout.End),
	})
}

// SetContent replaces what the window shows.
func (sh *Shell) SetContent(c *Content) { sh.content.Set(c) }

// SetOnNavigate is told each choice of a destination, even the one showing.
func (sh *Shell) SetOnNavigate(fn func(Page)) { sh.onNavigate = fn }

// SetOnSearch runs after the search shortcut brought the Search page.
func (sh *Shell) SetOnSearch(fn func()) { sh.onSearch = fn }

// Selected is the destination under the current screen.
func (sh *Shell) Selected() Page { return sh.page.Peek() }

// Screen is what covers the window now.
func (sh *Shell) Screen() Screen { return sh.screen.Peek() }

// Show brings a screen over the pages, or takes it away.
func (sh *Shell) Show(screen Screen) { sh.screen.Set(screen) }

// Navigate goes to a destination, leaving a title.
func (sh *Shell) Navigate(p Page) {
	if p < Discover || p > Settings {
		return
	}
	if sh.room != nil {
		sh.room.Wake()
	}
	sh.page.Set(p)
	sh.screen.Set(ScreenPages)
	if sh.onNavigate != nil {
		sh.onNavigate(p)
	}
}

// shown is one state of the window's content.
type shown struct {
	content *Content
	screen  Screen
	page    Page
}

// View is the window's content.
func (sh *Shell) View() {
	c := ui.Current()
	c.SetThemes(design.Themes())
	c.SetTooltipStyle(design.Tooltip)
	r := room.New(sh.images)
	sh.room = r
	sh.shortcuts()

	ground := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip), s.Font(design.Text))
	ground.ObserveInput(func(ui.InputEvent) { r.Wake() })
	ground.Draw(func(p *ui.Painter, box ui.Rect) { p.Fill(box, r.Ground(p), 0) })
	r.Follow(ground)
	ground.Children(func() {
		ui.Box().Style(controls.Fill).Children(func() {
			ui.DynamicOn(func() shown {
				at := shown{sh.content.Get(), sh.screen.Get(), 0}
				if at.screen == ScreenPages {
					at.page = sh.page.Get()
				}
				return at
			}, func(at shown) {
				if at.content == nil {
					return
				}
				switch at.screen {
				case ScreenTitle:
					at.content.Title()
				default:
					at.content.Pages(at.page)
				}
			})
		})
		sh.dragStrip()
		ui.Show(func() bool { return sh.screen.Get() == ScreenPages }, sh.navigation)
		ui.Dynamic(func() {
			titlebar.Buttons(sh.layout.Get(), func() titlebar.Window {
				if sh.window == nil {
					return nil
				}
				return sh.window
			}, titlebar.Look{Ink: design.Ink, Hover: design.VeilStrong}, titlebar.Edge)
		})
	})
}

func (sh *Shell) shortcuts() {
	keys := [...]ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5}
	for i, p := range pages {
		ui.Shortcut(ui.Cmd, keys[i], func() { sh.Navigate(p) })
	}
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() { sh.Navigate(Settings) })
	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
		if sh.Screen() != ScreenPages {
			return
		}
		sh.Navigate(Search)
		if sh.onSearch != nil {
			sh.onSearch()
		}
	})
}

// navDrop is the one drop of the navigation.
type navDrop struct{ of *Shell }

// tightNav is below which the words stand closer, for the widest of the
// desktops' fonts to fit.
const tightNav = 440

var navChosen = shape.Round(22, 18, 21, 19)

// navigation is five words over the picture. The corners stay empty for the
// window's buttons.
func (sh *Shell) navigation() {
	c := ui.Current()
	size, bar := c.Size(), c.TitleBar()
	m := func() locales.Messages { return locales.In(c.Locale()) }
	pad := ui.NewMemo(func() float32 {
		switch width := size.Get().Width; {
		case width < tightNav:
			return 7
		case width < design.Narrow:
			return 11
		default:
			return 20
		}
	})
	top := func() float32 {
		// Where the words would meet the window's buttons they go under them.
		// App-drawn buttons leave c.TitleBar().Bottom empty on Windows/Linux.
		if size.Get().Width < design.NavUnderButtons {
			return max(design.NavTop, bar.Get().Bottom+4, titlebar.Bottom(sh.layout.Get(), titlebar.Edge)+4)
		}
		return design.NavTop
	}
	ui.Row().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(top), s.Justify(s.Center)).Children(func() {
		pane := ui.Row().Role(ui.RoleNavigation).Label(func() string { return m().Navigation() }).Style(s.Padding(4), s.Align(s.Center))
		shape.Glaze(pane, shape.Pane{Outline: shape.Pill(), Blur: design.BlurPane, On: sh.room.Scrolled,
			Tone: shape.NewTone(func() s.Color {
				if sh.room.Scrolled() {
					return design.Glass
				}
				return design.Clear
			}, design.Fade(design.NavGlass))})
		pane.Children(func() {
			for _, p := range pages {
				sh.destination(p, m, pad)
			}
		})
	})
}

func (sh *Shell) destination(p Page, m func() locales.Messages, pad *ui.Memo[float32]) {
	on := ui.NewMemo(func() bool { return sh.page.Get() == p })
	label := func() string { return p.Label(m()) }
	b := ui.ButtonBase().Group().Role(ui.RoleLink).Label(label).OnClick(func() { sh.Navigate(p) }).Style(
		s.Height(40), s.Align(s.Center), s.NoShrink(true), s.NoWrap(true), s.Dynamic(func() s.Attr {
			if pad.Get() < 20 {
				return s.Of(s.PaddingX(pad.Get()), design.Body(14, 21, design.Semibold))
			}
			return s.Of(s.PaddingX(20), design.Body(15, 22.5, design.Semibold))
		}))
	ui.Watch(on.Get, func(on, _ bool) {
		if on {
			b.Current(ui.CurrentPage)
		} else {
			b.Current(0)
		}
	})
	controls.Focused(b, shape.Pill()).Children(func() {
		controls.Slide(on.Get, navDrop{sh}, navChosen, design.Ink)
		ui.Text(label).Style(controls.Picked(on.Get, 0.8))
	})
}

// dragStrip is the band along the window's top that moves it. The navigation and
// the window's buttons lie over it.
func (sh *Shell) dragStrip() {
	bar := ui.Current().TitleBar()
	ui.Row().DragWindow().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Height(func() float32 {
		return max(design.TitleStrip, bar.Get().Bottom)
	}))
}
