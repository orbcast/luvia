package tests

import (
	"context"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/detail"
	"luvia/apps/desktop/internal/episodes"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/watchlog"
)

// titleSource answers Detail, Episodes and Resolve from canned data so the
// title and player pages can be driven without a network.
type titleSource struct {
	detail   source.Detail
	episodes []source.Episode
	playback source.Playback
	resolves atomic.Int32
}

func (s *titleSource) ID() string   { return "fake" }
func (s *titleSource) Name() string { return "Fake Source" }
func (s *titleSource) Home(context.Context) (source.Home, error) {
	return source.Home{}, nil
}
func (s *titleSource) List(context.Context, source.ListQuery) (source.Page, error) {
	return source.Page{}, nil
}
func (s *titleSource) Detail(context.Context, source.Ref) (source.Detail, error) {
	return s.detail, nil
}
func (s *titleSource) Episodes(context.Context, source.Ref) ([]source.Episode, error) {
	return s.episodes, nil
}
func (s *titleSource) Resolve(context.Context, source.Episode, string) (source.Playback, error) {
	s.resolves.Add(1)
	return s.playback, nil
}
func (s *titleSource) Updates(context.Context, source.Day) ([]source.Update, error) {
	return nil, &source.Error{Kind: source.ErrUnsupported, Source: "fake", Op: "updates"}
}

func sampleTitle() (*titleSource, source.Ref) {
	ref := source.Ref{Source: "fake", ID: "d1"}
	episodes := make([]source.Episode, 10)
	for i := range episodes {
		episodes[i] = source.Episode{
			Media: ref, ID: "ep-" + itoa(i+1), Number: i + 1, Title: "Episode " + itoa(i+1),
		}
	}
	detail := source.Detail{
		Ref: ref, Title: "Cyberpunk Edgerunners 2", Kind: source.Anime, Year: 2026,
		Area: "Japan", Tags: []string{"Sci-Fi", "Action"}, Overview: "A return to Night City.",
		Remarks: "10 episodes", Actors: []string{"Actor A", "Actor B"}, Directors: []string{"Director X"},
		Cast: []source.CastMember{
			{Name: "Actor A", Role: "饰 甲"},
			{Name: "Actor B", Role: "饰 乙"},
		},
		Crew: []source.CastMember{
			{Name: "Director X", Role: "导演"},
		},
		EpisodeCount: 10,
	}
	return &titleSource{
		detail:   detail,
		episodes: episodes,
		playback: source.Playback{URL: "", Line: source.Line{ID: "l1", Label: "Line 1"},
			Lines: []source.Line{{ID: "l1", Label: "Line 1"}, {ID: "l2", Label: "Line 2"}}},
	}, ref
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [4]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func newDetailTester(t *testing.T, page *detail.Page) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(ui.DarkTheme())
		c.SetTheme(&theme)
		page.View(c)
	}, 1280, 900)
	tt.SetLocale("en")
	tt.Frame()
	return tt
}

// TestDetailBackButtonKeepsTheChromeLine covers where the way out sits: on the
// window's one chrome line, at the page's own gutter, so it reads as part of
// the copy it returns to instead of floating on a number of its own.
func TestDetailBackButtonKeepsTheChromeLine(t *testing.T) {
	src, ref := sampleTitle()
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	run := make(chan func(), 8)
	page := detail.New(detail.Deps{
		Source: src, Library: store, Run: func(fn func()) { run <- fn },
		OnPlay: func(source.Detail, []source.Episode, int) {},
		OnBack: func() {},
	})
	page.Open(ref)
	apply(t, run)

	for _, bar := range []ui.TitleBar{{}, {Height: 28, Bottom: 28, Left: 78}} {
		tt := ui.NewTester(func(c *ui.Context) {
			theme := design.Theme(ui.DarkTheme())
			c.SetTheme(&theme)
			page.View(c)
		}, 1180, 716)
		tt.SetTitleBar(bar)
		tt.SetLocale("en")
		tt.Frame()
		box, ok := tt.Find("Back")
		if !ok {
			t.Fatalf("the back button is missing in %v", tt.Texts())
		}
		if d := box.Y - design.ChromeTop(bar.Bottom); d < -1 || d > 1 {
			t.Fatalf("the back button starts at %v, not on the chrome line %v", box.Y, design.ChromeTop(bar.Bottom))
		}
		// The page's copy starts on the same gutter, so the button reads as
		// part of the column it returns to.
		copyBox, ok := tt.Find("Synopsis")
		if !ok {
			t.Fatalf("the page's copy is missing in %v", tt.Texts())
		}
		if box.X != copyBox.X {
			t.Fatalf("the back button starts at %v, not at the copy's gutter %v", box.X, copyBox.X)
		}
	}
}

func TestDetailRendersPlaysAndSwitchesTabs(t *testing.T) {
	src, ref := sampleTitle()
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	run := make(chan func(), 8)
	played, backed := -2, false
	page := detail.New(detail.Deps{
		Source: src, Library: store, Run: func(fn func()) { run <- fn },
		OnPlay: func(_ source.Detail, _ []source.Episode, i int) { played = i },
		OnBack: func() { backed = true },
	})
	page.Open(ref)
	apply(t, run)

	tt := newDetailTester(t, page)
	for _, text := range []string{"Cyberpunk Edgerunners 2", "Sci-Fi", "2026", "Play", "Episodes", "Overview", "Cast", "Crew"} {
		if !tt.HasText(text) {
			t.Fatalf("missing %q in %v", text, tt.Texts())
		}
	}

	if err := tt.Click("Play"); err != nil {
		t.Fatalf("play: %v", err)
	}
	if played != 0 {
		t.Fatalf("play opened episode %d, want 0", played)
	}

	// An episode row plays that episode. A band now takes a line of its own, so
	// a title of ten videos runs past the window and the row has to be scrolled
	// to before it can be pressed.
	for i := 0; i < 12; i++ {
		tt.Scroll(200, 400, 0, 120)
		tt.Frame()
	}
	if err := tt.Click("Episode 2"); err != nil {
		t.Fatalf("episode: %v", err)
	}
	if played != 1 {
		t.Fatalf("episode click played %d, want 1", played)
	}

	// The cast tab swaps the body to the actor list.
	if err := tt.Click("Cast"); err != nil {
		t.Fatalf("cast tab: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Actor A") {
		t.Fatalf("cast tab did not list actors: %v", tt.Texts())
	}
	// The role each actor plays sits beside the name, so the tab says who
	// plays whom instead of listing bare names.
	if !tt.HasText("饰 甲") || !tt.HasText("饰 乙") {
		t.Fatalf("cast tab did not show the roles: %v", tt.Texts())
	}
	// The crew tab carries the job each member did.
	if err := tt.Click("Crew"); err != nil {
		t.Fatalf("crew tab: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Director X") || !tt.HasText("导演") {
		t.Fatalf("crew tab did not show the jobs: %v", tt.Texts())
	}

	if err := tt.Click("Back"); err != nil {
		t.Fatalf("back: %v", err)
	}
	if !backed {
		t.Fatal("back did not call OnBack")
	}
}

// varietyEpisodes is what a variety source hands over: names that carry the
// issue in the title rather than in a number field, and a few videos that carry
// no issue at all.
func varietyEpisodes() []source.Episode {
	ref := source.Ref{Source: "fake", ID: "d1"}
	titles := []string{
		"2026-09-05 杀青特辑",
		"2026-10-01 下先导",
		"2026-10-12 第1期 上 泼水猎词正片",
		"2026-10-18 第2期 下 泼水猎词纯享",
		"20261024",
		"2026-11-02 第4期 加更",
	}
	list := make([]source.Episode, len(titles))
	for i, title := range titles {
		list[i] = source.Episode{Media: ref, ID: "ep-" + itoa(i+1), Title: title}
	}
	return list
}

// openDetail builds the title page over the canned source and returns it with
// its tester.
func openDetail(t *testing.T, src *titleSource, ref source.Ref) *ui.Tester {
	t.Helper()
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	run := make(chan func(), 8)
	page := detail.New(detail.Deps{
		Source: src, Library: store, Run: func(fn func()) { run <- fn },
		OnPlay: func(source.Detail, []source.Episode, int) {},
		OnBack: func() {},
	})
	page.Open(ref)
	apply(t, run)
	return newDetailTester(t, page)
}

// TestDetailReadsTheIssueFromTheName covers a grid over a source that keeps the
// issue in the title: the cell says the issue its own name carries, and what the
// video is about, instead of reading both as episode zero.
func TestDetailReadsTheIssueFromTheName(t *testing.T) {
	src, ref := sampleTitle()
	src.detail.Kind = source.Variety
	src.episodes = varietyEpisodes()
	src.detail.EpisodeCount = len(src.episodes)
	tt := openDetail(t, src, ref)

	for _, want := range []string{"Issue 1", "Issue 2", "泼水猎词"} {
		if !tt.HasText(want) {
			t.Fatalf("the grid is missing %q: %v", want, tt.Texts())
		}
	}
	// The issue comes from the name, never from a number the source left at
	// zero: a video with no issue is a special, not episode zero.
	if tt.HasText("Episode 0") {
		t.Fatalf("a cell still counts an unnumbered video as episode zero: %v", tt.Texts())
	}
}

// TestDetailSaysWhatAnUnnumberedVideoIs covers the videos a source files under
// no issue: the cell says what it is, so it is not mistaken for an episode that
// was numbered zero.
func TestDetailSaysWhatAnUnnumberedVideoIs(t *testing.T) {
	src, ref := sampleTitle()
	src.detail.Kind = source.Variety
	src.episodes = varietyEpisodes()
	src.detail.EpisodeCount = len(src.episodes)
	tt := openDetail(t, src, ref)

	if !tt.HasText("Specials") {
		t.Fatalf("the unnumbered videos have no name: %v", tt.Texts())
	}
	if !tt.HasText("杀青特辑") {
		t.Fatalf("the unnumbered video lost what it is about: %v", tt.Texts())
	}
}

// TestDetailKeepsTheNameOutOfTheHead covers a cell that says the same thing
// twice: the issue and the date already head it, so the row under it carries
// only what is left of the name rather than the whole name again.
func TestDetailKeepsTheNameOutOfTheHead(t *testing.T) {
	src, ref := sampleTitle()
	src.detail.Kind = source.Variety
	src.episodes = []source.Episode{
		{Media: ref, ID: "ep-1", Title: "2026-10-12 第1期 上 泼水猎词正片"},
		{Media: ref, ID: "ep-2", Title: "2026-10-13 第2期 上 别的节目正片"},
	}
	src.detail.EpisodeCount = 2
	tt := openDetail(t, src, ref)

	if n := strings.Count(strings.Join(tt.Texts(), " "), "2026-10-12"); n != 1 {
		t.Fatalf("the day is printed %d times, want once beside the versions of that day: %v", n, tt.Texts())
	}
	if tt.HasText("第1期") {
		t.Fatalf("the row repeats the issue its own band already says: %v", tt.Texts())
	}
	if !tt.HasText("泼水猎词") {
		t.Fatalf("the cell dropped what the video is about: %v", tt.Texts())
	}
	if !tt.HasText("Issue 1") {
		t.Fatalf("the cell is not headed by its issue: %v", tt.Texts())
	}
}

// TestDetailNamesTheVersionOfAnIssue covers the second line of a cell: an issue
// carries many videos, and the line under the issue says which one this is
// rather than printing the issue again.
func TestDetailNamesTheVersionOfAnIssue(t *testing.T) {
	src, ref := sampleTitle()
	src.detail.Kind = source.Variety
	src.episodes = []source.Episode{
		{Media: ref, ID: "ep-1", Title: "2026-11-02 第4期 加更"},
		{Media: ref, ID: "ep-2", Title: "2026-11-03 第5期 加更"},
	}
	src.detail.EpisodeCount = 2
	tt := openDetail(t, src, ref)

	if !tt.HasText("Extras") {
		t.Fatalf("the cell does not say which cut it is: %v", tt.Texts())
	}
	if n := strings.Count(strings.Join(tt.Texts(), " "), "2026-11-02"); n != 1 {
		t.Fatalf("the date is printed %d times, want once beside the versions of that day: %v", n, tt.Texts())
	}
	if tt.HasText("第4期") {
		t.Fatalf("the row repeats the issue its own band already says: %v", tt.Texts())
	}
}

// TestDetailLeavesADateWithoutPunctuationOut covers a source that writes the day
// as a run of digits: it is a date, so the cell does not print it as a subject.
func TestDetailLeavesADateWithoutPunctuationOut(t *testing.T) {
	src, ref := sampleTitle()
	src.episodes = []source.Episode{
		{Media: ref, ID: "ep-1", Title: "20261024"},
		{Media: ref, ID: "ep-2", Title: "20261025"},
	}
	src.detail.EpisodeCount = 2
	tt := openDetail(t, src, ref)

	if tt.HasText("20261024") {
		t.Fatalf("the grid prints a bare date as a subject: %v", tt.Texts())
	}
}

// TestDetailGroupsTheDaysOfOneIssue covers a variety source that spreads one
// issue over several days: the issue is named once, and the days under it are
// what tell its videos apart.
func TestDetailGroupsTheDaysOfOneIssue(t *testing.T) {
	src, ref := sampleTitle()
	src.detail.Kind = source.Variety
	src.episodes = []source.Episode{
		{Media: ref, ID: "e1", Title: "2026-11-28 第8期 上 泼水猎词正片"},
		{Media: ref, ID: "e2", Title: "2026-11-29 第8期 下 泼水猎词正片"},
		{Media: ref, ID: "e3", Title: "2026-11-30 第8期 加更 接力英语番外"},
		{Media: ref, ID: "e4", Title: "2026-12-01 第8期 加更 秀导传声筒"},
	}
	src.detail.EpisodeCount = len(src.episodes)
	tt := openDetail(t, src, ref)

	names := strings.Join(tt.Texts(), " ")
	if n := strings.Count(names, "Issue 8"); n != 1 {
		t.Fatalf("the issue is named %d times for four days of one issue: %v", n, tt.Texts())
	}
	for _, day := range []string{"2026-11-28", "2026-12-01"} {
		if !strings.Contains(names, day) {
			t.Fatalf("the day %q is missing under its issue: %v", day, tt.Texts())
		}
	}
}

// seriesEpisodes is what a series source hands over: one video per episode, the
// number carried by the name rather than by a field, which is how most rules
// list a season.
func seriesEpisodes(count int) []source.Episode {
	ref := source.Ref{Source: "fake", ID: "d1"}
	list := make([]source.Episode, count)
	for i := range list {
		list[i] = source.Episode{
			Media: ref, ID: "ep-" + itoa(i+1), Title: "第" + itoa(i+1) + "集 失物招领处",
		}
	}
	return list
}

// TestDetailNumbersASeriesAsAMatrix covers what a drama needs: a season counts
// up one episode per number, so the page draws a matrix of numbers instead of
// putting every episode in a band of its own. The band says "Issue 1" over a
// single video for a drama, which is the shape of a variety show imposed on a
// show that has no issues.
func TestDetailNumbersASeriesAsAMatrix(t *testing.T) {
	src, ref := sampleTitle()
	src.detail.Kind = source.Series
	src.detail.Title = "失物招领处"
	src.episodes = seriesEpisodes(12)
	src.detail.EpisodeCount = len(src.episodes)
	tt := openDetail(t, src, ref)

	names := strings.Join(tt.Texts(), " ")
	if strings.Contains(names, "Issue") {
		t.Fatalf("a drama is banded by issue: %v", tt.Texts())
	}
	for _, episode := range []string{"Episode 1", "Episode 6", "Episode 12"} {
		if !tt.HasText(episode) {
			t.Fatalf("the matrix lost %q: %v", episode, tt.Texts())
		}
	}
	// The number is the whole of a cell, and the page no longer repeats the
	// title in a second "Now:" line.
	if n := strings.Count(names, "失物招领处"); n != 1 {
		t.Fatalf("the cells repeat the episode name: it appears %d times, want 1: %v", n, tt.Texts())
	}
}

// TestDetailPlaysAnEpisodeFromTheMatrix covers the cell doing its job: a number
// in the matrix opens the episode it stands for, addressed by the position the
// source listed the video in rather than by the number printed on it.
func TestDetailPlaysAnEpisodeFromTheMatrix(t *testing.T) {
	src, ref := sampleTitle()
	src.detail.Kind = source.Series
	src.episodes = seriesEpisodes(12)
	src.detail.EpisodeCount = len(src.episodes)

	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	run := make(chan func(), 8)
	played := -2
	page := detail.New(detail.Deps{
		Source: src, Library: store, Run: func(fn func()) { run <- fn },
		OnPlay: func(_ source.Detail, _ []source.Episode, i int) { played = i },
		OnBack: func() {},
	})
	page.Open(ref)
	apply(t, run)
	tt := newDetailTester(t, page)

	for i := 0; i < 12; i++ {
		tt.Scroll(200, 400, 0, 120)
		tt.Frame()
	}
	if err := tt.Click("Episode 5"); err != nil {
		t.Fatalf("episode cell: %v", err)
	}
	if played != 4 {
		t.Fatalf("the cell for episode 5 played index %d, want 4", played)
	}
}

// TestDetailKeepsASeriesSpecialOutOfTheMatrix covers a source that lists an extra
// beside a season: the extra has no number, so it gets no cell, and the matrix
// stays a count of episodes from one to the last one the source listed.
func TestDetailKeepsASeriesSpecialOutOfTheMatrix(t *testing.T) {
	src, ref := sampleTitle()
	src.detail.Kind = source.Series
	src.episodes = append(seriesEpisodes(3), source.Episode{
		Media: ref, ID: "sp-1", Title: "幕后花絮",
	})
	src.detail.EpisodeCount = len(src.episodes)
	tt := openDetail(t, src, ref)

	if !tt.HasText("Episode 3") {
		t.Fatalf("the matrix lost its last episode: %v", tt.Texts())
	}
	// The special is still reachable, named for what it is under the matrix.
	if !tt.HasText("Specials") {
		t.Fatalf("the special has no place on the page: %v", tt.Texts())
	}
	if !tt.HasText("幕后花絮") {
		t.Fatalf("the special lost its name: %v", tt.Texts())
	}
}

// TestDetailFallsBackToTheItemsWhenTheKindIsUnknown covers the source that states
// no media kind at all: nothing outside the items can settle the shape, so the
// videos have to, and a season that counts up still reads as a matrix.
func TestDetailFallsBackToTheItemsWhenTheKindIsUnknown(t *testing.T) {
	src, ref := sampleTitle()
	src.detail.Kind = ""
	src.episodes = seriesEpisodes(8)
	src.detail.EpisodeCount = len(src.episodes)
	tt := openDetail(t, src, ref)

	if !tt.HasText("Episode 8") {
		t.Fatalf("an untyped season did not fall back to the matrix: %v", tt.Texts())
	}
}

// TestDetailSetsTheMatrixSixAcross covers the matrix's one geometric promise: a
// row holds six numbers and the seventh starts the next row. The cells used to
// take a sixth of the row as a percentage basis, which a wrapping row does not
// break on, so a season of six came out five across with the sixth alone on a
// line of its own, stretched to the full width.
func TestDetailSetsTheMatrixSixAcross(t *testing.T) {
	for _, count := range []int{6, 7, 12, 23} {
		src, ref := sampleTitle()
		src.detail.Kind = source.Series
		src.episodes = seriesEpisodes(count)
		src.detail.EpisodeCount = count
		tt := openDetail(t, src, ref)

		rows := map[float32][]int{}
		var order []float32
		for i := 1; i <= count; i++ {
			box, ok := tt.Find("Episode " + itoa(i))
			if !ok {
				t.Fatalf("%d episodes: episode %d is not in the matrix: %v", count, i, tt.Texts())
			}
			if _, seen := rows[box.Y]; !seen {
				order = append(order, box.Y)
			}
			rows[box.Y] = append(rows[box.Y], i)
		}
		// The matrix's own six-across, written out here: the test stands for
		// what a viewer sees, so it must not read the constant the code lays
		// the grid out with.
		const across = 6
		for at, y := range order {
			want := across
			if rest := count - at*across; rest < want {
				want = rest
			}
			if got := len(rows[y]); got != want {
				t.Fatalf("%d episodes: the row at y=%v holds %d numbers (%v), want %d",
					count, y, got, rows[y], want)
			}
		}
	}
}

// TestDetailGivesEveryMatrixCellTheSameWidth covers the cell taking its share of
// the row rather than the row's whole width: a lone number at the end of a season
// must not stretch across it.
func TestDetailGivesEveryMatrixCellTheSameWidth(t *testing.T) {
	src, ref := sampleTitle()
	src.detail.Kind = source.Series
	src.episodes = seriesEpisodes(7)
	src.detail.EpisodeCount = 7
	tt := openDetail(t, src, ref)

	first, ok := tt.Find("Episode 1")
	if !ok {
		t.Fatalf("episode 1 is not in the matrix: %v", tt.Texts())
	}
	last, ok := tt.Find("Episode 7")
	if !ok {
		t.Fatalf("episode 7 is not in the matrix: %v", tt.Texts())
	}
	if first.W != last.W {
		t.Fatalf("the cells are %v and %v wide, want one width", first.W, last.W)
	}
	if first.X != last.X {
		t.Fatalf("the second row starts at %v, want the first cell's %v", last.X, first.X)
	}
}

// TestDetailVarietyFiltersByIssueAndLeftAlignsRows covers the domestic-style
// variety picker: issue pills narrow the list to one issue, kind pills filter
// cuts, and episode rows align beside the date column instead of centering.
func TestDetailVarietyFiltersByIssueAndLeftAlignsRows(t *testing.T) {
	src, ref := sampleTitle()
	src.detail.Kind = source.Variety
	src.episodes = []source.Episode{
		{Media: ref, ID: "e1", Title: "2026-10-12 第1期 上 泼水猎词正片"},
		{Media: ref, ID: "e2", Title: "2026-10-18 第2期 下 越野挑战纯享"},
		{Media: ref, ID: "e3", Title: "2026-11-02 第4期 加更 幕后彩蛋"},
	}
	src.detail.EpisodeCount = len(src.episodes)
	tt := openDetail(t, src, ref)

	dateBox, ok := tt.Find("2026-10-12")
	if !ok {
		t.Fatalf("date column missing: %v", tt.Texts())
	}
	rowBox, ok := tt.Find("泼水猎词")
	if !ok {
		t.Fatalf("episode subject missing: %v", tt.Texts())
	}
	// The subject must sit right beside the date column, not centered in the 1280px window.
	if gap := rowBox.X - (dateBox.X + dateBox.W); gap < 0 || gap > 180 {
		t.Fatalf("episode row starts at %v (date ends at %v), expected left-aligned beside date",
			rowBox.X, dateBox.X+dateBox.W)
	}

	if err := tt.Click("Issue 2"); err != nil {
		t.Fatalf("click issue pill: %v", err)
	}
	tt.Frame()
	if !tt.HasText("越野挑战") || tt.HasText("泼水猎词") {
		t.Fatalf("issue filter did not isolate Issue 2: %v", tt.Texts())
	}

	if err := tt.Click("Extras"); err != nil {
		t.Fatalf("click kind filter: %v", err)
	}
	tt.Frame()
	if !tt.HasText("幕后") || tt.HasText("越野挑战") {
		t.Fatalf("kind filter did not switch to Extras and reset issue filter: %v", tt.Texts())
	}
}

// TestDetailVarietyShowsEpisodeDurationsFromSourceAndWatchLog verifies that
// episode rows show durations reported by the source, and fall back to the
// local watch log once an episode has been played.
func TestDetailVarietyShowsEpisodeDurationsFromSourceAndWatchLog(t *testing.T) {
	src, ref := sampleTitle()
	src.detail.Kind = source.Variety
	src.episodes = []source.Episode{
		{Media: ref, ID: "e1", Title: "2026-10-12 第1期 上 泼水猎词正片", Duration: 18*time.Minute + 42*time.Second},
		{Media: ref, ID: "e2", Title: "2026-10-12 第1期 下 越野挑战纯享"},
	}
	src.detail.EpisodeCount = len(src.episodes)

	watchPath := filepath.Join(t.TempDir(), "watch.json")
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	run := make(chan func(), 8)
	page := detail.New(detail.Deps{
		Source: src, Library: store, WatchPath: watchPath,
		Run:    func(fn func()) { run <- fn },
		OnBack: func() {},
	})
	page.Open(ref)
	apply(t, run)
	tt := newDetailTester(t, page)

	if !tt.HasText("18:42") {
		t.Fatalf("source duration missing from episode row: %v", tt.Texts())
	}
	if tt.HasText("1:05:20") {
		t.Fatalf("unexpected duration before watch log recorded it: %v", tt.Texts())
	}

	log := watchlog.Open(watchPath)
	key2 := episodes.Key(1, episodes.PartBottom, episodes.KindPure)
	if err := log.Record(ref, key2, 1*time.Hour+5*time.Minute+20*time.Second, false, time.Now()); err != nil {
		t.Fatalf("record watch log: %v", err)
	}
	page.RefreshWatch()
	tt.Frame()

	if !tt.HasText("1:05:20") {
		t.Fatalf("watch log duration missing after RefreshWatch: %v", tt.Texts())
	}
}
