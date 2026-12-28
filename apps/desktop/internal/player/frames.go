package player

import (
	"runtime"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	// frameBudget is how many bytes of pictures may have come since the last
	// collection.
	frameBudget = 24 << 20
	// usualRate stands for a frame rate the engine does not tell yet.
	usualRate = 60
)

// frames has the pictures the engine is done with given back in time. MyGo's
// engine on macOS lets go of a decoded picture only in a cleanup of the garbage
// collector, which sees a few hundred bytes of Go where the system's decoder
// holds 3 MB of 1080p or 12 MB of 4K, and so runs once in fifteen seconds or
// more: by then gigabytes wait. Here they are counted by what they really take.
type frames struct {
	// outlive is whether the engine leaves its pictures to the collector.
	outlive bool
	collect func()
	owed    float64
	at      time.Time
}

func newFrames() frames {
	var running atomic.Bool
	return frames{outlive: runtime.GOOS == "darwin", collect: func() {
		if running.CompareAndSwap(false, true) {
			go func() {
				defer running.Store(false)
				runtime.GC()
			}()
		}
	}}
}

// passed counts the pictures shown since the last look, of so many pixels in
// NV12 and fps to the second, and collects them once they are worth it.
func (f *frames) passed(now time.Time, pixels int, fps float64) {
	if !f.outlive {
		return
	}
	last := f.at
	f.at = now
	if last.IsZero() {
		return
	}
	f.owed += float64(pixels) * 1.5 * fps * now.Sub(last).Seconds()
	if f.owed >= frameBudget {
		f.owed = 0
		f.collect()
	}
}

// rest is passed for a picture that stands still.
func (f *frames) rest() { f.at = time.Time{} }

// countFrames looks at what the engine showed since it was last looked at.
func (p *Page) countFrames() {
	v := p.player.Peek()
	if v == nil || !v.Playing() {
		p.frames.rest()
		return
	}
	var w, h int
	ui.Untrack(func() bool { w, h = v.Size(); return true })
	fps := frameRate(v)
	if fps <= 0 {
		fps = usualRate
	}
	p.frames.passed(p.now(), w*h, fps*max(p.effectiveRate(), 1))
}
