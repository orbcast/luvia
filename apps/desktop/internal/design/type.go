package design

import (
	_ "embed"
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The type families. Chinese falls back to the system's own face, PingFang SC
// on macOS and Microsoft YaHei on Windows. Both are SIL OFL 1.1 (fonts/OFL.txt).
const (
	Display = "Red Hat Display Variable"
	Text    = "Red Hat Text Variable"
)

//go:embed fonts/red-hat-display.ttf
var displayFont []byte

//go:embed fonts/red-hat-text.ttf
var textFont []byte

// RegisterFonts makes the families known, before the first window opens.
func RegisterFonts() error {
	for name, data := range map[string][]byte{Display: displayFont, Text: textFont} {
		if err := ui.RegisterFont(data, name); err != nil {
			return fmt.Errorf("font %s: %w", name, err)
		}
	}
	return nil
}

// Weights the design uses.
const (
	Regular  = s.Weight(400)
	Medium   = s.Weight(500)
	Semibold = s.Weight(600)
	Bold     = s.Weight(700)
)

// Body is text of the Text family: its size, its line height in logical pixels
// and its weight.
func Body(size, line float32, weight s.Weight) s.Attr {
	return s.Of(s.Font(Text), s.FontSize(size), s.FixedLineHeight(line), s.FontWeight(weight))
}

// Title is text of the Display family.
func Title(size, line float32, weight s.Weight) s.Attr {
	return s.Of(s.Font(Display), s.FontSize(size), s.FixedLineHeight(line), s.FontWeight(weight))
}

// Tight is the letter spacing of the largest titles, a fortieth of their size.
func Tight(size float32) s.Attr { return s.LetterSpacing(-0.025 * size) }

// Digits keeps figures in columns.
var Digits = s.FontFeatures("tnum")

// Tooltip is a control's name beside the pointer.
var Tooltip = s.Of(Body(12, 18, Medium), s.Padding(5, 10), s.Radius(9), s.Background(Tip),
	s.TextColor(Ink), s.BorderWidth(0))
