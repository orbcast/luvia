// Package following is the Following destination: what the viewer left halfway,
// over every show they follow, the latest update first.
package following

import (
	"log"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/page"
	"luvia/apps/desktop/internal/poster"
	"luvia/apps/desktop/internal/room"
	"luvia/apps/desktop/internal/shelf"
	"luvia/apps/desktop/internal/source"
)

// The stills: one large and four beside it, or fewer as the window narrows.
const (
	gap           = 16
	tall          = 440
	largeShare    = 760.0 / 1312
	stills        = 5
	narrowStill   = 212
	narrowColumns = 2
)

// Deps are what the page reads and calls. It needs no source: all of it is the
// viewer's own.
type Deps struct {
	Shelf  *shelf.Shelf
	Images *media.Loader
	Room   func() *room.Room
	Play   func(source.Card)
	Detail func(source.Card)
}

// Page is the page's state.
type Page struct {
	deps   Deps
	scroll *ui.ScrollState
}

// New prepares the page.
func New(deps Deps) *Page { return &Page{deps: deps, scroll: ui.NewScrollState()} }

// View shows the page.
func (p *Page) View() {
	m, c, shelf := page.Messages(), ui.Current(), p.deps.Shelf
	focus := func() string {
		if left := shelf.Continues(); len(left) > 0 {
			return left[0].PosterURL
		}
		if kept := shelf.Follows(); len(kept) > 0 {
			return kept[0].PosterURL
		}
		return ""
	}
	count := func() string { return m().LibraryCount(len(shelf.Follows())) }
	some := func() bool { return len(shelf.Follows()) > 0 }
	page.Screen(p.deps.Room(), p.scroll, focus, func() {
		page.Column(func() {
			ui.Row().Style(s.Align(s.End), s.Justify(s.SpaceBetween)).Children(func() {
				page.Title(func() string { return m().Following() })
				page.Aside(count).Style(s.PaddingBottom(6))
			})
			ui.Show(func() bool { return len(shelf.Continues()) > 0 }, func() {
				page.Heading(func() string { return m().ContinueWatching() }).Style(s.MarginTop(44), s.MarginBottom(16))
				p.continues()
			})
			ui.Show(some, func() {
				ui.Row().Style(s.Align(s.Baseline), s.Justify(s.SpaceBetween), s.MarginTop(64), s.MarginBottom(24)).Children(func() {
					page.Banner(func() string { return m().FollowingShows() })
					page.Aside(count)
				})
				poster.Wall{Images: p.deps.Images, Shelf: shelf, Open: p.deps.Detail}.Grid(func() []poster.Entry {
					var out []poster.Entry
					for _, f := range shelf.Follows() {
						e := poster.Entry{Card: f.Card()}
						if !f.UpdatedAt.IsZero() {
							e.Note, e.Updated = i18n.FormatDate(c.Locale(), f.UpdatedAt, i18n.DateOptions{Skeleton: "MMMd"}), true
						}
						out = append(out, e)
					}
					return out
				}, nil)
			}, func() {
				page.Line(func() string { return m().FollowingEmpty() }).Style(s.MarginTop(48))
				page.Hint(func() string { return m().FollowingEmptyHint() }).Style(s.MarginTop(4))
			})
		})
	})
}

// continues are the stills of titles left halfway, the latest one large.
func (p *Page) continues() {
	m, width := page.Messages(), design.ContentWidth()
	wide := ui.NewMemo(func() bool { return width() >= 900 })
	list := func() []library.Progress {
		all := p.deps.Shelf.Continues()
		return all[:min(len(all), stills)]
	}
	still := func(pr library.Progress, large bool) {
		frame := p.deps.Shelf.FramePath(pr)
		remove := func() {
			if frame != "" {
				p.deps.Images.DropLocal(frame)
			}
			if err := p.deps.Shelf.Forget(pr.Media); err != nil {
				log.Printf("continue_remove_failed: %v", err)
			}
		}
		poster.Still{Images: p.deps.Images, Progress: pr, Frame: frame, Large: large, Play: p.deps.Play, Remove: remove,
			Caption: func() string { return poster.Left(m(), pr) }}.View()
	}
	ui.DynamicOn(wide.Get, func(wide bool) {
		grid := ui.Box().Style(s.Gap(gap))
		if !wide {
			grid.Style(s.Columns(s.Repeat(narrowColumns, s.Fr(1))), s.AutoRows(s.Tracks(s.Fixed(narrowStill)))).Children(func() {
				ui.For(list, library.Progress.Same, func(pr library.Progress) {
					ui.Box().Style(s.MinWidth(0)).Children(func() { still(pr, false) })
				})
			})
			return
		}
		grid.Style(s.Height(tall), s.Rows(s.Repeat(2, s.Fr(1))), s.Columns(func() s.TrackList {
			large := s.Fixed(width() * largeShare)
			switch n := len(list()); {
			case n == 1:
				return s.Tracks(s.Fr(1))
			case n <= 3:
				return s.Tracks(large, s.Fr(1))
			default:
				return s.Tracks(large, s.Fr(1), s.Fr(1))
			}
		})).Children(func() {
			ui.For(list, library.Progress.Same, func(pr library.Progress) {
				first := func() bool { return list()[0].Media == pr.Media }
				cell := ui.Box().Style(s.MinWidth(0), s.MinHeight(0))
				large := ui.NewMemo(first)
				cell.Style(s.RowSpan(func() int {
					// Two titles alone share the height between them.
					if large.Get() || len(list()) == 2 {
						return 2
					}
					return 1
				}))
				cell.Children(func() { ui.DynamicOn(large.Get, func(large bool) { still(pr, large) }) })
			})
		})
	})
}
