package detail

import (
	"cmp"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/ghost"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/page"
	"luvia/apps/desktop/internal/poster"
	"luvia/apps/desktop/internal/shape"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/titles"
	"luvia/apps/desktop/locales"
)

const (
	pageTop, pageFoot = 128, 80
	// The still behind the head fades into the ground between these shares of
	// its height. It scrolls with the page, so it never slides behind the
	// episodes.
	stillHeight      = 900
	fadeFrom, fadeTo = 0.26, 0.66
	stillLight       = 0.68
	coverWidth       = 244
	headGap          = 44
	wordsWidth       = 800
	titleSize        = 96
	titleLeast       = 52
	// titleRise puts the title's baseline where the design has it: MyGo rounds
	// that of a line this tall a pixel further down.
	titleRise = -1
	// arriveRise is how far below its place an answer comes in.
	arriveRise = 14
)

type view struct {
	*Page
	m    func() locales.Messages
	size ui.Reader[ui.Size]
	// width is what the page's gutters leave.
	width func() float32
}

func (v *view) narrow() bool { return v.size.Get().Width < design.Narrow }

type state int

const (
	filled state = iota
	waiting
	failed
)

// View shows the page.
func (p *Page) View() {
	v := &view{p, page.Messages(), ui.Current().Size(), design.ContentWidth()}
	r := p.deps.Room()
	ui.Watch(func() string { return p.detail.Get().PosterURL }, func(url, _ string) {
		if url != "" {
			r.Focus(url)
		}
	})
	r.Under(p.scroll)
	page.Arrive(r, design.DetailIn, func() {
		ui.ScrollView().TrackScroll(p.scroll).Scrollbars(false).Style(controls.Fill).Children(func() {
			ui.Box().Style(s.Width(s.Fill), s.NoShrink(true)).Children(func() {
				v.sheet()
				corner := ui.Box().Style(s.Position(s.Absolute), s.Top(56), s.Left(func() float32 { return design.PageGutter(v.size.Get().Width) }))
				corner.Children(func() { controls.Back(func() string { return v.m().Back() }, p.deps.Back, design.Glass, design.Ink) })
			})
		})
	})
}

func (v *view) sheet() {
	ui.Column().Style(s.PaddingTop(pageTop), s.PaddingBottom(pageFoot), s.NoShrink(true),
		s.PaddingX(func() float32 { return design.PageGutter(v.size.Get().Width) })).Children(func() {
		ui.DynamicOn(func() state {
			switch {
			case v.err.Get() != nil:
				return failed
			case v.loading.Get():
				return waiting
			default:
				return filled
			}
		}, func(st state) {
			switch st {
			case waiting:
				v.owed(ui.Untrack(v.detail.Get))
			case failed:
				if d := ui.Untrack(v.detail.Get); d.Title != "" {
					v.still(d.BackdropURL)
					v.head(d, false)
				}
				page.Failure(v.m, func() string { return v.m().DetailError() }, func() string {
					if err := v.err.Get(); err != nil {
						return err.Error()
					}
					return ""
				}, v.Retry).Style(s.PaddingY(48))
			default:
				d := ui.Untrack(v.detail.Get)
				v.still(cmp.Or(d.BackdropURL, d.PosterURL))
				v.head(d, true)
				ui.Column().Style(s.NoShrink(true), s.Enter(s.Opacity(0), s.Y(arriveRise)),
					ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: design.DetailIn, Ease: design.EaseOut}, Opacity: true, Pose: true})).Children(func() {
					v.watch()
					v.about(d)
				})
			}
		})
	})
}

// still is the picture behind the head. Before the source has answered only a
// backdrop shows, as the poster would give way to one.
func (v *view) still(url string) {
	if url == "" {
		return
	}
	r := v.deps.Room()
	art := ui.NewMemo(func() media.Art { return v.deps.Images.BackdropArt(url) })
	c := ui.Current()
	ui.Effect(func() {
		if b := art.Get().Sharp; b != nil {
			c.After(0, func() { v.deps.Images.ReleaseBackdrop(url, b) })
		}
	})
	seen := ui.AnimateTo(func() float32 {
		if art.Get().Sharp == nil {
			return 0
		}
		return 1
	}, design.Fade(design.DetailIn))
	box := ui.Box().AccessHidden(true).PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0),
		s.Height(stillHeight))
	box.Draw(func(p *ui.Painter, b ui.Rect) {
		cur := art.Peek()
		pic := shape.Pick(cur.Sharp, cur.Blurred, b)
		if pic == nil {
			return
		}
		p.ImageRegion(pic, shape.Cover(pic, b, 0.5, 0.5), b)
		page.Quiet(p, r, b, stillLight)
		ground := r.Ground(p)
		p.FillGradient(b, ui.LinearGradient{Angle: 180, From: ground.Alpha(0), To: ground, Start: fadeFrom, End: fadeTo}, 0)
		page.Veil(p, r, b, seen.Peek())
	})
	ui.Watch(seen.Get, func(_, _ float32) { box.Repaint() })
	ui.Watch(art.Get, func(_, _ media.Art) { box.Repaint() })
	r.Follow(box)
}

// head is what the title is. Until it is ready nothing plays yet.
func (v *view) head(d source.Detail, ready bool) {
	ui.Box().Style(s.Gap(headGap), s.NoShrink(true), s.Dynamic(func() s.Attr {
		if v.narrow() {
			return s.Of(s.Direction(s.Vertical), s.Gap(24))
		}
		return s.Of(s.Direction(s.Horizontal), s.Align(s.End))
	})).Children(func() {
		over := ui.NewSignal(false)
		width := func() float32 {
			if v.size.Get().Width < design.Compact {
				return 180
			}
			return coverWidth
		}
		play := func() string { return v.m().PlayNow() }
		b := ui.ButtonBase().Label(play).Tooltip(play).OnClick(v.PlaySelected).FocusRing(false).OnHover(over.Set).
			Style(s.NoShrink(true), s.Width(width), s.Height(func() float32 { return width() * 4 / 3 }))
		b.Children(func() {
			poster.Cover{Images: v.deps.Images, URL: d.PosterURL, Light: func() float32 {
				if ready && over.Get() || b.FocusVisible() {
					return 1.1
				}
				return 1
			}}.View()
		})
		ui.Column().Style(s.MinWidth(0), s.MaxWidth(wordsWidth), s.Shrink(1), s.Align(s.Start)).Children(func() { v.words(d, width, ready) })
	})
}

func (v *view) words(d source.Detail, cover func() float32, ready bool) {
	c := ui.Current()
	natural := c.ShapeText(d.Title, s.Of(design.Title(titleSize, titleSize*1.1, design.Bold), design.Tight(titleSize), s.NoWrap(true)), 0).Width
	size := ui.NewMemo(func() float32 {
		room := v.width()
		if !v.narrow() {
			room -= cover() + headGap
		}
		return min(titleSize, max(titleSize*min(room, wordsWidth)/max(natural, 1), titleLeast))
	})
	ui.Text(d.Title).Role(ui.RoleHeading).Level(1).Style(s.TextColor(design.Ink), s.MaxLines(2), s.Dynamic(func() s.Attr {
		px := size.Get()
		return s.Of(design.Title(px, px*1.1, design.Bold), design.Tight(px))
	}), s.Translate(0, titleRise))
	owed := func(lines ...float32) {
		if !ready && ui.Untrack(v.loading.Get) {
			t := &ghost.Tide{}
			ui.Column().Style(s.MarginTop(12), s.Width(s.Fill), s.Gap(2)).Children(func() {
				for _, width := range lines {
					t.Words(width, 26)
				}
			})
		}
	}
	line := func() string { return facts(v.m(), d) }
	if ui.Untrack(line) == "" {
		owed(320)
	} else {
		ui.Text(line).Style(design.Body(16, 24, design.Medium), s.TextColor(design.Ink), s.MarginTop(12))
	}
	if d.Overview == "" {
		owed(640, 480)
	} else {
		ui.Text(d.Overview).Style(design.Body(16, 26, design.Regular), s.TextColor(design.Ink.Alpha(0.85)), s.MarginTop(12),
			s.Dynamic(func() s.Attr {
				if v.expanded.Get() {
					return s.MaxLines(0)
				}
				return s.MaxLines(2)
			}))
		more := func() string {
			if v.expanded.Get() {
				return v.m().CollapseAll()
			}
			return v.m().ExpandAll()
		}
		b := ui.ButtonBase().Label(more).OnClick(func() { v.expanded.Set(!v.expanded.Peek()) }).Style(s.MarginTop(6),
			design.Body(14, 21, design.Semibold), s.TextColor(design.Accent), s.Hover(s.Opacity(0.8)),
			ui.Animate(&ui.Transition{Animation: design.Fade(design.Quick), Opacity: true}))
		controls.Focused(b, shape.Round(8)).Children(func() { ui.Text(more) })
	}
	ui.Row().Style(s.MarginTop(21), s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
		play := controls.Play(func() string { return v.m().PlayNow() }, v.PlaySelected)
		if !ready {
			play.Disabled(true).Style(s.Opacity(0.45))
		}
		page.FollowButton(v.m, func() bool { return v.deps.Shelf.Following(v.ref) }, false,
			func() { v.deps.Shelf.Toggle(v.ref, d.Title, d.PosterURL) })
	})
}

// facts are what the source says of a title, in one line.
func facts(m locales.Messages, d source.Detail) string {
	var out []string
	add := func(text string) {
		if text != "" {
			out = append(out, text)
		}
	}
	if d.Year > 0 {
		add(strconv.Itoa(d.Year))
	}
	add(titles.KindName(m, d.Kind))
	add(d.Area)
	if d.Remarks != "" {
		add(d.Remarks)
	} else if d.EpisodeCount > 0 {
		add(m.EpisodeCount(d.EpisodeCount))
	}
	for _, tag := range d.Tags {
		add(tag)
	}
	return strings.Join(out, m.ListSeparator())
}

// about is the page's foot: the synopsis and the people on the left, who made
// it on the right.
func (v *view) about(d source.Detail) {
	stacked := ui.NewMemo(func() bool { return v.size.Get().Width < design.Compact })
	ui.Box().Style(s.MarginTop(64), s.NoShrink(true), s.Dynamic(func() s.Attr {
		if stacked.Get() {
			return s.Of(s.Direction(s.Vertical), s.Gap(48))
		}
		return s.Of(s.Direction(s.Horizontal), s.Gap(96))
	})).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Start)).Children(func() {
			controls.WordSwitch[tab]{Value: v.tab.Get, Choose: v.tab.Set, Size: controls.Middle}.View(func() []controls.Word[tab] {
				m := v.m()
				return []controls.Word[tab]{{Value: overview, Name: m.TabOverview()}, {Value: cast, Name: m.TabCast()}, {Value: crew, Name: m.TabCrew()}}
			}).Style(s.MarginLeft(-4))
			page.SwapBy(page.Cross{In: 12, Out: 8, For: design.TabSwap}, v.tab.Get, func(t tab) {
				switch t {
				case cast:
					v.people(func() string { return v.m().TabCast() }, members(d.Cast, d.Actors))
				case crew:
					v.people(func() string { return v.m().TabCrew() }, members(d.Crew, d.Directors))
				default:
					v.synopsis(d)
				}
			}).Style(s.MarginTop(32), s.MinHeight(176))
		})
		side := ui.Column().Style(s.NoShrink(true), design.Body(15, 24.375, design.Regular), s.TextColor(design.Ink), s.Dynamic(func() s.Attr {
			if stacked.Get() {
				return s.Width(s.Fill)
			}
			return s.Of(s.Width(420), s.AlignSelf(s.End))
		}))
		side.Children(func() {
			field := func(name func() string, people []string) {
				if len(people) == 0 {
					return
				}
				ui.Text(name).Style(s.TextColor(design.Ink.Alpha(0.6)))
				ui.Text(func() string { return strings.Join(people, v.m().ListSeparator()) }).Style(s.MarginBottom(20))
			}
			field(func() string { return v.m().FieldDirectors() }, d.Directors)
			field(func() string { return v.m().FieldActors() }, d.Actors)
			if len(d.Tags) == 0 {
				return
			}
			ui.Row().Role(ui.RoleList).Label(func() string { return v.m().FieldTags() }).Style(s.Wrap(true), s.Gap(8), s.MarginLeft(-4)).Children(func() {
				for _, tag := range d.Tags {
					el := ui.Box().Role(ui.RoleListItem).Style(s.Padding(6, 16), design.Body(14, 22.75, design.Regular))
					shape.Plain(el, shape.Round(18, 14, 17, 15), design.Veil).Children(func() { ui.Text(tag) })
				}
			})
		})
	})
}

func (v *view) heading(text func() string) ui.Element {
	return ui.Text(text).Role(ui.RoleHeading).Level(3).Style(design.Title(26, 39, design.Bold), s.TextColor(design.Ink))
}

func (v *view) empty() {
	ui.Text(func() string { return v.m().EmptyTab() }).Style(design.Body(16, 24, design.Regular), s.TextColor(design.Ink.Alpha(0.7)), s.MarginTop(12))
}

func (v *view) synopsis(d source.Detail) {
	ui.Row().Style(s.Align(s.Baseline), s.Gap(12)).Children(func() {
		v.heading(func() string { return v.m().AboutTitle() })
		ui.Text(func() string { return v.m().AboutEyebrow() }).Style(design.Body(14, 21, design.Medium), s.TextColor(design.Ink.Alpha(0.6)))
	})
	if d.Overview == "" {
		v.empty()
		return
	}
	ui.Text(d.Overview).Style(design.Body(16, 29.6, design.Regular), s.TextColor(design.Ink.Alpha(0.8)), s.MarginTop(12), s.MaxWidth(720))
}

func (v *view) people(title func() string, all []source.CastMember) {
	v.heading(title)
	if len(all) == 0 {
		v.empty()
		return
	}
	ui.Box().Role(ui.RoleList).Style(s.MarginTop(16), s.MaxWidth(720), s.GapX(32), s.GapY(20), s.Columns(func() s.TrackList {
		if v.narrow() {
			return s.Repeat(2, s.Fr(1))
		}
		return s.Repeat(3, s.Fr(1))
	})).Children(func() {
		for _, who := range all {
			ui.Column().Role(ui.RoleListItem).Style(s.MinWidth(0)).Children(func() {
				ui.Text(who.Name).Style(design.Body(18, 27, design.Semibold), s.TextColor(design.Ink))
				if who.Role != "" {
					ui.Text(who.Role).Style(design.Body(14, 21, design.Regular), s.TextColor(design.Ink.Alpha(0.7)), s.MarginTop(2))
				}
			})
		}
	})
}

// members are the people a source credits with their roles, or by name alone
// where it names no roles.
func members(credited []source.CastMember, names []string) []source.CastMember {
	if len(credited) > 0 {
		return credited
	}
	var out []source.CastMember
	for _, name := range names {
		if name != "" {
			out = append(out, source.CastMember{Name: name})
		}
	}
	return out
}
