// Package playintro plays the brand animation that covers the window when
// playback starts and reveals the window again once it ends. It is a
// play-start intro (启播动画), not a launch splash: nothing plays it at startup.
package playintro

import (
	_ "embed"
	"log"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
)

// intro is the generated Luvia play-intro animation, produced from
// assets/icons/mark.webp by scripts/generate-opening.py (make brand). It is
// embedded so the intro never depends on runtime files or the network.
//
//go:embed playintro.apng
var intro []byte

// holdAfter lets the final frame settle briefly before the window is revealed again.
const holdAfter = 80 * time.Millisecond

// Controller owns at most one running intro. Everything here runs on the main
// thread, like the view and the play actions that call it.
type Controller struct {
	player *ui.Signal[*ui.VideoPlayer]
	timer  *time.Timer
}

// New returns a controller with nothing playing.
func New() *Controller { return &Controller{player: ui.NewSignal[*ui.VideoPlayer](nil)} }

// Active reports whether the intro is showing.
func (c *Controller) Active() bool { return c.player.Peek() != nil }

// Start plays the intro once from its beginning, in place of one already
// running. An animation that cannot be decoded shows nothing.
func (c *Controller) Start() {
	c.Stop()
	decoder, err := ui.NewAPNGDecoder(intro)
	if err != nil {
		log.Printf("play_intro_failed: %v", err)
		return
	}
	player, err := ui.NewVideoPlayer(decoder)
	if err != nil {
		log.Printf("play_intro_failed: %v", err)
		return
	}
	player.SetLoop(false).SetMuted(true)
	c.player.Set(player)
	c.timer = time.AfterFunc(player.Duration()+holdAfter, func() {
		mygo.RunOnMain(func() {
			if c.player.Peek() == player {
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
	if player := c.player.Peek(); player != nil {
		c.player.Set(nil)
		player.Close()
	}
}

// View covers what is under it while the intro plays.
func (c *Controller) View() {
	ui.DynamicOn(c.player.Get, func(player *ui.VideoPlayer) {
		if player == nil {
			return
		}
		ui.Column().Style(controls.Fill, s.Background(design.Intro), s.Padding(72), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Video(player).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
		})
	})
}
