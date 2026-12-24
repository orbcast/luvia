package titles

import (
	"testing"
	"time"

	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/locales"
)

var english = locales.In("en")

func TestFoundSaysHowFarAShowHasCome(t *testing.T) {
	for name, tc := range map[string]struct {
		card source.Card
		want string
	}{
		"a film":                     {source.Card{Kind: source.Movie, Year: 2025, Area: "Iceland", Remarks: "4K"}, english.SearchYearArea("2025", "Iceland")},
		"a running series":           {source.Card{Kind: source.Series, Remarks: "4K 更新至第 18 集"}, english.EpisodesUpdating("18")},
		"a finished series":          {source.Card{Kind: source.Series, Remarks: "全 24 集"}, english.EpisodesComplete(24)},
		"a variety show in episodes": {source.Card{Kind: source.Variety, Year: 2026, Area: "Finland", Remarks: "更新至第 6 集"}, english.EpisodesUpdating("6")},
		"a variety show in issues":   {source.Card{Kind: source.Variety, Year: 2026, Area: "Finland", Remarks: "2026-11-30"}, english.SearchYearArea("2026", "Finland")},
		"a film without a place":     {source.Card{Kind: source.Movie, Year: 2025}, "2025"},
	} {
		if got := Found(english, tc.card); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestTimeLeftNeverReadsAsNothing(t *testing.T) {
	short, long := TimeLeft(english, 20*time.Second), TimeLeft(english, 72*time.Minute)
	if short == "" || long == "" || short == long {
		t.Fatalf("left %q and %q", short, long)
	}
}
