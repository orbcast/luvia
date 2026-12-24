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

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/danmaku"
	"luvia/apps/desktop/internal/source"
)

// burst are comments that all come at once.
func burst(n int) []source.Danmaku {
	out := make([]source.Danmaku, n)
	for i := range out {
		out[i] = source.Danmaku{At: time.Second + time.Duration(i)*time.Millisecond, Text: fmt.Sprintf("burst %02d", i)}
	}
	return out
}

func TestSeatsNeverShareARow(t *testing.T) {
	for _, rows := range []int{1, 2, 3, 5, 8, 14} {
		for _, only := range []func(*Settings){func(*Settings) {}, func(s *Settings) { s.Top, s.Bottom = false, false },
			func(s *Settings) { s.Scroll = false }} {
			set := DefaultSettings()
			only(&set)
			window := set.crossing()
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
				for _, before := range held[c.row] {
					if before.kind != kindScroll && c.entry-before.entry < window || c.entry == before.entry {
						t.Fatalf("%q and %q share row %d", before.text, c.text, c.row)
					}
				}
				held[c.row] = append(held[c.row], c)
			}
		}
	}
}

func TestSeatsFollowTheirMoments(t *testing.T) {
	items := []source.Danmaku{{At: time.Minute, Text: "late"}, {At: 5 * time.Second, Text: "early"}}
	set := DefaultSettings()
	got := seats(items, plan{settings: set, width: 1280, rows: 8})
	if len(got) != 2 || got[0].text != "early" || got[1].text != "late" {
		t.Fatalf("seated %+v", got)
	}
	// A comment is in the middle of its crossing at its moment.
	if want := 5*time.Second - set.crossing()/2; got[0].entry != want {
		t.Fatalf("enters at %v, want %v", got[0].entry, want)
	}
	if seats(items, plan{settings: set, width: 1280}) != nil || seats(nil, plan{settings: set, rows: 3}) != nil {
		t.Fatal("no rows or no comments still seat some")
	}
}

// TestSeatsSpreadReviews covers comments without a moment: one after another
// across the episode, not all at its start.
func TestSeatsSpreadReviews(t *testing.T) {
	items := []source.Danmaku{{Text: "first"}, {Text: "second"}, {Text: "third"}}
	got := seats(items, plan{settings: DefaultSettings(), width: 1280, rows: 8, length: 30 * time.Minute})
	if len(got) != 3 {
		t.Fatalf("seated %+v", got)
	}
	for i := 1; i < 3; i++ {
		if gap := got[i].entry - got[i-1].entry; gap != 10*time.Minute {
			t.Fatalf("review %d comes %v after the one before", i, gap)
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
	st.pass(2*time.Second, true)
	// Rows start at layerTop: the top band is 104 to 384, the bottom one below.
	const top, middle, foot = 104, 384, 664
	if st.lit(top, middle) == 0 {
		t.Fatal("no comment on the picture")
	}
	set := st.page.settings.Peek()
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
	st.tt.SetReduceMotion(true)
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
	if p.danmaku.Peek() || p.settingsOpen.Peek() {
		t.Fatal("the switch did not only turn the layer off")
	}
	st.click(english.DanmakuLabel())
	st.click(english.DanmakuPanelUnfold())
	st.tt.Advance(time.Second)
	st.want(english.DanmakuGroupDisplay(), english.DanmakuGroupFilter(), english.DanmakuAreaFull(), english.DanmakuAreaTop(),
		english.DanmakuAreaMiddle(), english.DanmakuAreaBottom(), english.DanmakuOpacity(), english.DanmakuSize(), english.DanmakuSpeed(),
		english.DanmakuLanes(), english.DanmakuBlockScroll(), english.DanmakuBlockTop(), english.DanmakuBlockBottom(), english.DanmakuBold())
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
	st.click(english.DanmakuPanelFold())
	st.tt.Advance(time.Second)
	st.wantNot(english.DanmakuOpacity())
	// Pressing the picture closes the pane and leaves it playing.
	st.click(english.DanmakuPanelUnfold())
	st.tt.Advance(time.Second)
	st.tt.ClickAt(ui.Point{X: 300, Y: 300})
	if p.settingsOpen.Peek() || !p.playing.Peek() {
		t.Fatalf("open %v, playing %v", p.settingsOpen.Peek(), p.playing.Peek())
	}
	if strings.Contains(strings.Join(st.tt.Texts(), " "), "%!") {
		t.Fatal("a level is badly written")
	}
}
