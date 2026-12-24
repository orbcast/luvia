package player

import (
	"context"
	"log"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/source"
)

// stream is one episode on its way to the screen: which lines were tried, and
// since when the viewer waits.
type stream struct {
	// gen drops the answer of a resolve given up.
	gen      uint64
	playback source.Playback
	// passed are the lines that gave no picture, skipped by the next resolve.
	passed []string
	// lastFailure is what the engine said of the last of them.
	lastFailure error
	resolving   bool
	// openedAt is when the wait began, bufferedAt when the engine was asked,
	// and stallAt when the picture was last seen to stop, at stallPos.
	openedAt, bufferedAt, stallAt time.Time
	stallPos                      time.Duration
	drew                          bool
}

// drop gives up what is being resolved or opened, and the picture.
func (p *Page) drop() {
	p.gen++
	p.resolving = false
	p.release()
	p.notice.Set(noticeNone)
	p.failure.Set(nil)
}

func (p *Page) release() {
	if v := p.player.Peek(); v != nil {
		p.player.Set(nil)
		v.Close()
	}
	p.bufferedAt, p.stallAt, p.stallPos, p.drew = time.Time{}, time.Time{}, 0, false
}

// fail says why the episode does not play.
func (p *Page) fail(why notice, err error) {
	p.release()
	p.waiting.Set(waitNone)
	p.failure.Set(err)
	p.notice.Set(why)
}

// resolve finds an address for the current episode and opens it.
func (p *Page) resolve() {
	p.drop()
	if p.deps.Source == nil {
		p.fail(noticeOther, errNoSource)
		return
	}
	episode, ok := p.current()
	if !ok {
		p.fail(noticeUnavailable, nil)
		return
	}
	gen, src, line, passed, known := p.gen, p.deps.Source, p.line.Peek(), p.passed, p.playback
	p.resolving = true
	p.openedAt = p.now()
	p.waiting.Set(waitOpening)
	began := time.Now()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		playback, used, err := address(ctx, src, episode, line, passed, known)
		p.deps.Run(func() {
			if gen != p.gen {
				return
			}
			p.resolving = false
			log.Printf("player_resolve_done ref=%s ep=%s err=%v elapsed=%s", episode.Media, episode.ID, err, time.Since(began).Round(time.Millisecond))
			if err != nil {
				p.fail(noticeFor(err), err)
				return
			}
			p.playback = playback
			p.lines.Set(playback.Lines)
			if playback.URL == "" && len(passed) > 0 {
				p.giveUp()
				return
			}
			// The line named is the one the picture comes from, whatever was
			// asked for.
			p.line.Set(playback.Line.ID)
			p.keep()
			p.loadComments(episode, gen)
			p.warmNext(used, gen)
			p.openStream(episode)
		})
	}()
}

// address resolves an episode on a line, or on the first that answers with media
// once some have been passed over. It returns the line it asked for.
func address(ctx context.Context, src source.Source, episode source.Episode, line string, passed []string, known source.Playback) (source.Playback, string, error) {
	playback := known
	if line != "" || len(passed) == 0 {
		var err error
		playback, err = src.Resolve(ctx, episode, line)
		if source.IsKind(err, source.ErrNotFound) && line != "" {
			// A line's id belongs to one episode's list: the next episode
			// starts on its own default line.
			line = ""
			playback, err = src.Resolve(ctx, episode, "")
		}
		if err != nil {
			return playback, line, err
		}
	}
	if len(passed) == 0 && mediaOffers(ctx, probeTarget{url: playback.URL, headers: playback.Headers}) {
		return playback, line, nil
	}
	// Some lines answer with a poster or nothing while claiming a video.
	if passesOver(passed, playback.Line.ID) {
		playback = source.Playback{Lines: playback.Lines}
	}
	playback, err := firstPlayable(ctx, src, episode, playback, passed)
	return playback, line, err
}

// openStream hands the address to the engine, which returns at once and loads in
// threads of its own. The player it comes in is made of signals, so it is made
// on the main thread like every other.
func (p *Page) openStream(episode source.Episode) {
	url := p.playback.URL
	if url != "" && p.deps.Cache != nil {
		url = p.deps.Cache.ProxyURLWithHeaders(url, p.playback.Headers)
	}
	began := time.Now()
	var v *ui.VideoPlayer
	err := errNoURL
	if url != "" {
		v, err = p.deps.OpenVideo(url)
	}
	log.Printf("player_open_done ref=%s err=%v elapsed=%s", episode.Media, err, time.Since(began).Round(time.Millisecond))
	if err != nil {
		p.lastFailure = err
		p.nextLine()
		return
	}
	p.bufferedAt = p.now()
	v.SetVolume(p.volume.Peek()).SetMuted(p.muted.Peek()).SetRate(p.rate.Peek())
	if p.playing.Peek() {
		v.Play()
	} else {
		v.Pause()
	}
	p.player.Set(v)
}

// nextLine gives up on the line playing for the next that answers, or says what
// went wrong when there is none.
func (p *Page) nextLine() {
	line := p.line.Peek()
	if line == "" || passesOver(p.passed, line) {
		p.giveUp()
		return
	}
	p.keepPlace()
	p.passed = append(append([]string(nil), p.passed...), line)
	for _, l := range p.playback.Lines {
		if l.ID != "" && !passesOver(p.passed, l.ID) {
			p.line.Set("")
			p.resolve()
			return
		}
	}
	p.giveUp()
}

// giveUp is the last word once no line is left.
func (p *Page) giveUp() {
	why, err := noticeNoFrame, errNoFrame
	if p.lastFailure != nil {
		err = p.lastFailure
		if why = noticeFor(err); why == noticeOther {
			why = noticeFailed
		}
	}
	episode, _ := p.current()
	log.Printf("player_playback_failed ref=%s ep=%s line=%s notice=%d err=%v", episode.Media, episode.ID, p.line.Peek(), why, err)
	p.fail(why, err)
}

// tick looks at the engine a few times a second. It reports neither a first
// picture that never comes nor one that stopped, so the player times both.
func (p *Page) tick() {
	p.look()
	if p.waiting.Peek() != waitNone {
		p.ticks.Set(p.ticks.Peek() + 1)
	}
}

func (p *Page) look() {
	if p.resolving || p.notice.Peek() != noticeNone || p.bufferedAt.IsZero() {
		return
	}
	v := p.player.Peek()
	if v == nil {
		if p.now().Sub(p.bufferedAt) >= firstFrameTimeout {
			// The open has not returned, so no line of it can be judged.
			p.fail(noticeNoFrame, errNoFrame)
		}
		return
	}
	if err := v.Err(); err != nil {
		log.Printf("player_engine_error line=%s err=%v", p.line.Peek(), err)
		p.lastFailure = err
		p.nextLine()
		return
	}
	if !ui.Untrack(v.Ready) {
		if p.now().Sub(p.bufferedAt) >= firstFrameTimeout {
			p.lastFailure = nil
			p.nextLine()
		}
		return
	}
	if !p.drew {
		p.drew = true
		log.Printf("player_first_frame open_to_frame=%s total=%s", p.now().Sub(p.bufferedAt).Round(time.Millisecond), p.now().Sub(p.openedAt).Round(time.Millisecond))
		if p.resume > 0 {
			v.Seek(p.resume)
			p.resume = 0
		}
	}
	switch still := p.stoodStill(v); {
	case still >= stallTimeout:
		p.lastFailure = nil
		p.nextLine()
		return
	case still >= stallShown:
		p.waiting.Set(waitBuffering)
	default:
		p.waiting.Set(waitNone)
	}
	p.noteWatched()
	if p.playing.Peek() && p.now().Sub(p.kept) >= keepEvery {
		p.keep()
	}
}

// stoodStill is how long the picture has not moved though it should. The engine
// cannot be asked: it calls a still picture playing, and a moving one buffering.
func (p *Page) stoodStill(v *ui.VideoPlayer) time.Duration {
	at, total := ui.Untrack(p.position), ui.Untrack(p.duration)
	if !v.Playing() || total > 0 && at >= total {
		p.stallAt = time.Time{}
		return 0
	}
	if p.stallAt.IsZero() || at != p.stallPos {
		p.stallAt, p.stallPos = p.now(), at
		return 0
	}
	return p.now().Sub(p.stallAt)
}

// warmNext stores the start of the episode likely to come next, on the line just
// used.
func (p *Page) warmNext(line string, gen uint64) {
	i := p.index.Peek() + 1
	if p.deps.Cache == nil || i >= len(p.episodes) {
		return
	}
	src, cache, next := p.deps.Source, p.deps.Cache, p.episodes[i]
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		playback, err := src.Resolve(ctx, next, line)
		if err != nil {
			return
		}
		p.deps.Run(func() {
			if gen == p.gen {
				cache.PrefetchWithHeaders(playback.URL, playback.Headers)
			}
		})
	}()
}

// since is how long the viewer has waited.
func (p *Page) since() time.Duration {
	from := p.openedAt
	if p.waiting.Peek() == waitBuffering {
		from = p.stallAt
	}
	if from.IsZero() {
		return 0
	}
	return p.now().Sub(from)
}
