package player

import (
	"math"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"luvia/apps/desktop/internal/source"
)

func TestNormalizeBufferSpans(t *testing.T) {
	nan := float32(math.NaN())
	inf := float32(math.Inf(1))
	got := normalizeBufferSpans([]bufferSpan{
		{start: 0.5, end: 0.8},
		{start: -0.2, end: 0.25},
		{start: 0.2, end: 0.35},
		{start: 0.35, end: 0.35},
		{start: 0.9, end: 0.7},
		{start: nan, end: 0.5},
		{start: 0.1, end: inf},
		{start: 0.79, end: 1.4},
	})
	want := []bufferSpan{{start: 0, end: 0.35}, {start: 0.5, end: 1}}
	if !slices.Equal(got, want) {
		t.Fatalf("normalizeBufferSpans = %v, want %v", got, want)
	}
	if normalizeBufferSpans(nil) != nil {
		t.Fatal("nil input should return nil")
	}
	times := spansFromTimes([][2]time.Duration{
		{0, 30 * time.Second},
		{25 * time.Second, 60 * time.Second},
		{90 * time.Second, 150 * time.Second},
	}, 120*time.Second)
	wantTimes := []bufferSpan{{start: 0, end: 0.5}, {start: 0.75, end: 1}}
	if !slices.Equal(times, wantTimes) {
		t.Fatalf("spansFromTimes = %v, want %v", times, wantTimes)
	}
	if spansFromTimes([][2]time.Duration{{0, time.Second}}, 0) != nil {
		t.Fatal("zero duration should return nil")
	}
}

func TestBufferSpanChangesSeekTrackPixels(t *testing.T) {
	st := play(t, newFilm(t, season(1)), nil)
	track := st.find(english.ProgressLabel())
	before := st.tt.Image()
	st.page.buffered.Set([]bufferSpan{{start: 0.2, end: 0.8}})
	st.tt.Frame()
	after := st.tt.Image()
	scale := before.Bounds().Dx() / 1440
	changed := 0
	x0, x1 := int(track.X+track.W*0.3)*scale, int(track.X+track.W*0.7)*scale
	y0, y1 := int(track.Y)*scale, int(track.Y+track.H)*scale
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			r1, g1, b1, _ := before.At(x, y).RGBA()
			r2, g2, b2, _ := after.At(x, y).RGBA()
			if r1 != r2 || g1 != g2 || b1 != b2 {
				changed++
			}
		}
	}
	if changed == 0 {
		t.Fatal("setting buffered spans did not change seek track pixels")
	}
}

func TestLongPressPointerBoostsWithoutPausing(t *testing.T) {
	st := play(t, newFilm(t, season(1)), nil)
	p := st.page
	spot := ui.Point{X: 300, Y: 300}

	// Quick click toggles pause instead of boosting.
	st.tt.Press(spot, 0)
	st.tt.Advance(50 * time.Millisecond)
	st.tt.Release(spot)
	st.tt.Frame()
	if p.boosting.Peek() || p.playing.Peek() {
		t.Fatalf("short click: boosting=%v playing=%v, want false/false", p.boosting.Peek(), p.playing.Peek())
	}

	// Resume, then hold past boostDelay.
	p.TogglePlay()
	st.tt.Frame()
	st.tt.Press(spot, 0)
	st.tt.Advance(boostDelay + 50*time.Millisecond)
	if !p.boosting.Peek() || p.effectiveRate() != 2 || p.rate.Peek() != 1 {
		t.Fatalf("hold: boosting=%v effective=%v saved=%v, want true/2/1", p.boosting.Peek(), p.effectiveRate(), p.rate.Peek())
	}
	st.want(english.FastForwarding("2x"))

	// Release ends boost, keeps playing, and restores original speed.
	st.tt.Release(spot)
	st.tt.Frame()
	if p.boosting.Peek() || !p.playing.Peek() || p.effectiveRate() != 1 {
		t.Fatalf("release: boosting=%v playing=%v effective=%v, want false/true/1", p.boosting.Peek(), p.playing.Peek(), p.effectiveRate())
	}
	st.wantNot(english.FastForwarding("2x"))

	// Holding at 2x boosts to 3x.
	p.setRate(2)
	st.tt.Press(spot, 0)
	st.tt.Advance(boostDelay + 50*time.Millisecond)
	if !p.boosting.Peek() || p.effectiveRate() != 3 {
		t.Fatalf("hold at 2x: boosting=%v effective=%v, want true/3", p.boosting.Peek(), p.effectiveRate())
	}
	st.tt.Release(spot)
	st.tt.Frame()
	if p.effectiveRate() != 2 {
		t.Fatalf("rate after release = %v, want 2", p.effectiveRate())
	}
}

func TestRightArrowHoldBoostsAndReleases(t *testing.T) {
	st := play(t, newFilm(t, season(1)), nil)
	p := st.page

	// A short tap seeks forward once, on release.
	start := ui.Untrack(p.position)
	st.tt.KeyPress(0, ui.KeyRight)
	if p.boosting.Peek() || ui.Untrack(p.position) != start {
		t.Fatalf("KeyRight press: boosting=%v position=%v, want false/%v", p.boosting.Peek(), ui.Untrack(p.position), start)
	}
	st.tt.KeyRelease(0, ui.KeyRight)
	st.tt.Frame()
	if p.boosting.Peek() || ui.Untrack(p.position) != start+seekStep {
		t.Fatalf("KeyRight tap: boosting=%v position=%v, want false/%v", p.boosting.Peek(), ui.Untrack(p.position), start+seekStep)
	}

	// Holding past the first repeat boosts without the initial seek.
	held := ui.Untrack(p.position)
	st.tt.KeyPress(0, ui.KeyRight)
	st.tt.KeyRepeat(0, ui.KeyRight)
	st.tt.Frame()
	if !p.boosting.Peek() || p.effectiveRate() != 2 {
		t.Fatalf("KeyRight repeat: boosting=%v effective=%v", p.boosting.Peek(), p.effectiveRate())
	}
	if got := ui.Untrack(p.position); got != held {
		t.Fatalf("KeyRight hold seeked: position=%v, want %v", got, held)
	}
	st.tt.KeyRelease(0, ui.KeyRight)
	st.tt.Frame()
	if p.boosting.Peek() || p.effectiveRate() != 1 {
		t.Fatalf("KeyRight release: boosting=%v effective=%v", p.boosting.Peek(), p.effectiveRate())
	}
	if got := ui.Untrack(p.position); got != held {
		t.Fatalf("KeyRight release seeked: position=%v, want %v", got, held)
	}

	// Safety watchdog releases boost even if KeyRelease never arrives.
	st.tt.KeyRepeat(0, ui.KeyRight)
	st.tt.Frame()
	if !p.boosting.Peek() {
		t.Fatal("expected boost on repeat")
	}
	st.tt.Advance(boostKeyIdle + 50*time.Millisecond)
	if p.boosting.Peek() {
		t.Fatal("watchdog did not stop boost after idle")
	}
}

func TestMiniWindowModeAndEscapeOrder(t *testing.T) {
	var miniCalls []bool
	st := play(t, newFilm(t, season(2)), func(d *Deps) {
		d.SetMini = func(on bool) { miniCalls = append(miniCalls, on) }
	})
	p := st.page
	st.want(english.MiniWindowEnter())

	// Open episode pane before entering mini mode; leaving mini restores it.
	p.TogglePanel()
	st.tt.Frame()
	if !p.panelOpen.Peek() {
		t.Fatal("episode pane should be open")
	}

	st.tt.Key(0, ui.KeyP)
	st.tt.Frame()
	if !p.mini.Peek() || p.panelOpen.Peek() || !slices.Equal(miniCalls, []bool{true}) {
		t.Fatalf("enter mini: mini=%v panel=%v calls=%v", p.mini.Peek(), p.panelOpen.Peek(), miniCalls)
	}
	st.want(english.MiniWindowExit())
	st.wantNot(english.PreviousEpisode())

	// Escape exits mini mode instead of closing the player.
	st.tt.Key(0, ui.KeyEscape)
	st.tt.Frame()
	if p.mini.Peek() || !p.panelOpen.Peek() || st.backs != 0 || !slices.Equal(miniCalls, []bool{true, false}) {
		t.Fatalf("exit mini: mini=%v panel=%v backs=%d calls=%v", p.mini.Peek(), p.panelOpen.Peek(), st.backs, miniCalls)
	}

	// Entering mini mode from fullscreen leaves fullscreen first.
	p.ToggleFullScreen()
	p.ToggleMini()
	st.tt.Frame()
	if p.cinema.Peek() || !p.mini.Peek() {
		t.Fatalf("mini from fullscreen: cinema=%v mini=%v", p.cinema.Peek(), p.mini.Peek())
	}
}

func TestSharpenShaderCompilesAndPersists(t *testing.T) {
	if _, err := shader.Compile(casSource); err != nil {
		t.Fatalf("CAS shader failed to compile: %v", err)
	}
	path := filepath.Join(t.TempDir(), "player.json")
	prefs := OpenPrefs(path)
	st := play(t, newFilm(t, season(1)), func(d *Deps) { d.Prefs = prefs })
	if st.page.sharpen.Peek() {
		t.Fatal("sharpen should default to false")
	}
	st.wantNot(english.SharpenLabel())
	st.click(english.VideoSettings())
	st.tt.Advance(time.Second)
	if !st.page.settingsOpen.Peek() {
		t.Fatal("the settings button did not open video settings")
	}
	st.click(english.SharpenLabel())
	st.tt.Frame()
	if !st.page.sharpen.Peek() {
		t.Fatal("clicking sharpen did not turn it on")
	}
	prefs.Flush()

	reloaded := New(Deps{Prefs: OpenPrefs(path)})
	if !reloaded.sharpen.Peek() {
		t.Fatal("sharpen preference did not persist across restart")
	}
	// Make sure opening another episode keeps sharpen preference.
	st.page.Open(source.Detail{Ref: filmRef}, season(2), 1, "")
	if !st.page.sharpen.Peek() {
		t.Fatal("sharpen changed when opening another episode")
	}
}

func TestVideoSettingsAndDanmakuPanesSwap(t *testing.T) {
	st := play(t, newFilm(t, season(1)), nil)
	p := st.page
	st.wantNot(english.SharpenLabel())
	st.click(english.DanmakuLabel())
	st.tt.Advance(time.Second)
	st.want(english.DanmakuOpacity())
	st.click(english.VideoSettings())
	st.tt.Advance(time.Second)
	if p.danmakuOpen.Peek() || !p.settingsOpen.Peek() {
		t.Fatalf("danmaku popover %v, video settings %v", p.danmakuOpen.Peek(), p.settingsOpen.Peek())
	}
	st.want(english.SharpenLabel())
	st.wantNot(english.DanmakuOpacity())
	st.tt.Key(0, ui.KeyEscape)
	st.tt.Frame()
	if p.settingsOpen.Peek() {
		t.Fatal("escape did not close video settings")
	}
	st.click(english.VideoSettings())
	st.tt.Advance(time.Second)
	st.click(english.ExpandPanel())
	st.tt.Advance(time.Second)
	if p.settingsOpen.Peek() || !p.panelOpen.Peek() {
		t.Fatalf("opening episodes left video settings %v, panel %v", p.settingsOpen.Peek(), p.panelOpen.Peek())
	}
	st.want(english.PanelView())
}

func TestPinButtonAndShortcutToggleAlwaysOnTop(t *testing.T) {
	var calls []bool
	st := play(t, newFilm(t, season(1)), func(d *Deps) {
		d.SetPinned = func(on bool) { calls = append(calls, on) }
	})
	p := st.page
	st.want(english.PinWindow())
	st.click(english.PinWindow())
	st.tt.Frame()
	if !p.pinned.Peek() || !slices.Equal(calls, []bool{true}) {
		t.Fatalf("pin click: pinned=%v calls=%v", p.pinned.Peek(), calls)
	}
	st.want(english.UnpinWindow())

	// Shortcut T unpins.
	st.tt.Key(0, ui.KeyT)
	st.tt.Frame()
	if p.pinned.Peek() || !slices.Equal(calls, []bool{true, false}) {
		t.Fatalf("key T unpin: pinned=%v calls=%v", p.pinned.Peek(), calls)
	}
	st.want(english.PinWindow())

	// Closing the player resets pinned state so the next window starts unpinned.
	p.TogglePinned()
	p.Close()
	if p.pinned.Peek() {
		t.Fatal("Close did not reset pinned state")
	}
}
