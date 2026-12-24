package picker

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/shape"
)

// RowHeight is that of one row.
const RowHeight = 44

// Row is one video as its name, what cut of the episode it is and how long it
// runs.
type Row struct {
	State func() State
	// Name is what assistive technology reads, Tip the longer description.
	Name, Tip func() string
	// Title makes the words of the row.
	Title func()
	// Kind and Time stand at the right, left out while empty.
	Kind, Time func() string
	Pick       func()
}

// View makes the row. Rows reach 12 past their column, where their words stand.
func (w Row) View() ui.Element {
	is := func(want State) func() bool { return func() bool { return w.State() == want } }
	b := ui.ButtonBase().Label(w.Name).Tooltip(w.Tip).OnClick(w.Pick).Disabled(is(Missing)).Style(
		s.Height(RowHeight), s.PaddingX(12), s.Gap(12), s.Align(s.Center), s.NoShrink(true), s.Dynamic(func() s.Attr {
			switch w.State() {
			case Here:
				return s.Of(design.Body(15, 22.5, design.Semibold), s.TextColor(design.Accent))
			case Seen:
				return s.Of(design.Body(15, 22.5, design.Regular), s.TextColor(design.Ink.Alpha(0.6)))
			case Missing:
				return s.Of(design.Body(15, 22.5, design.Regular), s.TextColor(design.Ink.Alpha(0.4)))
			default:
				return s.Of(design.Body(15, 22.5, design.Regular), s.TextColor(design.Ink))
			}
		}))
	ui.Watch(is(Here), func(on, _ bool) {
		if on {
			b.Current(ui.CurrentItem)
		} else {
			b.Current(0)
		}
	})
	controls.Surface(b, shape.Round(21, 18, 20, 19), func() s.Color {
		if w.State() == Here {
			return design.Veil
		}
		return design.Clear
	}, controls.Always(design.VeilStrong), design.Fade(design.Quick))
	return b.Children(func() {
		ui.Row().Style(s.Width(16), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Show(is(Here), func() { shape.Alive(ui.Box().Style(s.Size(12)), design.Accent) })
			ui.Show(is(Seen), func() { controls.Icon("check", 14) })
		})
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip), s.NoWrap(true)).Children(w.Title)
		aside := func(text func() string) {
			ui.Show(func() bool { return text != nil && text() != "" }, func() {
				ui.Text(text).Style(design.Body(13, 19.5, design.Regular), design.Digits, s.TextColor(design.Ink.Alpha(0.65)), s.NoShrink(true))
			})
		}
		aside(w.Kind)
		aside(w.Time)
	})
}
