package controls

import (
	"math"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
)

// water is how far along the water spring is t after it left, at rest.
func water(t time.Duration) float64 {
	o := design.Water.Spring
	k, c, m, x := float64(o.Stiffness), float64(o.Damping), float64(o.Mass), t.Seconds()
	w, z := math.Sqrt(k/m), c/(2*math.Sqrt(k*m))
	d := w * math.Sqrt(1-z*z)
	return 1 - math.Exp(-z*w*x)*(math.Cos(d*x)+z*w/d*math.Sin(d*x))
}

func window(t *testing.T, w, h float32, view func()) *ui.Tester {
	t.Helper()
	tt := ui.NewTesterWith(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20), s.Background(design.Ground)).Children(view)
	}, w, h, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	tt.Frame()
	return tt
}

// lit is the span of the bright pixels of the line at y, in logical pixels.
func lit(tt *ui.Tester, width, y float32) (from, to float64) {
	shot := tt.Image()
	k := float32(shot.Bounds().Dx()) / width
	first, last := -1, -1
	for x := range shot.Bounds().Dx() {
		if r, _, _, _ := shot.At(x, int(y*k)).RGBA(); r>>8 > 150 {
			if first < 0 {
				first = x
			}
			last = x
		}
	}
	return float64(float32(first) / k), float64(float32(last+1) / k)
}

func words(value *ui.Signal[string]) func() {
	return func() {
		WordSwitch[string]{Value: value.Get, Choose: value.Set, Size: Middle}.View(func() []Word[string] {
			return []Word[string]{{Value: "a", Name: "First"}, {Value: "b", Name: "The second one"}, {Value: "c", Name: "Third"}}
		})
	}
}

// TestDropTravelsAlongItsSpring measures the drop on screen in every frame of
// its way from one word to a wider one.
func TestDropTravelsAlongItsSpring(t *testing.T) {
	value := ui.NewSignal("a")
	tt := window(t, 500, 80, words(value))
	const line = 25 // over the words, within the drop
	tt.Advance(time.Second)
	x0, x1 := lit(tt, 500, line)
	value.Set("b")
	tt.Frame() // makes the drop under the new word, still where it was
	start := tt.Now()
	type frame struct {
		at       time.Duration
		from, to float64
	}
	var frames []frame
	for tt.Now().Sub(start) < 700*time.Millisecond {
		tt.Frame()
		a, b := lit(tt, 500, line)
		frames = append(frames, frame{tt.Now().Sub(start), a, b})
	}
	y0, y1 := frames[len(frames)-1].from, frames[len(frames)-1].to
	if y0 <= x1-4 || y1-y0 <= x1-x0 {
		t.Fatalf("the drop went from %v-%v to %v-%v", x0, x1, y0, y1)
	}
	for _, f := range frames {
		p := water(f.at)
		// The ends of the line move a little as the corners' curve does.
		if wantFrom, wantTo := x0+(y0-x0)*p, x1+(y1-x1)*p; math.Abs(f.from-wantFrom) > 2 || math.Abs(f.to-wantTo) > 2 {
			t.Errorf("at %v the drop spans %.1f-%.1f, want %.1f-%.1f", f.at, f.from, f.to, wantFrom, wantTo)
		}
	}
}

// TestDropSurvivesHaste covers choices faster than the drop: it turns back from
// where it is, without a jump, and rests under the last.
func TestDropSurvivesHaste(t *testing.T) {
	value := ui.NewSignal("a")
	tt := window(t, 500, 80, words(value))
	tt.Advance(time.Second)
	home, _ := lit(tt, 500, 25)
	last := home
	for _, to := range []string{"b", "c", "a", "c", "b", "a"} {
		if err := tt.Click(map[string]string{"a": "First", "b": "The second one", "c": "Third"}[to]); err != nil {
			t.Fatal(err)
		}
		for range 4 {
			tt.Frame()
			at, _ := lit(tt, 500, 25)
			if at < 0 || math.Abs(at-last) > 90 {
				t.Fatalf("the drop jumped from %v to %v on the way to %q", last, at, to)
			}
			last = at
		}
	}
	tt.Advance(time.Second)
	if at, _ := lit(tt, 500, 25); math.Abs(at-home) > 0.6 {
		t.Fatalf("the drop rests at %v, want %v", at, home)
	}
	if tt.FrameRequested() {
		t.Fatal("a drop at rest asks for frames")
	}
}

func TestDropJumpsWithLessMotion(t *testing.T) {
	value := ui.NewSignal("a")
	tt := window(t, 500, 80, words(value))
	tt.SetReduceMotion(true)
	tt.Advance(time.Second)
	value.Set("c")
	tt.Frame()
	tt.Frame()
	now, _ := lit(tt, 500, 25)
	tt.Advance(time.Second)
	if rest, _ := lit(tt, 500, 25); math.Abs(now-rest) > 0.6 {
		t.Fatalf("the drop is at %v on its way to %v", now, rest)
	}
}

func TestSwitchTurnsOnceAPress(t *testing.T) {
	on := ui.NewSignal(false)
	var told []bool
	tt := window(t, 120, 80, func() {
		Switch(on, func() string { return "Checks" }, func(v bool) { told = append(told, v) })
	})
	left, _ := lit(tt, 120, 34)
	for range 3 {
		if err := tt.Click("Checks"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	tt.Advance(time.Second)
	if !on.Peek() || len(told) != 3 || !told[2] {
		t.Fatalf("on %v, told %v", on.Peek(), told)
	}
	if left != 24 {
		t.Fatalf("the knob of a switch turned off starts at %v", left)
	}
	if tt.FrameRequested() {
		t.Fatal("a switch at rest asks for frames")
	}
}

// TestPlayShrinksUnderThePointer covers a press let go of elsewhere, which does
// nothing and leaves the button as it was.
func TestPlayShrinksUnderThePointer(t *testing.T) {
	pressed := 0
	tt := window(t, 300, 120, func() { Play("Play", func() { pressed++ }) })
	tt.SetReduceMotion(true)
	tt.Frame()
	from, to := lit(tt, 300, 50)
	at := ui.Point{X: 60, Y: 50}
	tt.MoveTo(at)
	tt.Press(at, 0)
	tt.Advance(time.Second)
	a, b := lit(tt, 300, 50)
	if got := (b - a) / (to - from); math.Abs(got-0.96) > 0.01 {
		t.Fatalf("pressed, the button is %.3f of itself", got)
	}
	tt.MoveTo(ui.Point{X: 290, Y: 110})
	tt.Release(ui.Point{X: 290, Y: 110})
	tt.Advance(time.Second)
	if a, b := lit(tt, 300, 50); pressed != 0 || math.Abs(b-a-to+from) > 0.6 {
		t.Fatalf("let go elsewhere: %d presses, %v wide of %v", pressed, b-a, to-from)
	}
	if err := tt.Click("Play"); err != nil || pressed != 1 {
		t.Fatalf("%d presses, %v", pressed, err)
	}
}
