package media

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func solidImage(w, h int, fill color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, fill)
		}
	}
	return img
}

func fillRect(img *image.RGBA, x0, y0, x1, y1 int, fill color.RGBA) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			img.SetRGBA(x, y, fill)
		}
	}
}

func TestCropSolidBlackBarsPillarbox(t *testing.T) {
	img := solidImage(200, 300, color.RGBA{R: 0, G: 0, B: 0, A: 255})
	fillRect(img, 20, 0, 180, 300, color.RGBA{R: 220, G: 200, B: 180, A: 255})

	out, ok := cropSolidBlackBars(img)
	if !ok {
		t.Fatal("expected pillarbox bars to be trimmed")
	}
	if out.Bounds().Dx() != 160 || out.Bounds().Dy() != 300 {
		t.Fatalf("got bounds %v, want 160x300", out.Bounds())
	}
}

func TestCropSolidBlackBarsPillarboxWithFooterMark(t *testing.T) {
	// Reproduces posters like Carré Blanc where pure-black sidebars have a
	// small white studio/copyright line overlapping ~6% of the height near the
	// bottom edge.
	img := solidImage(200, 300, color.RGBA{R: 0, G: 0, B: 0, A: 255})
	fillRect(img, 20, 0, 180, 300, color.RGBA{R: 220, G: 200, B: 180, A: 255})
	fillRect(img, 0, 270, 200, 286, color.RGBA{R: 230, G: 230, B: 230, A: 255})

	out, ok := cropSolidBlackBars(img)
	if !ok {
		t.Fatal("expected pillarbox bars with small footer mark to be trimmed")
	}
	if out.Bounds().Dx() != 160 || out.Bounds().Dy() != 300 {
		t.Fatalf("got bounds %v, want 160x300", out.Bounds())
	}
}

func TestCropSolidBlackBarsLetterbox(t *testing.T) {
	img := solidImage(200, 300, color.RGBA{R: 8, G: 8, B: 10, A: 255})
	fillRect(img, 0, 30, 200, 270, color.RGBA{R: 120, G: 160, B: 200, A: 255})

	out, ok := cropSolidBlackBars(img)
	if !ok {
		t.Fatal("expected letterbox bars to be trimmed")
	}
	if out.Bounds().Dx() != 200 || out.Bounds().Dy() != 240 {
		t.Fatalf("got bounds %v, want 200x240", out.Bounds())
	}
}

func TestCropSolidBlackBarsSkipsSingleDarkEdge(t *testing.T) {
	img := solidImage(200, 300, color.RGBA{R: 200, G: 180, B: 160, A: 255})
	fillRect(img, 0, 0, 24, 300, color.RGBA{R: 0, G: 0, B: 0, A: 255})

	if _, ok := cropSolidBlackBars(img); ok {
		t.Fatal("expected single dark edge to be preserved")
	}
}

func TestCropSolidBlackBarsSkipsNormalPoster(t *testing.T) {
	img := solidImage(200, 300, color.RGBA{R: 140, G: 90, B: 60, A: 255})

	if _, ok := cropSolidBlackBars(img); ok {
		t.Fatal("expected normal poster to remain untouched")
	}
}

func TestCropSolidBlackBarsSkipsAllBlackImage(t *testing.T) {
	img := solidImage(200, 300, color.RGBA{R: 0, G: 0, B: 0, A: 255})

	if _, ok := cropSolidBlackBars(img); ok {
		t.Fatal("expected all-black image not to be trimmed away")
	}
}

func TestLoaderTrimsBakedInPillarbox(t *testing.T) {
	img := solidImage(200, 300, color.RGBA{R: 0, G: 0, B: 0, A: 255})
	fillRect(img, 20, 0, 180, 300, color.RGBA{R: 240, G: 240, B: 240, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(buf.Bytes())
	}))
	defer srv.Close()

	done := make(chan struct{}, 1)
	loader := New(t.TempDir(), Options{Client: srv.Client()})
	loader.SetRunner(func(fn func()) {
		fn()
		select {
		case done <- struct{}{}:
		default:
		}
	})

	url := srv.URL + "/carre-blanc.png"
	if bmp := loader.Cover(url); bmp != nil {
		t.Fatal("expected nil bitmap before download completes")
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for artwork decode")
	}
	bmp := loader.Cover(url)
	if bmp == nil {
		t.Fatal("expected decoded bitmap after download")
	}
	w, h := bmp.Size()
	if w != 160 || h != 300 {
		t.Fatalf("got decoded bitmap size %dx%d, want 160x300", w, h)
	}
}

func TestOrientImageRotates90CW(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 2))
	img.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	out := orientImage(img, 6)
	if out.Bounds().Dx() != 2 || out.Bounds().Dy() != 4 {
		t.Fatalf("oriented size = %dx%d, want 2x4", out.Bounds().Dx(), out.Bounds().Dy())
	}
	r, _, _, a := out.At(1, 0).RGBA()
	if r>>8 < 250 || a>>8 < 250 {
		t.Fatalf("expected rotated corner pixel at (1,0), got r=%d a=%d", r>>8, a>>8)
	}
}

func TestExifOrientationJPEG(t *testing.T) {
	// Minimal JPEG header with APP1 Exif (little-endian TIFF, Orientation = 6).
	tiff := []byte{
		'I', 'I', 0x2a, 0x00, 0x08, 0x00, 0x00, 0x00, // TIFF header, IFD at 8
		0x01, 0x00, // 1 entry
		0x12, 0x01, 0x03, 0x00, 0x01, 0x00, 0x00, 0x00, 0x06, 0x00, 0x00, 0x00, // Orientation = 6
	}
	exif := append([]byte("Exif\x00\x00"), tiff...)
	segLen := len(exif) + 2
	jpg := []byte{0xff, 0xd8, 0xff, 0xe1, byte(segLen >> 8), byte(segLen)}
	jpg = append(jpg, exif...)
	jpg = append(jpg, 0xff, 0xda, 0x00, 0x02)
	if got := exifOrientationJPEG(jpg); got != 6 {
		t.Fatalf("exifOrientationJPEG = %d, want 6", got)
	}
	if got := exifOrientationJPEG([]byte("not a jpeg")); got != 0 {
		t.Fatalf("exifOrientationJPEG(non-jpeg) = %d, want 0", got)
	}
}
