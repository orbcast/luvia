package player

import (
	"context"
	"log"
	"slices"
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
	// frameProgressAt when new cache bytes were last seen before the first
	// picture, and stallAt when the picture was last seen to stop, at stallPos.
	openedAt, bufferedAt, frameProgressAt, stallAt time.Time
	frameBytes                                     int64
	stallPos                                       time.Duration
	drew                                           bool
	// drewAt is when the first picture came, and warmedAt when the next
	// episode was last asked for.
	drewAt, warmedAt time.Time
	// asked is the line the address was asked on, for the next episode.
	asked string
	// openedURL is the upstream media URL handed to Cache for the current player.
	openedURL string
}

// playerAhead is how much of a video the engine holds in memory, where the cache
// keeps what comes after it on disk.
const playerAhead = 10 * time.Second

// drop gives up what is being resolved or opened, and the picture.
func (p *Page) drop() {
	p.gen++
	p.resolving = false
	p.release()
	p.notice.Set(noticeNone)
	p.failure.Set(nil)
}

func (p *Page) release() {
	p.stopBoost()
	if v := p.player.Peek(); v != nil {
		p.player.Set(nil)
		v.Close()
	}
	if opened := p.openedURL; opened != "" {
		p.openedURL = ""
		if p.deps.Cache != nil {
			p.deps.Cache.Cancel(opened)
		}
	}
	p.bufferedAt, p.frameProgressAt, p.frameBytes = time.Time{}, time.Time{}, 0
	p.stallAt, p.stallPos, p.drew, p.lastPos = time.Time{}, 0, false, 0
	p.aim.Set(noAim)
	p.rateDirty = false
	p.buffered.Set(nil)
}

// fail says why the episode does not play.
func (p *Page) fail(why notice, err error) {
	p.release()
	p.waiting.Set(waitNone)
	p.failure.Set(err)
	p.notice.Set(why)
	if episode, ok := p.current(); ok {
		p.answers.forget(episode)
	}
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
	gen, find, line, passed, known := p.gen, p.finder(p.deps.Source), p.line.Peek(), p.passed, p.playback
	p.resolving = true
	p.openedAt = p.now()
	p.waiting.Set(waitOpening)
	began := time.Now()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		playback, used, err := find.address(ctx, episode, line, passed, known)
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
			p.asked = used
			p.openStream(episode)
		})
	}()
}

// openStream hands the address to the engine, which returns at once and loads in
// threads of its own. The player it comes in is made of signals, so it is made
// on the main thread like every other.
func (p *Page) openStream(episode source.Episode) {
	url := p.playback.URL
	if url != "" && p.deps.Cache != nil {
		p.openedURL = url
		p.deps.Cache.Prepare(url, p.playback.Headers, p.resume)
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
	if p.deps.Cache != nil {
		limitBuffer(v, playerAhead)
	}
	p.bufferedAt = p.now()
	p.frameProgressAt = p.bufferedAt
	p.frameBytes = 0
	if p.deps.Cache != nil {
		p.frameBytes = p.deps.Cache.Transfer().Done
	}
	v.SetVolume(p.volume.Peek()).SetMuted(p.muted.Peek()).SetRate(p.rate.Peek())
	if p.resume > 0 {
		// Asked before anything loads, it is the only place that does.
		v.Seek(p.resume)
		p.take(p.resume)
	}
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
	if p.line.Peek() == "" && len(p.passed) > 0 {
		p.line.Set(p.passed[len(p.passed)-1])
	}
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
	p.countFrames()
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
		if p.pastTheEnd(v) {
			return
		}
		log.Printf("player_engine_error line=%s err=%v", p.line.Peek(), err)
		p.lastFailure = err
		p.nextLine()
		return
	}
	if !ui.Untrack(v.Ready) {
		if p.firstFrameTimedOut() {
			idle := p.now().Sub(p.frameProgressAt)
			if p.frameProgressAt.IsZero() {
				idle = p.now().Sub(p.bufferedAt)
			}
			log.Printf("player_first_frame_timeout line=%s elapsed=%s idle=%s bytes=%d",
				p.line.Peek(), p.now().Sub(p.bufferedAt).Round(time.Millisecond), idle.Round(time.Millisecond), p.frameBytes)
			p.lastFailure = nil
			p.nextLine()
		}
		return
	}
	if !p.drew {
		p.drew, p.drewAt = true, p.now()
		log.Printf("player_first_frame open_to_frame=%s total=%s", p.now().Sub(p.bufferedAt).Round(time.Millisecond), p.now().Sub(p.openedAt).Round(time.Millisecond))
		if p.resume > 0 {
			if at := p.shown(); at >= p.resume-time.Second {
				p.resume = 0
			} else {
				v.Seek(p.resume) // an engine that begins at the start all the same
				p.take(p.resume)
			}
		}
	} else if p.resume > 0 {
		if at := p.shown(); at >= p.resume-time.Second {
			p.resume = 0
		}
	}
	p.land(v)
	if ui.Untrack(v.Ended) {
		p.lastPos = 0
	} else if at := ui.Untrack(p.shown); at > 0 {
		p.lastPos = at
	}
	p.ensureCommentWindows(ui.Untrack(p.position))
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
	if next := bufferedSpans(v, ui.Untrack(v.Duration)); !slices.Equal(p.buffered.Peek(), next) {
		p.buffered.Set(next)
	}
	p.noteWatched()
	p.warmNext()
	if p.playing.Peek() && p.now().Sub(p.kept) >= keepEvery {
		p.keep()
	}
}

// firstFrameTimedOut reports whether waiting for the first picture should give
// up: quickly after firstFrameTimeout of silence, or after
// firstFrameMaxTimeout even while bytes keep trickling in.
func (p *Page) firstFrameTimedOut() bool {
	now := p.now()
	if p.deps.Cache != nil {
		if got := p.deps.Cache.Transfer(); got.Done > 0 && got.Done != p.frameBytes {
			p.frameBytes = got.Done
			p.frameProgressAt = now
		}
	}
	sinceProgress := p.frameProgressAt
	if sinceProgress.IsZero() {
		sinceProgress = p.bufferedAt
	}
	return now.Sub(sinceProgress) >= firstFrameTimeout || now.Sub(p.bufferedAt) >= firstFrameMaxTimeout
}

// pastTheEnd starts from the beginning a stream asked to begin after its end,
// which the engine calls a failure: the place was kept on a longer cut.
func (p *Page) pastTheEnd(v *ui.VideoPlayer) bool {
	total := ui.Untrack(v.Duration)
	if p.drew || total <= 0 || p.resume < total-time.Second {
		return false
	}
	log.Printf("player_resume_past_end at=%s total=%s", p.resume, total)
	episode, _ := p.current()
	p.release()
	p.resume = 0
	p.waiting.Set(waitOpening)
	p.openStream(episode)
	return true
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

const (
	// warmAfter is how long the picture runs before the next episode shares the
	// network with it, and nearEnd how close to its end the next is surely
	// wanted.
	warmAfter = 5 * time.Second
	nearEnd   = 90 * time.Second
)

// warmNext stores the start of the episode likely to come next, on the line just
// used: once the picture runs, and again near its end, when the address given
// then has run out.
func (p *Page) warmNext() {
	i := p.index.Peek() + 1
	if p.deps.Cache == nil || i >= len(p.episodes) || p.now().Sub(p.drewAt) < warmAfter {
		return
	}
	total := ui.Untrack(p.duration)
	ending := total > 0 && total-ui.Untrack(p.position) < nearEnd
	if !p.warmedAt.IsZero() && (!ending || p.now().Sub(p.warmedAt) < answerLife) {
		return
	}
	p.warmedAt = p.now()
	find, cache, next, line, gen := p.finder(p.deps.Source), p.deps.Cache, p.episodes[i], p.asked, p.gen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		playback, err := find.resolve(ctx, next, line)
		if err != nil {
			return
		}
		p.deps.Run(func() {
			switch {
			case gen != p.gen:
			case ending:
				cache.Prepare(playback.URL, playback.Headers, 0)
			default:
				cache.PrefetchWithHeaders(playback.URL, playback.Headers)
			}
		})
	}()
}

// Ahead asks where an episode plays that the viewer has before them, and has
// the beginning of it fetched, so that opening it finds both done. It is safe
// from any goroutine.
func (p *Page) Ahead(ctx context.Context, src source.Source, episode source.Episode, line string) (source.Playback, error) {
	find := p.finder(src)
	playback, err := find.resolve(ctx, episode, line)
	if err == nil && p.deps.Cache != nil {
		go find.offers(context.WithoutCancel(ctx), probeTarget{url: playback.URL, headers: playback.Headers})
	}
	return playback, err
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
