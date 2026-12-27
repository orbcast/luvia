// Package page is the frame every navigation page shares: a column scrolling
// under the navigation that dyes the window's ground, and the quiet states a
// page shows while its source is silent.
package page

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/room"
	"luvia/apps/desktop/internal/shape"
	"luvia/apps/desktop/locales"
)

// Arrive brings the screen content makes in over the ground of the one before,
// as opacity would. The ground is one flat color, so it is laid over the screen
// and lifted off instead: fading the screen itself would draw a window's worth
// of pixels aside, and hold on to them long after.
func Arrive(r *room.Room, d time.Duration, content func()) ui.Element {
	return ui.Box().Style(controls.Fill).Children(func() {
		content()
		if !r.Live() {
			return
		}
		seen := ui.NewAnimated(0, ui.Animation{Duration: d, Ease: design.EaseOut, NonMotion: true})
		seen.Set(1)
		veil := ui.Box().AccessHidden(true).PassThrough(true).Style(controls.Fill)
		veil.Draw(func(p *ui.Painter, box ui.Rect) { Veil(p, r, box, seen.Peek()) })
		ui.Watch(seen.Get, func(_, _ float32) { veil.Repaint() })
		r.Follow(veil)
	})
}

// Veil hides what was drawn in box behind the ground, all of it at 0 and nothing
// at 1.
func Veil(p *ui.Painter, r *room.Room, box ui.Rect, seen float32) {
	if seen < 1 {
		p.Fill(box, r.Ground(p).Alpha(1-max(seen, 0)), 0)
	}
}

// inWash is how much of a still shows in the light theme. Even black then
// leaves a ground the dark words read on.
const inWash = 0.4

// Quiet makes a still something words can lie on: light times as bright in the
// dark theme, washed out toward the ground in the light one.
func Quiet(p *ui.Painter, r *room.Room, box ui.Rect, light float32) {
	if p.Theme().Dark {
		if light < 1 {
			p.Fill(box, s.RGBA(0, 0, 0, 1-light), 0)
		}
		return
	}
	p.Fill(box, r.Ground(p).Alpha(1-inWash), 0)
}

// Screen is one navigation page: it scrolls, dyes the room by the picture focus
// gives, or leaves it plain for nil, and tells the navigation how far it has
// scrolled.
func Screen(r *room.Room, scroll *ui.ScrollState, focus func() string, content func()) ui.Element {
	if focus == nil {
		Begin(func() { r.Focus("") })
	} else {
		ui.Watch(focus, func(url, _ string) { r.Focus(url) })
	}
	r.Under(scroll)
	return Arrive(r, design.ScreenIn, func() {
		ui.ScrollView().TrackScroll(scroll).Scrollbars(false).Style(controls.Fill).Children(content)
	})
}

// Begin runs fn as the view being made first shows, where it may change signals
// the view reads.
func Begin(fn func()) {
	ui.Watch(ui.NewSignal(true).Get, func(_, _ bool) { fn() })
}

// Column is a page's content between its gutters.
func Column(content func()) ui.Element {
	size := ui.Current().Size()
	return ui.Column().Style(s.PaddingTop(design.PageTop), s.PaddingBottom(design.PageFoot),
		s.PaddingX(func() float32 { return design.PageGutter(size.Get().Width) }), s.NoShrink(true)).Children(content)
}

// Title is a page's name in the largest type a page of the kind carries.
func Title(text func() string) ui.Element {
	size := ui.Current().Size()
	return ui.Text(text).Role(ui.RoleHeading).Level(1).Style(s.TextColor(design.Ink), s.NoShrink(true), s.Dynamic(func() s.Attr {
		px := float32(88)
		if w := size.Get().Width; w < design.Narrow {
			px = 48
		} else if w < design.Compact {
			px = 64
		}
		return s.Of(design.Title(px, px, design.Bold), design.Tight(px))
	}))
}

// Heading names a section within a page.
func Heading(text func() string) ui.Element {
	return ui.Text(text).Role(ui.RoleHeading).Level(2).Style(design.Body(20, 30, design.Semibold), s.TextColor(design.Ink))
}

// Banner names a section that opens a new part of a page.
func Banner(text func() string) ui.Element {
	return ui.Text(text).Role(ui.RoleHeading).Level(2).Style(design.Title(44, 66, design.Bold), s.TextColor(design.Ink))
}

// Aside is the quiet figure across from a title.
func Aside(text func() string) ui.Element {
	return ui.Text(text).Style(design.Body(16, 24, design.Regular), design.Digits, s.TextColor(design.Ink.Alpha(0.7)))
}

// Line is a sentence a page shows in place of its content.
func Line(text func() string) ui.Element {
	return ui.Text(text).Style(design.Body(17, 25.5, design.Regular), s.TextColor(design.Ink.Alpha(0.75)))
}

// Hint is the smaller line under one.
func Hint(text func() string) ui.Element {
	return ui.Text(text).Style(design.Body(14, 21, design.Regular), s.TextColor(design.Ink.Alpha(0.65)), s.MaxLines(3), s.MaxWidth(720))
}

// Waiting is a drop breathing beside what is awaited.
func Waiting(text func() string) ui.Element {
	return ui.Row().Role(ui.RoleStatus).Style(s.Gap(12), s.Align(s.Center)).Children(func() {
		shape.Busy(ui.Box().Style(s.Size(14), s.NoShrink(true)), design.Accent)
		Line(text)
	})
}

// Failure says what went wrong and offers to try again.
func Failure(m func() locales.Messages, title func() string, reason func() string, retry func()) ui.Element {
	return ui.Column().Role(ui.RoleAlert).Style(s.Align(s.Start)).Children(func() {
		ui.Text(title).Style(design.Title(28, 42, design.Bold), s.TextColor(design.Ink))
		Hint(reason).Style(s.MarginTop(8))
		again := func() string { return m().Retry() }
		controls.Solid(again, shape.Round(27, 22, 26, 24), retry).
			Style(s.Height(52), s.PaddingX(28), s.MarginTop(28), design.Body(16, 24, design.Semibold)).
			Children(func() { ui.Text(again) })
	})
}

// More is the foot of a wall that has further pages: the button, the wait, or
// why the page did not come.
func More(m func() locales.Messages, loading func() bool, failed func() error, more func()) ui.Element {
	return ui.Row().Style(s.MarginTop(56), s.Justify(s.Center), s.Align(s.Center), s.Gap(16), s.MinHeight(48)).Children(func() {
		ui.Show(loading, func() { Waiting(func() string { return m().LoadingMore() }) }, func() {
			ui.Show(func() bool { return failed() != nil }, func() {
				Hint(func() string {
					if err := failed(); err != nil {
						return err.Error()
					}
					return ""
				})
			})
			label := func() string {
				if failed() != nil {
					return m().Retry()
				}
				return m().LoadMore()
			}
			b := ui.ButtonBase().Label(label).OnClick(more).Style(s.Height(48), s.PaddingX(28), s.Align(s.Center),
				design.Body(15, 22.5, design.Semibold), s.TextColor(design.Ink),
				s.Pressed(s.Scale(0.95)), ui.Animate(&ui.Transition{Animation: design.Water, Pose: true}))
			controls.Surface(b, shape.Round(25, 21, 24, 22), controls.Always(design.Veil), controls.Always(design.VeilStrong), design.Fade(design.Quick)).
				Children(func() { ui.Text(label) })
		})
	})
}

// Messages follows the window's language.
func Messages() func() locales.Messages {
	c := ui.Current()
	return func() locales.Messages { return locales.In(c.Locale()) }
}

// Cross is how one body of a page gives way to the next: the old one lifts away
// by Out, then the new one settles in from In under its place.
type Cross struct {
	In, Out float32
	For     time.Duration
}

// Results is how a page's results change.
var Results = Cross{In: 14, Out: 10, For: design.Tone}

// Swap remakes body as key changes, along Results.
func Swap[K comparable](key func() K, body func(K)) ui.Element { return SwapBy(Results, key, body) }

// SwapBy remakes body as key changes, one leaving before the next comes.
func SwapBy[K comparable](by Cross, key func() K, body func(K)) ui.Element {
	motion := s.Of(s.Enter(s.Opacity(0), s.Y(by.In)), s.Exit(s.Opacity(0), s.Y(-by.Out)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: by.For, Ease: design.EaseOut}, Opacity: true, Pose: true, AfterExits: true}))
	return ui.Box().Style(s.Width(s.Fill)).Children(func() {
		ui.DynamicOn(key, func(k K) {
			ui.Column().Style(s.Width(s.Fill), motion).Children(func() { body(k) })
		})
	})
}
