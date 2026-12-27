package tests

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/appshell"
	"luvia/apps/desktop/internal/catalog"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/following"
	"luvia/apps/desktop/internal/home"
	"luvia/apps/desktop/internal/search"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/titlebar"
	"luvia/apps/desktop/locales"
)

// macBar is the room macOS keeps for its traffic lights.
var macBar = ui.TitleBar{Height: 28, Bottom: 28, Left: 78}

func newShell(t *testing.T) *appshell.Shell { return appshell.New(newStand(t).images) }

func openShell(t *testing.T, sh *appshell.Shell, width, height float32) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(sh.View, width, height)
	t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	return tt
}

// destinations are the navigation's words as they stand.
func destinations(t *testing.T, tt *ui.Tester, tag string) []ui.AccessInfo {
	t.Helper()
	var out []ui.AccessInfo
	for _, p := range appshell.Pages() {
		n, ok := tt.AccessByRole(ui.RoleLink, p.Label(locales.In(tag)))
		if !ok {
			t.Fatalf("no destination %v in %v", p.Label(locales.In(tag)), tt.Texts())
		}
		out = append(out, n)
	}
	return out
}

func TestAppShellNavigation(t *testing.T) {
	sh := newShell(t)
	tt := openShell(t, sh, 960, 640)
	if sh.Selected() != appshell.Discover {
		t.Fatal("startup must show Discover")
	}
	for i, p := range appshell.Pages() {
		click(t, tt, p.Label(english))
		if sh.Selected() != p {
			t.Fatalf("selected %v, want %v", sh.Selected(), p)
		}
		for j, n := range destinations(t, tt, "en") {
			if (n.Current == ui.CurrentPage) != (i == j) {
				t.Fatalf("with %v chosen, %q is current: %v", p, n.Name, n.Current)
			}
		}
	}
}

func TestAppShellShortcuts(t *testing.T) {
	sh := newShell(t)
	tt := openShell(t, sh, 960, 640)
	for i, key := range []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5} {
		tt.Key(ui.Cmd, key)
		if sh.Selected() != appshell.Pages()[i] {
			t.Fatalf("shortcut %d selected %v", i+1, sh.Selected())
		}
	}
	sh.Navigate(appshell.Page(99))
	sh.Navigate(appshell.Page(-1))
	if sh.Selected() != appshell.Settings {
		t.Fatal("a page that does not exist changed the selection")
	}
	tt.Key(ui.Cmd, ui.Key1)
	tt.Key(ui.Cmd, ui.KeyComma)
	if sh.Selected() != appshell.Settings {
		t.Fatal("the settings shortcut did not navigate")
	}
}

// TestNavigationFitsEveryWindow covers the words in one row, in the middle, clear
// of the window's own buttons, at every size and in both languages and themes.
func TestNavigationFitsEveryWindow(t *testing.T) {
	for _, size := range [][2]float32{{1440, 900}, {960, 640}, {640, 420}, {400, 400}} {
		tt := openShell(t, newShell(t), size[0], size[1])
		tt.SetTitleBar(macBar)
		for _, tag := range []string{"en", "zh-Hans"} {
			tt.SetLocale(tag)
			for _, dark := range []bool{false, true} {
				tt.SetDark(dark)
				tt.Advance(time.Second)
				row := destinations(t, tt, tag)
				first, last := row[0].Bounds, row[4].Bounds
				if first.X < 0 || last.X+last.W > size[0] {
					t.Fatalf("%v %s: the words leave the window: %v to %v", size, tag, first, last)
				}
				if d := (first.X+last.X+last.W)/2 - size[0]/2; d < -1 || d > 1 {
					t.Fatalf("%v %s: the words are %v off the middle", size, tag, d)
				}
				for _, n := range row {
					if n.Bounds.Y != first.Y {
						t.Fatalf("%v %s: the words are not one row", size, tag)
					}
				}
				if first.X < macBar.Left && first.Y < macBar.Bottom {
					t.Fatalf("%v %s: %v lies under the window's buttons", size, tag, first)
				}
			}
		}
	}
}

// TestNavigationClearsDrawnButtonsInNarrowWindow covers Windows and Linux,
// where app-drawn window buttons leave TitleBar().Bottom at 0.
func TestNavigationClearsDrawnButtonsInNarrowWindow(t *testing.T) {
	layout := mygo.WindowButtons{End: []string{"minimize", "maximize", "close"}}
	wantTop := titlebar.Bottom(layout, titlebar.Edge)
	for _, size := range [][2]float32{{500, 400}, {404, 591}} {
		sh := newShell(t)
		sh.SetWindow(nil, layout)
		tt := openShell(t, sh, size[0], size[1])
		tt.SetTitleBar(ui.TitleBar{})
		tt.Advance(time.Second)
		for _, n := range destinations(t, tt, "en") {
			if n.Bounds.Y < wantTop {
				t.Fatalf("%v: %q at y=%v overlaps drawn window buttons ending at %v", size, n.Name, n.Bounds.Y, wantTop)
			}
		}
	}
}

func TestAppShellNativeWindowButtons(t *testing.T) {
	for goos, native := range map[string]bool{"darwin": true, "windows": false, "linux": false} {
		if got := titlebar.Native(goos); got != native {
			t.Errorf("on %s the system draws the window's buttons: %v, want %v", goos, got, native)
		}
	}
}

// drawnButtons are the window buttons the shell drew, from the left.
func drawnButtons(tt *ui.Tester) []ui.AccessInfo {
	var out []ui.AccessInfo
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleButton && strings.HasSuffix(n.Name, "window") {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b ui.AccessInfo) int { return int(a.Bounds.X - b.Bounds.X) })
	return out
}

// TestAppShellDrawsTheDesktopsButtons covers the buttons drawn in place of the
// system's: which there are, their order and their corner are the desktop's, and
// a desktop that asks for none gets none.
func TestAppShellDrawsTheDesktopsButtons(t *testing.T) {
	for _, tc := range []struct {
		layout mygo.WindowButtons
		names  []string
		left   bool
	}{
		{layout: mygo.WindowButtons{End: []string{"minimize", "maximize", "close"}},
			names: []string{english.MinimizeWindow(), english.MaximizeWindow(), english.CloseWindow()}},
		{layout: mygo.WindowButtons{Start: []string{"close", "minimize", "maximize"}}, left: true,
			names: []string{english.CloseWindow(), english.MinimizeWindow(), english.MaximizeWindow()}},
		{layout: mygo.WindowButtons{End: []string{"icon", "close"}}, names: []string{english.CloseWindow()}},
		{},
	} {
		sh := newShell(t)
		sh.SetWindow(nil, tc.layout)
		tt := openShell(t, sh, 1100, 720)
		got := drawnButtons(tt)
		if len(got) != len(tc.names) {
			t.Fatalf("%+v drew %d buttons, want %v", tc.layout, len(got), tc.names)
		}
		for i, n := range got {
			if n.Name != tc.names[i] {
				t.Fatalf("%+v: button %d is %q, want %q", tc.layout, i, n.Name, tc.names[i])
			}
			if n.Bounds.Y != got[0].Bounds.Y || i > 0 && n.Bounds.X < got[i-1].Bounds.X+got[i-1].Bounds.W {
				t.Fatalf("%+v: the buttons are not one row: %v", tc.layout, got)
			}
			if left := n.Bounds.X < 550; left != tc.left {
				t.Fatalf("%+v: %q is in the wrong corner: %v", tc.layout, n.Name, n.Bounds)
			}
			// They stay clear of the words, and take their own presses.
			click(t, tt, n.Name)
		}
	}
}

// TestWindowButtonsArriveAfterTheView covers the order of the main window: making
// it builds the view, and only then is there a window to name to the shell.
func TestWindowButtonsArriveAfterTheView(t *testing.T) {
	sh := newShell(t)
	tt := openShell(t, sh, 1100, 720)
	if got := len(drawnButtons(tt)); got != 0 {
		t.Fatalf("%d window buttons before there is a window", got)
	}
	sh.SetWindow(nil, mygo.WindowButtons{End: []string{"minimize", "maximize", "close"}})
	tt.Frame()
	if got := len(drawnButtons(tt)); got != 3 {
		t.Fatalf("%d window buttons once the window is named, want 3", got)
	}
}

// TestWindowButtonsStayOverATitle covers the page over the others, including
// when the window and its button layout arrive after the view first mounted.
func TestWindowButtonsStayOverATitle(t *testing.T) {
	sh := newShell(t)
	tt := openShell(t, sh, 1100, 720)
	sh.SetWindow(nil, mygo.WindowButtons{End: []string{"minimize", "maximize", "close"}})
	for _, screen := range []appshell.Screen{appshell.ScreenTitle, appshell.ScreenPages} {
		sh.Show(screen)
		tt.Advance(time.Second)
		if got := len(drawnButtons(tt)); got != 3 {
			t.Fatalf("screen %v has %d window buttons, want 3", screen, got)
		}
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
}

// TestTheTopDragsTheWindow covers the strip that moves the window.
func TestTheTopDragsTheWindow(t *testing.T) {
	sh := newShell(t)
	tt := openShell(t, sh, 1100, 720)
	tt.SetTitleBar(macBar)
	tt.Frame()
	if !tt.DragRegionAt(ui.Point{X: 200, Y: 10}) || tt.DragRegionAt(ui.Point{X: 200, Y: 400}) {
		t.Fatal("the window moves by something other than its top")
	}
	middle := destinations(t, tt, "en")[2].Bounds
	if tt.DragRegionAt(ui.Point{X: middle.X + middle.W/2, Y: middle.Y + middle.H/2}) {
		t.Fatal("a destination drags the window")
	}
}

func TestNavigationCoversOnlyThePages(t *testing.T) {
	sh := newShell(t)
	tt := openShell(t, sh, 1100, 720)
	sh.Show(appshell.ScreenTitle)
	tt.Advance(time.Second)
	wantNot(t, tt, english.Discover(), english.Following())
	// A destination leaves whatever covers the pages.
	sh.Navigate(appshell.Following)
	tt.Advance(time.Second)
	if sh.Screen() != appshell.ScreenPages {
		t.Fatal("a destination did not leave the title")
	}
	want(t, tt, english.Following())
}

// TestShellShowsItsPages wires pages as the window does.
func TestShellShowsItsPages(t *testing.T) {
	st := newStand(t)
	sh := appshell.New(st.images)
	src := &stub{home: homeOf(dune()), list: listOf(catalogCards()...)}
	open := func(source.Card) {}
	discover := home.New(home.Deps{Source: src, Shelf: st.shelf, Images: st.images, Room: sh.Room, Run: st.Run, Play: open, Detail: open})
	library := catalog.New(catalog.Deps{Source: src, Shelf: st.shelf, Images: st.images, Room: sh.Room, Run: st.Run, Detail: open})
	follows := following.New(following.Deps{Shelf: st.shelf, Images: st.images, Room: sh.Room, Play: open, Detail: open})
	finder := search.New(search.Deps{Source: src, Shelf: st.shelf, Images: st.images, Room: sh.Room, Run: st.Run, Detail: open})
	sh.SetOnSearch(finder.RequestFocus)
	sh.SetContent(&appshell.Content{Title: func() {}, Pages: func(p appshell.Page) {
		switch p {
		case appshell.Discover:
			discover.View()
		case appshell.Library:
			library.View()
		case appshell.Following:
			follows.View()
		case appshell.Search:
			finder.View()
		}
	}})
	tt := openShell(t, sh, 1440, 900)
	visit := func(p appshell.Page, text string) {
		t.Helper()
		if p != sh.Selected() {
			click(t, tt, p.Label(english))
		}
		st.settle()
		tt.Advance(time.Second)
		want(t, tt, text)
	}
	visit(appshell.Discover, dune().Overview)
	visit(appshell.Following, english.FollowingEmpty())
	visit(appshell.Library, "Interstellar")
	visit(appshell.Discover, dune().Overview)

	// The search shortcut does nothing over a title, and
	// elsewhere brings the line ready to type in.
	sh.Show(appshell.ScreenTitle)
	tt.Key(ui.Cmd, ui.KeyF)
	if sh.Selected() != appshell.Discover {
		t.Fatal("the shortcut left the title")
	}
	sh.Show(appshell.ScreenPages)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Type("inter")
	tt.Key(0, ui.KeyEnter)
	st.settle()
	tt.Advance(time.Second)
	if sh.Selected() != appshell.Search || len(src.asked()) == 0 || src.asked()[len(src.asked())-1].Keyword != "inter" {
		t.Fatalf("the shortcut did not put the caret in the search: on %v, asked %v", sh.Selected(), src.asked())
	}
	if gutter := design.PageGutter(1440); find(t, tt, "Interstellar").X < gutter-1 {
		t.Fatal("the results leave the page")
	}
}
