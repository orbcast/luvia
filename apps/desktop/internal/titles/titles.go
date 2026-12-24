// Package titles reads what a source's card says about a title: whether it is
// still running, how good its print is, and the lines a page writes from it.
package titles

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/locales"
)

// marker makes a needle from runes: these match a source's data, and are no
// copy of the interface's.
func marker(codes ...rune) string { return string(codes) }

// The words sources mark a card with.
var (
	shortMarkers     = []string{"short", marker(0x77ED, 0x5267)}
	completedMarkers = []string{"complete", "completed", "full", marker(0x5B8C, 0x7ED3)}
	fourKMarkers     = []string{"4k", "2160"}
	dolbyMarkers     = []string{"dolby vision", "dolby-vision"}
)

const (
	whole       = rune(0x5168)
	episodeUnit = rune(0x96C6)
)

// says reports whether a card's remarks or tags hold one of the words.
func says(card source.Card, words []string) bool {
	text := strings.ToLower(card.Remarks + " " + strings.Join(card.Tags, " "))
	return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(text, w) })
}

// Short reports a short drama, which sources file under series.
func Short(card source.Card) bool { return says(card, shortMarkers) }

// FourK reports a print in 4K.
func FourK(card source.Card) bool { return says(card, fourKMarkers) }

// Updating reports whether a show still airs. A film is complete, and a show is
// only once its card says so.
func Updating(card source.Card) bool {
	if card.Kind == source.Movie || says(card, completedMarkers) {
		return false
	}
	text := card.Remarks + " " + strings.Join(card.Tags, " ")
	return !strings.ContainsRune(text, whole) || !strings.ContainsRune(text, episodeUnit)
}

// KindName names a kind as its category does.
func KindName(m locales.Messages, kind source.Kind) string {
	switch kind {
	case source.Movie:
		return m.CategoryMovie()
	case source.Series:
		return m.CategorySeries()
	case source.Anime:
		return m.CategoryAnime()
	case source.Variety:
		return m.CategoryVariety()
	default:
		return ""
	}
}

// kindOf is KindName of a card, telling short dramas from series.
func kindOf(m locales.Messages, card source.Card) string {
	if Short(card) {
		return m.CategoryShort()
	}
	return KindName(m, card.Kind)
}

// Badge is what a cover's corner says: its print, and whether it still airs.
func Badge(m locales.Messages, card source.Card, updating bool) string {
	quality, status := m.QualityHdShort(), m.StatusCompleted()
	if FourK(card) {
		quality = m.Quality4kShort()
	}
	if updating {
		status = m.StatusUpdating()
	}
	return quality + " " + status
}

// Quality names a card's print in full, and the brand its source states.
func Quality(m locales.Messages, card source.Card) string {
	name := m.QualityHd()
	if FourK(card) {
		name = m.Quality4k()
	}
	if says(card, dolbyMarkers) {
		name += m.ListSeparator() + m.DolbyVision()
	}
	return name
}

// Meta is a card's year, kind and place.
func Meta(m locales.Messages, card source.Card) string {
	place := card.Area
	if place == "" && len(card.Tags) > 0 {
		place = card.Tags[0]
	}
	return join(" · ", year(card.Year), kindOf(m, card), place)
}

// Hero is the line under the featured title: its year and first two tags.
func Hero(m locales.Messages, card source.Card) string {
	tags := card.Tags[:min(2, len(card.Tags))]
	return join(m.ListSeparator(), append([]string{year(card.Year)}, tags...)...)
}

// Found is the line under a search result: how far a show has come, or a film's
// year and place.
func Found(m locales.Messages, card source.Card) string {
	n := episodeTotal(card.Remarks)
	if card.Kind == source.Movie || n == 0 && card.Kind != source.Series && card.Kind != source.Anime {
		if card.Year > 0 && card.Area != "" {
			return m.SearchYearArea(year(card.Year), card.Area)
		}
		return join("", year(card.Year), card.Area)
	}
	switch updating := Updating(card); {
	case n > 0 && updating:
		return m.EpisodesUpdating(strconv.Itoa(n))
	case n > 0:
		return m.EpisodesComplete(n)
	case updating:
		return m.StatusUpdating()
	default:
		return m.StatusCompleted()
	}
}

// episodeTotal reads the number before the first episode unit in remarks, or 0.
func episodeTotal(remarks string) int {
	runes := []rune(remarks)
	end := slices.Index(runes, episodeUnit)
	// The number may stand apart from its unit.
	for end > 0 && runes[end-1] == ' ' {
		end--
	}
	from := end
	for from > 0 && runes[from-1] >= '0' && runes[from-1] <= '9' {
		from--
	}
	if end < 0 || from == end {
		return 0
	}
	n, _ := strconv.Atoi(string(runes[from:end]))
	return n
}

// TimeLeft writes how much of an episode is still ahead, in hours and minutes.
func TimeLeft(m locales.Messages, left time.Duration) string {
	minutes := int(left.Minutes())
	var parts []string
	if h := minutes / 60; h > 0 {
		parts = append(parts, strconv.Itoa(h)+" "+m.HoursShort())
	}
	if minutes%60 > 0 || minutes < 60 {
		parts = append(parts, strconv.Itoa(minutes%60)+" "+m.MinutesShort())
	}
	return m.TimeLeft(strings.Join(parts, m.ListSeparator()))
}

// Newest orders cards by year, the latest first and those without one last,
// keeping the source's order within a year.
func Newest(cards []source.Card) []source.Card {
	out := slices.Clone(cards)
	slices.SortStableFunc(out, func(a, b source.Card) int { return cmp.Compare(max(b.Year, 0), max(a.Year, 0)) })
	return out
}

// Append adds the cards of a further page to those already here, leaving out
// the ones a source repeats.
func Append(cards, more []source.Card) []source.Card {
	seen := make(map[source.Ref]bool, len(cards)+len(more))
	out := slices.Clone(cards)
	for _, card := range cards {
		seen[card.Ref] = true
	}
	for _, card := range more {
		if !seen[card.Ref] {
			seen[card.Ref] = true
			out = append(out, card)
		}
	}
	return out
}

func year(n int) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func join(sep string, parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), sep)
}
