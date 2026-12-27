package player

import (
	"context"
	"errors"
	"log"
	"slices"
	"sort"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/danmaku"
	"luvia/apps/desktop/internal/source"
)

// commentWhy says why the layer over the picture carries what it does.
type commentWhy int

const (
	commentLoading commentWhy = iota
	commentReady
	// commentNoMatch is a title nobody outside knows, commentNoEpisode one
	// known without this episode.
	commentNoMatch
	commentNoEpisode
	commentEmpty
	commentFailed
	commentUnsupported
)

// comments are an episode's comments, or why there are none.
type comments struct {
	items []source.Danmaku
	why   commentWhy
}

// windowRetryDelay cools down a failed window fetch before one retry so a
// transient timeout recovers without hammering the upstream every tick.
const (
	windowRetryDelay  = 15 * time.Second
	maxWindowAttempts = 2
)

// commentStream tracks playhead-driven lazy loading for an episode whose source
// exposes timed manifest windows.
type commentStream struct {
	src      source.WindowedManifest
	episode  source.Episode
	windows  []source.DanmakuWindow
	loaded   map[int]bool
	inFlight map[int]bool
	attempts map[int]int
	retryAt  map[int]time.Time
	items    map[int][]source.Danmaku
}

// loadComments fills the layer over the picture. Three things can feed it: the
// comments the source itself publishes on a timeline, its review list, and a
// lookup on a site that pins comments to a moment.
//
// When the source exposes timed manifest windows, only the window covering the
// playhead (plus the next window prefetched) is fetched upfront so dense shows
// never truncate past the opening minute.
func (p *Page) cancelComments() {
	p.commentGen++
	if p.commentCancel != nil {
		p.commentCancel()
		p.commentCancel = nil
	}
	p.commentCtx = nil
	p.cstream = commentStream{}
}

func (p *Page) loadComments(episode source.Episode, _ uint64) {
	if p.commentEp.Media == episode.Media && p.commentEp.ID == episode.ID &&
		(p.commentCancel != nil || p.cstream.src != nil || p.comments.Peek().why != commentLoading) {
		return
	}
	p.cancelComments()
	asked := p.commentGen
	p.commentEp = episode
	p.comments.Set(comments{})
	src, lookup, title := p.deps.Source, p.deps.Danmaku, p.title.Peek().Title
	windowed, _ := src.(source.WindowedManifest)
	commenter, _ := src.(source.Commenter)
	publisher, _ := src.(source.Manifest)
	if lookup == nil && windowed == nil && commenter == nil && publisher == nil {
		p.comments.Set(comments{why: commentUnsupported})
		return
	}
	startAt := max(p.resume, ui.Untrack(p.position))
	ctx, cancel := context.WithCancel(context.Background())
	p.commentCtx = ctx
	p.commentCancel = cancel
	go func() {
		if windowed != nil {
			reqCtx, reqCancel := context.WithTimeout(ctx, requestTimeout)
			windows, err := windowed.DanmakuWindows(reqCtx, episode)
			reqCancel()
			if err == nil && hasTimedWindows(windows) && !allWindowsEmpty(windows) {
				initial := windowIndexAt(windows, startAt)
				var firstItems []source.Danmaku
				var firstErr error
				firstOK := false
				if initial >= 0 && windows[initial].Count != 0 {
					segCtx, segCancel := context.WithTimeout(ctx, requestTimeout)
					got, segErr := windowed.DanmakuSegment(segCtx, episode, windows[initial])
					segCancel()
					if segErr == nil {
						firstItems = got
						firstOK = true
					} else {
						firstErr = segErr
					}
				}
				p.deps.Run(func() {
					if asked != p.commentGen || !p.live {
						return
					}
					cs := commentStream{
						src:      windowed,
						episode:  episode,
						windows:  windows,
						loaded:   make(map[int]bool, len(windows)),
						inFlight: make(map[int]bool),
						attempts: make(map[int]int),
						retryAt:  make(map[int]time.Time),
						items:    make(map[int][]source.Danmaku),
					}
					for i, w := range windows {
						if w.Count == 0 {
							cs.loaded[i] = true
						}
					}
					if initial >= 0 {
						if firstOK {
							cs.attempts[initial] = 1
							cs.loaded[initial] = true
							cs.items[initial] = firstItems
						} else if windows[initial].Count != 0 {
							cs.attempts[initial] = 1
							cs.retryAt[initial] = p.now().Add(windowRetryDelay)
						}
					}
					p.cstream = cs
					log.Printf("danmaku_windows_ready windows=%d initial=%d first_items=%d first_ok=%v first_err=%v", len(windows), initial, len(firstItems), firstOK, firstErr)
					p.publishMergedComments()
					p.ensureCommentWindows(startAt)
				})
				return
			}
		}
		reqCtx, reqCancel := context.WithTimeout(ctx, requestTimeout)
		items, why := commentsFor(reqCtx, lookup, commenter, publisher, title, episode)
		reqCancel()
		p.deps.Run(func() {
			if asked == p.commentGen {
				p.commentCancel = nil
				p.commentCtx = nil
				cancel()
				if p.live {
					p.comments.Set(comments{items, why})
				}
			} else {
				cancel()
			}
		})
	}()
}

// ensureCommentWindows fetches the window containing at and prefetches the
// immediately following window so playback never hits an empty boundary.
func (p *Page) ensureCommentWindows(at time.Duration) {
	cs := p.cstream
	if cs.src == nil || len(cs.windows) == 0 || p.commentCtx == nil {
		return
	}
	cur := windowIndexAt(cs.windows, at)
	if cur < 0 {
		return
	}
	targets := []int{cur}
	if cur+1 < len(cs.windows) {
		targets = append(targets, cur+1)
	}
	ctx, asked := p.commentCtx, p.commentGen
	now := p.now()
	for _, idx := range targets {
		if cs.loaded[idx] || cs.inFlight[idx] {
			continue
		}
		if tries := cs.attempts[idx]; tries >= maxWindowAttempts {
			continue
		} else if tries > 0 && now.Before(cs.retryAt[idx]) {
			continue
		}
		cs.inFlight[idx] = true
		cs.attempts[idx]++
		window := cs.windows[idx]
		src, ep := cs.src, cs.episode
		go func(idx int, window source.DanmakuWindow) {
			reqCtx, reqCancel := context.WithTimeout(ctx, requestTimeout)
			items, err := src.DanmakuSegment(reqCtx, ep, window)
			reqCancel()
			p.deps.Run(func() {
				if asked != p.commentGen || !p.live {
					return
				}
				delete(p.cstream.inFlight, idx)
				if err != nil {
					log.Printf("danmaku_window_failed idx=%d from=%s to=%s attempt=%d err=%v", idx, window.From, window.To, p.cstream.attempts[idx], err)
					if p.cstream.attempts[idx] < maxWindowAttempts {
						p.cstream.retryAt[idx] = p.now().Add(windowRetryDelay)
					}
					return
				}
				log.Printf("danmaku_window_loaded idx=%d from=%s to=%s items=%d", idx, window.From, window.To, len(items))
				delete(p.cstream.retryAt, idx)
				p.cstream.loaded[idx] = true
				p.cstream.items[idx] = items
				p.publishMergedComments()
			})
		}(idx, window)
	}
}

func (p *Page) publishMergedComments() {
	total := 0
	for i := range p.cstream.windows {
		total += len(p.cstream.items[i])
	}
	merged := make([]source.Danmaku, 0, total)
	for i := range p.cstream.windows {
		merged = append(merged, p.cstream.items[i]...)
	}
	sort.SliceStable(merged, func(i, j int) bool { return merged[i].At < merged[j].At })
	p.comments.Set(comments{items: merged, why: commentReady})
}

func hasTimedWindows(windows []source.DanmakuWindow) bool {
	return slices.ContainsFunc(windows, func(w source.DanmakuWindow) bool { return w.To > w.From })
}

func allWindowsEmpty(windows []source.DanmakuWindow) bool {
	return len(windows) == 0 || !slices.ContainsFunc(windows, func(w source.DanmakuWindow) bool { return w.Count != 0 })
}

func windowIndexAt(windows []source.DanmakuWindow, at time.Duration) int {
	if len(windows) == 0 {
		return -1
	}
	if at < windows[0].From {
		return 0
	}
	for i, w := range windows {
		if w.From <= at && at < w.To {
			return i
		}
	}
	if at >= windows[len(windows)-1].To {
		return len(windows) - 1
	}
	return -1
}

// commentsFor asks the source's own timeline first, the lookup second and the
// rule's review list last, and reports what came back. A lookup that matched
// the title but carries nothing for this episode is a different answer from one
// that matched nothing at all, and the panel says which. Neither the lookup nor
// the review list is the source of truth: the source's own timeline is.
func commentsFor(ctx context.Context, lookup danmaku.Source, commenter source.Commenter, publisher source.Manifest, title string, episode source.Episode) ([]source.Danmaku, commentWhy) {
	if items, ok := publishedComments(ctx, publisher, episode); ok {
		return items, commentReady
	}
	if lookup == nil {
		return ruleComments(ctx, commenter, episode)
	}
	// The lookup's own finding is what the panel reports when the rule has
	// nothing either: it is the layer's intended source, so its answer is the
	// one that explains the empty list.
	why := commentNoMatch
	got, err := lookup.Lookup(ctx, title, episode.Number)
	switch {
	case err != nil:
		why = commentFailed
	case got.Reason == danmaku.ReasonReady && len(got.Items) > 0:
		return got.Items, commentReady
	case got.Reason == danmaku.ReasonNoEpisode:
		why = commentNoEpisode
	case got.Reason == danmaku.ReasonEmpty:
		why = commentEmpty
	}
	if items, ruled := ruleComments(ctx, commenter, episode); ruled == commentReady {
		return items, commentReady
	}
	return nil, why
}

// publishedComments asks the source for the comments it publishes on its own
// timeline. The bool is false when it has nothing to say, so the caller falls
// through to the outside lookup rather than settling for an empty layer.
func publishedComments(ctx context.Context, publisher source.Manifest, episode source.Episode) ([]source.Danmaku, bool) {
	if publisher == nil {
		return nil, false
	}
	items, err := publisher.Manifest(ctx, episode, 0)
	if err != nil || len(items) == 0 {
		return nil, false
	}
	return items, true
}

// ruleComments asks the source rule for the comments it carries. A rule
// without a comments block answers with an unsupported error, which is a
// different finding from an episode that simply has none.
func ruleComments(ctx context.Context, commenter source.Commenter, episode source.Episode) ([]source.Danmaku, commentWhy) {
	if commenter == nil {
		return nil, commentUnsupported
	}
	items, err := commenter.Comments(ctx, episode, 0)
	if err != nil {
		var problem *source.Error
		if errors.As(err, &problem) && problem.Kind == source.ErrUnsupported {
			return nil, commentUnsupported
		}
		return nil, commentFailed
	}
	if len(items) == 0 {
		return nil, commentEmpty
	}
	return items, commentReady
}
