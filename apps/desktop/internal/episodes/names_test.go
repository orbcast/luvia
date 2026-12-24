package episodes

import (
	"slices"
	"testing"

	"luvia/apps/desktop/internal/source"
)

func parsed(names ...string) []Item {
	var list []source.Episode
	for _, name := range names {
		list = append(list, source.Episode{Title: name})
	}
	return Parse(list)
}

func numbers(items []Item) []int {
	var out []int
	for _, i := range items {
		out = append(out, i.EP)
	}
	return out
}

func TestParseReadsBareNumbers(t *testing.T) {
	for _, test := range []struct {
		names []string
		want  []int
	}{
		{[]string{"01", "02", "3"}, []int{1, 2, 3}},
		{[]string{"81集", "82话"}, []int{81, 82}},
		{[]string{"1080", "2012"}, []int{0, 0}}, // a resolution and a year
		{[]string{"0"}, []int{0}},
		{[]string{"1-20", "21-40", "第41集"}, []int{1, 21, 41}},
		{[]string{"1-20", "1-27"}, []int{0, 0}}, // days
	} {
		items := parsed(test.names...)
		if got := numbers(items); !slices.Equal(got, test.want) {
			t.Errorf("%v reads as %v, want %v", test.names, got, test.want)
		}
	}
	if got := parsed("1-20", "21-40")[1].Topic; got != "21-40" {
		t.Errorf("a span is called %q", got)
	}
}

func TestReadListsWhatHasNoNumber(t *testing.T) {
	for _, names := range [][]string{{"正片"}, {"国语", "粤语"}, {"20261228", "花絮"}} {
		if got := Read(parsed(names...)).Layout; got != LayoutList {
			t.Errorf("%v takes layout %v", names, got)
		}
	}
}

func TestReadFilesDaysAsEditions(t *testing.T) {
	if got := Read(parsed("20261228", "第20261227期")).Layout; got != LayoutGrouped {
		t.Errorf("a show by its days takes layout %v", got)
	}
}

func TestDaysNameWhatHasNoOtherName(t *testing.T) {
	items := parsed("第20261228期", "11-28", "2026-12-28 杀青特辑", "2026-12-28 第3期", "20261228期 加更")
	for i, want := range []bool{true, true, false, false, false} {
		if items[i].Dated() != want {
			t.Errorf("%q is named by its day: %v", items[i].Raw, !want)
		}
	}
	if a, b := DayName(items[0].AirDate), DayName(items[1].AirDate); a != "2026-12-28" || b != "11-28" {
		t.Errorf("the days read %q and %q", a, b)
	}
}

func TestSegmentsNameThemselves(t *testing.T) {
	all := Segments(101)
	if a, b := all[1].String(), all[2].String(); a != "51-100" || b != "101" {
		t.Fatalf("segments are called %q and %q", a, b)
	}
	for ep, want := range map[int]int{0: 0, 1: 0, 50: 0, 51: 1, 101: 2} {
		if got := SegmentOf(ep); got != want {
			t.Errorf("%d is in segment %d, want %d", ep, got, want)
		}
	}
}
