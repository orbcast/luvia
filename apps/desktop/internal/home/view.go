package home

import (
	"log"
	"strconv"
	"time"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/ghost"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/page"
	"luvia/apps/desktop/internal/poster"
	"luvia/apps/desktop/internal/shape"
	"luvia/apps/desktop/internal/titles"
	"luvia/apps/desktop/locales"
)

// view is one showing of the page.
type view struct {
	*Page
	m    func() locales.Messages
	c    *ui.Context
	wall poster.Wall
	size ui.Reader[ui.Size]
}

// View shows the page.
func (p *Page) View() {
	page.Begin(p.Start)
	c := ui.Current()
	v := &view{Page: p, m: page.Messages(), c: c, size: c.Size(),
		wall: poster.Wall{Images: p.deps.Images, Shelf: p.deps.Shelf, Open: p.deps.Detail}}
	focus := func() string {
		if card, ok := v.card(); ok {
			return still(card)
		}
		return ""
	}
	page.Screen(p.deps.Room(), p.scroll, focus, func() {
		ui.Show(func() bool { return v.has() || p.loading.Get() }, v.content, func() {
			page.Column(func() {
				page.Title(func() string { return v.m().Discover() }).Style(s.MarginBottom(44))
				ui.Show(func() bool { return p.err.Get() != nil }, v.failure, func() {
					page.Line(func() string { return v.m().LibraryEmpty() })
				})
			})
		})
	})
}

func (v *view) failure() {
	page.Failure(v.m, func() string { return v.m().HomeError() }, func() string { return reason(v.m(), v.err.Get()) }, v.Retry)
}

func (v *view) content() {
	ui.Column().Style(s.NoShrink(true), s.Justify(s.End), s.PaddingBottom(28), s.PaddingX(v.gutter),
		s.MinHeight(func() s.Length { return s.Px(max(v.size.Get().Height, 560)) })).Children(func() {
		ui.Show(v.has, func() {
			v.still()
			v.caption()
		}, v.owed)
		v.continues()
	})
	v.days()
}

func (v *view) has() bool { return len(v.featured.Get()) > 0 }

// owed is the featured title before the source has named one.
func (v *view) owed() {
	ghost.Wait(func() string { return v.m().HomeLoading() }, func(t *ghost.Tide) {
		ui.Column().Style(s.PaddingTop(design.PageTop), s.MarginBottom(40)).Children(func() {
			t.Shape(shape.Round(28, 22, 26, 24)).Style(s.Width(s.Fill), s.MaxWidth(520), s.Height(104))
			t.Words(260, 24).Style(s.MarginTop(20))
			t.Words(640, 26).Style(s.MarginTop(10))
			t.Words(480, 26)
			ui.Row().Style(s.MarginTop(28), s.Gap(12)).Children(func() {
				t.Shape(shape.Round(32, 27, 31, 28)).Style(s.Size(146, 60))
				t.Shape(shape.Round(32, 27, 31, 28)).Style(s.Size(146, 60))
			})
		})
	})
}

func (v *view) gutter() float32 { return design.PageGutter(v.size.Get().Width) }
func (v *view) narrow() bool    { return v.size.Get().Width < design.Narrow }

// continues are the titles left halfway, one row of them.
func (v *view) continues() {
	width := design.ContentWidth()
	across := ui.NewMemo(func() int {
		n := 4
		for n > 1 && (width()-float32(n-1)*20)/float32(n) < 200 {
			n--
		}
		return n
	})
	ui.Column().Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.MarginBottom(16)).Children(func() {
			page.Heading(func() string { return v.m().ContinueWatching() })
			all := func() string { return v.m().ViewAll() }
			ink := controls.Words(design.Ink.Alpha(0.8), design.Ink, design.Fade(design.Quick))
			b := ui.ButtonBase().Group().Role(ui.RoleLink).Label(all).OnClick(v.deps.All).Style(s.Gap(4), s.Align(s.Center),
				design.Body(15, 22.5, design.Medium))
			controls.Focused(b, shape.Pill()).
				Children(func() {
					ui.Text(all).Style(ink)
					ui.Box().Style(ink).Children(func() {
						controls.Icon("chevron-right", 16).Style(s.GroupHover(s.X(4)),
							ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: design.Word, Ease: design.Standard}, Pose: true}))
					})
				})
		})
		list := func() []library.Progress {
			all := v.deps.Shelf.Continues()
			return all[:min(len(all), across.Get())]
		}
		ui.Show(func() bool { return len(list()) > 0 }, func() {
			ui.Box().Style(s.GapX(float32(20)), s.Columns(func() s.TrackList { return s.Repeat(across.Get(), s.Fr(1)) })).Children(func() {
				ui.For(list, library.Progress.Same, func(p library.Progress) {
					frame := v.deps.Shelf.FramePath(p)
					remove := func() {
						if frame != "" {
							v.deps.Images.DropLocal(frame)
						}
						if err := v.deps.Shelf.Forget(p.Media); err != nil {
							log.Printf("continue_remove_failed: %v", err)
						}
					}
					ui.Column().Style(s.MinWidth(0)).Children(func() {
						ui.Box().Style(s.Height(164), s.Width(s.Fill)).Children(func() {
							poster.Still{Images: v.deps.Images, Progress: p, Frame: frame, Play: v.deps.Play, Remove: remove}.View()
						})
						ui.Row().Style(s.MarginTop(12), s.Gap(12), s.Align(s.Baseline), s.Justify(s.SpaceBetween)).Children(func() {
							ui.Text(p.Title).Style(design.Body(15, 22.5, design.Semibold), s.TextColor(design.Ink), s.SingleLine(true))
							ui.Text(func() string { return titles.TimeLeft(v.m(), p.Remaining()) }).Style(
								design.Body(13, 19.5, design.Regular), design.Digits, s.TextColor(design.Ink.Alpha(0.7)), s.NoWrap(true), s.NoShrink(true))
						})
					})
				})
			})
		}, func() {
			page.Line(func() string { return v.m().EmptyContinue() })
			page.Hint(func() string { return v.m().EmptyContinueHint() }).Style(s.MarginTop(4))
		})
	})
}

// days are the week's seven dates and one drop. Picking a day moves the drop and
// deals that day's titles.
func (v *view) days() {
	now := v.deps.Now()
	start, today := weekStart(now), weekdayIndex(now)
	date := func(i int) time.Time { return start.AddDate(0, 0, i) }
	format := func(i int, skeleton string) string {
		return i18n.FormatDate(v.c.Locale(), date(i), i18n.DateOptions{Skeleton: skeleton})
	}
	ui.Column().Style(s.NoShrink(true), s.PaddingTop(64), s.PaddingBottom(design.PageFoot), s.PaddingX(v.gutter)).Children(func() {
		ui.Row().Style(s.Align(s.Baseline), s.Justify(s.SpaceBetween)).Children(func() {
			page.Banner(func() string { return v.m().ThisWeek() })
			page.Aside(func() string { return v.m().WeekRange(format(0, "MMMd"), format(6, "d")) })
		})
		compact := ui.NewMemo(func() bool { return v.size.Get().Width < design.Compact })
		ui.Box().Role(ui.RoleTabList).Label(func() string { return v.m().ThisWeek() }).Style(
			s.MarginTop(32), s.Columns(s.Repeat(weekdayCount, s.Fr(1))),
			s.Dynamic(func() s.Attr {
				if compact.Get() {
					return s.MarginLeft(0)
				}
				return s.MarginLeft(-24)
			})).Children(func() {
			for i := range weekdayCount {
				v.date(i, today, format, compact)
			}
		})
		ui.Row().Style(s.MarginTop(36), s.MarginBottom(20), s.Align(s.Baseline), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(func() string { return format(v.selected.Get(), "MMMMd") }).
				Style(design.Body(16, 24, design.Semibold), design.Digits, s.TextColor(design.Ink))
			page.Aside(func() string {
				i := v.selected.Get()
				if v.waiting(i) {
					return ""
				}
				return v.m().Updates(v.count(i, date(i)))
			})
		})
		empty := func() bool {
			i := v.selected.Get()
			return !v.waiting(i) && v.count(i, date(i)) == 0
		}
		ui.Show(func() bool { return v.waiting(v.selected.Get()) }, func() {
			poster.Ghosts(1, func() string { return v.m().LibraryLoading() })
		})
		ui.Show(empty, func() { page.Line(func() string { return v.m().EmptyWeek() }) })
		v.wall.Grid(func() []poster.Entry {
			i := v.selected.Get()
			return v.entries(i, date(i))
		}, nil)
	})
}

// count is how many titles a day has: the source's, or the viewer's own where
// it has none.
func (v *view) count(i int, on time.Time) int {
	if n := len(v.week.Get()[i].updates); n > 0 {
		return n
	}
	return len(followsOn(v.deps.Shelf.Follows(), on))
}

func (v *view) entries(i int, on time.Time) []poster.Entry {
	m := v.m()
	var out []poster.Entry
	for _, u := range v.week.Get()[i].updates {
		out = append(out, poster.Entry{Card: u.Card, Note: u.Note,
			Badge: titles.Badge(m, u.Card, true), Airing: true})
	}
	if len(out) > 0 {
		return out
	}
	for _, f := range followsOn(v.deps.Shelf.Follows(), on) {
		out = append(out, poster.Entry{Card: f.Card(),
			Note: i18n.FormatDate(v.c.Locale(), f.UpdatedAt, i18n.DateOptions{Skeleton: "MMMd"}), Updated: true})
	}
	return out
}

// dayDrop is the one drop of the week.
type dayDrop struct{ of *Page }

func (v *view) date(i, today int, format func(int, string) string, compact *ui.Memo[bool]) {
	on := ui.NewMemo(func() bool { return v.selected.Get() == i })
	at := weekStart(v.deps.Now()).AddDate(0, 0, i)
	day := at.Day()
	n := ui.NewMemo(func() int { return v.count(i, at) })
	tint := func(chosen, rest s.Color) s.Attr {
		return s.Of(s.TextColor(func() s.Color {
			if on.Get() {
				return chosen
			}
			return rest
		}), ui.Animate(&ui.Transition{Animation: design.Fade(design.Word), Colors: true}))
	}
	quiet := tint(design.InkOn.Alpha(0.8), design.Ink.Alpha(0.7))
	b := ui.ButtonBase().Group().Role(ui.RoleTab).Checked(on).OnClick(func() { v.selected.Set(i) }).
		Label(func() string { return format(i, "MMMMdEEEE") + " " + v.m().Updates(n.Get()) }).
		Style(s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.Center),
			s.Width(func() s.Length {
				if compact.Get() {
					return s.Fill
				}
				return s.Px(148)
			}), s.AspectRatio(1))
	controls.Focused(b, shape.Pill()).Children(func() {
		ui.Show(on, func() {
			shape.Alive(ui.Box().PassThrough(true).Style(controls.Fill, ui.Animate(&ui.Transition{
				Animation: design.Water, Position: true, Size: true, Match: dayDrop{v.Page}})), design.Ink)
		})
		ui.Row().Style(s.Gap(6), s.Align(s.Center), design.Body(14, 21, design.Medium), s.NoWrap(true)).Children(func() {
			ui.Text(func() string {
				if i == today {
					return v.m().Today()
				}
				return format(i, "EEE")
			}).Style(quiet)
			if i == today {
				ui.DynamicOn(on.Get, func(on bool) {
					mark := design.Accent
					if on {
						mark = design.Mark
					}
					shape.Plain(ui.Box().Style(s.Size(8), s.NoShrink(true)), shape.Drop(), mark)
				})
			}
		})
		px := func() float32 {
			switch {
			case v.narrow():
				return 24
			case compact.Get():
				return 40
			}
			return 56
		}
		ui.Box().Style(tint(design.InkOn, design.Ink)).Children(func() {
			ui.Text(strconv.Itoa(day)).Style(s.Dynamic(func() s.Attr { return design.Title(px(), px(), design.Semibold) }), design.Digits,
				s.Dynamic(func() s.Attr {
					if on.Get() {
						return s.Of()
					}
					return s.GroupHover(s.Scale(1.1))
				}), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: design.Word, Ease: design.Standard}, Pose: true}))
		})
		ui.Textf("%d", n).Style(design.Body(14, 21, design.Regular), design.Digits, s.MarginTop(6), quiet)
	})
}
