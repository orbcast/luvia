package search

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/source"
)

// fakeSource answers List from a per-keyword table and remembers every query,
// so a test can prove which keyword was asked and how often.
type fakeSource struct {
	mu      sync.Mutex
	answers map[string][]source.Card
	// errs makes a keyword fail; the rest answer normally.
	errs  map[string]error
	last  []source.ListQuery
	calls int
}

func (f *fakeSource) ID() string   { return "fake" }
func (f *fakeSource) Name() string { return "Fake" }

func (f *fakeSource) Home(context.Context) (source.Home, error) {
	return source.Home{}, &source.Error{Kind: source.ErrUnsupported, Source: "fake", Op: "home"}
}

func (f *fakeSource) List(_ context.Context, query source.ListQuery) (source.Page, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.last = append(f.last, query)
	if err, ok := f.errs[query.Keyword]; ok {
		return source.Page{}, err
	}
	return source.Page{Cards: f.answers[query.Keyword], Page: query.Page}, nil
}

func (f *fakeSource) Detail(context.Context, source.Ref) (source.Detail, error) {
	return source.Detail{}, &source.Error{Kind: source.ErrUnsupported, Source: "fake", Op: "detail"}
}

func (f *fakeSource) Episodes(context.Context, source.Ref) ([]source.Episode, error) {
	return nil, &source.Error{Kind: source.ErrUnsupported, Source: "fake", Op: "episodes"}
}

func (f *fakeSource) Resolve(context.Context, source.Episode, string) (source.Playback, error) {
	return source.Playback{}, &source.Error{Kind: source.ErrUnsupported, Source: "fake", Op: "resolve"}
}

func (f *fakeSource) Updates(context.Context, source.Day) ([]source.Update, error) {
	return nil, &source.Error{Kind: source.ErrUnsupported, Source: "fake", Op: "updates"}
}

// queries returns the keywords asked, in order.
func (f *fakeSource) queries() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.last))
	for _, query := range f.last {
		out = append(out, query.Keyword)
	}
	return out
}

// lastQuery returns the most recent query.
func (f *fakeSource) lastQuery() source.ListQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.last) == 0 {
		return source.ListQuery{}
	}
	return f.last[len(f.last)-1]
}

// fail makes keyword fail with err.
func (f *fakeSource) fail(keyword string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.errs == nil {
		f.errs = map[string]error{}
	}
	f.errs[keyword] = err
}

// heal lets keyword answer again.
func (f *fakeSource) heal(keyword string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.errs, keyword)
}

// gate holds a request until the test opens it, so a second search can start
// while the first is still in flight.
type gate struct {
	open     chan struct{}
	released bool
}

func newGate() *gate { return &gate{open: make(chan struct{})} }

func (g *gate) release() {
	if !g.released {
		g.released = true
		close(g.open)
	}
}

// gatedSource answers the keywords given to gate once the gate opens, and
// everything else at once.
type gatedSource struct {
	*fakeSource
	gates map[string]*gate
}

func (g *gatedSource) List(ctx context.Context, query source.ListQuery) (source.Page, error) {
	if held, ok := g.gates[query.Keyword]; ok {
		<-held.open
	}
	return g.fakeSource.List(ctx, query)
}

func movie(id, title string) source.Card {
	return source.Card{
		Ref: source.Ref{Source: "fake", ID: id}, Title: title, Kind: source.Movie,
		Year: 2021, Area: "US", Remarks: "4K",
	}
}

func series(id, title string) source.Card {
	return source.Card{
		Ref: source.Ref{Source: "fake", ID: id}, Title: title, Kind: source.Series,
		Year: 2022, Tags: []string{"updating"},
	}
}

// newPage builds a page whose main-thread callbacks are queued for the test to
// run on its own goroutine, mirroring the app's hand-off to the main thread so
// state is never written while a frame is building.
func newPage(t *testing.T, deps Deps) (*Page, chan func()) {
	t.Helper()
	queued := make(chan func(), 32)
	deps.Run = func(fn func()) { queued <- fn }
	if deps.Library == nil {
		store, err := library.Open("")
		if err != nil {
			t.Fatal(err)
		}
		deps.Library = store
	}
	page := New(deps)
	page.redraw = func() {}
	return page, queued
}

// wait runs the next queued main-thread callback, applying its state change.
func wait(t *testing.T, queued chan func()) {
	t.Helper()
	select {
	case fn := <-queued:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("the search answer never arrived")
	}
}

// render builds a tester over the page, applying the design theme the AppShell
// would, so the page draws with its real palette in tests too.
func render(page *Page, width, height int, dark bool) *ui.Tester {
	tt := ui.NewTesterWith(func(c *ui.Context) {
		theme := design.Theme(c.Theme())
		c.SetTheme(&theme)
		page.View(c)
	}, width, height, ui.TesterOptions{Dark: dark})
	tt.SetLocale("en")
	return tt
}

func TestSubmittingKeywordSearches(t *testing.T) {
	src := &fakeSource{answers: map[string][]source.Card{
		"dune": {movie("dune", "Dune"), series("severance", "Severance")},
	}}
	page, finished := newPage(t, Deps{Source: src})
	tt := render(page, 1100, 720, false)
	tt.Frame()

	page.Search("dune")
	tt.Frame()
	if !tt.HasText("Loading the library") {
		t.Fatalf("loading state missing in %v", tt.Texts())
	}
	wait(t, finished)
	tt.Frame()

	if query := src.lastQuery(); query.Keyword != "dune" || query.Page != 1 {
		t.Fatalf("query was %+v, want keyword dune on page 1", query)
	}
	// The unified result grid carries the plain-text filter tabs and the
	// titles without corner HD/4K chips.
	for _, want := range []string{"Dune", "Severance", "All", "Series", "Movies", "Updating"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %v", want, tt.Texts())
		}
	}
}

func TestTypingWithEnterRequestsTheKeyword(t *testing.T) {
	src := &fakeSource{answers: map[string][]source.Card{"dune": {movie("dune", "Dune")}}}
	page, finished := newPage(t, Deps{Source: src})
	// The page owns the debounce itself, and a test does not run a clock.
	page.redraw = func() {}
	tt := render(page, 1100, 720, false)
	tt.Frame()

	if err := tt.Click("Search"); err != nil {
		t.Fatalf("focus the box: %v", err)
	}
	tt.Type("dune")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	if got := src.queries(); len(got) == 0 || got[0] != "dune" {
		t.Fatalf("queries are %v, want dune from Enter", got)
	}
	// Enter submits at once; a pending debounce must not ask twice.
	page.stopDebounce()
	wait(t, finished)
	tt.Frame()
	if !tt.HasText("Dune") {
		t.Fatalf("result missing in %v", tt.Texts())
	}
}

func TestEmptySubmitAsksNothing(t *testing.T) {
	src := &fakeSource{}
	page, queued := newPage(t, Deps{Source: src})
	tt := render(page, 1100, 720, false)
	tt.Frame()

	page.Search("   ")
	page.Search("")
	select {
	case fn := <-queued:
		fn()
		t.Fatalf("an empty keyword asked the source: %v", src.queries())
	case <-time.After(100 * time.Millisecond):
	}
	tt.Frame()
	if got := src.queries(); len(got) != 0 {
		t.Fatalf("queries are %v, want none", got)
	}
	if page.submitted != "" || page.loading {
		t.Fatalf("empty submit left search %q loading %v", page.submitted, page.loading)
	}
	if _, ok := tt.Find("Search"); !ok {
		t.Fatalf("search input missing in %v", tt.Texts())
	}
}

func TestLateAnswerIsDropped(t *testing.T) {
	base := &fakeSource{answers: map[string][]source.Card{
		"dune":      {movie("dune", "Dune")},
		"severance": {series("severance", "Severance")},
	}}
	src := &gatedSource{fakeSource: base, gates: map[string]*gate{"dune": newGate()}}
	page, queued := newPage(t, Deps{Source: src})
	tt := render(page, 1100, 720, false)
	tt.Frame()

	page.Search("dune")
	page.Search("severance")
	// The second answer lands first, then the stale one.
	wait(t, queued)
	tt.Frame()
	src.gates["dune"].release()
	wait(t, queued)
	tt.Frame()

	if page.loading {
		t.Fatal("page is still loading")
	}
	if page.err != nil {
		t.Fatalf("page reports %v", page.err)
	}
	if !tt.HasText("Severance") {
		t.Fatalf("the newer answer is missing in %v", tt.Texts())
	}
	if tt.HasText("Dune") {
		t.Fatalf("the stale answer landed anyway: %v", tt.Texts())
	}
	if len(page.cards) != 1 || page.cards[0].ID != "severance" {
		t.Fatalf("cards are %+v, want only the newer answer", page.cards)
	}
}

func TestErrorShowsAndRetryRepeats(t *testing.T) {
	src := &fakeSource{answers: map[string][]source.Card{"dune": {movie("dune", "Dune")}}}
	src.fail("dune", errors.New("boom"))
	page, finished := newPage(t, Deps{Source: src})
	tt := render(page, 1100, 720, false)
	tt.Frame()

	page.Search("dune")
	wait(t, finished)
	tt.Frame()
	if !tt.HasText("This library could not load") || !tt.HasText("boom") || !tt.HasText("Retry") {
		t.Fatalf("error state missing in %v", tt.Texts())
	}

	before := len(src.queries())
	src.heal("dune")
	if err := tt.Click("Retry"); err != nil {
		t.Fatalf("click Retry: %v", err)
	}
	tt.Frame()
	wait(t, finished)
	tt.Frame()

	if got := src.queries(); len(got) != before+1 || got[len(got)-1] != "dune" {
		t.Fatalf("queries are %v, want dune asked again", got)
	}
	if page.err != nil {
		t.Fatalf("retry kept the error: %v", page.err)
	}
	if !tt.HasText("Dune") {
		t.Fatalf("retry did not load results in %v", tt.Texts())
	}
}

func TestHistoryChipRerunsKeyword(t *testing.T) {
	cards := map[string][]source.Card{
		"dune":      {movie("dune", "Dune")},
		"severance": {series("severance", "Severance")},
	}
	src := &fakeSource{answers: cards}
	page, finished := newPage(t, Deps{Source: src})
	tt := render(page, 1100, 720, false)
	tt.Frame()

	page.Search("dune")
	wait(t, finished)
	tt.Frame()
	page.Search("severance")
	wait(t, finished)
	tt.Frame()

	if len(page.history) != 2 || page.history[0].Keyword != "severance" || page.history[1].Keyword != "dune" {
		t.Fatalf("history is %v, want the newest keyword first", page.history)
	}
	if page.history[1].Count != 1 {
		t.Fatalf("history entry count for dune is %d, want 1", page.history[1].Count)
	}
	// Previous keyword appears inline on the right of the filter bar.
	if _, ok := tt.Find("dune"); !ok {
		t.Fatalf("history word %q missing in %v", "dune", tt.Texts())
	}

	before := len(src.queries())
	if err := tt.Click("dune"); err != nil {
		t.Fatalf("click history chip: %v", err)
	}
	tt.Frame()
	wait(t, finished)
	tt.Frame()

	if got := src.queries(); len(got) != before+1 || got[len(got)-1] != "dune" {
		t.Fatalf("queries are %v, want dune asked again", got)
	}
	if !tt.HasText("Dune") {
		t.Fatalf("chip did not run its search in %v", tt.Texts())
	}
	if page.keyword != "dune" || page.submitted != "dune" {
		t.Fatalf("box holds %q and answers %q, want dune", page.keyword, page.submitted)
	}
}

func TestHistoryKeepsEightKeywords(t *testing.T) {
	src := &fakeSource{}
	page, queued := newPage(t, Deps{Source: src})
	for i := 0; i < 12; i++ {
		page.Search(fmt.Sprintf("word %d", i))
		wait(t, queued)
	}
	if len(page.history) != historyLimit {
		t.Fatalf("history holds %d keywords, want %d", len(page.history), historyLimit)
	}
	if page.history[0].Keyword != "word 11" {
		t.Fatalf("history head is %q, want the newest keyword", page.history[0].Keyword)
	}
	// A repeated keyword moves to the head instead of appearing twice.
	page.Search("word 11")
	wait(t, queued)
	seen := map[string]int{}
	for _, entry := range page.history {
		seen[entry.Keyword]++
	}
	if seen["word 11"] != 1 || len(page.history) != historyLimit {
		t.Fatalf("history is %v, want one head entry of the repeated keyword", page.history)
	}
}

func TestBookmarkFollowsResult(t *testing.T) {
	src := &fakeSource{answers: map[string][]source.Card{"dune": {movie("dune", "Dune")}}}
	page, finished := newPage(t, Deps{Source: src})
	tt := render(page, 1100, 720, false)
	tt.Frame()
	page.Search("dune")
	wait(t, finished)
	tt.Frame()

	ref := source.Ref{Source: "fake", ID: "dune"}
	if page.isFollowing(ref) {
		t.Fatal("result starts followed")
	}
	// Unfollowed bookmark button stays hidden until the poster is hovered.
	if _, ok := tt.Find("Follow"); ok {
		t.Fatal("unfollowed bookmark button should be hidden before hover")
	}
	rect, ok := tt.Find("Dune")
	if !ok {
		t.Fatal("poster Dune not found")
	}
	tt.Move(rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.Frame()
	if err := tt.Click("Follow"); err != nil {
		t.Fatalf("click bookmark: %v", err)
	}
	tt.Frame()
	if !page.isFollowing(ref) {
		t.Fatal("bookmark did not follow the result")
	}
	// Once followed, the bookmark stays visible even after the pointer leaves.
	tt.Move(0, 0)
	tt.Frame()
	if err := tt.Click("Following"); err != nil {
		t.Fatalf("click bookmark again: %v", err)
	}
	tt.Frame()
	if page.isFollowing(ref) {
		t.Fatal("bookmark did not unfollow the result")
	}
}

func TestOpeningResultCallsDetail(t *testing.T) {
	src := &fakeSource{answers: map[string][]source.Card{"dune": {movie("dune", "Dune")}}}
	var opened []source.Ref
	page, finished := newPage(t, Deps{
		Source: src, OnDetail: func(ref source.Ref) { opened = append(opened, ref) },
	})
	tt := render(page, 1100, 720, false)
	tt.Frame()
	page.Search("dune")
	wait(t, finished)
	tt.Frame()

	if err := tt.Click("Dune"); err != nil {
		t.Fatalf("click result: %v", err)
	}
	if len(opened) != 1 || opened[0].ID != "dune" {
		t.Fatalf("detail opened for %v, want the result", opened)
	}
}

func TestClearingBoxKeepsAnsweredTitles(t *testing.T) {
	src := &fakeSource{answers: map[string][]source.Card{"dune": {movie("dune", "Dune")}}}
	page, finished := newPage(t, Deps{Source: src})
	tt := render(page, 1100, 720, false)
	tt.Frame()
	page.Search("dune")
	wait(t, finished)
	tt.Frame()

	page.Search("")
	tt.Frame()
	if !tt.HasText("Dune") {
		t.Fatalf("clearing the box blanked the results: %v", tt.Texts())
	}
	// Retry with nothing submitted asks the box again, not the old keyword.
	before := len(src.queries())
	page.Retry()
	select {
	case fn := <-finished:
		fn()
		t.Fatalf("retry with an empty box asked the source: %v", src.queries())
	case <-time.After(100 * time.Millisecond):
	}
	if got := src.queries(); len(got) != before {
		t.Fatalf("queries are %v, want no new one", got)
	}
}

func TestMissingSourceReportsAnError(t *testing.T) {
	page, queued := newPage(t, Deps{})
	tt := render(page, 1100, 720, false)
	tt.Frame()

	page.Search("dune")
	tt.Frame()
	if page.err == nil {
		t.Fatal("search without a source reported no error")
	}
	if !tt.HasText("Retry") {
		t.Fatalf("error state missing in %v", tt.Texts())
	}
	select {
	case fn := <-queued:
		fn()
		t.Fatalf("a missing source started a request")
	default:
	}
}

func TestNarrowLayoutDrawsResults(t *testing.T) {
	src := &fakeSource{answers: map[string][]source.Card{
		"dune": {movie("dune", "Dune"), series("severance", "Severance")},
	}}
	page, finished := newPage(t, Deps{Source: src})
	tt := render(page, 430, 820, true)
	tt.Frame()
	page.Search("dune")
	wait(t, finished)
	tt.Frame()

	if !tt.HasText("Dune") || !tt.HasText("Severance") {
		t.Fatalf("narrow layout lost results in %v", tt.Texts())
	}
	if _, ok := tt.Find("Search"); !ok {
		t.Fatalf("search box missing in %v", tt.Texts())
	}
}

func TestIdleKeepsRememberedKeywords(t *testing.T) {
	page, finished := newPage(t, Deps{Source: &fakeSource{}})
	tt := render(page, 1100, 720, true)
	tt.Frame()

	page.Search("dune")
	wait(t, finished)
	page.Search("")
	tt.Frame()

	// The box is empty again, so the page shows the recently searched section.
	if !tt.HasText("Recently searched") || !tt.HasText("dune") {
		t.Fatalf("idle state lost its remembered keyword in %v", tt.Texts())
	}
	if tt.HasText("No results for") {
		t.Fatalf("an empty box reported no results: %v", tt.Texts())
	}
}

func TestAnsweredTitleHighlightsTheKeyword(t *testing.T) {
	src := &fakeSource{answers: map[string][]source.Card{
		"Dune": {movie("part-two", "Dune: Part Two")},
	}}
	page, finished := newPage(t, Deps{Source: src})
	tt := render(page, 1100, 720, true)
	tt.Frame()
	page.Search("Dune")
	wait(t, finished)
	tt.Frame()

	// The match is drawn as its own run of text, so the accent can color it.
	var runs []string
	for _, text := range tt.Texts() {
		if text == "Dune" || strings.HasPrefix(text, ": Part Two") {
			runs = append(runs, text)
		}
	}
	if !strings.Contains(strings.Join(runs, "|"), "Dune|: Part Two") {
		t.Fatalf("the keyword is not its own run in %v", tt.Texts())
	}
}

func TestEmptyStateRetryAsksAgain(t *testing.T) {
	src := &fakeSource{answers: map[string][]source.Card{}}
	page, finished := newPage(t, Deps{Source: src})
	tt := render(page, 1100, 720, true)
	tt.Frame()
	page.Search("nothing")
	wait(t, finished)
	tt.Frame()

	if !tt.HasText("No results for") || !tt.HasText("nothing") {
		t.Fatalf("empty state missing in %v", tt.Texts())
	}
	before := len(src.queries())
	if err := tt.Click("Search again"); err != nil {
		t.Fatalf("clicking retry: %v", err)
	}
	wait(t, finished)
	if got := src.queries(); len(got) != before+1 || got[len(got)-1] != "nothing" {
		t.Fatalf("queries are %v, want nothing again", got)
	}
}

func TestShelvesFollowTheKindOrder(t *testing.T) {
	src := &fakeSource{answers: map[string][]source.Card{
		"dune": {
			{Ref: source.Ref{ID: "anime"}, Title: "Anime Hit", Kind: source.Anime},
			movie("movie", "Movie Hit"),
			{Ref: source.Ref{ID: "show"}, Title: "Show Hit", Kind: source.Series},
		},
	}}
	page, finished := newPage(t, Deps{Source: src})
	tt := render(page, 1100, 720, true)
	tt.Frame()
	page.Search("dune")
	wait(t, finished)
	tt.Frame()

	var order []string
	for _, text := range tt.Texts() {
		switch text {
		case "Series", "Movies", "Anime":
			if len(order) == 0 || order[len(order)-1] != text {
				order = append(order, text)
			}
		}
	}
	if strings.Join(order, ">") != "Series>Movies>Anime" {
		t.Fatalf("shelf order is %v, want Series, Movies, Anime", order)
	}
}

func TestGridFillsTheContentWidth(t *testing.T) {
	// A docked window still holds two columns, and neither falls under the
	// narrowest a poster may get.
	w, narrowGap, columns := gridFor(430 - design.NarrowGutter*2)
	if columns < 2 {
		t.Fatalf("narrow grid holds %d columns at %v wide posters", columns, w)
	}
	if w < narrowPoster {
		t.Fatalf("narrow grid's poster is %v wide, under %v", w, narrowPoster)
	}
	if narrowGap != posterGap {
		t.Fatalf("narrow grid's gap is %v, want %v", narrowGap, posterGap)
	}

	// A wide page fills its width: the columns and the gaps add up to the
	// content, so a full row ends where the shelf's head does.
	content := float32(1440 - design.PageInset - design.PageGutter)
	wide, wideGap, wideColumns := gridFor(content)
	if wideGap != posterGap {
		t.Fatalf("wide grid's gap is %v, want %v", wideGap, posterGap)
	}
	span := float32(wideColumns)*wide + float32(wideColumns-1)*wideGap
	// Columns divide the width evenly and each keeps half a unit of the
	// share back, so a full row lands on the page's right edge to within half
	// a unit per column. Anything more is a strip left at the edge.
	slack := float32(wideColumns) * 0.5
	if span > content || content-span > slack {
		t.Fatalf("wide grid spans %v of %v: a strip is left at the right", span, content)
	}
}

func TestClearedBoxLabelsTheLastResults(t *testing.T) {
	src := &fakeSource{answers: map[string][]source.Card{
		"dune": {movie("dune", "Dune")},
	}}
	page, finished := newPage(t, Deps{Source: src})
	tt := render(page, 1100, 720, true)
	tt.Frame()
	page.Search("dune")
	wait(t, finished)
	tt.Frame()

	if tt.HasText("Last search") {
		t.Fatalf("a running keyword's results carry a last-search head: %v", tt.Texts())
	}

	// Clear the box as the field's own button does: the keyword and the
	// submitted search part ways, and the view reads that as the last search.
	page.keyword = ""
	page.invalidate()
	tt.Frame()
	if !page.lastSearch() {
		t.Fatalf("cleared box is not read as the last search (submitted %q, box %q, %d cards)",
			page.submitted, page.keyword, len(page.cards))
	}
	if !tt.HasText("Last search") || !tt.HasText("Search again") {
		t.Fatalf("cleared box did not label the last results: %v", tt.Texts())
	}
	if tt.HasText("Search the catalog") || tt.HasText("browse the library") {
		t.Fatalf("the cleared page says two contradictory things: %v", tt.Texts())
	}

	before := len(src.queries())
	if err := tt.Click("Search again"); err != nil {
		t.Fatalf("clicking search again: %v", err)
	}
	wait(t, finished)
	tt.Frame()
	if got := src.queries(); len(got) != before+1 || got[len(got)-1] != "dune" {
		t.Fatalf("queries are %v, want dune again", got)
	}
	if page.lastSearch() || tt.HasText("Last search") {
		t.Fatalf("the head outlived the search it named: %v", tt.Texts())
	}
}

func TestEmptyStateNamesNoUnverifiedKeyword(t *testing.T) {
	src := &fakeSource{answers: map[string][]source.Card{
		"dune": {movie("dune", "Dune")},
	}}
	page, finished := newPage(t, Deps{Source: src})
	tt := render(page, 1100, 720, true)
	tt.Frame()
	page.Search("dune")
	wait(t, finished)
	page.Search("nothing")
	wait(t, finished)
	tt.Frame()

	if !tt.HasText("No results for") {
		t.Fatalf("empty state missing in %v", tt.Texts())
	}
	if !tt.HasText("Try a shorter title") {
		t.Fatalf("empty state has no hint: %v", tt.Texts())
	}
	for _, text := range tt.Texts() {
		if strings.Contains(text, "Try") {
			if strings.Contains(text, "dune") {
				t.Fatalf("hint names a keyword: %q", text)
			}
		}
	}
}

func TestEmptyStateBrowseActionAndHistoryCards(t *testing.T) {
	browsed := 0
	src := &fakeSource{answers: map[string][]source.Card{
		"dune": {movie("dune", "Dune")},
	}}
	page, finished := newPage(t, Deps{
		Source:          src,
		OnBrowseLibrary: func() { browsed++ },
	})
	tt := render(page, 1100, 720, true)
	tt.Frame()
	page.Search("dune")
	wait(t, finished)
	page.Search("missing")
	wait(t, finished)
	tt.Frame()

	if !tt.HasText("Recently searched") {
		t.Fatalf("empty state missing recently searched section in %v", tt.Texts())
	}
	if err := tt.Click("Go to Library"); err != nil {
		t.Fatalf("click Go to Library: %v", err)
	}
	if browsed != 1 {
		t.Fatalf("expected OnBrowseLibrary called once, got %d", browsed)
	}
}

func TestFilterTabsNarrowResults(t *testing.T) {
	src := &fakeSource{answers: map[string][]source.Card{
		"dune": {
			movie("movie-1", "Dune Movie"),
			series("series-1", "Dune Series"),
		},
	}}
	page, finished := newPage(t, Deps{Source: src})
	tt := render(page, 1100, 720, true)
	tt.Frame()
	page.Search("dune")
	wait(t, finished)
	tt.Frame()

	if !tt.HasText("Dune Movie") || !tt.HasText("Dune Series") {
		t.Fatalf("expected both results under All, got %v", tt.Texts())
	}
	if err := tt.Click("Series"); err != nil {
		t.Fatalf("click Series filter tab: %v", err)
	}
	wait(t, finished)
	tt.Frame()
	if query := src.lastQuery(); query.Keyword != "dune" || query.Kind != source.Series || query.Page != 1 {
		t.Fatalf("expected kind query for Series, got %+v", query)
	}
	if !tt.HasText("Dune Series") || tt.HasText("Dune Movie") {
		t.Fatalf("expected only series result under Series tab, got %v", tt.Texts())
	}
	if !tt.HasText("Movies") {
		t.Fatalf("expected Movies tab to remain visible while filtering Series, got %v", tt.Texts())
	}
}

func TestIdleShowsFollowingFromLibrary(t *testing.T) {
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Follow(library.Follow{
		Media: source.Ref{Source: "fake", ID: "followed-1"},
		Title: "Severance",
	}); err != nil {
		t.Fatal(err)
	}
	page, _ := newPage(t, Deps{Source: &fakeSource{}, Library: store})
	tt := render(page, 1100, 720, true)
	tt.Frame()
	if !tt.HasText("Following") || !tt.HasText("Severance") {
		t.Fatalf("idle state missing followed show in %v", tt.Texts())
	}
}

func TestSearchBoxClearsWindowControls(t *testing.T) {
	capsuleW := float32(design.WindowControlInset + 3*design.WindowControlWidth + 2*design.WindowControlGap + 2*design.WindowControlPadding)
	for _, width := range []float32{430, 720, 800, 960, 1100, 1440} {
		left, _ := margins(width)
		boxW := searchBoxWidthFor(width)
		offset := searchBoxOffset(width)
		boxRight := left + offset + boxW
		capsuleLeft := width - capsuleW
		top := searchTopInset(0, width)
		capsuleBottom := design.ChromeTop(0) + float32(design.WindowControlHeight+2*design.WindowControlPadding)
		if boxW <= 0 {
			t.Fatalf("width %v: invalid search box width %v", width, boxW)
		}
		if top < capsuleBottom && boxRight > capsuleLeft {
			t.Fatalf("width %v: search box right (%v) overlaps window controls left (%v) at top %v < %v",
				width, boxRight, capsuleLeft, top, capsuleBottom)
		}
	}
}

func TestInputClearButtonKeepsLastResults(t *testing.T) {
	src := &fakeSource{answers: map[string][]source.Card{
		"dune": {movie("dune", "Dune")},
	}}
	page, finished := newPage(t, Deps{Source: src})
	tt := render(page, 1100, 720, true)
	tt.Frame()

	page.Search("dune")
	wait(t, finished)
	tt.Frame()

	if err := tt.Click("Clear"); err != nil {
		t.Fatalf("click inline clear button: %v", err)
	}
	tt.Frame()
	if page.keyword != "" {
		t.Fatalf("expected empty keyword after clear, got %q", page.keyword)
	}
	if !tt.HasText("Last search") || !tt.HasText("Dune") {
		t.Fatalf("expected last results to stay labelled after clear, got %v", tt.Texts())
	}
}

type pagedSearchSource struct {
	mu      sync.Mutex
	queries []source.ListQuery
	pages   map[string]source.Page
	errs    map[string]error
}

func (p *pagedSearchSource) ID() string   { return "paged" }
func (p *pagedSearchSource) Name() string { return "Paged" }
func (p *pagedSearchSource) Home(context.Context) (source.Home, error) {
	return source.Home{}, &source.Error{Kind: source.ErrUnsupported, Source: "paged", Op: "home"}
}
func (p *pagedSearchSource) List(_ context.Context, query source.ListQuery) (source.Page, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.queries = append(p.queries, query)
	key := fmt.Sprintf("%s|%s|%d", query.Keyword, query.Kind, query.Page)
	if err, ok := p.errs[key]; ok {
		return source.Page{}, err
	}
	if page, ok := p.pages[key]; ok {
		return page, nil
	}
	return source.Page{Page: query.Page}, nil
}
func (p *pagedSearchSource) Detail(context.Context, source.Ref) (source.Detail, error) {
	return source.Detail{}, &source.Error{Kind: source.ErrUnsupported, Source: "paged", Op: "detail"}
}
func (p *pagedSearchSource) Episodes(context.Context, source.Ref) ([]source.Episode, error) {
	return nil, &source.Error{Kind: source.ErrUnsupported, Source: "paged", Op: "episodes"}
}
func (p *pagedSearchSource) Resolve(context.Context, source.Episode, string) (source.Playback, error) {
	return source.Playback{}, &source.Error{Kind: source.ErrUnsupported, Source: "paged", Op: "resolve"}
}
func (p *pagedSearchSource) Updates(context.Context, source.Day) ([]source.Update, error) {
	return nil, &source.Error{Kind: source.ErrUnsupported, Source: "paged", Op: "updates"}
}

func TestSearchPaginationLoadsMoreDedupsAndSortsNewestFirst(t *testing.T) {
	src := &pagedSearchSource{
		pages: map[string]source.Page{
			"go||1": {
				Cards: []source.Card{
					{Ref: source.Ref{Source: "paged", ID: "old"}, Title: "Old Show", Kind: source.Variety, Year: 2020},
					{Ref: source.Ref{Source: "paged", ID: "nodate"}, Title: "Undated Show", Kind: source.Variety, Year: 0},
					{Ref: source.Ref{Source: "paged", ID: "dup"}, Title: "Mid Show", Kind: source.Variety, Year: 2023},
				},
				Page:    1,
				HasMore: true,
			},
			"go||2": {
				Cards: []source.Card{
					{Ref: source.Ref{Source: "paged", ID: "dup"}, Title: "Mid Show", Kind: source.Variety, Year: 2023},
					{Ref: source.Ref{Source: "paged", ID: "new"}, Title: "Now Go S4", Kind: source.Variety, Year: 2026},
				},
				Page:    2,
				HasMore: false,
			},
		},
	}
	page, finished := newPage(t, Deps{Source: src})
	tt := render(page, 1100, 1400, true)
	tt.Frame()

	page.Search("go")
	wait(t, finished)
	tt.Frame()

	if page.cards[0].ID != "dup" || page.cards[1].ID != "old" || page.cards[2].ID != "nodate" {
		t.Fatalf("page 1 not sorted newest first (unknown last): %+v", page.cards)
	}
	if !tt.HasText("Load more") {
		t.Fatalf("expected Load more button when hasMore=true, got %v", tt.Texts())
	}

	if err := tt.Click("Load more"); err != nil {
		t.Fatalf("click Load more: %v", err)
	}
	wait(t, finished)
	tt.Frame()

	if len(page.cards) != 4 {
		t.Fatalf("expected 4 unique cards after page 2, got %d (%+v)", len(page.cards), page.cards)
	}
	if page.cards[0].ID != "new" || page.cards[1].ID != "dup" || page.cards[2].ID != "old" || page.cards[3].ID != "nodate" {
		t.Fatalf("merged cards not sorted newest first: %+v", page.cards)
	}
	if tt.HasText("Load more") {
		t.Fatalf("expected Load more button gone when hasMore=false, got %v", tt.Texts())
	}
}

func TestSearchPaginationErrorKeepsResultsAndRetries(t *testing.T) {
	src := &pagedSearchSource{
		pages: map[string]source.Page{
			"go||1": {
				Cards:   []source.Card{{Ref: source.Ref{Source: "paged", ID: "p1"}, Title: "First Show", Kind: source.Variety, Year: 2024}},
				Page:    1,
				HasMore: true,
			},
			"go||2": {
				Cards:   []source.Card{{Ref: source.Ref{Source: "paged", ID: "p2"}, Title: "Second Show", Kind: source.Variety, Year: 2026}},
				Page:    2,
				HasMore: false,
			},
		},
		errs: map[string]error{"go||2": errors.New("network blip")},
	}
	page, finished := newPage(t, Deps{Source: src})
	tt := render(page, 1100, 1400, true)
	tt.Frame()

	page.Search("go")
	wait(t, finished)
	tt.Frame()

	if err := tt.Click("Load more"); err != nil {
		t.Fatalf("click Load more: %v", err)
	}
	wait(t, finished)
	tt.Frame()

	if !tt.HasText("First Show") || !tt.HasText("network blip") || !tt.HasText("Retry") {
		t.Fatalf("expected page 1 kept with inline retry error, got %v", tt.Texts())
	}

	delete(src.errs, "go||2")
	if err := tt.Click("Retry"); err != nil {
		t.Fatalf("click inline Retry: %v", err)
	}
	wait(t, finished)
	tt.Frame()

	if !tt.HasText("Second Show") || page.cards[0].ID != "p2" {
		t.Fatalf("expected page 2 loaded and sorted newest first, got %+v", page.cards)
	}
}

func TestSearchGridRendersMoreThanTwoRows(t *testing.T) {
	cards := make([]source.Card, 0, 18)
	for i := 0; i < 18; i++ {
		cards = append(cards, source.Card{
			Ref:   source.Ref{Source: "fake", ID: fmt.Sprintf("id-%d", i)},
			Title: fmt.Sprintf("Show %02d", i+1),
			Kind:  source.Variety,
			Year:  2026 - (i % 5),
		})
	}
	src := &fakeSource{answers: map[string][]source.Card{"go": cards}}
	page, finished := newPage(t, Deps{Source: src})
	tt := render(page, 1100, 2200, true)
	tt.Frame()

	page.Search("go")
	wait(t, finished)
	tt.Frame()

	if !tt.HasText("Show 18") {
		t.Fatalf("expected all 18 cards rendered without 2-row truncation, got %v", tt.Texts())
	}
}

func TestSortByYearDescIsStableAndPutsUnknownLast(t *testing.T) {
	cards := []source.Card{
		{Ref: source.Ref{ID: "a"}, Year: 2024},
		{Ref: source.Ref{ID: "b"}, Year: 0},
		{Ref: source.Ref{ID: "c"}, Year: 2026},
		{Ref: source.Ref{ID: "d"}, Year: 2024},
		{Ref: source.Ref{ID: "e"}, Year: 2026},
	}
	got := sortByYearDesc(cards)
	want := []string{"c", "e", "a", "d", "b"}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("index %d: got %s, want %s (%+v)", i, got[i].ID, id, got)
		}
	}
}
