package poster

import (
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/locales"
)

func testCard() Card {
	return Card{
		Ref:   source.Ref{Source: "demo", ID: "1"},
		Title: "Sample Show",
		Area:  "Japan",
		Year:  2026,
	}
}

func TestHoverPlayOverlayDoesNotSquishArtwork(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		img := image.NewRGBA(image.Rect(0, 0, 20, 30))
		for y := 0; y < 30; y++ {
			for x := 0; x < 20; x++ {
				img.Set(x, y, color.RGBA{R: 40, G: 180, B: 230, A: 255})
			}
		}
		w.Header().Set("Content-Type", "image/png")
		_ = png.Encode(w, img)
	}))
	defer srv.Close()

	loader := media.New(t.TempDir(), media.Options{Client: srv.Client()})
	loader.SetRunner(func(fn func()) { fn() })
	url := srv.URL + "/poster.png"
	_ = loader.Bitmap(url)
	deadline := time.Now().Add(2 * time.Second)
	for loader.Bitmap(url) == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if loader.Bitmap(url) == nil {
		t.Fatal("expected test poster bitmap to load")
	}

	card := testCard()
	card.PosterURL = url
	deps := Deps{Images: loader}
	const cardW = float32(180)
	const cardH = cardW * Ratio

	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(c.Theme())
		c.SetTheme(&theme)
		m := locales.In("en")
		deps.View(c, &theme, m, card, cardW, 0, Actions{Open: func() {}})
	}, 400, 400)
	tt.Frame()
	tt.Move(cardW/2, cardH/2)
	tt.Frame()
	// Advance past image fade-in and hover pose transition.
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	frameRect, ok := tt.Find(card.Title)
	if !ok {
		t.Fatal("expected poster frame element")
	}
	if frameRect.W < cardW-2 || frameRect.H < cardH-4 {
		t.Fatalf("unexpected frame size on hover: got %+v want ~%vx%v", frameRect, cardW, cardH)
	}

	img := tt.Image()
	// Sample a pixel in the right quarter of the poster (outside the centered
	// 40px play disc). Before the fix, ButtonBase's row layout split the image
	// to the left half only, leaving the right half dark surface color.
	sampleX := int(frameRect.X + frameRect.W*0.82)
	sampleY := int(frameRect.Y + frameRect.H*0.50)
	got := img.RGBAAt(sampleX, sampleY)
	if got.B < 180 || got.G < 130 {
		t.Fatalf("expected hovered poster right side to show artwork, got pixel %+v at (%d,%d)", got, sampleX, sampleY)
	}
	// Sample bottom edge of the poster to confirm there is no dark scrim overlay.
	footX := int(frameRect.X + frameRect.W*0.50)
	footY := int(frameRect.Y + frameRect.H*0.92)
	foot := img.RGBAAt(footX, footY)
	if foot.B < 180 || foot.G < 130 {
		t.Fatalf("expected poster bottom without dark scrim, got pixel %+v at (%d,%d)", foot, footX, footY)
	}
}

func TestPosterMovesFootnoteBelowArtworkWithoutScrim(t *testing.T) {
	card := testCard()
	card.Note = "HD"
	deps := Deps{}

	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(c.Theme())
		c.SetTheme(&theme)
		m := locales.In("en")
		deps.View(c, &theme, m, card, 180, 0, Actions{})
	}, 400, 400)
	tt.Frame()

	texts := tt.Texts()
	found := false
	for _, txt := range texts {
		if strings.Contains(txt, "Japan") && strings.Contains(txt, "2026") && strings.Contains(txt, "HD") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected area, year, and note in subtitle line, got %v", texts)
	}
}

func TestPosterExplicitSubtitleWinsOverFootnote(t *testing.T) {
	card := testCard()
	card.Subtitle = "Episode 3"
	deps := Deps{}

	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(c.Theme())
		c.SetTheme(&theme)
		m := locales.In("en")
		deps.View(c, &theme, m, card, 180, 0, Actions{})
	}, 400, 400)
	tt.Frame()

	if !tt.HasText("Episode 3") {
		t.Fatalf("expected explicit subtitle in %v", tt.Texts())
	}
}

func TestPosterPlayOverlayPositionIsAbsolute(t *testing.T) {
	card := testCard()
	deps := Deps{}
	const w = float32(160)
	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(c.Theme())
		c.SetTheme(&theme)
		m := locales.In("en")
		deps.View(c, &theme, m, card, w, 0, Actions{Open: func() {}})
	}, 400, 400)
	tt.Frame()
	before, ok := tt.Find(card.Title)
	if !ok {
		t.Fatal("missing frame before hover")
	}
	tt.Move(w/2, w*Ratio/2)
	tt.Frame()
	after, ok := tt.Find(card.Title)
	if !ok {
		t.Fatal("missing frame after hover")
	}
	if after.W < before.W-2 || after.H < before.H-4 {
		t.Fatalf("frame shrank unexpectedly on hover: before=%+v after=%+v", before, after)
	}
}
