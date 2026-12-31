// Package home is the Discover destination: a still that owns the window with
// the featured titles, what the viewer left halfway, and the week's updates.
package home

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/room"
	"luvia/apps/desktop/internal/shelf"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/locales"
)

const (
	// slideLimit is how many featured titles the still turns through.
	slideLimit   = 5
	weekdayCount = 7
	homeTimeout  = 30 * time.Second
	dayTimeout   = 15 * time.Second
	// noticeTime is how long the word on a follow stays.
	noticeTime = 4 * time.Second
)

var errNoSource = errors.New("no source rule is configured")

// Deps are what the page reads and calls.
type Deps struct {
	Source source.Source
	Shelf  *shelf.Shelf
	Images *media.Loader
	Room   func() *room.Room
	// Updates says the source has a schedule to ask for a day.
	Updates bool
	// Interval is how long a slide stays; zero stops the slides turning.
	Interval time.Duration
	Now      func() time.Time
	// Run hands an answer to the main thread, mygo.RunOnMain when nil.
	Run func(func())
	// LoadFeatured reads cached hero cards before the source answers.
	LoadFeatured func() []source.Card
	// SaveFeatured persists fresh hero cards after the source answers.
	SaveFeatured func([]source.Card) error
	Play         func(source.Card)
	Detail       func(source.Card)
	All          func()
}

// day is what the source said of one weekday.
type day struct {
	answered bool
	updates  []source.Update
}

// Page is the page's state, which outlives its view.
type Page struct {
	deps   Deps
	scroll *ui.ScrollState

	asked    bool
	loading  *ui.Signal[bool]
	err      *ui.Signal[error]
	featured *ui.Signal[[]source.Card]
	slide    *ui.Signal[int]
	// held is whether the pointer rests on the still, which keeps its slide.
	held     *ui.Signal[bool]
	selected *ui.Signal[int]
	week     *ui.Signal[[weekdayCount]day]
	// cancel ends the requests in flight when the page is given up.
	ctx    context.Context
	cancel context.CancelFunc
}

// New prepares the page.
func New(deps Deps) *Page {
	if deps.Run == nil {
		deps.Run = mygo.RunOnMain
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Page{
		deps: deps, scroll: ui.NewScrollState(), ctx: ctx, cancel: cancel,
		loading:  ui.NewSignal(false),
		err:      ui.NewSignalFunc[error](nil, nil),
		featured: ui.NewSignalFunc[[]source.Card](nil, nil),
		slide:    ui.NewSignal(0), held: ui.NewSignal(false),
		selected: ui.NewSignal(weekdayIndex(deps.Now())),
		week:     ui.NewSignalFunc([weekdayCount]day{}, nil),
	}
}

// Start asks the source for its home and the week once.
func (p *Page) Start() {
	if p.asked {
		return
	}
	p.asked = true
	if p.deps.Source == nil {
		p.err.Set(errNoSource)
		return
	}
	if p.deps.LoadFeatured != nil && len(p.featured.Peek()) == 0 {
		if cached := p.deps.LoadFeatured(); len(cached) > 0 {
			p.slide.Set(0)
			p.featured.Set(cached[:min(len(cached), slideLimit)])
		}
	}
	p.loading.Set(true)
	p.err.Set(nil)
	src := p.deps.Source
	go func() {
		ctx, cancel := context.WithTimeout(p.ctx, homeTimeout)
		defer cancel()
		found, err := src.Home(ctx)
		var fresh []source.Card
		if err == nil {
			fresh = featured(found)
			if p.deps.SaveFeatured != nil {
				if saveErr := p.deps.SaveFeatured(fresh); saveErr != nil {
					log.Printf("home_banner_cache_save_failed: %v", saveErr)
				}
			}
		}
		p.deps.Run(func() {
			if p.ctx.Err() != nil {
				return
			}
			if err != nil {
				if len(p.featured.Peek()) == 0 {
					p.err.Set(err)
				} else {
					log.Printf("home_refresh_failed: %v", err)
				}
				p.loading.Set(false)
				return
			}
			p.err.Set(nil)
			cur := p.featured.Peek()
			if !sameCards(cur, fresh) {
				if len(cur) == 0 || p.slide.Peek() >= len(fresh) {
					p.slide.Set(0)
				}
				p.featured.Set(fresh)
			}
			p.loading.Set(false)
		})
	}()
	if !p.deps.Updates {
		return
	}
	for i := range weekdayCount {
		if !p.week.Peek()[i].answered {
			go p.loadDay(src, i)
		}
	}
}

// loadDay asks for one weekday. A day the source cannot answer shows the
// viewer's own follows instead.
func (p *Page) loadDay(src source.Source, i int) {
	ctx, cancel := context.WithTimeout(p.ctx, dayTimeout)
	defer cancel()
	found, err := src.Updates(ctx, source.Day{Weekday: i + 1})
	if err != nil {
		found = nil
	}
	p.deps.Run(func() {
		if p.ctx.Err() != nil {
			return
		}
		week := p.week.Peek()
		week[i] = day{answered: true, updates: found}
		p.week.Set(week)
	})
}

// Retry forgets a failed answer and asks again.
func (p *Page) Retry() {
	p.asked = false
	p.Start()
}

// Close gives up what is still being asked.
func (p *Page) Close() { p.cancel() }

// turn goes to the next slide.
func (p *Page) turn() {
	if n := len(p.featured.Peek()); n > 1 {
		p.deps.Room().Wake()
		p.slide.Set((p.slide.Peek() + 1) % n)
	}
}

// waiting reports whether the source still owes the answer for a weekday.
func (p *Page) waiting(i int) bool {
	return p.deps.Updates && p.deps.Source != nil && !p.week.Get()[i].answered
}

// reason says why the source did not answer. A key it lacks is the one failure
// the viewer can mend, so it says where.
func reason(m locales.Messages, err error) string {
	if err == nil {
		return ""
	}
	if kind, ok := source.KindOf(err); ok && kind == source.ErrMissingCredential {
		return err.Error() + "\n" + m.AccessKeyNeeded()
	}
	return err.Error()
}

// featured picks the section with the most wide stills, which is what filling a
// window needs, or the first that has titles.
func featured(found source.Home) []source.Card {
	var best []source.Card
	most := 0
	for _, section := range found.Sections {
		n := 0
		for _, card := range section.Cards {
			if card.BackdropURL != "" {
				n++
			}
		}
		if n > most || best == nil && len(section.Cards) > 0 {
			best, most = section.Cards, n
		}
	}
	return best[:min(len(best), slideLimit)]
}

// weekStart is Monday at midnight in now's place.
func weekStart(now time.Time) time.Time {
	d := now.AddDate(0, 0, -weekdayIndex(now))
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, d.Location())
}

// weekdayIndex counts weekdays from Monday, as the week is laid out.
func weekdayIndex(t time.Time) int { return (int(t.Weekday()) + 6) % 7 }

// followsOn are the followed titles updated on a day.
func followsOn(follows []library.Follow, on time.Time) []library.Follow {
	var found []library.Follow
	for _, f := range follows {
		at := f.UpdatedAt.In(on.Location())
		if !f.UpdatedAt.IsZero() && at.Year() == on.Year() && at.YearDay() == on.YearDay() {
			found = append(found, f)
		}
	}
	return found
}
