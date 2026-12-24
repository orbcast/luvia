package episodes

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"luvia/apps/desktop/internal/source"
)

// The names a source hands over, in the shapes real shows arrive in: a bare
// number, a date in front of it, an issue split into halves, a season-and-
// episode code, an issue span, and a name that says nothing at all.
func TestParseTitleReadsEveryShape(t *testing.T) {
	cases := []struct {
		name  string
		want  Parsed
		date  string
		label string
	}{
		{
			name: "第8期 上 泼水猎词纯享",
			want: Parsed{EP: 8, Part: PartTop, Kind: KindPure, Topic: "泼水猎词"},
		},
		{
			name: "第8期上",
			want: Parsed{EP: 8, Part: PartTop, Kind: KindMain},
		},
		{
			name: "2026-11-28 第8期 下 正片",
			want: Parsed{EP: 8, Part: PartBottom, Kind: KindMain},
			date: "2026-11-28",
		},
		{
			name: "2026.11.28 第8期 番外 大吵架家",
			want: Parsed{EP: 8, Kind: KindExtra, Topic: "大吵架家"},
			date: "2026-11-28",
		},
		{
			name: "11-28 第7期 预告",
			want: Parsed{EP: 7, Kind: KindTrailer},
			date: "0000-11-28",
		},
		{
			name: "S01E18 失物招领处",
			want: Parsed{EP: 18, Kind: KindMain, Topic: "失物招领处"},
		},
		{
			name: "EP12 加更",
			want: Parsed{EP: 12, Kind: KindExtra},
		},
		{
			name: "第156集",
			want: Parsed{EP: 156, Kind: KindMain},
		},
		{
			name: "151-170",
			want: Parsed{EP: 151, SpanEnd: 170, Kind: KindMain},
		},
		{
			name: "第8期 上集完整版",
			want: Parsed{EP: 8, Part: PartTop, Kind: KindMain},
		},
		{
			name: "第8期 超前彩蛋",
			want: Parsed{EP: 8, Kind: KindExtra},
		},
		{
			name: "第8期 中 秀导传声筒 花絮",
			want: Parsed{EP: 8, Part: PartMiddle, Kind: KindBehind, Topic: "秀导传声筒"},
		},
		{
			name: "完全无规律的名字",
			want: Parsed{Kind: KindMain, Topic: "完全无规律的名字"},
		},
		{
			name: "第4集 “等到春天”——旧车站（上）",
			want: Parsed{EP: 4, Topic: "“等到春天”——旧车站（上）"},
		},
		{
			name: "The.Lighthouse.S01E03.2160p.WEB-DL.DV.H.265-GROUP.mkv",
			want: Parsed{EP: 3},
		},
		{
			name: "20261228",
			want: Parsed{Topic: "20261228"},
			date: "2026-12-28",
		},
		{
			name: "",
			want: Parsed{Kind: KindMain},
		},
		{
			name: "   ",
			want: Parsed{Kind: KindMain},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got := ParseTitle(test.name)
			if test.date != "" {
				want, err := time.Parse(time.DateOnly, test.date)
				if err != nil {
					t.Fatal(err)
				}
				if !got.AirDate.Equal(want) {
					t.Fatalf("AirDate = %s, want %s", got.AirDate, want)
				}
				got.AirDate = time.Time{}
			}
			if got != test.want {
				t.Fatalf("ParseTitle(%q) = %+v, want %+v", test.name, got, test.want)
			}
		})
	}
}

// A name whose number is written after other words still reads as that issue,
// and a name whose only content is a version word keeps an empty topic rather
// than repeating the version back as a subject.
func TestParseTitleKeepsTheTopicWhenItSaysSomething(t *testing.T) {
	cases := []struct{ name, topic string }{
		{"第8期 接力英语猎词", "接力英语猎词"},
		{"第8期 正片", ""},
		{"第8期 完整版", ""},
		{"第8期 纯享", ""},
		{"第8期 番外", ""},
		{"第8期 预告", ""},
		{"第8期 花絮", ""},
		{"第8期 加更", ""},
		{"第8期 先导", ""},
	}
	for _, test := range cases {
		if got := ParseTitle(test.name).Topic; got != test.topic {
			t.Fatalf("ParseTitle(%q).Topic = %q, want %q", test.name, got, test.topic)
		}
	}
}

// A name that never states a number is filed under no issue, and keeps its whole
// name as the topic so the panel can still show what the video is.
func TestParseTitleWithoutNumberIsASpecial(t *testing.T) {
	got := ParseTitle("特别企划 主创见面会")
	if got.EP != 0 {
		t.Fatalf("EP = %d, want 0", got.EP)
	}
	if got.Topic != "特别企划 主创见面会" {
		t.Fatalf("Topic = %q, want the raw name", got.Topic)
	}
}

// A rule that maps a real number field is stating the issue, so the number
// fills in when the name does not.
func TestParseFallsBackToTheSourcesNumber(t *testing.T) {
	items := Parse([]source.Episode{
		{ID: "a", Number: 4, Title: "先导片"},
		{ID: "b", Number: 5, Title: "第5集 出发"},
	})
	if items[0].EP != 4 {
		t.Fatalf("EP = %d, want the source's number 4", items[0].EP)
	}
	if items[0].Topic != "先导片" {
		t.Fatalf("Topic = %q, want the raw name", items[0].Topic)
	}
	if items[1].EP != 5 || items[1].Topic != "出发" {
		t.Fatalf("second item = %+v, want EP 5 topic 出发", items[1])
	}
}

// Read picks the shape from what the names say: a clean run of episodes is a
// matrix, a show that hangs many videos off each issue is a grouped list, a
// long run is split, and readable topics fall back to rows.
func TestReadChoosesTheShape(t *testing.T) {
	cases := []struct {
		label string
		items []source.Episode
		want  Reading
	}{
		{
			label: "variety with parts",
			items: named(
				"第8期 预告", "第8期 先导", "第8期 上集完整版", "第8期 上 泼水猎词纯享",
				"第8期 下 正片", "第8期 接力英语猎词", "第8期 大吵架家", "第8期 秀导传声筒",
				"第8期 加更", "第7期 上 正片", "第7期 下 纯享", "第7期 加更",
			),
			want: Reading{Layout: LayoutGrouped, MultiVersion: true, MaxEP: 8},
		},
		{
			label: "drama with one video per episode",
			items: numbered(36, "第%d集"),
			want:  Reading{Layout: LayoutGrid, Continuous: true, MaxEP: 36},
		},
		{
			label: "anime with a long run",
			items: numbered(170, "第%d集"),
			want:  Reading{Layout: LayoutGrid, Continuous: true, Long: true, MaxEP: 170},
		},
		{
			label: "rows with readable topics",
			items: named(
				"第1期 城市漫游指南", "第2期 夜市里的手艺人", "第3期 老城区的一天",
				"第4期 山间小住两日", "第5期 海边清晨散步", "第6期 雨天的一碗面",
			),
			want: Reading{Layout: LayoutList, Topics: true, MaxEP: 6},
		},
		{
			label: "single video",
			items: named("第1期 正片"),
			want:  Reading{Layout: LayoutGrid, MaxEP: 1},
		},
		{
			label: "nothing at all",
			items: nil,
			want:  Reading{},
		},
	}
	for _, test := range cases {
		t.Run(test.label, func(t *testing.T) {
			got := Read(Parse(test.items))
			if got != test.want {
				t.Fatalf("Read = %+v, want %+v", got, test.want)
			}
		})
	}
}

// A show that names the same issue ten ways is still one issue, and stays a
// grouped list even though its issue numbers also happen to run in a line.
func TestReadPrefersGroupingWhenOneIssueCarriesManyVersions(t *testing.T) {
	items := named(
		"第1期 上 正片", "第1期 下 正片", "第1期 上 纯享", "第1期 下 纯享",
		"第1期 加更", "第1期 花絮", "第1期 预告", "第1期 番外",
		"第2期 上 正片", "第2期 下 正片", "第2期 加更", "第2期 花絮",
	)
	got := Read(Parse(items))
	if got.Layout != LayoutGrouped {
		t.Fatalf("Layout = %d, want grouped", got.Layout)
	}
}

// Topics that repeat the version word say nothing, so a show made only of them
// never falls back to the row layout.
func TestReadRejectsVersionWordsAsTopics(t *testing.T) {
	items := named("第1期 正片", "第1期 纯享", "第2期 正片", "第2期 纯享", "第3期 正片")
	got := Read(Parse(items))
	if got.Topics {
		t.Fatal("Topics = true, want false: the names carry no subject")
	}
	if got.Layout == LayoutList {
		t.Fatal("Layout = list, want the grouped or matrix fallback")
	}
}

// Groups files each video under its issue, newest issue first, with the
// unnumbered videos in their own group ahead of every issue.
func TestGroupsOrderIssuesAndSpecials(t *testing.T) {
	items := Parse(named(
		"第8期 上 正片", "第8期 下 正片", "第7期 上 正片",
		"特别企划 主创见面会", "第9期 正片",
	))
	groups := Groups(items)
	if len(groups) != 4 {
		t.Fatalf("groups = %d, want 4", len(groups))
	}
	if !groups[0].Special || groups[0].EP != 0 {
		t.Fatalf("first group = %+v, want the specials", groups[0])
	}
	wantEPs := []int{9, 8, 7}
	for i, want := range wantEPs {
		if groups[i+1].EP != want {
			t.Fatalf("group %d EP = %d, want %d", i+1, groups[i+1].EP, want)
		}
	}
	if len(groups[2].Items) != 2 {
		t.Fatalf("issue 8 holds %d videos, want 2", len(groups[2].Items))
	}
}

// Sections keep the panel's fixed order and leave out the bands a group has
// nothing in, so no empty heading is ever drawn.
func TestSectionsOrderAndSkipEmptyBands(t *testing.T) {
	items := Parse(named(
		"2026-11-28 第8期 下 正片",
		"2026-11-27 第8期 上 正片",
		"2026-11-26 第8期 预告",
		"2026-11-25 第8期 番外 大吵架家",
	))
	groups := Groups(items)
	sections := Sections(groups[0])
	if len(sections) != 4 {
		t.Fatalf("sections = %d, want 4", len(sections))
	}
	want := []SectionLabel{SectionTrailer, SectionTop, SectionBottom, SectionExtra}
	for i, label := range want {
		if sections[i].Label != label {
			t.Fatalf("section %d = %d, want %d", i, sections[i].Label, label)
		}
	}
	if got := sections[1].Items[0].Topic; got != "" {
		t.Fatalf("top band topic = %q, want empty", got)
	}
}

// Two videos on one date are ordered the main cut first, then the performance
// cut, then the extra, then the trailer.
func TestSectionsOrderSameDayByKind(t *testing.T) {
	items := Parse(named(
		"2026-11-28 第8期 预告",
		"2026-11-28 第8期 番外 加更",
		"2026-11-28 第8期 上 纯享",
		"2026-11-28 第8期 上 正片",
	))
	group := Groups(items)[0]
	sections := Sections(group)
	var order []Kind
	for _, section := range sections {
		for _, item := range section.Items {
			order = append(order, item.Kind)
		}
	}
	want := []Kind{KindTrailer, KindMain, KindPure, KindExtra}
	if len(order) != len(want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order = %v, want %v", order, want)
		}
	}
}

// A long show is split into spans of fifty, the last one short.
func TestSegmentsSplitALongRun(t *testing.T) {
	got := Segments(170)
	if len(got) != 4 {
		t.Fatalf("segments = %d, want 4", len(got))
	}
	want := []Segment{{1, 50}, {51, 100}, {101, 150}, {151, 170}}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("segment %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if got := Segments(0); got != nil {
		t.Fatalf("Segments(0) = %v, want nil", got)
	}
	if got := Segments(50); len(got) != 1 || got[0] != (Segment{1, 50}) {
		t.Fatalf("Segments(50) = %v, want one full span", got)
	}
}

// Search reads the topic and the raw name, and ignores spacing and
// full-width/half-width differences.
func TestMatchIgnoresSpacingAndWidth(t *testing.T) {
	item := Parse(named("第8期 上 泼水猎词纯享"))[0]
	cases := []struct {
		term string
		want bool
	}{
		{"猎词", true},
		{"泼水 猎词", true},
		{"泼水猎词", true},
		{"第8期", true},
		{"第 8 期", true},
		{"超女", false},
		{"", true},
	}
	for _, test := range cases {
		if got := Match(item, test.term); got != test.want {
			t.Fatalf("Match(%q) = %v, want %v", test.term, got, test.want)
		}
	}
	wide := Parse(named("第８期 上 泼水猎词纯享"))[0]
	if !Match(wide, "第8期") {
		t.Fatal("a full-width number did not match its half-width term")
	}
}

// The key of a video is what it is, not where it sits: a second line that lists
// the same videos in another order hands back the same keys.
func TestKeyFollowsTheVideoNotItsPosition(t *testing.T) {
	first := Parse(named("第8期 上 泼水猎词纯享", "第8期 下 正片"))
	second := Parse(named("第8期 下 正片", "第8期 上 泼水猎词纯享"))
	if first[0].Key() != second[1].Key() {
		t.Fatalf("keys %q and %q differ for the same video", first[0].Key(), second[1].Key())
	}
	if first[0].Key() == first[1].Key() {
		t.Fatal("two different videos share a key")
	}
}

// Items carry the source's own record so the player can open them, and the
// position in the source's list.
func TestParseKeepsTheSourceRecord(t *testing.T) {
	items := Parse([]source.Episode{
		{ID: "x", Number: 1, Title: "第1集 出发", Payload: "p1"},
		{ID: "y", Number: 2, Title: "第2集 抵达", Payload: "p2"},
	})
	if items[1].Index != 1 {
		t.Fatalf("Index = %d, want 1", items[1].Index)
	}
	if items[1].Episode.Payload != "p2" || items[1].Episode.ID != "y" {
		t.Fatalf("episode = %+v, want the source's record", items[1].Episode)
	}
	if items[1].Title() != "抵达" {
		t.Fatalf("Title() = %q, want the topic", items[1].Title())
	}
	unnamed := Parse([]source.Episode{{ID: "z", Title: "无规律"}})[0]
	if unnamed.Title() != "无规律" {
		t.Fatalf("Title() = %q, want the raw name", unnamed.Title())
	}
}

// MaxEP reports the highest issue, and 0 when nothing is numbered.
func TestMaxEP(t *testing.T) {
	if got := MaxEP(Parse(named("第3期 正片", "第11期 正片"))); got != 11 {
		t.Fatalf("MaxEP = %d, want 11", got)
	}
	if got := MaxEP(nil); got != 0 {
		t.Fatalf("MaxEP(nil) = %d, want 0", got)
	}
}

// Runs separates a season that counts up one video per number from a variety
// show whose numbers each hold several videos: the first reads as a matrix of
// numbers, the second has to keep its videos visible under their issue.
func TestRunsReadsASeasonNotASetOfIssues(t *testing.T) {
	series := Parse(numbered(12, "EP%d 失物招领处"))
	if !Runs(series) {
		t.Fatalf("a season of twelve episodes is not a run: %+v", series)
	}

	// A variety show numbers its issues but hangs an upper and a lower half
	// off each one: two videos share a number, so a matrix of numbers would
	// hide one of them.
	variety := Parse(named(
		"2026-11-28 第8期 上 泼水猎词正片",
		"2026-11-28 第8期 下 泼水猎词正片",
		"2026-11-29 第9期 上 泼水猎词正片",
		"2026-11-29 第9期 下 泼水猎词正片",
	))
	if Runs(variety) {
		t.Fatalf("a set of issues with two halves each is not a run: %+v", variety)
	}

	// Numbers that skip are not a line: three tagged videos are not a season.
	sparse := Parse(named("第1集", "第8集", "第41集"))
	if Runs(sparse) {
		t.Fatalf("three far-apart numbers are not a run: %+v", sparse)
	}

	// A special rides along a season without breaking its line.
	withSpecial := Parse(named("第1集 缘起", "第2集 相遇", "第3集 告白", "番外 花絮"))
	if !Runs(withSpecial) {
		t.Fatalf("one special broke the run of three episodes: %+v", withSpecial)
	}

	if Runs(nil) {
		t.Fatal("an empty list is not a run")
	}
	if Runs(Parse(named("特别企划"))) {
		t.Fatal("a single unnamed video is not a run")
	}
}

// Numbered keeps the videos that carry a number and drops the ones that do not,
// so a matrix can be drawn from it without a special landing in a cell.
func TestNumberedDropsWhatHasNoNumber(t *testing.T) {
	items := Parse(named("第1集", "番外 花絮", "第2集"))
	got := Numbered(items)
	if len(got) != 2 {
		t.Fatalf("Numbered = %d items, want 2: %+v", len(got), got)
	}
	for _, item := range got {
		if item.EP != 1 && item.EP != 2 {
			t.Fatalf("a numbered item with no number: %+v", item)
		}
	}
}

// No name, however strange, may panic the parser.
func TestParseTitleNeverPanics(t *testing.T) {
	names := []string{
		"", " ", "\x00", "第", "第期", "第-1期", "上", "下中", "正片纯享番外预告",
		"999999999999999999999999-1", "2026-99-99 第1期", "S01E", "E", "EP",
		"第8期 上 上 上", "((((第8期))))", "第8期 完整完整版版",
	}
	for _, name := range names {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("ParseTitle(%q) panicked: %v", name, r)
				}
			}()
			ParseTitle(name)
		}()
	}
}

// named builds a source list from names alone, numbering the rows so a rule
// that maps no number field behaves the way a real one does.
func named(names ...string) []source.Episode {
	out := make([]source.Episode, 0, len(names))
	for i, name := range names {
		// No number field: a rule that maps none leaves the number at zero, so
		// the name is the only thing the parser can go on.
		out = append(out, source.Episode{ID: "ep-" + strconv.Itoa(i), Title: name})
	}
	return out
}

// numbered builds a run of episodes named by a format.
func numbered(count int, format string) []source.Episode {
	out := make([]source.Episode, 0, count)
	for i := 1; i <= count; i++ {
		out = append(out, source.Episode{ID: "ep-" + strconv.Itoa(i), Title: fmt.Sprintf(format, i)})
	}
	return out
}

func TestParsePreservesDuration(t *testing.T) {
	items := Parse([]source.Episode{
		{ID: "ep-1", Title: "第1期 上 正片", Duration: 42*time.Minute + 15*time.Second},
		{ID: "ep-2", Title: "第1期 番外"},
	})
	if len(items) != 2 {
		t.Fatalf("got %d items, want 2", len(items))
	}
	if items[0].Duration != 42*time.Minute+15*time.Second {
		t.Fatalf("item[0].Duration = %v, want 42m15s", items[0].Duration)
	}
	if items[1].Duration != 0 {
		t.Fatalf("item[1].Duration = %v, want 0", items[1].Duration)
	}
}
