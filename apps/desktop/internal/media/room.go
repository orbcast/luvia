package media

import (
	"image"
	"math"

	s "github.com/egoist/mygo/style"
)

// A page takes the hue of the picture in focus as one flat color, dark enough
// in the dark theme and pale enough in the light one that its text reads at
// every alpha the design uses. Only the hue, and a little of its strength, come
// from the picture; the lightness is fixed.
const (
	darkRoom, lightRoom = 0.195, 0.945
	roomStrength        = 0.6
	leastRoom, mostRoom = 0.008, 0.056
	lightShare          = 0.45
	roomSamples         = 48
)

// Room is a page color drawn from a picture, for either theme. The zero Room is
// that of no picture. It is not a themed color (style.LightDark): a program has
// room for a couple of hundred of those, and a library has more pictures.
type Room struct{ Light, Dark s.Color }

// RoomOf reads the page color of a picture: its average hue.
func RoomOf(img image.Image) Room {
	box := img.Bounds()
	if box.Empty() {
		return Room{}
	}
	var a, b, n float64
	for y := range roomSamples {
		for x := range roomSamples {
			r, g, bl, _ := img.At(box.Min.X+(2*x+1)*box.Dx()/(2*roomSamples),
				box.Min.Y+(2*y+1)*box.Dy()/(2*roomSamples)).RGBA()
			oa, ob := oklab(float64(r)/0xffff, float64(g)/0xffff, float64(bl)/0xffff)
			a, b, n = a+oa, b+ob, n+1
		}
	}
	a, b = a/n, b/n
	hue := float32(math.Mod(math.Atan2(b, a)*180/math.Pi+360, 360))
	chroma := float32(min(max(math.Hypot(a, b)*roomStrength, leastRoom), mostRoom))
	return Room{Light: s.Oklch(lightRoom, chroma*lightShare, hue), Dark: s.Oklch(darkRoom, chroma, hue)}
}

// oklab returns the two color axes of an sRGB color in Oklab.
func oklab(r, g, b float64) (oa, ob float64) {
	linear := func(c float64) float64 {
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	r, g, b = linear(r), linear(g), linear(b)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	t := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return 1.9779984951*l - 2.4285922050*m + 0.4505937099*t,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*t
}
