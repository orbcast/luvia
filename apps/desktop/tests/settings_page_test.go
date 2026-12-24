package tests

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/preferences"
	"luvia/apps/desktop/internal/settings"
)

// fakePreferences records what the page writes, as the window would.
type fakePreferences struct {
	theme   mygo.ThemeSource
	locale  string
	sources []string
	source  string
	names   []string
	secrets map[string]string
	env     map[string]bool
}

func (p *fakePreferences) deps() settings.Deps {
	return settings.Deps{
		Theme:       func() mygo.ThemeSource { return p.theme },
		SetTheme:    func(source mygo.ThemeSource) { p.theme = source },
		Locale:      func() string { return p.locale },
		SetLocale:   func(tag string) { p.locale = tag },
		Sources:     func() []string { return p.sources },
		Source:      func() string { return p.source },
		SetSource:   func(id string) { p.source = id },
		SecretNames: func() []string { return p.names },
		Secrets:     func() map[string]string { return p.secrets },
		SetSecrets:  func(values map[string]string) { p.secrets = values },
		HasEnv:      func(name string) bool { return p.env[name] },
	}
}

func newPreferences() *fakePreferences {
	return &fakePreferences{theme: preferences.DefaultTheme(), locale: "en"}
}

// settingsPage opens the page over deps.
func settingsPage(t *testing.T, deps settings.Deps, width, height int) (*settings.Page, *ui.Tester) {
	t.Helper()
	st := newStand(t)
	deps.Room = st.Room
	page := settings.New(deps)
	return page, st.open(page.View, width, height)
}

func TestSettingsShowsThePreferences(t *testing.T) {
	prefs := newPreferences()
	page, tt := settingsPage(t, prefs.deps(), 900, 600)
	want(t, tt, english.Settings(), english.AppearanceAndLanguage(), english.Appearance(), english.Dark(), english.Language(), "English")
	wantNot(t, tt, english.DataSource(), english.AccessKeys())
	// The menu changes a preference behind the page's back.
	prefs.theme = mygo.ThemeLight
	page.Refresh()
	tt.Frame()
	want(t, tt, english.Light())
	wantNot(t, tt, english.Dark())
}

func TestSettingsSavesTheTheme(t *testing.T) {
	prefs := newPreferences()
	_, tt := settingsPage(t, prefs.deps(), 900, 600)
	for _, tc := range []struct {
		name string
		want mygo.ThemeSource
	}{{english.FollowSystem(), mygo.ThemeSystem}, {english.Light(), mygo.ThemeLight}, {english.Dark(), mygo.ThemeDark}} {
		pick(t, tt, english.Appearance(), tc.name)
		if prefs.theme != tc.want {
			t.Fatalf("%q saved %q", tc.name, prefs.theme)
		}
	}
}

func TestSettingsSavesTheLanguage(t *testing.T) {
	prefs := newPreferences()
	_, tt := settingsPage(t, prefs.deps(), 900, 600)
	// Each language is called by its own name, for who reads no other.
	pick(t, tt, english.Language(), "简体中文")
	if prefs.locale != "zh-Hans" {
		t.Fatalf("saved %q", prefs.locale)
	}
	tt.SetLocale("zh-Hans")
	tt.Frame()
	want(t, tt, "设置", "外观", "语言", "简体中文")
	pick(t, tt, "语言", "English")
	if prefs.locale != "en" {
		t.Fatalf("saved %q", prefs.locale)
	}
}

func TestSettingsShowsTheSystemsLanguageWhenFollowingIt(t *testing.T) {
	prefs := newPreferences()
	prefs.locale = ""
	_, tt := settingsPage(t, prefs.deps(), 900, 600)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	want(t, tt, "简体中文")
}

func TestSettingsOffersAChoiceOfSources(t *testing.T) {
	prefs := newPreferences()
	prefs.sources, prefs.source = []string{"kanju"}, "kanju"
	_, tt := settingsPage(t, prefs.deps(), 900, 600)
	wantNot(t, tt, english.DataSource()) // one source is no choice

	prefs.sources = []string{"kanju", "hongguo"}
	_, tt = settingsPage(t, prefs.deps(), 900, 600)
	want(t, tt, english.DataSource())
	wantNot(t, tt, english.DataSourceAndKeys())
	pick(t, tt, english.DataSource(), "hongguo")
	if prefs.source != "hongguo" {
		t.Fatalf("saved %q", prefs.source)
	}
}

// TestSettingsKeepsAnAccessKey covers the machine that never sees a shell
// profile: a rule names its secret, so the page has a field for it.
func TestSettingsKeepsAnAccessKey(t *testing.T) {
	prefs := newPreferences()
	prefs.names = []string{"KANJU_SECRET"}
	_, tt := settingsPage(t, prefs.deps(), 900, 800)
	want(t, tt, english.DataSourceAndKeys(), english.AccessKeys(), english.AccessKeyHint(), "KANJU_SECRET")
	focusKey(t, tt, "KANJU_SECRET")
	tt.Type(" s3cr3t ")
	if prefs.secrets != nil {
		t.Fatal("a key was saved while it was typed")
	}
	tt.Key(0, ui.KeyTab)
	if got := prefs.secrets["KANJU_SECRET"]; got != "s3cr3t" {
		t.Fatalf("leaving the field saved %q", got)
	}
	for _, text := range tt.Texts() {
		if text == "s3cr3t" {
			t.Fatal("the key is readable on the page")
		}
	}
	// An emptied field forgets the key.
	focusKey(t, tt, "KANJU_SECRET")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyEnter)
	if len(prefs.secrets) != 0 {
		t.Fatalf("the emptied field left %d keys", len(prefs.secrets))
	}
}

// TestSettingsAsksOnlyForKeysItLacks covers a key the environment has, as a
// release's own: it is not asked for, unless the viewer has put one over it.
func TestSettingsAsksOnlyForKeysItLacks(t *testing.T) {
	prefs := newPreferences()
	prefs.names, prefs.env = []string{"KANJU_SECRET"}, map[string]bool{"KANJU_SECRET": true}
	_, tt := settingsPage(t, prefs.deps(), 900, 800)
	wantNot(t, tt, "KANJU_SECRET", english.AccessKeys())
	prefs.secrets = map[string]string{"KANJU_SECRET": "override"}
	_, tt = settingsPage(t, prefs.deps(), 900, 800)
	want(t, tt, "KANJU_SECRET", english.AccessKeys())
}

func TestSettingsLaysOutOneColumn(t *testing.T) {
	prefs := newPreferences()
	prefs.names = []string{"KANJU_SECRET"}
	for _, width := range []int{400, 900, 1440} {
		_, tt := settingsPage(t, prefs.deps(), width, 900)
		title, field := find(t, tt, english.Settings()), ui.Rect{}
		if n, ok := tt.AccessByRole(ui.RoleTextField, "KANJU_SECRET"); ok {
			field = n.Bounds
		}
		language, ok := tt.AccessByRole(ui.RolePopUpButton, english.Language())
		if !ok {
			t.Fatalf("no language menu in %v", tt.Texts())
		}
		column := min(640, float32(width)-2*design.PageGutter(float32(width)))
		left, right := (float32(width)-column)/2, (float32(width)+column)/2
		if !near(title.Y, design.PageTop) || !near(title.X, left) {
			t.Fatalf("at %d the title is at %v, want %v, %v", width, title, left, design.PageTop)
		}
		// The menu's own padding hangs over the edge, so its arrow ends on it.
		if !near(field.X+field.W, right) || !near(field.H, 40) || !near(language.Bounds.X+language.Bounds.W, right+14) {
			t.Fatalf("at %d the values do not end on %v: the field %v, the menu %v", width, right, field, language.Bounds)
		}
	}
}

// near forgives what adding fractions of a pixel leaves behind.
func near(a, b float32) bool { return a-b < 0.01 && b-a < 0.01 }

// focusKey puts the caret in a key's field, which its row names as well.
func focusKey(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	n, ok := tt.AccessByRole(ui.RoleTextField, name)
	if !ok {
		t.Fatalf("no field %q in %v", name, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: n.Bounds.X + n.Bounds.W/2, Y: n.Bounds.Y + n.Bounds.H/2})
	tt.Frame()
}

func TestSettingsReachesItsLastRow(t *testing.T) {
	prefs := newPreferences()
	prefs.names = []string{"KEY_ONE", "KEY_TWO", "KEY_THREE", "KEY_FOUR", "KEY_FIVE", "KEY_SIX"}
	const height = 480
	_, tt := settingsPage(t, prefs.deps(), 900, height)
	if r := find(t, tt, "KEY_SIX"); r.Y < height {
		t.Fatalf("the last field is at %v already: the page has to be longer than the window here", r)
	}
	tt.Scroll(ui.Point{X: 450, Y: 300}, 0, 5000)
	tt.Advance(time.Second)
	if r := find(t, tt, "KEY_SIX"); r.Y < 0 || r.Y+r.H > height {
		t.Fatalf("the last field stays out of reach at %v", r)
	}
}
