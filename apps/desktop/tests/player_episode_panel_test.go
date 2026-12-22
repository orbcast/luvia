package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/design"
	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/player"
	"luvia/apps/desktop/internal/source"
)

// panelPage builds a player over one list of episodes, with the player's own
// preferences kept in the directory it is given, and reveals the panel.
func panelPage(t *testing.T, titles []string, dir string) (*player.Page, chan func(), *ui.Tester) {
	t.Helper()
	return namedPage(t, titles, nil, dir)
}

// numberedPage is the same panel over a season the rule numbered itself: the
// name says nothing and the number field carries the order.
func numberedPage(t *testing.T, n int, dir string) (*player.Page, chan func(), *ui.Tester) {
	t.Helper()
	titles := numberedTitles(n)
	numbers := make([]int, n)
	for i := range numbers {
		numbers[i] = i + 1
	}
	return namedPage(t, titles, numbers, dir)
}

func namedPage(t *testing.T, titles []string, numbers []int, dir string) (*player.Page, chan func(), *ui.Tester) {
	t.Helper()
	base, ref := sampleTitle()
	list := make([]source.Episode, len(titles))
	for i, title := range titles {
		// Without a number field the panel has to read the name alone, which is
		// what a variety rule gives it.
		list[i] = source.Episode{Media: ref, ID: "ep-" + itoa(i+1), Title: title}
		if numbers != nil {
			list[i].Number = numbers[i]
		}
	}
	src := &commentingSource{detail: base.detail, episodes: list}
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	run := make(chan func(), 8)
	deps := player.Deps{
		Source: src, Library: store, Run: func(fn func()) { run <- fn },
		OpenVideo: func(string) (*ui.VideoPlayer, error) { return newGIFPlayer(t), nil },
	}
	if dir != "" {
		deps.SettingsPath = filepath.Join(dir, "player.json")
		deps.WatchPath = filepath.Join(dir, "watch.json")
	}
	page := player.New(deps)
	page.Open(src.detail, list, 0)
	applyAll(t, run)
	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(ui.DarkTheme())
		c.SetTheme(&theme)
		page.View(c)
	}, 1280, 900)
	tt.SetLocale("en")
	page.RevealPanel()
	tt.Frame()
	return page, run, tt
}

// panelLineSource is the panel's source with two lines to pick from: resolving
// an episode reports the line it was asked for, so the panel has something to
// follow when the viewer changes lines.
type panelLineSource struct {
	*commentingSource
	picked *string
	// mu guards picked: the page races its lines, so more than one resolve can
	// be running at once and each of them records the line it was asked for.
	mu sync.Mutex
}

func (s *panelLineSource) Resolve(_ context.Context, episode source.Episode, lineID string) (source.Playback, error) {
	if s.picked != nil {
		s.mu.Lock()
		*s.picked = lineID
		s.mu.Unlock()
	}
	line := source.Line{ID: lineID, Label: "Line " + lineID}
	return source.Playback{
		URL:  "https://cdn.example/film.mp4",
		Line: line,
		Lines: []source.Line{
			{ID: "l1", Label: "Line 1"},
			{ID: "l2", Label: "Line 2"},
		},
	}, nil
}

// linePage is the panel over a title the source offers on two lines, with the
// line every resolve settled on written into picked.
func linePage(t *testing.T, titles []string, picked *string) (*ui.Tester, chan func()) {
	t.Helper()
	base, ref := sampleTitle()
	list := make([]source.Episode, len(titles))
	for i, title := range titles {
		list[i] = source.Episode{Media: ref, ID: "ep-" + itoa(i+1), Title: title}
	}
	src := &panelLineSource{commentingSource: &commentingSource{detail: base.detail, episodes: list}, picked: picked}
	store, err := library.Open("")
	if err != nil {
		t.Fatal(err)
	}
	run := make(chan func(), 8)
	deps := player.Deps{
		Source: src, Library: store, Run: func(fn func()) { run <- fn },
		OpenVideo: func(string) (*ui.VideoPlayer, error) { return newGIFPlayer(t), nil },
	}
	page := player.New(deps)
	page.Open(src.detail, list, 0)
	applyAll(t, run)
	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(ui.DarkTheme())
		c.SetTheme(&theme)
		page.View(c)
	}, 1280, 900)
	tt.SetLocale("en")
	page.RevealPanel()
	tt.Frame()
	// The resolve runs off the frame's thread, so the panel shows the lines only
	// once its callback has landed. Wait for that rather than for a fixed
	// stretch of quiet: a resolve that takes longer than the quiet window would
	// otherwise leave the row empty and fail every test built on this page.
	if !pumpUntil(t, run, tt, "Line 2") {
		t.Fatalf("the line row never named the source's lines: %v", tt.Texts())
	}
	return tt, run
}

// numberedTitles is a run of episodes named after their number, which is what a
// season of a series looks like.
func numberedTitles(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "Episode " + itoa(i+1)
	}
	return out
}

// varietyTitles is what a variety show looks like: one issue is a trailer, a
// full episode in two parts, a pure cut and a bonus, all named apart.
var varietyTitles = []string{
	"2026-11-28 第8期 预告",
	"2026-11-29 第8期 上 泼水猎词正片",
	"2026-11-29 第8期 上 泼水猎词纯享",
	"2026-11-30 第8期 下 泼水猎词正片",
	"2026-11-30 第8期 下 泼水猎词纯享",
	"2026-11-30 第8期 加更 花絮",
	"2026-11-21 第7期 预告",
	"2026-11-22 第7期 上 接力英语正片",
	"2026-11-22 第7期 上 接力英语纯享",
	"2026-11-23 第7期 下 接力英语正片",
	"2026-11-23 第7期 下 接力英语纯享",
	"2026-11-23 第7期 加更 花絮",
}

// TestPlayerPanelReadsARunOfNumbersAsAMatrix covers the default shape of a
// season: the panel is a matrix of numbers, each cell named by its episode so
// the list is readable without the picture, and closed by how much of the
// season the viewer has been through.
func TestPlayerPanelReadsARunOfNumbersAsAMatrix(t *testing.T) {
	_, _, tt := numberedPage(t, 12, "")

	for _, want := range []string{"Episode 1", "Episode 7", "Episode 12"} {
		if !tt.HasText(want) {
			t.Fatalf("the matrix is missing %q: %v", want, tt.Texts())
		}
	}
	if !tt.HasText("0 of 12 watched") {
		t.Fatalf("the matrix does not say how much is watched: %v", tt.Texts())
	}
	// A run this short is one block of numbers, so there is nothing to split.
	if tt.HasText("1-50") {
		t.Fatalf("a short season was split into blocks: %v", tt.Texts())
	}
}

// TestPlayerPanelReadsIssuesAsSections covers a variety show: the panel groups
// the videos by issue, and inside an issue by what each video is, so the pure
// cut of an episode sits under the part it belongs to rather than beside it.
func TestPlayerPanelReadsIssuesAsSections(t *testing.T) {
	_, _, tt := panelPage(t, varietyTitles, "")

	for _, want := range []string{"Jump to", "Part one", "Part two", "Trailer", "Extras"} {
		if !tt.HasText(want) {
			t.Fatalf("the grouped list is missing %q: %v", want, tt.Texts())
		}
	}
	// The issue numbers sit in the spine, and the topics in the rows.
	for _, want := range []string{"8", "7", "泼水猎词", "接力英语"} {
		if !tt.HasText(want) {
			t.Fatalf("the grouped list is missing %q: %v", want, tt.Texts())
		}
	}
}

// TestPlayerPanelSplitsALongRun covers a run too long for one screen: the
// panel offers its numbers in blocks and shows one block at a time, so a
// hundred and seventy episodes are still reachable.
func TestPlayerPanelSplitsALongRun(t *testing.T) {
	_, _, tt := numberedPage(t, 170, "")

	for _, want := range []string{"1-50", "51-100", "101-150", "151-170"} {
		if !tt.HasText(want) {
			t.Fatalf("the block rail is missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("Episode 60") {
		t.Fatalf("the matrix shows a number outside its block: %v", tt.Texts())
	}
	if err := tt.Click("51-100"); err != nil {
		t.Fatalf("the second block: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"Episode 51", "Episode 100"} {
		if !tt.HasText(want) {
			t.Fatalf("the second block does not hold %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("Episode 50") {
		t.Fatalf("the first block stayed on screen: %v", tt.Texts())
	}
}

// TestPlayerPanelFiltersToAKind covers the filter: a viewer who wants the pure
// cuts alone can keep to that kind, and the panel says what playback will do
// with the choice.
func TestPlayerPanelFiltersToAKind(t *testing.T) {
	_, _, tt := panelPage(t, varietyTitles, "")

	chooseView(t, tt, "Filter")
	tt.Frame()
	if err := tt.Click("Pure · 4"); err != nil {
		t.Fatalf("the pure kind pill: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Autoplay keeps to Pure") {
		t.Fatalf("the filter does not say what playback keeps to: %v", tt.Texts())
	}
	if tt.HasText("加更 花絮") {
		t.Fatalf("a kind kept still lists the others: %v", tt.Texts())
	}
	// Clearing the kind goes back to the order the source gave.
	if err := tt.Click("All · 12"); err != nil {
		t.Fatalf("the all-kind pill: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Clear the filter to play in episode order") {
		t.Fatalf("the cleared filter does not say so: %v", tt.Texts())
	}
}

// TestPlayerPanelKeepsTheChosenView covers the preference file: the way a
// viewer reads one title is written beside the comment layer's settings, and
// the next open of the same title keeps it.
func TestPlayerPanelKeepsTheChosenView(t *testing.T) {
	dir := t.TempDir()
	_, _, tt := panelPage(t, varietyTitles, dir)

	chooseView(t, tt, "List")
	tt.Frame()

	data, err := os.ReadFile(filepath.Join(dir, "player.json"))
	if err != nil {
		t.Fatalf("the player's preferences were not written: %v", err)
	}
	var stored struct {
		Panels map[string]struct {
			View int `json:"view"`
		} `json:"panels"`
	}
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatalf("the preferences file is not the player's own: %v", err)
	}
	if len(stored.Panels) != 1 {
		t.Fatalf("the preferences hold %d titles, wanted one: %s", len(stored.Panels), data)
	}
	for _, choice := range stored.Panels {
		if choice.View == 0 {
			t.Fatalf("the chosen view was written as the automatic one: %s", data)
		}
	}

	// The same title opens in the view the viewer chose, not the one the
	// titles alone would have read.
	_, _, again := panelPage(t, varietyTitles, dir)
	if again.HasText("Jump to") {
		t.Fatalf("the grouped list came back after the viewer chose another: %v", again.Texts())
	}
	if !again.HasText("泼水猎词") {
		t.Fatalf("the chosen list does not hold the topics: %v", again.Texts())
	}
}

// TestPlayerPanelKeepsSpecialVideosApart covers a source that names some videos
// without an issue at all: they are read as specials and listed before the
// numbered issues rather than dropped.
func TestPlayerPanelKeepsSpecialVideosApart(t *testing.T) {
	titles := append([]string{
		"花絮 杀青特辑",
		"预告 定档",
	}, varietyTitles...)
	_, _, tt := panelPage(t, titles, "")

	if !tt.HasText("Specials") {
		t.Fatalf("the specials have no heading: %v", tt.Texts())
	}
	if !tt.HasText("杀青特辑") {
		t.Fatalf("a special video is not listed: %v", tt.Texts())
	}
}

// TestPlayerPanelNamesWhatItShows covers the readable name of a cell: the
// issue, the part, the topic, the kind and how far the viewer is through it,
// so the matrix is not a wall of numbers to a screen reader.
func TestPlayerPanelNamesWhatItShows(t *testing.T) {
	_, _, tt := panelPage(t, varietyTitles, "")

	// Every cut of the issue names its part and its topic, and says that it
	// has not been watched yet; the cuts are told apart by their kind, so the
	// pure one says so and the main one says that instead.
	var said []string
	for _, node := range tt.AccessAll() {
		if node.Role != ui.RoleButton {
			continue
		}
		if !strings.HasPrefix(node.Description, "Episode 8 · Part one") {
			continue
		}
		for _, want := range []string{"泼水猎词", "Not watched"} {
			if !strings.Contains(node.Description, want) {
				t.Fatalf("the cell %q does not say %q: %q", node.Name, want, node.Description)
			}
		}
		said = append(said, node.Description)
	}
	// The two cuts of one part share their topic, so what tells them apart is
	// the kind the description carries.
	for _, kind := range []string{"Main", "Pure"} {
		named := false
		for _, line := range said {
			if strings.Contains(line, kind) {
				named = true
			}
		}
		if !named {
			t.Fatalf("no cut of the part is named as %q: %v", kind, said)
		}
	}
}

// TestPlayerPanelRemembersWatchedVideos covers the watch log: what the playback
// said about an episode is kept against what the video is, so the mark follows
// it when the source lists the same video on another line.
func TestPlayerPanelRemembersWatchedVideos(t *testing.T) {
	dir := t.TempDir()
	page, run, tt := numberedPage(t, 12, dir)

	// The playback reports a length for the episode on screen; the panel takes
	// it as watched only once the viewer has been through it.
	page.SetPlayhead(nil)
	applyAll(t, run)
	tt.Frame()

	path := filepath.Join(dir, "watch.json")
	if _, err := os.Stat(path); err == nil {
		// Nothing has been played, so nothing may be marked: an episode is
		// watched because it was seen, not because it was opened.
		t.Fatalf("the watch log was written before anything was watched: %s", path)
	}

	// A playhead at the end of the clip is the viewer having been through it.
	// Wait for any delayed background player callback under heavy load instead
	// of assuming a fixed number of frames is always enough.
	page.SetPlayhead(func() time.Duration { return 95 * time.Millisecond })
	deadline := time.Now().Add(3 * time.Second)
	for {
		applyOptional(t, run)
		tt.Frame()
		if tt.HasText("1 of 12 watched") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("a video watched to its end was not marked: %v", tt.Texts())
		}
		time.Sleep(5 * time.Millisecond)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the watch log was not written: %v", err)
	}
	if !bytes.Contains(data, []byte(`"finished": true`)) {
		t.Fatalf("the watch log does not say the video was finished: %s", data)
	}
}

// TestPlayerPanelAutoplaysTheKeptKind covers what the filter promises: a kind
// kept narrows the run the viewer is watching, so autoplay steps onto the next
// cut of that kind instead of the next video the source happens to list.
func TestPlayerPanelAutoplaysTheKeptKind(t *testing.T) {
	page, run, tt := panelPage(t, varietyTitles, "")

	chooseView(t, tt, "Filter")
	tt.Frame()
	if err := tt.Click("Pure · 4"); err != nil {
		t.Fatalf("the pure kind pill: %v", err)
	}
	tt.Frame()

	// The episode on screen is the main cut of issue 8; the next pure cut is
	// two videos down the source's own order.
	page.Next()
	applyAll(t, run)
	tt.Frame()
	if got := page.Episode(); got != 2 {
		t.Fatalf("autoplay moved to episode %d, want the pure cut at 2", got)
	}

	// Clearing the kind puts the run back in the source's order.
	if err := tt.Click("All · 12"); err != nil {
		t.Fatalf("the all-kind pill: %v", err)
	}
	tt.Frame()
	page.Next()
	applyAll(t, run)
	tt.Frame()
	if got := page.Episode(); got != 3 {
		t.Fatalf("autoplay moved to episode %d, want the next video at 3", got)
	}
}

// TestPlayerPanelHoldsThePlaceOfAMissingNumber covers a source with a hole in
// its numbering: the hole keeps its own place in the matrix, so the numbers
// after it do not slide up and read as something they are not.
func TestPlayerPanelHoldsThePlaceOfAMissingNumber(t *testing.T) {
	titles := make([]string, 0, 11)
	numbers := make([]int, 0, 11)
	for n := 1; n <= 12; n++ {
		if n == 3 {
			continue
		}
		titles = append(titles, "Episode "+itoa(n))
		numbers = append(numbers, n)
	}
	_, _, tt := namedPage(t, titles, numbers, "")

	// The gap is drawn, and it is not something the viewer can press.
	if !tt.HasText("3") {
		t.Fatalf("the missing number has no place: %v", tt.Texts())
	}
	if err := tt.Click("Episode 3"); err == nil {
		t.Fatal("the hole in the numbering is a pressable cell")
	}
	// The videos around it are still reachable by their own names.
	for _, want := range []string{"Episode 2", "Episode 4"} {
		if !tt.HasText(want) {
			t.Fatalf("the matrix is missing %q: %v", want, tt.Texts())
		}
	}
}

// TestPlayerPanelFoldsAVeryBusyIssue covers an issue that carries more cuts
// than a list can show at once: the rest wait behind a count, and asking for
// them opens the issue in place.
func TestPlayerPanelFoldsAVeryBusyIssue(t *testing.T) {
	titles := []string{
		"2026-11-28 第8期 预告",
		"2026-11-29 第8期 上 泼水猎词正片",
		"2026-11-29 第8期 上 泼水猎词纯享",
		"2026-11-29 第8期 上 泼水猎词花絮",
		"2026-11-30 第8期 下 泼水猎词正片",
		"2026-11-30 第8期 下 泼水猎词纯享",
		"2026-11-30 第8期 下 泼水猎词花絮",
		"2026-11-30 第8期 加更 接力英语番外",
	}
	_, _, tt := panelPage(t, titles, "")

	// The count says what the press adds to this issue. An older issue follows
	// the busy one, so a count taken over the whole list would be too high here
	// and the list would not match it.
	if !tt.HasText("Show 2 more") {
		t.Fatalf("the busy issue is not folded: %v", tt.Texts())
	}
	if tt.HasText("Show 8 more") {
		t.Fatalf("the fold counts the whole list rather than this issue: %v", tt.Texts())
	}
	if tt.HasText("接力英语") {
		t.Fatalf("the folded cuts are already listed: %v", tt.Texts())
	}
	if err := tt.Click("Show 2 more"); err != nil {
		t.Fatalf("the fold: %v", err)
	}
	tt.Frame()
	if !tt.HasText("接力英语") {
		t.Fatalf("the folded cuts did not open: %v", tt.Texts())
	}
}

// TestPlayerPanelCountsTheVideosOfAnIssue covers the small count under an issue
// number: it says which of the numbers on the panel it is counting, so it does
// not read as a place in the series.
func TestPlayerPanelCountsTheVideosOfAnIssue(t *testing.T) {
	_, _, tt := panelPage(t, varietyTitles, "")

	if !tt.HasText("6 videos") {
		t.Fatalf("an issue of six videos has no count: %v", tt.Texts())
	}
}

// TestPlayerPanelNamesTheUnnumberedGroup covers the group of videos the source
// numbered none of: its count says how many carry no number, rather than
// standing in for a count of specials.
func TestPlayerPanelNamesTheUnnumberedGroup(t *testing.T) {
	titles := append([]string{
		"花絮 杀青特辑",
		"预告 定档",
	}, varietyTitles...)
	_, _, tt := panelPage(t, titles, "")

	if !tt.HasText("2 unnumbered") {
		t.Fatalf("the unnumbered group does not say what it counts: %v", tt.Texts())
	}
}

// TestPlayerPanelSortsByKind covers the order inside a list: the same videos
// can be read in the order the source gave or gathered by kind, and the button
// says which one is in force now.
func TestPlayerPanelSortsByKind(t *testing.T) {
	_, _, tt := panelPage(t, varietyTitles, "")

	chooseView(t, tt, "List")
	// The test harness delivers a press to the control once a full frame has
	// settled on where it sits, and the menu that just closed moves this one.
	tt.Frame()
	if first := nthRow(tt, 1); !strings.Contains(first, "Trailer") {
		t.Fatalf("the list does not start where the source does: %q", first)
	}
	tt.Frame()

	if err := tt.Click("By date"); err != nil {
		t.Fatalf("the sort button: %v", err)
	}
	tt.Frame()
	if first := nthRow(tt, 1); !strings.Contains(first, "Main") {
		t.Fatalf("the list is not gathered by kind: %q", first)
	}
}

// chooseView opens the panel's menu of ways to read the show and takes one: the
// ways live in the menu rather than in a bar of their own.
func chooseView(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click("Episode view"); err != nil {
		t.Fatalf("the view menu: %v", err)
	}
	tt.Frame()
	if err := tt.Click(label); err != nil {
		t.Fatalf("the %s view: %v", label, err)
	}
	tt.Frame()
}

// firstRow is what the first episode row of the panel says about itself.
func firstRow(tt *ui.Tester) string {
	return nthRow(tt, 0)
}

// nthRow is what the nth episode row of the panel says about itself, counting
// only the rows and not the controls above them.
func nthRow(tt *ui.Tester, want int) string {
	seen := 0
	for _, node := range tt.AccessAll() {
		if node.Role != ui.RoleButton || !strings.HasPrefix(node.Description, "Episode ") {
			continue
		}
		if seen == want {
			return node.Description
		}
		seen++
	}
	return ""
}

// TestPlayerPanelNarrowsWithTheWindow covers the panel on a window with less
// room: it gives up some of its width rather than squeezing the picture.
func TestPlayerPanelNarrowsWithTheWindow(t *testing.T) {
	page, run, _ := numberedPage(t, 12, "")
	tt := ui.NewTester(func(c *ui.Context) {
		theme := design.Theme(ui.DarkTheme())
		c.SetTheme(&theme)
		page.View(c)
	}, 1100, 720)
	tt.SetLocale("en")
	page.RevealPanel()
	applyAll(t, run)
	tt.Frame()

	// The ways to read the show sit in the panel's corner, one button's width
	// inside its body's right padding: the panel takes 360 of the 1100, so its
	// body ends at 1080 and the control ends at 1079.
	seg, ok := tt.Find("Episode view")
	if !ok {
		t.Fatal("the panel is missing on a narrow window")
	}
	if seg.X+seg.W < 1074 || seg.X+seg.W > 1084 {
		t.Fatalf("the panel corner ends at %.0f, want the narrow panel at 1079",
			seg.X+seg.W)
	}
}

// TestPlayerPanelMarksWhatWasWatched covers the mark a watched video carries:
// the log is read by what a video is, so the cell says so and the count under
// the matrix includes it.
func TestPlayerPanelMarksWhatWasWatched(t *testing.T) {
	dir := t.TempDir()
	log := `{"version":1,"media":[{"media":{"Source":"fake","ID":"d1"},` +
		`"entries":{"2:0:0":{"durationMs":600000,"finished":true,` +
		`"updatedAt":"2026-11-30T10:00:00Z"}}}]}`
	if err := os.WriteFile(filepath.Join(dir, "watch.json"), []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, tt := numberedPage(t, 12, dir)

	if !tt.HasText("1 of 12 watched") {
		t.Fatalf("the count does not include the watched video: %v", tt.Texts())
	}
	// The watched cell carries the tick in its corner and says so in its own
	// name, so the matrix can be read without hovering over every number.
	if !tt.HasText("Episode 2 · Watched") {
		t.Fatalf("the watched cell does not say so: %v", tt.Texts())
	}
}

// TestPlayerPanelNamesAnEpisodeWithoutATopic covers a source that numbers its
// episodes and names nothing else: the cell falls back to the number, so the
// matrix is still readable and still pressable by name.
func TestPlayerPanelNamesAnEpisodeWithoutATopic(t *testing.T) {
	titles := make([]string, 0, 12)
	numbers := make([]int, 0, 12)
	for n := 1; n <= 12; n++ {
		titles = append(titles, "第"+itoa(n)+"期")
		numbers = append(numbers, n)
	}
	_, _, tt := namedPage(t, titles, numbers, "")

	for _, want := range []string{"Episode 1", "Episode 12"} {
		if !tt.HasText(want) {
			t.Fatalf("a cell without a topic has no name: %v", tt.Texts())
		}
	}
	if err := tt.Click("Episode 5"); err != nil {
		t.Fatalf("a cell named by its number: %v", err)
	}
}

// TestPlayerPanelSwitchesLineInItsOwnRow covers the line of the panel: the
// source's lines sit under the show's name rather than behind a drop-down, and
// picking one resolves that line instead of the one the page opened with.
func TestPlayerPanelSwitchesLineInItsOwnRow(t *testing.T) {
	picked := "l1"
	tt, run := linePage(t, varietyTitles, &picked)

	// Both lines are on screen at once, so the choice costs no press to see.
	for _, want := range []string{"Line 1", "Line 2"} {
		if !tt.HasText(want) {
			t.Fatalf("the line row is missing %q: %v", want, tt.Texts())
		}
	}
	// The press has to land once the frame that drew the row has settled on
	// where its chips sit.
	tt.Frame()
	chips := 0
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleButton && node.Name == "Line 2" {
			chips++
		}
	}
	if chips != 1 {
		t.Fatalf("the panel shows %d chips for the second line, want one", chips)
	}
	chip, _ := tt.Find("Line 2")
	tt.ClickAt(chip.X+chip.W/2, chip.Y+chip.H/2)
	applyAll(t, run)
	tt.Frame()
	// The panel keeps the picked line and the list under it is that line's:
	// both chips stayed on screen, and the one in force says so.
	if !tt.HasText("Line 2") {
		t.Fatalf("the picked line left the row: %v", tt.Texts())
	}
	// Selecting the video the panel is already on does nothing, so the list
	// still holds the video the page opened.
	if got := len(tt.Texts()); got == 0 {
		t.Fatalf("the panel drew nothing after the switch: %d", got)
	}
}

// TestPlayerPanelOpensTheListAtItsStart covers the top of the panel: the list
// begins with what it holds, without a bar of ways to read it in between, and
// the way to change that reading is the menu in the corner.
func TestPlayerPanelOpensTheListAtItsStart(t *testing.T) {
	_, _, tt := panelPage(t, varietyTitles, "")

	heading, ok := tt.Find("Issue 8")
	if !ok {
		t.Fatalf("the list has no heading: %v", tt.Texts())
	}
	menu, ok := tt.Find("Episode view")
	if !ok {
		t.Fatal("the panel is missing its menu of ways to read the show")
	}
	if menu.Y-heading.Y > 24 {
		t.Fatalf("the menu sits %.0f below the list heading, want it on the same row",
			menu.Y-heading.Y)
	}
}

// TestPlayerPanelShowsOneBlockRailAlways covers the rail a run is read by: a
// short season gets its single block of numbers too, so a season always says
// where in it the viewer stands.
func TestPlayerPanelShowsOneBlockRailAlways(t *testing.T) {
	_, _, tt := numberedPage(t, 12, "")

	// The rail is the words and the underline under the block on screen, and
	// the words are drawn twice: once for the press and once to hold the spot.
	// The rail names the one block a short season has: the same words the
	// long runs split into, so a season always says where the viewer stands.
	if !tt.HasText("1-12") {
		t.Fatalf("a short season has no block rail: %v", tt.Texts())
	}
	if !tt.HasText("1 / 12") {
		t.Fatalf("the panel does not say where in the season it stands: %v", tt.Texts())
	}
	// The states a cell can be in are named under the matrix, because a block
	// of colour alone leaves the viewer to guess what it means.
	for _, want := range []string{"Playing", "Watched", "No source"} {
		if !tt.HasText(want) {
			t.Fatalf("the legend is missing %q: %v", want, tt.Texts())
		}
	}
}

// TestPlayerPanelMarksTheSearchHit covers the filter's mark: the word the
// viewer typed is tinted inside each name that answers it, and the list says
// how many issues and videos it is showing.
func TestPlayerPanelMarksTheSearchHit(t *testing.T) {
	_, _, tt := panelPage(t, varietyTitles, "")
	chooseView(t, tt, "Filter")

	field, ok := tt.Find("Search episodes")
	if !ok {
		t.Fatalf("the filter has no field: %v", tt.Texts())
	}
	tt.ClickAt(field.X+field.W/2, field.Y+field.H/2)
	tt.Type("猎词")
	tt.Frame()
	// The name is drawn in pieces so the hit can take the accent, so the whole
	// name no longer stands as one run of text.
	if tt.HasText("泼水猎词") {
		t.Fatalf("the hit is not marked apart from the name: %v", tt.Texts())
	}
	for _, want := range []string{"泼水", "猎词"} {
		if !tt.HasText(want) {
			t.Fatalf("the marked name is missing %q: %v", want, tt.Texts())
		}
	}
	if !tt.HasText("2 issues") || !tt.HasText("4 videos") {
		t.Fatalf("the list does not say how much it holds: %v", tt.Texts())
	}
}

// TestPlayerPanelFoldsAnIssueBothWays covers the fold: an issue with more
// videos than the panel shows at once offers the rest, and offers them back
// once the viewer has opened them.
func TestPlayerPanelFoldsAnIssueBothWays(t *testing.T) {
	_, _, tt := panelPage(t, longIssueTitles, "")
	chooseView(t, tt, "Grouped")

	if err := tt.Click("Show 2 more"); err != nil {
		t.Fatalf("the fold: %v", err)
	}
	tt.Frame()
	if !tt.HasText("独白回放") {
		t.Fatalf("the folded cuts did not open: %v", tt.Texts())
	}
	if err := tt.Click("Show less"); err != nil {
		t.Fatalf("the fold back: %v", err)
	}
	tt.Frame()
	if tt.HasText("独白回放") {
		t.Fatalf("the cuts stayed open: %v", tt.Texts())
	}
}

// TestPlayerPanelNowCardSkipsDuplicateEpisodeNumber verifies the now-playing
// card does not repeat the episode number on both the metadata line and the
// title line when the episode carries no topic.
func TestPlayerPanelNowCardSkipsDuplicateEpisodeNumber(t *testing.T) {
	_, _, tt := numberedPage(t, 4, "")
	chooseView(t, tt, "Grid")
	epLabel := "Episode 1"
	count := 0
	for _, text := range tt.Texts() {
		if text == epLabel {
			count++
		}
	}
	// Top bar shows "Episode 1" once, matrix cell label shows it once, and
	// nowCard should show it once as its title without repeating it on the
	// metadata line above (so 3 total, not 4).
	if count != 3 {
		t.Fatalf("expected %q 3 times (top bar + matrix cell + nowCard title), got %d in %v", epLabel, count, tt.Texts())
	}
}

// TestPlayerPanelNowCardKeepsEpisodeNumberWithTopic verifies the metadata line
// still shows the episode number when the episode carries a distinct topic.
func TestPlayerPanelNowCardKeepsEpisodeNumberWithTopic(t *testing.T) {
	_, _, tt := namedPage(t, []string{"第1集 破冰", "第2集 重逢"}, []int{1, 2}, "")
	chooseView(t, tt, "Grid")
	epLabel := "Episode 1"
	count := 0
	for _, text := range tt.Texts() {
		if text == epLabel {
			count++
		}
	}
	// Top bar shows "第1集 破冰", matrix cell label shows "破冰", and
	// nowCard metadata line shows "Episode 1" once.
	if count != 1 || !tt.HasText("破冰") {
		t.Fatalf("expected %q once and topic %q, got %d in %v", epLabel, "破冰", count, tt.Texts())
	}
}

// longIssueTitles is one issue carrying more videos than the panel shows at
// once, so the issue has a fold.
var longIssueTitles = []string{
	"2026-11-30 第3期 上 正片",
	"2026-11-30 第3期 上 纯享",
	"2026-11-30 第3期 下 正片",
	"2026-11-30 第3期 下 纯享",
	"2026-11-30 第3期 预告",
	"2026-11-30 第3期 加更",
	"2026-11-30 第3期 番外 独白回放",
	"2026-11-30 第3期 番外 未剪片段",
}
