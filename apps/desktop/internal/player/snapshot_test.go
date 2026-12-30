package player

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/source"
)

func TestPlayerSavesExitFrameOnCloseAndEpisodeSwitch(t *testing.T) {
	var saved []source.Ref
	var sizes []image.Point
	src := newFilm(t, season(2))
	st := play(t, src, func(d *Deps) {
		d.OpenVideo = func(string) (*ui.VideoPlayer, error) { return clip(t, 320, 180), nil }
		d.SaveFrame = func(ref source.Ref, img image.Image) {
			saved = append(saved, ref)
			sizes = append(sizes, img.Bounds().Size())
		}
	})
	st.page.capture = func(v *ui.VideoPlayer, _ time.Duration) image.Image {
		if v == nil {
			t.Fatal("capture called with nil player")
		}
		img := image.NewRGBA(image.Rect(0, 0, 16, 9))
		img.SetRGBA(0, 0, color.RGBA{R: 120, G: 200, B: 255, A: 255})
		return img
	}

	st.page.SelectEpisode(1)
	st.settle()
	if len(saved) != 1 || saved[0] != filmRef || sizes[0] != image.Pt(16, 9) {
		t.Fatalf("after episode switch: saved=%v sizes=%v", saved, sizes)
	}

	st.page.Close()
	if len(saved) != 2 || saved[1] != filmRef {
		t.Fatalf("after close: saved=%v", saved)
	}

	// Closing a second time must be a no-op.
	st.page.Close()
	if len(saved) != 2 {
		t.Fatalf("second close saved again: %v", saved)
	}
}

func TestPlayerSkipsExitFrameBeforeVideoIsReady(t *testing.T) {
	captured := 0
	src := newFilm(t, season(1))
	st := set(t, src, func(d *Deps) {
		d.OpenVideo = func(string) (*ui.VideoPlayer, error) { return ui.NewEngineVideoPlayer(&mute{}), nil }
		d.SaveFrame = func(source.Ref, image.Image) { captured++ }
	})
	st.page.capture = func(*ui.VideoPlayer, time.Duration) image.Image {
		captured++
		return image.NewRGBA(image.Rect(0, 0, 4, 4))
	}
	st.page.Open(source.Detail{Ref: filmRef, Title: "Edgerunners"}, src.list, 0, "")
	st.settle()
	st.page.Close()
	if captured != 0 {
		t.Fatalf("expected no frame capture before video is ready, got %d", captured)
	}
}

func TestPlayerSkipsExitFrameWhileResuming(t *testing.T) {
	captured := 0
	src := newFilm(t, season(1))
	st := play(t, src, func(d *Deps) {
		d.OpenVideo = func(string) (*ui.VideoPlayer, error) { return clip(t, 320, 180), nil }
		d.SaveFrame = func(source.Ref, image.Image) { captured++ }
	})
	st.page.capture = func(*ui.VideoPlayer, time.Duration) image.Image {
		captured++
		return image.NewRGBA(image.Rect(0, 0, 4, 4))
	}
	// Simulate an unfinished resume seek: progress is preserved, so the
	// unseeked initial frame must not overwrite the previously saved exit frame.
	st.page.resume = 2 * time.Minute
	st.page.Close()
	if captured != 0 {
		t.Fatalf("expected no frame capture while resuming, got %d", captured)
	}
}

func TestPlayerCapturesShownPositionNotPendingSeek(t *testing.T) {
	var gotAt time.Duration
	src := newFilm(t, season(1))
	st := play(t, src, func(d *Deps) {
		d.OpenVideo = func(string) (*ui.VideoPlayer, error) { return clip(t, 320, 180), nil }
		d.SaveFrame = func(source.Ref, image.Image) {}
	})
	st.page.playhead = func() time.Duration { return 12 * time.Second }
	st.page.aim.Set(90 * time.Second)
	st.page.capture = func(_ *ui.VideoPlayer, at time.Duration) image.Image {
		gotAt = at
		return image.NewRGBA(image.Rect(0, 0, 4, 4))
	}
	st.page.Close()
	if gotAt != 12*time.Second {
		t.Fatalf("capture time = %v, want shown position 12s (not pending seek 90s)", gotAt)
	}
}
