package tests

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/search"
	"luvia/apps/desktop/internal/source"
)

func film(id, title string) source.Card {
	return source.Card{Ref: fakeRef(id), Title: title, Kind: source.Movie, Year: 2021, Area: "US", Remarks: "4K"}
}

func show(id, title, remarks string) source.Card {
	return source.Card{Ref: fakeRef(id), Title: title, Kind: source.Series, Year: 2022, Remarks: remarks}
}

// finds answers each keyword with its cards, of the kind asked for.
func finds(cards map[string][]source.Card) func(source.ListQuery) (source.Page, error) {
	return func(q source.ListQuery) (source.Page, error) { return listOf(cards[q.Keyword]...)(q) }
}

type searching struct {
	*stand
	page *search.Page
	tt   *ui.Tester
}

func newSearch(st *stand, src source.Source, change func(*search.Deps), width, height int) *searching {
	st.t.Helper()
	deps := search.Deps{Source: src, Shelf: st.shelf, Images: st.images, Room: st.Room, Run: st.Run,
		Detail: func(source.Card) {}, Library: func() {}}
	if change != nil {
		change(&deps)
	}
	page := search.New(deps)
	st.t.Cleanup(page.Close)
	return &searching{st, page, st.open(page.View, width, height)}
}

// ask searches for a word and waits for the answer.
func (p *searching) ask(word string) {
	p.t.Helper()
	p.page.Search(word)
	p.arrive()
}

func (p *searching) arrive() {
	p.t.Helper()
	p.settle()
	p.tt.Advance(time.Second)
}

func words(queries []source.ListQuery) []string {
	var out []string
	for _, q := range queries {
		out = append(out, q.Keyword)
	}
	return out
}

func TestSearchAsksAndShowsWhatItFound(t *testing.T) {
	src := &stub{list: finds(map[string][]source.Card{"dune": {film("dune", "Dune"),
		show("severance", "Severance", "更新至第 9 集"), show("andor", "Andor", "全12集")}})}
	var opened source.Ref
	p := newSearch(newStand(t), src, func(d *search.Deps) { d.Detail = func(c source.Card) { opened = c.Ref } }, 1440, 900)
	p.page.Search("dune")
	p.tt.Frame()
	want(t, p.tt, english.LibraryLoading())
	p.arrive()
	if q := src.asked()[0]; q.Keyword != "dune" || q.Page != 1 || q.Kind != "" {
		t.Fatalf("asked %+v", q)
	}
	want(t, p.tt, "Severance", english.CategoryAll(), english.CategorySeries(), english.CategoryMovie(),
		english.EpisodesUpdating("9"), english.EpisodesComplete(12), english.SearchYearArea("2021", "US"))
	click(t, p.tt, "Severance")
	if opened != fakeRef("severance") {
		t.Fatalf("the cover opened %v", opened)
	}
}

func TestSearchWaitsForTypingToSettle(t *testing.T) {
	src := &stub{list: finds(map[string][]source.Card{"dune": {film("dune", "Dune")}})}
	p := newSearch(newStand(t), src, nil, 1440, 900)
	click(t, p.tt, english.Search())
	p.tt.Type("dun")
	p.tt.Type("e")
	apply(t, p.run) // the timer, once the typing has settled
	p.arrive()
	if got := words(src.asked()); !slices.Equal(got, []string{"dune"}) {
		t.Fatalf("typing asked %v, want the settled word once", got)
	}
	// Enter does not wait, and leaves no timer to ask twice.
	p.tt.Type("s")
	p.tt.Key(0, ui.KeyEnter)
	p.arrive()
	time.Sleep(600 * time.Millisecond)
	p.settle()
	if got := words(src.asked()); !slices.Equal(got, []string{"dune", "dunes"}) {
		t.Fatalf("Enter asked %v", got)
	}
}

func TestSearchOfNothingAsksNothing(t *testing.T) {
	src := &stub{}
	p := newSearch(newStand(t), src, nil, 1440, 900)
	p.page.Search("   ")
	p.page.Search("")
	p.quiet("a blank word was asked")
	wantNot(t, p.tt, english.LibraryLoading(), english.LibraryError())
}

func TestSearchDropsALateAnswer(t *testing.T) {
	held := make(chan struct{})
	src := &stub{}
	src.list = func(q source.ListQuery) (source.Page, error) {
		if q.Keyword == "dune" {
			<-held
		}
		return finds(map[string][]source.Card{"dune": {film("dune", "Arrakis")}, "sev": {show("s", "Severance", "")}})(q)
	}
	p := newSearch(newStand(t), src, nil, 1440, 900)
	p.page.Search("dune")
	p.ask("sev")
	close(held)
	p.arrive()
	want(t, p.tt, "Severance")
	wantNot(t, p.tt, "Arrakis")
}

func TestSearchFailsAndRetries(t *testing.T) {
	src := &stub{list: func(source.ListQuery) (source.Page, error) { return source.Page{}, errors.New("boom") }}
	p := newSearch(newStand(t), src, nil, 1440, 900)
	p.ask("dune")
	want(t, p.tt, english.LibraryError(), "boom")
	src.list = finds(map[string][]source.Card{"dune": {film("dune", "Arrakis")}})
	click(t, p.tt, english.Retry())
	p.arrive()
	want(t, p.tt, "Arrakis")
	wantNot(t, p.tt, "boom")

	bare := newSearch(newStand(t), nil, nil, 1440, 900)
	bare.page.Search("dune")
	bare.tt.Advance(time.Second)
	want(t, bare.tt, english.LibraryError(), english.Retry())
	bare.quiet("a source that is not there was asked")
}

func TestSearchRemembersTheSession(t *testing.T) {
	src := &stub{list: finds(map[string][]source.Card{"dune": {film("dune", "Arrakis")}, "sev": {show("s", "Severance", "")}})}
	p := newSearch(newStand(t), src, nil, 1440, 900)
	p.ask("dune")
	p.ask("sev")
	want(t, p.tt, english.SearchRecent())
	click(t, p.tt, "dune")
	p.arrive()
	if got := words(src.asked()); !slices.Equal(got, []string{"dune", "sev", "dune"}) {
		t.Fatalf("asked %v", got)
	}
	want(t, p.tt, "Arrakis")

	// Clearing the line goes back to the start, where the searches are stills.
	click(t, p.tt, english.SearchClearInput())
	p.tt.Advance(time.Second)
	want(t, p.tt, english.SearchRecentlySearched(), "dune", "sev", english.SearchTitles(1))
	wantNot(t, p.tt, "Arrakis")
	if !p.tt.Focused(english.Search()) {
		t.Fatal("clearing the line took the caret from it")
	}
	click(t, p.tt, "sev")
	p.arrive()
	want(t, p.tt, "Severance")
}

func TestSearchHistoryHasALimitAndNoRepeats(t *testing.T) {
	p := newSearch(newStand(t), &stub{list: listOf()}, nil, 2600, 900)
	for i := range 12 {
		p.ask(fmt.Sprintf("word %02d", i))
	}
	p.ask("word 11")
	p.page.Search("")
	p.tt.Advance(time.Second)
	seen := 0
	for _, n := range p.tt.AccessAll() {
		if n.Role == ui.RoleButton && len(n.Name) == 7 && n.Name[:5] == "word " {
			if seen++; seen == 1 && n.Name != "word 11" {
				t.Fatalf("the newest search is not first: %q", n.Name)
			}
		}
	}
	if seen == 0 || seen > 8 {
		t.Fatalf("%d searches are remembered, want 8 at most", seen)
	}
}

func TestSearchThatFoundNothing(t *testing.T) {
	src, browsed := &stub{list: finds(map[string][]source.Card{"dune": {film("dune", "Arrakis")}})}, 0
	p := newSearch(newStand(t), src, func(d *search.Deps) { d.Library = func() { browsed++ } }, 1440, 900)
	p.ask("dune")
	p.ask("missing")
	want(t, p.tt, english.SearchNoResults("missing"), english.SearchNoResultsHintAgain(), english.SearchRecentlySearched())
	click(t, p.tt, english.SearchBrowseLibraryAction())
	if browsed != 1 {
		t.Fatal("the button did not lead to the library")
	}
	click(t, p.tt, english.SearchSearchAgain())
	p.arrive()
	if got := words(src.asked()); !slices.Equal(got, []string{"dune", "missing", "missing"}) {
		t.Fatalf("asked %v", got)
	}
}

func TestSearchNarrowsToAKind(t *testing.T) {
	src := &stub{list: finds(map[string][]source.Card{"dune": {
		{Ref: fakeRef("a"), Title: "Dune Anime", Kind: source.Anime}, film("m", "Dune Film"), show("s", "Dune Series", "")}})}
	p := newSearch(newStand(t), src, nil, 1440, 900)
	p.ask("dune")
	kinds := func() []string {
		var out []string
		for _, n := range p.tt.AccessAll() {
			if n.Role == ui.RoleTab {
				out = append(out, n.Name)
			}
		}
		return out
	}
	order := []string{english.CategoryAll(), english.CategorySeries(), english.CategoryMovie(), english.CategoryAnime()}
	if got := kinds(); !slices.Equal(got, order) {
		t.Fatalf("the kinds are %v, want %v", got, order)
	}
	click(t, p.tt, english.CategorySeries())
	p.arrive()
	if q := src.asked()[1]; q.Kind != source.Series || q.Keyword != "dune" || q.Page != 1 {
		t.Fatalf("asked %+v", q)
	}
	want(t, p.tt, "s")
	covers := func(id string) bool { _, ok := p.tt.AccessByRole(ui.RoleButton, id); return ok }
	if !covers("Dune Series") || covers("Dune Film") {
		t.Fatalf("the series tab shows %v", p.tt.Texts())
	}
	if got := kinds(); !slices.Equal(got, order) {
		t.Fatalf("choosing a kind changed the choices to %v", got)
	}
}

func TestSearchLoadsFurtherPages(t *testing.T) {
	fail := true
	src := &stub{list: func(q source.ListQuery) (source.Page, error) {
		switch {
		case q.Page == 1:
			return source.Page{Cards: []source.Card{film("1", "First")}, Page: 1, HasMore: true}, nil
		case fail:
			return source.Page{}, errors.New("page two timed out")
		default:
			return source.Page{Cards: []source.Card{film("1", "First"), film("2", "Second")}, Page: 2}, nil
		}
	}}
	p := newSearch(newStand(t), src, nil, 1440, 900)
	p.ask("x")
	click(t, p.tt, english.LoadMore())
	p.arrive()
	want(t, p.tt, "First", "page two timed out")
	fail = false
	click(t, p.tt, english.Retry())
	p.arrive()
	want(t, p.tt, "First", "Second")
	wantNot(t, p.tt, english.LoadMore())
}

func TestSearchPutsTheNewestFirst(t *testing.T) {
	old, young := film("old", "Older"), film("new", "Newer")
	old.Year, young.Year = 1984, 2024
	p := newSearch(newStand(t), &stub{list: listOf(old, young)}, nil, 1440, 900)
	p.ask("x")
	if a, b := find(t, p.tt, "Newer"), find(t, p.tt, "Older"); a.X >= b.X {
		t.Fatalf("2024 at %v comes after 1984 at %v", a, b)
	}
}

func TestSearchMarksAndFollows(t *testing.T) {
	st := newStand(t, followed("kept", "Kept Show", aThursday))
	p := newSearch(st, &stub{list: listOf(film("two", "Dune: Part Two"))}, nil, 1440, 900)
	// The start lists what the viewer follows.
	want(t, p.tt, english.SearchFollowing(), "Kept Show")
	p.ask("Dune")
	r := find(t, p.tt, "Dune: Part Two")
	p.tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	p.tt.Advance(time.Second)
	click(t, p.tt, english.Follow())
	if !st.follows("two") {
		t.Fatal("the mark did not follow the result")
	}
	click(t, p.tt, english.Unfollow())
	if st.follows("two") {
		t.Fatal("the mark did not let the result go")
	}
}

func TestSearchFitsANarrowWindow(t *testing.T) {
	p := newSearch(newStand(t), &stub{list: listOf(film("dune", "Dune"), show("s", "Severance", ""))}, nil, 430, 820)
	p.ask("a rather long line that has to stay inside its window whatever is typed into it")
	for _, label := range []string{english.Search(), english.SearchClearInput(), "Dune", "Severance"} {
		if r := find(t, p.tt, label); r.X < 0 || r.X+r.W > 430 {
			t.Fatalf("%q leaves the window: %v", label, r)
		}
	}
}
