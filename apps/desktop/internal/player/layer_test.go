package player

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/danmaku"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/titlebar"
)

// burst are comments that all come at once, mixing scrolling and pinned modes.
func burst(n int) []source.Danmaku {
	out := make([]source.Danmaku, n)
	for i := range out {
		mode := 1
		switch i % 5 {
		case 2:
			mode = 5
		case 4:
			mode = 4
		}
		out[i] = source.Danmaku{At: time.Second + time.Duration(i)*time.Millisecond, Text: fmt.Sprintf("burst %02d", i), Mode: mode}
	}
	return out
}

func TestSeatsNeverShareARow(t *testing.T) {
	for _, rows := range []int{1, 2, 3, 5, 8, 14} {
		for _, only := range []func(*Settings){func(*Settings) {}, func(s *Settings) { s.Top, s.Bottom = false, false },
			func(s *Settings) { s.Scroll = false }} {
			set := DefaultSettings()
			only(&set)
			stay := min(set.crossing(), pinnedStay)
			held := map[int][]seat{}
			got := seats(burst(60), plan{settings: set, width: 1280, rows: rows})
			if len(got) == 0 && rows > 2 {
				t.Fatalf("%d rows seat nothing under %+v", rows, set)
			}
			for _, c := range got {
				if c.row < 0 || c.row >= rows {
					t.Fatalf("%q is in row %d of %d", c.text, c.row, rows)
				}
				if !set.allows(c.kind) {
					t.Fatalf("%q is of a kind that is hidden", c.text)
				}
				if c.kind == kindTop && c.row != 0 {
					t.Fatalf("top comment %q placed at row %d, want 0", c.text, c.row)
				}
				for _, before := range held[c.row] {
					if before.kind != kindScroll && c.entry-before.entry < stay || c.entry == before.entry {
						t.Fatalf("%q and %q share row %d", before.text, c.text, c.row)
					}
				}
				held[c.row] = append(held[c.row], c)
			}
		}
	}
}

func TestLaneShareUsesEveryRow(t *testing.T) {
	set := DefaultSettings()
	for _, rows := range []int{1, 2, 3, 4, 5, 6, 8, 10, 14} {
		scroll, top, bottom := laneShare(set, rows)
		if scroll+top+bottom != rows {
			t.Fatalf("rows=%d: scroll=%d top=%d bottom=%d leaves %d unused", rows, scroll, top, bottom, rows-scroll-top-bottom)
		}
	}
}

func TestCommentKindFollowsSourceMode(t *testing.T) {
	cases := []struct {
		mode int
		want int
	}{
		{0, kindScroll},
		{1, kindScroll},
		{4, kindBottom},
		{5, kindTop},
		{99, kindScroll},
	}
	for _, tc := range cases {
		if got := commentKind(source.Danmaku{Mode: tc.mode}); got != tc.want {
			t.Fatalf("commentKind(mode=%d) = %d, want %d", tc.mode, got, tc.want)
		}
	}
}

func TestRuleCommentsReportsFailure(t *testing.T) {
	_, why := ruleComments(context.Background(), commenting{err: errors.New("boom")}, source.Episode{})
	if why != commentFailed {
		t.Fatalf("why = %v, want commentFailed", why)
	}
}

func TestSeatsFollowTheirMoments(t *testing.T) {
	items := []source.Danmaku{{At: time.Minute, Text: "late"}, {At: 5 * time.Second, Text: "early"}}
	set := DefaultSettings()
	got := seats(items, plan{settings: set, width: 1280, rows: 8})
	if len(got) != 2 || got[0].text != "early" || got[1].text != "late" {
		t.Fatalf("seated %+v", got)
	}
	// A comment comes in at its moment, where the track says the same.
	if want := 5 * time.Second; got[0].entry != want {
		t.Fatalf("enters at %v, want %v", got[0].entry, want)
	}
	if seats(items, plan{settings: set, width: 1280}) != nil || seats(nil, plan{settings: set, rows: 3}) != nil {
		t.Fatal("no rows or no comments still seat some")
	}
}

func TestSeatsSpreadSparseCommentsAcrossRows(t *testing.T) {
	var items []source.Danmaku
	for i := range 5 {
		items = append(items, source.Danmaku{At: time.Duration(i) * 20 * time.Second, Text: fmt.Sprintf("sparse %d", i), Mode: 1})
	}
	got := seats(items, plan{settings: DefaultSettings(), width: 1280, rows: 8})
	if len(got) != len(items) {
		t.Fatalf("seated %+v", got)
	}
	rows := map[int]bool{}
	for _, c := range got {
		rows[c.row] = true
	}
	if len(rows) < 3 {
		t.Fatalf("sparse comments pile into rows %v", rows)
	}
}

// TestSeatsSpreadReviews covers comments without a moment: fanned across the
// scrolling rows and spread over the episode instead of queued in one row.
func TestSeatsSpreadReviews(t *testing.T) {
	items := make([]source.Danmaku, 20)
	for i := range items {
		items[i] = source.Danmaku{Text: fmt.Sprintf("review %02d", i)}
	}
	set := DefaultSettings()
	set.Area = areaTop
	length := 178 * time.Second
	got := seats(items, plan{settings: set, width: 350, rows: 6, length: length})
	if len(got) != len(items) {
		t.Fatalf("seated %d of %d reviews", len(got), len(items))
	}
	window := set.crossing()
	rows := map[int]bool{}
	seen := map[int][]time.Duration{}
	for i, c := range got {
		rows[c.row] = true
		if c.entry < 0 || c.entry+window > length {
			t.Fatalf("review %d enters at %v and runs past %v", i, c.entry, length)
		}
		for _, before := range seen[c.row] {
			if c.entry-before < window {
				t.Fatalf("row %d has reviews %v apart, closer than a crossing %v", c.row, c.entry-before, window)
			}
		}
		seen[c.row] = append(seen[c.row], c.entry)
	}
	if len(rows) < 2 {
		t.Fatalf("all reviews share rows %v", rows)
	}
	for i := 1; i < len(got); i++ {
		if got[i].entry < got[i-1].entry {
			t.Fatalf("reviews are out of order at %d: %v then %v", i, got[i-1].entry, got[i].entry)
		}
	}
}

func TestSeatsReviewsLeaveOutWhatDoesNotFit(t *testing.T) {
	items := make([]source.Danmaku, 300)
	for i := range items {
		items[i] = source.Danmaku{Text: fmt.Sprintf("review %03d", i)}
	}
	set := DefaultSettings()
	length := 178 * time.Second
	got := seats(items, plan{settings: set, width: 350, rows: 6, length: length})
	if len(got) == 0 || len(got) >= len(items) {
		t.Fatalf("seated %d of %d reviews, want a bounded queue", len(got), len(items))
	}
	for _, c := range got {
		if c.entry+set.crossing() > length {
			t.Fatalf("%q enters at %v and runs past the episode", c.text, c.entry)
		}
	}
}

func TestSeatsReviewsWithoutLength(t *testing.T) {
	items := []source.Danmaku{{Text: "first"}, {Text: "second"}, {Text: "third"}}
	got := seats(items, plan{settings: DefaultSettings(), width: 1280, rows: 8})
	if len(got) != 3 {
		t.Fatalf("seated %+v", got)
	}
	for i := 1; i < len(got); i++ {
		if got[i].entry != got[i-1].entry {
			t.Fatalf("reviews in one round enter at differ times: %v", got)
		}
	}
}

func TestSpeedSetsHowLongACrossingTakes(t *testing.T) {
	set, before := DefaultSettings(), time.Hour
	for _, share := range []float64{0, 0.25, 0.5, 1} {
		set.Speed = speedAt(share)
		if got := set.speedShare(); got < share-0.001 || got > share+0.001 {
			t.Fatalf("share %v reads back as %v", share, got)
		}
		if took := set.crossing(); took >= before {
			t.Fatalf("at %v a crossing takes %v, no less than slower", share, took)
		} else {
			before = took
		}
	}
	if before != crossFastest*time.Second {
		t.Fatalf("the fastest crossing takes %v", before)
	}
}

// commenting is a film with reviews of its own, publishing one with a timeline.
type commenting struct {
	*film
	items []source.Danmaku
	err   error
}

func (c commenting) Comments(context.Context, source.Episode, int) ([]source.Danmaku, error) {
	return c.items, c.err
}

type publishing struct {
	commenting
	dated []source.Danmaku
}

func (p publishing) Manifest(context.Context, source.Episode, int) ([]source.Danmaku, error) {
	return p.dated, nil
}

// windowedFilm is a source exposing timed manifest windows for lazy loading tests.
type windowedFilm struct {
	*film
	windows []source.DanmakuWindow
	data    map[string][]source.Danmaku
	failURL string

	mu            sync.Mutex
	manifestCalls int
	segmentCalls  []string
}

func (w *windowedFilm) DanmakuWindows(context.Context, source.Episode) ([]source.DanmakuWindow, error) {
	w.mu.Lock()
	w.manifestCalls++
	w.mu.Unlock()
	return w.windows, nil
}

func (w *windowedFilm) DanmakuSegment(_ context.Context, _ source.Episode, win source.DanmakuWindow) ([]source.Danmaku, error) {
	w.mu.Lock()
	w.segmentCalls = append(w.segmentCalls, win.URL)
	w.mu.Unlock()
	if win.URL == w.failURL {
		return nil, errors.New("window failed")
	}
	return w.data[win.URL], nil
}

func (w *windowedFilm) calls() (int, []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.manifestCalls, slices.Clone(w.segmentCalls)
}

func TestWindowedManifestLoadsLazilyAndOnSeek(t *testing.T) {
	wf := &windowedFilm{
		film: newFilm(t, season(5)),
		windows: []source.DanmakuWindow{
			{From: 0, To: 5 * time.Minute, URL: "w0", Count: 1},
			{From: 5 * time.Minute, To: 10 * time.Minute, URL: "w1", Count: 0},
			{From: 10 * time.Minute, To: 15 * time.Minute, URL: "w2", Count: 1},
			{From: 15 * time.Minute, To: 20 * time.Minute, URL: "w3", Count: 1},
			{From: 20 * time.Minute, To: 25 * time.Minute, URL: "w4", Count: 1},
		},
		data: map[string][]source.Danmaku{
			"w0": {{At: 10 * time.Second, Text: "intro"}},
			"w2": {{At: 11 * time.Minute, Text: "mid"}},
			"w3": {{At: 16 * time.Minute, Text: "next"}},
			"w4": {{At: 21 * time.Minute, Text: "end"}},
		},
		failURL: "w3",
	}
	st := openWith(t, wf, nil)
	st.settle()

	mCalls, segs := wf.calls()
	if mCalls != 1 || !slices.Equal(segs, []string{"w0"}) {
		t.Fatalf("after open: manifest=%d segs=%v, want 1 and [w0] (w1 skipped as empty)", mCalls, segs)
	}
	if got := st.page.comments.Peek(); got.why != commentReady || len(got.items) != 1 || got.items[0].Text != "intro" {
		t.Fatalf("initial comments = %+v", got)
	}

	// Switching line must not re-fetch manifest or loaded windows.
	st.page.SelectLine("l1")
	st.settle()
	mCalls, segs = wf.calls()
	if mCalls != 1 || len(segs) != 1 {
		t.Fatalf("after SelectLine: manifest=%d segs=%v, want 1 and 1", mCalls, segs)
	}

	// Seeking to 12m fetches w2 and prefetches w3 (not w4).
	st.page.ensureCommentWindows(12 * time.Minute)
	st.settle()
	_, segs = wf.calls()
	if !slices.Contains(segs, "w2") || !slices.Contains(segs, "w3") || slices.Contains(segs, "w4") {
		t.Fatalf("after seek to 12m: segs=%v, want w2 & w3 without w4", segs)
	}
	if got := st.page.comments.Peek(); len(got.items) != 2 || got.items[0].Text != "intro" || got.items[1].Text != "mid" {
		t.Fatalf("merged comments = %+v", got)
	}

	// Failed window w3 must not be retried on subsequent checks.
	before := len(segs)
	st.page.ensureCommentWindows(12*time.Minute + time.Second)
	st.settle()
	_, segs = wf.calls()
	if len(segs) != before {
		t.Fatalf("retried failed window: before=%d after=%d segs=%v", before, len(segs), segs)
	}
}

type flakyWindowFilm struct {
	*film
	windows   []source.DanmakuWindow
	data      map[string][]source.Danmaku
	failCount map[string]int

	mu           sync.Mutex
	segmentCalls []string
}

func (f *flakyWindowFilm) DanmakuWindows(context.Context, source.Episode) ([]source.DanmakuWindow, error) {
	return f.windows, nil
}

func (f *flakyWindowFilm) DanmakuSegment(_ context.Context, _ source.Episode, win source.DanmakuWindow) ([]source.Danmaku, error) {
	f.mu.Lock()
	f.segmentCalls = append(f.segmentCalls, win.URL)
	left := f.failCount[win.URL]
	if left > 0 {
		f.failCount[win.URL] = left - 1
	}
	f.mu.Unlock()
	if left > 0 {
		return nil, errors.New("temporary timeout")
	}
	return f.data[win.URL], nil
}

func (f *flakyWindowFilm) segs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.segmentCalls)
}

func TestOpenSameEpisodePreservesLoadedComments(t *testing.T) {
	list := season(5)
	wf := &windowedFilm{
		film: newFilm(t, list),
		windows: []source.DanmakuWindow{
			{From: 0, To: 5 * time.Minute, URL: "w0", Count: 1},
		},
		data: map[string][]source.Danmaku{
			"w0": {{At: 10 * time.Second, Text: "intro"}},
		},
	}
	st := openWith(t, wf, nil)
	st.page.Open(source.Detail{Ref: filmRef, Title: "Edgerunners"}, list, 0, "")
	st.settle()

	mCalls, segs := wf.calls()
	if mCalls != 1 || !slices.Equal(segs, []string{"w0"}) {
		t.Fatalf("reopening same episode re-fetched: manifest=%d segs=%v, want 1 and [w0]", mCalls, segs)
	}
	if got := st.page.comments.Peek(); got.why != commentReady || len(got.items) != 1 || got.items[0].Text != "intro" {
		t.Fatalf("comments after reopen = %+v", got)
	}

	// Opening a different episode must still reset and fetch the new episode.
	st.page.Open(source.Detail{Ref: filmRef, Title: "Edgerunners"}, list, 1, "")
	st.settle()
	mCalls, _ = wf.calls()
	if mCalls != 2 {
		t.Fatalf("opening another episode manifest=%d, want 2", mCalls)
	}

	// Closing and reopening the same episode must restart the comment stream so
	// lazy manifest windows keep loading after Close cancelled the context.
	st.page.Close()
	st.page.Open(source.Detail{Ref: filmRef, Title: "Edgerunners"}, list, 1, "")
	st.settle()
	mCalls, _ = wf.calls()
	if mCalls != 3 {
		t.Fatalf("reopening after Close manifest=%d, want 3", mCalls)
	}
	if st.page.cstream.src == nil {
		t.Fatal("reopening after Close left cstream unset")
	}
}

func TestWindowedManifestRetriesInitialFailureAfterCooldownAndCapsAttempts(t *testing.T) {
	fw := &flakyWindowFilm{
		film: newFilm(t, season(5)),
		windows: []source.DanmakuWindow{
			{From: 0, To: 5 * time.Minute, URL: "w0", Count: 1},
			{From: 5 * time.Minute, To: 10 * time.Minute, URL: "w1", Count: 1},
		},
		data: map[string][]source.Danmaku{
			"w0": {{At: 10 * time.Second, Text: "recovered"}},
			"w1": {{At: 6 * time.Minute, Text: "later"}},
		},
		failCount: map[string]int{
			"w0": 1,
			"w1": 5,
		},
	}
	st := openWith(t, fw, nil)
	// Immediate check must respect cooldown and not retry yet.
	st.page.ensureCommentWindows(time.Second)
	st.settle()
	if segs := fw.segs(); slices.Contains(segs, "w0") && countItem(segs, "w0") != 1 {
		t.Fatalf("retried w0 before cooldown: %v", segs)
	}
	if got := countItem(fw.segs(), "w1"); got != 1 {
		t.Fatalf("expected 1 attempt for w1 before cooldown, got %d (%v)", got, fw.segs())
	}

	// After cooldown elapses, w0 recovers on retry 2 and w1 stops after 2 attempts.
	st.tt.Advance(windowRetryDelay + time.Second)
	st.page.ensureCommentWindows(time.Second)
	st.settle()
	if got := st.page.comments.Peek(); got.why != commentReady || len(got.items) != 1 || got.items[0].Text != "recovered" {
		t.Fatalf("comments after w0 retry = %+v", got)
	}
	if got := countItem(fw.segs(), "w0"); got != 2 {
		t.Fatalf("w0 attempts = %d, want 2 (%v)", got, fw.segs())
	}
	if got := countItem(fw.segs(), "w1"); got != 2 {
		t.Fatalf("w1 attempts = %d, want 2 (%v)", got, fw.segs())
	}

	// Further advances must not retry w1 beyond maxWindowAttempts.
	st.tt.Advance(windowRetryDelay * 3)
	st.page.ensureCommentWindows(time.Second)
	st.settle()
	if got := countItem(fw.segs(), "w1"); got != 2 {
		t.Fatalf("w1 retried past cap: %d (%v)", got, fw.segs())
	}
}

func countItem(items []string, target string) int {
	n := 0
	for _, item := range items {
		if item == target {
			n++
		}
	}
	return n
}

// lookup answers every title alike, keeping what it was asked.
type lookup struct {
	result danmaku.Result
	err    error
	mu     sync.Mutex
	asked  []string
}

func (l *lookup) Lookup(_ context.Context, title string, episode int) (danmaku.Result, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.asked = append(l.asked, fmt.Sprintf("%s/%d", title, episode))
	return l.result, l.err
}

func openWith(t *testing.T, src source.Source, look danmaku.Source) *stage {
	t.Helper()
	st := set(t, src, func(d *Deps) {
		if look != nil {
			d.Danmaku = look
		}
	})
	st.page.Open(source.Detail{Ref: filmRef, Title: "Edgerunners"}, season(5), 0, "")
	st.show(1440, 900, true)
	st.settle()
	return st
}

// TestCommentsComeFromTheBestPlace covers the order: the source's own timeline,
// then the lookup, then the reviews of the rule.
func TestCommentsComeFromTheBestPlace(t *testing.T) {
	own, found, review := []source.Danmaku{{At: 1, Text: "own"}}, []source.Danmaku{{At: 1, Text: "found"}}, []source.Danmaku{{Text: "review"}}
	ready := danmaku.Result{Reason: danmaku.ReasonReady, Items: found}
	for name, tc := range map[string]struct {
		src    func(*film) source.Source
		result danmaku.Result
		want   string
		looked int
	}{
		"own timeline":  {func(f *film) source.Source { return publishing{commenting{f, review, nil}, own} }, ready, "own", 0},
		"empty of own":  {func(f *film) source.Source { return publishing{commenting{f, review, nil}, nil} }, ready, "found", 1},
		"the lookup":    {func(f *film) source.Source { return commenting{f, review, nil} }, ready, "found", 1},
		"reviews alone": {func(f *film) source.Source { return commenting{f, review, nil} }, danmaku.Result{Reason: danmaku.ReasonNoMatch}, "review", 1},
	} {
		t.Run(name, func(t *testing.T) {
			look := &lookup{result: tc.result}
			st := openWith(t, tc.src(newFilm(t, season(5))), look)
			got := st.page.comments.Peek()
			if len(got.items) != 1 || got.items[0].Text != tc.want || got.why != commentReady {
				t.Fatalf("the layer has %+v", got)
			}
			if len(look.asked) != tc.looked {
				t.Fatalf("looked up %v", look.asked)
			}
			st.wantNot(english.DanmakuNoMatch(), "review")
		})
	}
}

func TestSelectLineKeepsCommentsLoaded(t *testing.T) {
	look := &lookup{result: danmaku.Result{Reason: danmaku.ReasonReady, Items: []source.Danmaku{{At: time.Second, Text: "kept"}}}}
	st := openWith(t, newFilm(t, season(5)), look)
	if len(look.asked) != 1 {
		t.Fatalf("initial lookups = %v, want 1", look.asked)
	}
	st.page.SelectLine("l1")
	st.settle()
	if len(look.asked) != 1 {
		t.Fatalf("switching line re-fetched comments: %v", look.asked)
	}
	if got := st.page.comments.Peek(); len(got.items) != 1 || got.items[0].Text != "kept" {
		t.Fatalf("comments after line switch = %+v", got)
	}
}

func TestAnEmptyLayerSaysWhy(t *testing.T) {
	for reason, want := range map[danmaku.Reason]string{danmaku.ReasonNoMatch: english.DanmakuNoMatch(),
		danmaku.ReasonNoEpisode: english.DanmakuNoEpisode(), danmaku.ReasonEmpty: english.DanmakuEmpty()} {
		openWith(t, newFilm(t, season(5)), &lookup{result: danmaku.Result{Reason: reason}}).lets(want)
	}
	openWith(t, newFilm(t, season(5)), &lookup{err: errors.New("offline")}).lets(english.DanmakuFailed())
	st := openWith(t, commenting{newFilm(t, season(5)), nil, &source.Error{Kind: source.ErrUnsupported}}, nil)
	st.lets(english.DanmakuUnsupported())
	st.click(english.DanmakuLabel())
	st.tt.Advance(time.Second)
	st.click(english.DanmakuEnable())
	st.tt.Advance(time.Second)
	st.wantNot(english.DanmakuUnsupported())
}

// lets waits out the opening and asks for a word.
func (st *stage) lets(word string) {
	st.t.Helper()
	st.pass(400*time.Millisecond, true)
	st.want(word)
}

func TestLookupIsAskedForTheEpisodesNumber(t *testing.T) {
	look := &lookup{result: danmaku.Result{Reason: danmaku.ReasonNoMatch}}
	st := openWith(t, newFilm(t, season(5)), look)
	st.page.SelectEpisode(3)
	st.settle()
	if !slices.Equal(look.asked, []string{"Edgerunners/1", "Edgerunners/4"}) {
		t.Fatalf("asked %v", look.asked)
	}
}

// lit is how many pixels of a band across the picture the layer changed.
func (st *stage) lit(from, to int) int {
	st.t.Helper()
	with := st.tt.Image()
	st.page.danmaku.Set(false)
	st.tt.Frame()
	without := st.tt.Image()
	st.page.danmaku.Set(true)
	st.tt.Frame()
	scale, n := with.Bounds().Dx()/1440, 0
	for y := from * scale; y < to*scale; y++ {
		for x := range with.Bounds().Dx() {
			r, g, b, _ := with.At(x, y).RGBA()
			r2, g2, b2, _ := without.At(x, y).RGBA()
			if max(r, r2)-min(r, r2)+max(g, g2)-min(g, g2)+max(b, b2)-min(b, b2) > 0x3000 {
				n++
			}
		}
	}
	return n
}

// TestCommentsCrossThePicture covers the painted layer: where its settings put
// it, moving with the picture and still with it.
func TestCommentsCrossThePicture(t *testing.T) {
	items := burst(40)
	st := openWith(t, commenting{newFilm(t, season(5)), items, nil}, nil)
	st.tt.SetReduceMotion(true)
	st.pass(2*time.Second, true)
	room := 900 - layerRest
	top, middle, foot := layerTop, layerTop+room/2, layerTop+room
	if st.lit(top, 100) == 0 {
		t.Fatal("no comment in the top band near the upper edge")
	}
	set := st.page.settings.Peek()
	set.Area = areaTop
	st.page.SetDanmakuSettings(set)
	st.tt.Frame()
	if st.lit(top, middle) == 0 {
		t.Fatal("the upper half is empty")
	}
	if n := st.lit(middle+10, foot); n != 0 {
		t.Fatalf("the upper half still lights %d pixels below it", n)
	}
	set.Area = areaBottom
	st.page.SetDanmakuSettings(set)
	st.tt.Frame()
	if n := st.lit(top, middle-10); n != 0 {
		t.Fatalf("the lower half still lights %d pixels above it", n)
	}
	if st.lit(middle, foot) == 0 {
		t.Fatal("the lower half is empty")
	}
	if !st.tt.FrameRequested() {
		t.Fatal("moving comments ask for no frame")
	}
	// The drops of the controls breathe on; without them only the comments move.
	st.pass(time.Second, true)
	if !st.tt.FrameRequested() {
		t.Fatal("comments stop where less motion is asked for, and cannot be read")
	}
	st.page.TogglePlay()
	st.pass(5*time.Second, false)
	if st.tt.FrameRequested() {
		t.Fatal("comments over a still picture go on asking for frames")
	}
}

func TestDanmakuSettingsPane(t *testing.T) {
	st := play(t, newFilm(t, season(1)), nil)
	p := st.page
	st.wantNot(english.DanmakuOpacity())
	st.click(english.DanmakuLabel())
	st.tt.Advance(time.Second)
	if !p.danmakuOpen.Peek() || !p.danmaku.Peek() {
		t.Fatalf("the button opened %v and comments %v", p.danmakuOpen.Peek(), p.danmaku.Peek())
	}
	st.want(english.DanmakuEnable(), english.DanmakuGroupDisplay(), english.DanmakuGroupFilter(), english.DanmakuAreaFull(), english.DanmakuAreaTop(),
		english.DanmakuAreaMiddle(), english.DanmakuAreaBottom(), english.DanmakuOpacity(), english.DanmakuSize(), english.DanmakuSpeed(),
		english.DanmakuLanes(), english.DanmakuBlockScroll(), english.DanmakuBlockTop(), english.DanmakuBlockBottom(), english.DanmakuBold(),
		english.DanmakuReset())
	if enable, display := st.find(english.DanmakuEnable()), st.find(english.DanmakuGroupDisplay()); enable.Y >= display.Y {
		t.Fatalf("the enable switch at %v is not above the display group at %v", enable, display)
	}
	// The switch at the top of the popover turns the layer off and on again.
	st.click(english.DanmakuEnable())
	if p.danmaku.Peek() || !p.danmakuOpen.Peek() {
		t.Fatalf("turn off: comments %v, popover %v", p.danmaku.Peek(), p.danmakuOpen.Peek())
	}
	st.click(english.DanmakuEnable())
	if !p.danmaku.Peek() {
		t.Fatal("the switch did not turn the comments back on")
	}
	st.click(english.DanmakuAreaBottom())
	st.click(english.DanmakuBold())
	for name, share := range map[string]float32{english.DanmakuOpacity(): 0.02, english.DanmakuLanes(): 0.98, english.DanmakuSize(): 0.98, english.DanmakuSpeed(): 0.98} {
		r := st.find(name)
		n, ok := st.tt.AccessByRole(ui.RoleSlider, name)
		if !ok {
			t.Fatalf("%q is no level (%v)", name, r)
		}
		at := ui.Point{X: n.Bounds.X + n.Bounds.W*share, Y: n.Bounds.Y + n.Bounds.H/2}
		st.tt.Drag(at, at)
	}
	got := p.settings.Peek()
	if got.Area != areaBottom || !got.Bold || got.Opacity > 0.2 || got.Lanes != 14 || got.Size != 30 || got.Speed > danmakuFastest+0.3 {
		t.Fatalf("the settings became %+v", got)
	}
	st.click(english.DanmakuReset())
	got = p.settings.Peek()
	if got != DefaultSettings() {
		t.Fatalf("reset left the settings %+v, want %+v", got, DefaultSettings())
	}
	if value := p.prefs.settings; value != DefaultSettings() {
		t.Fatalf("reset saved %+v, want %+v", value, DefaultSettings())
	}
	// The levels follow the reset and still change the settings afterwards.
	for name, share := range map[string]float32{english.DanmakuOpacity(): 0.02, english.DanmakuLanes(): 0.98} {
		n, ok := st.tt.AccessByRole(ui.RoleSlider, name)
		if !ok {
			t.Fatalf("%q is no level", name)
		}
		at := ui.Point{X: n.Bounds.X + n.Bounds.W*share, Y: n.Bounds.Y + n.Bounds.H/2}
		st.tt.Drag(at, at)
	}
	got = p.settings.Peek()
	if got.Opacity > 0.2 || got.Lanes != 14 {
		t.Fatalf("levels after reset and drag = %+v", got)
	}
	st.click(english.DanmakuReset())
	// What a switch hides, it shows again.
	for name, read := range map[string]func() bool{
		english.DanmakuBlockScroll(): func() bool { return p.settings.Peek().Scroll },
		english.DanmakuBlockTop():    func() bool { return p.settings.Peek().Top },
		english.DanmakuBlockBottom(): func() bool { return p.settings.Peek().Bottom },
	} {
		before := read()
		st.click(name)
		if read() == before {
			t.Fatalf("%q changed nothing", name)
		}
		st.click(name)
	}
	st.click(english.DanmakuLabel())
	st.tt.Advance(time.Second)
	st.wantNot(english.DanmakuOpacity())
	// Pressing the picture closes the pane and leaves it playing.
	st.click(english.DanmakuLabel())
	st.tt.Advance(time.Second)
	st.tt.ClickAt(ui.Point{X: 300, Y: 300})
	if p.danmakuOpen.Peek() || p.settingsOpen.Peek() || !p.playing.Peek() {
		t.Fatalf("open %v/%v, playing %v", p.danmakuOpen.Peek(), p.settingsOpen.Peek(), p.playing.Peek())
	}
	if strings.Contains(strings.Join(st.tt.Texts(), " "), "%!") {
		t.Fatal("a level is badly written")
	}
}

func TestDanmakuPopoverFitsWindowAndResizes(t *testing.T) {
	st := set(t, newFilm(t, season(1)), func(d *Deps) {
		d.Buttons = mygoButtons()
		d.Window = func() titlebar.Window { return nil }
	})
	st.page.Open(source.Detail{Ref: filmRef, Title: "Edgerunners", Year: 2026, Kind: source.Anime}, season(1), 0, "")
	st.show(1016, 508, true)
	st.settle()

	st.click(english.DanmakuLabel())
	st.tt.Advance(time.Second)

	headerBottom := float32(headY + barLine)
	for _, size := range [][2]float32{
		{1016, 508},
		{1512, 756},
		{1440, 900},
		{400, 400},
		{1016, 508},
	} {
		w, h := size[0], size[1]
		st.tt.Resize(w, h)
		st.tt.Advance(time.Second)

		pane, ok := st.tt.AccessByRole(ui.RoleGroup, english.DanmakuSettings())
		if !ok {
			t.Fatalf("at %vx%v: danmaku popover not found", w, h)
		}
		b := pane.Bounds
		edge := float32(edgeX)
		if w < design.Narrow {
			edge = design.NarrowGutter
		}
		wantW := min(float32(376), w-2*edge)
		if b.W < wantW-0.5 || b.W > wantW+0.5 {
			t.Fatalf("at %vx%v: popover width %v, want %v (bounds %v)", w, h, b.W, wantW, b)
		}
		if b.Y < headerBottom {
			t.Fatalf("at %vx%v: popover top %v overlaps header/window buttons (bottom %v)", w, h, b.Y, headerBottom)
		}
		if b.Y+b.H > h {
			t.Fatalf("at %vx%v: popover bottom %v overflows window height %v", w, h, b.Y+b.H, h)
		}
		if b.X < edge-0.5 || b.X+b.W > w-edge+0.5 {
			t.Fatalf("at %vx%v: popover horizontal bounds [%v, %v] exceed safe margins [%v, %v]", w, h, b.X, b.X+b.W, edge, w-edge)
		}
		// Ensure it does not overlap the minimize/maximize/close buttons.
		for _, btnLabel := range []string{english.MinimizeWindow(), english.MaximizeWindow(), english.CloseWindow()} {
			if btn, found := st.tt.AccessByRole(ui.RoleButton, btnLabel); found {
				if rectsOverlap(b, btn.Bounds) {
					t.Fatalf("at %vx%v: popover %v overlaps window button %q %v", w, h, b, btnLabel, btn.Bounds)
				}
			}
		}
	}

	// On the tall window, the full panel fits without needing to scroll.
	st.tt.Resize(1440, 900)
	st.tt.Advance(time.Second)
	enable := st.find(english.DanmakuEnable())
	reset := st.find(english.DanmakuReset())
	pane, _ := st.tt.AccessByRole(ui.RoleGroup, english.DanmakuSettings())
	if enable.Y < pane.Bounds.Y || reset.Y+reset.H > pane.Bounds.Y+pane.Bounds.H {
		t.Fatalf("at 1440x900: controls not fully inside popover %v (enable=%v reset=%v)", pane.Bounds, enable, reset)
	}

	// On the short window, scroll inside the popover to reach and click Reset.
	st.tt.Resize(1016, 508)
	st.tt.Advance(time.Second)
	pane, _ = st.tt.AccessByRole(ui.RoleGroup, english.DanmakuSettings())
	st.page.SetDanmakuSettings(Settings{Area: areaBottom, Opacity: 0.5, Size: 24, Speed: 80, Lanes: 6, Bold: true, Scroll: true, Top: true, Bottom: true})
	st.tt.Frame()
	if !st.tt.SurfaceScrollsAt(middle(pane.Bounds), -100) {
		t.Fatalf("at 1016x508: expected popover %v to be scrollable", pane.Bounds)
	}
	st.tt.Scroll(middle(pane.Bounds), 0, 1000)
	st.tt.Frame()
	reset = st.find(english.DanmakuReset())
	if reset.Y < pane.Bounds.Y || reset.Y+reset.H > pane.Bounds.Y+pane.Bounds.H {
		t.Fatalf("after scrolling down at 1016x508: reset %v not visible inside popover %v", reset, pane.Bounds)
	}
	st.click(english.DanmakuReset())
	if got := st.page.settings.Peek(); got != DefaultSettings() {
		t.Fatalf("after scrolling and clicking reset: got %+v, want %+v", got, DefaultSettings())
	}
}

func mygoButtons() mygo.WindowButtons {
	return mygo.WindowButtons{End: []string{"minimize", "maximize", "close"}}
}

func rectsOverlap(a, b ui.Rect) bool {
	return a.X < b.X+b.W && a.X+a.W > b.X && a.Y < b.Y+b.H && a.Y+a.H > b.Y
}
