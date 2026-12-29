package player

import (
	"math"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/page"
	"luvia/apps/desktop/internal/shape"
	"luvia/apps/desktop/internal/titlebar"
	"luvia/apps/desktop/internal/titles"
	"luvia/apps/desktop/locales"
)

// The player's measures.
const (
	edgeX, edgeY = 40, 36
	miniEdge     = 12
	paneWidth    = 416
	// paneLeast is the narrowest the pane goes to leave a small window half of
	// its picture, and sheetShare how much of a portrait one it takes from
	// below.
	paneLeast  = 320
	sheetShare = 0.46
	// playScale is how much closer a playing picture stands than a paused one.
	playScale = 1.03
	barLine   = 52
	// popoverGap keeps popovers clear of the header and window buttons, and
	// popoverBottom lifts them above the progress track and controls row from
	// the bottom of the footer column.
	popoverGap    = 12
	popoverBottom = 140
	// The first row lies closer to the window's edges than the last: the
	// window's buttons stand in it, macOS's lights at its left.
	headX, headY     = 24, 14
	buttonsGap       = 16
	LightsX, LightsY = headX, headY + (barLine-titlebar.LightSize)/2
)

// Fills over the picture, the same in both themes.
var (
	onVeil       = design.Shine.Alpha(0.08)
	onVeilStrong = design.Shine.Alpha(0.16)
	barOutline   = shape.Round(28, 24, 27, 25)
)

type view struct {
	*Page
	m    func() locales.Messages
	size ui.Reader[ui.Size]
	bar  ui.Reader[ui.TitleBar]
	// list is how far the pane has scrolled, one of its own each time it opens.
	list *ui.ScrollState
}

func (v *view) clock(p *ui.Painter) time.Time {
	if v.playhead != nil {
		return v.now()
	}
	return p.Now()
}

func (v *view) narrow() bool { return v.size.Get().Width < design.Narrow }

func (v *view) edge() float32 {
	if v.narrow() {
		return design.NarrowGutter
	}
	return edgeX
}

// buttons is how much of the first row the window's buttons take at its ends:
// the lights of macOS, or the ones drawn here. Full screen has neither.
func (v *view) buttons() (left, right float32) {
	if bar := v.bar.Get(); bar.Left > 0 {
		return bar.Left - headX, 0
	}
	if v.cinema.Get() {
		return 0, 0
	}
	return titlebar.Room(v.deps.Buttons)
}

// paneTop is where the pane's content begins: under the window's buttons where
// they stand over it. Those at the left it only meets in a narrow window.
func (v *view) paneTop() float32 {
	if v.below() {
		return panePad
	}
	left, right := v.buttons()
	if right > 0 || left > 0 && v.size.Get().Width-v.paneRoom() < headX+left {
		return headY + barLine
	}
	return panePad
}

// buttonsOverPane reports whether the drawn buttons stand on the pane.
func (v *view) buttonsOverPane() bool {
	_, right := v.buttons()
	return right > 0 && v.panelOpen.Get() && !v.below()
}

// below reports whether the pane rises from the window's lower edge instead of
// lying along its right: a portrait picture has height to spare and no width.
func (v *view) below() bool { return v.size.Get().Height > v.size.Get().Width }

// paneRoom is how wide the pane of episodes is, and paneTall how high.
func (v *view) paneRoom() float32 {
	width := v.size.Get().Width
	if v.below() {
		return width
	}
	return min(paneWidth, max(paneLeast, width/2), width)
}

func (v *view) paneTall() float32 {
	height := v.size.Get().Height
	if v.below() {
		return height * sheetShare
	}
	return height
}

// shape is the picture's width over its height, 0 before it is known.
func (v *view) shape() float64 {
	if p := v.player.Get(); p != nil && p.Ready() {
		if w, h := p.Size(); w > 0 && h > 0 {
			return float64(w) / float64(h)
		}
	}
	return 0
}

// fit fills a window of the picture's shape, where a contained picture could
// leave a line of a pixel at its edge, and shows it whole in any other.
func (v *view) fit() ui.Fit { return fitIn(v.size.Get(), v.shape()) }

func fitIn(size ui.Size, shape float64) ui.Fit {
	if shape > 0 && size.Height > 0 && math.Abs(float64(size.Width)-float64(size.Height)*shape) < 4 {
		return ui.Cover
	}
	return ui.Contain
}

func round(f float64) float64 { return math.Round(f) }

// View shows the player.
func (p *Page) View() {
	c := ui.Current()
	v := &view{p, page.Messages(), c.Size(), c.TitleBar(), ui.NewScrollState()}
	v.keys(c)
	// The first picture is answered at once, not at the next look.
	ui.Watch(func() bool { e := p.player.Get(); return e != nil && e.Ready() }, func(on, _ bool) {
		if on {
			p.look()
		}
	})
	ui.Watch(v.shape, func(ratio, _ float64) {
		if ratio > 0 && p.deps.Shape != nil {
			p.deps.Shape(ratio)
		}
	})
	p.bars.attach(p, c, func(on bool) string {
		if on {
			return v.m().DanmakuTurnedOn()
		}
		return v.m().DanmakuTurnedOff()
	})
	shown := p.bars.shown.Get
	root := ui.Box().Role(ui.RoleGroup).Label(func() string { return v.m().PlayLabel() }).
		Style(controls.Fill, s.Overflow(s.Clip), s.Background(design.PictureInk), s.TextColor(design.OnPicture), s.Dynamic(func() s.Attr {
			if shown() {
				return s.Cursor(s.CursorDefault)
			}
			return s.Cursor(s.CursorNone)
		}))
	root.OnPointerMove(func(_, _ float32) { p.bars.wake(p) })
	root.Children(func() {
		v.picture()
		shade := ui.Box().PassThrough(true).Style(controls.Fill, s.Background(design.PictureInk.Alpha(0.2))).Children(func() {
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Height(110),
				ui.GradientFill(ui.LinearGradient{From: design.PictureInk.Alpha(0.45), To: design.PictureInk.Alpha(0), Angle: 180}))
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(260),
				ui.GradientFill(ui.LinearGradient{From: design.PictureInk.Alpha(0), To: design.PictureInk.Alpha(0.68), Angle: 180}))
		})
		v.leaving(shade)
		v.stageButton(c)
		// The top moves the window. The controls lie over it.
		ui.Row().DragWindow().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Height(headY+barLine))
		ui.Show(p.danmaku.Get, v.danmakuLayer)
		v.states()
		v.chrome()
		ui.Show(p.panelOpen.Get, v.pane)
		ui.Show(func() bool { return !v.cinema.Get() }, func() {
			buttons := ui.Box().PassThrough(true).IgnoreInput(func() bool { return !shown() }).Style(controls.Fill)
			v.leaving(buttons)
			buttons.Children(func() {
				ui.DynamicOn(func() struct{ over, mini bool } {
					return struct{ over, mini bool }{v.buttonsOverPane(), v.mini.Get()}
				}, func(st struct{ over, mini bool }) {
					look := titlebar.Look{Ink: design.OnPicture, Hover: onVeilStrong}
					buttons := p.deps.Buttons
					if st.mini && len(buttons.End) > 0 {
						// In mini mode only keep close so users cannot maximize a pinned mini window.
						buttons = mygo.WindowButtons{End: []string{"close"}}
					}
					if st.over {
						// The pane has the theme's colors, and its top moves the
						// window as the picture's does.
						look = titlebar.Look{Ink: design.Ink, Hover: design.VeilStrong}
						ui.Row().DragWindow().Style(s.Position(s.Absolute), s.Right(0), s.Top(0), s.Width(v.paneRoom), s.Height(headY+barLine))
					}
					titlebar.Buttons(buttons, p.deps.Window, look, titlebar.Middle(headX-8, headY, barLine))
				})
			})
		})
	})
}

// leaving fades el out with the controls, and back a little faster.
func (v *view) leaving(el ui.Element) {
	shown := v.bars.shown
	fade := func(d time.Duration) ui.Animation {
		return ui.Animation{Duration: d, Ease: design.EaseOut, NonMotion: true}
	}
	seen := ui.NewAnimated(1, fade(design.Tone))
	ui.Watch(shown.Get, func(on, _ bool) {
		if on {
			seen.Animate(1, fade(design.Tone))
		} else {
			seen.Animate(0, fade(design.BarsOut))
		}
	})
	el.Style(ui.LiveOpacity(seen))
}

func (v *view) keys(c *ui.Context) {
	key := func(k ui.Key, do func()) {
		ui.Shortcut(0, k, func() {
			do()
			v.bars.wake(v.Page)
		})
	}
	key(ui.KeySpace, v.TogglePlay)
	key(ui.KeyLeft, func() { v.SeekBy(-seekStep) })
	var cancelKeyBoost func()
	pendingKeySeek := false
	stopKeyBoost := func() {
		if cancelKeyBoost != nil {
			cancelKeyBoost()
			cancelKeyBoost = nil
		}
		v.stopBoost()
	}
	ui.Shortcut(0, ui.KeyRight, func() {
		if c.ShortcutRepeated() {
			// A held key boosts from the start; only a short tap seeks.
			if pendingKeySeek {
				pendingKeySeek = false
				v.startBoost()
				if !v.boosting.Peek() {
					v.SeekBy(seekStep)
				}
			} else {
				v.startBoost()
			}
			if cancelKeyBoost != nil {
				cancelKeyBoost()
			}
			cancelKeyBoost = c.After(boostKeyIdle, stopKeyBoost)
			return
		}
		pendingKeySeek = true
		v.bars.wake(v.Page)
	})
	ui.Watch(func() bool { return c.KeyDown(ui.KeyRight) }, func(down, _ bool) {
		if !down {
			if pendingKeySeek {
				pendingKeySeek = false
				v.SeekBy(seekStep)
			}
			stopKeyBoost()
		}
	})
	ui.OnCleanup(stopKeyBoost)
	for _, k := range []ui.Key{ui.KeyUp, ui.KeyDown, ui.KeyPageUp, ui.KeyPageDown} {
		key(k, func() { v.press(k) })
	}
	key(ui.KeyM, v.ToggleMute)
	key(ui.KeyF, v.ToggleFullScreen)
	key(ui.KeyP, v.ToggleMini)
	key(ui.KeyT, v.TogglePinned)
	key(ui.KeyD, v.ToggleDanmaku)
	key(ui.KeyBracketLeft, func() { v.StepRate(-1) })
	key(ui.KeyBracketRight, func() { v.StepRate(1) })
	key(ui.KeyEscape, v.escape)
}

// stageButton handles click-to-toggle-play and long-press temporary fast-forward.
func (v *view) stageButton(c *ui.Context) {
	p := v.Page
	stage := ui.ButtonBase().FocusRing(false).TabStop(false).Label(v.playName).Style(controls.Fill)
	var cancelHold func()
	swallowClick := false
	boostFired := false
	stage.OnPress(func(down bool) {
		if cancelHold != nil {
			cancelHold()
			cancelHold = nil
		}
		if !down {
			if boostFired || p.boosting.Peek() {
				p.stopBoost()
				swallowClick = true
			}
			boostFired = false
			return
		}
		swallowClick = false
		boostFired = false
		if !p.playing.Peek() || p.danmakuOpen.Peek() || p.settingsOpen.Peek() {
			return
		}
		cancelHold = c.After(boostDelay, func() {
			cancelHold = nil
			p.startBoost()
			boostFired = p.boosting.Peek()
		})
	})
	stage.OnClick(func() {
		if swallowClick {
			swallowClick = false
			return
		}
		if p.danmakuOpen.Peek() || p.settingsOpen.Peek() {
			p.closePanes()
			return
		}
		p.TogglePlay()
	})
	ui.OnCleanup(func() {
		if cancelHold != nil {
			cancelHold()
			cancelHold = nil
		}
		p.stopBoost()
	})
}

// press does what a key does wherever the focus is.
func (v *view) press(k ui.Key) {
	switch k {
	case ui.KeyUp:
		v.SetVolume(v.volume.Peek() + soundStep)
	case ui.KeyDown:
		v.SetVolume(v.volume.Peek() - soundStep)
	case ui.KeyPageUp:
		v.Previous()
	case ui.KeyPageDown:
		v.Next()
	}
}

// picture is the video, whole: a portrait drama keeps its edges, and what it
// leaves of the window is dark.
func (v *view) picture() {
	near := ui.AnimateTo(func() float32 {
		if v.playing.Get() {
			return playScale
		}
		return 1
	}, ui.Animation{Duration: design.PictureSettle, Ease: design.EaseWater})
	frame := ui.Box().PassThrough(true).Style(controls.Fill, ui.LivePose(ui.AnimatedPose{Scale: near})).Children(func() {
		ui.DynamicOn(v.player.Get, func(p *ui.VideoPlayer) {
			if p != nil {
				ui.DynamicOn(v.fit, func(fit ui.Fit) { ui.Video(p).Fit(fit).Style(s.Width(s.Fill), s.Height(s.Fill)) })
			}
		})
	})
	ui.Effect(func() {
		if v.sharpen.Get() {
			frame.Effect(getSharpenEffect())
		} else {
			frame.Effect(nil)
		}
	})
}

func (v *view) playName() string {
	if v.playing.Get() {
		return v.m().PauseLabel()
	}
	return v.m().PlayLabel()
}

func (v *view) episodeName() string {
	i := v.index.Get()
	if i < 0 || i >= len(v.episodes) {
		return ""
	}
	e := v.episodes[i]
	if e.Title != "" {
		return e.Title
	}
	return v.m().EpisodeNumber(strconv.Itoa(e.Number))
}

// states are what stands in the middle while there is no moving picture: the
// wait and how long it has run, or what went wrong.
func (v *view) states() {
	center := func(content func()) {
		ui.Column().PassThrough(true).Style(controls.Fill, s.Align(s.Center), s.Justify(s.Center),
			s.PaddingRight(func() float32 {
				if v.panelOpen.Get() && !v.below() {
					return v.paneRoom()
				}
				return 0
			}),
			s.PaddingBottom(func() float32 {
				if v.panelOpen.Get() && v.below() {
					return v.paneTall()
				}
				return 0
			})).Children(content)
	}
	ui.Show(func() bool { return v.waiting.Get() != waitNone }, func() {
		center(func() {
			pill := ui.Row().Role(ui.RoleStatus).Style(s.Height(barLine), s.PaddingX(22), s.Gap(12), s.Align(s.Center), design.Body(15, 22.5, design.Medium))
			v.glass(pill, shape.Pill()).Children(func() {
				shape.Alive(ui.Box().Style(s.Size(14), s.NoShrink(true)), design.PictureMark)
				ui.Text(func() string {
					if v.waiting.Get() == waitBuffering {
						return v.m().Buffering()
					}
					return v.m().Preparing()
				})
				ui.Text(func() string {
					v.ticks.Get()
					return v.waited()
				}).Style(design.Body(13, 19.5, design.Regular), design.Digits, s.TextColor(design.OnPicture.Alpha(0.7)))
			})
		})
	})
	ui.Show(func() bool { return v.notice.Get() != noticeNone }, func() {
		center(func() {
			ui.Column().Role(ui.RoleAlert).Style(s.Align(s.Center), s.MaxWidth(640), s.PaddingX(24)).Children(func() {
				ui.Text(v.wrong).Style(design.Title(28, 42, design.Bold), s.TextAlign(s.Center))
				leave := func() string { return v.m().ClosePlayer() }
				b := ui.ButtonBase().Label(leave).OnClick(v.Back).Style(s.MarginTop(28), s.Height(52), s.PaddingX(28), s.Align(s.Center),
					design.Body(16, 24, design.Semibold), s.TextColor(design.PictureInk))
				controls.Surface(b, shape.Round(27, 22, 26, 24), controls.Always(design.OnPicture), controls.Always(design.OnPicture), design.Fade(design.Quick)).
					Children(func() { ui.Text(leave) })
			})
		})
	})
	ui.Show(func() bool { return v.boosting.Get() }, func() {
		ui.Row().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(func() float32 {
			if v.mini.Get() {
				return miniEdge
			}
			return headY + barLine + 12
		}), s.Justify(s.Center)).Children(func() {
			pill := ui.Row().Role(ui.RoleStatus).Style(s.Height(36), s.PaddingX(16), s.Gap(8), s.Align(s.Center),
				design.Body(14, 21, design.Semibold), design.Digits)
			v.glass(pill, shape.Pill()).Children(func() {
				ui.Box().Style(s.TextColor(design.PictureMark), s.NoShrink(true)).Children(func() {
					controls.Icon("player-track-next", 16)
				})
				ui.Text(func() string { return v.m().FastForwarding(rateLabel(v.boostRate.Get())) })
			})
		})
	})
	ui.Show(func() bool { return v.why() != "" && v.waiting.Get() == waitNone }, func() {
		word := ui.Text(v.why).Role(ui.RoleStatus).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(headY+barLine+12), s.TextAlign(s.Center),
			design.Body(14, 21, design.Medium), s.TextColor(design.OnPicture.Alpha(0.7)), ui.TextShadow(0, 1, 3, design.Shade.Alpha(0.8)))
		word.PassThrough(true)
		v.leaving(word)
	})
}

func (v *view) wrong() string {
	m := v.m()
	switch v.notice.Get() {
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
	}
	if err := v.failure.Get(); err != nil {
		return err.Error()
	}
	return ""
}

// waited is how long the wait has run, and how fast what it waits for comes.
func (v *view) waited() string {
	line := v.m().Waited(WaitLabel(v.since()))
	if v.deps.Cache == nil {
		return line
	}
	got := v.deps.Cache.Transfer()
	if got.Rate <= 0 {
		return line
	}
	if got.Done > 0 {
		line += "  " + formatBytes(got.Done)
	}
	value, unit := SpeedLabel(got.Rate)
	if unit == kilobytes {
		return line + "  " + v.m().LoadSpeedKB(value)
	}
	return line + "  " + v.m().LoadSpeed(value)
}

func (v *view) glass(el ui.Element, o shape.Outline) ui.Element {
	return shape.Glaze(el, shape.Pane{Outline: o, Blur: design.BlurBar,
		Tone: shape.Solid(design.PictureGlass)})
}

// popoverMaxHeight keeps a popover below the header/window buttons and above
// the progress track, however short the window is.
func (v *view) popoverMaxHeight() float32 {
	top := max(headY+barLine, v.bar.Get().Height) + popoverGap
	return max(0, v.size.Get().Height-top-(edgeY+popoverBottom))
}

// popover is a glass panel over the controls that open it. It caps its height
// to stay below the header and scrolls when the window is shorter than its
// content.
func (v *view) popover(label func() string, width float32, content func()) {
	pane := ui.Column().Role(ui.RoleGroup).Label(label).Style(
		s.Position(s.Absolute), s.Right(v.edge), s.Bottom(popoverBottom),
		s.Width(func() float32 { return min(width, v.size.Get().Width-2*v.edge()) }),
		s.MaxHeight(v.popoverMaxHeight),
		s.Padding(20), s.Origin(0.4, 1), s.TextColor(design.OnPicture),
		s.Enter(s.Opacity(0), s.Scale(0.8), s.Y(20)), s.Exit(s.Opacity(0), s.Scale(0.9), s.Y(12)),
		ui.Animate(&ui.Transition{Animation: design.Water, Pose: true, Opacity: true}))
	pane.OnPressInside(func() {})
	shape.Glaze(pane, shape.Pane{Outline: shape.Round(30), Blur: design.BlurPane, Lift: 30,
		Tone: shape.Solid(design.PictureInk.Alpha(0.8))})
	pane.Children(func() {
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(content)
	})
}

// chrome is everything over the picture that leaves with the idle pointer. The
// pane of episodes lies over it.
func (v *view) chrome() {
	hidden := func() bool { return !v.bars.shown.Get() }
	headLeft := func() float32 {
		if left, _ := v.buttons(); left > 0 {
			return headX + left + buttonsGap
		}
		return v.edge()
	}
	headRight := func() float32 {
		if _, buttons := v.buttons(); buttons > 0 {
			return headX + buttons + buttonsGap
		}
		return min(headX, v.edge())
	}
	ui.DynamicOn(v.mini.Get, func(mini bool) {
		if mini {
			v.miniChrome(hidden)
			return
		}
		ui.Column().PassThrough(true).IgnoreInput(hidden).Style(controls.Fill, s.Justify(s.SpaceBetween), s.PaddingTop(headY), s.PaddingBottom(edgeY)).Children(func() {
			head := ui.Row().PassThrough(true).Style(s.PaddingLeft(headLeft), s.PaddingRight(headRight), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(16))
			v.leaving(head)
			head.Children(v.header)
			foot := ui.Column().Style(s.PaddingLeft(v.edge), s.PaddingRight(v.edge))
			v.leaving(foot)
			foot.Children(v.footer)
		})
	})
}

// miniChrome renders the compact overlay used in always-on-top mini-window mode.
func (v *view) miniChrome(hidden func() bool) {
	ui.Column().PassThrough(true).IgnoreInput(hidden).Style(controls.Fill, s.Justify(s.End), s.Padding(miniEdge)).Children(func() {
		foot := ui.Column().Style(s.Gap(6))
		v.leaving(foot)
		foot.Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				v.track()
			})
			ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
				bar := ui.Row().Style(s.Height(40), s.PaddingX(6), s.Gap(2), s.Align(s.Center))
				v.glass(bar, barOutline).Children(func() {
					v.tool(toolSpec{icon: func() string {
						if v.playing.Get() {
							return "player-pause-filled"
						}
						return "player-play-filled"
					}, label: v.playName, click: v.TogglePlay})
					v.tool(toolSpec{icon: func() string {
						if v.heard() <= 0 {
							return "volume-off"
						}
						return "volume"
					}, label: func() string {
						if v.heard() <= 0 {
							return v.m().UnmuteLabel()
						}
						return v.m().MuteLabel()
					}, click: v.ToggleMute})
				})
				exitBar := ui.Row().Style(s.Height(40), s.PaddingX(6), s.Align(s.Center))
				v.glass(exitBar, barOutline).Children(func() {
					v.tool(toolSpec{icon: named("picture-in-picture-off"), label: func() string { return v.m().MiniWindowExit() }, click: v.ToggleMini})
				})
			})
		})
	})
}

// header says what plays, on one line with the window's buttons.
func (v *view) header() {
	ui.Row().PassThrough(true).Style(s.Align(s.Center), s.Gap(12), s.MinWidth(0), s.Shrink(1),
		design.Body(17, 25.5, design.Semibold)).Children(func() {
		ui.Text(func() string { return v.title.Get().Title }).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		ui.Text(v.episodeName).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.TextColor(design.OnPicture.Alpha(0.7)))
	})
	bar := ui.Row().Style(s.Height(barLine), s.PaddingX(8), s.Gap(4), s.Align(s.Center), s.NoShrink(true))
	v.glass(bar, barOutline).Children(func() {
		v.level()
		v.tool(toolSpec{icon: func() string {
			if v.heard() <= 0 {
				return "volume-off"
			}
			return "volume"
		}, label: func() string {
			if v.heard() <= 0 {
				return v.m().UnmuteLabel()
			}
			return v.m().MuteLabel()
		}, click: v.ToggleMute})
		v.tool(toolSpec{icon: named("pin"), on: v.pinned.Get, label: func() string {
			if v.pinned.Get() {
				return v.m().UnpinWindow()
			}
			return v.m().PinWindow()
		}, click: v.TogglePinned})
		v.tool(toolSpec{icon: named("layout-grid"), label: func() string {
			if v.panelOpen.Get() {
				return v.m().CollapsePanel()
			}
			return v.m().ExpandPanel()
		}, click: v.TogglePanel})
	})
}

func (v *view) footer() {
	ui.Show(func() bool { return v.toast.Get() != "" }, func() {
		ui.Row().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(-56), s.Justify(s.Center)).Children(func() {
			word := ui.Text(ui.Untrack(v.toast.Get)).Role(ui.RoleStatus).Style(s.Padding(8, 20), design.Body(14, 21, design.Regular),
				s.Enter(s.Opacity(0), s.Y(12), s.Scale(0.8)), s.Exit(s.Opacity(0), s.Scale(0.9)),
				ui.Animate(&ui.Transition{Animation: design.Water, Pose: true, Opacity: true}))
			v.glass(word, shape.Pill())
		})
	})
	ui.Row().Role(ui.RoleHeading).Level(1).Style(s.Align(s.Baseline), s.Gap(16), s.MinWidth(0), ui.TextShadow(0, 1, 4, design.PictureText)).Children(func() {
		ui.Text(func() string { return v.title.Get().Title }).Style(s.SingleLine(true), s.Shrink(1), s.Dynamic(func() s.Attr {
			if v.narrow() {
				return design.Title(28, 35, design.Bold)
			}
			return design.Title(44, 55, design.Bold)
		}))
		ui.Text(v.episodeName).Style(design.Title(20, 25, design.Medium), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
	})
	ui.Row().Style(s.MarginTop(20), s.Gap(20), s.Align(s.Center), design.Body(15, 22.5, design.Medium), design.Digits, ui.TextShadow(0, 1, 4, design.PictureText)).Children(func() {
		ui.Text(func() string {
			if v.scrubbing.Get() {
				return titles.Clock(fraction(v.duration(), v.scrub.Get()))
			}
			return titles.Clock(v.position())
		}).Style(s.NoShrink(true))
		v.track()
		ui.Text(func() string { return LengthLabel(v.duration()) }).Style(s.NoShrink(true))
	})
	ui.Row().Style(s.MarginTop(16), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12), s.Wrap(true)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			v.tool(toolSpec{big: true, icon: named("rewind-backward-10"), label: func() string { return v.m().Rewind10() }, click: func() { v.SeekBy(-seekStep) }})
			v.playButton()
			v.tool(toolSpec{big: true, icon: named("rewind-forward-10"), label: func() string { return v.m().Forward10() }, click: func() { v.SeekBy(seekStep) }})
		})
		bar := ui.Row().Style(s.Height(barLine), s.PaddingX(8), s.Gap(4), s.Align(s.Center))
		v.glass(bar, barOutline).Children(v.tools)
	})
	// Popovers hang from the footer column so they stay right-aligned even when
	// the controls row wraps, and never get clipped by the glass toolbar.
	ui.Show(v.danmakuOpen.Get, v.danmakuPane)
	ui.Show(v.settingsOpen.Get, v.videoSettingsPane)
}

func (v *view) tools() {
	v.danmakuButton()
	v.tool(toolSpec{icon: named("player-skip-back"), label: func() string { return v.m().PreviousEpisode() }, click: v.Previous})
	v.tool(toolSpec{icon: named("player-skip-forward"), label: func() string { return v.m().NextEpisode() }, click: v.Next})
	speed := func() string { return v.m().PlaybackSpeed() }
	b := ui.ButtonBase().Label(speed).Tooltip(speed).Value(func() string { return rateLabel(v.rate.Get()) }).OnClick(v.CycleRate).
		Style(s.Height(40), s.MinWidth(48), s.PaddingX(6), s.Align(s.Center), s.Justify(s.Center), design.Body(15, 22.5, design.Semibold), design.Digits)
	controls.Surface(b, shape.Drop(), controls.Always(design.Clear), controls.Always(onVeilStrong), design.Fade(design.Quick)).
		Children(func() { ui.Text(func() string { return rateLabel(v.rate.Get()) }) })
	v.tool(toolSpec{icon: named("settings"), on: v.settingsOpen.Get, label: func() string {
		return v.m().VideoSettings()
	}, click: v.ToggleVideoSettings})
	v.tool(toolSpec{icon: func() string {
		if v.mini.Get() {
			return "picture-in-picture-off"
		}
		return "picture-in-picture"
	}, label: func() string {
		if v.mini.Get() {
			return v.m().MiniWindowExit()
		}
		return v.m().MiniWindowEnter()
	}, click: v.ToggleMini})
	v.tool(toolSpec{icon: func() string {
		if v.cinema.Get() {
			return "arrows-minimize"
		}
		return "arrows-maximize"
	}, label: func() string {
		if v.cinema.Get() {
			return v.m().ExitFullscreenLabel()
		}
		return v.m().FullscreenLabel()
	}, click: v.ToggleFullScreen})
}

func (v *view) danmakuButton() {
	opened := func() bool { return v.danmakuOpen.Get() }
	pick := func(yes, no s.Color) func() s.Color {
		return func() s.Color {
			if opened() {
				return yes
			}
			return no
		}
	}
	b := ui.ButtonBase().Label(func() string { return v.m().DanmakuLabel() }).Tooltip(func() string {
		if opened() {
			return v.m().DanmakuPanelFold()
		}
		return v.m().DanmakuPanelUnfold()
	}).OnClick(v.ToggleDanmakuPane).Style(s.Height(40), s.MinWidth(40), s.Align(s.Center), s.Justify(s.Center), design.Body(15, 22.5, design.Bold),
		s.Dynamic(func() s.Attr {
			switch {
			case opened():
				return s.TextColor(design.PictureInk)
			case v.danmaku.Get():
				return s.TextColor(design.OnPicture)
			default:
				return s.TextColor(design.OnPicture.Alpha(0.5))
			}
		}),
		ui.Animate(&ui.Transition{Animation: design.Fade(design.Tone), Colors: true}))
	controls.Surface(b, shape.Drop(), pick(design.OnPicture, design.Clear), pick(design.OnPicture, onVeilStrong), design.Fade(design.Tone)).
		Children(func() { ui.Text(func() string { return v.m().DanmakuBadge() }) })
}

func named(icon string) func() string { return func() string { return icon } }

// toolSpec is one round button of the controls.
type toolSpec struct {
	icon, label func() string
	on          func() bool
	click       func()
	big         bool
}

func (v *view) tool(t toolSpec) {
	on := t.on
	if on == nil {
		on = func() bool { return false }
	}
	size, icon := float32(40), float32(22)
	if t.big {
		size, icon = 56, 28
	}
	pick := func(no s.Color) func() s.Color {
		return func() s.Color {
			if on() {
				return design.OnPicture
			}
			return no
		}
	}
	b := ui.ButtonBase().Label(t.label).Tooltip(t.label).OnClick(t.click).Style(s.Size(s.Length(size)), s.Align(s.Center), s.Justify(s.Center),
		s.NoShrink(true), s.Dynamic(func() s.Attr {
			if on() {
				return s.TextColor(design.PictureInk)
			}
			return s.TextColor(design.OnPicture)
		}), s.Pressed(s.Scale(0.82)), ui.Animate(&ui.Transition{Animation: design.Water, Pose: true}))
	controls.Surface(b, shape.Drop(), pick(design.Clear), pick(onVeilStrong), design.Fade(design.Tone)).
		Children(func() { controls.IconOf(t.icon, icon) })
}

// playButton is the one solid drop of the controls.
func (v *view) playButton() {
	b := ui.ButtonBase().Label(v.playName).Tooltip(v.playName).OnClick(v.TogglePlay).FocusRing(false).
		Style(s.Size(76), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.TextColor(design.PictureInk),
			s.Hover(s.Scale(1.06)), s.Pressed(s.Scale(0.88)), ui.Animate(&ui.Transition{Animation: design.Water, Pose: true}))
	breath := &shape.Breath{}
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		o := breath.Hold(p)
		if v.bars.shown.Peek() {
			o = breath.Settle(p)
		}
		shape.Fill(p, o, r, design.OnPicture)
		if b.FocusVisible() {
			shape.Fill(p, o, r, design.PictureMark.Alpha(0.5))
		}
	})
	ui.Watch(v.bars.shown.Get, func(_, _ bool) { b.Repaint() })
	b.Children(func() {
		ui.DynamicOn(v.playing.Get, func(on bool) {
			icon := "player-play-filled"
			if on {
				icon = "player-pause-filled"
			}
			controls.Pop(controls.Icon(icon, 32), 0.6)
		})
	})
}

// vesselMotion is a track deepening under the pointer.
func vesselMotion() ui.Animation { return ui.Animation{Duration: design.Word, Ease: design.EaseWater} }

// track is the film as a vessel filling with light: it deepens under the
// pointer, and the drop rides its surface.
func (v *view) track() {
	over := ui.NewSignal(false)
	at := ui.NewSignal(ui.Untrack(v.share))
	ui.Watch(v.share, func(f, _ float64) { at.Set(f) })
	held, sent := false, -1.0
	sl := ui.SliderBase(at, 0, 1).FocusRing(false).Label(func() string { return v.m().ProgressLabel() }).
		OnHover(over.Set).Style(s.Grow(1), s.MinWidth(0), s.Height(40), s.Cursor(s.CursorPointer))
	sl.OnPress(func(down bool) {
		held = down
		if down {
			sent = -1
			v.scrub.Set(at.Peek())
			v.scrubbing.Set(true)
			return
		}
		v.SeekFraction(at.Peek())
		v.scrubbing.Set(false)
	})
	// The picture follows the hand, one place after the other.
	c, pending := ui.Current(), false
	var follow func()
	follow = func() {
		pending = held && at.Peek() != sent
		if !pending {
			return
		}
		if v.free() {
			sent = at.Peek()
			v.SeekFraction(sent)
		}
		c.After(scrubEvery, follow)
	}
	ui.Watch(at.Get, func(f, _ float64) {
		if !held {
			return
		}
		v.scrub.Set(f)
		if !pending {
			pending = true
			c.After(scrubEvery, follow)
		}
	})
	sl.OnKey(func(k ui.KeyEvent) bool {
		switch k.Key {
		case ui.KeyLeft:
			v.SeekBy(-seekStep)
		case ui.KeyRight:
			v.SeekBy(seekStep)
		case ui.KeyHome:
			v.SeekFraction(0)
		case ui.KeyUp, ui.KeyDown, ui.KeyPageUp, ui.KeyPageDown:
			// The player's own, which a slider would take for steps along it.
			v.press(k.Key)
		case ui.KeyEnd:
		default:
			return false
		}
		return true
	})
	deep := ui.AnimateTo(func() float32 {
		if over.Get() || held {
			return 20
		}
		return 10
	}, vesselMotion())
	swell := ui.AnimateTo(func() float32 {
		if over.Get() || held {
			return 1.35
		}
		return 1
	}, vesselMotion())
	breath := &shape.Breath{}
	sl.Draw(func(p *ui.Painter, r ui.Rect) {
		f := float32(at.Peek())
		vesselFillBuffered(p, r, deep.Peek(), f, v.buffered.Peek(), design.PictureMark)
		size := 24 * swell.Peek()
		drop := ui.Rect{X: r.X + r.W*f - size/2, Y: r.Y + (r.H-size)/2, W: size, H: size}
		o := breath.Hold(p)
		if v.bars.shown.Peek() {
			o = breath.Settle(p)
		}
		shape.Fill(p, o, drop, design.OnPicture)
		if sl.FocusVisible() {
			shape.Fill(p, shape.Drop(), drop, design.PictureMark.Alpha(0.5))
		}
	})
	ui.Watch(func() [4]float32 {
		on := float32(0)
		if v.bars.shown.Get() {
			on = 1
		}
		return [4]float32{float32(at.Get()), deep.Get(), swell.Get(), on}
	}, func(_, _ [4]float32) { sl.Repaint() })
	ui.Effect(func() {
		v.buffered.Get()
		sl.Repaint()
	})
}

// scrubEvery is how often the picture is asked to follow a hand on the track.
const scrubEvery = 40 * time.Millisecond

func vesselFill(p *ui.Painter, r ui.Rect, deep, share float32, c s.Color) {
	vesselFillBuffered(p, r, deep, share, nil, c)
}

func vesselFillBuffered(p *ui.Painter, r ui.Rect, deep, share float32, buffered []bufferSpan, c s.Color) {
	line := ui.Rect{X: r.X, Y: r.Y + (r.H-deep)/2, W: r.W, H: deep}
	shape.Fill(p, shape.Pill(), line, design.OnPicture.Alpha(0.22))
	if len(buffered) == 0 && share <= 0 {
		return
	}
	var clip ui.Path
	shape.Pill()(&clip, line)
	p.ClipPath(&clip, func() {
		for _, sp := range buffered {
			if sp.end <= sp.start {
				continue
			}
			p.Fill(ui.Rect{X: line.X + line.W*sp.start, Y: line.Y, W: line.W * (sp.end - sp.start), H: line.H}, design.OnPicture.Alpha(0.42), 0)
		}
		if share > 0 {
			played := line
			played.W *= share
			p.Fill(played, c, 0)
		}
	})
}

func (v *view) level() {
	over := ui.NewSignal(false)
	at := ui.NewSignal(ui.Untrack(v.heard))
	ui.Watch(v.heard, func(f, _ float64) { at.Set(f) })
	ui.Watch(at.Get, func(f, _ float64) {
		if f != ui.Untrack(v.heard) {
			v.SetVolume(f)
		}
	})
	sl := ui.SliderBase(at, 0, 1).FocusRing(false).Label(func() string { return v.m().VolumeLabel() }).OnHover(over.Set).
		Style(s.Size(96, 40), s.MarginLeft(8), s.NoShrink(true), s.Cursor(s.CursorPointer))
	deep := ui.AnimateTo(func() float32 {
		if over.Get() || sl.FocusVisible() {
			return 18
		}
		return 10
	}, vesselMotion())
	sl.Draw(func(p *ui.Painter, r ui.Rect) { vesselFill(p, r, deep.Peek(), float32(at.Peek()), design.OnPicture) })
	ui.Watch(func() [2]float32 { return [2]float32{float32(at.Get()), deep.Get()} }, func(_, _ [2]float32) { sl.Repaint() })
}

// vessel is a setting as the level it fills its own box to, with no track or
// knob.
func vessel(name func() string, value *ui.Signal[float64], from, to float64, unit string) {
	over := ui.NewSignal(false)
	shown := func() string { return strconv.Itoa(int(value.Get())) + unit }
	sl := ui.SliderBase(value, from, to, ui.SliderOptions{Step: 1}).FocusRing(false).Label(name).OnHover(over.Set).
		Style(s.Height(40), s.PaddingX(16), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Direction(s.Horizontal), s.Cursor(s.CursorResizeEW), design.Body(14, 21, design.Regular))
	level := shape.NewTone(func() s.Color {
		if over.Get() || sl.FocusVisible() {
			return design.OnPicture.Alpha(0.25)
		}
		return onVeilStrong
	}, design.Fade(design.Quick))
	o := shape.Round(20, 17, 19, 18)
	sl.Draw(func(p *ui.Painter, r ui.Rect) {
		shape.Fill(p, o, r, onVeil)
		var clip ui.Path
		o(&clip, r)
		r.W *= float32((value.Peek() - from) / (to - from))
		p.ClipPath(&clip, func() { p.Fill(r, level.Now(), 0) })
	})
	level.On(sl)
	ui.Watch(value.Get, func(_, _ float64) { sl.Repaint() })
	sl.Children(func() {
		ui.Text(name).PassThrough(true)
		ui.Text(shown).PassThrough(true).Style(s.FontWeight(design.Semibold), design.Digits)
	})
}
