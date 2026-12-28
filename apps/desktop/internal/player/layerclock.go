package player

import "time"

const (
	// clockJump is how far the picture may lie from where the comments stand
	// before they go there at once. Less is made up while they move.
	clockJump = 120 * time.Millisecond
	// clockEase is how long making up for a difference takes, about.
	clockEase = 250 * time.Millisecond
	// clockLead is how long the comments go on over a report that stands: an
	// engine may tell its place in steps, but no longer ones than this.
	clockLead = 100 * time.Millisecond
)

// layerClock is where the comments stand: at the picture's place, without the
// unevenness of its reports. It runs at the pace being played and is drawn to
// each report, so that it neither steps nor strays.
type layerClock struct {
	// at is where the clock stands, since sampled.
	at      time.Duration
	sampled time.Time
	// last is the newest report that moved, and told when it came.
	last time.Duration
	told time.Time
	rate float64
	ok   bool
}

// read carries the clock to now, given what the player reports.
func (c *layerClock) read(sample time.Duration, now time.Time, rate float64) time.Duration {
	if rate <= 0 {
		rate = 1
	}
	if !c.ok || rate != c.rate {
		c.start(sample, now, rate)
		return c.at
	}
	if sample != c.last {
		c.last, c.told = sample, now
	}
	stood, step := max(now.Sub(c.told), 0), max(now.Sub(c.sampled), 0)
	c.sampled = now
	if stood > clockLead && sample <= c.at && c.at-sample <= clockJump {
		// The picture stands, and the comments with it.
		return c.at
	}
	walked := c.at + fraction(step, rate)
	off := sample + fraction(min(stood, clockLead), rate) - walked
	if off.Abs() > clockJump {
		c.start(sample, now, rate)
		return c.at
	}
	c.at = walked + fraction(off, min(1, float64(step)/float64(clockEase)))
	return c.at
}

// start puts the clock at a report.
func (c *layerClock) start(sample time.Duration, now time.Time, rate float64) {
	*c = layerClock{at: sample, sampled: now, last: sample, told: now, rate: rate, ok: true}
}

// advancing reports whether the picture moves, or is about to, and the comments
// with it.
func (p *Page) advancing() bool {
	if !p.playing.Get() || p.scrubbing.Get() || p.waiting.Get() == waitOpening || p.notice.Get() != noticeNone {
		return false
	}
	v := p.player.Get()
	return p.playhead != nil || v != nil && v.Ready() && v.IsPlaying()
}

// layerPosition is where the comments stand: where the picture does, under the
// hand while it holds the track, and at the place asked for until the picture is
// there.
func (p *Page) layerPosition(now time.Time) time.Duration {
	at, rate := p.position(), p.effectiveRate()
	switch aim := p.aim.Peek(); {
	case p.scrubbing.Peek():
		p.layer.ok = false
		return fraction(p.duration(), p.scrub.Peek())
	case aim != noAim && at == aim:
		p.layer.start(at, now, rate)
	case p.advancing():
		return p.layer.read(at, now, rate)
	case !p.layer.ok || (at-p.layer.at).Abs() > clockJump:
		p.layer.start(at, now, rate)
	default:
		p.layer.sampled, p.layer.told = now, now
	}
	return p.layer.at
}
