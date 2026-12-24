// Package poster draws the covers every wall of titles shares: the grid of
// covers with their badges and follow marks, and the wide stills of titles left
// halfway. Nothing on them changes size or place under the pointer.
package poster

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/ghost"
	"luvia/apps/desktop/internal/icons"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/shape"
	"luvia/apps/desktop/internal/shelf"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/locales"
)

const (
	columnGap = 20
	rowGap    = 36
	// widest and narrowest bound a column's width as a window changes.
	widest, narrowest = 230, 150
	columns           = 6
	// Under a cover: a gap, the title's line, a gap and the note's line.
	titleGap, titleLine = 14, 22.5
	noteGap, noteLine   = 2, 19.5
	// updatedLine is a day of update's line, taller for the flame before it.
	updatedLine   = 22.25
	captionHeight = titleGap + titleLine + noteGap + noteLine
	// lookahead is how far outside the window covers are made ready.
	lookahead = 700
)

// Entry is one title of a wall.
type Entry struct {
	source.Card
	// Note is the line under the title. Updated marks it as the day of an
	// update, in the accent with a flame.
	Note    string
	Updated bool
	// Badge is what the cover's corner says, empty for nothing, and Airing
	// puts a drop before it.
	Badge  string
	Airing bool
}

// Key tells an entry from every other.
func (e Entry) Key() source.Ref { return e.Ref }

// Wall draws walls of titles.
type Wall struct {
	Images *media.Loader
	Shelf  *shelf.Shelf
	Open   func(source.Card)
}

// Columns is how many covers go across a width: six in the design's window,
// fewer as it narrows, more only once they would grow past a cover's size.
func Columns(width float32) int {
	n := columns
	for n > 2 && (width-float32(n-1)*columnGap)/float32(n) < narrowest {
		n--
	}
	for (width-float32(n-1)*columnGap)/float32(n) > widest {
		n++
	}
	return n
}

// tracks are a wall's columns across the page, and how wide each is.
func tracks() (count *ui.Memo[int], cell *ui.Memo[float32]) {
	width := design.ContentWidth()
	count = ui.NewMemo(func() int { return Columns(width()) })
	cell = ui.NewMemo(func() float32 {
		n := float32(count.Get())
		return (width() - (n-1)*columnGap) / n
	})
	return count, cell
}

func lay(grid ui.Element, count *ui.Memo[int]) ui.Element {
	return grid.Style(s.Columns(func() s.TrackList { return s.Repeat(count.Get(), s.Fr(1)) }),
		s.GapX(float32(columnGap)), s.GapY(float32(rowGap)))
}

// Ghosts are rows of covers still to come.
func Ghosts(rows int, label func() string) ui.Element {
	count, cell := tracks()
	return ghost.Wait(label, func(t *ghost.Tide) {
		lay(ui.Box(), count).Children(func() {
			ghost.Repeat(func() int { return rows * count.Get() }, func() {
				ui.Column().Style(s.MinWidth(0)).Children(func() {
					t.Shape(shape.Round(design.CardRadius)).Style(s.Width(s.Fill), s.Height(func() s.Length { return s.Px(cell.Get() * 4 / 3) }))
					t.Words(130, titleLine).Style(s.MarginTop(titleGap))
					t.Words(76, noteLine).Style(s.MarginTop(noteGap))
				})
			})
		})
	})
}

// Grid lays entries out as covers of 3:4. word, which may be nil, gives what
// was typed, shown in the accent.
func (w Wall) Grid(entries func() []Entry, word func() string) ui.Element {
	count, cell := tracks()
	return lay(ui.Box().Role(ui.RoleList), count).Children(func() {
		ui.For(entries, Entry.Key, func(e Entry) {
			slot := ui.Box().Role(ui.RoleListItem).Style(s.MinWidth(0),
				s.Height(func() s.Length { return s.Px(cell.Get()*4/3 + e.caption()) }))
			near := slot.InView(ui.InViewOptions{Margin: s.Pad(lookahead, 0)})
			slot.Children(func() {
				ui.Show(near.Get, func() { w.poster(e, cell.Get, word) })
			})
		})
	})
}

func (w Wall) poster(e Entry, width func() float32, word func() string) {
	open := func() { w.Open(e.Card) }
	over, focused := ui.NewSignal(false), ui.NewSignal(false)
	ui.Column().Group().OnHover(over.Set).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(func() s.Length { return s.Px(width() * 4 / 3) }), s.NoShrink(true)).Children(func() {
			Cover{Images: w.Images, URL: e.PosterURL, Light: func() float32 {
				if over.Get() {
					return 1.1
				}
				return 1
			}}.View()
			press := ui.ButtonBase().Label(e.Title).OnClick(open).FocusRing(false).Style(controls.Fill)
			ui.Watch(press.FocusVisible, func(on, _ bool) { focused.Set(on) })
			shape.Paint(press, shape.Round(design.CardRadius), shape.NewTone(func() s.Color {
				if focused.Get() {
					return design.FocusVeil
				}
				return design.Clear
			}, design.Fade(design.Instant)))
			w.badge(e)
			ui.Box().PassThrough(true).Style(controls.Fill, s.Align(s.Center), s.Justify(s.Center),
				appear(func() bool { return over.Get() || focused.Get() })).Children(func() {
				shape.Plain(ui.Box().Style(s.Size(48), s.Align(s.Center), s.Justify(s.Center), s.TextColor(design.PictureInk)),
					shape.Drop(), design.OnPicture).Children(func() { controls.Icon("player-play-filled", 20) })
			})
			w.Mark(e.Ref, e.Title, e.PosterURL, over.Get).
				Style(s.Position(s.Absolute), s.Top(6), s.Right(6))
		})
		// The words under a cover open it too; a keyboard has the cover.
		ui.ButtonBase().TabStop(false).AccessHidden(true).OnClick(open).FocusRing(false).Style(
			s.Direction(s.Vertical), s.Align(s.Start), s.MarginTop(titleGap), s.Width(s.Fill)).Children(func() {
			marked(e.Title, word).Style(design.Body(15, titleLine, design.Semibold), s.TextColor(design.Ink), s.SingleLine(true), s.MaxWidth(s.Fill))
			note(e)
		})
	})
}

// appear fades an element in while on holds.
func appear(on func() bool) s.Attr {
	return ui.LiveOpacity(ui.AnimateTo(func() float32 {
		if on() {
			return 1
		}
		return 0
	}, design.Fade(design.Tone)))
}

func (w Wall) badge(e Entry) {
	kept := ui.NewMemo(func() bool { return w.Shelf.Following(e.Ref) })
	ui.Show(func() bool { return e.Badge != "" || kept.Get() }, func() {
		shape.Plain(ui.Row().PassThrough(true).Style(s.Position(s.Absolute), s.Left(12), s.Top(12), s.Height(24), s.PaddingX(10),
			s.Gap(6), s.Align(s.Center), s.NoWrap(true), design.Body(11, 16.5, design.Semibold), s.TextColor(design.OnPicture)),
			shape.Pill(), design.PictureGlass).Children(func() {
			if e.Airing {
				shape.Plain(ui.Box().Style(s.Size(6), s.NoShrink(true)), shape.Drop(), design.PictureMark)
			}
			if e.Badge != "" {
				ui.Text(e.Badge)
			}
			ui.Show(kept, func() { controls.Icon("bookmark-filled", 12).Style(s.TextColor(design.PictureMark)) })
		})
	})
}

// caption is how tall what stands under the cover is.
func (e Entry) caption() float32 {
	if e.Updated {
		return captionHeight - noteLine + updatedLine
	}
	return captionHeight
}

func note(e Entry) {
	line := design.Body(13, noteLine, design.Regular)
	if !e.Updated {
		ui.Text(e.Note).Style(line, s.MarginTop(noteGap), s.TextColor(design.Ink.Alpha(0.65)), s.SingleLine(true), s.MaxWidth(s.Fill))
		return
	}
	ui.Row().Style(line, s.MarginTop(noteGap), s.Gap(6), s.Align(s.Center), s.TextColor(design.Accent), design.Digits).Children(func() {
		controls.Icon("flame", 14)
		ui.Text(e.Note).Style(s.SingleLine(true))
	})
}

// accent colors the words that were typed.
var accent = s.TextColor(design.Accent)

// marked is a title with what was typed in the accent.
func marked(title string, word func() string) ui.Element {
	if word == nil {
		return ui.Text(title)
	}
	return ui.Spans(func() []ui.Span {
		var out []ui.Span
		w, rest := strings.TrimSpace(word()), title
		for w != "" {
			before, after, found := strings.Cut(rest, w)
			if !found {
				break
			}
			if before != "" {
				out = append(out, ui.Span{Text: before})
			}
			out = append(out, ui.Span{Text: w, Style: accent})
			rest = after
		}
		return append(out, ui.Span{Text: rest})
	})
}

// Mark is the followed mark, shared by covers, rows and lists. It shows while
// the pointer is over what it belongs to, as shown tells, or the keyboard is on
// it; a nil shown leaves it there.
func (w Wall) Mark(ref source.Ref, title, posterURL string, shown func() bool) ui.Element {
	on := ui.NewMemo(func() bool { return w.Shelf.Following(ref) })
	label := func() string {
		m := locales.In(ui.Current().Locale())
		if on.Get() {
			return m.Unfollow()
		}
		return m.Follow()
	}
	b := ui.ButtonBase().Label(label).Tooltip(label).OnClick(func() { w.Shelf.Toggle(ref, title, posterURL) }).
		Style(s.Size(40), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.TextColor(func() s.Color {
				if on.Get() {
					return design.PictureMarkOn
				}
				return design.OnPicture
			}), s.Pressed(s.Scale(0.8)), ui.Animate(&ui.Transition{Animation: design.Water, Pose: true}))
	if shown != nil {
		b.Style(appear(func() bool { return shown() || b.FocusVisible() }))
	}
	fill := func(rest, kept s.Color) func() s.Color {
		return func() s.Color {
			if on.Get() {
				return kept
			}
			return rest
		}
	}
	controls.Surface(b, shape.Drop(), fill(design.PictureGlass, design.PictureMark), fill(design.PictureInk, design.PictureMark), design.Fade(design.Tone))
	return b.Children(func() {
		ui.DynamicOn(on.Get, func(on bool) {
			name := "bookmark"
			if on {
				name = "bookmark-filled"
			}
			controls.Pop(ui.Icon(icons.Parse(name)).Style(s.Size(18)), 0.3)
		})
	})
}
