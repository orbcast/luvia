package player

import (
	"context"
	"sync"
	"time"

	"luvia/apps/desktop/internal/source"
)

const (
	// answerLife is how long an address is taken to stay good. Most carry a
	// signature that runs out, and few say when.
	answerLife = 2 * time.Minute
	maxAnswers = 64
)

// answers remembers where episodes play, so that asking ahead of the viewer
// spares them the wait. It is safe from any goroutine.
type answers struct {
	now func() time.Time

	mu   sync.Mutex
	kept map[question]*answer
}

type question struct {
	source string
	media  source.Ref
	id     string
	line   string
}

type answer struct {
	done     chan struct{}
	playback source.Playback
	err      error
	until    time.Time
}

func newAnswers(now func() time.Time) *answers {
	return &answers{now: now, kept: map[question]*answer{}}
}

func ask(src source.Source, e source.Episode, line string) question {
	return question{src.ID(), e.Media, e.ID, line}
}

// resolve is src's answer, one given lately, or the one being waited for
// already.
func (a *answers) resolve(ctx context.Context, src source.Source, e source.Episode, line string) (source.Playback, error) {
	q := ask(src, e, line)
	for {
		a.mu.Lock()
		held := a.kept[q]
		if held == nil || held.past(a.now()) {
			if len(a.kept) >= maxAnswers {
				clear(a.kept)
			}
			held = &answer{done: make(chan struct{})}
			a.kept[q] = held
			a.mu.Unlock()
			return a.fetch(ctx, src, e, q, held)
		}
		a.mu.Unlock()
		select {
		case <-held.done:
		case <-ctx.Done():
			return source.Playback{}, ctx.Err()
		}
		if held.err == nil {
			return held.playback, nil
		}
		// Whoever asked may only have given up: this one asks again.
	}
}

// past reports whether an answer that came is too old, or none.
func (h *answer) past(now time.Time) bool {
	return h.came() && (h.err != nil || now.After(h.until))
}

func (h *answer) came() bool {
	select {
	case <-h.done:
		return true
	default:
		return false
	}
}

func (a *answers) fetch(ctx context.Context, src source.Source, e source.Episode, q question, held *answer) (source.Playback, error) {
	playback, err := src.Resolve(ctx, e, q.line)
	a.mu.Lock()
	defer a.mu.Unlock()
	life := answerLife
	if playback.ExpiresIn > 0 {
		life = min(life, playback.ExpiresIn/2)
	}
	held.playback, held.err, held.until = playback, err, a.now().Add(life)
	close(held.done)
	if err == nil && q.line == "" && playback.Line.ID != "" {
		// The line it chose by itself is the one the next episode is asked for.
		q.line = playback.Line.ID
		a.kept[q] = held
	}
	return playback, err
}

// forget drops what is known of an episode whose address did not play.
func (a *answers) forget(e source.Episode) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for q, held := range a.kept {
		if q.media == e.Media && q.id == e.ID && held.came() {
			delete(a.kept, q)
		}
	}
}
