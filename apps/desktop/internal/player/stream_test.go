package player

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/shelf"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/videocache"
	"luvia/apps/desktop/internal/watchlog"
)

func TestPlayerPlaysTheLineAskedFor(t *testing.T) {
	src := newFilm(t, season(2))
	st := set(t, src, nil)
	st.page.Open(source.Detail{Ref: filmRef}, src.list, 0, "l2")
	st.settle()
	if got := st.page.line.Peek(); got != "l2" || len(st.opened) != 1 || !strings.HasSuffix(st.opened[0], "/l2.mp4") {
		t.Fatalf("on line %q, opened %v", got, st.opened)
	}
	st.page.SelectLine("l1")
	st.settle()
	st.page.SelectLine("l1")
	st.quiet()
	if len(st.opened) != 2 || !strings.HasSuffix(st.opened[1], "/l1.mp4") {
		t.Fatalf("opened %v, want the other line once", st.opened)
	}
}

// quiet fails when the page hands anything back.
func (st *stage) quiet() {
	st.t.Helper()
	select {
	case <-st.run:
		st.t.Fatal("the page asked again")
	case <-time.After(60 * time.Millisecond):
	}
}

// TestPlayerNamesTheLineTheSourceAnswered covers a source that answers on
// another line than the one asked for: the picture's own line is the one named.
func TestPlayerNamesTheLineTheSourceAnswered(t *testing.T) {
	src := newFilm(t, season(1))
	src.resolve = func(source.Episode, string) (source.Playback, error) { return src.on("l2"), nil }
	st := set(t, src, nil)
	st.page.Open(source.Detail{Ref: filmRef}, src.list, 0, "l1")
	st.settle()
	if got := st.page.line.Peek(); got != "l2" {
		t.Fatalf("the line named is %q", got)
	}
}

// TestPlayerSkipsAPoster covers a line that claims a video and serves a still.
func TestPlayerSkipsAPoster(t *testing.T) {
	src := newFilm(t, season(1))
	src.lines = []source.Line{{ID: "poster"}, {ID: "film"}}
	st := play(t, src, nil)
	if len(st.opened) != 1 || !strings.HasSuffix(st.opened[0], "/film.mp4") {
		t.Fatalf("opened %v, want the line with a video", st.opened)
	}
}

// TestPlayerTakesVideoBehindAPicturesName covers the reverse: the bytes decide,
// not the address or its type.
func TestPlayerTakesVideoBehindAPicturesName(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(isoHead)
	}))
	t.Cleanup(server.Close)
	src := newFilm(t, season(1))
	src.resolve = func(source.Episode, string) (source.Playback, error) {
		return source.Playback{URL: server.URL + "/still.jpg~tplv.image?sig=1", Line: src.lines[0], Lines: src.lines}, nil
	}
	st := play(t, src, nil)
	if len(st.opened) != 1 || !strings.Contains(st.opened[0], "still.jpg") {
		t.Fatalf("opened %v", st.opened)
	}
}

// TestPlayerStartsOverOnALineTheEpisodeLacks covers a source whose lines belong
// to one episode each.
func TestPlayerStartsOverOnALineTheEpisodeLacks(t *testing.T) {
	src := newFilm(t, season(2))
	src.resolve = func(e source.Episode, line string) (source.Playback, error) {
		own := source.Line{ID: e.ID + "-line"}
		if line != "" && line != own.ID {
			return source.Playback{}, &source.Error{Kind: source.ErrNotFound, Source: "fake", Op: "resolve"}
		}
		return source.Playback{URL: src.base + "/" + own.ID + ".mp4", Line: own, Lines: []source.Line{own}}, nil
	}
	st := play(t, src, nil)
	st.page.Next()
	st.settle()
	if len(st.opened) != 2 || !strings.HasSuffix(st.opened[1], "/ep-2-line.mp4") {
		t.Fatalf("opened %v, want the second episode's own line", st.opened)
	}
}

func TestPlayerSaysWhatKeepsAnEpisodeFromPlaying(t *testing.T) {
	kind := func(k source.ErrorKind) error { return &source.Error{Kind: k, Source: "fake", Op: "resolve"} }
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"no key":          {kind(source.ErrMissingCredential), english.AccessKeyNeeded()},
		"a refused key":   {kind(source.ErrUnauthorized), english.AccessKeyNeeded()},
		"no network":      {kind(source.ErrNetwork), english.SourceUnreachable()},
		"a timeout":       {kind(source.ErrTimeout), english.SourceUnreachable()},
		"too many asks":   {kind(source.ErrRateLimited), english.SourceUnreachable()},
		"no line":         {kind(source.ErrNoPlayableLine), english.EpisodeUnavailable()},
		"not supported":   {kind(source.ErrUnsupported), english.VideoUnsupported()},
		"the rule's word": {errors.New("the rule names a step that does not exist"), "the rule names a step that does not exist"},
		// The kind comes from the source, never from the words.
		"words of a key": {errors.New("missing credential: LUVIA_TEST_KEY"), "missing credential: LUVIA_TEST_KEY"},
	} {
		t.Run(name, func(t *testing.T) {
			src := newFilm(t, season(1))
			src.resolve = func(source.Episode, string) (source.Playback, error) { return source.Playback{}, tc.err }
			st := play(t, src, nil)
			st.want(tc.want, english.ClosePlayer())
			if len(st.opened) != 0 {
				t.Fatalf("opened %v", st.opened)
			}
			// The layer's own word would be noise beside the failure.
			st.wantNot(english.DanmakuUnsupported(), english.Preparing())
		})
	}
}

func TestPlayerWithoutASourceOrAnEpisode(t *testing.T) {
	st := set(t, nil, nil)
	st.page.Open(source.Detail{Ref: filmRef}, season(1), 0, "")
	if st.page.notice.Peek() != noticeOther {
		t.Fatalf("without a source: notice %v", st.page.notice.Peek())
	}
	src := newFilm(t, nil)
	st = play(t, src, nil)
	st.want(english.EpisodeUnavailable())
}

// refuses is an engine that opens none of these lines.
func refuses(lines ...string) func(*Deps) {
	return func(d *Deps) {
		open := d.OpenVideo
		d.OpenVideo = func(url string) (*ui.VideoPlayer, error) {
			v, err := open(url)
			for _, line := range lines {
				if strings.HasSuffix(url, "/"+line+".mp4") {
					return nil, errors.New("the engine refused the stream")
				}
			}
			return v, err
		}
	}
}

func TestPlayerPassesOverALineTheEngineRefuses(t *testing.T) {
	st := play(t, newFilm(t, season(1)), refuses("l1"))
	if len(st.opened) != 2 || !strings.HasSuffix(st.opened[1], "/l2.mp4") || st.page.notice.Peek() != noticeNone {
		t.Fatalf("opened %v, notice %v", st.opened, st.page.notice.Peek())
	}
}

// TestPlayerSettlesWhenEveryLineIsRefused covers the end of the lines: each is
// tried once, the failure is said once, and nothing starts over.
func TestPlayerSettlesWhenEveryLineIsRefused(t *testing.T) {
	st := play(t, newFilm(t, season(1)), refuses("l1", "l2"))
	st.want(english.PlaybackFailed())
	st.pass(time.Minute, false)
	st.quiet()
	if len(st.opened) != 2 {
		t.Fatalf("opened %v, want each line once", st.opened)
	}
	// Choosing a line by hand tries again.
	st.page.SelectLine("l1")
	st.settle()
	if len(st.opened) != 4 {
		t.Fatalf("opened %v after choosing a line", st.opened)
	}
}

// mute is an engine that takes an address and never gives a picture, a length
// or an error.
type mute struct{ closed atomic.Bool }

func (*mute) SetWake(func())                                {}
func (*mute) Frame(time.Time) (ui.VideoPicture, bool, bool) { return ui.VideoPicture{}, false, false }
func (*mute) Interval() time.Duration                       { return 0 }
func (*mute) State() (ui.VideoState, error)                 { return ui.VideoLoading, nil }
func (*mute) Size() (int, int)                              { return 0, 0 }
func (*mute) Position() time.Duration                       { return 0 }
func (*mute) Play()                                         {}
func (*mute) Duration() time.Duration                       { return 0 }
func (*mute) Pause()                                        {}
func (*mute) Seek(time.Duration)                            {}
func (*mute) SetLoop(bool)                                  {}
func (*mute) SetRate(float64)                               {}
func (*mute) SetVolume(float64)                             {}
func (*mute) SetMuted(bool)                                 {}
func (m *mute) Close() error                                { m.closed.Store(true); return nil }

// TestPlayerLeavesAnOpeningThatNeverEnds covers a stream that never comes: the
// wait shows how long it has run, passes to the next line and ends in a word.
func TestPlayerLeavesAnOpeningThatNeverEnds(t *testing.T) {
	var engines []*mute
	src := newFilm(t, season(1))
	st := play(t, src, func(d *Deps) {
		d.OpenVideo = func(string) (*ui.VideoPlayer, error) {
			engines = append(engines, &mute{})
			return ui.NewEngineVideoPlayer(engines[len(engines)-1]), nil
		}
	})
	st.want(english.Preparing())
	st.pass(3200*time.Millisecond, false)
	st.want(english.Preparing(), english.Waited("0:03"))
	st.pass(firstFrameTimeout, false)
	st.settle()
	if len(engines) != 2 {
		t.Fatalf("%d lines were opened, want both", len(engines))
	}
	st.pass(firstFrameTimeout+time.Second, false)
	st.settle()
	st.want(english.NoPicture())
	st.wantNot(english.Preparing())
	for i, e := range engines {
		for end := time.Now().Add(5 * time.Second); !e.closed.Load(); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("engine %d is left open", i)
			}
		}
	}
}

func TestPlayerWaitsOnAPictureThatStopped(t *testing.T) {
	src := newFilm(t, season(1))
	src.lines = src.lines[:1]
	st := play(t, src, nil)
	st.pass(time.Second, true)
	st.wantNot(english.Preparing(), english.Buffering())
	st.pass(3*time.Second, false)
	st.want(english.Buffering())
	// It goes on, and a later stop is timed from its own start.
	st.pass(time.Second, true)
	st.wantNot(english.Buffering())
	st.pass(stallTimeout-time.Second, false)
	st.want(english.Buffering())
	st.pass(2*time.Second, false)
	st.want(english.NoPicture())
}

func TestPlayerPassesOverALineThatStopped(t *testing.T) {
	var reels []*reel
	st := play(t, newFilm(t, season(1)), func(d *Deps) { d.OpenVideo = shoot(d.OpenVideo, &reels) })
	st.pass(time.Second, true)
	st.pass(stallTimeout+time.Second, false)
	st.settle()
	if len(st.opened) != 2 || !strings.HasSuffix(st.opened[1], "/l2.mp4") {
		t.Fatalf("opened %v, want the next line", st.opened)
	}
	// It starts where the picture stopped.
	if sent := reels[1].sent(); len(sent) != 1 || sent[0] < 900*time.Millisecond {
		t.Fatalf("the next line was sent to %v", sent)
	}
}

func TestPlayerLeavesMovingAndPausedPicturesAlone(t *testing.T) {
	st := play(t, newFilm(t, season(1)), nil)
	st.pass(3*stallTimeout, true)
	st.page.TogglePlay()
	st.pass(3*stallTimeout, false)
	st.quiet()
	if len(st.opened) != 1 || st.page.waiting.Peek() != waitNone {
		t.Fatalf("opened %v, waiting %v", st.opened, st.page.waiting.Peek())
	}
}

// TestPlayerOpensNothingNobodyWaitsFor covers an address that comes after the
// viewer went on.
func TestPlayerOpensNothingNobodyWaitsFor(t *testing.T) {
	src := newFilm(t, season(2))
	st := set(t, src, nil)
	st.page.Open(source.Detail{Ref: filmRef}, src.list, 0, "")
	st.page.SelectEpisode(1)
	st.settle()
	if len(st.opened) != 1 || st.page.index.Peek() != 1 || st.page.player.Peek() == nil {
		t.Fatalf("opened %v on episode %d", st.opened, st.page.index.Peek())
	}
	st.page.SelectEpisode(0)
	st.page.Close()
	st.settle()
	if len(st.opened) != 1 || st.page.player.Peek() != nil {
		t.Fatalf("a player left opened %v", st.opened)
	}
}

func TestPlayerResumesAndKeepsThePlace(t *testing.T) {
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	src := newFilm(t, season(3))
	if err := store.RecordProgress(library.Progress{Media: filmRef, Episode: src.list[1], Position: 5 * time.Minute, Duration: 20 * time.Minute}); err != nil {
		t.Fatal(err)
	}
	st := set(t, src, func(d *Deps) { d.Shelf = shelf.New(store) })
	st.page.Open(source.Detail{Ref: filmRef}, src.list, 1, "")
	if st.page.resume != 5*time.Minute {
		t.Fatalf("starts at %v", st.page.resume)
	}
	// Leaving before anything played keeps the place.
	st.page.Close()
	if at, _ := st.page.deps.Shelf.ProgressOf(filmRef); at.Position != 5*time.Minute || at.Episode.ID != "ep-2" {
		t.Fatalf("the place became %+v", at)
	}
	// Another episode has a place of its own.
	st.page.Open(source.Detail{Ref: filmRef}, src.list, 0, "")
	if st.page.resume != 0 {
		t.Fatalf("another episode starts at %v", st.page.resume)
	}
}

func TestPlayerResumesWithRenamedIDOrUnknownDurationAndKeepsUntilLanded(t *testing.T) {
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	src := newFilm(t, season(3))
	// Renamed episode ID with unknown duration (0) must still resume by number.
	saved := source.Episode{Media: filmRef, ID: "old-id-2", Number: 2, Title: "Episode 2"}
	if err := store.RecordProgress(library.Progress{Media: filmRef, Episode: saved, Position: 6 * time.Minute, Duration: 0}); err != nil {
		t.Fatal(err)
	}
	var pos time.Duration
	st := set(t, src, func(d *Deps) { d.Shelf = shelf.New(store) })
	st.page.playhead = func() time.Duration { return pos }
	st.page.Open(source.Detail{Ref: filmRef}, src.list, 1, "")
	if st.page.resume != 6*time.Minute {
		t.Fatalf("starts at %v, want 6m", st.page.resume)
	}
	st.show(1280, 900, true)
	st.settle()
	// First ready frame before seek lands: resume must remain active and aim refreshed.
	st.pass(time.Second, false)
	if st.page.resume != 6*time.Minute {
		t.Fatalf("resume cleared before seek landed: %v", st.page.resume)
	}
	st.page.keep()
	if at, _ := st.page.deps.Shelf.ProgressOf(filmRef); at.Position != 6*time.Minute {
		t.Fatalf("progress overwritten before seek landed: %+v", at)
	}
	// Once playhead reaches resume position, resume clears.
	pos = 6*time.Minute + 200*time.Millisecond
	st.pass(time.Second, false)
	if st.page.resume != 0 {
		t.Fatalf("resume not cleared after seek landed: %v", st.page.resume)
	}
}

func TestPlayerWarmsTheNextEpisode(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		body := "#EXTM3U\n#EXTINF:4,\nseg0.ts\n#EXT-X-ENDLIST\n"
		if strings.HasSuffix(r.URL.Path, ".ts") {
			body = "SEGMENT"
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(upstream.Close)
	src := newFilm(t, season(3))
	src.resolve = func(e source.Episode, _ string) (source.Playback, error) {
		return source.Playback{URL: upstream.URL + "/" + e.ID + "/index.m3u8", Line: src.lines[0]}, nil
	}
	st := play(t, src, func(d *Deps) { d.Cache = openCache(t, upstream.Client()) })
	count := func(path string) int {
		mu.Lock()
		defer mu.Unlock()
		return hits[path]
	}
	if n := count("/ep-2/index.m3u8"); n != 0 {
		t.Fatal("the next episode was warmed before this one ran")
	}
	st.pass(warmAfter+time.Second, true)
	for end := time.Now().Add(5 * time.Second); count("/ep-2/seg0.ts") == 0; st.settle() {
		if time.Now().After(end) {
			t.Fatalf("the next episode was never warmed: %v", hits)
		}
	}
	if count("/ep-3/index.m3u8") != 0 {
		t.Fatal("the episode after the next was warmed too")
	}
	if slices.Contains(src.resolved(), "ep-3/") {
		t.Fatal("the episode after the next was resolved")
	}
}

func openCache(t *testing.T, client *http.Client) *videocache.Cache {
	t.Helper()
	cache, err := videocache.New(t.TempDir(), videocache.Options{Client: client, AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cache.Close() })
	return cache
}

// TestPlayerSaysHowFastAWaitMoves covers a slow line: it reads as slow, not as
// broken.
func TestPlayerSaysHowFastAWaitMoves(t *testing.T) {
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "4000000")
		_, _ = w.Write(make([]byte, 500_000))
		w.(http.Flusher).Flush()
		<-release
	}))
	t.Cleanup(upstream.Close)
	cache := openCache(t, upstream.Client())
	read := make(chan struct{})
	go func() {
		defer close(read)
		if resp, err := http.Get(cache.ProxyURL(upstream.URL + "/clip.mp4")); err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	}()
	defer func() { close(release); <-read }()
	for end := time.Now().Add(10 * time.Second); cache.Transfer().Rate <= 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the cache reported no transfer")
		}
	}
	src := newFilm(t, season(1))
	st := set(t, src, func(d *Deps) { d.Cache = cache })
	st.page.Open(source.Detail{Ref: filmRef}, src.list, 0, "")
	st.show(1280, 900, true)
	st.want("B/s")
}

func TestLabelsOfAWait(t *testing.T) {
	for wait, want := range map[time.Duration]string{0: "0:00", 9 * time.Second: "0:09", 75 * time.Second: "1:15", -time.Second: "0:00"} {
		if got := WaitLabel(wait); got != want {
			t.Errorf("WaitLabel(%v) = %q, want %q", wait, got, want)
		}
	}
	for rate, want := range map[float64]string{2_500_000: "2.50 MB", 25_000_000: "25.0 MB", 320_000: "320 KB", 3_200: "3.2 KB"} {
		if value, unit := SpeedLabel(rate); value+" "+unit != want {
			t.Errorf("SpeedLabel(%v) = %s %s, want %s", rate, value, unit, want)
		}
	}
}

// TestPlayerMarksWhatWasWatched covers the log: opening an episode says nothing,
// going through it does.
func TestPlayerMarksWhatWasWatched(t *testing.T) {
	log := watchlog.Open("")
	src := newFilm(t, season(2))
	st := play(t, src, func(d *Deps) { d.Watch = log })
	st.page.playhead = nil
	st.pass(time.Second, false)
	if n := len(log.Seen(filmRef)); n != 0 {
		t.Fatalf("%d episodes are marked as watched on opening one", n)
	}
	st.page.playhead = func() time.Duration { return 9*time.Minute + 30*time.Second } // of ten
	st.pass(time.Second, false)
	item, _ := st.page.itemAt(0)
	if !log.Seen(filmRef)[item.Key()].Finished {
		t.Fatal("an episode watched through was not marked")
	}
}

// TestPictureFillsAWindowOfItsShape covers what keeps the window free of bars: it
// is told the picture's shape once that is known, and in a window that has it the
// picture reaches every edge, though the sizes are not whole multiples.
func TestPictureFillsAWindowOfItsShape(t *testing.T) {
	src := newFilm(t, season(1))
	var told []float64
	st := set(t, src, func(d *Deps) {
		d.OpenVideo = func(string) (*ui.VideoPlayer, error) { return clip(t, 64, 36), nil }
		d.Shape = func(ratio float64) { told = append(told, ratio) }
	})
	st.page.Open(source.Detail{Ref: filmRef}, src.list, 0, "")
	st.show(1279, 720, true)
	st.settle()
	if len(told) != 1 || told[0] != 64.0/36 {
		t.Fatalf("the window was told %v, want the picture's shape once", told)
	}
	for size, want := range map[ui.Size]ui.Fit{{Width: 1279, Height: 720}: ui.Cover, {Width: 1124, Height: 632}: ui.Cover, {Width: 1280, Height: 900}: ui.Contain} {
		if got := fitIn(size, told[0]); got != want {
			t.Fatalf("in %v the picture is fitted as %v, want %v", size, got, want)
		}
	}
}

// TestPicturesBandsAreDark covers a portrait picture on a screen of another
// shape: whole, and nothing lit on
// either side of it, in both themes.
func TestPicturesBandsAreDark(t *testing.T) {
	for _, dark := range []bool{true, false} {
		src := newFilm(t, season(1))
		st := set(t, src, func(d *Deps) {
			d.OpenVideo = func(string) (*ui.VideoPlayer, error) { return clip(t, 36, 64), nil }
		})
		st.page.Open(source.Detail{Ref: filmRef}, src.list, 0, "")
		st.show(1280, 900, dark)
		st.settle()
		st.page.TogglePlay() // the picture stands at its own size
		st.pass(4*time.Second, false)
		shot := st.tt.Image()
		scale := shot.Bounds().Dx() / 1280
		luma := func(x, y int) uint32 {
			r, g, b, _ := shot.At(x*scale, y*scale).RGBA()
			return (299*r + 587*g + 114*b) / 1000 >> 8
		}
		for _, y := range []int{250, 450, 600} {
			for _, x := range []int{120, 370, 910, 1160} {
				if got := luma(x, y); got > 40 {
					t.Fatalf("dark %v: the band at %d,%d reads %d", dark, x, y, got)
				}
			}
			if a, b := luma(370, y), luma(910, y); a != b {
				t.Fatalf("dark %v: the bands read %d and %d", dark, a, b)
			}
			if got := luma(640, y); got < 50 {
				t.Fatalf("dark %v: no picture at %d (%d)", dark, y, got)
			}
		}
	}
}

func TestReleaseCancelsCacheTransfer(t *testing.T) {
	sent := &atomic.Int64{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const size = 20 << 20
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Range", "bytes 0-20971519/20971520")
		w.WriteHeader(http.StatusPartialContent)
		chunk := make([]byte, 64<<10)
		copy(chunk[4:], "ftypisom")
		for {
			if _, err := w.Write(chunk); err != nil {
				return
			}
			sent.Add(int64(len(chunk)))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			select {
			case <-time.After(30 * time.Millisecond):
			case <-r.Context().Done():
				return
			}
		}
	}))
	t.Cleanup(server.Close)

	cache, err := videocache.New(t.TempDir(), videocache.Options{AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cache.Close() })

	src := newFilm(t, season(1))
	src.resolve = func(e source.Episode, _ string) (source.Playback, error) {
		return source.Playback{URL: server.URL + "/slow.mp4", Line: source.Line{ID: "l1"}, Lines: []source.Line{{ID: "l1"}}}, nil
	}
	st := set(t, src, func(d *Deps) { d.Cache = cache })
	st.page.Open(source.Detail{Ref: filmRef}, src.list, 0, "l1")
	st.settle()
	if st.page.openedURL != server.URL+"/slow.mp4" {
		t.Fatalf("openedURL = %q, want %q", st.page.openedURL, server.URL+"/slow.mp4")
	}

	st.page.release()
	if st.page.openedURL != "" {
		t.Fatalf("openedURL not cleared on release: %q", st.page.openedURL)
	}
	afterRelease := sent.Load()
	time.Sleep(150 * time.Millisecond)
	if later := sent.Load(); later > afterRelease+256<<10 {
		t.Fatalf("cache kept downloading after player release: %d -> %d", afterRelease, later)
	}
}

// TestPlayerExtendsFirstFrameWhileBytesArrive covers a slow large MP4 whose
// opening moov box takes longer than firstFrameTimeout: while bytes keep
// arriving from cache, the player keeps waiting up to firstFrameMaxTimeout,
// and still fails over after firstFrameTimeout of silence.
func TestPlayerExtendsFirstFrameWhileBytesArrive(t *testing.T) {
	tick := make(chan struct{})
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Range", "bytes 0-20971519/20971520")
		w.WriteHeader(http.StatusPartialContent)
		chunk := make([]byte, 64<<10)
		copy(chunk[4:], "ftypisom")
		for {
			if _, err := w.Write(chunk); err != nil {
				return
			}
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			select {
			case <-tick:
			case <-r.Context().Done():
				return
			case <-done:
				return
			}
		}
	}))
	t.Cleanup(server.Close)

	cache, err := videocache.New(t.TempDir(), videocache.Options{AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cache.Close() })

	var engines []*mute
	var openedProxy string
	src := newFilm(t, season(1))
	src.resolve = func(e source.Episode, line string) (source.Playback, error) {
		if line == "" {
			line = src.lines[0].ID
		}
		return source.Playback{
			URL:   server.URL + "/" + line + ".mp4",
			Line:  source.Line{ID: line, Label: line},
			Lines: src.lines,
		}, nil
	}
	st := play(t, src, func(d *Deps) {
		d.Cache = cache
		d.OpenVideo = func(u string) (*ui.VideoPlayer, error) {
			if openedProxy == "" {
				openedProxy = u
			}
			engines = append(engines, &mute{})
			return ui.NewEngineVideoPlayer(engines[len(engines)-1]), nil
		}
	})
	// Simulate the video engine reading from the local proxy so Cache tracks a watch transfer.
	reqCtx, reqCancel := context.WithCancel(t.Context())
	defer reqCancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, openedProxy, nil)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
	}()

	// Probe already pulled the initial 64 KiB before the watch reader arrived,
	// so release one more chunk after the reader joins to start mover.Write.
	waitForTransferAdvance := func(prev int64) int64 {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if got := cache.Transfer().Done; got > prev {
				return got
			}
			select {
			case tick <- struct{}{}:
			default:
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("cache transfer did not advance past %d", prev)
		return prev
	}

	seen := waitForTransferAdvance(0)
	st.pass(5*time.Second, false)
	if len(engines) != 1 {
		t.Fatalf("switched line before idle timeout: %d engines", len(engines))
	}

	// Deliver another chunk after progressTick so Transfer().Done advances.
	time.Sleep(550 * time.Millisecond)
	tick <- struct{}{}
	seen = waitForTransferAdvance(seen)
	st.pass(5*time.Second, false)
	if len(engines) != 1 {
		t.Fatalf("switched line at 10s even though bytes kept arriving: %d engines", len(engines))
	}
	st.want(english.Preparing())

	// Going silent for firstFrameTimeout still fails over promptly.
	st.pass(firstFrameTimeout, false)
	st.settle()
	if len(engines) != 2 {
		t.Fatalf("did not switch line after %s of silence: %d engines", firstFrameTimeout, len(engines))
	}
}

// TestPlayerCapsFirstFrameWaitAtMaxTimeout ensures a trickling stream that
// never renders a frame still fails over once firstFrameMaxTimeout elapses.
func TestPlayerCapsFirstFrameWaitAtMaxTimeout(t *testing.T) {
	tick := make(chan struct{})
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Range", "bytes 0-20971519/20971520")
		w.WriteHeader(http.StatusPartialContent)
		chunk := make([]byte, 64<<10)
		copy(chunk[4:], "ftypisom")
		for {
			if _, err := w.Write(chunk); err != nil {
				return
			}
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			select {
			case <-tick:
			case <-r.Context().Done():
				return
			case <-done:
				return
			}
		}
	}))
	t.Cleanup(server.Close)

	cache, err := videocache.New(t.TempDir(), videocache.Options{AllowPrivate: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cache.Close() })

	var engines []*mute
	var openedProxy string
	src := newFilm(t, season(1))
	src.resolve = func(e source.Episode, line string) (source.Playback, error) {
		if line == "" {
			line = src.lines[0].ID
		}
		return source.Playback{
			URL:   server.URL + "/" + line + ".mp4",
			Line:  source.Line{ID: line, Label: line},
			Lines: src.lines,
		}, nil
	}
	st := play(t, src, func(d *Deps) {
		d.Cache = cache
		d.OpenVideo = func(u string) (*ui.VideoPlayer, error) {
			if openedProxy == "" {
				openedProxy = u
			}
			engines = append(engines, &mute{})
			return ui.NewEngineVideoPlayer(engines[len(engines)-1]), nil
		}
	})
	reqCtx, reqCancel := context.WithCancel(t.Context())
	defer reqCancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, openedProxy, nil)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
	}()

	seen := int64(0)
	for step := range 5 {
		if step > 0 {
			time.Sleep(550 * time.Millisecond)
		}
		deadline := time.Now().Add(3 * time.Second)
		advanced := false
		for time.Now().Before(deadline) {
			if got := cache.Transfer().Done; got > seen {
				seen = got
				advanced = true
				break
			}
			select {
			case tick <- struct{}{}:
			default:
			}
			time.Sleep(15 * time.Millisecond)
		}
		if !advanced {
			t.Fatalf("step %d: cache transfer did not advance past %d", step, seen)
		}
		st.pass(5*time.Second, false)
	}
	// 25s < firstFrameMaxTimeout (30s): still waiting while bytes arrive.
	if len(engines) != 1 {
		t.Fatalf("switched line before max timeout: %d engines", len(engines))
	}
	time.Sleep(550 * time.Millisecond)
	select {
	case tick <- struct{}{}:
	default:
	}
	st.pass(6*time.Second, false)
	st.settle()
	if len(engines) != 2 {
		t.Fatalf("did not switch line after %s max timeout: %d engines", firstFrameMaxTimeout, len(engines))
	}
}

// TestPlayerKeepsLastLineWhenAllLinesExhausted ensures giving up after a
// failover leaves the last tried line selected instead of blanking the picker.
func TestPlayerKeepsLastLineWhenAllLinesExhausted(t *testing.T) {
	src := newFilm(t, season(1))
	src.lines = []source.Line{{ID: "l1", Label: "Line 1"}, {ID: "l2", Label: "Line 2"}}
	bad := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(bad.Close)
	src.resolve = func(_ source.Episode, line string) (source.Playback, error) {
		if line == "l2" {
			return source.Playback{URL: bad.URL + "/missing.mp4", Line: src.lines[1], Lines: src.lines}, nil
		}
		return source.Playback{URL: src.base + "/l1.mp4", Line: src.lines[0], Lines: src.lines}, nil
	}
	st := play(t, src, func(d *Deps) {
		d.OpenVideo = func(string) (*ui.VideoPlayer, error) {
			return ui.NewEngineVideoPlayer(&mute{}), nil
		}
	})
	st.pass(firstFrameTimeout+time.Second, false)
	st.settle()
	st.want(english.NoPicture())
	if got := st.page.line.Peek(); got != "l1" {
		t.Fatalf("line after giveUp = %q, want %q", got, "l1")
	}
}
