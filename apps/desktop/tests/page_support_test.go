package tests

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/room"
	"luvia/apps/desktop/internal/shelf"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/locales"
)

var english = locales.In("en")

// stub is a source that answers what a test gives it, and that it cannot where
// it was given nothing. It remembers what it was asked.
type stub struct {
	home    func() (source.Home, error)
	list    func(source.ListQuery) (source.Page, error)
	updates func(source.Day) ([]source.Update, error)

	mu      sync.Mutex
	homes   int
	queries []source.ListQuery
	days    []int
}

func unsupported(op string) error {
	return &source.Error{Kind: source.ErrUnsupported, Source: "fake", Op: op}
}

func (f *stub) ID() string   { return "fake" }
func (f *stub) Name() string { return "Fake" }
func (f *stub) Home(context.Context) (source.Home, error) {
	f.mu.Lock()
	f.homes++
	f.mu.Unlock()
	if f.home == nil {
		return source.Home{}, unsupported("home")
	}
	return f.home()
}
func (f *stub) List(_ context.Context, q source.ListQuery) (source.Page, error) {
	f.mu.Lock()
	f.queries = append(f.queries, q)
	f.mu.Unlock()
	if f.list == nil {
		return source.Page{}, unsupported("list")
	}
	return f.list(q)
}
func (f *stub) Updates(_ context.Context, d source.Day) ([]source.Update, error) {
	f.mu.Lock()
	f.days = append(f.days, d.Weekday)
	f.mu.Unlock()
	if f.updates == nil {
		return nil, unsupported("updates")
	}
	return f.updates(d)
}
func (f *stub) Detail(context.Context, source.Ref) (source.Detail, error) {
	return source.Detail{}, unsupported("detail")
}
func (f *stub) Episodes(context.Context, source.Ref) ([]source.Episode, error) {
	return nil, unsupported("episodes")
}
func (f *stub) Resolve(context.Context, source.Episode, string) (source.Playback, error) {
	return source.Playback{}, unsupported("resolve")
}

func (f *stub) asked() []source.ListQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.queries)
}

func (f *stub) askedDays() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.days)
}

func (f *stub) homesAsked() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.homes
}

// stand is what the window around a page gives it: the pictures, the room, the
// viewer's library, and the main thread, here a queue the test empties itself.
type stand struct {
	t      *testing.T
	images *media.Loader
	room   *room.Room
	shelf  *shelf.Shelf
	run    chan func()
	// pictures are what the loader hands back, which settle runs.
	pictures chan func()
}

// offline answers no request: no test fetches a picture.
type offline struct{}

func (offline) RoundTrip(*http.Request) (*http.Response, error) { return nil, errors.New("offline") }

// newStand makes one whose library holds what kept puts into it.
func newStand(t *testing.T, kept ...func(*library.Store) error) *stand {
	t.Helper()
	disk, err := library.Open("")
	for _, keep := range kept {
		err = errors.Join(err, keep(disk))
	}
	if err != nil {
		t.Fatal(err)
	}
	st := &stand{t: t, shelf: shelf.New(disk), run: make(chan func(), 64), pictures: make(chan func(), 1024),
		images: media.New(t.TempDir(), media.Options{Client: &http.Client{Transport: offline{}}})}
	st.images.SetRunner(func(fn func()) { st.pictures <- fn })
	t.Cleanup(st.shelf.Close)
	return st
}

func (st *stand) Room() *room.Room { return st.room }
func (st *stand) Run(fn func())    { st.run <- fn }
func (st *stand) answer()          { st.t.Helper(); apply(st.t, st.run) }
func (st *stand) settle() {
	st.t.Helper()
	applyAll(st.t, st.run)
	for {
		select {
		case fn := <-st.pictures:
			fn()
		default:
			return
		}
	}
}
func (st *stand) follows(id string) bool {
	return ui.Untrack(func() bool { return st.shelf.Following(fakeRef(id)) })
}

// followed is a title kept since a day.
func followed(id, title string, at time.Time) func(*library.Store) error {
	return func(disk *library.Store) error {
		return disk.Follow(library.Follow{Media: fakeRef(id), Title: title, UpdatedAt: at})
	}
}

// halfway is an episode left in the middle.
func halfway(p library.Progress) func(*library.Store) error {
	return func(disk *library.Store) error { return disk.RecordProgress(p) }
}

// quiet fails when an answer reaches the page.
func (st *stand) quiet(why string) {
	st.t.Helper()
	select {
	case <-st.run:
		st.t.Fatal(why)
	case <-time.After(idleQueued):
	}
}

// open shows a page in a window of its own.
func (st *stand) open(view func(), width, height int) *ui.Tester {
	st.t.Helper()
	return st.openIn(view, width, height, true)
}

func (st *stand) openIn(view func(), width, height int, dark bool) *ui.Tester {
	st.t.Helper()
	tt := ui.NewTesterWith(func() {
		ui.Current().SetThemes(design.Themes())
		st.room = room.New(st.images)
		ground := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Font(design.Text))
		ground.Draw(func(p *ui.Painter, r ui.Rect) { p.Fill(r, st.room.Ground(p), 0) })
		st.room.Follow(ground)
		ground.Children(func() { ui.Box().Style(controls.Fill).Children(view) })
	}, float32(width), float32(height), ui.TesterOptions{Dark: dark})
	st.t.Cleanup(tt.Close)
	tt.SetLocale("en")
	tt.Frame()
	return tt
}

func fakeRef(id string) source.Ref { return source.Ref{Source: "fake", ID: id} }

// apply runs the next callback queued for the main thread, waiting for it.
func apply(t *testing.T, run chan func()) {
	t.Helper()
	select {
	case fn := <-run:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("the answer never came")
	}
}

// applyAll runs the callbacks queued for the main thread until none has come for
// a moment, and reports how many it ran. A callback often posts the next one from
// a goroutine of its own, so an empty queue right after one means nothing.
func applyAll(t *testing.T, run chan func()) int {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for ran := 0; ; ran++ {
		select {
		case fn := <-run:
			fn()
		case <-time.After(idleQueued):
			return ran
		case <-deadline:
			t.Fatal("the page's callbacks never settled")
		}
	}
}

// idleQueued is how long a queue stays empty before the callbacks are taken for
// settled.
const idleQueued = 50 * time.Millisecond

func click(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %q: %v", label, err)
	}
	tt.Frame()
}

// want fails unless the window says every text.
func want(t *testing.T, tt *ui.Tester, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if !tt.HasText(text) {
			t.Fatalf("missing %q in %v", text, tt.Texts())
		}
	}
}

// wantNot fails when the window says any of the texts.
func wantNot(t *testing.T, tt *ui.Tester, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if tt.HasText(text) {
			t.Fatalf("%q still shows in %v", text, tt.Texts())
		}
	}
}

func find(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("no %q in %v", label, tt.Texts())
	}
	return r
}

// pick chooses an option of a drop-down.
func pick(t *testing.T, tt *ui.Tester, menu, option string) {
	t.Helper()
	click(t, tt, menu)
	tt.Advance(time.Second)
	// The pane lies over the page, so its options come last.
	var node ui.AccessInfo
	for _, n := range tt.AccessAll() {
		if n.Name == option && n.Role != ui.RoleText {
			node = n
		}
	}
	if node.Name == "" {
		t.Fatalf("%q does not offer %q: %v", menu, option, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: node.Bounds.X + node.Bounds.W/2, Y: node.Bounds.Y + node.Bounds.H/2})
	tt.Advance(time.Second)
}

// titleStub is a source of one title.
type titleStub struct {
	stub
	id, name string
	err      error
	detail   source.Detail
	episodes []source.Episode
	playback source.Playback
	resolves atomic.Int32
}

func (f *titleStub) ID() string {
	if f.id == "" {
		return "fake"
	}
	return f.id
}

func (f *titleStub) Name() string {
	if f.name == "" {
		return "Fake Source"
	}
	return f.name
}

func (f *titleStub) Detail(context.Context, source.Ref) (source.Detail, error) {
	return f.detail, f.err
}

func (f *titleStub) Episodes(context.Context, source.Ref) ([]source.Episode, error) {
	return f.episodes, f.err
}

func (f *titleStub) Resolve(context.Context, source.Episode, string) (source.Playback, error) {
	f.resolves.Add(1)
	return f.playback, nil
}
