package picker

import (
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/episodes"
	"luvia/apps/desktop/locales"
)

// Shelf is a show by its editions, one of them opened, a page of them in sight.
type Shelf struct {
	All  []episodes.Edition
	Rest []episodes.Item
	// Singles says that every edition is one video.
	Singles  bool
	at, size int
}

// Shelve files videos by edition, size to a page. The edition opened is the one
// chosen by its ID, that of the current video, or the first.
func Shelve(items []episodes.Item, size, chosen, current int, flipped bool) Shelf {
	all, rest := episodes.Editions(items)
	if flipped {
		slices.Reverse(all)
	}
	at := slices.IndexFunc(all, func(e episodes.Edition) bool { return e.ID() == chosen })
	if at < 0 {
		at = max(slices.IndexFunc(all, func(e episodes.Edition) bool {
			return slices.ContainsFunc(e.Items, func(i episodes.Item) bool { return i.Index == current })
		}), 0)
	}
	return Shelf{All: all, Rest: rest, Singles: episodes.Singles(all), at: at, size: size}
}

// Open is the edition opened, empty where there is none.
func (h Shelf) Open() episodes.Edition {
	if h.at < len(h.All) {
		return h.All[h.at]
	}
	return episodes.Edition{}
}

// Page is the editions in sight.
func (h Shelf) Page() []episodes.Edition {
	from := h.at / h.size * h.size
	return h.All[from:min(from+h.size, len(h.All))]
}

// Find is the edition of an ID, empty where there is none.
func (h Shelf) Find(id int) episodes.Edition {
	if i := slices.IndexFunc(h.All, func(e episodes.Edition) bool { return e.ID() == id }); i >= 0 {
		return h.All[i]
	}
	return episodes.Edition{}
}

// EditionName is what an edition is called.
func EditionName(m locales.Messages, e episodes.Edition) string {
	if e.EP > 0 {
		return m.PanelIssueLabel(e.Number())
	}
	return episodes.DayName(e.Day)
}

// EditionFacts are the days an issue came out on and how much there is of it.
func EditionFacts(m locales.Messages, e episodes.Edition) string {
	count := m.PanelIssueVideos(strconv.Itoa(len(e.Items)))
	days := e.Days()
	if e.EP == 0 || len(days) == 0 {
		return count
	}
	said := episodes.DayName(days[0])
	if last := days[len(days)-1]; !last.Equal(days[0]) {
		said += " \u2013 " + last.Format("01-02")
	}
	return said + " \u00b7 " + count
}

// Editions are the editions of a show in cells, the drop on the one opened. An
// edition that is a single video plays at once, and the drop is on the current.
type Editions struct {
	Large    bool
	Columns  func() int
	Messages func() locales.Messages
	Shelf    ui.Reader[Shelf]
	State    func(episodes.Item) State
	// Tip is the longer description of the one video an edition is.
	Tip  func(episodes.Item) string
	Open func(id int)
	Play func(index int)
	Made func(ui.Element)
}

// Pages offers the pages of a long show, on one line of room.
func (w Editions) Pages(size controls.Size, room func() float32) ui.Element {
	return controls.WordChoice[int]{WordSwitch: controls.WordSwitch[int]{Label: w.Messages().EpisodesTitle(),
		Value: func() int {
			if page := w.Shelf.Get().Page(); len(page) > 0 {
				return page[0].ID()
			}
			return 0
		}, Choose: w.Open, Size: size}, FromLeft: true, Room: room}.View(func() []controls.Word[int] {
		var words []controls.Word[int]
		for part := range slices.Chunk(w.Shelf.Get().All, w.Shelf.Get().size) {
			words = append(words, controls.Word[int]{Value: part[0].ID(), Name: spanName(part[0], part[len(part)-1])})
		}
		return words
	})
}

// View makes the cells.
func (w Editions) View() ui.Element {
	return Numbers{Large: w.Large, Columns: w.Columns, Made: w.Made,
		Items: func() []Number {
			var out []Number
			for _, e := range w.Shelf.Get().Page() {
				out = append(out, Number{Index: e.Items[0].Index, EP: e.ID()})
			}
			return out
		},
		State: func(n Number) State {
			h := w.Shelf.Get()
			e := h.Find(n.EP)
			switch {
			case len(e.Items) == 0:
				return Ahead
			case h.Singles:
				return w.State(e.Items[0])
			case h.Open().ID() == n.EP:
				return Here
			case w.through(e):
				return Seen
			default:
				return Ahead
			}
		},
		Words: func(n Number) (string, string) { return cellWords(ui.Untrack(w.Shelf.Get).Find(n.EP)) },
		Name: func(n Number, at State) string {
			m := w.Messages()
			name := EditionName(m, w.Shelf.Get().Find(n.EP))
			if at == Seen {
				name += m.ListSeparator() + m.PanelStateWatched()
			}
			return name
		},
		Tip: func(n Number) string {
			if e := w.Shelf.Get().Find(n.EP); len(e.Items) == 1 {
				return w.Tip(e.Items[0])
			} else {
				return EditionFacts(w.Messages(), e)
			}
		},
		Pick: func(index int) {
			h := w.Shelf.Peek()
			if h.Singles {
				w.Play(index)
				return
			}
			if i := slices.IndexFunc(h.All, func(e episodes.Edition) bool { return e.Items[0].Index == index }); i >= 0 {
				w.Open(h.All[i].ID())
			}
		},
	}.View()
}

// through reports whether the viewer has seen the full cuts of an edition, or
// all there is where it has none.
func (w Editions) through(e episodes.Edition) bool {
	full := slices.ContainsFunc(e.Items, func(i episodes.Item) bool { return i.Kind == episodes.KindMain })
	return !slices.ContainsFunc(e.Items, func(i episodes.Item) bool {
		return (!full || i.Kind == episodes.KindMain) && w.State(i) != Seen
	})
}

// cellWords are an edition in its cell: a number over its day, or a day over
// its year.
func cellWords(e episodes.Edition) (main, under string) {
	if e.EP == 0 {
		if e.Day.Year() > 1 { // the name may have said none
			under = e.Day.Format("2006")
		}
		return e.Day.Format("01-02"), under
	}
	if days := e.Days(); len(days) > 0 {
		under = days[0].Format("01-02")
	}
	return e.Number(), under
}

// spanName is a page of editions by its first and last.
func spanName(a, b episodes.Edition) string {
	from, to := a.Number(), b.Number()
	if a.EP == 0 {
		month := func(day time.Time) string {
			if day.Year() > 1 {
				return day.Format("2006-01")
			}
			return day.Format("01-02")
		}
		from, to = month(a.Day), month(b.Day)
	}
	if from == to {
		return from
	}
	return from + " \u2013 " + to
}
