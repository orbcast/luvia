package player

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/gif"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/shelf"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/watchlog"
	"luvia/apps/desktop/locales"
)

var english = locales.In("en")

// film is a source of one title whose lines all answer with an address of
// their own. The zero hooks give it two lines of media.
type film struct {
	source.Source
	list  []source.Episode
	lines []source.Line
	base  string
	// resolve overrides what an episode and line answer.
	resolve func(source.Episode, string) (source.Playback, error)

	mu    sync.Mutex
	asked []string
}

var filmRef = source.Ref{Source: "fake", ID: "d1"}

func (*film) ID() string   { return "fake" }
func (*film) Name() string { return "Fake Source" }

func (f *film) Resolve(_ context.Context, e source.Episode, line string) (source.Playback, error) {
	f.mu.Lock()
	f.asked = append(f.asked, e.ID+"/"+line)
	f.mu.Unlock()
	if f.resolve != nil {
		return f.resolve(e, line)
	}
	return f.on(line), nil
}

func (f *film) on(line string) source.Playback {
	chosen := f.lines[0]
	for _, l := range f.lines {
		if l.ID == line {
			chosen = l
		}
	}
	return source.Playback{URL: f.base + "/" + chosen.ID + ".mp4", Line: chosen, Lines: slices.Clone(f.lines)}
}

func (f *film) resolved() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked)
}

// serve answers every path with the opening of an mp4, but /poster with that
// of a JPEG.
func serve(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/poster") {
			_, _ = w.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00})
			return
		}
		_, _ = w.Write(isoHead)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func season(n int) []source.Episode {
	list := make([]source.Episode, n)
	for i := range list {
		no := strconv.Itoa(i + 1)
		list[i] = source.Episode{Media: filmRef, ID: "ep-" + no, Number: i + 1, Title: "Episode " + no}
	}
	return list
}

func called(names ...string) []source.Episode {
	list := make([]source.Episode, len(names))
	for i, name := range names {
		list[i] = source.Episode{Media: filmRef, ID: "ep-" + strconv.Itoa(i+1), Title: name}
	}
	return list
}

func newFilm(t *testing.T, list []source.Episode) *film {
	return &film{list: list, base: serve(t), lines: []source.Line{{ID: "l1", Label: "Line 1"}, {ID: "l2", Label: "Line 2"}}}
}

// clip is a still of w by h, ten minutes long, the whole of it one colour but
// for a white first and last row.
func clip(t *testing.T, w, h int) *ui.VideoPlayer {
	t.Helper()
	frame := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{color.RGBA{200, 60, 40, 255}, color.White})
	for x := range w {
		frame.SetColorIndex(x, 0, 1)
		frame.SetColorIndex(x, h-1, 1)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, &gif.GIF{Image: []*image.Paletted{frame}, Delay: []int{60_000}, Disposal: []byte{gif.DisposalNone},
		Config: image.Config{Width: w, Height: h}}); err != nil {
		t.Fatal(err)
	}
	decoder, err := ui.NewGIFDecoder(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	v, err := ui.NewVideoPlayer(decoder)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(v.Close)
	return v.SetLoop(true)
}

// stage is a player in a window, with its main thread, its clock and the
// picture's place in the test's hands.
type stage struct {
	t     *testing.T
	page  *Page
	tt    *ui.Tester
	run   chan func()
	pos   time.Duration
	backs int
	full  []bool
	// opened are the addresses the engine was given.
	mu     sync.Mutex
	opened []string
}

// set prepares a player over src without opening anything.
func set(t *testing.T, src source.Source, change func(*Deps)) *stage {
	t.Helper()
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	st := &stage{t: t, run: make(chan func(), 64)}
	deps := Deps{Source: src, Shelf: shelf.New(store), Watch: watchlog.Open(""), Run: func(fn func()) { st.run <- fn },
		Back: func() { st.backs++ }, SetFullScreen: func(on bool) { st.full = append(st.full, on) },
		OpenVideo: func(url string) (*ui.VideoPlayer, error) {
			st.mu.Lock()
			defer st.mu.Unlock()
			st.opened = append(st.opened, url)
			return clip(t, 32, 18), nil
		}}
	if change != nil {
		change(&deps)
	}
	t.Cleanup(deps.Shelf.Close)
	st.page = New(deps)
	st.page.now = func() time.Time {
		if st.tt == nil {
			return time.Unix(1_000_000, 0)
		}
		return st.tt.Now()
	}
	st.page.playhead = func() time.Duration { return st.pos }
	return st
}

// play opens src's first episode in a window and settles.
func play(t *testing.T, src *film, change func(*Deps)) *stage {
	t.Helper()
	st := set(t, src, change)
	st.page.Open(source.Detail{Ref: filmRef, Title: "Edgerunners", Year: 2026, Kind: source.Anime}, src.list, 0, "")
	st.show(1440, 900, true)
	st.settle()
	return st
}

func (st *stage) show(width, height float32, dark bool) {
	st.t.Helper()
	tt := ui.NewTesterWith(func() {
		ui.Current().SetThemes(design.Themes())
		st.page.View()
	}, width, height, ui.TesterOptions{Dark: dark})
	st.t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	st.tt = tt
}

// settle runs what the page's own goroutines hand back, until none comes.
func (st *stage) settle() {
	st.t.Helper()
	for deadline := time.After(10 * time.Second); ; {
		select {
		case fn := <-st.run:
			fn()
		case <-time.After(60 * time.Millisecond):
			if st.tt != nil {
				st.tt.Frame()
			}
			return
		case <-deadline:
			st.t.Fatal("the page's callbacks never settled")
		}
	}
}

// pass lets d go by, the picture moving with it when it moves.
func (st *stage) pass(d time.Duration, moves bool) {
	st.t.Helper()
	for end := st.tt.Now().Add(d); st.tt.Now().Before(end); {
		before := st.tt.Now()
		// A frame takes its own while on top of the step.
		st.tt.Advance(min(end.Sub(before), 80*time.Millisecond))
		if step := st.tt.Now().Sub(before); moves {
			st.pos += step
		}
	}
}

func (st *stage) click(label string) {
	st.t.Helper()
	if err := st.tt.Click(label); err != nil {
		st.t.Fatalf("click %q: %v", label, err)
	}
	st.tt.Frame()
}

func (st *stage) want(texts ...string) {
	st.t.Helper()
	for _, text := range texts {
		if !st.tt.HasText(text) {
			st.t.Fatalf("missing %q in %v", text, st.tt.Texts())
		}
	}
}

func (st *stage) wantNot(texts ...string) {
	st.t.Helper()
	for _, text := range texts {
		if st.tt.HasText(text) {
			st.t.Fatalf("%q shows in %v", text, st.tt.Texts())
		}
	}
}

func (st *stage) find(label string) ui.Rect {
	st.t.Helper()
	r, ok := st.tt.Find(label)
	if !ok {
		st.t.Fatalf("no %q in %v", label, st.tt.Texts())
	}
	return r
}

func middle(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2} }
