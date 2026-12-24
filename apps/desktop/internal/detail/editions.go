package detail

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/episodes"
	"luvia/apps/desktop/internal/picker"
	"luvia/apps/desktop/internal/titles"
)

const (
	// editionPage is how many editions show at a time, four rows at the
	// design's width.
	editionPage = 4 * numberColumns
	// pairWidth is where rows of videos stand two abreast.
	pairWidth = 860
)

// byEdition is a show by its issues, or by its days where it numbers none. An
// edition is a cell the drop rests on, with its videos below; one that is a
// single video plays at once, and is a row where its name has more to say.
func (v *view) byEdition() {
	now := ui.NewMemoFunc(v.shelf, nil)
	cells := picker.Editions{Large: true, Messages: v.m, Shelf: now, State: v.state,
		Tip: func(i episodes.Item) string { return i.Raw }, Open: v.edition.Set, Play: v.play}
	v.cuts()
	ui.Show(func() bool { return len(now.Get().All) > editionPage }, func() {
		cells.Pages(controls.Middle, v.width).Style(s.MarginLeft(-4), s.MarginTop(4))
	})
	ui.DynamicOn(func() [3]bool {
		h := now.Get()
		return [3]bool{len(h.All) > 0, h.Singles, slices.ContainsFunc(h.All, episodes.Edition.Telling)}
	}, func(is [3]bool) {
		some, singles, telling := is[0], is[1], is[2]
		rest := func() []episodes.Item { return now.Get().Rest }
		if !some {
			// The whole list needs no name for them.
			v.rows(rest).Style(s.MarginTop(16))
			return
		}
		if singles && telling {
			v.rows(func() []episodes.Item {
				var out []episodes.Item
				for _, e := range now.Get().Page() {
					out = append(out, e.Items...)
				}
				return out
			}, func(item episodes.Item) string {
				if item.EP > 0 {
					return picker.EditionName(v.m(), now.Get().Find(item.EP))
				}
				return episodes.DayName(item.AirDate)
			}).Style(s.MarginTop(16))
		} else {
			reach, count := v.across(wideLeast, 0)
			cells.Columns = count
			ui.Box().Style(s.MarginTop(16), s.MarginX(func() float32 { return -reach() })).Children(func() { cells.View() })
		}
		if !singles {
			name := func() string { return picker.EditionName(v.m(), now.Get().Open()) }
			ui.Column().Role(ui.RoleGroup).Label(name).Children(func() {
				v.over(name, func() string { return picker.EditionFacts(v.m(), now.Get().Open()) })
				v.rows(func() []episodes.Item { return now.Get().Open().Items })
			})
		}
		v.specials(rest)
	})
}

// cuts narrows a show to one kind of video.
func (v *view) cuts() {
	kinds := ui.Untrack(v.kinds)
	if len(kinds) < 2 {
		return
	}
	controls.WordSwitch[int]{Value: v.kind.Get, Choose: v.kind.Set, Size: controls.Middle}.View(func() []controls.Word[int] {
		m := v.m()
		words := []controls.Word[int]{{Value: anyKind, Name: m.CategoryAll()}}
		for _, k := range kinds {
			words = append(words, controls.Word[int]{Value: int(k), Name: titles.CutName(m, k)})
		}
		return words
	}).Style(s.MarginTop(12), s.MarginLeft(-4))
}

// rows are videos by name, two abreast where there is room. lead, if any, says
// first which edition a video is.
func (v *view) rows(items func() []episodes.Item, lead ...func(episodes.Item) string) ui.Element {
	return ui.Box().Style(s.MarginX(-12), s.GapX(24), s.Columns(func() s.TrackList {
		if v.width() >= pairWidth && len(items()) > 1 {
			return s.Repeat(2, s.Fr(1))
		}
		return s.Repeat(1, s.Fr(1))
	})).Children(func() {
		ui.For(items, func(i episodes.Item) int { return i.Index }, func(i episodes.Item) {
			var first func() string
			if len(lead) > 0 {
				first = func() string { return lead[0](i) }
			}
			v.row(i, first)
		})
	})
}

func (v *view) row(item episodes.Item, lead func() string) {
	cut := func() string {
		if item.Kind == episodes.KindMain {
			return ""
		}
		return titles.CutName(v.m(), item.Kind)
	}
	title := func() string {
		if lead == nil && item.Dated() {
			return episodes.DayName(item.AirDate)
		}
		if subject := item.Subject(cut()); subject != "" && !item.Dated() {
			return subject
		}
		return titles.CutName(v.m(), item.Kind)
	}
	day := func() string {
		if v.spread(item) || lead != nil && item.EP > 0 {
			return episodes.DayName(item.AirDate)
		}
		return ""
	}
	kind := func() string {
		words := []string{titles.PartName(v.m(), item.Part)}
		// The version is not said twice where it is all the row has to say.
		if cut() != "" && item.Subject(cut()) != "" {
			words = append(words, cut())
		}
		return strings.Join(strings.Fields(strings.Join(words, " ")), " ")
	}
	clock := func() string {
		if d := v.length(item); d > 0 {
			return titles.Clock(d)
		}
		return ""
	}
	picker.Row{
		State: func() picker.State { return v.state(item) },
		Name: func() string {
			words := kind() + " " + title() + " " + clock()
			if lead != nil {
				words = lead() + " " + words
			}
			return strings.Join(strings.Fields(words), " ")
		},
		Tip: func() string { return item.Raw },
		Title: func() {
			if lead != nil {
				ui.Text(lead).Style(s.MinWidth(104), s.NoShrink(true), design.Digits, s.Opacity(0.65))
			}
			ui.Text(title).Style(s.SingleLine(true))
		},
		Kind: func() string { return strings.TrimSpace(day() + " " + kind()) }, Time: clock, Pick: func() { v.play(item.Index) },
	}.View()
}

// spread reports whether a video's issue came out over several days, which its
// row then tells apart.
func (v *view) spread(item episodes.Item) bool {
	return item.EP > 0 && !item.AirDate.IsZero() && slices.ContainsFunc(v.items.Get(), func(i episodes.Item) bool {
		return i.EP == item.EP && !i.AirDate.IsZero() && !i.AirDate.Equal(item.AirDate)
	})
}
