package search

import (
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/page"
	"luvia/apps/desktop/internal/poster"
	"luvia/apps/desktop/internal/shape"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/titles"
	"luvia/apps/desktop/locales"
)

const (
	// lineWidth is as wide as the line's words may get.
	lineWidth = 1080
	// recentWords are the past searches beside the kinds, and recentCards
	// those under an empty line.
	recentWords, recentCards = 5, 5
	followed                 = 12
)

type view struct {
	*Page
	m    func() locales.Messages
	wall poster.Wall
	size ui.Reader[ui.Size]
}

type state int

const (
	idle state = iota
	waiting
	results
	nothing
	failed
)

// body is what the page under the line is remade for: an answer with titles
// only changes them.
type body struct {
	state state
	word  string
}

func (p *Page) body() body {
	asked, answered := p.asked.Get(), p.answered.Get()
	switch {
	case p.err.Get() != nil:
		return body{failed, asked}
	case asked == "" && answered == "":
		return body{state: idle}
	case answered == "":
		return body{state: waiting}
	case p.counts.Get()[""] > 0:
		return body{state: results}
	default:
		return body{nothing, answered}
	}
}

// View shows the page.
func (p *Page) View() {
	v := &view{p, page.Messages(), poster.Wall{Images: p.deps.Images, Shelf: p.deps.Shelf, Open: p.deps.Detail}, ui.Current().Size()}
	focus := func() string {
		// The last search that found a picture keeps the room its color, also
		// while the line is empty again or finds nothing.
		for _, e := range p.past.Get() {
			if e.PosterURL != "" {
				return e.PosterURL
			}
		}
		if kept := p.deps.Shelf.Follows(); len(kept) > 0 {
			return kept[0].PosterURL
		}
		return ""
	}
	page.Screen(p.deps.Room(), p.scroll, focus, func() {
		page.Column(func() {
			v.line()
			page.Swap(p.body, func(b body) {
				switch b.state {
				case idle:
					v.recent()
					v.following()
				case waiting:
					page.Waiting(func() string { return v.m().LibraryLoading() })
				case results:
					v.found()
				case nothing:
					v.nothing(b.word)
				case failed:
					page.Failure(v.m, func() string { return v.m().LibraryError() }, v.reason, v.Retry)
				}
			}).Style(s.MarginTop(32))
		})
	})
}

func (v *view) reason() string {
	if err := v.err.Get(); err != nil {
		return err.Error()
	}
	return ""
}

// line is the field, as wide as its own words so the button that clears it
// stays beside them.
func (v *view) line() {
	narrow := ui.NewMemo(func() bool { return v.size.Get().Width < design.Narrow })
	text := func() (size float32) {
		if narrow.Get() {
			return 26
		}
		return 36
	}
	placeholder := func() string { return v.m().SearchPlaceholder() }
	var field *ui.TextInputElement
	ui.Row().TabStop(false).OnClick(func() { field.Focus() }).Style(s.Cursor(s.CursorText), s.Height(56), s.Gap(16), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		controls.Icon("search", 28).Style(s.TextColor(design.Ink.Alpha(0.6)))
		ui.Box().Style(s.MinWidth(0), s.Dynamic(func() s.Attr { return design.Title(text(), text()*1.4, design.Bold) })).Children(func() {
			ui.Text(func() string {
				if t := v.typed.Get(); t != "" {
					return t
				}
				return placeholder()
			}).AccessHidden(true).PreserveSpaces().Style(s.Invisible(true), s.NoWrap(true), s.MaxWidth(lineWidth), s.Overflow(s.Clip), s.PaddingRight(8))
			field = ui.TextInputBase(v.typed)
			field.OnChange(func() { v.Type(v.typed.Peek()) }).Label(func() string { return v.m().Search() }).Placeholder(placeholder).
				FocusRing(false).Style(controls.Fill, s.Padding(0), s.TextColor(design.Ink), s.CaretColor(design.Accent), s.PlaceholderColor(design.Ink.Alpha(0.45)))
			field.OnSubmit(func() { v.Search(v.typed.Peek()) })
		})
		ui.Show(func() bool { return v.typed.Get() != "" }, func() {
			label := func() string { return v.m().SearchClearInput() }
			b := ui.ButtonBase().Group().Label(label).Tooltip(label).OnClick(func() {
				v.Type("")
				field.Focus()
			}).Style(s.Size(36), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))
			controls.Surface(b, shape.Pill(), controls.Always(design.Clear), controls.Always(design.Veil), design.Fade(design.Quick)).
				Children(func() {
					ui.Box().Style(controls.Words(design.Ink.Alpha(0.65), design.Ink, design.Fade(design.Quick))).
						Children(func() { controls.Icon("x", 20) })
				})
		})
	})
	seen := 0
	ui.Watch(v.focus.Get, func(n, _ int) {
		if n != seen {
			seen = n
			field.Focus()
		}
	})
}

func (v *view) found() {
	ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Wrap(true), s.GapY(8), s.MarginBottom(24)).Children(func() {
		controls.WordSwitch[source.Kind]{Value: v.kind.Get, Choose: v.choose, Size: controls.Middle}.View(func() []controls.Word[source.Kind] {
			m := v.m()
			var words []controls.Word[source.Kind]
			for _, k := range v.kinds() {
				name := titles.KindName(m, k)
				if k == "" {
					name = m.CategoryAll()
				}
				words = append(words, controls.Word[source.Kind]{Value: k, Name: name, Body: func() {
					ui.Text(name)
					ui.Text(func() string { return strconv.Itoa(v.counts.Get()[k]) }).
						Style(design.Body(13, 19.5, design.Medium), design.Digits, s.Opacity(0.65))
				}})
			}
			return words
		}).Style(s.MarginLeft(-4))
		words := func() []string {
			var out []string
			for _, e := range v.past.Get() {
				if e.Keyword != v.asked.Get() && len(out) < recentWords {
					out = append(out, e.Keyword)
				}
			}
			return out
		}
		ui.Show(func() bool { return len(words()) > 0 && v.size.Get().Width >= design.Narrow }, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(4), design.Body(15, 22.5, design.Regular)).Children(func() {
				ui.Text(func() string { return v.m().SearchRecent() }).Style(s.TextColor(design.Ink.Alpha(0.6)), s.MarginRight(8))
				ui.For(words, func(w string) string { return w }, func(w string) {
					controls.Quiet(w, func() { v.Search(w) }).Style(s.Height(36), s.PaddingX(12), s.FontWeight(design.Medium), s.MaxWidth(200)).
						Children(func() {
							ui.Text(w).Style(controls.Words(design.Ink.Alpha(0.8), design.Ink, design.Fade(design.Quick)), s.SingleLine(true))
						})
				})
			})
		})
	})
	v.wall.Grid(func() []poster.Entry {
		m := v.m()
		var out []poster.Entry
		for _, card := range v.cards.Get() {
			out = append(out, poster.Entry{Ref: card.Ref, Title: card.Title, PosterURL: card.PosterURL, Note: titles.Found(m, card)})
		}
		return out
	}, v.answered.Get)
	ui.Show(v.further, func() { page.More(v.m, v.adding.Get, v.moreErr.Get, v.More) })
}

func (v *view) nothing(word string) {
	ui.Column().Style(s.Align(s.Start), s.MarginBottom(56)).Children(func() {
		ui.Text(func() string { return v.m().SearchNoResults(word) }).Role(ui.RoleHeading).Level(1).
			Style(design.Title(28, 42, design.Bold), s.TextColor(design.Ink))
		ui.Text(func() string { return v.m().SearchNoResultsHintAgain() }).
			Style(design.Body(16, 24, design.Regular), s.TextColor(design.Ink.Alpha(0.75)), s.MarginTop(8))
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.MarginTop(28)).Children(func() {
			browse := func() string { return v.m().SearchBrowseLibraryAction() }
			controls.Solid(browse, shape.Round(27, 22, 26, 24), v.deps.Library).
				Style(s.Height(52), s.PaddingX(28), design.Body(16, 24, design.Semibold)).Children(func() { ui.Text(browse) })
			again := func() string { return v.m().SearchSearchAgain() }
			controls.Quiet(again, v.Retry).Style(s.Height(52), s.PaddingX(20), design.Body(16, 24, design.Medium)).Children(func() {
				ui.Text(again).Style(controls.Words(design.Ink.Alpha(0.8), design.Ink, design.Fade(design.Quick)))
			})
		})
	})
	v.recent()
}

// recent are the past searches as stills.
func (v *view) recent() {
	width := design.ContentWidth()
	across := ui.NewMemo(func() int { return min(max(int((width()+16)/(180+16)), 2), recentCards) })
	list := func() []Past {
		all := v.past.Get()
		return all[:min(len(all), across.Get())]
	}
	ui.Show(func() bool { return len(list()) > 0 }, func() {
		ui.Column().Style(s.MarginBottom(56)).Children(func() {
			page.Heading(func() string { return v.m().SearchRecentlySearched() }).Style(s.MarginBottom(16))
			ui.Box().Style(s.Columns(func() s.TrackList { return s.Repeat(across.Get(), s.Fr(1)) }), s.Gap(16)).Children(func() {
				ui.For(list, func(e Past) Past { return e }, func(e Past) {
					over := ui.NewSignal(false)
					b := ui.ButtonBase().Label(e.Keyword).OnClick(func() { v.Search(e.Keyword) }).OnHover(over.Set).
						Style(s.Direction(s.Vertical), s.MinWidth(0))
					controls.Focused(b, shape.Round(design.CardRadius)).Children(func() {
						ui.Box().Style(s.Height(156), s.Width(s.Fill)).Children(func() {
							poster.Cover{Images: v.deps.Images, URL: e.PosterURL, Light: func() float32 {
								if over.Get() {
									return 1.1
								}
								return 0.9
							}}.View()
						})
						ui.Row().Style(s.Width(s.Fill), s.MarginTop(12), s.Gap(12), s.Align(s.Baseline), s.Justify(s.SpaceBetween)).Children(func() {
							ui.Text(e.Keyword).Style(design.Body(15, 22.5, design.Semibold), s.TextColor(design.Ink), s.SingleLine(true))
							ui.Text(func() string { return v.m().SearchTitles(e.Count) }).
								Style(design.Body(13, 19.5, design.Regular), design.Digits, s.TextColor(design.Ink.Alpha(0.7)), s.NoWrap(true), s.NoShrink(true))
						})
					})
				})
			})
		})
	})
}

func (v *view) following() {
	ui.Show(func() bool { return len(v.deps.Shelf.Follows()) > 0 }, func() {
		page.Heading(func() string { return v.m().SearchFollowing() }).Style(s.MarginBottom(16))
		v.wall.Grid(func() []poster.Entry {
			var out []poster.Entry
			for _, f := range slices.Clone(v.deps.Shelf.Follows()) {
				if len(out) < followed {
					out = append(out, entry(f))
				}
			}
			return out
		}, nil)
	})
}

func entry(f library.Follow) poster.Entry {
	return poster.Entry{Ref: f.Media, Title: f.Title, PosterURL: f.PosterURL}
}
