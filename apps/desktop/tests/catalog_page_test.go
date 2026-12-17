package tests

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/appshell"
	"luvia/apps/desktop/internal/catalog"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/source"
)

// catalogSource answers List with a small, category-filtered catalog and
// everything else as unsupported, so the resource library can be driven in a
// test without a network.
type catalogSource struct{ cards []source.Card }

func (s *catalogSource) ID() string   { return "fake" }
func (s *catalogSource) Name() string { return "Fake" }
func (s *catalogSource) Home(context.Context) (source.Home, error) {
	return source.Home{}, &source.Error{Kind: source.ErrUnsupported, Source: "fake", Op: "home"}
}
func (s *catalogSource) List(_ context.Context, q source.ListQuery) (source.Page, error) {
	found := make([]source.Card, 0, len(s.cards))
	for _, card := range s.cards {
		if q.Kind == "" || card.Kind == q.Kind {
			found = append(found, card)
		}
	}
	return source.Page{Cards: found, Page: 1}, nil
}
func (s *catalogSource) Detail(context.Context, source.Ref) (source.Detail, error) {
	return source.Detail{}, &source.Error{Kind: source.ErrUnsupported, Source: "fake", Op: "detail"}
}
func (s *catalogSource) Episodes(context.Context, source.Ref) ([]source.Episode, error) {
	return nil, &source.Error{Kind: source.ErrUnsupported, Source: "fake", Op: "episodes"}
}
func (s *catalogSource) Resolve(context.Context, source.Episode, string) (source.Playback, error) {
	return source.Playback{}, &source.Error{Kind: source.ErrUnsupported, Source: "fake", Op: "resolve"}
}
func (s *catalogSource) Updates(context.Context, source.Day) ([]source.Update, error) {
	return nil, &source.Error{Kind: source.ErrUnsupported, Source: "fake", Op: "updates"}
}

func catalogCards() []source.Card {
	return []source.Card{
		{Ref: source.Ref{Source: "fake", ID: "interstellar"}, Title: "Interstellar", Kind: source.Movie,
			Year: 2014, Area: "US", Tags: []string{"4K", "Sci-Fi"}, Remarks: "4K"},
		{Ref: source.Ref{Source: "fake", ID: "severance"}, Title: "Severance", Kind: source.Series,
			Year: 2022, Area: "US", Tags: []string{"Sci-Fi"}},
		{Ref: source.Ref{Source: "fake", ID: "spirited"}, Title: "Spirited Away", Kind: source.Anime,
			Year: 2001, Area: "JP"},
		{Ref: source.Ref{Source: "fake", ID: "minidrama"}, Title: "Mini Drama", Kind: source.Series,
			Year: 2025, Tags: []string{"short"}},
	}
}

// newCatalogPage wires a page whose main-thread callbacks are queued rather
// than run inline, so a test applies them itself on its own goroutine and the
// load never races a frame.
func newCatalogPage(t *testing.T) (*catalog.Page, *library.Store, chan func()) {
	t.Helper()
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	run := make(chan func(), 8)
	page := catalog.New(catalog.Deps{
		Source:  &catalogSource{cards: catalogCards()},
		Library: store,
		Run:     func(fn func()) { run <- fn },
	})
	return page, store, run
}

// apply runs the next queued main-thread callback, waiting for it if needed.
func apply(t *testing.T, run chan func()) {
	t.Helper()
	select {
	case fn := <-run:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("catalog callback never ran")
	}
}

// applyAll runs the callbacks queued for the page's own thread and reports how
// many it ran, counting only the run that was still going when the queue went
// quiet for a moment. A page callback often posts the next one from a goroutine
// of its own, so an empty queue right after one callback means nothing: a case
// that reads what the page built from an answer waits for the quiet, otherwise it
// draws a page that has not taken its player up yet.
func applyAll(t *testing.T, run chan func()) int {
	t.Helper()
	ran := 0
	deadline := time.Now().Add(5 * time.Second)
	for {
		select {
		case fn := <-run:
			fn()
			ran++
		case <-time.After(idleQueued):
			// Nothing came in for a whole quiet window: whatever the last
			// callback posted has either landed again or never will.
			return ran
		case <-time.After(time.Until(deadline)):
			t.Fatal("the page's callbacks never settled")
		}
	}
}

// idleQueued is how long a queue has to stay empty before the callbacks are
// taken for settled. It is a window, not a poll interval: the goroutine that
// posts the next callback has already been started by the one just run.
const idleQueued = 50 * time.Millisecond

func TestCatalogRendersAndFiltersCategories(t *testing.T) {
	page, _, run := newCatalogPage(t)
	page.Start()
	apply(t, run)

	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(c.Theme())
		c.SetTheme(&theme)
		page.View(c)
	}, 1100, 720)
	tt.SetLocale("en")
	tt.Frame()

	for _, text := range []string{"Library", "All", "Movies", "Series", "Anime", "Variety", "Shorts", "Interstellar", "Severance"} {
		if !tt.HasText(text) {
			t.Fatalf("missing %q in %v", text, tt.Texts())
		}
	}

	// The movie tab reloads and narrows the grid to films only.
	if err := tt.Click("Movies"); err != nil {
		t.Fatalf("movie tab: %v", err)
	}
	apply(t, run)
	tt.Frame()
	if !tt.HasText("Interstellar") {
		t.Fatalf("movie tab lost its film in %v", tt.Texts())
	}
	if tt.HasText("Severance") {
		t.Fatalf("movie tab still lists a series: %v", tt.Texts())
	}

	// The short-drama tab narrows the unfiltered listing by metadata.
	if err := tt.Click("Shorts"); err != nil {
		t.Fatalf("short tab: %v", err)
	}
	apply(t, run)
	tt.Frame()
	if !tt.HasText("Mini Drama") {
		t.Fatalf("short tab lost its title in %v", tt.Texts())
	}
	if tt.HasText("Interstellar") {
		t.Fatalf("short tab still lists a movie: %v", tt.Texts())
	}
}

// TestShellNavigatesToCatalog mirrors the window wiring: the resource library
// destination shows the catalog page while other destinations stay placeholders.
func TestShellNavigatesToCatalog(t *testing.T) {
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	run := make(chan func(), 8)
	page := catalog.New(catalog.Deps{
		Source:  &catalogSource{cards: catalogCards()},
		Library: store,
		Run:     func(fn func()) { run <- fn },
	})
	shell := appshell.New()
	shell.SetContent(func(c *ui.Context) ui.Element {
		if shell.Selected() == appshell.Library {
			return page.View(c)
		}
		return ui.Column(c).Fill().Background(c.Theme().Background)
	})
	tt := ui.NewTester(shell.View, 1100, 720)
	tt.SetLocale("en")
	tt.Frame()
	if err := tt.Click(appshell.Library.Label(english)); err != nil {
		t.Fatalf("library nav: %v", err)
	}
	apply(t, run)
	tt.Frame()
	if !tt.HasText("Interstellar") {
		t.Fatalf("library destination did not show the catalog in %v", tt.Texts())
	}
}

// TestCatalogLoadingAndNarrowLayout covers the spinner while a source answers
// and the docked layout that wraps the six category pills instead of clipping.
func TestCatalogLoadingAndNarrowLayout(t *testing.T) {
	page, _, run := newCatalogPage(t)
	page.Start()

	loading := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(ui.DarkTheme())
		c.SetTheme(&theme)
		page.View(c)
	}, 1100, 720)
	loading.SetLocale("en")
	loading.Frame()
	if !loading.HasText("Loading the library") {
		t.Fatalf("loading state missing its message in %v", loading.Texts())
	}
	apply(t, run)

	narrow := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(ui.DarkTheme())
		c.SetTheme(&theme)
		page.View(c)
	}, 430, 820)
	narrow.SetLocale("en")
	narrow.Frame()
	for _, label := range []string{"All", "Movies", "Series", "Anime", "Variety", "Shorts", "Interstellar"} {
		if !narrow.HasText(label) {
			t.Fatalf("narrow layout missing %q in %v", label, narrow.Texts())
		}
	}
}

// TestCatalogSwitchesToList covers the list layout the view toggle chooses.
func TestCatalogSwitchesToList(t *testing.T) {
	page, _, run := newCatalogPage(t)
	page.Start()
	apply(t, run)

	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(ui.DarkTheme())
		c.SetTheme(&theme)
		page.View(c)
	}, 1100, 720)
	tt.SetLocale("en")
	tt.Frame()

	if err := tt.Click("List view"); err != nil {
		t.Fatalf("list view: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Interstellar") {
		t.Fatalf("list layout lost its titles in %v", tt.Texts())
	}
}

type flakyCatalogSource struct {
	catalogSource
	fail bool
}

func (s *flakyCatalogSource) List(ctx context.Context, q source.ListQuery) (source.Page, error) {
	if s.fail {
		return source.Page{}, errors.New("upstream unavailable")
	}
	return s.catalogSource.List(ctx, q)
}

// TestCatalogNoSourceAndRetry covers the nil-source error state and recovery
// after a failed List call via Retry.
func TestCatalogNoSourceAndRetry(t *testing.T) {
	run := make(chan func(), 8)
	noSrc := catalog.New(catalog.Deps{Run: func(fn func()) { run <- fn }})
	ttNoSrc := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(c.Theme())
		c.SetTheme(&theme)
		noSrc.View(c)
	}, 1100, 720)
	ttNoSrc.SetLocale("en")
	ttNoSrc.Frame()
	if !ttNoSrc.HasText(english.Retry()) {
		t.Fatalf("nil source missing retry button in %v", ttNoSrc.Texts())
	}

	flaky := &flakyCatalogSource{catalogSource: catalogSource{cards: catalogCards()}, fail: true}
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	page := catalog.New(catalog.Deps{
		Source:  flaky,
		Library: store,
		Run:     func(fn func()) { run <- fn },
	})
	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(c.Theme())
		c.SetTheme(&theme)
		page.View(c)
	}, 1100, 720)
	tt.SetLocale("en")
	tt.Frame()
	apply(t, run)
	tt.Frame()
	if !tt.HasText(english.Retry()) {
		t.Fatalf("failed load missing retry button in %v", tt.Texts())
	}

	flaky.fail = false
	if err := tt.Click(english.Retry()); err != nil {
		t.Fatalf("click retry: %v", err)
	}
	apply(t, run)
	tt.Frame()
	if !tt.HasText("Interstellar") {
		t.Fatalf("retry did not load catalog in %v", tt.Texts())
	}
}

// TestCatalogFavoritesAndFilters covers switching between all titles and
// followed titles, plus opening a title via OnDetail.
func TestCatalogFavoritesAndFilters(t *testing.T) {
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Follow(library.Follow{
		Media: source.Ref{Source: "fake", ID: "interstellar"},
		Title: "Interstellar",
	}); err != nil {
		t.Fatal(err)
	}
	run := make(chan func(), 8)
	var opened source.Ref
	page := catalog.New(catalog.Deps{
		Source:   &catalogSource{cards: catalogCards()},
		Library:  store,
		Run:      func(fn func()) { run <- fn },
		OnDetail: func(ref source.Ref) { opened = ref },
	})
	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(c.Theme())
		c.SetTheme(&theme)
		page.View(c)
	}, 1100, 720)
	tt.SetLocale("en")
	tt.Frame()
	apply(t, run)
	tt.Frame()

	if err := tt.Click(english.FilterFavorites()); err != nil {
		t.Fatalf("click favorites: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Interstellar") {
		t.Fatalf("favorites lost followed title in %v", tt.Texts())
	}
	if tt.HasText("Severance") {
		t.Fatalf("favorites still lists unfollowed title in %v", tt.Texts())
	}

	if err := tt.Click("Interstellar"); err != nil {
		t.Fatalf("click card: %v", err)
	}
	if opened != (source.Ref{Source: "fake", ID: "interstellar"}) {
		t.Fatalf("OnDetail got %v, want fake:interstellar", opened)
	}

	if err := tt.Click(english.FilterAllTitles()); err != nil {
		t.Fatalf("click all titles: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Severance") {
		t.Fatalf("all titles did not restore Severance in %v", tt.Texts())
	}

	if err := tt.Click(english.FilterAllStatus()); err != nil {
		t.Fatalf("open status dropdown: %v", err)
	}
	tt.Frame()
	if err := tt.Click(english.StatusUpdating()); err != nil {
		t.Fatalf("pick updating status: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Severance") || tt.HasText("Interstellar") {
		t.Fatalf("updating status did not narrow to series in %v", tt.Texts())
	}

	if err := tt.Click(english.StatusUpdating()); err != nil {
		t.Fatalf("reopen status dropdown: %v", err)
	}
	tt.Frame()
	if err := tt.Click(english.StatusCompleted()); err != nil {
		t.Fatalf("pick completed status: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Interstellar") || tt.HasText("Severance") {
		t.Fatalf("completed status did not narrow to movies in %v", tt.Texts())
	}

	// Select type and sort dropdown options to verify client-side narrowing and sorting.
	if err := tt.Click(english.FilterAllTypes()); err != nil {
		t.Fatalf("open type dropdown: %v", err)
	}
	tt.Frame()
	if err := tt.Click(english.CategoryMovie()); err != nil {
		t.Fatalf("pick movie type: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Interstellar") || tt.HasText("Severance") {
		t.Fatalf("type filter did not narrow to movies in %v", tt.Texts())
	}

	if err := tt.Click(english.FilterDefaultSort()); err != nil {
		t.Fatalf("open sort dropdown: %v", err)
	}
	tt.Frame()
	if err := tt.Click(english.SortLatest()); err != nil {
		t.Fatalf("pick latest sort: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Interstellar") {
		t.Fatalf("latest sort lost title in %v", tt.Texts())
	}
}

// TestCatalogLongTitleDoesNotOverlapNextCard verifies that an overly long
// show title is constrained to its own card width and does not extend into the
// neighbouring card.
func TestCatalogLongTitleDoesNotOverlapNextCard(t *testing.T) {
	longTitle := "重生后小辣椒用空间搬空老公全家而且名字还特别特别长"
	nextTitle := "重生后我逆转了生死绝境"
	cards := []source.Card{
		{Ref: source.Ref{Source: "fake", ID: "1"}, Title: longTitle, Year: 2025, Kind: "series"},
		{Ref: source.Ref{Source: "fake", ID: "2"}, Title: nextTitle, Year: 2025, Kind: "series"},
	}
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	run := make(chan func(), 8)
	page := catalog.New(catalog.Deps{
		Source:  &catalogSource{cards: cards},
		Library: store,
		Run:     func(fn func()) { run <- fn },
	})
	page.Start()
	apply(t, run)

	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(ui.DarkTheme())
		c.SetTheme(&theme)
		page.View(c)
	}, 1100, 720)
	tt.SetLocale("en")
	tt.Frame()

	first, ok1 := tt.Find(longTitle)
	second, ok2 := tt.Find(nextTitle)
	if !ok1 || !ok2 {
		t.Fatalf("missing card titles: ok1=%v ok2=%v texts=%v", ok1, ok2, tt.Texts())
	}
	if first.X+first.W > second.X {
		t.Fatalf("long title overlaps next card: first=(x=%.1f,w=%.1f) second=(x=%.1f,w=%.1f)", first.X, first.W, second.X, second.W)
	}
	hasTooltip := false
	for _, acc := range tt.AccessAll() {
		if acc.Name == longTitle && acc.Description == longTitle {
			hasTooltip = true
			break
		}
	}
	if !hasTooltip {
		t.Fatalf("expected long title button to expose full title tooltip %q", longTitle)
	}
}

type pagedCatalogSource struct {
	catalogSource
	pages map[int]source.Page
	errs  map[int]error
	seen  []int
}

func (s *pagedCatalogSource) List(_ context.Context, q source.ListQuery) (source.Page, error) {
	page := q.Page
	if page < 1 {
		page = 1
	}
	s.seen = append(s.seen, page)
	if err := s.errs[page]; err != nil {
		return source.Page{}, err
	}
	return s.pages[page], nil
}

// TestCatalogLoadsMorePagesAndShowsLoadedCount covers pagination: while more
// pages remain, the header shows loaded count instead of a misleading total,
// Load more appends unique cards for page 2, and a failed page fetch can retry
// without losing already loaded cards.
func TestCatalogLoadsMorePagesAndShowsLoadedCount(t *testing.T) {
	card1 := source.Card{Ref: source.Ref{Source: "fake", ID: "1"}, Title: "First Show", Year: 2025, Kind: "series"}
	card2 := source.Card{Ref: source.Ref{Source: "fake", ID: "2"}, Title: "Second Show", Year: 2025, Kind: "series"}
	card3 := source.Card{Ref: source.Ref{Source: "fake", ID: "3"}, Title: "Third Show", Year: 2025, Kind: "series"}
	src := &pagedCatalogSource{
		pages: map[int]source.Page{
			1: {Cards: []source.Card{card1, card2}, Page: 1, HasMore: true},
			2: {Cards: []source.Card{card2, card3}, Page: 2, HasMore: false},
		},
		errs: map[int]error{
			2: errors.New("page 2 timeout"),
		},
	}
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	run := make(chan func(), 16)
	page := catalog.New(catalog.Deps{
		Source:  src,
		Library: store,
		Run:     func(fn func()) { run <- fn },
	})
	page.Start()
	apply(t, run)

	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(ui.DarkTheme())
		c.SetTheme(&theme)
		page.View(c)
	}, 1100, 720)
	tt.SetLocale("en")
	tt.Frame()

	if !tt.HasText(english.LibraryLoadedCount(2)) {
		t.Fatalf("expected loaded count %q while more pages remain in %v", english.LibraryLoadedCount(2), tt.Texts())
	}
	if slices.Contains(tt.Texts(), english.LibraryCount(2)) {
		t.Fatalf("header showed misleading total %q while hasMore=true in %v", english.LibraryCount(2), tt.Texts())
	}
	if err := tt.Click(english.LoadMore()); err != nil {
		t.Fatalf("click load more: %v", err)
	}
	apply(t, run)
	tt.Frame()

	if !tt.HasText("First Show") || !tt.HasText(english.Retry()) {
		t.Fatalf("expected existing cards preserved with Retry on page 2 failure in %v", tt.Texts())
	}
	delete(src.errs, 2)
	if err := tt.Click(english.Retry()); err != nil {
		t.Fatalf("click retry load more: %v", err)
	}
	apply(t, run)
	tt.Frame()

	if !tt.HasText("Third Show") {
		t.Fatalf("expected page 2 card appended in %v", tt.Texts())
	}
	if !tt.HasText(english.LibraryCount(3)) {
		t.Fatalf("expected final deduplicated count %q in %v", english.LibraryCount(3), tt.Texts())
	}
	if tt.HasText(english.LoadMore()) {
		t.Fatalf("load more button remained after hasMore became false in %v", tt.Texts())
	}
}

// TestCatalogVirtualizesOffscreenRows verifies that offscreen poster rows are
// skipped during rendering so loading dozens or hundreds of titles does not
// mount every card or thrash the image cache.
func TestCatalogVirtualizesOffscreenRows(t *testing.T) {
	cards := make([]source.Card, 60)
	for i := range cards {
		cards[i] = source.Card{
			Ref:   source.Ref{Source: "fake", ID: string(rune('a'+i%26)) + "-" + string(rune('0'+i/26))},
			Title: fmt.Sprintf("Show %02d", i+1),
			Year:  2025,
			Kind:  "series",
		}
	}
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	run := make(chan func(), 8)
	page := catalog.New(catalog.Deps{
		Source:  &catalogSource{cards: cards},
		Library: store,
		Run:     func(fn func()) { run <- fn },
	})
	page.Start()
	apply(t, run)

	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(ui.DarkTheme())
		c.SetTheme(&theme)
		page.View(c)
	}, 1100, 720)
	tt.SetLocale("en")
	tt.Frame()

	if !tt.HasText("Show 01") {
		t.Fatalf("expected top card to be mounted in %v", tt.Texts())
	}
	if tt.HasText("Show 60") {
		t.Fatalf("expected offscreen bottom card not to be mounted at scroll top")
	}

	tt.Scroll(550, 400, 0, 2500)
	tt.Frame()
	if !tt.HasText("Show 60") {
		t.Fatalf("expected bottom card to mount after scrolling down in %v", tt.Texts())
	}
	if tt.HasText("Show 01") {
		t.Fatalf("expected offscreen top card to unmount after scrolling down")
	}
}
