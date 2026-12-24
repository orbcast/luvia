package player

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/watchlog"
)

// issues is a variety show: a trailer, two parts with their pure cuts and a
// bonus for each of two issues.
var issues = []string{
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

// unfold opens the player over these episodes with the pane out.
func unfold(t *testing.T, list []source.Episode, change func(*Deps)) *stage {
	t.Helper()
	st := play(t, newFilm(t, list), change)
	st.page.TogglePanel()
	st.tt.Resize(2401, 2400) // wide, for the pane to be at the side, and all of it in sight
	st.tt.Advance(time.Second)
	return st
}

// read chooses a way to read the episodes.
func (st *stage) read(view string) {
	st.t.Helper()
	st.click(english.PanelView())
	st.tt.Advance(time.Second)
	var at ui.Point
	for _, n := range st.tt.AccessAll() {
		if n.Name == view && n.Role != ui.RoleText {
			at = middle(n.Bounds)
		}
	}
	if at == (ui.Point{}) {
		st.t.Fatalf("no view %q in %v", view, st.tt.Texts())
	}
	st.tt.ClickAt(at)
	st.tt.Advance(time.Second)
}

// told are the descriptions of the pane's rows, from the top.
func (st *stage) told() []string {
	var out []string
	for _, n := range st.tt.AccessAll() {
		if n.Role == ui.RoleButton && (strings.HasPrefix(n.Description, "Episode ") || strings.HasPrefix(n.Description, english.PanelSpecials())) {
			out = append(out, n.Description)
		}
	}
	return out
}

func TestPaneNumbersASeason(t *testing.T) {
	st := unfold(t, season(12), nil)
	st.want("Episode 7", "Episode 12", "0 of 12 watched", "1-12", "1 / 12", english.PanelStatePlaying(), english.PanelStateWatched(), english.PanelStateMissing())
	// Six across, and each number plays its own.
	if a, b := st.find("Episode 6"), st.find("Episode 7"); a.Y >= b.Y {
		t.Fatalf("the seventh at %v is beside the sixth at %v", b, a)
	}
	st.click("Episode 5")
	st.settle()
	if got := st.page.index.Peek(); got != 4 {
		t.Fatalf("on episode %d", got)
	}
	st.want("5 / 12")
}

func TestPaneSplitsALongRun(t *testing.T) {
	st := unfold(t, season(170), nil)
	st.wantNot("Episode 60")
	// The blocks stand in a row, or in a menu where the font is too wide.
	if !st.tt.HasText("51-100") {
		st.click("1-50")
		st.tt.Advance(time.Second)
	}
	st.want("1-50", "51-100", "101-150", "151-170")
	st.click("51-100")
	st.tt.Advance(time.Second)
	st.want("Episode 51", "Episode 100")
	st.wantNot("Episode 50")
	// The block follows the episode.
	st.page.SelectEpisode(160)
	st.settle()
	st.tt.Advance(time.Second)
	st.want("Episode 161")
}

func TestPaneHoldsThePlaceOfAMissingNumber(t *testing.T) {
	st := unfold(t, slices.Delete(season(12), 2, 3), nil)
	st.want("Episode 2", "Episode 4", "Episode 3 · "+english.PanelStateMissing())
	a, gap, b := st.find("Episode 2"), st.find("Episode 3 · "+english.PanelStateMissing()), st.find("Episode 4")
	if !(a.X < gap.X && gap.X < b.X) {
		t.Fatalf("the hole is not in its place: %v, %v, %v", a, gap, b)
	}
	st.tt.ClickAt(middle(gap))
	if got := st.page.index.Peek(); got != 0 {
		t.Fatalf("the hole played episode %d", got)
	}
}

func TestPaneOpensAShowIssueByIssue(t *testing.T) {
	st := unfold(t, append(called(issues...), called("花絮 杀青特辑", "预告 定档")...), nil)
	st.want(english.PanelIssueLabel("8"), english.PanelIssueLabel("7"), "泼水猎词", english.PanelIssueVideos("6"),
		english.PanelSpecials(), "杀青特辑", english.PanelIssueVideos("2"))
	st.wantNot("接力英语")
	// A row tells all there is of its video.
	for _, kind := range []string{english.PanelKindMain(), english.PanelKindPure()} {
		if !slices.ContainsFunc(st.told(), func(s string) bool {
			return strings.HasPrefix(s, "Episode 8 · "+english.PanelPartTop()+" · 泼水猎词 · "+kind) && strings.HasSuffix(s, english.PanelStateUnwatched())
		}) {
			t.Fatalf("no row tells of the %s cut: %v", kind, st.told())
		}
	}
	// Another issue takes the place of the one open, and nothing plays.
	st.click(english.PanelIssueLabel("7"))
	st.tt.Advance(time.Second)
	st.want("接力英语")
	st.wantNot("泼水猎词")
	if got := st.page.index.Peek(); got != 0 {
		t.Fatalf("opening an issue played video %d", got)
	}
	// Playing on opens the issue of what plays.
	st.page.SelectEpisode(1)
	st.settle()
	st.tt.Advance(time.Second)
	st.want("泼水猎词")
	st.wantNot("接力英语")
}

func TestPaneShowsEveryVideoOfABusyIssue(t *testing.T) {
	st := unfold(t, called("2026-11-30 第3期 上 正片", "2026-11-30 第3期 上 纯享", "2026-11-30 第3期 下 正片", "2026-11-30 第3期 下 纯享",
		"2026-11-30 第3期 预告", "2026-11-30 第3期 加更", "2026-11-30 第3期 番外 独白回放", "2026-11-30 第3期 番外 未剪片段"), nil)
	st.read(english.PanelViewGrouped())
	st.want("独白回放", "未剪片段", english.PanelIssueVideos("8"))
}

func TestPaneShowsAShowByDays(t *testing.T) {
	st := unfold(t, called("第20200223期", "20200216", "第20200209期"), nil)
	st.want("02-23", "02-16", "2020")
	st.click("2020-02-16")
	st.settle()
	if got := st.page.index.Peek(); got != 1 {
		t.Fatalf("playing %d", got)
	}
}

func TestPaneSortsByKind(t *testing.T) {
	st := unfold(t, called(issues...), nil)
	st.read(english.PanelViewList())
	if first := st.told()[0]; !strings.Contains(first, english.PanelKindTrailer()) {
		t.Fatalf("the list starts with %q", first)
	}
	st.click(english.PanelSortByDate())
	st.tt.Advance(time.Second)
	if first := st.told()[0]; !strings.Contains(first, english.PanelKindMain()) {
		t.Fatalf("by kind the list starts with %q", first)
	}
	st.want(english.PanelSortByKind())
}

func TestPaneKeepsPlaybackToAKind(t *testing.T) {
	st := unfold(t, called(issues...), nil)
	st.read(english.PanelViewFilter())
	pick := func(kind string, n int) { st.click(kind + " · " + strconv.Itoa(n)); st.tt.Advance(time.Second) }
	pick(english.PanelKindPure(), 4)
	st.want(english.PanelFilterOn(english.PanelKindPure()), english.PanelFound("4", english.PanelKindPure()))
	if n := len(st.told()); n != 4 {
		t.Fatalf("%d rows of the kind kept: %v", n, st.told())
	}
	next := func(want int) {
		t.Helper()
		st.page.Next()
		st.settle()
		if got := st.page.index.Peek(); got != want {
			t.Fatalf("went on to video %d, want %d", got, want)
		}
	}
	next(2)
	pick(english.CategoryAll(), 12)
	st.want(english.PanelFilterOff())
	next(3)
}

func TestPaneSearches(t *testing.T) {
	st := unfold(t, called(issues...), nil)
	st.read(english.PanelViewFilter())
	n, ok := st.tt.AccessByRole(ui.RoleTextField, english.PanelSearchLabel())
	if !ok {
		n, ok = st.tt.AccessNamed(english.PanelSearchLabel())
	}
	if !ok {
		t.Fatalf("no field in %v", st.tt.Texts())
	}
	st.tt.ClickAt(middle(n.Bounds))
	st.tt.Type("猎词")
	st.tt.Advance(time.Second)
	st.want(english.PanelIssueCount("1"), english.PanelVideoCount("4"))
	if got := st.told(); len(got) != 4 {
		t.Fatalf("found %v", got)
	}
	st.tt.Type("无此")
	st.tt.Advance(time.Second)
	st.want(english.PanelNoMatch())
}

func TestPaneKeepsTheWayToRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "player.json")
	prefs := OpenPrefs(path)
	st := unfold(t, called(issues...), func(d *Deps) { d.Prefs = prefs })
	st.read(english.PanelViewList())
	prefs.Flush()
	again := unfold(t, called(issues...), func(d *Deps) { d.Prefs = OpenPrefs(path) })
	again.want("泼水猎词", "接力英语") // every issue at once
	if got := again.page.choice.Peek().View; got != PanelList {
		t.Fatalf("the title opens as view %v", got)
	}
}

func TestPaneMarksWhatWasWatched(t *testing.T) {
	list := season(12)
	log := watchlog.Open("")
	st := unfold(t, list, func(d *Deps) { d.Watch = log })
	item, _ := st.page.itemAt(1)
	log.Note(filmRef, item.Key(), 10*time.Minute, true, time.Now())
	st.page.watched.Set(log.Seen(filmRef))
	st.tt.Frame()
	st.want("1 of 12 watched", "Episode 2 · "+english.PanelStateWatched())
}

func TestPanesCardDoesNotRepeatTheNumber(t *testing.T) {
	count := func(st *stage) (n int) {
		for _, text := range st.tt.Texts() {
			if text == "Episode 1" {
				n++
			}
		}
		return n
	}
	// Above the picture, under it, the number and the card. A topic takes the
	// names, and leaves the number the button and the card's facts.
	if n := count(unfold(t, season(4), nil)); n != 4 {
		t.Fatalf("the number shows %d times", n)
	}
	st := unfold(t, []source.Episode{{Media: filmRef, ID: "1", Number: 1, Title: "第1集 破冰"}, {Media: filmRef, ID: "2", Number: 2, Title: "第2集 重逢"}}, nil)
	st.read(english.PanelViewGrid())
	st.want("破冰")
	if n := count(st); n != 1 && n != 2 {
		t.Fatalf("beside a topic the number shows %d times in %v", n, st.tt.Texts())
	}
}

func TestPaneSwitchesTheLine(t *testing.T) {
	src := newFilm(t, season(3))
	st := play(t, src, nil)
	st.page.TogglePanel()
	st.tt.Advance(time.Second)
	st.want(english.PlaybackSource(), "Line 1", "Line 2")
	st.click("Line 2")
	st.settle()
	if got := st.page.line.Peek(); got != "l2" || !strings.HasSuffix(st.opened[len(st.opened)-1], "/l2.mp4") {
		t.Fatalf("on line %q, opened %v", got, st.opened)
	}
	if got := st.page.index.Peek(); got != 0 {
		t.Fatalf("another line changed the episode to %d", got)
	}
}

// TestPaneFitsTheWindow covers the pane along the whole right edge, over the
// picture and its controls, which stay where they are.
func TestPaneFitsTheWindow(t *testing.T) {
	st := play(t, newFilm(t, season(12)), nil)
	tools := map[float32]ui.Rect{}
	for _, width := range []float32{1440, 900, 640} {
		st.tt.Resize(width, 600)
		st.tt.Advance(time.Second)
		tools[width] = st.find(english.FullscreenLabel())
	}
	st.page.TogglePanel()
	for _, width := range []float32{1440, 900, 640} {
		st.tt.Resize(width, 600)
		st.tt.Advance(time.Second)
		pane := st.find(english.EpisodesTitle())
		want := ui.Rect{W: min(paneWidth, width/2), H: 600}
		if want.X = width - want.W; pane != want {
			t.Fatalf("at %v the pane is at %v, want %v", width, pane, want)
		}
		if got := st.find(english.FullscreenLabel()); got != tools[width] {
			t.Fatalf("at %v the pane moved the controls from %v to %v", width, tools[width], got)
		}
	}
	// It is the first thing Escape closes, for it covers its own button.
	st.tt.Key(0, ui.KeyEscape)
	st.tt.Advance(time.Second)
	if st.page.panelOpen.Peek() || st.backs != 0 {
		t.Fatalf("Escape left the pane open, or the player (%d)", st.backs)
	}
}

// TestPaneRisesInAPortraitWindow covers a portrait picture, which has no width to
// give: the pane takes the lower part and most of the picture stays in sight, and
// it goes back to the side as the window turns.
func TestPaneRisesInAPortraitWindow(t *testing.T) {
	st := play(t, newFilm(t, season(30)), nil)
	st.tt.Resize(590, 1050)
	st.page.TogglePanel()
	st.tt.Advance(time.Second)
	pane := st.find(english.EpisodesTitle())
	if pane.X != 0 || pane.W != 590 || pane.Y+pane.H != 1050 || pane.Y < 1050/2 {
		t.Fatalf("the pane is at %v", pane)
	}
	st.want("30")
	st.tt.Resize(1280, 720)
	st.tt.Advance(time.Second)
	if pane := st.find(english.EpisodesTitle()); pane != (ui.Rect{X: 1280 - paneWidth, W: paneWidth, H: 720}) {
		t.Fatalf("in a wide window the pane is at %v", pane)
	}
}

func TestPaneWithoutEpisodes(t *testing.T) {
	unfold(t, nil, nil).want(english.EmptyTab())
}

func TestPaneListsWhatHasNoNumber(t *testing.T) {
	st := unfold(t, called("国语", "粤语"), nil)
	st.want("国语", "粤语")
	st.read(english.PanelViewGrid())
	st.want("国语", "粤语")
	st.click("粤语")
	st.settle()
	if got := st.page.index.Peek(); got != 1 {
		t.Fatalf("playing %d", got)
	}
}

// TestPaneOpensOnWhatPlaysInAPortraitWindow covers the pane that rises: what it
// scrolls to is not off by how far it has yet to come.
func TestPaneOpensOnWhatPlaysInAPortraitWindow(t *testing.T) {
	for _, view := range []PanelView{PanelGrid, PanelList, PanelGrouped} {
		st := play(t, newFilm(t, season(400)), nil)
		st.page.SelectEpisode(338)
		st.settle()
		st.page.choose(PanelChoice{View: view})
		st.tt.Resize(600, 1066)
		st.tt.Advance(time.Second)
		st.page.TogglePanel()
		st.tt.Advance(2 * time.Second)
		seen := false
		for _, n := range st.tt.AccessAll() {
			if n.Role == ui.RoleButton && strings.HasPrefix(n.Description, "Episode 339 ") {
				seen = n.Bounds.Y > 1066*(1-sheetShare) && n.Bounds.Y+n.Bounds.H <= 1066
			}
		}
		if !seen {
			t.Fatalf("view %v opens away from the episode playing: %v", view, st.told())
		}
	}
}

func TestPaneListsSpecialsUnderTheNumbers(t *testing.T) {
	list := season(12)
	st := unfold(t, append(list, source.Episode{Media: filmRef, ID: "sp", Title: "夏日祭"}), nil)
	if last, special := st.find("Episode 12"), st.find("夏日祭"); special.Y <= last.Y {
		t.Fatalf("the special at %v is not under the numbers at %v", special, last)
	}
	st.click("夏日祭")
	st.settle()
	if got := st.page.index.Peek(); got != 12 {
		t.Fatalf("playing %d", got)
	}
}

func TestPaneOpensOnWhatPlays(t *testing.T) {
	st := play(t, newFilm(t, season(400)), nil)
	st.page.SelectEpisode(299)
	st.settle()
	c := st.page.choice.Peek()
	for _, view := range []PanelView{PanelList, PanelGrouped} {
		c.View = view
		st.page.choose(c)
		st.page.TogglePanel()
		st.tt.Advance(time.Second)
		seen := false
		for _, n := range st.tt.AccessAll() {
			seen = seen || strings.HasPrefix(n.Description, "Episode 300 ") && n.Bounds.Y > 0 && n.Bounds.Y+n.Bounds.H < 900
		}
		if !seen {
			t.Fatalf("view %v opens away from the episode playing: %v", view, st.told())
		}
		if n := len(st.told()); n > 60 {
			t.Fatalf("view %v makes %d rows", view, n)
		}
		st.page.TogglePanel()
		st.tt.Advance(time.Second)
	}
}
