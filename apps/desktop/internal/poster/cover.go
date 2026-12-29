package poster

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/shape"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/titles"
	"luvia/apps/desktop/locales"
)

// Cover is a picture filling its parent with a card's corners: a tone until the
// picture arrives, then the picture, as bright as Light says.
type Cover struct {
	Images *media.Loader
	URL    string
	// Local is an optional local file path shown in place of URL when available.
	Local string
	// Light is how bright the picture shows, 1 or nil as it is.
	Light func() float32
	// Radius is the corners', a card's when zero.
	Radius float32
}

// View makes the cover.
func (v Cover) View() ui.Element {
	radius := v.Radius
	if radius == 0 {
		radius = design.CardRadius
	}
	useLocal := func() bool { return v.Local != "" && !v.Images.LocalFailed(v.Local) }
	art := ui.NewMemo(func() media.Art {
		if useLocal() {
			return v.Images.LocalArt(v.Local)
		}
		return v.Images.CoverArt(v.URL)
	})
	// What is drawn outlives the memo while the cover fades away.
	shown := art.Peek()
	// A picture there from the start stands; one arriving later fades in.
	seen := ui.AnimateTo(func() float32 {
		if art.Get().Sharp == nil {
			return 0
		}
		return 1
	}, design.Fade(design.Tone))
	light := func() float32 { return 1 }
	if v.Light != nil {
		lit := ui.AnimateTo(v.Light, design.Fade(design.Tone))
		light = lit.Get
	}
	c := ui.Current()
	ui.Effect(func() {
		if b := art.Get().Sharp; b != nil {
			local := useLocal()
			c.After(0, func() {
				if local {
					v.Images.ReleaseLocal(v.Local, b)
					return
				}
				v.Images.ReleaseCover(v.URL, b)
			})
		}
	})
	el := ui.Box().AccessHidden(true).PassThrough(true).Style(controls.Fill).Draw(func(p *ui.Painter, r ui.Rect) {
		shape.FillCard(p, r, radius, design.Panel)
	})
	return el.Children(func() {
		still := ui.Box().Style(controls.Fill, ui.LiveOpacity(seen))
		still.Draw(func(p *ui.Painter, r ui.Rect) {
			if shown.Sharp == nil {
				return
			}
			shape.Card(p, shown.Sharp, r, radius)
			k := ui.Untrack(light)
			shape.DimCard(p, r, radius, k)
			shape.ShineCard(p, r, radius, k)
		})
		if v.Light != nil {
			ui.Watch(light, func(_, _ float32) { still.Repaint() })
		}
		ui.Watch(art.Get, func(b, _ media.Art) {
			shown = b
			still.Repaint()
		})
		ui.Show(func() bool {
			if useLocal() {
				return false
			}
			return v.Images.Failed(v.URL) || v.URL == ""
		}, func() {
			ui.Box().Style(controls.Fill, s.Align(s.Center), s.Justify(s.Center), s.TextColor(design.Ink.Alpha(0.35))).
				Children(func() { controls.Icon("player-play-filled", 28) })
		})
	})
}

// Still is a title left halfway: an evenly toned picture with the play mark and
// a full progress bar on one row at its foot.
type Still struct {
	Images   *media.Loader
	Progress library.Progress
	// Frame is an optional local exit-frame image shown in place of PosterURL.
	Frame string
	// Caption is laid on the picture under the title; leave both out by leaving
	// it nil, where the page sets them underneath.
	Caption func() string
	Large   bool
	Play    func(source.Card)
	// Remove, when non-nil, adds a hover/focus button to drop this item.
	Remove func()
}

// View makes the still, filling its parent's box.
func (c Still) View() ui.Element {
	pr := c.Progress
	inset, foot, gap, icon, bar := float32(16), float32(16), float32(10), float32(18), float32(6)
	rmEdge, rmSize, rmIcon := float32(10), float32(32), float32(16)
	if c.Large {
		inset, foot, gap, icon, bar = 28, 28, 16, 28, 8
		rmEdge, rmSize, rmIcon = 20, 36, 18
	}
	rest, lit := float32(0.78), float32(0.9)
	if c.Caption != nil {
		rest, lit = 0.62, 0.75
	}
	watched := float32(0)
	if pr.Duration > 0 {
		watched = min(max(float32(pr.Position)/float32(pr.Duration), 0), 1)
	}
	over, pressFocused, rmFocused := ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(false)
	active := func() bool { return over.Get() || pressFocused.Get() || rmFocused.Get() }
	root := ui.Box().OnHover(over.Set).Style(s.Width(s.Fill), s.Height(s.Fill), s.TextColor(design.OnPicture))
	return root.Children(func() {
		Cover{Images: c.Images, URL: pr.PosterURL, Local: c.Frame, Light: func() float32 {
			if active() {
				return lit
			}
			return rest
		}}.View()
		press := ui.ButtonBase().Label(func() string {
			return locales.In(ui.Current().Locale()).PlayAction() + " " + pr.Title
		}).OnClick(func() { c.Play(pr.Card()) }).FocusRing(false).Style(controls.Fill)
		ui.Watch(press.FocusVisible, func(on, _ bool) { pressFocused.Set(on) })
		shape.Paint(press, shape.Round(design.CardRadius), shape.NewTone(func() s.Color {
			if pressFocused.Get() {
				return design.FocusVeil
			}
			return design.Clear
		}, design.Fade(design.Instant)))
		ui.Row().PassThrough(true).Style(s.Position(s.Absolute), s.Left(inset), s.Right(inset), s.Bottom(foot), s.Gap(gap), s.Align(s.Center)).Children(func() {
			controls.Icon("player-play-filled", icon)
			ui.Box().Style(s.Grow(1), s.Height(s.Length(bar))).Draw(func(p *ui.Painter, r ui.Rect) {
				shape.Fill(p, shape.Pill(), r, design.OnPicture.Alpha(0.35))
				if watched > 0 {
					var clip ui.Path
					shape.Pill()(&clip, r)
					p.ClipPath(&clip, func() {
						shape.Fill(p, shape.Pill(), ui.Rect{X: r.X, Y: r.Y, W: r.W * watched, H: r.H}, design.PictureMark)
					})
				}
			})
		})
		if c.Caption != nil {
			pad, title, caption := float32(16), design.Title(22, 30.25, design.Bold), design.Body(13, 19.5, design.Medium)
			if c.Large {
				pad, title, caption = 28, design.Title(44, 55, design.Bold), design.Body(16, 24, design.Medium)
			}
			rightPad := pad
			if c.Remove != nil {
				rightPad = rmEdge + rmSize + 8
			}
			ui.Column().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0),
				s.PaddingTop(pad), s.PaddingLeft(pad), s.PaddingBottom(pad), s.PaddingRight(rightPad), s.Align(s.Start),
				ui.TextShadow(0, 1, 6, design.PictureText)).Children(func() {
				ui.Text(pr.Title).Style(title, s.SingleLine(true), s.MaxWidth(s.Fill))
				line := ui.Text(c.Caption).Style(caption, s.SingleLine(true), s.MaxWidth(s.Fill))
				if c.Large {
					line.Style(s.MarginTop(4))
				}
			})
		}
		if c.Remove == nil {
			return
		}
		rmLabel := func() string { return locales.In(ui.Current().Locale()).RemoveContinue() + " " + pr.Title }
		rmTip := func() string { return locales.In(ui.Current().Locale()).RemoveContinue() }
		rm := ui.ButtonBase().Label(rmLabel).Tooltip(rmTip).OnClick(c.Remove).
			Style(s.Position(s.Absolute), s.Top(rmEdge), s.Right(rmEdge), s.Size(rmSize),
				s.Align(s.Center), s.Justify(s.Center), s.TextColor(design.OnPicture),
				appear(active), s.Pressed(s.Scale(0.85)), ui.Animate(&ui.Transition{Animation: design.Water, Pose: true}))
		ui.Watch(rm.FocusVisible, func(on, _ bool) { rmFocused.Set(on) })
		controls.Surface(rm, shape.Drop(),
			func() s.Color { return design.PictureGlass },
			func() s.Color { return design.PictureInk },
			design.Fade(design.Tone))
		rm.Children(func() { controls.Icon("x", rmIcon) })
	})
}

// Left writes where the viewer stopped: the episode, and what is left of it.
func Left(m locales.Messages, p library.Progress) string {
	left := titles.TimeLeft(m, p.Remaining())
	if p.Episode.Number <= 0 {
		return left
	}
	return m.EpisodeNumber(strconv.Itoa(p.Episode.Number)) + m.ListSeparator() + left
}
