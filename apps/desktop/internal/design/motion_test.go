package design

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// spring is where a damped spring stands t after leaving from for to with a
// speed, in units a second: the physics the design's springs are written for.
func spring(o ui.SpringOptions, from, to, speed float64, t time.Duration) (at, v float64) {
	k, c, m := float64(o.Stiffness), float64(o.Damping), float64(o.Mass)
	pos := func(x float64) float64 {
		w, z := math.Sqrt(k/m), c/(2*math.Sqrt(k*m))
		d := from - to
		if z < 1 {
			wd := w * math.Sqrt(1-z*z)
			return to + math.Exp(-z*w*x)*(d*math.Cos(wd*x)+(speed+z*w*d)/wd*math.Sin(wd*x))
		}
		wd := w * math.Sqrt(z*z-1)
		return to + math.Exp(-z*w*x)*(d*math.Cosh(wd*x)+(speed+z*w*d)/wd*math.Sinh(wd*x))
	}
	x := t.Seconds()
	const h = 1e-5
	return pos(x), (pos(x+h) - pos(x-h)) / (2 * h)
}

// designed are the design's own curves as its animation library computes them,
// at these moments of a move from 0 to 1.
var designed = map[string]struct {
	motion ui.Animation
	at     map[time.Duration]float64
}{
	"water": {Water, map[time.Duration]float64{25: 0.1082, 50: 0.3210, 100: 0.7126, 200: 0.9958, 300: 1.0077, 450: 1.0001}},
	"slide": {Slide, map[time.Duration]float64{25: 0.0634, 50: 0.1990, 100: 0.4993, 200: 0.8643, 300: 0.9747, 450: 0.9997}},
	"drift": {Drift, map[time.Duration]float64{25: 0.0159, 50: 0.0545, 100: 0.1632, 200: 0.3923, 300: 0.5737, 450: 0.7533}},
}

func TestSpringsAreTheDesigns(t *testing.T) {
	for name, d := range designed {
		for ms, want := range d.at {
			if got, _ := spring(d.motion.Spring, 0, 1, 0, ms*time.Millisecond); math.Abs(got-want) > 0.0002 {
				t.Errorf("%s at %d ms: %.4f, want %.4f", name, ms, got, want)
			}
		}
	}
}

func TestEasesAreTheDesigns(t *testing.T) {
	shares := []float32{0.1, 0.25, 0.5, 0.75, 0.9}
	for name, c := range map[string]struct {
		ease ui.Easing
		want [5]float64
	}{
		"ease out": {EaseOut, [5]float64{0.1606, 0.3781, 0.6846, 0.9065, 0.9830}},
		"standard": {Standard, [5]float64{0.0259, 0.2366, 0.7756, 0.9594, 0.9944}},
		"water":    {EaseWater, [5]float64{0.4011, 0.7649, 0.9614, 0.9969, 0.9998}},
		"breath":   {Breath, [5]float64{0.0197, 0.1292, 0.5, 0.8708, 0.9803}},
	} {
		for i, x := range shares {
			if got := float64(c.ease(x)); math.Abs(got-c.want[i]) > 0.002 {
				t.Errorf("%s at %v: %.4f, want %.4f", name, x, got, c.want[i])
			}
		}
	}
}

type moving struct {
	t     *testing.T
	tt    *ui.Tester
	value *ui.Animated
}

func move(t *testing.T, a ui.Animation) *moving {
	m := &moving{t: t}
	m.tt = ui.NewTester(func() {
		m.value = ui.NewAnimated(0, a)
		ui.Text(func() string {
			if m.value.Get() > 2 {
				return "far"
			}
			return "near"
		})
	}, 100, 100)
	t.Cleanup(m.tt.Close)
	m.tt.Frame()
	return m
}

// follow samples each frame for a while and returns the largest distance from
// want, the moment of the call being the start.
func (m *moving) follow(d time.Duration, want func(time.Duration) float64) (worst float64) {
	m.t.Helper()
	start := m.tt.Now()
	for m.tt.Now().Sub(start) < d {
		m.tt.Frame()
		worst = max(worst, math.Abs(float64(m.value.Peek())-want(m.tt.Now().Sub(start))))
	}
	return worst
}

// TestSpringsRunAsDrawn covers every frame of a move and of one turned back
// halfway, which keeps its speed as the design's does.
func TestSpringsRunAsDrawn(t *testing.T) {
	for name, d := range designed {
		o := d.motion.Spring
		m := move(t, d.motion)
		m.value.Set(1)
		if off := m.follow(700*time.Millisecond, func(x time.Duration) float64 { at, _ := spring(o, 0, 1, 0, x); return at }); off > 0.01 {
			t.Errorf("%s strays %.4f from its curve", name, off)
		}
		m = move(t, d.motion)
		m.value.Set(1)
		m.follow(80*time.Millisecond, func(time.Duration) float64 { return 0 })
		from, speed := float64(m.value.Peek()), float64(m.value.Velocity())
		if from < 0.05 || from > 0.95 || speed <= 0 {
			t.Fatalf("%s is at %.3f moving %.3f in the middle", name, from, speed)
		}
		m.value.Set(0)
		if off := m.follow(700*time.Millisecond, func(x time.Duration) float64 { at, _ := spring(o, from, 0, speed, x); return at }); off > 0.01 {
			t.Errorf("%s turned back strays %.4f from its curve", name, off)
		}
	}
}

func TestFadesRunAsDrawn(t *testing.T) {
	for _, d := range []time.Duration{Quick, Tone, Word, BarsOut, RoomChange} {
		m := move(t, Fade(d))
		m.value.Set(1)
		if off := m.follow(d+50*time.Millisecond, func(x time.Duration) float64 {
			return float64(Standard(min(1, float32(x.Seconds()/d.Seconds()))))
		}); off > 0.01 {
			t.Errorf("a fade of %v strays %.4f from its curve", d, off)
		}
		if m.value.Peek() != 1 || m.tt.Animating() {
			t.Errorf("a fade of %v goes on past its end", d)
		}
	}
}

// TestLessMotionJumps covers the system's setting: what moves arrives at once,
// what only fades still fades.
func TestLessMotionJumps(t *testing.T) {
	m := move(t, Water)
	m.tt.SetReduceMotion(true)
	m.value.Set(1)
	m.tt.Frame()
	m.tt.Frame()
	if m.value.Peek() != 1 {
		t.Fatalf("a move stands at %v", m.value.Peek())
	}
	m = move(t, Fade(Word))
	m.tt.SetReduceMotion(true)
	m.value.Set(1)
	m.tt.Frame()
	m.tt.Frame()
	if v := m.value.Peek(); v >= 1 {
		t.Fatalf("a fade jumped to %v", v)
	}
}
