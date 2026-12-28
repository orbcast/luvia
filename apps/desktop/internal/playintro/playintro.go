// Package playintro plays the brand animation that covers the window when
// playback starts and reveals the window again once it ends. It is a
// play-start intro (启播动画), not a launch splash: nothing plays it at startup.
package playintro

import (
	"bytes"
	_ "embed"
	"log"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/webp"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
)

// markData is the embedded Luvia sphere mark generated from
// assets/icons/mark.webp by scripts/generate-opening.py (make brand).
// Animating one lossless frame with LivePose and LiveOpacity keeps the binary
// small while rendering at the display's native refresh rate.
//
//go:embed mark.webp
var markData []byte

const (
	initialScale  = 0.2
	scaleDuration = 500 * time.Millisecond
	fadeDuration  = 240 * time.Millisecond
	totalDuration = 1050 * time.Millisecond
	// holdAfter lets the final frame settle briefly before the window is revealed again.
	holdAfter = 80 * time.Millisecond
	markSize  = 300
)

func easeOutBack(t float32) float32 {
	const overshoot = 1.70158
	t -= 1
	return 1 + t*t*((overshoot+1)*t+overshoot)
}

func decodeMark() (*ui.Bitmap, error) {
	img, err := webp.Decode(bytes.NewReader(markData))
	if err != nil {
		return nil, err
	}
	return ui.NewBitmap(img), nil
}

// Controller owns at most one running intro. Everything here runs on the main
// thread, like the view and the play actions that call it.
type Controller struct {
	run    *ui.Signal[uint64]
	nextID uint64
	bitmap *ui.Bitmap
	timer  *time.Timer
}

// New returns a controller with nothing playing.
func New() *Controller { return &Controller{run: ui.NewSignal[uint64](0)} }

// Active reports whether the intro is showing.
func (c *Controller) Active() bool { return c.run.Peek() != 0 }

// Start plays the intro once from its beginning, in place of one already
// running. An asset that cannot be decoded shows nothing.
func (c *Controller) Start() {
	c.Stop()
	bitmap, err := decodeMark()
	if err != nil {
		log.Printf("play_intro_failed: %v", err)
		return
	}
	c.nextID++
	id := c.nextID
	c.bitmap = bitmap
	c.run.Set(id)
	c.timer = time.AfterFunc(totalDuration+holdAfter, func() {
		mygo.RunOnMain(func() {
			if c.run.Peek() == id {
				c.Stop()
			}
		})
	})
}

// Stop ends the intro and shows what is under it.
func (c *Controller) Stop() {
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	if c.run.Peek() != 0 {
		c.run.Set(0)
	}
	c.bitmap = nil
}

// View covers what is under it while the intro plays.
func (c *Controller) View() {
	ui.DynamicOn(c.run.Get, func(id uint64) {
		if id == 0 || c.bitmap == nil {
			return
		}
		bitmap := c.bitmap
		started := ui.NewSignal(false)
		ui.Current().After(0, func() { started.Set(true) })
		scale := ui.AnimateTo(func() float32 {
			if started.Get() {
				return 1
			}
			return initialScale
		}, ui.Animation{Duration: scaleDuration, Ease: easeOutBack})
		opacity := ui.AnimateTo(func() float32 {
			if started.Get() {
				return 1
			}
			return 0
		}, ui.Animation{Duration: fadeDuration, NonMotion: true})
		ui.Column().Style(controls.Fill, s.Background(design.Intro), s.Padding(72), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Box().Style(
				s.Width(markSize), s.Height(markSize),
				s.MaxWidth(s.Fill), s.MaxHeight(s.Fill),
				ui.LivePose(ui.AnimatedPose{Scale: scale}),
				ui.LiveOpacity(opacity),
			).Children(func() {
				ui.Image(bitmap).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
			})
		})
	})
}
