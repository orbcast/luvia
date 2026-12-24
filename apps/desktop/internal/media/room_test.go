package media

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func flat(c color.Color) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	return img
}

// luminance is WCAG's relative luminance.
func luminance(t *testing.T, r, g, b uint8) float64 {
	t.Helper()
	l := func(v uint8) float64 {
		c := float64(v) / 255
		if c <= 0.04045 {
			return c / 12.92
		}
		return ((c + 0.055) / 1.055) * ((c + 0.055) / 1.055)
	}
	return 0.2126*l(r) + 0.7152*l(g) + 0.0722*l(b)
}

func TestRoomKeepsTextReadableOverAnyPicture(t *testing.T) {
	for name, c := range map[string]color.Color{
		"white": color.White, "black": color.Black, "red": color.RGBA{255, 0, 0, 255},
		"yellow": color.RGBA{255, 240, 0, 255}, "blue": color.RGBA{0, 60, 255, 255},
	} {
		room := RoomOf(flat(c))
		dark := luminance(t, room.Dark.R, room.Dark.G, room.Dark.B)
		light := luminance(t, room.Light.R, room.Light.G, room.Light.B)
		// White text on the dark room and black on the light one, both well
		// past the 4.5 a small text asks for, with room for the quiet alphas.
		if ratio := 1.05 / (dark + 0.05); ratio < 12 {
			t.Errorf("%s: dark room %+v only reaches %.1f", name, room.Dark, ratio)
		}
		if ratio := (light + 0.05) / 0.05; ratio < 12 {
			t.Errorf("%s: light room %+v only reaches %.1f", name, room.Light, ratio)
		}
	}
}

func TestRoomTakesThePicturesHue(t *testing.T) {
	blue, red := RoomOf(flat(color.RGBA{20, 60, 200, 255})).Dark, RoomOf(flat(color.RGBA{200, 40, 30, 255})).Dark
	if blue.B <= blue.R || red.R <= red.B {
		t.Fatalf("blue picture gave %+v, red gave %+v", blue, red)
	}
	if RoomOf(image.NewRGBA(image.Rectangle{})) != (Room{}) {
		t.Fatal("an empty picture has a color")
	}
}
