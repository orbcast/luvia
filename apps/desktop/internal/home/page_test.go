package home

import (
	"fmt"
	"testing"
	"time"

	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/source"
)

func TestTheWeekStartsOnMonday(t *testing.T) {
	monday := time.Date(2026, 11, 9, 0, 0, 0, 0, time.Local)
	for i := range weekdayCount {
		at := monday.AddDate(0, 0, i).Add(20 * time.Hour)
		if got := weekdayIndex(at); got != i {
			t.Errorf("%v is day %d, want %d", at.Weekday(), got, i)
		}
		if got := weekStart(at); !got.Equal(monday) {
			t.Errorf("the week of %v starts at %v", at, got)
		}
	}
}

func TestFollowsOnADay(t *testing.T) {
	day := time.Date(2026, 11, 12, 0, 0, 0, 0, time.Local)
	got := followsOn([]library.Follow{
		{Title: "Same day", UpdatedAt: day.Add(9 * time.Hour).UTC()},
		{Title: "Day before", UpdatedAt: day.Add(-time.Minute)},
		{Title: "Never"},
	}, day)
	if len(got) != 1 || got[0].Title != "Same day" {
		t.Fatalf("got %+v", got)
	}
}

func TestFeaturedPicksTheSectionWithStills(t *testing.T) {
	var wide []source.Card
	for i := range slideLimit + 2 {
		wide = append(wide, source.Card{Ref: source.Ref{ID: fmt.Sprint(i)}, BackdropURL: "https://cdn.example/still.jpg"})
	}
	posters := source.Section{Cards: []source.Card{{Ref: source.Ref{ID: "poster"}}}}
	if got := featured(source.Home{Sections: []source.Section{posters, {Cards: wide}}}); len(got) != slideLimit || got[0].ID != "0" {
		t.Fatalf("got %+v, want the first %d stills", got, slideLimit)
	}
	if got := featured(source.Home{Sections: []source.Section{{}, posters}}); len(got) != 1 {
		t.Fatalf("without stills got %+v, want the posters", got)
	}
	if got := featured(source.Home{}); len(got) != 0 {
		t.Fatalf("an empty home features %+v", got)
	}
}
