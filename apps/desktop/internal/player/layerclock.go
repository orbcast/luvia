package player

import "time"

const (
	// clockJump is how far the picture may move while the comments stand
	// (paused, or between frames) before the clock is put at the new place at
	// once rather than eased there.
	clockJump = 120 * time.Millisecond
	// clockEase is how long making up for a difference takes, about.
	clockEase = 250 * time.Millisecond
	// clockLead is how long the comments go on over a report that stands: an
	// engine may tell its place in steps, but no longer ones than this.
	clockLead = 100 * time.Millisecond
	// clockSeek is a difference walking cannot explain: the picture went
	// somewhere else, and the comments go there at once.
	clockSeek = 2 * time.Second
	// clockSettle is how long after a pace change the picture is taken as
	// finding its new pace. An engine may hold its reports there while it
	// retimes (Media Foundation re-seeks on a rate change), and the comments
	// walk on over that instead of standing with a report that is only
	// catching up.
	clockSettle = 500 * time.Millisecond
	// clockSlip is the share of the pace a difference may take back while
	// the comments catch up: at most this much faster or slower, so they
	// never stand still or step backward on the way.
	clockSlip = 0.25
)

// clockJumpFor scales the jump threshold with playback speed above 1x so the
// lead of a standing report never outgrows it at faster rates.
func clockJumpFor(rate float64) time.Duration {
	if rate <= 1 {
		return clockJump
	}
	return fraction(clockJump, rate)
}

// layerClock is where the comments stand: a play head walked from the wall
// clock at the pace being played and drawn to the picture's reports. Engines
// report differently and may step, hold while they retime, or step back
// around a pace change; the clock moves on at the pace the viewer asked for
// and takes any difference back at a bounded slip, so it never stands or
// steps backward on the way.
type layerClock struct {
	// at is where the clock stands, since sampled.
	at      time.Duration
	sampled time.Time
	// last is the newest report that moved, and told when it came.
	last time.Duration
	told time.Time
	// settle is until when a pace change is taken to be settling, and a
	// standing report is not taken for a picture that stands.
	settle time.Time
	rate   float64
	jump   time.Duration
	ok     bool
}

// read carries the clock to now, given what the player reports.
func (c *layerClock) read(sample time.Duration, now time.Time, rate float64) time.Duration {
	if rate <= 0 {
		rate = 1
	}
	jump := clockJumpFor(rate)
	if !c.ok {
		c.start(sample, now, rate)
		return c.at
	}
	prevRate := c.rate
	step := max(now.Sub(c.sampled), 0)
	moved := sample != c.last
	if moved {
		c.last, c.told = sample, now
	}
	stood := max(now.Sub(c.told), 0)
	c.sampled = now

	// The stretch since the last look was played at the old pace; only what
	// follows goes at the new one. A picture that was still running when the
	// pace changed may take a moment to report at the new pace, so let the
	// comments walk on over that rather than stand with the stale report.
	walkRate, leadRate := rate, rate
	if rate != prevRate {
		walkRate = prevRate
		if !moved {
			leadRate = prevRate
		}
		if stood <= clockLead {
			c.settle = now.Add(clockSettle)
		}
	}
	c.rate, c.jump = rate, jump
	settling := now.Before(c.settle)
	walked := c.at + fraction(step, walkRate)
	if !settling && stood > clockLead && sample <= walked {
		// The picture stands, and the comments with it.
		return c.at
	}
	off := sample + fraction(min(stood, clockLead), leadRate) - walked
	if off.Abs() > clockSeek {
		c.start(sample, now, rate)
		return c.at
	}
	if settling {
		c.at = walked
		return c.at
	}
	// Draw toward the picture by what the frame allows, capped so that a
	// difference the comments owe (a stall that ended, or an engine that
	// settled behind) is taken back without stopping or stepping backward.
	adjust := fraction(off, min(1, float64(step)/float64(clockEase)))
	slip := fraction(step, rate*clockSlip)
	c.at = walked + min(max(adjust, -slip), slip)
	return c.at
}

// start puts the clock at a report.
func (c *layerClock) start(sample time.Duration, now time.Time, rate float64) {
	if rate <= 0 {
		rate = 1
	}
	*c = layerClock{at: sample, sampled: now, last: sample, told: now, rate: rate, jump: clockJumpFor(rate), ok: true}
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
	case !p.layer.ok || (at-p.layer.at).Abs() > max(p.layer.jump, clockJumpFor(rate)):
		p.layer.start(at, now, rate)
	default:
		p.layer.sampled, p.layer.told = now, now
		p.layer.rate, p.layer.jump = rate, clockJumpFor(rate)
	}
	return p.layer.at
}
