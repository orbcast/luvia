// Package detail is the title page: a poster and record for one media, its
// synopsis, cast and crew, and the episode grid that starts playback. It reads
// the record from a source rule and the viewer's follow state from the local
// library, and owns no network or storage of its own.
package detail

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo"

	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/watchlog"
)

// requestTimeout keeps a stalled upstream from pinning a title page forever.
const requestTimeout = 30 * time.Second

// errNoSource is reported when no rule directory produced a usable source.
var errNoSource = errors.New("no source rule is configured")

// Tabs on the title page, in the order the pill rail draws them.
const (
	tabOverview = iota
	tabCast
	tabCrew
	tabCount
)

// Deps are the collaborators the page reads and calls.
type Deps struct {
	Source    source.Source
	Sources   []source.Source
	Library   *library.Store
	Images    *media.Loader
	WatchPath string
	Run       func(func())
	// OnPlay opens the player at the chosen episode index.
	OnPlay func(source.Detail, []source.Episode, int)
	// OnPlayLine, when set, opens the player with the chosen source and line ID.
	OnPlayLine func(source.Source, source.Detail, []source.Episode, int, string)
	// OnBack leaves the title page for whatever opened it.
	OnBack func()
}

// Page is the title page state. Everything here is touched on the main thread.
type Page struct {
	deps Deps

	ref          source.Ref
	activeSource source.Source
	sourceIdx    int
	detail       source.Detail
	episodes     []source.Episode

	lines        []source.Line
	selectedLine string
	linesLoading bool
	linesGen     uint64

	loading     bool
	err         error
	started     bool
	gen         uint64 // bumped per request so a late answer is dropped
	tab         int
	selected    int // chosen episode index, -1 when none
	expanded    bool
	segment     int  // active episode range segment for long series
	epDesc      bool // newest-first order in the episode picker
	kindFilter  int  // -1 for all, else episodes.Kind value
	issueFilter int  // -1 for all, else issue number (0 for specials)
	watched     map[string]watchlog.Entry
	redraw      func()
}

// New prepares the page. Call Open with a reference to load a title.
func New(deps Deps) *Page {
	if deps.Run == nil {
		deps.Run = mygo.RunOnMain
	}
	p := &Page{deps: deps, activeSource: deps.Source, selected: -1, kindFilter: -1, issueFilter: -1}
	if deps.Images != nil {
		deps.Images.SetChanged(func() { p.invalidate() })
	}
	return p
}

// currentSource returns the source currently active on this title page.
func (p *Page) currentSource() source.Source {
	if p.activeSource != nil {
		return p.activeSource
	}
	return p.deps.Source
}

// SelectSource switches the active source for this title and reloads details,
// episodes, and playback lines from it.
func (p *Page) SelectSource(id string) {
	var chosen source.Source
	for _, src := range p.deps.Sources {
		if src != nil && src.ID() == id {
			chosen = src
			break
		}
	}
	if chosen == nil || (p.currentSource() != nil && p.currentSource().ID() == chosen.ID()) {
		return
	}
	p.activeSource = chosen
	p.syncSourceIdx()
	p.ref = source.Ref{Source: chosen.ID(), ID: p.ref.ID}
	p.detail = source.Detail{}
	p.episodes = nil
	p.lines = nil
	p.selectedLine = ""
	p.linesLoading = false
	p.linesGen++
	p.selected = -1
	p.segment, p.kindFilter, p.issueFilter = 0, -1, -1
	p.started = false
	p.Start()
}

// syncSourceIdx keeps the source dropdown's bound index aligned with activeSource.
func (p *Page) syncSourceIdx() {
	active := p.currentSource()
	p.sourceIdx = 0
	for i, src := range p.deps.Sources {
		if active != nil && src != nil && src.ID() == active.ID() {
			p.sourceIdx = i
			return
		}
	}
}

// SelectLine picks the preferred playback line to pass when opening the player.
func (p *Page) SelectLine(id string) {
	if id == "" || id == p.selectedLine {
		return
	}
	p.selectedLine = id
	p.invalidate()
}

// SelectedLine returns the currently selected playback line ID.
func (p *Page) SelectedLine() string { return p.selectedLine }

// Open resets the page to ref and starts loading it.
func (p *Page) Open(ref source.Ref) {
	p.ref = ref
	p.activeSource = p.deps.Source
	for _, src := range p.deps.Sources {
		if src != nil && src.ID() == ref.Source {
			p.activeSource = src
			break
		}
	}
	p.syncSourceIdx()
	p.detail = source.Detail{}
	p.episodes = nil
	p.lines = nil
	p.selectedLine = ""
	p.linesLoading = false
	p.linesGen++
	p.watched = watchlog.Open(p.deps.WatchPath).Seen(ref)
	p.loading, p.err, p.started = false, nil, false
	p.tab, p.expanded, p.selected = tabOverview, false, -1
	p.segment, p.epDesc, p.kindFilter, p.issueFilter = 0, false, -1, -1
	p.Start()
}

// RefreshWatch reloads the per-episode watch log for the current title, so
// durations and watched flags recorded by the player appear on return.
func (p *Page) RefreshWatch() {
	if p.ref.IsZero() {
		return
	}
	p.watched = watchlog.Open(p.deps.WatchPath).Seen(p.ref)
	p.invalidate()
}

// Start loads the detail and its episodes once.
func (p *Page) Start() {
	if p.started || p.ref.IsZero() {
		return
	}
	p.started = true
	p.reload()
}

// Retry forgets the failed answer and asks again.
func (p *Page) Retry() {
	p.started = false
	p.Start()
}

func (p *Page) reload() {
	src := p.currentSource()
	if src == nil {
		p.err, p.loading = errNoSource, false
		p.invalidate()
		return
	}
	p.gen++
	gen := p.gen
	ref := p.ref
	p.loading, p.err = true, nil
	p.invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		found, err := src.Detail(ctx, ref)
		var episodes []source.Episode
		if err == nil {
			episodes, err = src.Episodes(ctx, ref)
		}
		p.deps.Run(func() {
			if gen != p.gen {
				return // a newer Open or source switch took over
			}
			p.loading = false
			if err != nil {
				p.err = err
				p.detail, p.episodes = source.Detail{}, nil
				p.lines, p.selectedLine, p.linesLoading = nil, "", false
			} else {
				p.detail, p.episodes = found, episodes
				p.selected = p.resumeIndex()
				p.probeLines()
			}
			p.invalidate()
		})
	}()
}

// probeLines resolves the currently selected episode asynchronously to discover
// available playback lines without blocking the page load.
func (p *Page) probeLines() {
	src := p.currentSource()
	if src == nil || p.selected < 0 || p.selected >= len(p.episodes) {
		p.lines, p.selectedLine, p.linesLoading = nil, "", false
		return
	}
	ep := p.episodes[p.selected]
	p.linesGen++
	gen := p.linesGen
	p.linesLoading = true
	p.invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		playback, err := src.Resolve(ctx, ep, "")
		p.deps.Run(func() {
			if gen != p.linesGen {
				return
			}
			p.linesLoading = false
			if err != nil || len(playback.Lines) == 0 {
				p.lines = nil
				p.selectedLine = ""
				p.invalidate()
				return
			}
			p.lines = playback.Lines
			keep := false
			for _, line := range p.lines {
				if line.ID == p.selectedLine {
					keep = true
					break
				}
			}
			if !keep {
				p.selectedLine = playback.Line.ID
				if p.selectedLine == "" {
					for _, line := range p.lines {
						if line.Default {
							p.selectedLine = line.ID
							break
						}
					}
				}
				if p.selectedLine == "" && len(p.lines) > 0 {
					p.selectedLine = p.lines[0].ID
				}
			}
			p.invalidate()
		})
	}()
}

// resumeIndex finds the episode the viewer was last on, else the first.
func (p *Page) resumeIndex() int {
	if len(p.episodes) == 0 {
		return -1
	}
	if p.deps.Library != nil {
		if progress, ok := p.deps.Library.ProgressOf(p.ref); ok {
			for i, episode := range p.episodes {
				if episode.ID == progress.Episode.ID || (episode.Number != 0 && episode.Number == progress.Episode.Number) {
					return i
				}
			}
		}
	}
	return 0
}

// Play asks the player to open episode i with the currently chosen source and line.
func (p *Page) Play(i int) {
	if i < 0 || i >= len(p.episodes) {
		return
	}
	p.selected = i
	if p.deps.OnPlayLine != nil {
		p.deps.OnPlayLine(p.currentSource(), p.detail, p.episodes, i, p.selectedLine)
		return
	}
	if p.deps.OnPlay != nil {
		p.deps.OnPlay(p.detail, p.episodes, i)
	}
}

// PlaySelected opens the chosen episode, defaulting to the first.
func (p *Page) PlaySelected() {
	if p.selected < 0 && len(p.episodes) > 0 {
		p.selected = 0
	}
	p.Play(p.selected)
}

// Back leaves the title page.
func (p *Page) Back() {
	if p.deps.OnBack != nil {
		p.deps.OnBack()
	}
}

// SelectTab switches the pill rail.
func (p *Page) SelectTab(i int) {
	if i < 0 || i >= tabCount || i == p.tab {
		return
	}
	p.tab = i
	p.invalidate()
}

// ToggleExpanded shows the full synopsis or cuts it back to a few lines.
func (p *Page) ToggleExpanded() {
	p.expanded = !p.expanded
	p.invalidate()
}

// IsFollowing reports whether the viewer follows this title.
func (p *Page) IsFollowing() bool {
	return p.deps.Library != nil && p.deps.Library.IsFollowing(p.ref)
}

// ToggleFollow adds or drops the title from the followed set.
func (p *Page) ToggleFollow() {
	if p.deps.Library == nil || p.ref.IsZero() {
		return
	}
	if p.deps.Library.IsFollowing(p.ref) {
		if err := p.deps.Library.Unfollow(p.ref); err == nil {
			p.invalidate()
		}
		return
	}
	if err := p.deps.Library.Follow(library.Follow{
		Media: p.ref, Title: p.detail.Title, PosterURL: p.detail.PosterURL,
	}); err == nil {
		p.invalidate()
	}
}

func (p *Page) invalidate() {
	if p.redraw != nil {
		p.redraw()
	}
}
