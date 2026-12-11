package tests

import (
	"context"
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/player"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/locales"
)

// refusingSource is a source whose resolve fails the way the engine says it
// did, so the stage can be asked what it makes of each kind of failure.
type refusingSource struct {
	*titleSource
	err error
}

func (s *refusingSource) Resolve(context.Context, source.Episode, string) (source.Playback, error) {
	return source.Playback{}, s.err
}

// failingStage opens the first episode of a source that refuses to resolve it
// and draws the page once.
func failingStage(t *testing.T, err error) (*ui.Tester, *player.Page) {
	t.Helper()
	base, _ := sampleTitle()
	src := &refusingSource{titleSource: base, err: err}
	store, err2 := library.Open("")
	if err2 != nil {
		t.Fatal(err2)
	}
	run := make(chan func(), 8)
	page := player.New(player.Deps{
		Source: src, Library: store, Run: func(fn func()) { run <- fn },
		OnBack: func() {},
		OpenVideo: func(string) (*ui.VideoPlayer, error) {
			t.Fatal("a resolve that failed opened a stream")
			return nil, nil
		},
	})
	page.Open(base.detail, base.episodes, 0)
	drain(t, run)
	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(ui.DarkTheme())
		c.SetTheme(&theme)
		page.View(c)
	}, 1280, 900)
	tt.SetLocale("en")
	tt.Frame()
	return tt, page
}

// A resolve that failed because the machine has no value for the key the rule
// names says so: the reader is told which fix is theirs, instead of reading the
// engine's diagnostic as a bug in the app.
func TestPlayerAsksForTheKeyAMissingCredentialNeeds(t *testing.T) {
	tt, _ := failingStage(t, &source.Error{
		Kind: source.ErrMissingCredential, Source: "fake", Op: "resolve",
		Detail: `sign.secret "LUVIA_TEST_KEY" is not set in the environment`,
	})
	if m := locales.In("en"); !tt.HasText(m.AccessKeyNeeded()) {
		t.Fatalf("a missing credential is not reported as a missing key: %v", tt.Texts())
	}
}

// A key the upstream refused is the same fix from the stage: the reader renews
// the key rather than waiting for the site to change its mind.
func TestPlayerAsksForTheKeyAnUnauthorizedResolveNeeds(t *testing.T) {
	tt, _ := failingStage(t, &source.Error{
		Kind: source.ErrUnauthorized, Source: "fake", Op: "resolve",
	})
	if m := locales.In("en"); !tt.HasText(m.AccessKeyNeeded()) {
		t.Fatalf("a refused key is not reported as a missing key: %v", tt.Texts())
	}
}

// A source that timed out or could not be reached is a network problem, and the
// stage says so rather than naming playback as the failure.
func TestPlayerReportsAnUnreachableSource(t *testing.T) {
	for _, kind := range []source.ErrorKind{
		source.ErrNetwork, source.ErrTimeout, source.ErrRateLimited,
	} {
		tt, _ := failingStage(t, &source.Error{Kind: kind, Source: "fake", Op: "resolve"})
		if m := locales.In("en"); !tt.HasText(m.SourceUnreachable()) {
			t.Fatalf("a %s resolve is not reported as unreachable: %v", kind, tt.Texts())
		}
	}
}

// Every line of the episode failing to produce an address is the episode's own
// word: there is nothing to play, which is not the same as playback breaking.
func TestPlayerReportsAnEpisodeWithNoPlayableLine(t *testing.T) {
	tt, _ := failingStage(t, &source.Error{
		Kind: source.ErrNoPlayableLine, Source: "fake", Op: "resolve",
	})
	if m := locales.In("en"); !tt.HasText(m.EpisodeUnavailable()) {
		t.Fatalf("an episode with no line is not reported as unavailable: %v", tt.Texts())
	}
}

// A failure the engine did not classify keeps the engine's own words: a rule
// that describes its requests wrongly is a diagnostic the reader can act on,
// and a generic playback failure would hide it.
func TestPlayerKeepsTheWordsOfAnUnclassifiedFailure(t *testing.T) {
	tt, _ := failingStage(t, errors.New("test: the rule names a step that does not exist"))
	if !tt.HasText("test: the rule names a step that does not exist") {
		t.Fatalf("an unclassified failure lost the engine's words: %v", tt.Texts())
	}
	if tt.HasText(locales.In("en").PlaybackFailed()) {
		t.Fatalf("an unclassified failure reads as generic playback failure: %v", tt.Texts())
	}
}

// The notice is decided from the kind the source attached, never from the text
// of the error: a message that happens to mention a key is still a plain
// failure.
func TestPlayerDoesNotReadTheKindOutOfTheMessage(t *testing.T) {
	tt, _ := failingStage(t, errors.New("missing credential: LUVIA_TEST_KEY"))
	if m := locales.In("en"); tt.HasText(m.AccessKeyNeeded()) {
		t.Fatalf("the stage read a kind out of an error message: %v", tt.Texts())
	}
}
