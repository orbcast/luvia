package player

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// idleTime is how long the controls stay over a playing picture nobody touches.
const idleTime = 2600 * time.Millisecond

// bars tells whether the controls show. They leave a playing picture alone after
// a moment and come back with the pointer or a key.
type bars struct {
	shown *ui.Signal[bool]
	// words are the comment toast's, following the window's language.
	words func(on bool) string
	after func(time.Duration, func()) func()
	off   func()
}

func newBars() bars { return bars{shown: ui.NewSignal(true)} }

// reset shows the controls, as a title opens.
func (b *bars) reset(p *Page) { b.wake(p) }

// stay reports the states in which the controls never leave: nothing plays, or a
// pane of them is open. It follows them in a binding.
func (p *Page) stay() bool {
	return !p.playing.Get() || p.danmakuOpen.Get() || p.settingsOpen.Get() || p.panelOpen.Get() ||
		p.notice.Get() != noticeNone || p.waiting.Get() != waitNone
}

// wake shows the controls and starts their moment again.
func (b *bars) wake(p *Page) {
	b.shown.Set(true)
	if b.off != nil {
		b.off()
		b.off = nil
	}
	if b.after == nil || ui.Untrack(p.stay) {
		return
	}
	b.off = b.after(idleTime, func() {
		b.off = nil
		if !ui.Untrack(p.stay) {
			b.shown.Set(false)
		}
	})
}

// say puts a word over the controls for a moment.
func (b *bars) say(p *Page, on bool) {
	if b.after == nil {
		return
	}
	if p.toastOff != nil {
		p.toastOff()
	}
	p.toast.Set(b.words(on))
	p.toastOff = b.after(toastTime, func() { p.toast.Set("") })
}

// attach ties the clocks to the view showing the player.
func (b *bars) attach(p *Page, c *ui.Context, words func(bool) string) {
	b.after, b.words = c.After, words
	ui.Watch(p.stay, func(_, _ bool) { b.wake(p) })
	var next func()
	var cancel func()
	next = func() {
		p.tick()
		cancel = c.After(lookEvery, next)
	}
	cancel = c.After(lookEvery, next)
	ui.OnCleanup(func() {
		cancel()
		if b.off != nil {
			b.off()
		}
		if p.toastOff != nil {
			p.toastOff()
		}
		b.after, b.off, p.toastOff = nil, nil, nil
		p.toast.Set("")
	})
}

// lookEvery is how often the engine is looked at while the player shows.
const lookEvery = 200 * time.Millisecond
