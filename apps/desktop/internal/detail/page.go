// Package detail is a title's own page: its still and synopsis, the episodes
// that start playback, and the people behind it.
package detail

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/episodes"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/room"
	"luvia/apps/desktop/internal/shelf"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/watchlog"
)

// requestTimeout keeps a stalled source from holding a title forever.
const requestTimeout = 30 * time.Second

var errNoSource = errors.New("no source rule is configured")

// anyKind and anyIssue keep every video.
const anyKind, anyIssue = -1, -1

// Deps are what the page reads and calls.
type Deps struct {
	Source  source.Source
	Sources []source.Source
	Shelf   *shelf.Shelf
	Watch   *watchlog.Log
	Images  *media.Loader
	Room    func() *room.Room
	// Run hands an answer to the main thread, mygo.RunOnMain when nil.
	Run func(func())
	// Play opens the player on an episode, on the line chosen here if any.
	Play func(src source.Source, d source.Detail, list []source.Episode, index int, line string)
	Back func()
	// Resolve asks a source where an episode plays, src itself when nil.
	Resolve func(ctx context.Context, src source.Source, e source.Episode, line string) (source.Playback, error)
}

// tab is a part of the page's foot.
type tab int

const (
	overview tab = iota
	cast
	crew
)

// Page is the page's state for the title it last opened.
type Page struct {
	deps   Deps
	scroll *ui.ScrollState

	ref source.Ref
	// known is what the list the title was opened from said of it.
	known    source.Card
	source   *ui.Signal[source.Source]
	loading  *ui.Signal[bool]
	err      *ui.Signal[error]
	detail   *ui.Signal[source.Detail]
	episodes []source.Episode
	items    *ui.Signal[[]episodes.Item]
	watched  *ui.Signal[map[string]watchlog.Entry]
	// selected is the episode Play opens, -1 while there is none.
	selected *ui.Signal[int]

	probing *ui.Signal[bool]
	lines   *ui.Signal[[]source.Line]
	line    *ui.Signal[string]

	tab      *ui.Signal[tab]
	expanded *ui.Signal[bool]
	flipped  *ui.Signal[bool]
	segment  *ui.Signal[int]
	kind     *ui.Signal[int]
	issue    *ui.Signal[int]

	// ctx ends when another title or source takes over, dropping late answers.
	ctx    context.Context
	cancel context.CancelFunc
}

// New prepares the page. Open gives it a title.
func New(deps Deps) *Page {
	if deps.Run == nil {
		deps.Run = mygo.RunOnMain
	}
	if deps.Resolve == nil {
		deps.Resolve = func(ctx context.Context, src source.Source, e source.Episode, line string) (source.Playback, error) {
			return src.Resolve(ctx, e, line)
		}
	}
	return &Page{
		deps: deps, scroll: ui.NewScrollState(), cancel: func() {},
		source: ui.NewSignalFunc(deps.Source, nil), loading: ui.NewSignal(false), err: ui.NewSignalFunc[error](nil, nil),
		detail: ui.NewSignalFunc(source.Detail{}, nil), items: ui.NewSignalFunc[[]episodes.Item](nil, nil),
		watched: ui.NewSignalFunc[map[string]watchlog.Entry](nil, nil), selected: ui.NewSignal(-1),
		probing: ui.NewSignal(false), lines: ui.NewSignalFunc[[]source.Line](nil, nil), line: ui.NewSignal(""),
		tab: ui.NewSignal(overview), expanded: ui.NewSignal(false), flipped: ui.NewSignal(false),
		segment: ui.NewSignal(0), kind: ui.NewSignal(anyKind), issue: ui.NewSignal(anyIssue),
	}
}

func (p *Page) byID(id string) source.Source {
	for _, src := range p.deps.Sources {
		if src != nil && src.ID() == id {
			return src
		}
	}
	return nil
}

// Open shows a title from its first line: what the card says at once, and the
// rest as its source answers.
func (p *Page) Open(card source.Card) {
	p.known = card
	src := p.byID(card.Source)
	if src == nil {
		src = p.deps.Source
	}
	p.source.Set(src)
	p.scroll = ui.NewScrollState()
	p.tab.Set(overview)
	p.expanded.Set(false)
	p.flipped.Set(false)
	p.load(card.Ref)
}

// choose asks another source for the same title.
func (p *Page) choose(id string) {
	src := p.byID(id)
	if src == nil || src == p.source.Peek() {
		return
	}
	p.source.Set(src)
	p.load(source.Ref{Source: id, ID: p.ref.ID})
}

// Close drops what is still being asked.
func (p *Page) Close() { p.cancel() }

// Retry asks again after a failure.
func (p *Page) Retry() { p.load(p.ref) }

// RefreshWatch reads again what was watched, after the player.
func (p *Page) RefreshWatch() { p.watched.Set(p.deps.Watch.Seen(p.ref)) }

func (p *Page) load(ref source.Ref) {
	p.cancel()
	p.ref = ref
	src := p.source.Peek()
	p.loading.Set(src != nil)
	p.err.Set(nil)
	p.detail.Set(told(p.known))
	p.setEpisodes(nil)
	p.RefreshWatch()
	if src == nil {
		p.err.Set(errNoSource)
		return
	}
	p.ctx, p.cancel = context.WithCancel(context.Background())
	within := p.ctx
	go func() {
		ctx, cancel := context.WithTimeout(within, requestTimeout)
		defer cancel()
		found, err := src.Detail(ctx, ref)
		var list []source.Episode
		if err == nil {
			list, err = src.Episodes(ctx, ref)
		}
		p.deps.Run(func() {
			if within.Err() != nil {
				return
			}
			// Each write shows at once, so the wait ends last, over a page that
			// has its content.
			defer p.loading.Set(false)
			if err != nil {
				p.err.Set(err)
				return
			}
			p.detail.Set(found)
			p.setEpisodes(list)
			p.probe(within)
		})
	}()
}

// told is a card as far as it goes for a detail.
func told(c source.Card) source.Detail {
	return source.Detail{Ref: c.Ref, Title: c.Title, Kind: c.Kind, Year: c.Year, Area: c.Area, Tags: c.Tags, Remarks: c.Remarks,
		Overview: c.Overview, PosterURL: c.PosterURL, BackdropURL: c.BackdropURL}
}

func (p *Page) setEpisodes(list []source.Episode) {
	p.episodes = list
	p.items.Set(episodes.Parse(list))
	p.selected.Set(p.resume())
	p.segment.Set(0)
	if i := p.selected.Peek(); i >= 0 {
		p.segment.Set(episodes.SegmentOf(p.items.Peek()[i].EP))
	}
	p.kind.Set(anyKind)
	p.issue.Set(anyIssue)
	p.lines.Set(nil)
	p.line.Set("")
	p.probing.Set(false)
}

// resume is the episode the viewer stopped at, or the first.
func (p *Page) resume() int {
	if len(p.episodes) == 0 {
		return -1
	}
	at, ok := p.deps.Shelf.ProgressOf(p.ref)
	if !ok {
		return 0
	}
	return max(slices.IndexFunc(p.episodes, func(e source.Episode) bool {
		return e.ID == at.Episode.ID || e.Number != 0 && e.Number == at.Episode.Number
	}), 0)
}

// probe learns which lines play the selected episode, without holding the page.
func (p *Page) probe(within context.Context) {
	i := p.selected.Peek()
	if i < 0 {
		return
	}
	src, episode := p.source.Peek(), p.episodes[i]
	p.probing.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(within, requestTimeout)
		defer cancel()
		found, err := p.deps.Resolve(ctx, src, episode, "")
		p.deps.Run(func() {
			if within.Err() != nil {
				return
			}
			p.probing.Set(false)
			if err != nil || len(found.Lines) == 0 {
				return
			}
			p.lines.Set(found.Lines)
			chosen := found.Line.ID
			if chosen == "" {
				chosen = found.Lines[max(slices.IndexFunc(found.Lines, func(l source.Line) bool { return l.Default }), 0)].ID
			}
			p.line.Set(chosen)
		})
	}()
}

// play opens the player on episode i.
func (p *Page) play(i int) {
	if i < 0 || i >= len(p.episodes) {
		return
	}
	p.selected.Set(i)
	p.deps.Play(p.source.Peek(), p.detail.Peek(), p.episodes, i, p.line.Peek())
}

// PlaySelected opens the player where the viewer stopped.
func (p *Page) PlaySelected() { p.play(p.selected.Peek()) }

// seen reports whether the viewer has been through a video: played to its end,
// or left behind by an episode after it.
func (p *Page) seen(item episodes.Item) bool {
	if p.watched.Get()[item.Key()].Finished {
		return true
	}
	at, ok := p.deps.Shelf.ProgressOf(p.ref)
	return ok && (item.EP > 0 && at.Episode.Number > item.EP ||
		at.Episode.ID == item.Episode.ID && at.Duration > 0 && at.Position >= at.Duration)
}

// length is how long a video runs, 0 while nobody has said.
func (p *Page) length(item episodes.Item) time.Duration {
	if item.Duration > 0 {
		return item.Duration
	}
	return p.watched.Get()[item.Key()].Duration
}

// numbered reports whether the videos read as a run of numbers. A variety show
// never does: its issues carry several videos each.
func (p *Page) numbered() bool {
	return p.detail.Get().Kind != source.Variety && episodes.Runs(p.items.Get())
}

// run is the numbers of the segment showing, in the order chosen.
func (p *Page) run() []episodes.Item {
	all := episodes.Numbered(p.items.Get())
	segments := episodes.Segments(episodes.MaxEP(all))
	var out []episodes.Item
	if len(segments) > 0 {
		seg := segments[min(p.segment.Get(), len(segments)-1)]
		for _, item := range all {
			if item.EP >= seg.From && item.EP <= seg.To {
				out = append(out, item)
			}
		}
	}
	if p.flipped.Get() {
		slices.Reverse(out)
	}
	return out
}

// kinds are the versions there are to choose from.
func (p *Page) kinds() []episodes.Kind {
	var out []episodes.Kind
	for _, k := range []episodes.Kind{episodes.KindMain, episodes.KindPure, episodes.KindExtra, episodes.KindTrailer, episodes.KindBehind} {
		if slices.ContainsFunc(p.items.Get(), func(i episodes.Item) bool { return i.Kind == k }) {
			out = append(out, k)
		}
	}
	return out
}

// issues are the videos of the kind chosen by issue, in the order chosen.
func (p *Page) issues() []episodes.Issue {
	var kept []episodes.Item
	for _, item := range p.items.Get() {
		if k := p.kind.Get(); k == anyKind || int(item.Kind) == k {
			kept = append(kept, item)
		}
	}
	out := episodes.Issues(kept)
	if p.flipped.Get() {
		slices.Reverse(out)
		for i := range out {
			slices.Reverse(out[i].Days)
		}
	}
	return out
}

// shownIssues narrows issues to the one chosen, or to all when it has nothing
// of the kind kept.
func (p *Page) shownIssues() []episodes.Issue {
	all := p.issues()
	for _, i := range all {
		if i.EP == p.issue.Get() {
			return []episodes.Issue{i}
		}
	}
	return all
}
