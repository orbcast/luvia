package episodes

import (
	"slices"
	"testing"

	"luvia/apps/desktop/internal/source"
)

func parsedNames(names ...string) []Item {
	var list []source.Episode
	for _, n := range names {
		list = append(list, source.Episode{ID: n, Title: n})
	}
	return Parse(list)
}

func numbersOf(all []Edition) []string {
	var out []string
	for _, e := range all {
		name := e.Number()
		if name == "" {
			name = DayName(e.Day)
		}
		out = append(out, name)
	}
	return out
}

func TestEditionsFileByIssueAndThenByDay(t *testing.T) {
	for _, c := range []struct {
		name             string
		names, want      []string
		rest             int
		singles, telling bool
	}{
		{"issues", []string{"2026-11-28 第8期 下 泼水猎词", "2026-11-28 第8期 上 泼水猎词", "第9期", "主题曲 MV"}, []string{"9", "8"}, 1, false, true},
		{"days", []string{"第20200216期", "第20200223期"}, []string{"2020-02-23", "2020-02-16"}, 0, true, false},
		{"runs", []string{"1-20", "21-40", "41集"}, []string{"41", "21-40", "1-20"}, 0, true, false},
		{"neither", []string{"HD国语", "HD粤语"}, nil, 2, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			all, rest := Editions(parsedNames(c.names...))
			if got := numbersOf(all); !slices.Equal(got, c.want) || len(rest) != c.rest {
				t.Fatalf("editions %v with %d over, want %v with %d", got, len(rest), c.want, c.rest)
			}
			if Singles(all) != c.singles || slices.ContainsFunc(all, Edition.Telling) != c.telling {
				t.Fatalf("singles %v, telling %v", Singles(all), slices.ContainsFunc(all, Edition.Telling))
			}
		})
	}
}

func TestAnEditionPutsFullCutsFirst(t *testing.T) {
	all, _ := Editions(parsedNames("2026-11-29 第8期 加更 彩蛋", "2026-11-28 第8期 下 甲", "2026-11-28 第8期 上 甲纯享", "2026-11-28 第8期 上 甲"))
	var got []int
	for _, i := range all[0].Items {
		got = append(got, i.Index)
	}
	if !slices.Equal(got, []int{3, 1, 2, 0}) {
		t.Fatalf("the videos come as %v", got)
	}
	if days := all[0].Days(); len(days) != 2 || DayName(days[0]) != "2026-11-28" {
		t.Fatalf("the days are %v", days)
	}
}
