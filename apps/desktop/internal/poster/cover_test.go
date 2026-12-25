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

func TestCoverBlursLowResAndKeepsHighResSharp(t *testing.T) {
	lowL, lowR := renderCover(t, 60, 60)
	if lowL < 20 || lowR > 235 {
		t.Fatalf("expected low-res cover edge to be blurred, got left=%d right=%d", lowL, lowR)
	}

	hiL, hiR := renderCover(t, 300, 300)
	if hiL > 10 || hiR < 245 {
		t.Fatalf("expected high-res cover edge to stay sharp, got left=%d right=%d", hiL, hiR)
	}
}
