package player

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestFramesAreCollectedByTheirSizeNotTheHeaps(t *testing.T) {
	const fullHD, ultraHD = 1920 * 1080, 3840 * 2160
	for _, test := range []struct {
		name        string
		pixels      int
		fps         float64
		least, most int
	}{
		{"1080p30", fullHD, 30, 24, 40},
		{"2160p30", ultraHD, 30, 45, 51},
		{"no size yet", 0, 30, 0, 0},
		{"nothing moves", ultraHD, 0, 0, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			runs := 0
			f := frames{outlive: true, collect: func() { runs++ }}
			now := time.Unix(1000, 0)
			for range 51 { // ten seconds of looks
				f.passed(now, test.pixels, test.fps)
				now = now.Add(lookEvery)
			}
			if runs < test.least || runs > test.most {
				t.Fatalf("%d collections in ten seconds, want %d to %d", runs, test.least, test.most)
			}
		})
	}
}

func TestFramesOfAnEngineThatFreesItsOwnAreLeftAlone(t *testing.T) {
	f := frames{collect: func() { t.Fatal("collected") }}
	for i := range 50 {
		f.passed(time.Unix(int64(i), 0), 3840*2160, 60)
	}
}

func TestFramesCountNoTimeStoodStill(t *testing.T) {
	runs := 0
	f := frames{outlive: true, collect: func() { runs++ }}
	f.passed(time.Unix(1000, 0), 1920*1080, 30)
	f.rest()
	f.passed(time.Unix(5000, 0), 1920*1080, 30)
	if runs != 0 {
		t.Fatalf("a pause was counted as %d collections", runs)
	}
}

func TestPlayingCollectsFramesAndAPauseDoesNot(t *testing.T) {
	runs := 0
	src := newFilm(t, season(1))
	st := play(t, src, func(d *Deps) {
		d.OpenVideo = func(string) (*ui.VideoPlayer, error) { return clip(t, 1920, 1080), nil }
	})
	st.page.frames = frames{outlive: true, collect: func() { runs++ }}
	st.pass(3*time.Second, true)
	if runs == 0 {
		t.Fatal("the pictures of three seconds were never collected")
	}
	st.page.TogglePlay()
	st.pass(400*time.Millisecond, false)
	before := runs
	st.pass(3*time.Second, false)
	if runs != before {
		t.Fatalf("a paused picture was collected %d times", runs-before)
	}
}
