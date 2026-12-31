package tests

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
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

// sampleTitle is a season of ten with two lines.
func sampleTitle() (*titleStub, source.Ref) {
	ref := fakeRef("d1")
	list := make([]source.Episode, 10)
	for i := range list {
		n := strconv.Itoa(i + 1)
		list[i] = source.Episode{Media: ref, ID: "ep-" + n, Number: i + 1, Title: "Episode " + n}
	}
	return &titleStub{
		detail: source.Detail{
			Ref: ref, Title: "Cyberpunk Edgerunners 2", Kind: source.Anime, Year: 2026,
			Area: "Japan", Tags: []string{"Sci-Fi", "Action"}, Overview: "A return to Night City.",
			Remarks: "10 episodes", Actors: []string{"Actor A", "Actor B"}, Directors: []string{"Director X"},
			Cast:         []source.CastMember{{Name: "Actor A", Role: "饰 甲"}, {Name: "Actor B", Role: "饰 乙"}},
			Crew:         []source.CastMember{{Name: "Director X", Role: "导演"}},
			EpisodeCount: 10,
		},
		episodes: list,
		playback: source.Playback{Line: source.Line{ID: "l1", Label: "Line 1"},
			Lines: []source.Line{{ID: "l1", Label: "Line 1"}, {ID: "l2", Label: "Line 2"}}},
	}, ref
}

// played is what the page asked the player for.
type played struct {
	source string
	index  int
	line   string
}

type titlePage struct {
	*stand
	page  *detail.Page
	tt    *ui.Tester
	plays []played
	backs int
}

func openTitle(st *stand, src source.Source, ref source.Ref, width, height int, change func(*detail.Deps)) *titlePage {
	st.t.Helper()
	p := &titlePage{stand: st}
	deps := detail.Deps{Source: src, Shelf: st.shelf, Watch: watchlog.Open(""), Images: st.images, Room: st.Room, Run: st.Run,
		Play: func(src source.Source, _ source.Detail, _ []source.Episode, i int, line string) {
			p.plays = append(p.plays, played{src.ID(), i, line})
		}, Back: func() { p.backs++ }}
	if change != nil {
		change(&deps)
	}
	p.page = detail.New(deps)
	st.t.Cleanup(p.page.Close)
	p.page.Open(source.Card{Ref: ref})
	p.tt = st.open(p.page.View, width, height)
	p.arrive()
	return p
}

func (p *titlePage) arrive() {
	p.t.Helper()
	p.settle()
	p.tt.Advance(time.Second)
}

// tall is a window with the whole page in it.
const tall = 3000

func TestTitlePlaysAndSaysWhatItIs(t *testing.T) {
	src, ref := sampleTitle()
	p := openTitle(newStand(t), src, ref, 1280, tall, nil)
	want(t, p.tt, "Cyberpunk Edgerunners 2", "2026", "Sci-Fi", "A return to Night City.", english.EpisodesTitle(), english.EpisodeCount(10),
		"Fake Source", english.TabOverview(), english.TabCast(), english.TabCrew())
	click(t, p.tt, english.PlayNow())
	click(t, p.tt, english.EpisodeNumber("2"))
	if len(p.plays) != 2 || p.plays[0].index != 0 || p.plays[1].index != 1 {
		t.Fatalf("played %+v, want the first episode and then the second", p.plays)
	}
	click(t, p.tt, english.TabCast())
	p.tt.Advance(time.Second)
	want(t, p.tt, "Actor A", "饰 甲", "饰 乙")
	click(t, p.tt, english.TabCrew())
	p.tt.Advance(time.Second)
	want(t, p.tt, "Director X", "导演")
	click(t, p.tt, english.Back())
	if p.backs != 1 {
		t.Fatal("the button did not lead back")
	}
}

func TestTitlesWayOutSharesTheGutter(t *testing.T) {
	src, ref := sampleTitle()
	for _, bar := range []ui.TitleBar{{}, macBar} {
		p := openTitle(newStand(t), src, ref, 1180, 716, nil)
		p.tt.SetTitleBar(bar)
		p.tt.Frame()
		if back := find(t, p.tt, english.Back()); back.Y != 56 || back.X != design.PageGutter(1180) || back.W != 52 || back.H != 52 {
			t.Fatalf("the way out is at %v", back)
		}
	}
}

func TestTitleFollowsAndUnfolds(t *testing.T) {
	src, ref := sampleTitle()
	src.detail.Overview = strings.Repeat("A return to Night City, which never sleeps and never forgets. ", 12)
	p := openTitle(newStand(t), src, ref, 1280, tall, nil)
	click(t, p.tt, english.Follow())
	if !p.follows("d1") {
		t.Fatal("follow did not stick")
	}
	click(t, p.tt, english.FollowingShow())
	if p.follows("d1") {
		t.Fatal("unfollow did not stick")
	}
	heading := func() float32 { return find(t, p.tt, english.EpisodesTitle()).Y }
	folded := heading()
	click(t, p.tt, english.ExpandAll())
	p.tt.Advance(time.Second)
	open := heading()
	click(t, p.tt, english.CollapseAll())
	p.tt.Advance(time.Second)
	if open <= folded || heading() != folded {
		t.Fatalf("the synopsis did not unfold and fold: the episodes at %v, %v, %v", folded, open, heading())
	}
}

func TestTitleFailsAndRetries(t *testing.T) {
	src, ref := sampleTitle()
	src.err = errors.New("boom")
	p := openTitle(newStand(t), src, ref, 1100, 800, nil)
	want(t, p.tt, english.DetailError(), "boom", english.Back())
	src.err = nil
	click(t, p.tt, english.Retry())
	p.arrive()
	want(t, p.tt, "Cyberpunk Edgerunners 2")
	wantNot(t, p.tt, "boom")
}

func TestTitleResumesWhereTheViewerStopped(t *testing.T) {
	src, ref := sampleTitle()
	st := newStand(t, halfway(library.Progress{Media: ref, Title: "Edgerunners", Episode: source.Episode{ID: "ep-4", Number: 4},
		Position: time.Minute, Duration: 20 * time.Minute, UpdatedAt: aThursday}))
	p := openTitle(st, src, ref, 1280, tall, nil)
	click(t, p.tt, english.PlayNow())
	if len(p.plays) != 1 || p.plays[0].index != 3 {
		t.Fatalf("played %+v, want the fourth episode", p.plays)
	}
	want(t, p.tt, english.EpisodeNumber("3")+english.ListSeparator()+english.PanelStateWatched())
}

func TestTitleResumesByUniqueIDOverCollidingNumber(t *testing.T) {
	src, ref := sampleTitle()
	src.episodes[0].Number = 4 // collides with ep-4's number
	src.episodes[3].ID = "ep-4"
	src.episodes[3].Number = 4
	st := newStand(t, halfway(library.Progress{Media: ref, Title: "Edgerunners", Episode: source.Episode{ID: "ep-4", Number: 4},
		Position: time.Minute, Duration: 20 * time.Minute, UpdatedAt: aThursday}))
	p := openTitle(st, src, ref, 1280, tall, nil)
	click(t, p.tt, english.PlayNow())
	if len(p.plays) != 1 || p.plays[0].index != 3 {
		t.Fatalf("played %+v, want index 3 (ep-4)", p.plays)
	}
}

func TestTitleChoosesSourceAndLine(t *testing.T) {
	alpha, ref := sampleTitle()
	alpha.id, alpha.name, alpha.detail.Title = "s1", "Alpha Source", "Alpha Movie"
	alpha.playback = source.Playback{Line: source.Line{ID: "l1"}, Lines: []source.Line{{ID: "l1", Label: "HLS Main"}, {ID: "l2", Label: "Backup 4K"}}}
	beta, _ := sampleTitle()
	beta.id, beta.name, beta.detail.Title = "s2", "Beta Source", "Beta Movie"
	beta.playback = source.Playback{Lines: []source.Line{{ID: "b0", Label: "Beta Slow"}, {ID: "b1", Label: "Beta Direct", Default: true}}}
	ref.Source = "s1"
	p := openTitle(newStand(t), alpha, ref, 1280, tall, func(d *detail.Deps) { d.Sources = []source.Source{alpha, beta} })
	want(t, p.tt, "Alpha Movie", "HLS Main", "Backup 4K")
	click(t, p.tt, "Backup 4K")
	click(t, p.tt, english.PlayNow())
	pick(t, p.tt, english.SourcesLabel(), "Beta Source")
	p.arrive()
	want(t, p.tt, "Beta Movie", "Beta Direct")
	wantNot(t, p.tt, "Backup 4K")
	p.page.PlaySelected()
	if fmt.Sprint(p.plays) != "[{s1 0 l2} {s2 0 b1}]" {
		t.Fatalf("played %v, want the line chosen and then the other source's own", p.plays)
	}
	narrow := p.open(p.page.View, 430, 820)
	want(t, narrow, "Beta Movie", english.PlayNow())
}

// series is a season as most rules list one: the number in the name alone.
func series(count int) []source.Episode {
	list := make([]source.Episode, count)
	for i := range list {
		n := strconv.Itoa(i + 1)
		list[i] = source.Episode{Media: fakeRef("d1"), ID: "ep-" + n, Title: "第" + n + "集 失物招领处"}
	}
	return list
}

// variety is a show whose videos are called by these names.
func variety(names ...string) []source.Episode {
	list := make([]source.Episode, len(names))
	for i, name := range names {
		list[i] = source.Episode{Media: fakeRef("d1"), ID: "ep-" + strconv.Itoa(i+1), Title: name}
	}
	return list
}

func openKind(t *testing.T, kind source.Kind, list []source.Episode, width int) *titlePage {
	t.Helper()
	src, ref := sampleTitle()
	src.detail.Kind, src.detail.EpisodeCount, src.episodes = kind, len(list), list
	return openTitle(newStand(t), src, ref, width, tall, nil)
}

func said(p *titlePage) string { return strings.Join(p.tt.Texts(), " ") }

func TestTitleNumbersASeason(t *testing.T) {
	// A source that states no kind is judged by its videos.
	for _, kind := range []source.Kind{source.Series, ""} {
		p := openKind(t, kind, series(12), 1280)
		want(t, p.tt, english.EpisodeNumber("1"), english.EpisodeNumber("12"))
		if strings.Contains(said(p), "Issue") || strings.Contains(said(p), "失物招领处") {
			t.Fatalf("a season reads as issues or repeats its names: %v", p.tt.Texts())
		}
		click(t, p.tt, english.EpisodeNumber("5"))
		if len(p.plays) != 1 || p.plays[0].index != 4 {
			t.Fatalf("the fifth number played %+v", p.plays)
		}
	}
}

func TestTitleTurnsTheSeasonAround(t *testing.T) {
	p := openKind(t, source.Series, series(12), 1280)
	click(t, p.tt, english.FilterDefaultSort())
	p.tt.Advance(time.Second)
	first, last := find(t, p.tt, english.EpisodeNumber("12")), find(t, p.tt, english.EpisodeNumber("1"))
	if first.Y > last.Y || first.Y == last.Y && first.X > last.X {
		t.Fatalf("the newest at %v comes after the oldest at %v", first, last)
	}
	click(t, p.tt, english.EpisodeNumber("12"))
	if p.plays[0].index != 11 {
		t.Fatalf("the number played %+v", p.plays)
	}
}

func TestTitleKeepsASpecialOutOfTheNumbers(t *testing.T) {
	p := openKind(t, source.Series, append(series(3), source.Episode{Media: fakeRef("d1"), ID: "sp-1", Title: "幕后花絮"}), 1280)
	want(t, p.tt, english.EpisodeNumber("3"), english.PanelSpecials(), "幕后花絮")
	wantNot(t, p.tt, english.EpisodeNumber("4"), english.EpisodeNumber("0"))
}

// TestTitleSetsNineAcross covers the numbers' grid: full rows of one width, and
// a last row that keeps it.
func TestTitleSetsNineAcross(t *testing.T) {
	for width, across := range map[int]int{1440: 9, 1280: 9, 700: 8, 430: 5} {
		for _, count := range []int{9, 10, 23} {
			p := openKind(t, source.Series, series(count), width)
			first := find(t, p.tt, english.EpisodeNumber("1"))
			rows, order := map[float32]int{}, []float32{}
			for i := 1; i <= count; i++ {
				box := find(t, p.tt, english.EpisodeNumber(strconv.Itoa(i)))
				if !near(box.W, first.W) {
					t.Fatalf("at %d, number %d is %v wide, the first %v", width, i, box.W, first.W)
				}
				if rows[box.Y] == 0 {
					order = append(order, box.Y)
					if !near(box.X, first.X) {
						t.Fatalf("at %d, a row starts at %v, the first at %v", width, box.X, first.X)
					}
				}
				rows[box.Y]++
			}
			for at, y := range order {
				if want := min(across, count-at*across); rows[y] != want {
					t.Fatalf("at %d, row %d of %d numbers holds %d, want %d", width, at, count, rows[y], want)
				}
			}
		}
	}
}

func TestTitleReadsIssuesFromNames(t *testing.T) {
	p := openKind(t, source.Variety, variety("2026-09-05 杀青特辑", "2026-10-01 下先导", "2026-10-12 第1期 上 泼水猎词正片",
		"2026-10-18 第2期 下 泼水猎词纯享", "20261024", "2026-11-02 第4期 加更"), 1280)
	want(t, p.tt, english.PanelIssueLabel("1"), english.PanelIssueLabel("2"), "泼水猎词", english.PanelSpecials(), "杀青特辑",
		english.PanelKindExtra())
	// What heads a row is not said again in it, and a bare date is no subject.
	wantNot(t, p.tt, english.EpisodeNumber("0"), "第1期", "第4期", "20261024")
	if n := strings.Count(said(p), "2026-10-12"); n != 1 {
		t.Fatalf("the day shows %d times: %v", n, p.tt.Texts())
	}
}

func TestTitleGroupsTheDaysOfAnIssue(t *testing.T) {
	p := openKind(t, source.Variety, variety("2026-11-28 第8期 上 泼水猎词正片", "2026-11-29 第8期 下 泼水猎词正片",
		"2026-11-30 第8期 加更 接力英语番外", "2026-12-01 第8期 加更 秀导传声筒"), 1280)
	groups := 0
	for _, n := range p.tt.AccessAll() {
		if n.Role == ui.RoleGroup && n.Name == english.PanelIssueLabel("8") {
			groups++
		}
	}
	if groups != 1 {
		t.Fatalf("one issue makes %d groups: %v", groups, p.tt.Texts())
	}
	want(t, p.tt, "2026-11-28", "2026-12-01")
}

func TestTitleOpensOneIssueAtATime(t *testing.T) {
	p := openKind(t, source.Variety, variety("2026-10-12 第1期 上 泼水猎词正片", "2026-10-12 第1期 下 接力英语正片",
		"2026-10-18 第2期 上 越野挑战正片", "2026-10-18 第2期 加更 幕后彩蛋", "2026-09-05 杀青特辑"), 1280)
	want(t, p.tt, "泼水猎词", "接力英语", "杀青特辑", "10-12", "10-18")
	wantNot(t, p.tt, "越野挑战")
	click(t, p.tt, english.PanelIssueLabel("2"))
	p.tt.Advance(time.Second)
	want(t, p.tt, "越野挑战", "幕后")
	wantNot(t, p.tt, "泼水猎词")
	if len(p.plays) != 0 {
		t.Fatalf("opening an issue played %+v", p.plays)
	}
	// Another kind of video keeps the issue, and drops those without one.
	click(t, p.tt, english.PanelKindExtra())
	p.tt.Advance(time.Second)
	want(t, p.tt, "幕后")
	wantNot(t, p.tt, "越野挑战", english.PanelIssueLabel("1"))
}

func TestTitleShowsAShowByDays(t *testing.T) {
	names := make([]string, 50)
	for i := range names {
		names[i] = time.Date(2020, 2, 23, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -7*i).Format("第20060102期")
	}
	p := openKind(t, source.Variety, variety(names...), 1280)
	want(t, p.tt, "02-23", "2020", "12-29", "2019")
	// What a cell already says is not listed again below.
	wantNot(t, p.tt, "20200223", english.PanelKindMain())
	click(t, p.tt, "2020-02-16")
	if len(p.plays) != 1 || p.plays[0].index != 1 {
		t.Fatalf("the second day played %+v", p.plays)
	}
	// A long run comes a page at a time.
	wantNot(t, p.tt, "2019-03-17")
	click(t, p.tt, "2019-06 – 2019-03")
	p.tt.Advance(time.Second)
	want(t, p.tt, "2019-03-17")
	wantNot(t, p.tt, "2020-02-16")
	click(t, p.tt, english.FilterDefaultSort())
	p.tt.Advance(time.Second)
	if first, last := find(t, p.tt, "2019-03-17"), find(t, p.tt, "2019-03-24"); first.X >= last.X {
		t.Fatalf("turned around, the first day at %v is not before the next at %v", first, last)
	}
}

func TestTitleSaysHowLongAVideoRuns(t *testing.T) {
	src, ref := sampleTitle()
	src.detail.Kind = source.Variety
	src.episodes = variety("2026-10-12 第1期 上 泼水猎词正片", "2026-10-12 第1期 下 越野挑战纯享")
	src.episodes[0].Duration = 18*time.Minute + 42*time.Second
	log := watchlog.Open(filepath.Join(t.TempDir(), "watch.json"))
	p := openTitle(newStand(t), src, ref, 1280, tall, func(d *detail.Deps) { d.Watch = log })
	want(t, p.tt, "18:42")
	wantNot(t, p.tt, "1:05:20")
	// Playing the other tells its length.
	key := episodes.Key(1, episodes.PartBottom, episodes.KindPure)
	if err := log.Record(ref, key, time.Hour+5*time.Minute+20*time.Second, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	p.page.RefreshWatch()
	p.tt.Frame()
	want(t, p.tt, "1:05:20")
}

func TestTitleWithoutEpisodes(t *testing.T) {
	p := openKind(t, source.Movie, nil, 1280)
	want(t, p.tt, english.EmptyTab())
	click(t, p.tt, english.PlayNow())
	if len(p.plays) != 0 {
		t.Fatalf("a title without episodes played %+v", p.plays)
	}
}

func TestTitleOpensALongSeasonWhereTheViewerIs(t *testing.T) {
	src, ref := sampleTitle()
	src.episodes = series(1180)
	for i := range src.episodes {
		src.episodes[i].Media = ref
	}
	st := newStand(t)
	st.shelf.Record(library.Progress{Media: ref, Title: "x", Episode: src.episodes[1042], Position: time.Minute, Duration: time.Hour})
	p := openTitle(st, src, ref, 1280, tall, nil)
	want(t, p.tt, "1001-1050", english.EpisodeNumber("1043"))
	// Two dozen segments are a menu, not rows of words.
	wantNot(t, p.tt, "1-50", english.EpisodeNumber("7"))
	click(t, p.tt, english.EpisodesTitle())
	p.tt.Advance(time.Second)
	click(t, p.tt, "1-50")
	p.tt.Advance(time.Second)
	want(t, p.tt, english.EpisodeNumber("7"))
}

func TestTitleListsWhatHasNoNumber(t *testing.T) {
	p := openKind(t, source.Movie, variety("国语", "粤语"), 1280)
	want(t, p.tt, "国语", "粤语")
	wantNot(t, p.tt, english.PanelSpecials())
	p = openKind(t, source.Variety, variety("20261228", "20261227"), 1280)
	want(t, p.tt, "2026-12-28", "2026-12-27")
}

func TestTitleTellsThePartsApart(t *testing.T) {
	p := openKind(t, source.Variety, variety("第8期 上 泼水猎词", "第8期 下 泼水猎词"), 1280)
	want(t, p.tt, english.PanelPartTop(), english.PanelPartBottom())
}
