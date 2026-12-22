package tests

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/player"
	"luvia/apps/desktop/internal/source"
)

func TestPlayerDefaultsUnmutedAndDanmakuOnAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "player.json")
	src, _ := sampleTitle()
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	run := make(chan func(), 8)
	makePage := func() *player.Page {
		return player.New(player.Deps{
			Source: src, Library: store, Run: func(fn func()) { run <- fn },
			SettingsPath: path,
			OpenVideo:    func(string) (*ui.VideoPlayer, error) { return newGIFPlayer(t), nil },
		})
	}
	p1 := makePage()
	p1.Open(src.detail, src.episodes, 0)
	if !p1.Audible() || p1.Muted() {
		t.Fatal("fresh player must start unmuted")
	}
	if !p1.DanmakuOn() {
		t.Fatal("fresh player must start with danmaku enabled")
	}
	p1.SetVolume(0.45)
	p1.ToggleMute()
	p1.ToggleDanmaku()

	// Opening another episode must preserve volume, mute, and danmaku state.
	p1.Open(src.detail, src.episodes, 1)
	if !p1.Muted() || p1.Volume() < 0.44 || p1.Volume() > 0.46 {
		t.Fatalf("expected mute and volume preserved across Open, got muted=%v vol=%v", p1.Muted(), p1.Volume())
	}
	if p1.DanmakuOn() {
		t.Fatal("expected danmaku off preserved across Open")
	}

	// Render one frame so dirty prefs flush to player.json.
	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(ui.DarkTheme())
		c.SetTheme(&theme)
		p1.View(c)
	}, 1280, 900)
	tt.SetLocale("en")
	tt.Frame()

	// A brand new player reading the same file restores all persisted prefs.
	p2 := makePage()
	if !p2.Muted() || p2.Volume() < 0.44 || p2.Volume() > 0.46 {
		t.Fatalf("expected restored mute & volume, got muted=%v vol=%v", p2.Muted(), p2.Volume())
	}
	if p2.DanmakuOn() {
		t.Fatal("expected restored danmaku=false")
	}
	_ = source.Detail{}
}

func TestPlayerKeyboardShortcuts(t *testing.T) {
	src, _ := sampleTitle()
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	backCalls := 0
	fullCalls := []bool{}
	run := make(chan func(), 16)
	page := player.New(player.Deps{
		Source: src, Library: store, Run: func(fn func()) { run <- fn },
		OnBack:        func() { backCalls++ },
		SetFullScreen: func(on bool) { fullCalls = append(fullCalls, on) },
		OpenVideo:     func(string) (*ui.VideoPlayer, error) { return newGIFPlayer(t), nil },
	})
	page.Open(src.detail, src.episodes, 0)

	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(ui.DarkTheme())
		c.SetTheme(&theme)
		page.View(c)
	}, 1280, 900)
	tt.SetLocale("en")
	tt.Frame()

	// Space toggles play/pause.
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if page.Playing() {
		t.Fatal("Space should pause playback")
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !page.Playing() {
		t.Fatal("Space should resume playback")
	}

	// Up / Down adjusts volume by 5%.
	startVol := page.Volume()
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if page.Volume() <= startVol {
		t.Fatalf("Up should raise volume: %v -> %v", startVol, page.Volume())
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()

	// M toggles mute.
	tt.Key(0, ui.KeyM)
	tt.Frame()
	if !page.Muted() {
		t.Fatal("M should mute")
	}

	// D toggles danmaku.
	beforeDM := page.DanmakuOn()
	tt.Key(0, ui.KeyD)
	tt.Frame()
	if page.DanmakuOn() == beforeDM {
		t.Fatal("D should toggle danmaku")
	}

	// ] / [ steps playback rate.
	tt.Key(0, ui.KeyBracketRight)
	tt.Frame()
	if page.Rate() <= 1 {
		t.Fatalf("] should increase rate, got %v", page.Rate())
	}
	tt.Key(0, ui.KeyBracketLeft)
	tt.Frame()
	if page.Rate() != 1 {
		t.Fatalf("[ should restore rate to 1, got %v", page.Rate())
	}

	// PageDown / PageUp navigates episodes.
	tt.Key(0, ui.KeyPageDown)
	tt.Frame()
	if page.Episode() != 1 {
		t.Fatalf("PageDown should advance episode to 1, got %d", page.Episode())
	}
	tt.Key(0, ui.KeyPageUp)
	tt.Frame()
	if page.Episode() != 0 {
		t.Fatalf("PageUp should return episode to 0, got %d", page.Episode())
	}

	// F enters fullscreen; Esc exits fullscreen first, then Back on second Esc.
	tt.Key(0, ui.KeyF)
	tt.Frame()
	if len(fullCalls) == 0 || !fullCalls[len(fullCalls)-1] {
		t.Fatalf("F should enter fullscreen, calls=%v", fullCalls)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if fullCalls[len(fullCalls)-1] || backCalls != 0 {
		t.Fatalf("first Esc should exit fullscreen without leaving, full=%v back=%d", fullCalls, backCalls)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if backCalls != 1 {
		t.Fatalf("second Esc should call OnBack, got %d", backCalls)
	}
}
