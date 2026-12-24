package tests

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/catalog"
	"luvia/apps/desktop/internal/source"
)

func catalogCards() []source.Card {
	return []source.Card{
		{Ref: fakeRef("interstellar"), Title: "Interstellar", Kind: source.Movie, Year: 2014, Area: "US", Tags: []string{"4K", "Sci-Fi"}, Remarks: "4K"},
		{Ref: fakeRef("severance"), Title: "Severance", Kind: source.Series, Year: 2022, Area: "US", Tags: []string{"Sci-Fi"}},
		{Ref: fakeRef("spirited"), Title: "Spirited Away", Kind: source.Anime, Year: 2001, Area: "JP"},
		{Ref: fakeRef("mini"), Title: "Mini Drama", Kind: source.Series, Year: 2025, Tags: []string{"short"}},
	}
}

// listOf answers with the cards of the kind asked for.
func listOf(cards ...source.Card) func(source.ListQuery) (source.Page, error) {
	return func(q source.ListQuery) (source.Page, error) {
		kept := slices.DeleteFunc(slices.Clone(cards), func(c source.Card) bool { return q.Kind != "" && c.Kind != q.Kind })
		return source.Page{Cards: kept, Page: 1}, nil
	}
}

func catalogPage(st *stand, src source.Source, open func(source.Card), width, height int) *ui.Tester {
	st.t.Helper()
	if open == nil {
		open = func(source.Card) {}
	}
	page := catalog.New(catalog.Deps{Source: src, Shelf: st.shelf, Images: st.images, Room: st.Room, Run: st.Run, Detail: open})
	st.t.Cleanup(page.Close)
	tt := st.open(page.View, width, height)
	st.settle()
	tt.Advance(time.Second)
	return tt
}

func TestCatalogShowsTheLibrary(t *testing.T) {
	src := &stub{list: listOf(catalogCards()...)}
	var opened source.Ref
	tt := catalogPage(newStand(t), src, func(c source.Card) { opened = c.Ref }, 1440, 900)
	want(t, tt, english.Library(), english.CategoryAll(), english.CategoryMovie(), english.CategorySeries(), english.CategoryAnime(),
		english.CategoryVariety(), english.CategoryShort(), english.FilterAllTitles(), english.FilterFavorites(),
		english.FilterAllTypes(), english.FilterAllStatus(), english.FilterDefaultSort(),
		"Interstellar", "Severance", "4K", "1080P", english.StatusCompleted(), english.StatusUpdating())
	if got := src.asked(); len(got) != 1 || got[0].Page != 1 || got[0].Kind != "" {
		t.Fatalf("asked %+v, want the first page of all", got)
	}
	click(t, tt, "Interstellar")
	if opened != fakeRef("interstellar") {
		t.Fatalf("the cover opened %v", opened)
	}
}

func TestCatalogAtRestDrawsNothing(t *testing.T) {
	tt := catalogPage(newStand(t), &stub{list: listOf(catalogCards()...)}, nil, 1440, 900)
	tt.Advance(time.Second)
	if tt.FrameRequested() {
		t.Fatal("a wall of covers at rest asks for frames")
	}
}

func TestCatalogCategoriesAskTheSource(t *testing.T) {
	st, src := newStand(t), &stub{list: listOf(catalogCards()...)}
	tt := catalogPage(st, src, nil, 1440, 900)
	choose := func(category string) source.ListQuery {
		t.Helper()
		click(t, tt, category)
		st.settle()
		tt.Advance(time.Second)
		asked := src.asked()
		return asked[len(asked)-1]
	}
	if q := choose(english.CategoryMovie()); q.Kind != source.Movie || len(src.asked()) != 2 {
		t.Fatalf("asked %+v for films", q)
	}
	want(t, tt, "Interstellar")
	wantNot(t, tt, "Severance")
	// No source knows a short drama by its kind; the page tells it itself.
	if q := choose(english.CategoryShort()); q.Kind != "" {
		t.Fatalf("asked %+v for shorts", q)
	}
	want(t, tt, "Mini Drama")
	wantNot(t, tt, "Interstellar", "Severance")
}

func TestCatalogFilters(t *testing.T) {
	st := newStand(t, followed("interstellar", "Interstellar", aThursday))
	tt := catalogPage(st, &stub{list: listOf(catalogCards()...)}, nil, 1440, 1400)
	click(t, tt, english.FilterFavorites())
	tt.Advance(time.Second)
	want(t, tt, "Interstellar")
	wantNot(t, tt, "Severance")
	click(t, tt, english.FilterAllTitles())
	tt.Advance(time.Second)

	pick(t, tt, english.FieldStatus(), english.StatusUpdating())
	want(t, tt, "Severance")
	wantNot(t, tt, "Interstellar")
	pick(t, tt, english.FieldStatus(), english.StatusCompleted())
	want(t, tt, "Interstellar")
	wantNot(t, tt, "Severance")
	pick(t, tt, english.FieldStatus(), english.FilterAllStatus())
	pick(t, tt, english.FieldType(), english.CategoryAnime())
	want(t, tt, "Spirited Away")
	wantNot(t, tt, "Interstellar")
	pick(t, tt, english.FieldType(), english.FilterAllTypes())

	// The newest year comes first.
	pick(t, tt, english.SortLabel(), english.SortLatest())
	newest, oldest := find(t, tt, "Mini Drama"), find(t, tt, "Spirited Away")
	if newest.Y > oldest.Y || newest.Y == oldest.Y && newest.X > oldest.X {
		t.Fatalf("2025 at %v comes after 2001 at %v", newest, oldest)
	}
}

func TestCatalogAsAList(t *testing.T) {
	st := newStand(t)
	var opened source.Ref
	tt := catalogPage(st, &stub{list: listOf(catalogCards()...)}, func(c source.Card) { opened = c.Ref }, 1440, 900)
	click(t, tt, english.ListView())
	tt.Advance(time.Second)
	first, second := find(t, tt, "Interstellar"), find(t, tt, "Severance")
	if first.X != second.X || second.Y-first.Y != 112 {
		t.Fatalf("the rows are not 112 apart: %v, %v", first, second)
	}
	click(t, tt, english.Follow())
	if !st.follows("interstellar") {
		t.Fatal("the row's mark did not follow its title")
	}
	click(t, tt, "Severance")
	if opened != fakeRef("severance") {
		t.Fatalf("the row opened %v", opened)
	}
	click(t, tt, english.GridView())
	tt.Advance(time.Second)
	if a, b := find(t, tt, "Interstellar"), find(t, tt, "Severance"); a.Y != b.Y {
		t.Fatal("the covers did not come back")
	}
}

func TestCatalogWaitsFailsAndRetries(t *testing.T) {
	st, src := newStand(t), &stub{}
	page := catalog.New(catalog.Deps{Source: src, Shelf: st.shelf, Images: st.images, Room: st.Room, Run: st.Run, Detail: func(source.Card) {}})
	src.list = func(source.ListQuery) (source.Page, error) { return source.Page{}, errors.New("boom") }
	tt := st.open(page.View, 1100, 720)
	want(t, tt, english.LibraryLoading())
	st.settle()
	tt.Advance(time.Second)
	want(t, tt, english.LibraryError(), "boom")
	src.list = listOf(catalogCards()...)
	click(t, tt, english.Retry())
	st.settle()
	tt.Advance(time.Second)
	want(t, tt, "Interstellar")
	wantNot(t, tt, "boom")
}

func TestCatalogWithoutTitlesOrSource(t *testing.T) {
	want(t, catalogPage(newStand(t), &stub{list: listOf()}, nil, 1100, 720), english.LibraryEmpty())
	want(t, catalogPage(newStand(t), nil, nil, 1100, 720), english.LibraryError(), english.Retry())
}

func TestCatalogFitsANarrowWindow(t *testing.T) {
	for _, width := range []int{400, 430, 760} {
		tt := catalogPage(newStand(t), &stub{list: listOf(catalogCards()...)}, nil, width, 820)
		for _, label := range []string{english.CategoryAll(), english.CategoryShort(), english.FilterFavorites(), english.FieldType(),
			english.SortLabel(), english.ListView(), "Interstellar"} {
			if r := find(t, tt, label); r.X < 0 || r.X+r.W > float32(width) {
				t.Fatalf("at %d, %q leaves the window: %v", width, label, r)
			}
		}
	}
}

func TestCatalogKeepsALongTitleInItsColumn(t *testing.T) {
	long, next := "重生后小辣椒用空间搬空老公全家而且名字还特别特别长", "重生后我逆转了生死绝境"
	tt := catalogPage(newStand(t), &stub{list: listOf(source.Card{Ref: fakeRef("1"), Title: long, Kind: source.Series},
		source.Card{Ref: fakeRef("2"), Title: next, Kind: source.Series})}, nil, 1100, 720)
	if a, b := find(t, tt, long), find(t, tt, next); a.X+a.W > b.X {
		t.Fatalf("the long title %v runs into the next %v", a, b)
	}
}

func TestCatalogLoadsFurtherPages(t *testing.T) {
	show := func(n string) source.Card {
		return source.Card{Ref: fakeRef(n), Title: "Show " + n, Kind: source.Series}
	}
	st, fail := newStand(t), true
	src := &stub{list: func(q source.ListQuery) (source.Page, error) {
		switch {
		case q.Page == 1:
			return source.Page{Cards: []source.Card{show("A"), show("B")}, Page: 1, HasMore: true}, nil
		case fail:
			return source.Page{}, errors.New("page two timed out")
		default:
			return source.Page{Cards: []source.Card{show("B"), show("C")}, Page: 2}, nil
		}
	}}
	tt := catalogPage(st, src, nil, 1100, 900)
	click(t, tt, english.LoadMore())
	st.settle()
	tt.Advance(time.Second)
	want(t, tt, "Show A", "page two timed out", english.Retry())
	fail = false
	click(t, tt, english.Retry())
	st.settle()
	tt.Advance(time.Second)
	want(t, tt, "Show A", "Show C")
	wantNot(t, tt, english.LoadMore(), english.Retry())
	covers := 0
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleButton && n.Name == "Show B" {
			covers++
		}
	}
	if covers != 1 {
		t.Fatalf("a title in both pages shows %d times", covers)
	}
}

// TestCatalogMakesOnlyWhatIsNear covers a long wall: covers far from the window
// are not made, so a hundred titles cost what a screenful does.
func TestCatalogMakesOnlyWhatIsNear(t *testing.T) {
	var cards []source.Card
	for i := range 120 {
		cards = append(cards, source.Card{Ref: fakeRef(fmt.Sprint(i)), Title: fmt.Sprintf("Show %03d", i), Kind: source.Series})
	}
	tt := catalogPage(newStand(t), &stub{list: listOf(cards...)}, nil, 1100, 720)
	want(t, tt, "Show 000")
	wantNot(t, tt, "Show 119")
	for range 20 {
		tt.Scroll(ui.Point{X: 550, Y: 400}, 0, 600)
		tt.Advance(200 * time.Millisecond)
	}
	want(t, tt, "Show 119")
	wantNot(t, tt, "Show 000")
}
