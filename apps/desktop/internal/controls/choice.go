package controls

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// WordChoice is a WordSwitch while its words stand on one line of Room, and a
// WordMenu once they would not.
type WordChoice[T comparable] struct {
	WordSwitch[T]
	Room func() float32
	// FromLeft opens the menu from its left end.
	FromLeft bool
}

// View makes the switch or the menu over words, which may change.
func (w WordChoice[T]) View(words func() []Word[T]) ui.Element {
	c := ui.Current()
	natural := ui.NewMemo(func() float32 {
		width := float32(0)
		for _, x := range words() {
			width += c.ShapeText(x.Name, s.Of(w.Size.text, s.NoWrap(true)), 0).Width + 2*w.Size.pad + wordGap
		}
		return width - wordGap
	})
	return ui.Row().Style(s.Align(s.Center), s.MinWidth(0)).Children(func() {
		ui.Show(func() bool { return natural.Get() <= w.Room() }, func() { w.WordSwitch.View(words) }, func() {
			WordMenu[T]{Label: func() string { return w.Label }, Value: w.Value, Choose: w.Choose,
				FromLeft: w.FromLeft, Small: w.Size == Small, Options: func() []Option[T] {
					var out []Option[T]
					for _, x := range words() {
						out = append(out, Option[T]{Value: x.Value, Label: x.Name})
					}
					return out
				}}.View()
		})
	})
}
