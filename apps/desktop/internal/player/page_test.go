package player

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/source"
)

func TestPlayerShowsWhatPlaysAndItsControls(t *testing.T) {
	st := play(t, newFilm(t, season(10)), nil)
	st.want("Edgerunners", "Episode 1", english.VolumeLabel(), english.MuteLabel(), english.DanmakuLabel(), english.ExpandPanel(),
		english.Rewind10(), english.Forward10(), english.PreviousEpisode(), english.NextEpisode(), english.PlaybackSpeed(),
		english.FullscreenLabel(), english.ProgressLabel())
	// The pane of episodes is away until it is asked for.
	st.wantNot(english.PanelView())
	st.click(english.ExpandPanel())
	st.tt.Advance(time.Second)
	st.want(english.PanelView())
	st.click(english.CollapsePanel())
	st.tt.Advance(time.Second)
	st.wantNot(english.PanelView())
	if st.backs != 0 {
		t.Fatal("closing the pane left the player")
	}
}

func TestPlayerChangesEpisodes(t *testing.T) {
	src := newFilm(t, season(3))
	st := play(t, src, nil)
	at := func(want int) {
		t.Helper()
		st.settle()
		if got := st.page.index.Peek(); got != want {
			t.Fatalf("on episode %d, want %d", got, want)
		}
		st.want("Episode " + string(rune('1'+want)))
	}
	st.click(english.NextEpisode())
	at(1)
	st.click(english.NextEpisode())
	st.click(english.NextEpisode())
	at(2)
	st.click(english.PreviousEpisode())
	at(1)
	st.page.SelectEpisode(-1)
	st.page.SelectEpisode(99)
	at(1)
}

// TestPlayersWayOut covers the button a viewer looks for in the corner: it is
// there from the first frame, before any picture, on one line with the tools.
func TestPlayersWayOut(t *testing.T) {
	src := newFilm(t, season(2))
	st := set(t, src, nil)
	st.page.Open(source.Detail{Ref: filmRef, Title: "Edgerunners"}, src.list, 0, "")
	st.show(1280, 900, true)
	back, tools := st.find(english.ClosePlayer()), st.find(english.MuteLabel())
	if back.X != edgeX || back.Y != edgeY {
		t.Fatalf("the way out is at %v, want the corner", back)
	}
	if back.H != barLine || middle(back).Y != middle(tools).Y {
		t.Fatalf("the way out at %v and the tools at %v are not one line", back, tools)
	}
	st.click(english.ClosePlayer())
	if st.backs != 1 || st.page.live {
		t.Fatalf("left %d times, still open: %v", st.backs, st.page.live)
	}
}

func TestPlayersSound(t *testing.T) {
	st := play(t, newFilm(t, season(1)), nil)
	p := st.page
	heard := func(want float64) {
		t.Helper()
		if got := ui.Untrack(p.heard); got < want-0.02 || got > want+0.02 {
			t.Fatalf("heard at %v, want %v", got, want)
		}
	}
	heard(defaultVolume)
	st.click(english.MuteLabel())
	heard(0)
	st.click(english.UnmuteLabel())
	heard(defaultVolume)
	// The track is the level, pressed or dragged.
	track := st.find(english.VolumeLabel())
	spot := func(share float32) ui.Point { return ui.Point{X: track.X + track.W*share, Y: track.Y + track.H/2} }
	st.tt.Drag(spot(0.5), spot(0.99))
	heard(1)
	st.tt.Drag(spot(0.98), spot(0.5))
	heard(0.5)
	// Silence at the bottom, and the level before it on unmuting.
	st.tt.Drag(spot(0.5), spot(0))
	heard(0)
	p.SetVolume(0.4)
	p.SetVolume(0)
	p.ToggleMute()
	heard(0.4)
}

func TestPlayersTrackSeeks(t *testing.T) {
	st := play(t, newFilm(t, season(1)), nil)
	track := st.find(english.ProgressLabel())
	spot := func(share float32) ui.Point { return ui.Point{X: track.X + track.W*share, Y: track.Y + track.H/2} }
	st.tt.MoveTo(spot(0.2))
	st.tt.Press(spot(0.2), 0)
	st.tt.Frame()
	if !st.page.scrubbing.Peek() {
		t.Fatal("a held track does not scrub")
	}
	st.tt.MoveTo(spot(0.75))
	st.tt.Frame()
	if got := st.page.scrub.Peek(); got < 0.73 || got > 0.77 {
		t.Fatalf("the hand is at %v, want 0.75", got)
	}
	st.tt.Release(spot(0.75))
	st.tt.Frame()
	if st.page.scrubbing.Peek() {
		t.Fatal("letting go did not end the scrub")
	}
	st.page.SeekFraction(-1)
	st.page.SeekFraction(2)
	st.page.SeekBy(-time.Hour)
}

func TestPlayersKeys(t *testing.T) {
	st := play(t, newFilm(t, season(3)), nil)
	p := st.page
	press := func(k ui.Key) { st.tt.Key(0, k); st.tt.Frame() }
	press(ui.KeySpace)
	if p.playing.Peek() {
		t.Fatal("space did not pause")
	}
	press(ui.KeySpace)
	if !p.playing.Peek() {
		t.Fatal("space did not play")
	}
	press(ui.KeyUp)
	if p.volume.Peek() <= defaultVolume {
		t.Fatal("up did not raise the level")
	}
	press(ui.KeyDown)
	press(ui.KeyM)
	if !p.muted.Peek() {
		t.Fatal("M did not mute")
	}
	press(ui.KeyD)
	if p.danmaku.Peek() {
		t.Fatal("D did not hide the comments")
	}
	press(ui.KeyBracketRight)
	if p.rate.Peek() != 1.25 {
		t.Fatalf("] set the speed to %v", p.rate.Peek())
	}
	press(ui.KeyBracketLeft)
	press(ui.KeyBracketLeft)
	if p.rate.Peek() != 0.75 {
		t.Fatalf("[ set the speed to %v", p.rate.Peek())
	}
	press(ui.KeyPageDown)
	if p.index.Peek() != 1 {
		t.Fatal("page down did not go to the next episode")
	}
	press(ui.KeyPageUp)
	if p.index.Peek() != 0 {
		t.Fatal("page up did not go back an episode")
	}
	// Escape closes what is open, then leaves full screen, then the player.
	press(ui.KeyF)
	p.settingsOpen.Set(true)
	press(ui.KeyEscape)
	if p.settingsOpen.Peek() || !p.cinema.Peek() {
		t.Fatal("the first escape did not only close the settings")
	}
	press(ui.KeyEscape)
	if len(st.full) != 2 || !st.full[0] || st.full[1] || st.backs != 0 {
		t.Fatalf("full screen went %v, left %d times", st.full, st.backs)
	}
	press(ui.KeyEscape)
	if st.backs != 1 {
		t.Fatal("the last escape did not leave")
	}
}

func TestPlayerFollowsTheWindowsFullScreen(t *testing.T) {
	st := play(t, newFilm(t, season(1)), nil)
	st.page.SyncFullScreen(true)
	st.tt.Frame()
	st.want(english.ExitFullscreenLabel())
	if len(st.full) != 0 {
		t.Fatal("following the window asked it again")
	}
	st.click(english.ClosePlayer())
	if len(st.full) != 1 || st.full[0] {
		t.Fatalf("leaving kept the window full: %v", st.full)
	}
}

func TestPlayerGoesThroughTheSpeeds(t *testing.T) {
	st := play(t, newFilm(t, season(1)), nil)
	for _, want := range append(rates[1:], 1) {
		st.click(english.PlaybackSpeed())
		if got := st.page.rate.Peek(); got != want {
			t.Fatalf("the speed is %v, want %v", got, want)
		}
	}
	st.page.StepRate(-99)
	st.page.StepRate(-1)
	if got := st.page.rate.Peek(); got != 0.5 {
		t.Fatalf("the slowest is %v", got)
	}
}

func TestPlayerKeepsTheViewersChoices(t *testing.T) {
	path := filepath.Join(t.TempDir(), "player.json")
	prefs := OpenPrefs(path)
	src := newFilm(t, season(2))
	st := play(t, src, func(d *Deps) { d.Prefs = prefs })
	st.page.SetVolume(0.45)
	st.page.ToggleMute()
	st.page.ToggleDanmaku()
	set := st.page.settings.Peek()
	set.Area = areaBottom
	st.page.SetDanmakuSettings(set)
	same := func(p *Page, when string) {
		t.Helper()
		if p.volume.Peek() != 0.45 || !p.muted.Peek() || p.danmaku.Peek() || p.settings.Peek().Area != areaBottom {
			t.Fatalf("%s: level %v, muted %v, comments %v in %v", when, p.volume.Peek(), p.muted.Peek(), p.danmaku.Peek(), p.settings.Peek().Area)
		}
	}
	st.page.Open(source.Detail{Ref: filmRef}, src.list, 1, "")
	same(st.page, "another episode")
	prefs.Flush()
	same(New(Deps{Prefs: OpenPrefs(path)}), "another start")
}

func TestControlsLeaveAPlayingPicture(t *testing.T) {
	st := play(t, newFilm(t, season(2)), nil)
	p := st.page
	st.tt.MoveTo(ui.Point{X: 700, Y: 400})
	st.pass(idleTime-200*time.Millisecond, true)
	if !p.bars.shown.Peek() {
		t.Fatal("the controls left early")
	}
	st.pass(400*time.Millisecond, true)
	if p.bars.shown.Peek() {
		t.Fatal("the controls stayed over a playing picture")
	}
	st.pass(3*time.Second, true)
	if p.bars.shown.Peek() {
		t.Fatal("the controls came back by themselves")
	}
	// The pointer brings them back for another whole moment.
	st.tt.MoveTo(ui.Point{X: 720, Y: 420})
	st.tt.Frame()
	st.pass(idleTime-200*time.Millisecond, true)
	if !p.bars.shown.Peek() {
		t.Fatal("the pointer did not bring the controls back for their time")
	}
	// Nothing hides them while the picture stands or a pane is open.
	for name, hold := range map[string]func(){
		"paused": p.TogglePlay, "settings": func() { p.settingsOpen.Set(!p.settingsOpen.Peek()) }, "episodes": p.TogglePanel,
	} {
		hold()
		st.pass(3*idleTime, name != "paused")
		if !p.bars.shown.Peek() {
			t.Fatalf("%s: the controls left", name)
		}
		hold()
	}
	st.pass(idleTime+200*time.Millisecond, true)
	if p.bars.shown.Peek() {
		t.Fatal("the controls did not leave after the panes closed")
	}
	// A key wakes them too.
	st.tt.Key(0, ui.KeyUp)
	if !p.bars.shown.Peek() {
		t.Fatal("a key did not bring the controls back")
	}
}

func TestPlayerSaysTheCommentsWentOnOrOff(t *testing.T) {
	st := play(t, newFilm(t, season(1)), nil)
	st.tt.Key(0, ui.KeyD)
	st.tt.Frame()
	if st.page.toast.Peek() != english.DanmakuTurnedOff() {
		t.Fatalf("said %q", st.page.toast.Peek())
	}
	st.pass(time.Second, true)
	st.tt.Key(0, ui.KeyD)
	// The second word has its own whole time.
	st.pass(time.Second, true)
	if st.page.toast.Peek() != english.DanmakuTurnedOn() {
		t.Fatalf("said %q", st.page.toast.Peek())
	}
	st.pass(time.Second, true)
	if st.page.toast.Peek() != "" {
		t.Fatal("the word stayed")
	}
}

func TestLengthLabelMarksAnUnknownLength(t *testing.T) {
	for total, want := range map[time.Duration]string{0: "--:--", -time.Second: "--:--", 7 * time.Second: "00:07",
		48*time.Minute + time.Second: "48:01", time.Hour + 2*time.Minute + 3*time.Second: "1:02:03"} {
		if got := LengthLabel(total); got != want {
			t.Errorf("LengthLabel(%v) = %q, want %q", total, got, want)
		}
	}
}
