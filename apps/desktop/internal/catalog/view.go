package catalog

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/ghost"
	"luvia/apps/desktop/internal/page"
	"luvia/apps/desktop/internal/poster"
	"luvia/apps/desktop/internal/shape"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/titles"
	"luvia/apps/desktop/locales"
)

// name is the category's word in the tabs, and in the type menu but for the
// first.
func (c category) name(m locales.Messages) string {
	switch c {
	case allKinds:
		return m.CategoryAll()
	case short:
		return m.CategoryShort()
	default:
		return titles.KindName(m, c.kind())
	}
}

type view struct {
	*Page
	m    func() locales.Messages
	wall poster.Wall
}

// body is what the results are remade for.
type body struct {
	category  category
	favorites bool
	grid      bool
	state     state
}

const (
	rowHeight = 112
	// waitingRows of covers, or waitingTitles in the list, stand for an answer
	// still to come.
	waitingRows, waitingTitles = 2, 6
)

type state int

const (
	filled state = iota
	waiting
	failed
)

// View shows the page.
func (p *Page) View() {
	page.Begin(p.Start)
	v := &view{p, page.Messages(), poster.Wall{Images: p.deps.Images, Shelf: p.deps.Shelf, Open: p.deps.Detail}}
	page.Screen(p.deps.Room(), p.scroll, p.ground.Get, func() {
		page.Column(func() {
			ui.Row().Style(s.Align(s.End), s.Justify(s.SpaceBetween), s.Wrap(true), s.GapY(20)).Children(func() {
				page.Title(func() string { return v.m().Library() })
				v.tabs()
			})
			v.filters()
			page.Swap(func() body {
				b := body{p.category.Get(), p.favorites.Get(), p.grid.Get(), filled}
				switch {
				case p.err.Get() != nil:
					b.state = failed
				case p.loading.Get():
					b.state = waiting
				}
				return b
			}, v.results)
			ui.Show(func() bool { return p.further.Get() && p.err.Get() == nil && !p.loading.Get() }, func() {
				page.More(v.m, p.adding.Get, p.moreErr.Get, p.More)
			})
		})
	})
}

func (v *view) tabs() {
	size := ui.Current().Size()
	small := ui.NewMemo(func() bool { return size.Get().Width < design.Compact })
	ui.DynamicOn(small.Get, func(small bool) {
		of := controls.Large
		if small {
			of = controls.Middle
		}
		controls.WordSwitch[category]{Value: v.category.Get, Choose: v.choose, Size: of}.View(func() []controls.Word[category] {
			var words []controls.Word[category]
			for _, c := range categories {
				words = append(words, controls.Word[category]{Value: c, Name: c.name(v.m())})
			}
			return words
		}).Style(s.MarginRight(-8))
	})
}

func (v *view) filters() {
	ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Wrap(true), s.GapY(8), s.MarginTop(36), s.MarginBottom(24)).Children(func() {
		controls.WordSwitch[bool]{Value: v.favorites.Get, Choose: v.favorites.Set, Size: controls.Middle}.View(func() []controls.Word[bool] {
			return []controls.Word[bool]{{Value: false, Name: v.m().FilterAllTitles()}, {Value: true, Name: v.m().FilterFavorites()}}
		}).Style(s.MarginLeft(-4))
		ui.Row().Style(s.Align(s.Center), s.Gap(4), s.Wrap(true)).Children(func() {
			controls.WordMenu[category]{Label: func() string { return v.m().FieldType() }, Value: v.kind.Get, Choose: v.kind.Set,
				Options: func() []controls.Option[category] {
					var out []controls.Option[category]
					for _, c := range categories {
						out = append(out, controls.Option[category]{Value: c, Label: c.name(v.m())})
					}
					out[0].Label = v.m().FilterAllTypes()
					return out
				}}.View()
			controls.WordMenu[status]{Label: func() string { return v.m().FieldStatus() }, Value: v.status.Get, Choose: v.status.Set,
				Options: func() []controls.Option[status] {
					m := v.m()
					return []controls.Option[status]{{Value: anyStatus, Label: m.FilterAllStatus()},
						{Value: updating, Label: m.StatusUpdating()}, {Value: completed, Label: m.StatusCompleted()}}
				}}.View()
			controls.WordMenu[order]{Label: func() string { return v.m().SortLabel() }, Value: v.order.Get, Choose: v.order.Set,
				Options: func() []controls.Option[order] {
					m := v.m()
					return []controls.Option[order]{{Value: bySource, Label: m.FilterDefaultSort()},
						{Value: byYear, Label: m.SortLatest()}, {Value: byRating, Label: m.SortRating()}}
				}}.View()
			figure := func(name string) func() { return func() { controls.Icon(name, 20) } }
			controls.WordSwitch[bool]{Value: v.grid.Get, Choose: v.grid.Set, Size: controls.Middle}.View(func() []controls.Word[bool] {
				return []controls.Word[bool]{{Value: true, Name: v.m().GridView(), Body: figure("layout-grid")},
					{Value: false, Name: v.m().ListView(), Body: figure("list")}}
			}).Style(s.MarginLeft(12))
		})
	})
}

// owed is the wall or the list before its titles come.
func (v *view) owed(grid bool) {
	label := func() string { return v.m().LibraryLoading() }
	if grid {
		poster.Ghosts(waitingRows, label)
		return
	}
	ghost.Wait(label, func(t *ghost.Tide) {
		for range waitingTitles {
			ui.Row().Style(s.Height(rowHeight), s.Gap(24), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				t.Shape(shape.Round(12)).Style(s.Size(66, 88))
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					t.Words(220, 27)
					t.Words(340, 21).Style(s.MarginTop(4))
				})
			})
		}
	})
}

func (v *view) results(b body) {
	switch b.state {
	case waiting:
		v.owed(b.grid)
		return
	case failed:
		page.Failure(v.m, func() string { return v.m().LibraryError() }, func() string {
			if err := v.err.Get(); err != nil {
				return err.Error()
			}
			return ""
		}, v.Reload).Style(s.PaddingY(48))
		return
	}
	cards := ui.NewMemoFunc(v.visible, nil)
	ui.Show(func() bool { return len(cards.Get()) == 0 }, func() {
		page.Line(func() string { return v.m().LibraryEmpty() }).Style(s.PaddingY(48))
	})
	if !b.grid {
		ui.Column().Role(ui.RoleList).Style(s.MarginX(-16)).Children(func() {
			ui.For(cards, func(c source.Card) source.Ref { return c.Ref }, v.row)
		})
		return
	}
	v.wall.Grid(func() []poster.Entry {
		m := v.m()
		var out []poster.Entry
		for _, card := range cards.Get() {
			airing := titles.Updating(card)
			out = append(out, poster.Entry{Card: card,
				Note: titles.Meta(m, card), Badge: titles.Badge(m, card, airing), Airing: airing})
		}
		return out
	}, nil)
}

// row is one title of the list.
func (v *view) row(card source.Card) {
	over := ui.NewSignal(false)
	slot := ui.Row().Role(ui.RoleListItem).OnHover(over.Set).Style(s.Height(rowHeight), s.PaddingX(16), s.Gap(24), s.Align(s.Center), s.NoShrink(true))
	shape.Paint(slot, shape.Round(22), shape.NewTone(func() s.Color {
		if over.Get() {
			return design.Veil
		}
		return design.Clear
	}, design.Fade(design.Tone)))
	near := slot.InView(ui.InViewOptions{Margin: s.Pad(700, 0)})
	slot.Children(func() {
		ui.Show(near.Get, func() {
			ui.Box().Style(s.Size(66, 88), s.NoShrink(true)).Children(func() {
				poster.Cover{Images: v.deps.Images, URL: card.PosterURL, Radius: 12}.View()
			})
			// The name opens the title, and so does all of the row around it.
			press := ui.ButtonBase().Label(card.Title).OnClick(func() { v.deps.Detail(card) }).
				Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0))
			controls.Focused(press, shape.Round(22))
			ui.Column().PassThrough(true).Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(card.Title).Style(design.Body(18, 27, design.Semibold), s.TextColor(design.Ink), s.SingleLine(true))
				ui.Text(func() string { return titles.Meta(v.m(), card) }).Style(design.Body(14, 21, design.Regular),
					s.TextColor(design.Ink.Alpha(0.7)), s.MarginTop(4), s.SingleLine(true))
			})
			v.wall.Mark(card.Ref, card.Title, card.PosterURL, nil)
		})
	})
}
