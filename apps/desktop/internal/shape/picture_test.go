package shape

import (
	"image"
	"image/color"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
)

func plain(t *testing.T, w, h int, c color.RGBA) *ui.Bitmap {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	return ui.NewBitmap(img)
}

func TestCoverKeepsProportions(t *testing.T) {
	b := plain(t, 200, 100, color.RGBA{A: 255})
	for _, tc := range []struct {
		box        ui.Rect
		x, y       float32
		wantedPart ui.Rect
	}{
		{ui.Rect{W: 50, H: 50}, 0.5, 0.5, ui.Rect{X: 50, W: 100, H: 100}},
		{ui.Rect{W: 50, H: 50}, 0, 0.5, ui.Rect{W: 100, H: 100}},
		{ui.Rect{W: 400, H: 100}, 0.5, 1, ui.Rect{Y: 50, W: 200, H: 50}},
		{ui.Rect{}, 0.5, 0.5, ui.Rect{}},
	} {
		if got := Cover(b, tc.box, tc.x, tc.y); got != tc.wantedPart {
			t.Errorf("Cover(%v, %v, %v) = %v, want %v", tc.box, tc.x, tc.y, got, tc.wantedPart)
		}
	}
}

// TestCardHasNoSeams covers a card between two pixels, as a bottom-aligned row
// leaves it: the parts it is drawn in must meet without a line showing through.
func TestCardHasNoSeams(t *testing.T) {
	pic := plain(t, 90, 120, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	for _, off := range []float32{0, 0.25, 0.266, 0.5, 0.75} {
		tt := ui.NewTester(func() {
			ui.Box().Style(s.Width(200), s.Height(200), s.Background(s.RGB(0, 0, 0))).
				Draw(func(p *ui.Painter, _ ui.Rect) { Card(p, pic, ui.Rect{X: 20 + off, Y: 20 + off, W: 90, H: 120}, 14) })
		}, 200, 200)
		tt.Frame()
		shot := tt.Image()
		k := shot.Bounds().Dx() / 200
		for y := 22 * k; y < 138*k; y++ {
			for _, x := range []int{26, 30, 65, 100} {
				if x != 65 && (y < 32*k || y > 128*k) {
					continue // on the curve itself
				}
				if r, _, _, _ := shot.At(x*k, y).RGBA(); r>>8 < 250 {
					t.Fatalf("offset %v: a line shows at %d,%d (%d)", off, x, y/k, r>>8)
				}
			}
		}
		for x := 22 * k; x < 108*k; x++ {
			if r, _, _, _ := shot.At(x, 60*k).RGBA(); r>>8 < 250 {
				t.Fatalf("offset %v: a line shows at %d,60", off, x/k)
			}
		}
		if r, _, _, _ := shot.At(21*k, 21*k).RGBA(); r>>8 > 60 {
			t.Fatalf("offset %v: the corner is not cut", off)
		}
		tt.Close()
	}
}

func TestLowResAndPick(t *testing.T) {
	cases := []struct {
		name string
		w, h int
		box  ui.Rect
		want bool
	}{
		{"1080p backdrop in 1440x900", 1920, 1080, ui.Rect{W: 1440, H: 900}, false},
		{"720p backdrop in 1440x900", 1280, 720, ui.Rect{W: 1440, H: 900}, false},
		{"720p backdrop in 1080p hero", 1280, 720, ui.Rect{W: 1952, H: 1112}, false},
		{"720p backdrop in 2K hero", 1280, 720, ui.Rect{W: 2592, H: 1472}, false},
		{"1080p backdrop in 4K 125% hero", 1920, 1080, ui.Rect{W: 3104, H: 1760}, false},
		{"1080p backdrop in 4K 100% hero", 1920, 1080, ui.Rect{W: 3872, H: 2192}, false},
		{"1080p backdrop in ultrawide hero", 1920, 1080, ui.Rect{W: 3472, H: 1472}, false},
		{"4K backdrop in 4K 100% hero", 3840, 2160, ui.Rect{W: 3872, H: 2192}, false},
		{"720p backdrop in 4K 100% hero", 1280, 720, ui.Rect{W: 3872, H: 2192}, true},
		{"exact threshold 2.2x", 200, 300, ui.Rect{W: 440, H: 660}, false},
		{"just over threshold", 199, 300, ui.Rect{W: 440, H: 660}, true},
		{"480p backdrop in 1080p", 854, 480, ui.Rect{W: 1920, H: 1080}, true},
		{"600x900 portrait fallback in hero", 600, 900, ui.Rect{W: 1472, H: 932}, true},
		{"300x400 poster in 200x267 card", 300, 400, ui.Rect{W: 200, H: 267}, false},
		{"120x160 poster in 200x267 card", 120, 160, ui.Rect{W: 200, H: 267}, false},
		{"zero box", 10, 10, ui.Rect{}, false},
	}
	for _, tc := range cases {
		sharp := plain(t, tc.w, tc.h, color.RGBA{R: 255, A: 255})
		blurred := plain(t, 4, 4, color.RGBA{B: 255, A: 255})
		if got := LowRes(sharp, tc.box); got != tc.want {
			t.Errorf("%s: LowRes = %v, want %v (MaxImageUpscale=%v)", tc.name, got, tc.want, design.MaxImageUpscale)
		}
		wantPic := sharp
		if tc.want {
			wantPic = blurred
		}
		if got := Pick(sharp, blurred, tc.box); got != wantPic {
			t.Errorf("%s: Pick chose unexpected bitmap", tc.name)
		}
		if got := Pick(sharp, nil, tc.box); got != sharp {
			t.Errorf("%s: Pick without blurred copy must fall back to sharp", tc.name)
		}
	}
	if LowRes(nil, ui.Rect{W: 100, H: 100}) {
		t.Error("LowRes(nil) must be false")
	}
}

func TestFillCardAndDimCardRespectRoundedCorners(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(100), s.Height(100), s.Background(s.RGB(0, 0, 0))).
			Draw(func(p *ui.Painter, _ ui.Rect) {
				FillCard(p, ui.Rect{X: 10, Y: 10, W: 80, H: 80}, 14, s.RGB(255, 255, 255))
				DimCard(p, ui.Rect{X: 10, Y: 10, W: 80, H: 80}, 14, 0.5)
			})
	}, 100, 100)
	defer tt.Close()
	tt.Frame()
	shot := tt.Image()
	k := shot.Bounds().Dx() / 100
	mid, _, _, _ := shot.At(50*k, 50*k).RGBA()
	if mid>>8 < 100 || mid>>8 > 160 {
		t.Fatalf("dimmed card center = %d, want ~128", mid>>8)
	}
	corner, _, _, _ := shot.At(11*k, 11*k).RGBA()
	if corner>>8 > 30 {
		t.Fatalf("expected rounded corner to stay dark, got %d", corner>>8)
	}
}

func TestShineAndShineCardRespectRoundedCorners(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(100), s.Height(100), s.Background(s.RGB(0, 0, 0))).
			Draw(func(p *ui.Painter, _ ui.Rect) {
				FillCard(p, ui.Rect{X: 10, Y: 10, W: 80, H: 80}, 14, s.RGB(100, 100, 100))
				ShineCard(p, ui.Rect{X: 10, Y: 10, W: 80, H: 80}, 14, 1.2)
				ShineCard(p, ui.Rect{X: 10, Y: 10, W: 80, H: 80}, 14, 1.0)
				Shine(p, Round(14), ui.Rect{X: 10, Y: 10, W: 80, H: 80}, 1.0)
			})
	}, 100, 100)
	defer tt.Close()
	tt.Frame()
	shot := tt.Image()
	k := shot.Bounds().Dx() / 100
	mid, _, _, _ := shot.At(50*k, 50*k).RGBA()
	if mid>>8 < 120 || mid>>8 > 145 {
		t.Fatalf("shined card center = %d, want ~131", mid>>8)
	}
	corner, _, _, _ := shot.At(11*k, 11*k).RGBA()
	if corner>>8 > 30 {
		t.Fatalf("expected rounded corner to stay dark, got %d", corner>>8)
	}
}
