package player

import "time"

const (
	// boostDelay is how long the pointer must stay pressed on the picture
	// before temporary fast-forward engages.
	boostDelay = 350 * time.Millisecond
	// boostKeyIdle releases keyboard-triggered fast-forward if no repeat or
	// key-up arrives (e.g. focus moved away mid-hold).
	boostKeyIdle = 250 * time.Millisecond
)

// boostRateFor returns the temporary fast-forward speed for the viewer's
// current playback rate.
func boostRateFor(current float64) float64 {
	if current < 2 {
		return 2
	}
	return 3
}

// effectiveRate returns the speed the video is actually running at, including
// temporary fast-forward.
func (p *Page) effectiveRate() float64 {
	if p.boosting.Peek() {
		return p.boostRate.Peek()
	}
	return p.rate.Peek()
}

// startBoost temporarily speeds up playback without altering the viewer's
// chosen rate setting. It only engages while a ready video is playing.
func (p *Page) startBoost() {
	if !p.playing.Peek() || p.settingsOpen.Peek() || p.notice.Peek() != noticeNone {
		return
	}
	v := p.player.Peek()
	if v == nil {
		return
	}
	if p.boosting.Peek() {
		return
	}
	target := boostRateFor(p.rate.Peek())
	p.boostRate.Set(target)
	p.boosting.Set(true)
	v.SetRate(target)
}

// stopBoost ends temporary fast-forward and restores the viewer's chosen rate.
func (p *Page) stopBoost() {
	if !p.boosting.Peek() {
		return
	}
	p.boosting.Set(false)
	if v := p.player.Peek(); v != nil {
		v.SetRate(p.rate.Peek())
	}
}
