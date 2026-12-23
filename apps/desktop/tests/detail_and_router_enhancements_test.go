package tests

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/detail"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/screens"
	"luvia/apps/desktop/internal/source"
)

type namedTitleSource struct {
	id       string
	name     string
	title    string
	episodes []source.Episode
	playback source.Playback
}

func (s *namedTitleSource) ID() string   { return s.id }
func (s *namedTitleSource) Name() string { return s.name }
func (s *namedTitleSource) Home(context.Context) (source.Home, error) {
	return source.Home{}, nil
}
func (s *namedTitleSource) List(context.Context, source.ListQuery) (source.Page, error) {
	return source.Page{}, nil
}
func (s *namedTitleSource) Detail(_ context.Context, ref source.Ref) (source.Detail, error) {
	return source.Detail{Ref: ref, Title: s.title, Kind: source.Series, Year: 2026}, nil
}
func (s *namedTitleSource) Episodes(context.Context, source.Ref) ([]source.Episode, error) {
	return s.episodes, nil
}
func (s *namedTitleSource) Resolve(context.Context, source.Episode, string) (source.Playback, error) {
	return s.playback, nil
}
func (s *namedTitleSource) Updates(context.Context, source.Day) ([]source.Update, error) {
	return nil, &source.Error{Kind: source.ErrUnsupported, Source: s.id, Op: "updates"}
}

func TestDetailPosterAndSourceLineSwitcher(t *testing.T) {
	ref1 := source.Ref{Source: "s1", ID: "m1"}
	src1 := &namedTitleSource{
		id: "s1", name: "Alpha Source", title: "Alpha Movie",
		episodes: []source.Episode{{Media: ref1, ID: "ep1", Number: 1, Title: "EP1"}},
		playback: source.Playback{
			Line: source.Line{ID: "l1", Label: "HLS Main", Default: true},
			Lines: []source.Line{
				{ID: "l1", Label: "HLS Main", Default: true},
				{ID: "l2", Label: "Backup 4K"},
			},
		},
	}
	src2 := &namedTitleSource{
		id: "s2", name: "Beta Source", title: "Beta Movie",
		episodes: []source.Episode{{Media: source.Ref{Source: "s2", ID: "m1"}, ID: "ep1", Number: 1, Title: "EP1"}},
		playback: source.Playback{
			Line:  source.Line{ID: "b1", Label: "Beta Direct", Default: true},
			Lines: []source.Line{{ID: "b1", Label: "Beta Direct", Default: true}},
		},
	}
	store, _ := library.Open("")
	run := make(chan func(), 16)
	var playedSource source.Source
	var playedLine string
	page := detail.New(detail.Deps{
		Source: src1, Sources: []source.Source{src1, src2},
		Library: store, Run: func(fn func()) { run <- fn },
		OnPlayLine: func(src source.Source, _ source.Detail, _ []source.Episode, _ int, lineID string) {
			playedSource, playedLine = src, lineID
		},
	})
	page.Open(ref1)
	apply(t, run) // detail+episodes
	apply(t, run) // probeLines

	tt := newDetailTester(t, page)
	if !tt.HasText("Alpha Movie") || !tt.HasText("HLS Main") || !tt.HasText("Backup 4K") {
		t.Fatalf("expected title and probed lines in %v", tt.Texts())
	}

	// Select Backup 4K line and click Play.
	if err := tt.Click("Backup 4K"); err != nil {
		t.Fatalf("click line chip: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Play"); err != nil {
		t.Fatalf("click Play: %v", err)
	}
	if playedSource == nil || playedSource.ID() != "s1" || playedLine != "l2" {
		t.Fatalf("expected OnPlayLine(s1, l2), got (%v, %q)", playedSource, playedLine)
	}

	// Switch to Beta Source and verify detail & lines reload from s2.
	page.SelectSource("s2")
	apply(t, run)
	apply(t, run)
	tt.Frame()
	if !tt.HasText("Beta Movie") || !tt.HasText("Beta Direct") {
		t.Fatalf("expected switched source detail & lines in %v", tt.Texts())
	}
	page.PlaySelected()
	if playedSource == nil || playedSource.ID() != "s2" || playedLine != "b1" {
		t.Fatalf("expected OnPlayLine(s2, b1), got (%v, %q)", playedSource, playedLine)
	}

	// Verify narrow docked layout renders poster and controls without panics.
	narrow := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(ui.DarkTheme())
		c.SetTheme(&theme)
		page.View(c)
	}, 430, 820)
	narrow.SetLocale("en")
	narrow.Frame()
	if !narrow.HasText("Beta Movie") {
		t.Fatalf("narrow detail view lost title: %v", narrow.Texts())
	}
}

func TestRouterIndependentPlayerWindowAndDetailTransitions(t *testing.T) {
	src, ref := sampleTitle()
	store, _ := library.Open("")
	run := make(chan func(), 16)
	var openedTitles []string
	var closedCount int
	var playerViewFn func(*ui.Context)
	var events []string
	var introViewRenderedIn string

	router := screens.New(screens.Deps{
		Source:  src,
		Library: store,
		Run:     func(fn func()) { run <- fn },
		Base:    func(c *ui.Context) ui.Element { return ui.Text(c, "NAV-LIST") },
		OpenPlayerWindow: func(title string, view func(*ui.Context)) {
			events = append(events, "open")
			openedTitles = append(openedTitles, title)
			playerViewFn = view
		},
		Intro: func() {
			events = append(events, "intro")
		},
		IntroView: func(c *ui.Context) {
			introViewRenderedIn = "overlay"
			ui.Text(c, "INTRO-OVERLAY")
		},
		StopIntro: func() {
			events = append(events, "stop-intro")
		},
		ClosePlayerWindow: func() {
			closedCount++
		},
	})

	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(ui.DarkTheme())
		c.SetTheme(&theme)
		router.View(c)
	}, 1280, 900)
	tt.SetLocale("en")
	tt.Frame()

	// Forward transition to detail.
	router.OpenDetail(ref)
	apply(t, run)
	apply(t, run)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("Cyberpunk Edgerunners 2") {
		t.Fatalf("expected detail page after transition: %v", tt.Texts())
	}

	// Clicking Play opens independent player window while main window keeps detail!
	if err := tt.Click("Play"); err != nil {
		t.Fatalf("click Play: %v", err)
	}
	tt.Frame()
	if len(openedTitles) != 1 || !strings.Contains(openedTitles[0], "Cyberpunk Edgerunners 2") {
		t.Fatalf("expected player window opened with title, got %v", openedTitles)
	}
	if !tt.HasText("Cyberpunk Edgerunners 2") || tt.HasText("Show panel") || tt.HasText("INTRO-OVERLAY") {
		t.Fatalf("main window should keep showing detail without intro while player runs in separate window: %v", tt.Texts())
	}
	if len(events) < 2 || events[0] != "open" || events[1] != "intro" {
		t.Fatalf("expected OpenPlayerWindow before Intro, got events %v", events)
	}
	if playerViewFn == nil {
		t.Fatal("player window view callback is nil")
	}

	// Render player window independently.
	pt := ui.NewTester(func(c *ui.Context) { playerViewFn(c) }, 1120, 680)
	pt.SetLocale("en")
	pt.Frame()
	if !pt.HasText("Show panel") {
		t.Fatalf("independent player window missing controls: %v", pt.Texts())
	}
	if introViewRenderedIn != "overlay" || !pt.HasText("INTRO-OVERLAY") {
		t.Fatalf("expected IntroView to render inside independent player window: %v", pt.Texts())
	}

	// Closing the player window stops the intro.
	router.PlayerWindowClosed()
	foundStop := false
	for _, ev := range events {
		if ev == "stop-intro" {
			foundStop = true
			break
		}
	}
	if !foundStop {
		t.Fatalf("expected PlayerWindowClosed to call StopIntro, got events %v", events)
	}

	// Back transition returns to navigation list cleanly.
	router.Back()
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("NAV-LIST") {
		t.Fatalf("expected nav list after back transition: %v", tt.Texts())
	}

	// Closing router closes player window.
	router.Close()
	if closedCount == 0 {
		t.Fatal("expected router.Close() to close the player window")
	}
}
