package page

import (
	"math"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/media"
	"luvia/apps/desktop/internal/room"
)

// block is the brightness and the top of a white block on black.
func block(tt *ui.Tester) (light float64, top int) {
	shot := tt.Image()
	best := uint32(0)
	top = -1
	for y := range shot.Bounds().Dy() {
		r, _, _, _ := shot.At(shot.Bounds().Dx()/2, y).RGBA()
		if r > 0x300 && top < 0 {
			top = y
		}
		best = max(best, r)
	}
	return float64(best) / 0xffff, top
}

func swapping(t *testing.T) (*ui.Tester, *ui.Signal[string]) {
	t.Helper()
	key := ui.NewSignal("a")
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.PaddingTop(60), s.Background(s.RGB(0, 0, 0))).Children(func() {
			Swap(key.Get, func(k string) {
				ui.Box().Label(k).Role(ui.RoleImage).Style(s.Width(s.Fill), s.Height(40), s.Background(s.RGB(255, 255, 255)))
			})
		})
	}, 100, 200)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Advance(time.Second)
	return tt, key
}

// TestSwapLiftsOneBodyThenSettlesTheNext measures every frame of a page's
// results changing: 0.2 s out, up by 10, then 0.2 s in from 14 below.
func TestSwapLiftsOneBodyThenSettlesTheNext(t *testing.T) {
	tt, key := swapping(t)
	key.Set("b")
	start := tt.Now()
	curve := func(at time.Duration) float64 {
		return float64(design.EaseOut(float32(min(1, max(0, at.Seconds()/design.Tone.Seconds())))))
	}
	entered := time.Duration(0)
	for tt.Now().Sub(start) < 600*time.Millisecond {
		tt.Frame()
		at := tt.Now().Sub(start)
		light, top := block(tt)
		if at <= design.Tone-20*time.Millisecond {
			p := curve(at)
			if math.Abs(light-(1-p)) > 0.12 || top >= 0 && math.Abs(float64(top)-(60-10*p)) > 1.5 {
				t.Errorf("at %v the old body is %.2f at %d, want %.2f at %.1f", at, light, top, 1-p, 60-10*p)
			}
			continue
		}
		if entered == 0 {
			if light < 0.001 || top <= 60 {
				continue
			}
			entered = at
			if at > design.Tone+60*time.Millisecond {
				t.Fatalf("the new body comes only at %v", at)
			}
			continue
		}
		if top < 60 || top > 74 {
			t.Errorf("at %v the new body is at %d", at, top)
		}
	}
	if light, top := block(tt); light != 1 || top != 60 {
		t.Fatalf("the new body rests at %d, %.2f bright", top, light)
	}
	if tt.FrameRequested() {
		t.Fatal("a page at rest asks for frames")
	}
}

// TestSwapInHaste covers choices faster than the change: only the last body is
// left, at rest.
func TestSwapInHaste(t *testing.T) {
	tt, key := swapping(t)
	for _, k := range []string{"b", "c", "a", "b", "c"} {
		key.Set(k)
		tt.Advance(50 * time.Millisecond)
	}
	tt.Advance(time.Second)
	shown := 0
	for _, k := range []string{"a", "b", "c"} {
		if _, ok := tt.AccessByRole(ui.RoleImage, k); ok {
			shown++
			if k != "c" {
				t.Errorf("body %q is left", k)
			}
		}
	}
	if light, top := block(tt); shown != 1 || light != 1 || top != 60 {
		t.Fatalf("%d bodies, at %d, %.2f bright", shown, top, light)
	}
}

// TestWordsReadOnAnyStill covers the darkest and the brightest still in both
// themes under the dimmest words that lie on one, those of an overview.
func TestWordsReadOnAnyStill(t *testing.T) {
	for name, still := range map[string]s.Color{"black": s.RGB(0, 0, 0), "white": s.RGB(255, 255, 255)} {
		for _, dark := range []bool{true, false} {
			if dark && name == "white" {
				continue // the design's own dimming, which leaves it to the picture
			}
			tt := ui.NewTester(func() {
				ui.Current().SetThemes(design.Themes())
				r := room.New(media.New(t.TempDir(), media.Options{}))
				el := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, b ui.Rect) {
					p.Fill(b, still, 0)
					Quiet(p, r, b, 0.82)
				})
				el.Children(func() {
					ui.Box().Style(s.Width(50), s.Height(s.Fill), s.Background(design.Ink.Alpha(0.85)))
				})
			}, 100, 40)
			tt.SetDark(dark)
			tt.Frame()
			tt.Advance(time.Second)
			shot := tt.Image()
			w := shot.Bounds().Dx()
			luma := func(x int) float64 {
				r, g, b, _ := shot.At(x, 20).RGBA()
				line := func(v uint32) float64 {
					c := float64(v) / 0xffff
					if c <= 0.04045 {
						return c / 12.92
					}
					return math.Pow((c+0.055)/1.055, 2.4)
				}
				return 0.2126*line(r) + 0.7152*line(g) + 0.0722*line(b)
			}
			a, b := luma(w/4), luma(w*3/4)
			if got := (max(a, b) + 0.05) / (min(a, b) + 0.05); got < 4.5 {
				t.Errorf("on a %s still, dark %v, the words stand out %.1f times", name, dark, got)
			}
			tt.Close()
		}
	}
}
