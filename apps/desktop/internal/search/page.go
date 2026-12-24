// Package search is the Search destination: one large line that searches as it
// is typed, its results by kind, and what was searched and is followed while it
// is empty.
package search

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/room"
	"luvia/apps/desktop/internal/shelf"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/titles"
)

const (
	requestTimeout = 30 * time.Second
	// settle is how long typing rests before the line searches by itself.
	settle = 300 * time.Millisecond
	// historyLimit is how many searches a session remembers.
	historyLimit = 8
)

var errNoSource = errors.New("no source rule is configured")

// Deps are what the page reads and calls.
type Deps struct {
	Source source.Source
	Shelf  *shelf.Shelf
	Images *media.Loader
	Room   func() *room.Room
	// Run hands an answer to the main thread, mygo.RunOnMain when nil.
	Run     func(func())
	Detail  func(source.Card)
	Library func()
}

// Past is one search of this session: what it asked, how much it found and the
// first picture among that.
type Past struct {
	Keyword   string
	Count     int
	PosterURL string
}

// kindOrder is how the kinds found are listed. An unknown kind goes under all.
var kindOrder = []source.Kind{source.Series, source.Movie, source.Anime, source.Variety}

// Page is the page's state, which outlives its view.
type Page struct {
	deps   Deps
	scroll *ui.ScrollState

	// typed is the line as it stands, and asked the search on screen.
	typed *ui.Signal[string]
	asked *ui.Signal[string]
	kind  *ui.Signal[source.Kind]
	past  *ui.Signal[[]Past]
	focus *ui.Signal[int]

	cards   *ui.Signal[[]source.Card]
	counts  *ui.Signal[map[source.Kind]int]
	loading *ui.Signal[bool]
	// answered is the search the cards belong to.
	answered *ui.Signal[string]
	err      *ui.Signal[error]
	further  *ui.Signal[bool]
	adding   *ui.Signal[bool]
	moreErr  *ui.Signal[error]
	page     int

	timer  *time.Timer
	ctx    context.Context
	cancel context.CancelFunc
}

// New prepares the page with an empty line and no history.
func New(deps Deps) *Page {
	if deps.Run == nil {
		deps.Run = mygo.RunOnMain
	}
	return &Page{
		deps: deps, scroll: ui.NewScrollState(), cancel: func() {},
		typed: ui.NewSignal(""), asked: ui.NewSignal(""), kind: ui.NewSignal(source.Kind("")),
		past: ui.NewSignalFunc[[]Past](nil, nil), focus: ui.NewSignal(0),
		cards: ui.NewSignalFunc[[]source.Card](nil, nil), counts: ui.NewSignalFunc[map[source.Kind]int](nil, nil),
		loading: ui.NewSignal(false), answered: ui.NewSignal(""), err: ui.NewSignalFunc[error](nil, nil),
		further: ui.NewSignal(false), adding: ui.NewSignal(false), moreErr: ui.NewSignalFunc[error](nil, nil),
	}
}

// RequestFocus puts the caret in the line, on this page or as it comes up.
func (p *Page) RequestFocus() { p.focus.Set(p.focus.Peek() + 1) }

// Close drops what is still being asked.
func (p *Page) Close() {
	p.rest()
	p.cancel()
}

// rest forgets the search typing was about to start.
func (p *Page) rest() {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
}

// Type follows the line as it is typed, searching once it settles. An empty line
// goes back to the start.
func (p *Page) Type(text string) {
	p.typed.Set(text)
	p.rest()
	word := strings.TrimSpace(text)
	if word == "" {
		p.clear()
		return
	}
	if word == p.asked.Peek() {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(settle, func() {
		p.deps.Run(func() {
			if p.timer == timer {
				p.Search(word)
			}
		})
	})
	p.timer = timer
}

func (p *Page) clear() {
	p.cancel()
	p.asked.Set("")
	p.answered.Set("")
	p.kind.Set("")
	p.cards.Set(nil)
	p.counts.Set(nil)
	p.loading.Set(false)
	p.err.Set(nil)
	p.further.Set(false)
	p.adding.Set(false)
	p.moreErr.Set(nil)
}

// Search asks for a keyword now.
func (p *Page) Search(word string) {
	p.rest()
	word = strings.TrimSpace(word)
	if strings.TrimSpace(p.typed.Peek()) != word {
		p.typed.Set(word)
	}
	if word == "" {
		p.clear()
		return
	}
	p.kind.Set("")
	p.asked.Set(word)
	p.remember(word)
	p.request()
}

// Retry asks again for what is on screen.
func (p *Page) Retry() { p.request() }

// choose narrows the results to one kind, which the source is asked for so its
// further pages are of that kind too.
func (p *Page) choose(kind source.Kind) {
	if kind != p.kind.Peek() {
		p.kind.Set(kind)
		p.request()
	}
}

// request asks for the first page, keeping what is on screen until it answers.
func (p *Page) request() {
	p.cancel()
	p.err.Set(nil)
	p.moreErr.Set(nil)
	p.further.Set(false)
	p.adding.Set(false)
	if p.deps.Source == nil {
		p.err.Set(errNoSource)
		return
	}
	p.loading.Set(true)
	p.ctx, p.cancel = context.WithCancel(context.Background())
	word, kind := p.asked.Peek(), p.kind.Peek()
	p.ask(1, func(found source.Page, err error) {
		// Last, for the results are made as soon as it is known.
		defer p.loading.Set(false)
		p.err.Set(err)
		if err != nil {
			return
		}
		p.page = max(found.Page, 1)
		p.show(word, kind, found.Cards, found.HasMore)
	})
}

// More asks for the next page, keeping what is there if it fails.
func (p *Page) More() {
	if p.loading.Peek() || p.adding.Peek() || !p.further.Peek() {
		return
	}
	p.adding.Set(true)
	p.moreErr.Set(nil)
	word, kind, next := p.asked.Peek(), p.kind.Peek(), p.page+1
	p.ask(next, func(found source.Page, err error) {
		defer p.adding.Set(false)
		if err != nil {
			p.moreErr.Set(err)
			return
		}
		p.page = max(found.Page, next)
		p.show(word, kind, titles.Append(p.cards.Peek(), found.Cards), found.HasMore)
	})
}

func (p *Page) ask(n int, done func(source.Page, error)) {
	src, within := p.deps.Source, p.ctx
	query := source.ListQuery{Keyword: p.asked.Peek(), Kind: p.kind.Peek(), Page: n}
	go func() {
		ctx, cancel := context.WithTimeout(within, requestTimeout)
		defer cancel()
		found, err := src.List(ctx, query)
		p.deps.Run(func() {
			if within.Err() == nil {
				done(found, err)
			}
		})
	}()
}

// show puts cards on screen, the newest year first. An answer of every kind also
// tells how many there are of each, and what the history says of the search.
func (p *Page) show(word string, kind source.Kind, cards []source.Card, further bool) {
	if kind != "" {
		// A source may answer more than the kind it was asked for.
		cards = slices.DeleteFunc(slices.Clone(cards), func(c source.Card) bool { return c.Kind != kind })
	}
	cards = titles.Newest(cards)
	counts := map[source.Kind]int{}
	if kind == "" {
		for _, c := range cards {
			counts[c.Kind]++
		}
		counts[""] = len(cards)
		p.recount(word, cards)
	} else {
		for k, n := range p.counts.Peek() {
			counts[k] = n
		}
		counts[kind] = len(cards)
	}
	p.cards.Set(cards)
	p.counts.Set(counts)
	p.answered.Set(word)
	p.further.Set(further)
}

// remember puts a keyword at the head of the history, once.
func (p *Page) remember(word string) {
	past := p.past.Peek()
	entry := Past{Keyword: word}
	if i := slices.IndexFunc(past, func(e Past) bool { return e.Keyword == word }); i >= 0 {
		entry = past[i]
	}
	next := []Past{entry}
	for _, e := range past {
		if e.Keyword != word && len(next) < historyLimit {
			next = append(next, e)
		}
	}
	p.past.Set(next)
}

func (p *Page) recount(word string, cards []source.Card) {
	next := slices.Clone(p.past.Peek())
	for i := range next {
		if next[i].Keyword != word {
			continue
		}
		next[i].Count = len(cards)
		for _, c := range cards {
			if c.PosterURL != "" {
				next[i].PosterURL = c.PosterURL
				break
			}
		}
	}
	p.past.Set(next)
}

// kinds are the tabs over the results.
func (p *Page) kinds() []source.Kind {
	counts, out := p.counts.Get(), []source.Kind{""}
	for _, k := range kindOrder {
		if counts[k] > 0 || k == p.kind.Get() {
			out = append(out, k)
		}
	}
	return out
}
