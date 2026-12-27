package player

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"

	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/shelf"
	"luvia/apps/desktop/internal/source"
)

// reel is an engine in the test's hands: ten minutes long, showing a picture
// once it is loaded, and going where it is sent only when it is let.
type reel struct {
	mute
	mu     sync.Mutex
	loaded bool
	at     time.Duration
	seeks  []time.Duration
	// slow keeps the picture where it is when it is sent elsewhere.
	slow bool
}

func (r *reel) Frame(time.Time) (ui.VideoPicture, bool, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return video.PictureBGRA(make([]byte, 16), 8, 2, 2), true, r.loaded
}

func (r *reel) State() (ui.VideoState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.loaded {
		return ui.VideoReady, nil
	}
	return ui.VideoLoading, nil
}

func (r *reel) Size() (int, int)        { return 2, 2 }
func (r *reel) Interval() time.Duration { return 40 * time.Millisecond }
func (r *reel) Duration() time.Duration { return 10 * time.Minute }

func (r *reel) Position() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.at
}

func (r *reel) Seek(at time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seeks = append(r.seeks, at)
	if !r.slow {
		r.at = at
	}
}

func (r *reel) sent() []time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.seeks)
}

func (r *reel) set(change func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	change()
}

// shoot opens reels, loaded, and keeps them.
func shoot(open func(string) (*ui.VideoPlayer, error), reels *[]*reel) func(string) (*ui.VideoPlayer, error) {
	return func(url string) (*ui.VideoPlayer, error) {
		_, _ = open(url) // noted
		r := &reel{loaded: true}
		*reels = append(*reels, r)
		return ui.NewEngineVideoPlayer(r), nil
	}
}

// reeled is a player with one reel playing, its place read from the reel.
func reeled(t *testing.T) (*stage, *reel) {
	t.Helper()
	var reels []*reel
	st := set(t, newFilm(t, season(2)), func(d *Deps) { d.OpenVideo = shoot(d.OpenVideo, &reels) })
	st.page.playhead = nil
	st.page.Open(source.Detail{Ref: filmRef}, season(2), 0, "l1")
	st.show(1440, 900, true)
	st.settle()
	st.pass(300*time.Millisecond, false)
	if len(reels) != 1 {
		t.Fatalf("%d reels", len(reels))
	}
	return st, reels[0]
}

// TestAStreamBeginsWhereTheViewerLeft covers a title gone on with: the engine is
// sent there before it loads anything, once.
func TestAStreamBeginsWhereTheViewerLeft(t *testing.T) {
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	src := newFilm(t, season(1))
	if err := store.RecordProgress(library.Progress{Media: filmRef, Episode: src.list[0], Position: 5 * time.Minute, Duration: 10 * time.Minute}); err != nil {
		t.Fatal(err)
	}
	r := &reel{}
	st := set(t, src, func(d *Deps) {
		d.Shelf = shelf.New(store)
		d.OpenVideo = func(string) (*ui.VideoPlayer, error) { return ui.NewEngineVideoPlayer(r), nil }
	})
	st.page.playhead = nil
	st.page.Open(source.Detail{Ref: filmRef}, src.list, 0, "")
	st.show(1440, 900, true)
	st.settle()
	if sent := r.sent(); len(sent) != 1 || sent[0] != 5*time.Minute {
		t.Fatalf("before it loaded the engine was sent to %v", sent)
	}
	r.set(func() { r.loaded = true })
	st.pass(time.Second, false)
	if sent := r.sent(); len(sent) != 1 {
		t.Fatalf("it was sent again: %v", sent)
	}
	// One that begins at the start all the same is sent there again.
	r2 := &reel{slow: true}
	r2.loaded = true
	st.page.deps.OpenVideo = func(string) (*ui.VideoPlayer, error) { return ui.NewEngineVideoPlayer(r2), nil }
	st.page.Open(source.Detail{Ref: filmRef}, src.list, 0, "")
	st.settle()
	st.pass(time.Second, false)
	if sent := r2.sent(); len(sent) != 2 || sent[1] != 5*time.Minute {
		t.Fatalf("an engine that lost its place was sent to %v", sent)
	}
}

// TestStepsAddUpBeforeThePictureArrives covers a key pressed again and again.
func TestStepsAddUpBeforeThePictureArrives(t *testing.T) {
	st, r := reeled(t)
	r.set(func() { r.slow = true })
	for range 4 {
		st.page.SeekBy(seekStep)
		st.pass(40*time.Millisecond, false)
	}
	if sent := r.sent(); !slices.Equal(sent, []time.Duration{seekStep, 2 * seekStep, 3 * seekStep, 4 * seekStep}) {
		t.Fatalf("the picture was sent to %v", sent)
	}
	if at := ui.Untrack(st.page.position); at != 4*seekStep {
		t.Fatalf("the track stands at %v on the way", at)
	}
	if at := ui.Untrack(func() time.Duration { return st.page.layerPosition(st.tt.Now()) }); at != 4*seekStep {
		t.Fatalf("the comments stand at %v on the way", at)
	}
	r.set(func() { r.at = 4*seekStep + 100*time.Millisecond })
	st.pass(400*time.Millisecond, false)
	if st.page.aim.Peek() != noAim {
		t.Fatal("the picture is there and still waited for")
	}
	if at := ui.Untrack(st.page.position); at != 4*seekStep+100*time.Millisecond {
		t.Fatalf("the track stands at %v once there", at)
	}
}

// TestTheHandIsFollowedOnePlaceAtATime covers a drag over a picture slow to
// come: nothing is asked for while the last place is loading, but for a hand
// that waits long, and letting go lands on the place under it.
func TestTheHandIsFollowedOnePlaceAtATime(t *testing.T) {
	st, r := reeled(t)
	r.set(func() { r.slow = true })
	st.tt.MoveTo(ui.Point{X: 700, Y: 450})
	st.tt.Frame()
	track := st.find(english.ProgressLabel())
	y := track.Y + track.H/2
	x := func(share float32) float32 { return track.X + track.W*share }
	st.tt.MoveTo(ui.Point{X: x(0.2), Y: y})
	st.tt.Press(ui.Point{X: x(0.2), Y: y}, 0)
	for i := range 12 {
		st.tt.MoveTo(ui.Point{X: x(0.2 + 0.05*float32(i+1)), Y: y})
		st.pass(40*time.Millisecond, false)
	}
	if n := len(r.sent()); n < 1 || n > 2 {
		t.Fatalf("over half a second the picture was sent %d times: %v", n, r.sent())
	}
	st.pass(aimPatience+100*time.Millisecond, false)
	sent := r.sent()
	if last := sent[len(sent)-1]; (last - 8*time.Minute).Abs() > 2*time.Second {
		t.Fatalf("a hand at rest is at 8:00, and the picture was sent to %v", last)
	}
	st.tt.Release(ui.Point{X: x(0.8), Y: y})
	st.tt.Frame()
	if again := r.sent(); len(again) != len(sent) {
		t.Fatalf("letting go asked again for the place on its way: %v", again)
	}
	st.pass(time.Second, false)
	if at := ui.Untrack(st.page.position); (at - 8*time.Minute).Abs() > 2*time.Second {
		t.Fatalf("the track stands at %v", at)
	}
}

// TestAnswersAreRemembered covers asking ahead: one request for everyone who
// wants the same address, a fresh one once it is old or did not play.
func TestAnswersAreRemembered(t *testing.T) {
	now := time.Unix(0, 0)
	src := newFilm(t, season(2))
	gate := make(chan struct{})
	src.resolve = func(_ source.Episode, line string) (source.Playback, error) {
		<-gate
		return src.on(line), nil
	}
	a := newAnswers(func() time.Time { return now })
	e := src.list[0]
	var wait sync.WaitGroup
	for range 3 {
		wait.Go(func() {
			if got, err := a.resolve(t.Context(), src, e, ""); err != nil || got.Line.ID != "l1" {
				t.Errorf("answered %+v, %v", got, err)
			}
		})
	}
	gave, stop := context.WithCancel(t.Context())
	stop()
	time.Sleep(20 * time.Millisecond)
	if _, err := a.resolve(gave, src, e, ""); err == nil {
		t.Error("one who gave up was answered")
	}
	close(gate)
	wait.Wait()
	asked := func(want int, why string) {
		t.Helper()
		if got := src.resolved(); len(got) != want {
			t.Fatalf("%s: the source was asked %v", why, got)
		}
	}
	get := func(line string) { _, _ = a.resolve(t.Context(), src, e, line) }
	asked(1, "together")
	get("l1")
	asked(1, "by the name of the line it chose")
	get("l2")
	asked(2, "another line")
	now = now.Add(answerLife + time.Second)
	get("")
	asked(3, "when old")
	a.forget(e)
	get("")
	asked(4, "when it did not play")
}

// TestTransientZeroPositionIsIgnored guards against a media engine briefly
// reporting 0 after non-seek calls (such as SetRate/Pause on Windows).
func TestTransientZeroPositionIsIgnored(t *testing.T) {
	p := New(Deps{})
	p.drew = true
	p.lastPos = 73 * time.Second
	nowPos := time.Duration(0)
	p.playhead = func() time.Duration { return nowPos }
	if got := ui.Untrack(p.position); got != 73*time.Second {
		t.Fatalf("transient zero gave %v, want 1m13s", got)
	}
	p.lastPos = 0
	if got := ui.Untrack(p.position); got != 0 {
		t.Fatalf("explicit reset to zero gave %v, want 0", got)
	}
	p.lastPos = 73 * time.Second
	nowPos = 75 * time.Second
	if got := ui.Untrack(p.position); got != 75*time.Second {
		t.Fatalf("advancing playhead gave %v, want 1m15s", got)
	}
}

// TestASilentLineIsHedged covers a source's own line that neither answers nor
// fails: the picture comes from another before the check gives up on it.
func TestASilentLineIsHedged(t *testing.T) {
	src := newFilm(t, season(1))
	f := asking(src)
	stopped := make(chan struct{})
	f.offers = func(ctx context.Context, target probeTarget) bool {
		if strings.HasSuffix(target.url, "/l1.mp4") {
			<-ctx.Done()
			close(stopped)
			return false
		}
		return true
	}
	began := time.Now()
	got, _, err := f.address(t.Context(), src.list[0], "", nil, source.Playback{})
	if err != nil || got.Line.ID != "l2" {
		t.Fatalf("plays %+v, %v", got.Line, err)
	}
	if took := time.Since(began); took < hedgeAfter || took > mediaProbeTimeout {
		t.Fatalf("it took %v", took)
	}
	<-stopped
	// The viewer's own choice is waited for.
	f.offers = func(context.Context, probeTarget) bool { time.Sleep(hedgeAfter + 200*time.Millisecond); return true }
	if got, _, _ = f.address(t.Context(), src.list[0], "l1", nil, source.Playback{}); got.Line.ID != "l1" {
		t.Fatalf("a chosen line gave way to %q", got.Line.ID)
	}
	// So is a slow one no other is better than.
	src.lines = src.lines[:1]
	if got, _, _ = f.address(t.Context(), src.list[0], "", nil, source.Playback{}); got.Line.ID != "l1" {
		t.Fatalf("the only line gave way to %q", got.Line.ID)
	}
}

// TestKeysOnTheTrackAreThePlayers covers the focus a click leaves on the track:
// the keys go on meaning what they mean anywhere in the player.
func TestKeysOnTheTrackAreThePlayers(t *testing.T) {
	st, r := reeled(t)
	track := st.find(english.ProgressLabel())
	st.tt.Press(ui.Point{X: track.X + track.W/2, Y: track.Y + track.H/2}, 0)
	st.tt.Release(ui.Point{X: track.X + track.W/2, Y: track.Y + track.H/2})
	st.pass(300*time.Millisecond, false)
	before, sent := st.page.volume.Peek(), len(r.sent())
	st.tt.Key(0, ui.KeyDown)
	st.tt.Frame()
	if got := st.page.volume.Peek(); got >= before {
		t.Fatalf("the volume stays at %v", got)
	}
	st.tt.Key(0, ui.KeyHome)
	st.tt.Frame()
	if all := r.sent(); len(all) != sent+1 || all[sent] != 0 {
		t.Fatalf("the picture was sent to %v", all)
	}
	st.tt.Key(0, ui.KeyPageDown)
	st.settle()
	if got := st.page.index.Peek(); got != 1 {
		t.Fatalf("episode %d plays, want the next", got)
	}
}

// TestAheadSparesTheWait covers the title's page asking before the viewer does:
// opening the episode asks neither the source nor the host again.
func TestAheadSparesTheWait(t *testing.T) {
	src := newFilm(t, season(1))
	st := set(t, src, func(d *Deps) { d.Cache = openCache(t, http.DefaultClient) })
	got, err := st.page.Ahead(t.Context(), src, src.list[0], "")
	if err != nil || got.Line.ID != "l1" {
		t.Fatalf("answered %+v, %v", got, err)
	}
	st.page.Open(source.Detail{Ref: filmRef}, src.list, 0, "l1")
	st.settle()
	if asked := src.resolved(); len(asked) != 1 || len(st.opened) != 1 {
		t.Fatalf("the source was asked %v, opened %v", asked, st.opened)
	}
}

// over is an engine that fails when it is begun past its end, as AVFoundation
// does.
type over struct{ reel }

func (o *over) State() (ui.VideoState, error) {
	if o.Position() >= o.Duration() {
		return ui.VideoFailed, errors.New("played to its end without a picture")
	}
	return o.reel.State()
}

// TestPlayerStartsOverPastTheEnd covers a place kept on a longer cut of the
// episode than the one that answers now: it plays, from its beginning, on the
// line it was asked on.
func TestPlayerStartsOverPastTheEnd(t *testing.T) {
	store, err := library.Open(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	src := newFilm(t, season(1))
	if err := store.RecordProgress(library.Progress{Media: filmRef, Episode: src.list[0], Position: 18 * time.Minute, Duration: 40 * time.Minute}); err != nil {
		t.Fatal(err)
	}
	var reels []*over
	st := set(t, src, func(d *Deps) {
		d.Shelf = shelf.New(store)
		d.OpenVideo = func(string) (*ui.VideoPlayer, error) {
			reels = append(reels, &over{reel{loaded: true}})
			return ui.NewEngineVideoPlayer(reels[len(reels)-1]), nil
		}
	})
	st.page.playhead = nil
	st.page.Open(source.Detail{Ref: filmRef}, src.list, 0, "")
	st.show(1440, 900, true)
	st.settle()
	st.pass(time.Second, false)
	if len(reels) != 2 || len(reels[1].sent()) != 0 {
		t.Fatalf("opened %d streams, want the second from its beginning", len(reels))
	}
	if st.page.notice.Peek() != noticeNone || len(st.page.passed) != 0 {
		t.Fatalf("notice %v, passed over %v", st.page.notice.Peek(), st.page.passed)
	}
}
