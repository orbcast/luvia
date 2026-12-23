package player

import (
	"fmt"
	"math"
	"runtime"
	"strconv"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/icons"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/locales"
)

const (
	// panelWidth is how wide the panel stands beside the picture on a window
	// with room for it. Six numbers across, their row lengths and the summary
	// under them all fit at this width without a sideways scroll.
	panelWidth float32 = 420
	// panelWidthNarrow is the panel on a window with less room: the matrix
	// keeps its six columns, and the rows give up their dates instead.
	panelWidthNarrow float32 = 360
)

// panelWidthFor picks the width the panel takes beside a stage of the given
// window width. The stage always keeps more room than the panel, so the picture
// never turns into the smaller half of the screen.
func panelWidthFor(width float32) float32 {
	if width < design.NarrowWidth+panelWidth {
		return panelWidthNarrow
	}
	return panelWidth
}

// The stage's top line: the episode marker at the top-left and the floating
// control cluster at the top-right.
const (
	stageLineTop    float32 = 24
	stageMarkerSize float32 = 13
	stageButtonSize float32 = 34
	pillPadding     float32 = 4
	// The stage's top line: the way out and the marker at the left, the pill of
	// controls at the right. All three sit on one baseline — stageTopBox is the
	// height of the capsule either end draws and stageTopHeight is its bottom
	// edge, so the corner and the pill are laid at the same top and come out the
	// same height. The band's blur and the picture's bands are measured from
	// these, so they follow a change here.
	stageTopBox    float32 = stageButtonSize + 2*pillPadding
	stageTopHeight float32 = stageLineTop + stageTopBox
	stageEdge      float32 = 20
	// The gap between the corner's capsule and the marker beside it.
	stageMarkerGap  float32 = 14
	stageMarkerLeft float32 = stageEdge + stageTopBox + stageMarkerGap
	// The marker's label sits on the capsule's centre line rather than its top:
	// a 13px label at the capsule's top edge reads as hanging off the row.
	stageMarkerTop float32 = stageLineTop + (stageTopBox-stageMarkerSize)/2
	// bottomBarHeight is the height of the stage's bottom block from the stage's
	// bottom edge: the title, the scrubber and the row of buttons with the
	// padding they sit in.
	bottomBarHeight float32 = 132
	// The scrubber's band is the target a press lands on, the line inside it the
	// track a viewer reads, and the knob the handle dragged along it. A four-unit
	// line alone is not a target, so the band is what takes the press.
	scrubBand float32 = 22
	scrubLine float32 = 4
	scrubKnob float32 = 10
)

var ()

// clockNow is the page's clock, the one the danmaku layer and the chrome both
// time themselves by, so a test that walks time walks the bars too.
func (p *Page) clockNow() time.Time {
	if p.now != nil {
		return p.now()
	}
	return time.Now()
}

// View builds the playback screen: the video stage with its overlay controls and
// the now-playing side panel.
func (p *Page) View(c *ui.Context) ui.Element {
	p.setRedraw(c.Invalidate)
	t := c.Theme()
	m := locales.In(c.Locale())
	width, height := c.Size()
	p.registerShortcuts(c)

	root := ui.Box(c).Fill().Background(design.PlayerStage(t)).Clip()
	root.Children(func() {
		switch {
		case design.Docked(width):
			ui.Column(c).Fill().Children(func() {
				ui.Box(c).FillWidth().Height(height * 0.52).Children(func() { p.stage(c, t, m, width, height*0.52) })
				scroll := ui.Scroll(c).Grow(1)
				scroll.Children(func() { p.panelBody(c, t, m, width, 20) })
			})
		case p.cinema:
			p.stage(c, t, m, width, height)
		case p.panelHidden:
			p.stage(c, t, m, width, height)
		default:
			panelW := panelWidthFor(width)
			ui.Row(c).Fill().Children(func() {
				ui.Box(c).Grow(1).FillHeight().Children(func() { p.stage(c, t, m, width-panelW, height) })
				p.panel(c, t, m, panelW, height)
			})
		}
	})
	// What the playback said about the episode on screen is kept, and the
	// settings the frame's controls just changed are written once the frame is
	// built, so a drag reaches the file once it settles.
	p.noteProgress()
	p.flushSettings()
	return root
}

// registerShortcuts binds common playback shortcuts when keyboard focus is not
// inside a text input (such as episode search). Every action reveals the chrome
// briefly so the viewer gets immediate visual feedback.
func (p *Page) registerShortcuts(c *ui.Context) {
	c.OnShortcut(0, ui.KeyEscape, func() {
		if p.danmakuOpen {
			p.SetDanmakuOpen(false)
			return
		}
		if p.cinema {
			p.ToggleFullScreen()
			p.wakeChrome()
			return
		}
		p.Back()
	})
	if c.FocusTakesText() {
		return
	}
	bind := func(mods ui.Modifiers, key ui.Key, fn func()) {
		c.OnShortcut(mods, key, func() {
			fn()
			p.wakeChrome()
		})
	}
	bind(0, ui.KeySpace, p.TogglePlay)
	bind(0, ui.KeyLeft, func() { p.SeekBy(-10 * time.Second) })
	bind(0, ui.KeyRight, func() { p.SeekBy(10 * time.Second) })
	bind(0, ui.KeyUp, func() { p.SetVolume(p.volume + 0.05) })
	bind(0, ui.KeyDown, func() { p.SetVolume(p.volume - 0.05) })
	bind(0, ui.KeyM, p.ToggleMute)
	bind(0, ui.KeyF, p.ToggleFullScreen)
	bind(0, ui.KeyD, p.ToggleDanmaku)
	bind(0, ui.KeyBracketLeft, func() { p.StepRate(-1) })
	bind(0, ui.KeyBracketRight, func() { p.StepRate(1) })
	bind(0, ui.KeyPageUp, p.Previous)
	bind(0, ui.KeyPageDown, p.Next)
}

const danmakuToastDuration = 1500 * time.Millisecond

// stageDanmakuToast briefly confirms a danmaku toggle right above the bottom bar.
func (p *Page) stageDanmakuToast(c *ui.Context, m locales.Messages) {
	if p.danmakuToastAt.IsZero() {
		return
	}
	elapsed := p.clockNow().Sub(p.danmakuToastAt)
	if elapsed < 0 || elapsed >= danmakuToastDuration {
		return
	}
	c.After(danmakuToastDuration - elapsed + time.Millisecond)
	label := m.DanmakuTurnedOff()
	if p.danmakuToastOn {
		label = m.DanmakuTurnedOn()
	}
	ui.Row(c).Absolute().Left(0).Right(0).Bottom(bottomBarHeight + 12).Justify(ui.Center).Children(func() {
		ui.Row(c).Radius(999).Padding(6, 14).Background(design.PlayerWaitingVeil()).Children(func() {
			ui.Text(c, label).FontSize(12).TextColor(design.PlayerInk())
		})
	})
}

// stage is the picture plus the overlay chrome laid over it. The video is
// always mounted, whether its first frame has come or not: an engine delivers
// that frame on its own clock, and taking the element away until Ready would
// hide the only frame the player ever shows. Everything that covers the stage
// goes under the video, or nothing of it would show.
func (p *Page) stage(c *ui.Context, t *ui.Theme, m locales.Messages, width, height float32) {
	if p.loading && p.player == nil && p.notice == noticeNone {
		p.stageOpening(c, m)
	} else if p.player != nil {
		p.stageBackdrop(c, t)
		p.stageFallback(c, m)
		// The stage keeps the whole frame. Cover scales a picture by the larger of
		// the two ratios, which for a portrait series (short dramas ship 360x640)
		// crops it to a centre band of a wide stage: the picture reads as zoomed
		// in and cut off. Contain scales by the smaller ratio, so the frame fits
		// whole with a band on two sides; the stage's black fills those bands. A
		// frame that already matches the stage's ratio fills it either way.
		//
		// The video is laid on the picture's own box and clipped to it rather
		// than stretched over the stage and fitted inside: a fitted video
		// draws its frame in a window of its own, several DIPs larger than the
		// picture, with the frame's edge faded into that window's corners. Over
		// a stage that window's apron and fade read as grey smudges at the
		// bottom of the picture and as a soft edge on its rim, which is not a
		// letterbox. Clipped to the picture, the fade has nothing to fade into
		// but the picture, and the bands stay the stage's colour.
		p.stagePicture(c)
		// An engine that has not delivered its first frame is still opening the
		// stream, which on a slow line is the longest wait of all; one that has
		// its picture and waits for more data is buffering. Both say so, with the
		// time they have taken, so neither looks like a stage that stopped. A
		// notice of its own covers the stage instead. The stage is also the only
		// thing watching the engine: one that draws nothing never wakes the
		// window again, so a wait that has run too long is seen here, and the
		// stage says the stream gave no picture.
		switch {
		case p.notice != noticeNone:
		case p.stalled():
			// The picture came and has stood still since, which the engine does
			// not say: it is waited on, and past this long it is the same stall
			// as a stream that never drew one.
			p.stageBuffering(c, m)
			p.watchEngine()
		case !p.player.Ready():
			p.stagePreparing(c, m)
			p.watchEngine()
		default:
			// The picture is here and moving. It may still stop moving without
			// the engine saying so, which only a stage that looks again can
			// tell: one that plays keeps asking for frames, and standing is
			// what says when the playhead has stopped for too long. A stream
			// that played out, or that a viewer paused, stands still by itself.
			p.buffered = time.Time{}
			p.watchEngine()
			if p.player != nil && p.player.Playing() {
				// A moving picture is asked for again on the screen's clock: the
				// comments are laid out from the playhead every frame, so the
				// interval is what a viewer sees as their pace.
				c.After(playTick)
			}
		}
	} else {
		// No stream yet: either the line is still being resolved, which says so
		// above, or its stream is opening. Opening is the engine's own work and
		// may take long, or never return, so it is waited on here, off the
		// stream's own clock, rather than on the page's thread. An open that
		// holds the stage longer than an opening may take is reported, so a
		// stream that never comes back is not a stage that waits for good.
		p.stageBackdrop(c, t)
		p.stageFallback(c, m)
		if p.notice == noticeNone {
			if p.loading {
				p.stageOpening(c, m)
			} else if !p.watchOpening() {
				p.stagePreparing(c, m)
			}
		}
	}
	p.stageDanmaku(c, width)
	// A layer asked for and carrying nothing says why on the picture: the panel
	// is the episode list now, so this line is the only place a viewer can read
	// the reason the comments did not come.
	p.stageDanmakuWhy(c, m)
	p.stageDanmakuToast(c, m)
	// The bars' own clock: the pointer's place this frame, then the idle window
	// it restarts. Hidden bars are not drawn at all, so nothing they would show
	// can be clicked while the picture is what a viewer is looking at.
	now := p.clockNow()
	x, y := pointerPosition(c, width, height)
	p.observePointer(now, x, y, width, height)
	p.stageShade(c)
	bar := c.TitleBar()
	leftInset, rightInset, dragH := stageTopOffsets(bar, !p.panelHidden && !p.cinema, p.cinema)
	if dragH > 0 {
		ui.Box(c).Absolute().Left(leftInset).Right(rightInset).Top(0).Height(dragH).DragWindow()
	}
	if p.showChrome(now) {
		p.stageTop(c, t, m, true, leftInset, rightInset)
		p.stageControls(c, t, m, true)
		p.chromeFrame(c, now)
	}
}

// pointerPosition reads the pointer in the stage's own coordinates, clamped to
// it, so a pointer over the panel beside the stage is not a pointer over the
// stage.
func pointerPosition(c *ui.Context, width, height float32) (x, y float32) {
	root := c.Root()
	if x, y, over := root.PointerPosition(); over {
		if x < 0 {
			x = 0
		}
		if y < 0 {
			y = 0
		}
		if x > width {
			x = width
		}
		if y > height {
			y = height
		}
		return x, y
	}
	return -1, -1
}

// stageDanmaku lays the comments over the picture. A scrolled one crosses a lane
// from the right edge to the left at the pace of the playhead; a pinned one sits
// in the middle of its lane for a few seconds. The band, the text, the speed and
// which kinds fly are the viewer's settings, and the controls for them sit just
// under the pill at the top-right while they are unfolded.
func (p *Page) stageDanmaku(c *ui.Context, width float32) {
	_, height := c.Size()
	// The layer walks the playhead itself between the samples the player gives,
	// so a line crosses in even steps instead of the several per second the
	// player reports.
	at := p.layerPosition()
	flying := p.flyingComments(at, width, height)
	set := p.danmakuSettings
	top, bottom := design.DanmakuBand(set.Area)
	// The band is a share of the picture, with the stage's own top line and
	// control bar kept clear of it at either end.
	from := height*top + height*design.DanmakuBandTop*(1-top)
	to := height*bottom - height*design.DanmakuBandBottom*(1-bottom)
	if to < from+design.DanmakuLaneHeight {
		from, to = height*design.DanmakuBandTop, height-design.DanmakuBandBottom*height
	}
	space := rowsIn(from, to)
	// The settings box floats over the picture, so a line passing behind it is
	// faded down: the box reads as a panel over the picture instead of a window
	// the comments show through. Nothing is faded while the box is folded.
	boxEdge := float32(0)
	boxLeft := float32(0)
	if p.danmakuOpen {
		boxLeft = width - danmakuBoxMargin - danmakuBoxWidth(width)
		boxEdge = boxLeft - danmakuBoxGap
	}
	if len(flying) > 0 && p.layerAdvancing() {
		// The playhead moves on its own, so the layer keeps asking for frames
		// while comments are in flight and the picture is playing.
		c.After(playTick)
	}
	for _, item := range flying {
		item := item
		row := 0
		// Where the line is right now: the seat it was given when it entered, and
		// how far across it has come since.
		slide := item.slide
		if item.entry > 0 {
			slide = float32(at-item.entry) / float32(p.danmakuWindow())
		}
		switch item.kind {
		case kindScroll:
			// A scrolled line keeps its own row from the top of the band down. A
			// seat past the rows that fit has nowhere to go: squeezing it into
			// the last row would put two lines on one another.
			if item.lane >= space {
				continue
			}
			row = item.lane
			left := width - (width+240)*slide
			fade := clearOfBox(left, lanesWidth(item.text, set.Size), boxLeft, boxEdge, danmakuBoxFade)
			ui.Row(c).Absolute().Left(left).Top(from + float32(row)*design.DanmakuLaneHeight).
				Height(design.DanmakuLaneHeight).AlignItems(ui.Center).Children(func() {
				p.danmakuText(c, item.text, fade)
			})
			continue
		case kindTop:
			// Pinned-above lines hold the middle row of the band, and a band too
			// short to centre one in leaves them out rather than dropping them on
			// another line.
			row = (space - 1) / 2
		default:
			// Pinned-below lines count up from the bottom of the band.
			row = space - 1 - item.lane
		}
		if row < 0 || row >= space {
			continue
		}
		fade := float32(1)
		// A pinned comment holds the middle of its lane and stays for a fixed
		// time, so its row is one line wide and centred rather than measured.
		ui.Row(c).Absolute().Left(0).Right(0).Top(from + float32(row)*design.DanmakuLaneHeight).
			Height(design.DanmakuLaneHeight).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Radius(999).Padding(3, 10).Background(design.DanmakuPinnedVeil()).Children(func() {
				p.danmakuText(c, item.text, fade)
			})
		})
	}
	// The settings popover floats above the bottom-right control bar with an
	// outside click-catcher so clicking anywhere else dismisses it cleanly.
	if p.danmakuOpen {
		m := locales.In(c.Locale())
		dismiss := ui.ButtonBase(c).Key("dm-dismiss").Absolute().Left(0).Right(0).Top(0).Bottom(0).
			Background(ui.Transparent).Label(m.DanmakuPanelFold())
		if dismiss.Clicked() {
			p.SetDanmakuOpen(false)
		}
		p.danmakuControls(c, width)
	}
}

// danmakuText is one line of the layer: the viewer's size, weight and opacity,
// over a soft shadow so a faint line still reads on a bright frame.
func (p *Page) danmakuText(c *ui.Context, text string, fade float32) {
	set := p.danmakuSettings
	line := ui.Text(c, text).FontSize(set.Size).MaxLines(1).
		TextColor(design.DanmakuInk(set.Opacity*fade)).
		TextShadow(0, 1, 3, design.DanmakuShadow())
	if set.Bold {
		line.Bold()
	}
}

// danmakuControls is the compact floating settings popover anchored above the
// bottom-right control bar, grouped into Display and Filter sections.
func (p *Page) danmakuControls(c *ui.Context, width float32) {
	m := locales.In(c.Locale())
	ui.Column(c).Absolute().Right(danmakuBoxMargin).Bottom(bottomBarHeight-8).
		Width(danmakuBoxWidth(width)).Radius(16).Padding(14).Gap(10).Background(design.PlayerPanelGlassFill()).
		Border(1, design.PlayerPanelGlassBorder()).Children(func() {
		ui.Text(c, m.DanmakuGroupDisplay()).FontSize(11).Bold().TextColor(design.PlayerInk())
		p.danmakuPresets(c, m)
		p.danmakuSlider(c, "opacity", m.DanmakuOpacity(),
			float64(p.danmakuSettings.Opacity)*100, 10, 100,
			func(v float64) { p.editDanmakuSettings(func(s *Settings) { s.Opacity = float32(v / 100) }) })
		p.danmakuSlider(c, "size", m.DanmakuSize(),
			float64(p.danmakuSettings.Size), 12, 30,
			func(v float64) { p.editDanmakuSettings(func(s *Settings) { s.Size = float32(v) }) })
		p.danmakuSlider(c, "speed", m.DanmakuSpeed(),
			speedAt(p.danmakuSettings.Speed), 0, 100,
			func(v float64) { p.editDanmakuSettings(func(s *Settings) { s.Speed = speedFor(v) }) })
		p.danmakuSlider(c, "lanes", m.DanmakuLanes(),
			float64(p.danmakuSettings.Lanes), 1, 14,
			func(v float64) { p.editDanmakuSettings(func(s *Settings) { s.Lanes = int(v + 0.5) }) })
		ui.Box(c).FillWidth().Height(1).Background(design.PlayerPanelGlassBorder())
		ui.Text(c, m.DanmakuGroupFilter()).FontSize(11).Bold().TextColor(design.PlayerInk())
		ui.Row(c).FillWidth().Gap(6).Children(func() {
			p.danmakuToggle(c, "scroll", m.DanmakuBlockScroll(), p.danmakuSettings.Scroll,
				func(on bool) { p.editDanmakuSettings(func(s *Settings) { s.Scroll = on }) })
			p.danmakuToggle(c, "top", m.DanmakuBlockTop(), p.danmakuSettings.Top,
				func(on bool) { p.editDanmakuSettings(func(s *Settings) { s.Top = on }) })
		})
		ui.Row(c).FillWidth().Gap(6).Children(func() {
			p.danmakuToggle(c, "bottom", m.DanmakuBlockBottom(), p.danmakuSettings.Bottom,
				func(on bool) { p.editDanmakuSettings(func(s *Settings) { s.Bottom = on }) })
			p.danmakuToggle(c, "bold", m.DanmakuBold(), p.danmakuSettings.Bold,
				func(on bool) { p.editDanmakuSettings(func(s *Settings) { s.Bold = on }) })
		})
	})
}

// danmakuPresets is the screen area as four presets in a row, each a miniature
// of the picture with the band the comments may use filled in, so the area is
// seen rather than read. The name sits under the miniature, on one line: four
// of them share the box's width, and a wrapped label would make one preset
// taller than its neighbours and push the whole box out of shape.
func (p *Page) danmakuPresets(c *ui.Context, m locales.Messages) {
	labels := []string{m.DanmakuAreaFull(), m.DanmakuAreaTop(), m.DanmakuAreaMiddle(), m.DanmakuAreaBottom()}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Text(c, m.DanmakuArea()).FontSize(11.5).TextColor(design.PlayerMuted())
		ui.Row(c).FillWidth().Gap(6).Children(func() {
			for i, label := range labels {
				index := i
				on := index == p.danmakuSettings.Area
				button := ui.ButtonBase(c).Key("dm-area:" + strconv.Itoa(i)).Grow(1).Height(50).Radius(9).
					Label(label).Tooltip(label).Background(design.PlayerChipOff())
				if on {
					button.Background(design.PlayerChipOn())
				} else if button.Hovered() {
					button.Background(design.PlayerHover())
				}
				button.Children(func() {
					// The miniature is the picture's own shape, 30 x 17, with
					// the band filled in and a hairline at either end of it: the
					// preset reads at a glance, and the label under it stays one
					// line wide.
					const frameW, frameH float32 = 30, 17
					top, bottom := design.DanmakuBand(index)
					ink := design.PlayerInkDim()
					if on {
						ink = design.PlayerInkActive()
					}
					ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Gap(5).Children(func() {
						// The miniature is the frame's own shape with the band laid
						// in it: the padding above and below stands for the empty
						// picture, and the band fills what is left between them.
						// Padding, not absolute placement, so the four presets are
						// plainly four different spans of the same frame.
						ui.Box(c).Width(frameW).Height(frameH).Radius(3).
							Padding(frameH*top, 0, frameH*(1-bottom), 0).
							Background(design.PlayerMiniatureVeil()).Children(func() {
							ui.Box(c).Fill().Background(ink)
						})
						ui.Text(c, label).FontSize(10).TextColor(design.PlayerInk()).NoWrap()
					})
				})
				if button.Clicked() {
					p.editDanmakuSettings(func(s *Settings) { s.Area = index })
				}
			}
		})
	})
}

// danmakuSlider is one setting from lo to hi with its current value beside its
// name. The value the slider reports goes back into the layer at once, so a
// drag is seen on the picture as it happens, and the settings are written once
// the frame is built rather than at every step.
func (p *Page) danmakuSlider(c *ui.Context, key, label string, value, lo, hi float64, apply func(float64)) {
	shown := strconv.Itoa(int(value))
	if key == "opacity" {
		shown = strconv.Itoa(int(value)) + "%"
	}
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, label).FontSize(11.5).TextColor(design.PlayerMuted()).Grow(1)
			ui.Text(c, shown).FontSize(11).Bold().TextColor(design.PlayerInk())
		})
		// A plain slider, not a stepped one: the sites people know by heart
		// sweep opacity and size smoothly rather than snapping to marks. Its
		// state is its own, so the key goes on the context before it is built
		// rather than on the element afterwards.
		slider := ui.Slider(c.Key("dm-"+key), &value, lo, hi).Height(18)
		slider.Label(label)
		slider.Draw(func(painter *ui.Painter, r ui.Rect) {
			const knob float32 = 12
			frac := float32(0)
			if hi > lo {
				frac = float32((value - lo) / (hi - lo))
			}
			x := r.X + knob/2 + (r.W-knob)*frac
			middle := r.Y + r.H/2
			painter.Fill(ui.Rect{X: r.X + knob/2, Y: middle - 2, W: r.W - knob, H: 4}, design.PlayerTrack(), 2)
			painter.Fill(ui.Rect{X: r.X + knob/2, Y: middle - 2, W: (r.W - knob) * frac, H: 4}, design.PlayerInk(), 2)
			painter.Fill(ui.Rect{X: x - knob/2, Y: middle - knob/2, W: knob, H: knob}, design.PlayerInk(), knob/2)
		})
		if slider.Changed() {
			apply(value)
		}
	})
}

// danmakuToggle is one kind of comment's switch, as a chip that stays lit while
// that kind flies.
func (p *Page) danmakuToggle(c *ui.Context, key, label string, on bool, set func(bool)) {
	chip := ui.ButtonBase(c).Key("dm-kind:" + key).Grow(1).Height(28).Radius(8).Label(label).Tooltip(label).
		Background(design.PlayerChipOff())
	ink := design.PlayerMuted()
	if on {
		chip.Background(design.PlayerChipOn())
		ink = design.PlayerInk()
	} else if chip.Hovered() {
		chip.Background(design.PlayerHover())
		ink = design.PlayerInk()
	}
	chip.Children(func() { ui.Text(c, label).FontSize(11).TextColor(ink).MaxLines(1) })
	if chip.Clicked() {
		set(!on)
	}
}

// speedAt and speedFor are the two ends of the speed slider: the slider runs
// from slow to fast, while a comment's crossing time runs from long to short.
func speedAt(seconds float64) float64 {
	return (danmakuSlowest - seconds) / (danmakuSlowest - danmakuFastest) * 100
}

func speedFor(value float64) float64 {
	return danmakuSlowest - clampF(value, 0, 100)/100*(danmakuSlowest-danmakuFastest)
}

// stageBuffering shows a quiet marker while the picture that came has stood
// still for longer than a wait may take, timed from the frame the playhead
// stopped on. The engine's own word for it is no use: it goes on calling a
// moving stream buffering long after the picture came back.
func (p *Page) stageBuffering(c *ui.Context, m locales.Messages) {
	if p.buffered.IsZero() {
		p.buffered = time.Now()
	}
	p.stageWaiting(c, m, p.stallAt, m.Buffering())
}

// stagePreparing shows the same marker while the engine opens a stream it has not
// drawn yet, timed from the open: on a slow line that is the longest wait of all.
func (p *Page) stagePreparing(c *ui.Context, m locales.Messages) {
	if p.buffered.IsZero() {
		p.buffered = time.Now()
	}
	p.stageWaiting(c, m, p.buffered, m.Preparing())
}

// stageWaiting draws the marker of a wait that began at since: what is waited on,
// and for how long. A wait that lasts gets the same line the resolution wait has:
// how long, and how fast. Waiting is a state the stage only learns about while it
// draws, so the marker keeps asking for frames until the wait ends.
func (p *Page) stageWaiting(c *ui.Context, m locales.Messages, since time.Time, label string) {
	now := time.Now()
	waited := now.Sub(since)
	c.After(waitTick)
	ui.Row(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).
		Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Radius(999).Padding(8, 16).Background(design.PlayerWaitingVeil()).
			AlignItems(ui.Center).Gap(10).Children(func() {
			// A ring that fades in and out: the wait is the engine's, so the
			// only thing moving is the marker saying so.
			spin := float32(0.5 + 0.5*math.Sin(float64(now.UnixMilli())/260))
			ui.Box(c).Width(12).Height(12).Radius(6).Border(1.5, design.PlayerWaitingRing(spin))
			ui.Text(c, label).FontSize(13).TextColor(design.PlayerInk())
			ui.Text(c, p.waitText(m, waited)).FontSize(12).TextColor(design.PlayerMuted())
		})
	})
}

// stageBackdrop lays the stage the picture sits on: the near-black letterbox,
// in the stage's own colour, and nothing over it.
//
// The room round a picture is black because the picture is the only thing on the
// stage that carries information, as every desktop player leaves it. A cover
// blurred into the bands was tried twice and read wrong both times: at 45% it
// was a second, competing picture and a third of the stage wide on each side of
// a portrait drama, and at 10% it was a flat grey wash that made a pale frame
// look like a badly lit one. The bands are the stage's own colour now, so a
// picture that does not match the window's shape reads as a picture on black.
//
// One colour, not a gradient: the gradient this drew ran from the stage to the
// theme's surface, which is #FFFBFE in the light theme, so the letterbox climbed
// from near-black on one side to almost white on the other — measured in the
// running app at luma 52 at the left edge and 189 at the right beside a portrait
// picture. A band is the stage's colour or it is not a band.
func (p *Page) stageBackdrop(c *ui.Context, t *ui.Theme) {
	ui.Box(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).
		Background(design.PlayerStage(t))
}

// stagePicture lays the video on the box the picture fills, clipped to it, so
// nothing of the frame — nor of the window the engine draws it in — reaches the
// bands round it. The video is not fitted inside a stage-wide box: an engine's
// video draws with its edge faded into the window it is drawn in, and over the
// stage that fade and the window's apron show below the picture as a grey
// smudge and on its rim as a soft edge, which reads as a picture hanging in a
// wash instead of a letterbox.
//
// The box is unknown until the engine reports the frames' size, so while the
// stream opens the video keeps the stage it has always had; the first frame
// gives it its box, and the backdrop under the bands never moves.
func (p *Page) stagePicture(c *ui.Context) {
	width, height := c.Size()
	picture := p.pictureBox(width, height)
	box := ui.Box(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).Clip()
	if picture.W > 0 && picture.H > 0 {
		box = ui.Box(c).Absolute().Left(picture.X).Top(picture.Y).
			Width(picture.W).Height(picture.H).Clip()
	}
	box.Children(func() {
		ui.Video(c, p.player).Absolute().Left(0).Right(0).Top(0).Bottom(0).Fit(ui.Contain)
	})
}

// pictureBox is the box a picture of the given ratio fills inside a stage of
// the given size once scaled to fit whole, centred, as Contain scales it. A
// stage with no picture yet, or with one whose ratio is not known, returns an
// empty box.
func (p *Page) pictureBox(width, height float32) ui.Rect {
	if p.player == nil || width <= 0 || height <= 0 {
		return ui.Rect{}
	}
	w, h := pictureRatio(p.player)
	if w <= 0 || h <= 0 {
		return ui.Rect{}
	}
	picture := w / h
	fitW, fitH := width, height
	if width/height > picture {
		fitW = height * picture
	} else {
		fitH = width / picture
	}
	return ui.Rect{X: (width - fitW) / 2, Y: (height - fitH) / 2, W: fitW, H: fitH}
}

// pictureRatio is the size a video's frames have, or the size the stream says
// they will have while the first frame is still on its way: an engine reports
// 0x0 until then, and the box the picture fills is what the backdrop needs from
// the very first frame.
func pictureRatio(player *ui.VideoPlayer) (w, h float32) {
	if player == nil {
		return 0, 0
	}
	if w, h := player.Size(); w > 0 && h > 0 {
		return float32(w), float32(h)
	}
	return 0, 0
}

// stageBand is one of the four bands round a picture on the stage, the picture
// itself being the box between them: dark when the picture's ratio and the
// stage's differ, none of them when the two match.
type stageBand struct {
	ui.Rect
}

// stageBands returns the bands round the picture within the stage, in the
// order they are laid: the top and bottom bands span the stage, the left and
// right bands fill the rows between them.
func stageBands(picture, stage ui.Rect) []stageBand {
	if picture.W <= 0 || picture.H <= 0 || stage.W <= 0 || stage.H <= 0 {
		return nil
	}
	var bands []stageBand
	top, bottom := picture.Y, stage.H-(picture.Y+picture.H)
	left, right := picture.X, stage.W-(picture.X+picture.W)
	if top > 0 {
		bands = append(bands, stageBand{ui.Rect{Y: 0, W: stage.W, H: top}})
	}
	if bottom > 0 {
		bands = append(bands, stageBand{ui.Rect{Y: picture.Y + picture.H, W: stage.W, H: bottom}})
	}
	if left > 0 {
		bands = append(bands, stageBand{ui.Rect{Y: picture.Y, W: left, H: picture.H}})
	}
	if right > 0 {
		bands = append(bands, stageBand{ui.Rect{X: picture.X + picture.W, Y: picture.Y, W: right, H: picture.H}})
	}
	return bands
}

// stageDanmakuWhy says why the layer carries nothing, on the picture and only
// while the viewer has it on: an empty layer with no reason reads like a broken
// player rather than a show nobody has commented on.
func (p *Page) stageDanmakuWhy(c *ui.Context, m locales.Messages) {
	if p.notice != noticeNone {
		return
	}
	ui.Row(c).Absolute().Left(0).Right(0).Bottom(stageEdge * 3).Justify(ui.Center).Children(func() {
		ui.Text(c, p.danmakuWhyLine(m)).FontSize(12).TextColor(design.PlayerMuted())
	})
}

// stageFallback covers a stage the stream did not fill: it says why, and it
// offers the way out that does not depend on the panel being open.
func (p *Page) stageFallback(c *ui.Context, m locales.Messages) {
	if message := p.noticeText(m); message != "" {
		ui.Column(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).
			Justify(ui.Center).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Icon(c, icons.Parse("full-screen-linear")).Size(34, 34).TextColor(design.PlayerMuted())
			ui.Text(c, message).FontSize(13).TextColor(design.PlayerMuted())
			// A stage the stream never filled is a dead end without a way out
			// that does not depend on the panel being open.
			leave := ui.ButtonBase(c).Key("s-leave").Width(112).Height(30).Radius(15).
				Label(m.ClosePlayer()).Tooltip(m.ClosePlayer()).Background(ui.Transparent)
			leave.Children(func() {
				ui.Text(c, m.ClosePlayer()).FontSize(12).TextColor(design.PlayerInk())
			})
			if leave.Clicked() {
				p.Back()
			}
		})
	}
}

// stageTop draws the way out and the episode marker at the top-left, and the
// floating control cluster (speaker / danmaku / panel buttons) at the top-right.
// The marker and the cluster sit on one line: the cluster's buttons hang at the
// middle of the marker, so they read level with the label of the episode they
// belong to. The way out is the first thing on that line, above the marker in
// the top-left corner a window's own close button would occupy: a stage that is
// still opening draws nothing but this, so leaving never depends on the
// controls below having been laid yet.
// stageTopOffsets keeps the player's top overlay controls clear of native
// window buttons in a hidden-titlebar window and defines the draggable top band.
func stageTopOffsets(bar ui.TitleBar, panelOpen, cinema bool) (left, right, dragH float32) {
	if cinema {
		return 0, 0, 0
	}
	left = bar.Left
	if !panelOpen {
		right = bar.Right
	}
	dragH = max(stageLineTop, bar.Height)
	return left, right, dragH
}

// stageShowLeave reports whether the player stage draws its own top-left close
// button. macOS keeps native traffic lights in the hidden-titlebar window, so
// only Windows and Linux need an in-stage close icon.
func stageShowLeave(goos string) bool {
	return goos != "darwin"
}

func stageMarkerX(showLeave bool, leftInset float32) float32 {
	if showLeave {
		return stageMarkerLeft + leftInset
	}
	return stageEdge + leftInset
}

func (p *Page) stageTop(c *ui.Context, t *ui.Theme, m locales.Messages, show bool, leftInset, rightInset float32) {
	// A hidden pill keeps its place: the episode marker still names what is
	// playing, and the controls fade to dimmed icons rather than disappear, so
	// the picture is clean without the top row turning into a hole. Whether the
	// bars show is the caller's word: showChrome carries the idle clock, and
	// asking it once more inside the bars would be a second look at a state the
	// frame has already decided.
	opacity := float32(1)
	if !show {
		opacity = 0
	}
	showLeave := stageShowLeave(runtime.GOOS)
	if showLeave {
		p.stageLeave(c, m, opacity, leftInset)
	}
	if episode, ok := p.current(); ok {
		ui.Text(c, p.episodeLabel(m, episode)).Absolute().Left(stageMarkerX(showLeave, leftInset)).Top(stageMarkerTop).
			FontSize(13).Bold().TextColor(design.PlayerInk()).Opacity(opacity)
	}
	p.playerPill(c, m, stageLineTop, opacity, rightInset)
}

// stageLeave is the stage's close button on Windows and Linux, laid at the
// top-left where a hidden-titlebar window lacks macOS traffic lights.
func (p *Page) stageLeave(c *ui.Context, m locales.Messages, opacity, leftInset float32) {
	button := ui.ButtonBase(c).Key("leave-corner").Absolute()
	button.Left(stageEdge + leftInset).Top(stageLineTop).Height(stageTopBox).Width(stageTopBox).
		Radius(stageTopBox / 2).Label(m.ClosePlayer()).Tooltip(m.ClosePlayer()).
		Material(glass.Glass{}).Opacity(opacity)
	if button.Hovered() {
		button.Background(design.PlayerHover())
	}
	button.Children(func() {
		ui.Icon(c, icons.Parse("close-linear")).Size(18, 18).TextColor(design.PlayerInk())
	})
	if button.Clicked() {
		p.Back()
	}
}

// playerPill is the level / speaker / danmaku / panel-toggle cluster at the top-right.
// It is one capsule: the panel toggle turns into the reveal control when the
// panel goes away, so the cluster never breaks into two floating pieces, and
// the level is the thin white track beside the speaker that the system's own
// player shows, never a slider that folds out and back.
func (p *Page) playerPill(c *ui.Context, m locales.Messages, top, opacity, rightInset float32) {
	// The cluster keeps the desk's glass material, like the way out beside it:
	// the two capsules on the top line are the same object, so they must be cut
	// from the same material. Its fill alone, opaque over a dark stage, read as
	// a black bar instead of a pane over the picture.
	ui.Row(c).Absolute().Right(stageEdge + rightInset).Top(top).AlignItems(ui.Center).Gap(2).Radius(999).
		Padding(pillPadding).Material(glass.Glass{}).Opacity(opacity).Children(func() {
		p.volumeTrack(c, m)
		p.speaker(c, m)
		if p.panelHidden {
			p.panelReveal(c, m)
			return
		}
		p.pillButton(c, "panel", "widget-2-linear", m.CollapsePanel(), false, p.CollapsePanel)
	})
}

// danmakuButton is the clear "弹" / "Dan" toggle on the bottom control bar,
// showing an active filled pill when on and a muted slashed badge when off.
func (p *Page) danmakuButton(c *ui.Context, m locales.Messages) {
	tip := m.DanmakuTurnedOff()
	if p.danmaku {
		tip = m.DanmakuTurnedOn()
	}
	button := ui.ButtonBase(c).Key("p-danmaku").Height(stageButtonSize).MinWidth(stageButtonSize).PaddingX(8).Radius(9).
		Label(m.DanmakuLabel()).Tooltip(tip).Background(ui.Transparent)
	ink := design.PlayerMuted()
	switch {
	case p.danmaku:
		button.Background(design.PlayerInk())
		ink = design.PlayerOnArtworkInk()
	case button.Hovered():
		button.Background(design.PlayerHover())
		ink = design.PlayerInk()
	}
	button.Children(func() {
		ui.Text(c, m.DanmakuBadge()).FontSize(12).Bold().TextColor(ink).NoWrap()
	})
	if !p.danmaku {
		button.DrawOver(func(painter *ui.Painter, r ui.Rect) {
			painter.Line(r.X+8, r.Y+r.H-8, r.X+r.W-8, r.Y+8, 1.6, design.PlayerMuted())
		})
	}
	if button.Clicked() {
		p.ToggleDanmaku()
	}
}

// danmakuSettingsButton folds and unfolds the layer's settings. It sits beside
// the switch whether the layer is on or off: the box is where the kinds of
// comment are chosen, and turning one back on starts from the box.
func (p *Page) danmakuSettingsButton(c *ui.Context, m locales.Messages) {
	tip := m.DanmakuPanelUnfold()
	if p.danmakuOpen {
		tip = m.DanmakuPanelFold()
	}
	button := ui.ButtonBase(c).Key("p-danmaku-settings").Size(stageButtonSize, stageButtonSize).Radius(999).
		Label(m.DanmakuSettings()).Tooltip(tip).Background(ui.Transparent)
	ink := design.PlayerMuted()
	switch {
	case p.danmakuOpen:
		// Unfolded is a filled pill, the way the panel toggle reads open.
		button.Background(design.PlayerInk())
		ink = design.PlayerOnArtworkInk()
	case button.Hovered():
		button.Background(design.PlayerHover())
		ink = design.PlayerInk()
	}
	button.Children(func() {
		ui.Icon(c, icons.Parse("settings-minimalistic-linear")).Size(18, 18).TextColor(ink)
	})
	if button.Clicked() {
		p.SetDanmakuOpen(!p.danmakuOpen)
	}
}

// volumeTrack is the level itself, a track with its filled part and knob, as
// the system's player lays it beside the speaker. Pressing it sets the level
// where the pointer lands and dragging along it keeps setting it.
func (p *Page) volumeTrack(c *ui.Context, m locales.Messages) {
	frac := float32(clampF(p.volume, 0, 1))
	track := ui.ButtonBase(c).Key("p-volume").Width(volumeTrackWidth + 2*volumeInset).Height(stageButtonSize).
		Label(m.VolumeLabel()).Tooltip(m.VolumeLabel()).Background(ui.Transparent).Cursor(ui.CursorResizeEW)
	// The track's own box is inset at both ends inside the button, so the knob
	// at rest and at full stays clear of the capsule's rounded edge.
	length := volumeTrackWidth - volumeKnob
	track.Children(func() {
		const barHeight, knob float32 = 4, 12
		middle := (stageButtonSize - barHeight) / 2
		ui.Box(c).Absolute().Left(volumeInset).Top(middle).Height(barHeight).Radius(barHeight / 2).
			Width(volumeTrackWidth).Background(design.PlayerTrack())
		ui.Box(c).Absolute().Left(volumeInset).Top(middle).Height(barHeight).Radius(barHeight / 2).
			Background(design.PlayerInk()).Width(length*frac + knob/2)
		ui.Box(c).Absolute().Left(volumeInset+length*frac).Top((stageButtonSize-knob)/2).
			Size(knob, knob).Radius(knob / 2).Background(design.PlayerInk())
	})
	// Where the pointer is along the track is the level: a press sets it at
	// once and every move of the drag follows it, so the level never lags
	// behind the hand. A muted video comes back as soon as the level is raised.
	if x, _, over := track.PointerPosition(); over && track.Pressed() {
		p.SetVolume(clampF(float64(x-volumeInset)/float64(length), 0, 1))
	}
}

// speaker is the sound's switch, as on the system's player: a press silences
// the video, or brings it back at the level the track holds.
func (p *Page) speaker(c *ui.Context, m locales.Messages) {
	tip := m.MuteLabel()
	if p.Audible() {
		tip = m.UnmuteLabel()
	}
	button := ui.ButtonBase(c).Key("p-mute").Size(stageButtonSize, stageButtonSize).Radius(999).
		Label(m.MuteLabel()).Tooltip(tip).Background(ui.Transparent)
	ink := design.PlayerMuted()
	if p.Audible() {
		ink = design.PlayerInk()
	}
	if button.Hovered() {
		button.Background(design.PlayerHover())
	}
	icon := "volume-loud-linear"
	if !p.Audible() {
		icon = "volume-cross-linear"
	}
	button.Children(func() { ui.Icon(c, icons.Parse(icon)).Size(18, 18).TextColor(ink) })
	if button.Clicked() {
		p.ToggleMute()
	}
}

// volumeTrackWidth is the length of the level track beside the speaker, and
// volumeKnob the knob's diameter, which the travel stops short of so the knob
// stays inside the track at either end. volumeInset is the room the track keeps
// at either end: the pill's padding alone would leave the knob touching the
// capsule's edge, so the level starts a few units in and ends before the
// speaker's own button begins.
const (
	volumeTrackWidth float32 = 110
	volumeKnob       float32 = 12
	volumeInset      float32 = 8
)

// panelReveal is the single control the picture keeps while the side panel is
// away: it brings the episode list and lines back when the viewer wants them.
// It lives inside the pill, so the cluster stays one capsule whether the panel
// is out or away.
func (p *Page) panelReveal(c *ui.Context, m locales.Messages) {
	label := m.ExpandPanel()
	button := ui.ButtonBase(c).Key("p-panel-reveal").Size(stageButtonSize, stageButtonSize).Radius(999).Label(label).
		Tooltip(label).Background(ui.Transparent)
	ink := design.PlayerMuted()
	if button.Hovered() {
		button.Background(design.PlayerHover())
		ink = design.PlayerInk()
	}
	button.Children(func() { ui.Icon(c, icons.Parse("widget-2-linear")).Size(18, 18).TextColor(ink) })
	if button.Clicked() {
		p.RevealPanel()
	}
}

func (p *Page) pillButton(c *ui.Context, key, icon, tip string, active bool, fn func()) {
	button := ui.ButtonBase(c).Key("p-"+key).Size(stageButtonSize, stageButtonSize).Radius(999).Label(tip).Tooltip(tip).
		Background(ui.Transparent)
	// An active switch fills its pill: a translucent wash over a bright
	// picture is indistinguishable from a button that does nothing, which is
	// how a viewer reads an enabled danmaku layer as a dead one.
	ink := design.PlayerMuted()
	switch {
	case active:
		button.Background(design.PlayerInk())
		ink = design.PlayerOnArtworkInk()
	case button.Hovered():
		button.Background(design.PlayerHover())
		ink = design.PlayerInk()
	}
	button.Children(func() { ui.Icon(c, icons.Parse(icon)).Size(18, 18).TextColor(ink) })
	if button.Clicked() {
		fn()
	}
}

func (p *Page) stageControls(c *ui.Context, t *ui.Theme, m locales.Messages, show bool) {
	opacity := float32(1)
	if !show {
		opacity = 0
	}
	ui.Column(c).Absolute().Left(0).Right(0).Bottom(0).Padding(0, 24, 16, 24).Gap(10).
		Opacity(opacity).Children(func() {
		if episode, ok := p.current(); ok {
			ui.Text(c, p.detail.Title+"  "+p.episodeLabel(m, episode)).FontSize(14).Bold().TextColor(design.PlayerInk())
		}

		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, clock(p.position())).FontSize(11).TextColor(design.PlayerInk())
			p.scrubber(c, t)
			// Until the engine learns the stream's length both ends read 00:00,
			// which looks like a film that cannot start; the mark says the
			// length is unknown rather than pretending it is zero.
			ui.Text(c, lengthLabel(p.duration())).FontSize(11).TextColor(design.PlayerInk())
		})

		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				p.iconButton(c, "rewind", "rewind-10-seconds-back-linear", m.Rewind10(), func() { p.SeekBy(-10 * time.Second) })
				p.playButton(c, m)
				p.iconButton(c, "forward", "rewind-10-seconds-forward-linear", m.Forward10(), func() { p.SeekBy(10 * time.Second) })
			})
			ui.Spacer(c)
			ui.Row(c).AlignItems(ui.Center).Gap(2).Radius(999).Padding(4).Material(glass.Glass{}).Children(func() {
				p.danmakuButton(c, m)
				p.danmakuSettingsButton(c, m)
				p.iconButton(c, "prev", "skip-previous-linear", m.PreviousEpisode(), p.Previous)
				p.iconButton(c, "next", "skip-next-linear", m.NextEpisode(), p.Next)
				p.rateButton(c, m)
				p.fullscreenButton(c, m)
			})
		})
	})
}

// lengthLabel is the total time, or a dash while the engine has not learned it.
func lengthLabel(total time.Duration) string {
	if total <= 0 {
		return "--:--"
	}
	return clock(total)
}

// scrubber is the thin progress track; pressing it seeks.
func (p *Page) scrubber(c *ui.Context, t *ui.Theme) {
	if b := p.scrubHandle.Bounds(c); b.W > 0 {
		p.scrubW = b.W
	}
	frac := float32(p.fraction())
	// The hit band is taller than the line it draws: a four-pixel track is a
	// target for a mouse that never lands on it, so the band around it takes the
	// press and the line stays thin.
	track := ui.ButtonBase(c).Key("scrub").Grow(1).Height(scrubBand).Label("seek").Bind(&p.scrubHandle)
	track.Children(func() {
		line := (scrubBand - scrubLine) / 2
		ui.Box(c).Absolute().Left(0).Right(0).Top(line).Height(scrubLine).Radius(scrubLine / 2).
			Background(design.PlayerTrack())
		// The played part is the theme's accent, the one colour the player takes
		// from the app: every other pixel on the stage is the picture's.
		ui.Box(c).Absolute().Left(0).Top(line).Height(scrubLine).Radius(scrubLine / 2).
			Background(t.Accent).WidthPercent(frac * 100)
		if p.scrubW > 0 {
			ui.Box(c).Absolute().Top(line-(scrubKnob-scrubLine)/2).Left(frac*p.scrubW-scrubKnob/2).
				Size(scrubKnob, scrubKnob).Radius(scrubKnob / 2).Background(t.Accent)
		}
	})
	if x, _, over := track.PointerPosition(); over && track.Pressed() && p.scrubW > 0 {
		p.SeekFraction(float64(x / p.scrubW))
		p.invalidate()
	}
}

func (p *Page) playButton(c *ui.Context, m locales.Messages) {
	icon, label := "play-bold", m.PlayNow()
	if p.playing {
		icon, label = "pause-bold", m.PauseLabel()
	}
	button := ui.ButtonBase(c).Key("play").Size(44, 44).Radius(22).Label(label).Tooltip(label).
		Background(ui.Transparent)
	if button.Hovered() {
		button.Background(design.PlayerHover())
	}
	button.Children(func() { ui.Icon(c, icons.Parse(icon)).Size(24, 24).TextColor(design.PlayerInk()) })
	if button.Clicked() {
		p.TogglePlay()
	}
}

func (p *Page) rateButton(c *ui.Context, m locales.Messages) {
	label := rateLabel(p.rate)
	button := ui.ButtonBase(c).Key("rate").Size(34, 34).Radius(9).Label(m.PlaybackSpeed()).
		Tooltip(m.PlaybackSpeed()).Background(ui.Transparent)
	if button.Hovered() {
		button.Background(design.PlayerHover())
	}
	button.Children(func() { ui.Text(c, label).FontSize(12).Bold().TextColor(design.PlayerInk()) })
	if button.Clicked() {
		p.CycleRate()
	}
}

func (p *Page) fullscreenButton(c *ui.Context, m locales.Messages) {
	label := m.FullscreenLabel()
	if p.cinema {
		label = m.ExitFullscreenLabel()
	}
	button := ui.ButtonBase(c).Key("fullscreen").Size(34, 34).Radius(9).Label(label).
		Tooltip(label).Background(ui.Transparent)
	if button.Hovered() {
		button.Background(design.PlayerHover())
	}
	button.Children(func() { ui.Icon(c, icons.Parse("full-screen-linear")).Size(18, 18).TextColor(design.PlayerInk()) })
	if button.Clicked() {
		p.ToggleFullScreen()
	}
}

func (p *Page) iconButton(c *ui.Context, key, icon, tip string, fn func()) {
	button := ui.ButtonBase(c).Key("p-"+key).Size(34, 34).Radius(9).Label(tip).Tooltip(tip).
		Background(ui.Transparent)
	if button.Hovered() {
		button.Background(design.PlayerHover())
	}
	button.Children(func() { ui.Icon(c, icons.Parse(icon)).Size(18, 18).TextColor(design.PlayerInk()) })
	if button.Clicked() && fn != nil {
		fn()
	}
}

func (p *Page) panel(c *ui.Context, t *ui.Theme, m locales.Messages, width, height float32) {
	bg, edge := design.PlayerPanel(t)
	// The panel meets the stage along one line, and in the light theme that
	// line is a black page against a pale one. A soft inner shade along the
	// seam, plus the panel's own edge, turns the cut into a border: the stage
	// stays the stage, the list stays readable, and the eye reads a division
	// rather than a mistake.
	box := ui.Box(c).Width(width).Height(height).Background(bg).
		Border(1, edge)
	topPad := max(float32(20), c.TitleBar().Bottom)
	box.Children(func() {
		scroll := ui.Scroll(c).Fill()
		scroll.Children(func() { p.panelBody(c, t, m, width, topPad) })
	})
}

// panelBody is the panel's reading order, top to bottom: what is playing, the
// line it is playing from, the one-line summary, and the episodes themselves.
// The line comes before the summary because a wrong line makes everything
// under it wrong, and the summary folds to one line so the list starts where
// the panel does instead of a paragraph down.
func (p *Page) panelBody(c *ui.Context, t *ui.Theme, m locales.Messages, width, topPad float32) {
	p.applyLine()
	ui.Column(c).FillWidth().Padding(topPad, 20, 24, 20).Gap(14).Children(func() {
		p.panelHeader(c, t, m)
		p.sourceLine(c, t, m, width)

		if p.detail.Overview != "" {
			body := ui.ButtonBase(c).Key("p-expand").FillWidth().Label(m.ExpandAll()).
				Tooltip(m.ExpandAll()).Background(ui.Transparent).AlignItems(ui.Start)
			if p.expanded {
				body.Tooltip(m.CollapseAll())
			}
			body.Children(func() {
				overview := ui.Text(c, p.detail.Overview).FontSize(12.5).LineHeight(1.6).
					TextColor(t.TextMuted).FillWidth()
				if !p.expanded {
					overview.MaxLines(1)
				}
			})
			if body.Clicked() {
				p.ToggleExpanded()
			}
		}

		p.episodePanel(c, t, m, width)
	})
}

func (p *Page) panelHeader(c *ui.Context, t *ui.Theme, m locales.Messages) {
	ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(6).Children(func() {
		ui.Column(c).Grow(1).Gap(5).Children(func() {
			ui.Row(c).AlignItems(ui.End).Gap(8).Children(func() {
				ui.Text(c, p.detail.Title).FontSize(16).Bold().TextColor(t.Text).MaxLines(2)
				if position := p.positionText(m); position != "" {
					ui.Text(c, position).FontSize(11).TextColor(t.TextMuted).NoWrap()
				}
			})
			ui.Text(c, p.metaLine(m)).FontSize(11).TextColor(t.TextMuted)
		})
		// The cross here puts the panel away, not the player: it is the
		// panel's own close button, so a viewer who is done with the episode
		// list keeps watching. The stage's own control in the pill does the
		// same, and the stage's fallback keeps the way out of the player.
		close := ui.ButtonBase(c).Key("p-close").Size(30, 30).Radius(15).Label(m.CollapsePanel()).
			Tooltip(m.CollapsePanel()).Background(ui.Transparent)
		if close.Hovered() {
			close.Background(t.SurfaceHover)
		}
		close.Children(func() { ui.Icon(c, icons.Parse("close-circle-linear")).Size(20, 20).TextColor(t.TextMuted) })
		if close.Clicked() {
			p.CollapsePanel()
		}
	})
}

// metaLine is the kind of show, how many issues and videos it holds, and how
// long an episode runs: what the panel is looking at, before the list says it.
func (p *Page) metaLine(m locales.Messages) string {
	parts := make([]string, 0, 3)
	if kind := showKindText(m, p.detail.Kind); kind != "" {
		parts = append(parts, kind)
	}
	issues, videos := p.counts()
	if videos > 0 {
		parts = append(parts, joinMeta([]string{
			m.PanelIssueCount(strconv.Itoa(issues)),
			m.PanelVideoCount(strconv.Itoa(videos)),
		}))
	}
	if p.detail.Year > 0 {
		parts = append(parts, strconv.Itoa(p.detail.Year))
	}
	return joinMeta(parts)
}

// showKindText names the category the source gave the title, empty when it
// named none.
func showKindText(m locales.Messages, kind source.Kind) string {
	switch kind {
	case source.Movie:
		return m.CategoryMovie()
	case source.Series:
		return m.CategorySeries()
	case source.Anime:
		return m.CategoryAnime()
	case source.Variety:
		return m.CategoryVariety()
	}
	return ""
}

// counts is how many issues the list holds and how many videos under them: a
// video without a number is its own issue, since it is read on its own.
func (p *Page) counts() (issues, videos int) {
	seen := map[int]bool{}
	for _, item := range p.items {
		videos++
		seen[item.EP] = true
	}
	return len(seen), videos
}

func joinMeta(parts []string) string {
	out := ""
	for i, part := range parts {
		if i > 0 {
			out += " · "
		}
		out += part
	}
	return out
}

// sourceLine is the playback line as one plain row: the label, then a chip per
// line with the one in force carrying the accent dot. It sits right under the
// title because every list under it is that line's list, and a dropdown here
// would hide the choice behind a click on what is otherwise the panel's first
// decision. A title mirrored on a dozen sites offers more chips than the panel
// holds, so they sit in a band that scrolls sideways rather than wrapping the
// row taller or being cut off at the panel's edge.
func (p *Page) sourceLine(c *ui.Context, t *ui.Theme, m locales.Messages, width float32) {
	lines := p.playback.Lines
	if len(lines) == 0 {
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Text(c, m.PlaybackSource()).FontSize(10.5).TextColor(t.TextMuted).NoWrap().Shrink(0)
		// The band takes what the label leaves and scrolls inside it. MinWidth(0)
		// lets it shrink below the width its chips ask for, and Shrink(0) on
		// each chip keeps that width: together they are the room it scrolls
		// through.
		ui.ScrollHorizontal(c).TrackScroll(&p.lineScroll).ScrollbarAxes(false, false).Grow(1).Height(24).MinWidth(0).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
				for _, line := range lines {
					value := line.ID
					on := value == p.lineID
					label := lineLabelText(line)
					chip := ui.ButtonBase(c).Key("p-line:" + value).Height(24).Radius(12).
						PaddingX(9).AlignItems(ui.Center).Gap(5).Label(label).Tooltip(label).
						Background(design.PlayerPanelSeat(t)).TextColor(t.Text).Shrink(0)
					if !on {
						chip.Background(ui.Transparent).TextColor(t.TextMuted)
					}
					chip.Children(func() {
						if on {
							ui.Box(c).Size(5, 5).Radius(2.5).Background(t.Accent)
						}
						ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).NoWrap()
					})
					if chip.Clicked() && !on {
						p.pickLine(value)
					}
				}
			})
		})
	})
}

// viewMenu is the button in the panel's own corner that lists the ways to read
// the show. The ways are here rather than in a row of their own because the
// parser already picks one and most viewers never change it: a bar that is
// passed over every time is a bar that takes the list's room.
func (p *Page) viewMenu(c *ui.Context, t *ui.Theme, m locales.Messages) {
	button := ui.ButtonBase(c).Key("p-view").Size(30, 30).Radius(15).
		Label(m.PanelView()).Tooltip(m.PanelView()).Background(ui.Transparent)
	if button.Hovered() {
		button.Background(t.SurfaceHover)
	}
	button.Children(func() {
		ui.Icon(c, icons.Parse("widget-2-linear")).Size(18, 18).TextColor(t.TextMuted)
	})
	if button.Clicked() {
		p.viewOpen = !p.viewOpen
		p.invalidate()
	}
	ui.PopoverBase(c, button, &p.viewOpen, func(panel ui.Element) {
		panel.Padding(6).Radius(12).Material(glass.Glass{}).MinWidth(168)
		views := []PanelView{PanelAuto, PanelGrid, PanelGrouped, PanelList, PanelFilter}
		labels := []string{
			m.PanelViewAuto(), m.PanelViewGrid(), m.PanelViewGrouped(),
			m.PanelViewList(), m.PanelViewFilter(),
		}
		for i, view := range views {
			value := view
			item := ui.ButtonBase(c).Key("panel-view:" + strconv.Itoa(i)).Height(30).
				Radius(8).PaddingX(10).Grow(1).Label(labels[i]).Background(ui.Transparent)
			item.Children(func() {
				ui.Text(c, labels[i]).FontSize(12.5).TextColor(t.Text).Grow(1)
				if value == p.view() {
					ui.Icon(c, icons.Parse("check-linear")).Size(15, 15).TextColor(t.Accent)
				}
			})
			if item.Hovered() {
				item.Background(design.NavigationTint())
			}
			if item.Clicked() {
				choice := p.choice()
				choice.View = value
				p.setChoice(choice)
				p.viewOpen = false
				p.invalidate()
			}
		}
	})
}

// danmakuWhyLine is what the layer says about itself, or nothing when it has
// nothing to explain: a layer holding comments speaks for itself, and one the
// source never carries at all is silence the viewer already expects.
func (p *Page) danmakuWhyLine(m locales.Messages) string {
	if len(p.comments) > 0 {
		return ""
	}
	switch {
	case p.commentWhy == commentUnsupported:
		// A source without comments says so once the viewer asks for the layer,
		// and not before: a player that greets a viewer with what it lacks is
		// noise about a feature they may not have wanted.
		if p.danmaku {
			return m.DanmakuUnsupported()
		}
		return ""
	case p.commentWhy == commentLoading || !p.danmakuTried:
		if p.danmaku {
			return m.DanmakuLoading()
		}
		return ""
	default:
		return p.commentWhyText(m)
	}
}

func (p *Page) commentWhyText(m locales.Messages) string {
	switch p.commentWhy {
	case commentNoMatch:
		return m.DanmakuNoMatch()
	case commentNoEpisode:
		return m.DanmakuNoEpisode()
	case commentEmpty:
		return m.DanmakuEmpty()
	case commentFailed:
		return m.DanmakuFailed()
	case commentUnsupported:
		return m.DanmakuUnsupported()
	case commentReady:
		return m.EmptyTab()
	default:
		return m.DanmakuLoading()
	}
}

func (p *Page) noticeText(m locales.Messages) string {
	switch p.notice {
	case noticeUnavailable:
		return m.EpisodeUnavailable()
	case noticeUnsupported:
		return m.VideoUnsupported()
	case noticeAccessKey:
		return m.AccessKeyNeeded()
	case noticeUnreachable:
		return m.SourceUnreachable()
	case noticeFailed:
		return m.PlaybackFailed()
	case noticeNoFrame:
		return m.NoPicture()
	default:
		if p.err != nil {
			return p.err.Error()
		}
		return ""
	}
}

func (p *Page) episodeLabel(m locales.Messages, episode source.Episode) string {
	if episode.Title != "" {
		return episode.Title
	}
	return m.EpisodeNumber(strconv.Itoa(episode.Number))
}

func lineLabel(lines []source.Line, id string) string {
	for _, line := range lines {
		if line.ID == id {
			return lineLabelText(line)
		}
	}
	if len(lines) > 0 {
		return lineLabelText(lines[0])
	}
	return ""
}

func lineLabelText(line source.Line) string {
	if line.Label != "" {
		return line.Label
	}
	return line.ID
}

func rateLabel(rate float64) string {
	if rate == float64(int(rate)) {
		return strconv.Itoa(int(rate)) + "x"
	}
	return strconv.FormatFloat(rate, 'g', -1, 64) + "x"
}

// Geometry of the settings box, named once so the box itself and the layer that
// fades behind it always agree on where it is.
const (
	danmakuBoxWidthMax float32 = 268
	danmakuBoxMargin   float32 = 24
	danmakuBoxGap      float32 = 8
	// danmakuBoxFade is how much of the crossing a line spends fading down as it
	// nears the box: a short share, so a line is either plainly readable or
	// plainly behind the box, not half of both.
	danmakuBoxFade float32 = 0.12
)

// danmakuBoxWidth is how wide the settings box is at this stage width: the
// picture's own width less a margin either side when the picture is too narrow
// to hang it in.
func danmakuBoxWidth(width float32) float32 {
	if width < danmakuBoxWidthMax+96 {
		return width - 48
	}
	return danmakuBoxWidthMax
}

// clearOfBox is how much of a line is left showing when its span of the picture
// runs into the settings box: 1 while it is clear of the box, 0 once it is
// inside it, and a slide between the two as it goes under. A pinned line that
// stays under the box ends up invisible rather than hidden, which is the same
// thing to the viewer and costs no separate rule.
func clearOfBox(left, textWidth, boxLeft, boxEdge, fade float32) float32 {
	if boxEdge <= 0 {
		return 1
	}
	right := left + textWidth
	switch {
	case right <= boxEdge:
		return 1
	case left >= boxLeft:
		return 0
	}
	// The line is partway in: measure how far its right edge has crossed the gap
	// under the box.
	if fade <= 0 || boxLeft <= boxEdge {
		return 0
	}
	inside := (right - boxEdge) / (boxLeft - boxEdge)
	if inside <= 0 {
		return 1
	}
	if inside >= 1 {
		return 0
	}
	return 1 - inside
}

// lanesWidth is how wide a line of the layer is, measured the way the layer
// measures it when it seats lanes.
func lanesWidth(text string, size float32) float32 {
	return float32(textWidth(text, size))
}

// rowsIn is how many rows of the layer fit between from and to, the top and
// bottom of the band the viewer picked.
func rowsIn(from, to float32) int {
	fits := int((to - from) / design.DanmakuLaneHeight)
	if fits < 1 {
		fits = 1
	}
	return fits
}

// clock writes a media time as m:ss, or h:mm:ss past an hour.
func clock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d / time.Second)
	h, m, s := total/3600, (total/60)%60, total%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}
