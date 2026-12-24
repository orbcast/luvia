package main

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/appshell"
	"luvia/apps/desktop/internal/appwindow"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/player"
	"luvia/apps/desktop/internal/playintro"
	"luvia/apps/desktop/internal/settings"
	"luvia/apps/desktop/internal/shelf"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/titlebar"
	"luvia/apps/desktop/internal/watchlog"
)

// oneTitle is a source that knows a single film.
type oneTitle struct{ source.Source }

func (oneTitle) ID() string   { return "fake" }
func (oneTitle) Name() string { return "Fake" }
func (oneTitle) Home(context.Context) (source.Home, error) {
	return source.Home{}, nil
}
func (oneTitle) List(context.Context, source.ListQuery) (source.Page, error) {
	return source.Page{Page: 1}, nil
}
func (oneTitle) Detail(_ context.Context, ref source.Ref) (source.Detail, error) {
	return source.Detail{Ref: ref, Title: "A Film", Kind: source.Movie}, nil
}
func (oneTitle) Episodes(_ context.Context, ref source.Ref) ([]source.Episode, error) {
	return []source.Episode{{Media: ref, ID: "1", Number: 1, Title: "A Film"}}, nil
}
func (oneTitle) Resolve(context.Context, source.Episode, string) (source.Playback, error) {
	return source.Playback{}, &source.Error{Kind: source.ErrNotFound, Source: "fake", Op: "resolve"}
}

// fakeWindow stands for a native one, closing as one does.
type fakeWindow struct {
	title  string
	shown  int
	full   bool
	closed []func()
}

func (w *fakeWindow) Show()                 { w.shown++ }
func (w *fakeWindow) Focus()                {}
func (w *fakeWindow) Invalidate()           {}
func (w *fakeWindow) SetFullScreen(on bool) { w.full = on }
func (w *fakeWindow) SetTitle(title string) { w.title = title }
func (w *fakeWindow) OnClosed(fn func()) func() {
	w.closed = append(w.closed, fn)
	return func() {}
}
func (w *fakeWindow) Close() {
	for _, fn := range w.closed {
		fn()
	}
	w.closed = nil
}

// opened is the whole window over a source of one film.
func opened(t *testing.T) (*application, *ui.Tester) {
	t.Helper()
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	a := &application{intro: playintro.New(), profile: profile{
		source: oneTitle{}, shelf: shelf.New(store), watch: watchlog.Open(""), prefs: player.OpenPrefs(""),
		images: media.New(t.TempDir(), media.Options{}),
	}}
	a.shell = appshell.New(a.profile.images)
	a.shell.SetWindow(nil, mygo.WindowButtons{End: []string{"close"}})
	a.window = appwindow.New(func() appwindow.Window { return &fakeWindow{} })
	a.player = newPlayerWindow(func() appwindow.Window {
		w := &fakeWindow{}
		w.OnClosed(a.playerClosed)
		return w
	})
	a.settings = settings.New(settings.Deps{Room: a.shell.Room, Theme: func() mygo.ThemeSource { return mygo.ThemeDark },
		SetTheme: func(mygo.ThemeSource) {}, Locale: func() string { return "en" }, SetLocale: func(string) {}})
	a.pages = newPageSet(a)
	a.shell.SetContent(a.pages.content())
	tt := ui.NewTester(a.shell.View, 1280, 900)
	t.Cleanup(func() {
		tt.Close()
		a.pages.close()
		a.profile.shelf.Close()
	})
	tt.SetLocale("en")
	tt.Frame()
	return a, tt
}

// TestThePlayerHasItsOwnWindow walks from a title to its player and back: the
// title stays where it is, and only the player's window opens and closes.
func TestThePlayerHasItsOwnWindow(t *testing.T) {
	a, tt := opened(t)
	playing := func() *fakeWindow {
		w, _ := a.player.Current().(*fakeWindow)
		return w
	}
	film := func(id, title string) {
		t.Helper()
		ref := source.Ref{Source: "fake", ID: id}
		list, _ := oneTitle{}.Episodes(context.Background(), ref)
		a.pages.play(oneTitle{}, source.Detail{Ref: ref, Title: title}, list, 0, "")
	}
	a.pages.openTitle(source.Card{Ref: source.Ref{Source: "fake", ID: "film"}})
	tt.Advance(time.Second)
	if a.shell.Screen() != appshell.ScreenTitle || playing() != nil {
		t.Fatal("a title opened a window")
	}

	film("film", "A Film")
	first := playing()
	if first == nil || first.title != "A Film" || !a.intro.Active() {
		t.Fatalf("the player's window is %+v, its opening runs: %v", first, a.intro.Active())
	}
	theirs := ui.NewTester(a.playerView, 1280, 900)
	defer theirs.Close()
	theirs.SetLocale("en")
	theirs.Advance(time.Second)
	if !theirs.HasText("A Film") {
		t.Fatalf("the player does not say what plays: %v", theirs.Texts())
	}
	a.intro.Stop()
	theirs.Frame()
	if !theirs.DragRegionAt(ui.Point{X: 640, Y: 20}) || !theirs.DragRegionAt(ui.Point{X: 640, Y: 60}) || theirs.DragRegionAt(ui.Point{X: 640, Y: 400}) {
		t.Fatal("the player's window moves by something other than its top")
	}

	// The pages keep their window: the title still shows, and going elsewhere
	// stops nothing.
	tt.Advance(time.Second)
	if a.shell.Screen() != appshell.ScreenTitle {
		t.Fatal("the title gave way to the player")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Fullscreen"); ok {
		t.Fatal("the player shows among the pages")
	}
	a.shell.Navigate(appshell.Library)
	if playing() != first {
		t.Fatal("a destination closed the player")
	}

	// Another title takes the same window.
	film("other", "Another")
	theirs.Advance(time.Second)
	if playing() != first || first.shown != 1 || first.title != "Another" || !theirs.HasText("Another") {
		t.Fatalf("the second title shows as %+v: %v", playing(), theirs.Texts())
	}

	theirs.Key(0, ui.KeyEscape)
	if playing() != nil || a.intro.Active() {
		t.Fatal("escape left its window or its opening")
	}
	if a.window.Current() != nil {
		t.Fatal("closing the player opened the window of the pages")
	}

	// The window's own close button does the same.
	film("film", "A Film")
	second := playing()
	second.Close()
	if second == first || playing() != nil || a.intro.Active() {
		t.Fatal("closing the window left the player on")
	}

	// A change of source takes the player with it.
	film("film", "A Film")
	a.pages.close()
	if playing() != nil || a.intro.Active() {
		t.Fatal("the pages of the old source left their player")
	}
}

// TestScreensTakeHaste covers a viewer faster than the changes of page: whatever
// was cut short, the last place asked for is there whole and nothing else is.
func TestScreensTakeHaste(t *testing.T) {
	a, tt := opened(t)
	ref := source.Ref{Source: "fake", ID: "film"}
	list, _ := oneTitle{}.Episodes(context.Background(), ref)
	for range 3 {
		for _, page := range []appshell.Page{appshell.Library, appshell.Search, appshell.Discover, appshell.Following} {
			a.shell.Navigate(page)
			tt.Advance(40 * time.Millisecond)
		}
		a.pages.openTitle(source.Card{Ref: ref})
		tt.Advance(40 * time.Millisecond)
		a.pages.play(oneTitle{}, source.Detail{Ref: ref, Title: "A Film"}, list, 0, "")
		tt.Advance(40 * time.Millisecond)
		a.shell.Navigate(appshell.Settings)
		tt.Advance(40 * time.Millisecond)
	}
	tt.Advance(2 * time.Second)
	if got := a.shell.Screen(); got != appshell.ScreenPages || a.shell.Selected() != appshell.Settings {
		t.Fatalf("on screen %v, page %v", got, a.shell.Selected())
	}
	if _, ok := tt.AccessByRole(ui.RoleHeading, "Settings"); !ok {
		t.Fatalf("the settings do not show: %v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Fullscreen"); ok {
		t.Fatal("the player is left under the page")
	}
}

// TestPagesAtRestDrawNothing covers the promise that a window nobody touches
// costs nothing where nothing on it moves.
func TestPagesAtRestDrawNothing(t *testing.T) {
	a, tt := opened(t)
	for _, page := range []appshell.Page{appshell.Following, appshell.Search, appshell.Settings} {
		a.shell.Navigate(page)
		for range 40 {
			tt.Advance(100 * time.Millisecond)
		}
		if tt.FrameRequested() {
			t.Errorf("page %v at rest asks for frames", page)
		}
	}
}

// TestThePlayersDrawnButtonsActOnItsWindow covers Windows and Linux, where both
// windows have the same buttons and each set moves its own.
func TestThePlayersDrawnButtonsActOnItsWindow(t *testing.T) {
	native := &fakeButtons{}
	tt := ui.NewTester(func() {
		titlebar.Buttons(mygo.WindowButtons{End: []string{"minimize", "maximize", "close"}}, func() titlebar.Window { return native },
			titlebar.Look{Ink: design.Ink, Hover: design.VeilStrong}, titlebar.Edge)
	}, 800, 600)
	defer tt.Close()
	tt.SetLocale("en")
	tt.Frame()
	for _, name := range []string{"Minimize window", "Maximize window", "Close window"} {
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
	}
	if got := *native; got != (fakeButtons{1, 1, 1}) {
		t.Fatalf("the buttons did %+v", got)
	}
}

type fakeButtons struct{ minimized, maximized, closed int }

func (b *fakeButtons) Minimize()         { b.minimized++ }
func (b *fakeButtons) ToggleMaximize()   { b.maximized++ }
func (b *fakeButtons) Close()            { b.closed++ }
func (b *fakeButtons) IsMaximized() bool { return b.maximized%2 == 1 }
