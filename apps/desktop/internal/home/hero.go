package home

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/page"
	"luvia/apps/desktop/internal/poster"
	"luvia/apps/desktop/internal/shape"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/titles"
)

const (
	// bleed is how far the still reaches past the window, to have room to
	// drift with the pointer by up to driftX and driftY.
	bleed          = 16
	driftX, driftY = 22, 14
	// The still fades into the ground between these shares of its height.
	fadeFrom, fadeTo = 0.52, 0.97
	stillLight       = 0.82
	stillScale       = 1.02
	stillFrom        = 1.12
	// letterRise is how far below its place each letter of the title starts,
	// and letterStep how long after the one before.
	letterRise = 46
	letterStep = 45 * time.Millisecond
	// The clear poster beside the title matches the detail page's head.
	coverWidth     = 244
	coverGap       = 44
	compactCover   = 180
	narrowCoverGap = 24
)

// still is the widest picture a card has.
func still(card source.Card) string {
	if card.BackdropURL != "" {
		return card.BackdropURL
	}
	return card.PosterURL
}

// card is the title the still shows.
func (v *view) card() (source.Card, bool) {
	all, i := v.featured.Get(), v.slide.Get()
	if i >= len(all) {
		return source.Card{}, false
	}
	return all[i], true
}

var slideFade = s.Of(
	s.Scale(stillScale), s.Enter(s.Opacity(0), s.Scale(stillFrom)), s.Exit(s.Opacity(0)),
	ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: design.SlideFade, Ease: design.EaseWater}, Opacity: true, Pose: true}))

// still owns the window's first screen. One fade at its foot goes straight into
// the page's color.
func (v *view) still() {
	x, y := ui.NewAnimated(0, design.Drift), ui.NewAnimated(0, design.Drift)
	var box ui.Element
	box = ui.Box().AccessHidden(true).Style(controls.Fill, s.Overflow(s.Clip)).OnHover(v.held.Set).OnPointerMove(func(px, py float32) {
		b := box.LayoutBounds()
		x.Set(-(px/max(b.W, 1) - 0.5) * driftX)
		y.Set(-(py/max(b.H, 1) - 0.5) * driftY)
	})
	ui.OnCleanup(func() { v.held.Set(false) })
	box.Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Insets(-bleed), ui.LivePose(ui.AnimatedPose{X: x, Y: y})).Children(func() {
			ui.DynamicOn(func() string {
				card, _ := v.card()
				return still(card)
			}, func(url string) {
				art := ui.NewMemo(func() media.Art { return v.deps.Images.BackdropArt(url) })
				c := ui.Current()
				ui.Effect(func() {
					if b := art.Get().Sharp; b != nil {
						c.After(0, func() { v.deps.Images.ReleaseBackdrop(url, b) })
					}
				})
				// What is drawn outlives the memo while the slide fades away.
				shown := art.Peek()
				seen := ui.AnimateTo(func() float32 {
					if art.Get().Sharp == nil {
						return 0
					}
					return 1
				}, design.Fade(design.SlideFade))
				ui.Box().Style(controls.Fill, slideFade).Children(func() {
					pic := ui.Box().Style(controls.Fill, ui.LiveOpacity(seen))
					pic.Draw(func(p *ui.Painter, r ui.Rect) {
						if b := shape.Pick(shown.Sharp, shown.Blurred, r); b != nil {
							p.ImageRegion(b, shape.Cover(b, r, 0.5, 0.5), r)
							page.Quiet(p, v.deps.Room(), r, stillLight)
						}
					})
					ui.Watch(art.Get, func(b, _ media.Art) {
						shown = b
						pic.Repaint()
					})
					v.deps.Room().Follow(pic)
				})
			})
		})
		foot := ui.Box().Style(controls.Fill).PassThrough(true)
		foot.Draw(func(p *ui.Painter, r ui.Rect) {
			ground := v.deps.Room().Ground(p)
			p.FillGradient(r, ui.LinearGradient{Angle: 180, From: ground.Alpha(0), To: ground, Start: fadeFrom, End: fadeTo}, 0)
		})
		v.deps.Room().Follow(foot)
	})
	// The next slide's picture is made ready while this one shows.
	ui.Effect(func() {
		all, i := v.featured.Get(), v.slide.Get()
		if len(all) > 1 {
			v.deps.Images.Backdrop(still(all[(i+1)%len(all)]))
		}
	})
	v.turning()
}

// turning moves the slides on their own while the pointer is off the still and
// the window is the one in use: each turn draws the whole window for a second,
// and has a picture decoded.
func (v *view) turning() {
	if v.deps.Interval <= 0 {
		return
	}
	type turn struct {
		held, away   bool
		slide, count int
	}
	hidden, active := v.c.WindowHidden(), v.c.WindowActive()
	var cancel func()
	stop := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	}
	ui.Watch(func() turn {
		return turn{v.held.Get(), hidden.Get() || !active.Get(), v.slide.Get(), len(v.featured.Get())}
	}, func(t, _ turn) {
		stop()
		if !t.held && !t.away && t.count > 1 {
			cancel = v.c.After(v.deps.Interval, v.turn)
		}
	})
	ui.OnCleanup(stop)
}

func (v *view) caption() {
	ui.Row().Style(s.Justify(s.SpaceBetween), s.Align(s.End), s.MarginBottom(40), s.PaddingTop(design.PageTop)).PassThrough(true).Children(func() {
		ui.Row().Style(s.MinWidth(0), s.Shrink(1), s.Dynamic(func() s.Attr {
			if v.narrow() {
				return s.Of(s.Direction(s.Vertical), s.Align(s.Start), s.Gap(narrowCoverGap))
			}
			return s.Of(s.Align(s.End), s.Gap(coverGap))
		})).Children(func() {
			v.cover()
			copy := ui.Column().Style(s.Align(s.Start), s.MinWidth(0), s.Shrink(1))
			copy.Children(func() {
				ui.DynamicOn(func() source.Ref {
					card, _ := v.card()
					return card.Ref
				}, func(source.Ref) {
					card, ok := v.showing()
					if ok {
						v.words(card)
					}
				})
				v.actions()
			})
		})
		v.dots()
	})
}

// blurred reports whether the featured still is drawn blurred because its
// picture is too small for the window.
func (v *view) blurred() bool {
	card, ok := v.card()
	if !ok {
		return false
	}
	art := v.deps.Images.BackdropArt(still(card))
	if art.Blurred == nil {
		return false
	}
	size := v.size.Get()
	box := ui.Rect{W: size.Width + 2*bleed, H: max(size.Height, 560) + 2*bleed}
	return shape.LowRes(art.Sharp, box)
}

// coverSize is the width of the clear poster beside the title, matching detail.
func (v *view) coverSize() float32 {
	if v.size.Get().Width < design.Compact {
		return compactCover
	}
	return coverWidth
}

// coverURL is the clear poster beside the words when the still behind them is
// blurred for being too low-resolution.
func (v *view) coverURL() string {
	if !v.blurred() {
		return ""
	}
	card, _ := v.card()
	return card.PosterURL
}

// cover is the small clear poster beside the words when the still behind them
// is blurred for being too low-resolution.
func (v *view) cover() {
	ui.DynamicOn(v.coverURL, func(url string) {
		if url == "" {
			return
		}
		ui.Box().Style(s.Width(func() float32 { return v.coverSize() }), s.AspectRatio(3.0/4.0), s.NoShrink(true)).Children(func() {
			poster.Cover{Images: v.deps.Images, URL: url}.View()
		})
	})
}

// words are the title, letter after letter, and what the source says of it.
func (v *view) words(card source.Card) {
	v.letters(card.Title)
	ui.Row().Style(design.Body(16, 24, design.Medium), s.TextColor(design.Ink), s.MarginTop(16), s.Gap(20), s.Wrap(true)).Children(func() {
		if line := func() string { return titles.Hero(v.m(), card) }; ui.Untrack(line) != "" {
			ui.Text(line)
		}
		ui.Text(func() string { return titles.Quality(v.m(), card) }).Style(s.FontWeight(design.Semibold))
	})
	if card.Overview != "" {
		ui.Text(card.Overview).Style(design.Body(16, 26, design.Regular), s.TextColor(design.Ink.Alpha(0.85)),
			s.MarginTop(10), s.MaxWidth(640), s.MaxLines(2))
	}
}

// letters is the title, its size giving way to the window before its words do.
func (v *view) letters(title string) {
	const full = 116
	width := design.ContentWidth()
	natural := v.c.ShapeText(title, s.Of(design.Title(full, full*1.1, design.Bold), design.Tight(full), s.NoWrap(true)), 0).Width
	size := ui.NewMemo(func() float32 {
		room := width()
		if v.narrow() {
			return min(full, max(full*room/max(natural, 1), 40))
		}
		// The dots across keep their room, and so does the cover beside them.
		room -= 260
		if v.coverURL() != "" {
			room -= v.coverSize() + coverGap
		}
		return min(full, max(full*room/max(natural, 1), 40))
	})
	live := v.deps.Room().Live()
	ui.Row().Role(ui.RoleHeading).Level(1).Label(title).Style(s.TextColor(design.Ink), s.NoWrap(true), s.Dynamic(func() s.Attr {
		px := size.Get()
		return s.Of(design.Title(px, px*1.1, design.Bold), design.Tight(px))
	})).Children(func() {
		i := 0
		for _, letter := range title {
			a := design.WaterAfter(time.Duration(i) * letterStep)
			i++
			el := ui.Text(string(letter)).AccessHidden(true).PreserveSpaces()
			if !live {
				continue
			}
			rise, seen := ui.NewAnimated(letterRise, a), ui.NewAnimated(0, fading(a))
			el.Style(ui.LivePose(ui.AnimatedPose{Y: rise}), ui.LiveOpacity(seen))
			rise.Set(0)
			seen.Set(1)
		}
	})
}

// fading is a for an opacity, which still changes under less motion.
func fading(a ui.Animation) ui.Animation {
	a.NonMotion = true
	return a
}

func (v *view) actions() {
	on := func() bool {
		card, _ := v.card()
		return v.deps.Shelf.Following(card.Ref)
	}
	act := func(fn func(source.Card)) func() {
		return func() {
			if card, ok := v.showing(); ok {
				fn(card)
			}
		}
	}
	ui.Row().Style(s.MarginTop(28), s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
		controls.Play(func() string { return v.m().PlayAction() }, act(v.deps.Play))
		controls.PaneButton{Icon: func() string { return "info-circle" }, Label: func() string { return v.m().Details() },
			Click: act(v.deps.Detail)}.View()
		notice := ui.NewSignal("")
		var cancel func()
		page.FollowButton(v.m, on, true, func() {
			card, ok := v.showing()
			if !ok {
				return
			}
			word := v.m().UnfollowedFlash()
			if v.deps.Shelf.Toggle(card.Ref, card.Title, card.PosterURL) {
				word = v.m().FollowedFlash()
			}
			if cancel != nil {
				cancel()
			}
			notice.Set(word)
			cancel = v.c.After(noticeTime, func() { notice.Set("") })
		})
		ui.Show(func() bool { return notice.Get() != "" }, func() {
			ui.Text(notice).Role(ui.RoleStatus).Style(design.Body(14, 21, design.Medium), s.TextColor(design.Ink.Alpha(0.85)), s.MarginLeft(4),
				s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: design.Fade(design.Tone), Opacity: true}))
		})
	})
}

// dots tell the slides apart; the one showing fills as its time passes.
func (v *view) dots() {
	ui.Show(func() bool { return len(v.featured.Get()) > 1 && !v.narrow() }, func() {
		ui.Row().Role(ui.RoleTabList).Style(s.Height(60), s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.For(v.featured, func(c source.Card) source.Ref { return c.Ref }, func(card source.Card) {
				at := func() int {
					for i, c := range v.featured.Get() {
						if c.Ref == card.Ref {
							return i
						}
					}
					return -1
				}
				here := ui.NewMemo(func() bool { return v.slide.Get() == at() })
				b := ui.ButtonBase().Role(ui.RoleTab).Checked(here).Label(card.Title).Tooltip(card.Title).
					OnClick(func() { v.slide.Set(ui.Untrack(at)) }).Style(s.Height(32), s.PaddingX(4), s.Align(s.Center), s.Justify(s.Center))
				controls.Focused(b, shape.Pill()).
					Children(func() { v.dot(here) })
			})
		})
	})
}

func (v *view) dot(here *ui.Memo[bool]) {
	width := ui.AnimateTo(func() float32 {
		if here.Get() {
			return 44
		}
		return 12
	}, design.Water)
	el := ui.Box().Style(s.Height(12), s.Width(func() float32 { return width.Get() }))
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		o := shape.Round(7, 5, 7, 6)
		if !here.Peek() {
			shape.Fill(p, o, r, design.Ink.Alpha(0.35))
			return
		}
		// Keep the active indicator settled instead of redrawing the hero at
		// 30fps continuously, so MyGo's idle GPU trim can fire between slides.
		shape.Fill(p, o, r, design.Ink)
	})
	ui.Watch(here.Get, func(_, _ bool) { el.Repaint() })
}

// showing is card for a handler, which follows nothing.
func (v *view) showing() (card source.Card, ok bool) {
	ui.Untrack(func() bool { card, ok = v.card(); return ok })
	return card, ok
}
