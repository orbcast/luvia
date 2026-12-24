// Package search is the search destination: one keyword line, a short history
// of what was searched this session, and the titles the source answered,
// grouped into one shelf per kind. The page keeps view state only; every title
// it shows comes from the source, and the viewer's followed set from the local
// library. The layout and its reasoning are in docs/search-page.md.
package search

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/poster"
	"luvia/apps/desktop/internal/source"
)

const (
	// requestTimeout keeps a stalled upstream from pinning a search forever.
	requestTimeout = 30 * time.Second
	// debounce is how long typing may settle before the box searches by
	// itself, so a keyword is asked once instead of once per keystroke.
	debounce = 300 * time.Millisecond
	// historyLimit is how many submitted keywords the page remembers.
	historyLimit = 8
)

// errNoSource is reported when no rule directory produced a usable source.
var errNoSource = errors.New("no source rule is configured")

// Deps are the collaborators the page reads and calls. The page owns no
// network or storage of its own.
type Deps struct {
	Source          source.Source
	Library         *library.Store
	Images          *media.Loader
	Run             func(func())
	Now             func() time.Time
	OnPlay          func(source.Ref)
	OnDetail        func(source.Ref)
	OnBrowseLibrary func()
}

// HistoryEntry records one keyword searched during this session along with
// the result count and representative poster returned by the source.
type HistoryEntry struct {
	Keyword   string
	Count     int
	PosterURL string
}

// Page is the search state. Everything here is touched on the main thread:
// the view, the callbacks the controls run, and the goroutine answers handed
// back through Deps.Run.
type Page struct {
	deps Deps

	// keyword is what the box holds, the field the input binds; submitted is
	// the keyword the results on screen answer, which a Retry repeats.
	keyword    string
	submitted  string
	activeKind source.Kind
	history    []HistoryEntry

	cards []source.Card
	// allTotal and tabCounts remember the latest unfiltered ("All") search so
	// switching to a specific kind tab keeps the other tabs visible.
	allTotal  int
	tabCounts map[source.Kind]int
	// page / hasMore track upstream pagination for the active keyword+kind.
	page        int
	hasMore     bool
	loadingMore bool
	moreQueued  bool
	moreErr     error
	// searched reports whether a keyword was answered at least once, so the
	// idle state is told apart from an empty answer.
	searched     bool
	loading      bool
	focused      bool
	focusPending bool
	err          error
	// gen is bumped per request so a late answer can be dropped.
	gen uint64
	// timer is the typing debounce in flight, cancelled by a newer keystroke
	// or a submit.
	timer *time.Timer
	// redraw asks for another frame; it is set by the view.
	redraw func()
	// mu guards the fields an answer writes: the request goroutine reads the
	// generation and the view may build a frame while it lands.
	mu sync.Mutex
	// poster draws every wall of titles the page answers with: one card
	// shared with Discover, the library and the Following page.
	poster poster.Deps
	scroll ui.ScrollState
}

// New prepares the page with an empty box and no history.
func New(deps Deps) *Page {
	if deps.Run == nil {
		deps.Run = mygo.RunOnMain
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	p := &Page{deps: deps, poster: poster.Deps{Images: deps.Images}}
	p.poster.Invalidate = p.invalidate
	if deps.Images != nil {
		deps.Images.SetChanged(func() { p.invalidate() })
	}
	return p
}

// RequestFocus asks the search input to take keyboard focus on the next frame,
// so shortcuts like Cmd+F / Ctrl+F work both when already on Search and when
// jumping here from another page.
func (p *Page) RequestFocus() {
	p.mu.Lock()
	p.focusPending = true
	p.mu.Unlock()
	p.invalidate()
}

// Search runs keyword at once, cancelling any typing debounce first. An empty
// keyword asks nothing: the page returns to its idle state and keeps the
// titles already answered for as long as the box is cleared.
func (p *Page) Search(keyword string) {
	keyword = strings.TrimSpace(keyword)
	p.stopDebounce()
	if keyword == "" {
		// Emptying the box drops the request in flight with its answer.
		p.mu.Lock()
		p.keyword = ""
		p.activeKind = ""
		p.gen++
		p.loading, p.err = false, nil
		p.loadingMore, p.moreQueued, p.moreErr = false, false, nil
		p.hasMore = false
		p.submitted = ""
		p.mu.Unlock()
		p.invalidate()
		return
	}
	p.mu.Lock()
	p.keyword = keyword
	p.activeKind = ""
	p.mu.Unlock()
	p.remember(keyword)
	p.request(keyword, "")
}

// typed schedules the search the box runs by itself once typing settles. It
// reports whether it took the change at all.
func (p *Page) typed(keyword string) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		p.stopDebounce()
		return
	}
	p.stopDebounce()
	p.timer = time.AfterFunc(debounce, func() { p.deps.Run(func() { p.Search(keyword) }) })
}

// stopDebounce cancels a typing debounce that has not fired yet.
func (p *Page) stopDebounce() {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
}

// Retry asks the source again for the keyword on screen.
func (p *Page) Retry() {
	if p.submitted == "" {
		p.Search(p.keyword)
		return
	}
	p.request(p.submitted, p.activeKind)
}

// request asks for the first page of keyword (and optional kind), keeping what
// is on screen until the answer arrives so the page never blanks out between
// searches.
func (p *Page) request(keyword string, kind source.Kind) {
	src := p.deps.Source
	p.mu.Lock()
	p.submitted = keyword
	p.gen++
	gen := p.gen
	p.page = 0
	p.hasMore = false
	p.loadingMore = false
	p.moreQueued = false
	p.moreErr = nil
	if src == nil {
		p.err = errNoSource
		p.loading = false
		p.mu.Unlock()
		p.invalidate()
		return
	}
	p.loading, p.err = true, nil
	p.mu.Unlock()
	p.invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		found, err := src.List(ctx, source.ListQuery{Keyword: keyword, Kind: kind, Page: 1})
		p.deps.Run(func() {
			p.mu.Lock()
			if gen != p.gen {
				p.mu.Unlock()
				return // a newer search has taken over
			}
			p.loading = false
			p.err = err
			if err == nil {
				p.cards = sortByYearDesc(found.Cards)
				p.page = max(found.Page, 1)
				p.hasMore = found.HasMore
				p.searched = true
				if kind == "" {
					p.recordTabCounts(p.cards)
					p.updateHistory(keyword, p.cards)
				}
			}
			p.mu.Unlock()
			p.invalidate()
		})
	}()
}

// scheduleLoadMore defers fetching the next page onto the main runner so a
// scroll frame never starts a goroutine synchronously inside View.
func (p *Page) scheduleLoadMore() {
	p.mu.Lock()
	skip := p.moreQueued || p.loading || p.loadingMore || !p.hasMore || p.moreErr != nil || p.submitted == "" || p.deps.Source == nil
	if !skip {
		p.moreQueued = true
	}
	p.mu.Unlock()
	if skip {
		return
	}
	p.deps.Run(func() {
		p.loadMore()
	})
}

// loadMore fetches the next page of cards for the active keyword and kind,
// deduplicating across pages and keeping earlier results if the fetch fails.
func (p *Page) loadMore() {
	p.mu.Lock()
	p.moreQueued = false
	if p.loading || p.loadingMore || !p.hasMore || p.submitted == "" || p.deps.Source == nil {
		p.mu.Unlock()
		return
	}
	gen := p.gen
	keyword := p.submitted
	kind := p.activeKind
	nextPage := p.page + 1
	if nextPage < 2 {
		nextPage = 2
	}
	src := p.deps.Source
	p.loadingMore, p.moreErr = true, nil
	p.mu.Unlock()
	p.invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		found, err := src.List(ctx, source.ListQuery{Keyword: keyword, Kind: kind, Page: nextPage})
		p.deps.Run(func() {
			p.mu.Lock()
			if gen != p.gen {
				p.mu.Unlock()
				return
			}
			p.loadingMore = false
			if err != nil {
				p.moreErr = err
			} else {
				merged := appendUniqueCards(p.cards, found.Cards)
				p.cards = sortByYearDesc(merged)
				if found.Page > p.page {
					p.page = found.Page
				} else {
					p.page = nextPage
				}
				p.hasMore = found.HasMore
				if kind == "" {
					p.recordTabCounts(p.cards)
					p.updateHistory(keyword, p.cards)
				}
			}
			p.mu.Unlock()
			p.invalidate()
		})
	}()
}

// sortByYearDesc returns a copy of cards ordered newest year first while
// preserving upstream order within the same year. Cards without a year go last.
func sortByYearDesc(cards []source.Card) []source.Card {
	if len(cards) < 2 {
		return cards
	}
	out := make([]source.Card, len(cards))
	copy(out, cards)
	slices.SortStableFunc(out, func(a, b source.Card) int {
		switch {
		case a.Year == b.Year:
			return 0
		case a.Year <= 0:
			return 1
		case b.Year <= 0:
			return -1
		case a.Year > b.Year:
			return -1
		default:
			return 1
		}
	})
	return out
}

func appendUniqueCards(existing, incoming []source.Card) []source.Card {
	if len(incoming) == 0 {
		return existing
	}
	seen := make(map[string]struct{}, len(existing))
	for _, card := range existing {
		seen[card.Ref.String()] = struct{}{}
	}
	out := make([]source.Card, len(existing), len(existing)+len(incoming))
	copy(out, existing)
	for _, card := range incoming {
		key := card.Ref.String()
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, card)
	}
	return out
}

func (p *Page) recordTabCounts(cards []source.Card) {
	p.allTotal = len(cards)
	counts := make(map[source.Kind]int)
	for _, card := range cards {
		if card.Kind != "" {
			counts[card.Kind]++
		}
	}
	p.tabCounts = counts
}

// remember puts keyword at the head of the session history, once, keeping the
// list to its limit and preserving any metadata already known for it.
func (p *Page) remember(keyword string) {
	existing := HistoryEntry{Keyword: keyword}
	for _, seen := range p.history {
		if seen.Keyword == keyword {
			existing = seen
			break
		}
	}
	next := make([]HistoryEntry, 0, len(p.history)+1)
	next = append(next, existing)
	for _, seen := range p.history {
		if seen.Keyword != keyword && len(next) < historyLimit {
			next = append(next, seen)
		}
	}
	p.history = next
}

// updateHistory records the result count and first poster URL for keyword.
func (p *Page) updateHistory(keyword string, cards []source.Card) {
	posterURL := ""
	for _, card := range cards {
		if card.PosterURL != "" {
			posterURL = card.PosterURL
			break
		}
	}
	for i := range p.history {
		if p.history[i].Keyword == keyword {
			p.history[i].Count = len(cards)
			if posterURL != "" {
				p.history[i].PosterURL = posterURL
			}
			return
		}
	}
}

// setKind narrows the displayed result grid to one content kind (or "" for all)
// and queries the source for that kind so server-side pagination works for each
// category tab.
func (p *Page) setKind(kind source.Kind) {
	if kind == p.activeKind {
		return
	}
	p.activeKind = kind
	p.scroll.Y = 0
	if p.submitted != "" {
		p.request(p.submitted, kind)
		return
	}
	p.invalidate()
}

// filteredCards returns the cards matching p.activeKind sorted newest year
// first. Keeping the local kind check ensures mock sources that ignore
// ListQuery.Kind still behave correctly in tests and fallbacks.
func (p *Page) filteredCards() []source.Card {
	if p.activeKind == "" {
		return sortByYearDesc(p.cards)
	}
	out := make([]source.Card, 0, len(p.cards))
	for _, card := range p.cards {
		if card.Kind == p.activeKind {
			out = append(out, card)
		}
	}
	return sortByYearDesc(out)
}

// follows returns the viewer's locally followed titles, safe without a library.
func (p *Page) follows() []library.Follow {
	if p.deps.Library == nil {
		return nil
	}
	return p.deps.Library.Snapshot().Follows
}

// browseLibrary navigates to the library page when wired.
func (p *Page) browseLibrary() {
	if p.deps.OnBrowseLibrary != nil {
		p.deps.OnBrowseLibrary()
	}
}

// detail hands a result to the detail page when one is wired.
func (p *Page) detail(card source.Card) {
	if p.deps.OnDetail != nil {
		p.deps.OnDetail(card.Ref)
	}
}

// play hands a result to the player when one is wired.
func (p *Page) play(card source.Card) {
	if p.deps.OnPlay != nil {
		p.deps.OnPlay(card.Ref)
	}
}

// toggleFollow adds or drops a result from the followed set and redraws so the
// bookmark turns with it.
func (p *Page) toggleFollow(card source.Card) {
	if p.deps.Library == nil {
		return
	}
	if p.deps.Library.IsFollowing(card.Ref) {
		if err := p.deps.Library.Unfollow(card.Ref); err == nil {
			p.invalidate()
		}
		return
	}
	if err := p.deps.Library.Follow(library.Follow{
		Media: card.Ref, Title: card.Title, PosterURL: card.PosterURL,
	}); err == nil {
		p.invalidate()
	}
}

// isFollowing reports whether the viewer follows ref, safe without a library.
func (p *Page) isFollowing(ref source.Ref) bool {
	if p.deps.Library == nil {
		return false
	}
	return p.deps.Library.IsFollowing(ref)
}

// invalidate asks for another frame if a view has drawn one yet.
func (p *Page) invalidate() {
	if p.redraw != nil {
		p.redraw()
	}
}
