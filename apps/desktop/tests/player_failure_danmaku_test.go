package tests

import (
	"bytes"
	"errors"
	"image"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/danmaku"
	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/player"
	"luvia/apps/desktop/locales"
)

type frameThenErrorDecoder struct {
	sent bool
	err  error
}

func (d *frameThenErrorDecoder) Next() (ui.VideoFrame, error) {
	if !d.sent {
		d.sent = true
		return ui.VideoFrame{
			Image:    image.NewRGBA(image.Rect(0, 0, 1, 1)),
			Duration: time.Millisecond,
		}, nil
	}
	return ui.VideoFrame{}, d.err
}

func (d *frameThenErrorDecoder) Rewind() error { return nil }

func TestPlayerFailureHidesDanmakuWhyAndLogsError(t *testing.T) {
	src, _ := sampleTitle()
	src.playback.URL = "http://127.0.0.1:1/clip.mp4"
	src.playback.Lines = src.playback.Lines[:1]
	lookup := &lookupSource{reason: danmaku.ReasonNoEpisode}
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	prevOut := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prevOut)

	run := make(chan func(), 16)
	page := player.New(player.Deps{
		Source:  src,
		Danmaku: lookup,
		Library: store,
		Run:     func(fn func()) { run <- fn },
		OpenVideo: func(string) (*ui.VideoPlayer, error) {
			return nil, errors.New("video: test missing tsdemux")
		},
	})
	page.Open(src.detail, src.episodes, 0)
	drain(t, run)

	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(ui.DarkTheme())
		c.SetTheme(&theme)
		page.View(c)
	}, 1280, 900)
	tt.SetLocale("en")
	tt.Frame()

	m := locales.In("en")
	if !tt.HasText(m.PlaybackFailed()) {
		t.Fatalf("expected playback failure notice, got %v", tt.Texts())
	}
	if tt.HasText(m.DanmakuNoEpisode()) {
		t.Fatalf("danmaku no-episode hint should be hidden when playback failed: %v", tt.Texts())
	}
	if got := buf.String(); !strings.Contains(got, "player_playback_failed") || !strings.Contains(got, "video: test missing tsdemux") {
		t.Fatalf("expected player_playback_failed log with underlying error, got %q", got)
	}
}

func TestPlayerEngineErrorLogsBeforeFailure(t *testing.T) {
	src, _ := sampleTitle()
	src.playback.URL = "http://127.0.0.1:1/clip.mp4"
	src.playback.Lines = src.playback.Lines[:1]
	lookup := &lookupSource{reason: danmaku.ReasonNoEpisode}
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	prevOut := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prevOut)

	run := make(chan func(), 16)
	page := player.New(player.Deps{
		Source:  src,
		Danmaku: lookup,
		Library: store,
		Run:     func(fn func()) { run <- fn },
		OpenVideo: func(string) (*ui.VideoPlayer, error) {
			pl, err := ui.NewVideoPlayer(&frameThenErrorDecoder{err: errors.New("video: async engine failure")})
			if err != nil {
				return nil, err
			}
			t.Cleanup(pl.Close)
			return pl, nil
		},
	})
	page.Open(src.detail, src.episodes, 0)
	drain(t, run)

	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(ui.DarkTheme())
		c.SetTheme(&theme)
		page.View(c)
	}, 1280, 900)
	tt.SetLocale("en")
	tt.Frame()
	tt.Advance(20 * time.Millisecond)
	tt.Frame()
	drain(t, run)
	tt.Frame()

	m := locales.In("en")
	if !tt.HasText(m.PlaybackFailed()) {
		t.Fatalf("expected playback failure notice, got %v", tt.Texts())
	}
	if tt.HasText(m.DanmakuNoEpisode()) {
		t.Fatalf("danmaku no-episode hint should be hidden after engine error: %v", tt.Texts())
	}
	got := buf.String()
	if !strings.Contains(got, "player_engine_error") || !strings.Contains(got, "video: async engine failure") {
		t.Fatalf("expected player_engine_error log with underlying error, got %q", got)
	}
	if !strings.Contains(got, "player_playback_failed") {
		t.Fatalf("expected player_playback_failed log, got %q", got)
	}
}
