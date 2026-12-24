// Package catalog is the Library destination: the source's own categories, page
// after page, narrowed and ordered on this side.
package catalog

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/room"
	"luvia/apps/desktop/internal/shelf"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/titles"
)

// requestTimeout keeps a stalled source from holding a page forever.
const requestTimeout = 30 * time.Second

var errNoSource = errors.New("no source rule is configured")

// Deps are what the page reads and calls.
type Deps struct {
	Source source.Source
	Shelf  *shelf.Shelf
	Images *media.Loader
	Room   func() *room.Room
	// Run hands an answer to the main thread, mygo.RunOnMain when nil.
	Run    func(func())
	Detail func(source.Card)
}

// category is one kind of title, as the tabs and the type menu list them.
type category int

const (
	allKinds category = iota
	movies
	series
	anime
	variety
	short
)

var categories = [...]category{allKinds, movies, series, anime, variety, short}

// kind is what the source is asked for. Short dramas are filed under series, or
// anywhere: the whole list is asked for and narrowed here.
func (c category) kind() source.Kind {
	return [...]source.Kind{"", source.Movie, source.Series, source.Anime, source.Variety, ""}[c]
}

// holds reports whether a card belongs to the category.
func (c category) holds(card source.Card) bool {
	switch c {
	case allKinds:
		return true
	case short:
		return titles.Short(card)
	default:
		return card.Kind == c.kind()
	}
}

type status int

const (
	anyStatus status = iota
	updating
	completed
)

type order int

const (
	bySource order = iota
	byYear
	// byRating keeps the source's order: no source tells a rating.
	byRating
)

// Page is the page's state, which outlives its view.
type Page struct {
	deps   Deps
	scroll *ui.ScrollState

	category  *ui.Signal[category]
	favorites *ui.Signal[bool]
	kind      *ui.Signal[category]
	status    *ui.Signal[status]
	order     *ui.Signal[order]
	grid      *ui.Signal[bool]

	asked   bool
	cards   *ui.Signal[[]source.Card]
	loading *ui.Signal[bool]
	err     *ui.Signal[error]
	further *ui.Signal[bool]
	adding  *ui.Signal[bool]
	moreErr *ui.Signal[error]
	page    int
	// ground is the picture that dyes the room: the first the library showed,
	// whatever is picked out of it since.
	ground *ui.Signal[string]
	// ctx ends when another request takes over, dropping a late answer.
	ctx    context.Context
	cancel context.CancelFunc
}

// New prepares the page: every title, as covers.
func New(deps Deps) *Page {
	if deps.Run == nil {
		deps.Run = mygo.RunOnMain
	}
	return &Page{
		deps: deps, scroll: ui.NewScrollState(), cancel: func() {},
		category: ui.NewSignal(allKinds), favorites: ui.NewSignal(false), kind: ui.NewSignal(allKinds),
		status: ui.NewSignal(anyStatus), order: ui.NewSignal(bySource), grid: ui.NewSignal(true),
		cards: ui.NewSignalFunc[[]source.Card](nil, nil), loading: ui.NewSignal(false),
		err: ui.NewSignalFunc[error](nil, nil), further: ui.NewSignal(false),
		adding: ui.NewSignal(false), ground: ui.NewSignal(""), moreErr: ui.NewSignalFunc[error](nil, nil),
	}
}

// Start asks for the first page once.
func (p *Page) Start() {
	if !p.asked {
		p.asked = true
		p.Reload()
	}
}

// Close drops what is still being asked.
func (p *Page) Close() { p.cancel() }

// choose switches the category, which the source answers.
func (p *Page) choose(c category) {
	if c != p.category.Peek() {
		p.category.Set(c)
		p.Reload()
	}
}

// Reload asks for the category's first page.
func (p *Page) Reload() {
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
	p.ask(1, func(found source.Page, err error) {
		p.err.Set(err)
		p.cards.Set(found.Cards)
		if p.ground.Peek() == "" && len(found.Cards) > 0 {
			p.ground.Set(found.Cards[0].PosterURL)
		}
		p.page = max(found.Page, 1)
		p.further.Set(found.HasMore)
		// Last, for the results are made as soon as it is known.
		p.loading.Set(false)
	})
}

// More asks for the next page, keeping what is there if it fails.
func (p *Page) More() {
	if p.loading.Peek() || p.adding.Peek() || !p.further.Peek() {
		return
	}
	p.adding.Set(true)
	p.moreErr.Set(nil)
	next := p.page + 1
	p.ask(next, func(found source.Page, err error) {
		defer p.adding.Set(false)
		if err != nil {
			p.moreErr.Set(err)
			return
		}
		p.cards.Set(titles.Append(p.cards.Peek(), found.Cards))
		p.page = max(found.Page, next)
		p.further.Set(found.HasMore)
	})
}

func (p *Page) ask(n int, done func(source.Page, error)) {
	src, within := p.deps.Source, p.ctx
	query := source.ListQuery{Kind: p.category.Peek().kind(), Page: n}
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

// visible are the loaded cards the menus let through, in the order chosen.
func (p *Page) visible() []source.Card {
	var out []source.Card
	for _, card := range p.cards.Get() {
		if !p.kind.Get().holds(card) || p.category.Get() == short && !titles.Short(card) {
			continue
		}
		if st := p.status.Get(); st != anyStatus && titles.Updating(card) != (st == updating) {
			continue
		}
		if p.favorites.Get() && !p.deps.Shelf.Following(card.Ref) {
			continue
		}
		out = append(out, card)
	}
	if p.order.Get() == byYear {
		return titles.Newest(out)
	}
	return out
}
