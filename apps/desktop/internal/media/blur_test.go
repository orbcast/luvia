package media

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBlurImageDownscalesAndSmoothsSharpEdge(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for y := range 100 {
		for x := range 200 {
			c := color.RGBA{R: 0, G: 0, B: 0, A: 255}
			if x >= 100 {
				c = color.RGBA{R: 255, G: 255, B: 255, A: 255}
			}
			img.SetRGBA(x, y, c)
		}
	}

	small := downsampleForBlur(img, blurMaxSide)
	if small == nil {
		t.Fatal("expected downsampled image")
	}
	if w, h := small.Bounds().Dx(), small.Bounds().Dy(); w != blurMaxSide || h != blurMaxSide/2 {
		t.Fatalf("downsampled size = %dx%d, want %dx%d", w, h, blurMaxSide, blurMaxSide/2)
	}

	out := boxBlurRGBA(small, blurRadius, blurPasses)
	midY := out.Bounds().Dy() / 2
	midX := out.Bounds().Dx() / 2
	// Pixels well away from the split should remain dark on the left and bright
	// on the right, while pixels adjacent to the split must blend smoothly.
	leftFar := out.RGBAAt(2, midY).R
	leftNear := out.RGBAAt(midX-2, midY).R
	rightNear := out.RGBAAt(midX+1, midY).R
	rightFar := out.RGBAAt(out.Bounds().Dx()-3, midY).R
	if leftFar >= 10 || rightFar <= 245 {
		t.Fatalf("expected far sides preserved, got left=%d right=%d", leftFar, rightFar)
	}
	if leftNear <= 20 || leftNear >= 140 {
		t.Fatalf("expected left side near edge to be blurred, got %d", leftNear)
	}
	if rightNear <= 115 || rightNear >= 235 {
		t.Fatalf("expected right side near edge to be blurred, got %d", rightNear)
	}
	if !(leftFar < leftNear && leftNear < rightNear && rightNear < rightFar) {
		t.Fatalf("expected smooth ramp across split, got %d, %d, %d, %d", leftFar, leftNear, rightNear, rightFar)
	}
}

func TestBlurImageClampsEdges(t *testing.T) {
	red := color.RGBA{R: 220, G: 40, B: 60, A: 255}
	img := solidImage(80, 120, red)
	small := downsampleForBlur(img, blurMaxSide)
	out := boxBlurRGBA(small, blurRadius, blurPasses)

	w, h := out.Bounds().Dx(), out.Bounds().Dy()
	for _, pt := range []image.Point{{0, 0}, {w - 1, 0}, {0, h - 1}, {w - 1, h - 1}} {
		if got := out.RGBAAt(pt.X, pt.Y); got != red {
			t.Fatalf("corner %v = %v, want %v (edge must not darken or fade)", pt, got, red)
		}
	}
}

func TestBlurImageEmptyBounds(t *testing.T) {
	if got := blurImage(image.NewRGBA(image.Rect(0, 0, 0, 0))); got != nil {
		t.Fatalf("expected nil bitmap for empty image, got %v", got)
	}
}

func TestLoaderProvidesBlurredArtwork(t *testing.T) {
	img := solidImage(120, 160, color.RGBA{R: 20, G: 80, B: 200, A: 255})
	fillRect(img, 0, 0, 60, 160, color.RGBA{R: 240, G: 200, B: 60, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(buf.Bytes())
	}))
	defer srv.Close()

	loader, changed := newLoader(t, t.TempDir(), srv.Client())
	url := srv.URL + "/poster.png"
	loader.CoverArt(url)
	wait(t, changed)

	art := loader.CoverArt(url)
	if art.Sharp == nil || art.Blurred == nil {
		t.Fatalf("expected both sharp and blurred bitmaps, got %+v", art)
	}
	if art.Sharp != loader.Cover(url) {
		t.Fatal("CoverArt.Sharp must match Cover")
	}
	if w, h := art.Blurred.Size(); w > blurMaxSide || h > blurMaxSide || w <= 0 || h <= 0 {
		t.Fatalf("unexpected blurred size %dx%d", w, h)
	}
	if art.Blurred == art.Sharp {
		t.Fatal("blurred bitmap must be distinct from sharp bitmap")
	}

	loader.BackdropArt(url)
	wait(t, changed)
	back := loader.BackdropArt(url)
	if back.Sharp == nil || back.Blurred == nil {
		t.Fatalf("expected both sharp and blurred backdrop bitmaps, got %+v", back)
	}
	if back.Sharp != loader.Backdrop(url) {
		t.Fatal("BackdropArt.Sharp must match Backdrop")
	}
}

func TestBlurImageAfterBlackBarTrim(t *testing.T) {
	img := solidImage(200, 300, color.RGBA{R: 0, G: 0, B: 0, A: 255})
	white := color.RGBA{R: 240, G: 240, B: 240, A: 255}
	fillRect(img, 30, 0, 170, 300, white)

	cropped, ok := cropSolidBlackBars(img)
	if !ok {
		t.Fatal("expected pillarbox bars to be trimmed")
	}
	small := downsampleForBlur(cropped, blurMaxSide)
	out := boxBlurRGBA(small, blurRadius, blurPasses)
	// After trimming black bars, every pixel of the blurred image must stay white.
	if got := out.RGBAAt(0, out.Bounds().Dy()/2); got != white {
		t.Fatalf("blurred edge = %v, want %v (bars must not bleed into blur)", got, white)
	}
}
