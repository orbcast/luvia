package poster

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/media"
)

func splitPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{R: 0, G: 0, B: 0, A: 255}
			if x >= w/2 {
				c = color.RGBA{R: 255, G: 255, B: 255, A: 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func renderCover(t *testing.T, w, h int) (leftNear, rightNear uint8) {
	t.Helper()
	data := splitPNG(t, w, h)
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "image/png")
		_, _ = rw.Write(data)
	}))
	defer srv.Close()

	done := make(chan struct{}, 1)
	loader := media.New(t.TempDir(), media.Options{Client: srv.Client()})
	loader.SetRunner(func(fn func()) {
		fn()
		select {
		case done <- struct{}{}:
		default:
		}
	})
	url := srv.URL + "/split.png"
	loader.CoverArt(url)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for artwork")
	}

	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(200), s.Height(200)).Children(func() {
			Cover{Images: loader, URL: url, Radius: 0}.View()
		})
	}, 200, 200)
	defer tt.Close()
	tt.Frame()
	shot := tt.Image()
	k := shot.Bounds().Dx() / 200
	lr, _, _, _ := shot.At(94*k, 100*k).RGBA()
	rr, _, _, _ := shot.At(106*k, 100*k).RGBA()
	return uint8(lr >> 8), uint8(rr >> 8)
}

func TestCoverKeepsLowResAndHighResSharp(t *testing.T) {
	lowL, lowR := renderCover(t, 60, 60)
	if lowL > 10 || lowR < 245 {
		t.Fatalf("expected low-res cover to stay sharp, got left=%d right=%d", lowL, lowR)
	}

	hiL, hiR := renderCover(t, 300, 300)
	if hiL > 10 || hiR < 245 {
		t.Fatalf("expected high-res cover edge to stay sharp, got left=%d right=%d", hiL, hiR)
	}
}

func TestCoverPrefersLocalFrameAndFallsBackToURL(t *testing.T) {
	red := splitPNG(t, 40, 40)
	blueImg := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for y := range 40 {
		for x := range 40 {
			blueImg.SetRGBA(x, y, color.RGBA{R: 20, G: 80, B: 240, A: 255})
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "image/png")
		_, _ = rw.Write(red)
	}))
	defer srv.Close()

	jobs := make(chan func(), 4)
	loader := media.New(t.TempDir(), media.Options{Client: srv.Client()})
	loader.SetRunner(func(fn func()) { jobs <- fn })
	url := srv.URL + "/poster.png"
	local := t.TempDir() + "/frame.jpg"
	loader.PutLocal(local, blueImg)

	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(100), s.Height(100)).Children(func() {
			Cover{Images: loader, URL: url, Local: local, Radius: 0}.View()
		})
	}, 100, 100)
	defer tt.Close()
	tt.Frame()
	shot := tt.Image()
	k := shot.Bounds().Dx() / 100
	r, g, b, _ := shot.At(25*k, 50*k).RGBA()
	if uint8(b>>8) < 200 || uint8(r>>8) > 60 || uint8(g>>8) > 120 {
		t.Fatalf("expected local blue frame, got rgba(%d,%d,%d)", r>>8, g>>8, b>>8)
	}

	// When the local file is dropped and missing on disk, Cover falls back to URL.
	loader.DropLocal(local)
	loader.LocalArt(local)
	loader.CoverArt(url)
	for range 2 {
		select {
		case fn := <-jobs:
			fn()
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for fallback artwork")
		}
	}
	tt.Frame()
	shot = tt.Image()
	r, g, b, _ = shot.At(75*k, 50*k).RGBA()
	if uint8(r>>8) < 220 || uint8(g>>8) < 220 || uint8(b>>8) < 220 {
		t.Fatalf("expected fallback white right half from URL, got rgba(%d,%d,%d)", r>>8, g>>8, b>>8)
	}
}
