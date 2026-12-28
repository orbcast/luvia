package player

import (
	"log"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	// noAim is no place the picture is on its way to.
	noAim = time.Duration(-1)
	// aimSlack is how near two places are the same one.
	aimSlack = 20 * time.Millisecond
	// aimSpan is how far past the place asked for a picture has arrived and
	// gone on, rather than not left yet.
	aimSpan = 3 * time.Second
	// aimPatience is how long the hand on the track waits for a picture before
	// it asks for the next.
	aimPatience = 600 * time.Millisecond
	// aimPaused is the same for a picture that stands, which does not show by
	// moving on that it has come.
	aimPaused = 150 * time.Millisecond
)

// take notes that the picture was sent to at. Until it is there, that is where
// the track and the comments stand.
func (p *Page) take(at time.Duration) {
	p.aim.Set(at)
	p.aimedAt = p.now()
}

// arrived reports whether a picture standing at at has come to aim and moved on.
func arrived(at, aim time.Duration) bool { return at > aim && at < aim+aimSpan }

// land clears the place asked for once the picture runs on from it.
func (p *Page) land(v *ui.VideoPlayer) {
	aim := p.aim.Peek()
	if aim == noAim {
		return
	}
	at, since := ui.Untrack(p.shown), p.now().Sub(p.aimedAt)
	if arrived(at, aim) {
		gone := time.Duration(float64(at-aim) / p.effectiveRate())
		log.Printf("player_landed at=%s elapsed=%s", aim.Round(time.Millisecond), max(since-gone, 0).Round(time.Millisecond))
		p.aim.Set(noAim)
		if p.rateDirty {
			p.applyRate(p.effectiveRate())
		}
	} else if !v.Playing() && since > time.Second {
		p.aim.Set(noAim)
		if p.rateDirty {
			p.applyRate(p.effectiveRate())
		}
	}
}

// free reports whether the picture can be sent on: another place asked for
// before it is there throws away what was loaded for this one.
func (p *Page) free() bool {
	aim, since := p.aim.Peek(), p.now().Sub(p.aimedAt)
	if aim == noAim || since >= aimPatience || arrived(ui.Untrack(p.shown), aim) {
		return true
	}
	return !p.playing.Peek() && since >= aimPaused
}
