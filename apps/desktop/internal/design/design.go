// Package design holds the tokens DESIGN.md defines for the desktop app: its
// palette, type, geometry and motion. Every page and control draws from here.
package design

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The palette. Each color is a light and a dark one, chosen as it paints, so a
// style or a drawing holding it follows the theme without a binding.
var (
	// Ground is the page without a picture, Panel the tone step for tiles
	// whose artwork has not arrived.
	Ground = s.LightDark(s.Hex("#f2f4f7"), s.Hex("#08090b"))
	Panel  = s.LightDark(s.Hex("#dfe3e9"), s.Hex("#17191d"))
	// Ink is text and solid shapes at full strength; InkOn is what reads on
	// a shape filled with Ink.
	Ink   = s.LightDark(s.Hex("#111418"), s.Hex("#f5f7f8"))
	InkOn = s.LightDark(s.Hex("#f5f7f8"), s.Hex("#08090b"))
	// Accent marks what the viewer chose or has watched; AccentOn reads on it.
	Accent   = s.LightDark(s.Hex("#1766b8"), s.Hex("#7cc4ff"))
	AccentOn = s.LightDark(s.Hex("#f5f9ff"), s.Hex("#06131f"))
	// Mark is the brand drop's blue on a pale shape.
	Mark = s.LightDark(s.Hex("#7cc4ff"), s.Hex("#2f7de0"))
	// Danger is the close button under the pointer.
	Danger = s.LightDark(s.Hex("#e5484d"), s.Hex("#e5484d"))
	// Veil and VeilStrong are fills over a dyed page, one alpha per level.
	Veil       = s.LightDark(s.RGBA(17, 20, 24, 0.07), s.RGBA(255, 255, 255, 0.08))
	VeilStrong = s.LightDark(s.RGBA(17, 20, 24, 0.13), s.RGBA(255, 255, 255, 0.16))
	// FocusVeil is the tone of a control the keyboard focus rests on: the
	// design draws no focus outlines.
	FocusVeil = s.LightDark(s.RGBA(17, 20, 24, 0.18), s.RGBA(255, 255, 255, 0.18))
	// Glass is the pane over a picture, its backdrop blurred.
	Glass = s.LightDark(s.RGBA(248, 250, 252, 0.72), s.RGBA(12, 14, 17, 0.62))
	// Sheet is the player's pane of episodes, and Tip a control's name beside
	// the pointer.
	Sheet = s.LightDark(s.RGBA(248, 250, 252, 0.82), s.RGBA(8, 9, 11, 0.75))
	Tip   = s.LightDark(s.Hex("#ffffff"), s.Hex("#23262b"))
	// Wash pushes a full-window still back under the copy lying on it.
	Wash = s.LightDark(s.Hex("#f2f4f7"), s.Hex("#000000"))
	// Lift is the shadow under an open pane.
	Lift = s.LightDark(s.RGBA(17, 20, 24, 0.28), s.RGBA(0, 0, 0, 0.75))
)

// Colors on a picture, the same in both themes: a still is dark whatever the
// window around it looks like.
var (
	OnPicture     = s.Hex("#f5f7f8")
	PictureGlass  = s.RGBA(12, 14, 17, 0.62)
	PictureInk    = s.Hex("#08090b")
	PictureMark   = s.Hex("#7cc4ff")
	PictureMarkOn = s.Hex("#06131f")
	Shade         = s.RGB(0, 0, 0)
	Shine         = s.RGB(255, 255, 255)
	PictureText   = s.RGBA(0, 0, 0, 0.55)
	Clear         = s.Transparent
	// Intro is the ground of the play intro's own frames.
	Intro = s.Hex("#0b0a0f")
)

// Geometry in logical pixels.
const (
	// WindowWidth and WindowHeight are the size a first launch opens at, the
	// one the design is drawn for.
	WindowWidth  = 1440
	WindowHeight = 900
	MinWidth     = 400
	MinHeight    = 400

	Gutter       = 64
	NarrowGutter = 20
	// Compact and Narrow are the window widths under which pages first give
	// up columns, then stack.
	Compact = 1180
	Narrow  = 760

	CardRadius = 14
	PageTop    = 112
	PageFoot   = 96

	NavTop = 20
	// NavScrolled is how far a page scrolls before the navigation gains its
	// glass.
	NavScrolled = 60
	// NavUnderButtons is the window width under which the navigation no
	// longer fits beside the window's buttons.
	NavUnderButtons = 560
	// TitleStrip is how much of the top drags the window.
	TitleStrip = 40
)

// Blur is a backdrop blur's standard deviation.
const (
	BlurSheet = 64
	BlurPane  = 40
	BlurBar   = 24
)

// MaxImageUpscale is the highest logical-pixel magnification allowed before a
// picture is treated as low-resolution and drawn softly blurred. At 2.2x, 1080p
// backdrops stay sharp on 4K (100%/125%) and ultrawide displays, and 720p stays
// sharp on 1080p/2K, while genuinely small thumbnails and portrait fallbacks
// still soften.
const MaxImageUpscale float32 = 2.2

// PageGutter is the margin at a window width.
func PageGutter(width float32) float32 {
	switch {
	case width < Narrow:
		return NarrowGutter
	case width < Compact:
		return 40
	default:
		return Gutter
	}
}

// Themes are the window's light and dark themes. The app's own colors come from
// the palette above; these dress what MyGo draws itself: tooltips, carets and
// selections.
func Themes() (light, dark *ui.Theme) {
	return theme(ui.LightTheme(), false), theme(ui.DarkTheme(), true)
}

func theme(base *ui.Theme, dark bool) *ui.Theme {
	pick := func(c s.Color) s.Color {
		l, d, ok := c.Pair()
		switch {
		case !ok:
			return c
		case dark:
			return d
		default:
			return l
		}
	}
	t := base.WithAccent(pick(Accent))
	t.Background, t.Surface, t.SurfaceHover = pick(Ground), pick(Panel), pick(VeilStrong)
	t.Text, t.TextMuted, t.AccentText = pick(Ink), pick(Ink).Alpha(0.7), pick(AccentOn)
	t.Font, t.FontSize = Text, 16
	return t
}

// ContentWidth is the width between a page's gutters. Call it in a view.
func ContentWidth() func() float32 {
	size := ui.Current().Size()
	return func() float32 {
		w := size.Get().Width
		return max(w-2*PageGutter(w), 1)
	}
}
