// Package episodes reads the names a source gives its episodes and works out
// what each one is: which episode or issue it belongs to, which part of that
// issue it covers, what kind of cut it is, and what it is actually about.
//
// Sources name the same show in wildly different ways — "2026-11-28 第8期 上
// 泼水猎词纯享", "S01E18 失物招领处", "第156集" — and a panel that lists them
// verbatim becomes a wall of near-identical boxes. Parsing first, then choosing
// a layout from the parsed result, keeps one panel serving all three shapes.
//
// Everything here is pure: no I/O, no UI, no clock. The panel decides what to
// draw; this package only says what the names mean.
package episodes

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"luvia/apps/desktop/internal/source"
)

// Part is which slice of an issue a video covers: the upper half of a variety
// episode, the lower half, or the middle of a three-way split.
type Part uint8

const (
	PartNone Part = iota
	PartTop
	PartMiddle
	PartBottom
)

// Kind is the version of an episode: the main cut, a performance-only cut, an
// extra, a trailer, or behind-the-scenes material.
type Kind uint8

const (
	KindMain Kind = iota
	KindPure
	KindExtra
	KindTrailer
	KindBehind
)

// The words a source puts in front of an episode name, written as escapes so
// the literals in this file carry no CJK text of their own: user-facing copy
// goes through the catalogs, and these are patterns, not copy.
const (
	hanDi      = "\u7b2c" // issue/episode marker
	hanQi      = "\u671f" // issue
	hanJi      = "\u96c6" // episode
	hanHua     = "\u8bdd" // installment
	hanShang   = "\u4e0a" // upper
	hanXia     = "\u4e0b" // lower
	hanZhong   = "\u4e2d" // middle
	hanZheng   = "\u6b63\u7247"
	hanQuanP   = "\u5168\u7247"
	hanWanZ    = "\u5b8c\u6574\u7248"
	hanChunX   = "\u7eaf\u4eab"
	hanJiaG    = "\u52a0\u66f4"
	hanCaiD    = "\u8d85\u524d\u5f69\u86cb"
	hanCaiD2   = "\u5f69\u86cb"
	hanXianD   = "\u5148\u5bfc"
	hanYuG     = "\u9884\u544a"
	hanHuaX    = "\u82b1\u7d6e"
	hanTeJi    = "\u7279\u8f91"
	hanFanW    = "\u756a\u5916"
	hanShangJ  = "\u4e0a\u96c6"
	hanXiaJ    = "\u4e0b\u96c6"
	hanTeBie   = "\u7279\u522b\u7bc7"
	hanJianJi  = "\u526a\u8f91"
	hanZhengP2 = "\u6b63\u5f0f\u7247"
)

var (
	// A date in front of the name: 2026-11-28, 2026.11.28, 11-28.
	datePrefix = regexp.MustCompile(`^\s*(?:\d{4}[-./]\d{1,2}[-./]\d{1,2}|(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\b|\d{1,2}[-/.]\d{1,2})\s*`)
	// A span of issues named as one: 151-170, with or without the marker.
	spanPrefix = regexp.MustCompile(hanDi + `?\s*(\d+)\s*[-~\x{2013}\x{2014}]\s*(\d+)\s*[` + hanQi + hanJi + hanHua + `]?`)
	// An issue number written in the source's own words.
	issuePrefix = regexp.MustCompile(hanDi + `\s*(\d+)\s*[` + hanQi + hanJi + hanHua + `]`)
	// A season-and-episode number, as "S01E18".
	seasonEpisode = regexp.MustCompile(`(?i)\bS\s*\d+\s*E\s*(\d+)`)
	// An episode number as "EP12" or "E12", not the tail of a word.
	episodePrefix = regexp.MustCompile(`(?i)(?:^|[^A-Za-z])E\s*P?\s*(\d+)`)
	// A number alone, or with its counter and no ordinal mark.
	bareEpisode = regexp.MustCompile(`^\s*(\d{1,4})\s*([` + hanQi + hanJi + hanHua + `]?)\s*$`)
	// The marks of a release's file name: its resolution, where it was taken
	// from, how it is encoded.
	releaseName = regexp.MustCompile(`(?i)[. _-](?:\d{3,4}p|web-?dl|web-?rip|blu-?ray|hdtv|[xh]\.?26[45]|hevc)(?:[. _-]|$)`)
	// Issues named as a span and nothing else.
	onlySpan = regexp.MustCompile(`^\s*\d+\s*[-~\x{2013}\x{2014}]\s*\d+\s*$`)
	// The part a video covers, right after its number.
	partPrefix = regexp.MustCompile(`^\s*[.\x{00b7}\x{3001},:-]*\s*([` + hanShang + hanXia + hanZhong + `])`)
)

// kindWord is one word a source uses for a version of an episode, longest
// first so "完整版" is read before "正片" and "超前彩蛋" before "彩蛋".
type kindWord struct {
	word string
	kind Kind
}

var kindWords = []kindWord{
	{hanCaiD, KindExtra},
	{hanWanZ, KindMain},
	{hanZhengP2, KindMain},
	{hanTeJi, KindExtra},
	{hanHuaX, KindBehind},
	{hanXianD, KindTrailer},
	{hanYuG, KindTrailer},
	{hanCaiD2, KindExtra},
	{hanJiaG, KindExtra},
	{hanChunX, KindPure},
	{hanQuanP, KindMain},
	{hanZheng, KindMain},
	{hanFanW, KindExtra},
	{hanJianJi, KindBehind},
}

// Item is one playable episode with its name taken apart.
type Item struct {
	// Index is where the episode sits in the source's own list, which is what
	// the player needs to open it.
	Index int
	// Episode is the source's own record, kept whole for playback.
	Episode source.Episode
	// EP is the issue, episode or installment number, 0 when the name carries
	// none.
	EP int
	// Part is which slice of EP this video covers.
	Part Part
	// Kind is which version of EP it is.
	Kind Kind
	// Topic is what the video is about, with every prefix and version word
	// taken off: "泼水猎词" out of "第8期 上 泼水猎词纯享". Empty when the name
	// held nothing but its own markers.
	Topic string
	// AirDate is the date the name carried, zero when it carried none.
	AirDate time.Time
	// Duration is how long it runs, when the source or the player knows.
	Duration time.Duration
	// Raw is the name as the source gave it, kept for searching and for
	// showing when nothing else can be said.
	Raw string
}

// Title is what to show for this item when only one line fits: its topic, or
// the raw name when the topic is empty.
func (i Item) Title() string {
	if i.Topic != "" {
		return i.Topic
	}
	return i.Raw
}

// Key identifies the item the way the panel remembers it, across line switches
// and list reorderings: by what it is, not where it sits.
func (i Item) Key() string {
	return Key(i.EP, i.Part, i.Kind)
}

// Key is the identity of one video: its issue, part and kind. A source that
// lists the same videos on another line, in another order, still hands back
// the same keys, so what the viewer has watched stays watched.
func Key(ep int, part Part, kind Kind) string {
	return strconv.Itoa(ep) + ":" + strconv.Itoa(int(part)) + ":" + strconv.Itoa(int(kind))
}

// Parsed is one name taken apart, before the source's own episode record is
// attached.
type Parsed struct {
	EP      int
	SpanEnd int
	Part    Part
	Kind    Kind
	Topic   string
	AirDate time.Time
}

// ParseTitle reads one name.
func ParseTitle(name string) Parsed {
	raw := strings.TrimSpace(name)
	out := Parsed{Kind: KindMain}
	rest := raw

	if date, remainder, ok := takeDate(rest); ok {
		out.AirDate = date
		rest = remainder
	}

	ep, spanEnd, after, ok := takeNumber(rest)
	if ok {
		out.EP, out.SpanEnd = ep, spanEnd
		rest = after
	}
	if part, after, ok := takePart(rest); ok {
		out.Part = part
		// "\u4e0a\u96c6\u5b8c\u6574\u7248" names the part twice: the marker in front and the
		// word behind it. Drop the second one so the topic is what is left.
		rest = strings.TrimPrefix(strings.TrimSpace(after), partTail(part))
	}
	out.Topic, out.Kind = takeKind(rest)
	if out.EP > 0 && releaseName.MatchString(rest) {
		// What is left of a release's file name says nothing of the episode.
		out.Topic = ""
	}
	if out.EP == 0 {
		// Nothing said which issue this is: the whole name is what the video is
		// about, and the panel files it with the specials rather than guessing
		// an issue out of an ordinal.
		out.Topic = raw
		out.Part = PartNone
	}
	return out
}

// takeDate pulls a leading date off the name.
func takeDate(name string) (time.Time, string, bool) {
	loc := datePrefix.FindStringIndex(name)
	if loc == nil {
		return time.Time{}, name, false
	}
	text := strings.TrimSpace(name[loc[0]:loc[1]])
	rest := name[loc[1]:]
	date, ok := parseDate(text)
	if !ok {
		return time.Time{}, name, false
	}
	return date, rest, true
}

// parseDate reads the shapes a source writes a date in, without assuming a year
// it does not state: a name that says "11-28" is filed under that day of an
// unstated year, which still sorts inside one season.
func parseDate(text string) (time.Time, bool) {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		return r == '-' || r == '.' || r == '/'
	})
	if len(fields) == 1 {
		date, err := time.Parse("20060102", fields[0])
		return date, err == nil
	}
	numbers := make([]int, 0, 3)
	for _, field := range fields {
		value, err := strconv.Atoi(strings.TrimSpace(field))
		if err != nil {
			return time.Time{}, false
		}
		numbers = append(numbers, value)
	}
	switch len(numbers) {
	case 3:
		return time.Date(numbers[0], time.Month(numbers[1]), numbers[2], 0, 0, 0, 0, time.UTC), true
	case 2:
		if numbers[0] < 1 || numbers[0] > 12 || numbers[1] < 1 || numbers[1] > 31 {
			return time.Time{}, false // a span of issues
		}
		return time.Date(0, time.Month(numbers[0]), numbers[1], 0, 0, 0, 0, time.UTC), true
	default:
		return time.Time{}, false
	}
}

// takeNumber finds the issue number in the name and returns what is left after
// it.
func takeNumber(name string) (ep, spanEnd int, rest string, ok bool) {
	if loc := spanPrefix.FindStringSubmatchIndex(name); loc != nil {
		first, _ := strconv.Atoi(name[loc[2]:loc[3]])
		second, _ := strconv.Atoi(name[loc[4]:loc[5]])
		return first, second, name[loc[1]:], true
	}
	if loc := issuePrefix.FindStringSubmatchIndex(name); loc != nil {
		ep, _ = strconv.Atoi(name[loc[2]:loc[3]])
		return ep, 0, name[loc[1]:], true
	}
	if loc := seasonEpisode.FindStringSubmatchIndex(name); loc != nil {
		ep, _ = strconv.Atoi(name[loc[2]:loc[3]])
		return ep, 0, name[:loc[0]] + " " + name[loc[1]:], true
	}
	if loc := episodePrefix.FindStringSubmatchIndex(name); loc != nil {
		ep, _ = strconv.Atoi(name[loc[2]:loc[3]])
		return ep, 0, name[:loc[0]] + " " + name[loc[1]:], true
	}
	return 0, 0, name, false
}

// takePart reads the upper/lower/middle marker that follows the number.
func takePart(name string) (Part, string, bool) {
	loc := partPrefix.FindStringSubmatchIndex(name)
	if loc == nil {
		return PartNone, name, false
	}
	switch name[loc[2]:loc[3]] {
	case hanShang:
		return PartTop, name[loc[1]:], true
	case hanXia:
		return PartBottom, name[loc[1]:], true
	case hanZhong:
		return PartMiddle, name[loc[1]:], true
	}
	return PartNone, name, false
}

// partTail is the word that repeats a part marker: the "\u96c6" of "\u4e0a\u96c6".
func partTail(part Part) string {
	switch part {
	case PartTop:
		return hanJi
	case PartBottom:
		return hanJi
	case PartMiddle:
		return hanJi
	}
	return ""
}

// trimCut is the punctuation a version word may be wrapped in and still be
// read as one: a name written as a bracketed version word says the same thing
// as a bare one.
const trimCut = ".,:;\"'`-_/\\()[]{}" + punctCJK

// punctCJK is the punctuation sources write around a name, spelled out so no
// source file carries CJK text of its own.
const punctCJK = "\u00b7\u3001\u2014\u3008\u3009\u3010\u3011\uff08\uff09\uff0c\uff1a\uff1b\u3002\u201c\u201d"

// nameEnds separate a name from its number.
const nameEnds = " \t.,:;-_\u00b7\u3001\uff0c\uff1a"

// takeKind peels the version words off the name, at its end first and then at
// its start, and returns what is left as the topic along with the kind it read.
// The longest word wins, so "完整版" never leaves a stray "版".
func takeKind(name string) (topic string, kind Kind) {
	kind = KindMain
	rest := strings.TrimSpace(name)
	seen := false
	for pass := 0; pass < 2; pass++ {
		for {
			trimmed := strings.TrimFunc(rest, func(r rune) bool {
				return unicode.IsSpace(r) || strings.ContainsRune(trimCut, r)
			})
			word, found := trailingKindWord(trimmed)
			if !found {
				if pass == 1 {
					word, found = leadingKindWord(trimmed)
					if found {
						trimmed = strings.TrimSpace(trimmed[len(word):])
					}
				}
				if !found {
					rest = trimmed
					break
				}
			} else {
				trimmed = strings.TrimSpace(trimmed[:len(trimmed)-len(word)])
			}
			if kindOf, ok := kindOfWord(word); ok {
				kind = kindOf
				seen = true
			}
			rest = trimmed
		}
	}
	if !seen {
		// Brackets and quotes belong to a name no version word was taken from.
		return strings.Trim(name, nameEnds), KindMain
	}
	return rest, kind
}

func trailingKindWord(name string) (string, bool) {
	for _, entry := range kindWords {
		if strings.HasSuffix(name, entry.word) {
			return entry.word, true
		}
	}
	return "", false
}

func leadingKindWord(name string) (string, bool) {
	for _, entry := range kindWords {
		if strings.HasPrefix(name, entry.word) {
			return entry.word, true
		}
	}
	return "", false
}

func kindOfWord(word string) (Kind, bool) {
	for _, entry := range kindWords {
		if entry.word == word {
			return entry.kind, true
		}
	}
	return KindMain, false
}

// Parse takes apart every episode the source listed, in its own order.
func Parse(list []source.Episode) []Item {
	items := make([]Item, 0, len(list))
	// "1-20" is a day unless "21-40" stands beside it.
	spans := slices.ContainsFunc(list, func(e source.Episode) bool {
		_, _, day := takeDate(e.Title)
		return onlySpan.MatchString(e.Title) && !day
	})
	for index, episode := range list {
		title := episode.Title
		if spans && onlySpan.MatchString(title) {
			title = hanDi + strings.TrimSpace(title) + hanJi
		}
		parsed := ParseTitle(title)
		if parsed.SpanEnd > 0 && parsed.Topic == "" {
			// Its first number alone would name another video.
			parsed.Topic = strings.TrimSpace(episode.Title)
		}
		if n, ok := bareNumber(title, len(list)); ok && parsed.EP == 0 && (episode.Number == 0 || episode.Number == n) {
			parsed.EP, parsed.Topic = n, ""
		}
		if parsed.EP == 0 && episode.Number > 0 {
			// The name said nothing, but the rule did: a rule that maps a real
			// number field is stating the issue, not the row it came from.
			parsed.EP = episode.Number
			parsed.Topic = strings.TrimSpace(episode.Title)
			if parsed.Topic == "" {
				parsed.Topic = ""
			}
		}
		items = append(items, Item{
			Index:    index,
			Episode:  episode,
			EP:       parsed.EP,
			Part:     parsed.Part,
			Kind:     parsed.Kind,
			Topic:    parsed.Topic,
			AirDate:  parsed.AirDate,
			Duration: episode.Duration,
			Raw:      episode.Title,
		})
	}
	return items
}

// bareNumber reads a name that is a number and nothing else, or a number and its
// counter. One far past the length of the list is a year or a resolution.
func bareNumber(name string, listed int) (int, bool) {
	m := bareEpisode.FindStringSubmatch(name)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil && n > 0 && (m[2] != "" || n <= listed*2+2)
}

// Dated reports whether the day it was published is all a video's name says.
func (i Item) Dated() bool {
	_, rest, ok := takeDate(i.Raw)
	return ok && i.EP <= 0 && strings.TrimSpace(rest) == ""
}

// DayName writes a day as the source did, without a year it did not state.
func DayName(day time.Time) string {
	if day.Year() == 0 {
		return day.Format("01-02")
	}
	return day.Format(time.DateOnly)
}

// String is what a segment is called: its first number and its last.
func (s Segment) String() string {
	if s.From == s.To {
		return strconv.Itoa(s.From)
	}
	return strconv.Itoa(s.From) + "-" + strconv.Itoa(s.To)
}

// SegmentOf is the segment that holds an issue, the first for one without a
// number.
func SegmentOf(ep int) int { return max(ep-1, 0) / SegmentSize }

// MaxEP is the highest issue number among the items.
func MaxEP(items []Item) int {
	max := 0
	for _, item := range items {
		if item.EP > max {
			max = item.EP
		}
	}
	return max
}

// genericTopics are the words a topic must not be: a version word standing in
// for a topic says nothing about what the video holds.
var genericTopics = map[string]bool{
	hanZheng:            true,
	hanChunX:            true,
	hanFanW:             true,
	hanYuG:              true,
	hanHuaX:             true,
	hanShangJ + hanWanZ: true,
	hanXiaJ + hanWanZ:   true,
	hanJiaG:             true,
	hanXianD:            true,
}

// Layout is the shape a panel takes for a set of items.
type Layout uint8

const (
	// LayoutGrid is the numbered matrix of a show whose episodes run in a line:
	// one number per episode, a whole season on one screen.
	LayoutGrid Layout = iota
	// LayoutGrouped is the issue-by-issue list of a show that hangs many videos
	// off each issue: parts and cuts nested under the issue they belong to.
	LayoutGrouped
	// LayoutList is the row-per-video list of a show whose names carry readable
	// topics but which is neither a clean run nor a clean set of issues.
	LayoutList
)

// Reading is what the items say about the show, and the layout that follows
// from it.
type Reading struct {
	Layout Layout
	// MultiVersion is true when one issue carries more than one video of a
	// different part or kind.
	MultiVersion bool
	// Continuous is true when the items are one video per issue, in a run long
	// enough to be a season rather than a handful of specials.
	Continuous bool
	// Long is true when the show runs past the point where one screen of
	// numbers can hold it, so the matrix is split into segments.
	Long bool
	// Topics is true when most names say something about the video itself.
	Topics bool
	// MaxEP is the highest issue number in the set.
	MaxEP int
}

// Read works out what shape the items are and which layout serves them. The
// order matters: a clean run of episodes is a matrix even when a couple of
// specials ride along, and a show that hangs ten videos off one issue is a
// grouped list even when its issue numbers also run in a line.
func Read(items []Item) Reading {
	reading := Reading{MaxEP: MaxEP(items)}
	if len(items) == 0 {
		return reading
	}
	byIssue := map[int]map[string]bool{}
	unique := map[int]bool{}
	numbered := 0
	for _, item := range items {
		if item.EP <= 0 {
			continue
		}
		numbered++
		unique[item.EP] = true
		if byIssue[item.EP] == nil {
			byIssue[item.EP] = map[string]bool{}
		}
		byIssue[item.EP][strconv.Itoa(int(item.Part))+":"+strconv.Itoa(int(item.Kind))] = true
	}
	for _, versions := range byIssue {
		if len(versions) > 1 {
			reading.MultiVersion = true
			break
		}
	}
	if numbered >= 10 && float64(len(unique)) >= 0.9*float64(numbered) {
		reading.Continuous = true
	}
	reading.Long = reading.MaxEP >= 100

	withTopic := 0
	for _, item := range items {
		if isTopic(item.Topic) {
			withTopic++
		}
	}
	reading.Topics = float64(withTopic) >= 0.6*float64(len(items))

	switch {
	case numbered == 0:
		// A matrix of numbers has nothing to show.
		reading.Layout = LayoutList
	case reading.Continuous && !reading.MultiVersion:
		reading.Layout = LayoutGrid
	case !reading.Continuous && reading.MultiVersion:
		reading.Layout = LayoutGrouped
	case reading.Topics:
		reading.Layout = LayoutList
	case reading.MultiVersion:
		reading.Layout = LayoutGrouped
	default:
		reading.Layout = LayoutGrid
	}
	return reading
}

// isTopic reports whether a topic says something about the video: long enough
// to be a subject, and not one of the version words that stand in for one.
func isTopic(topic string) bool {
	trimmed := strings.TrimSpace(topic)
	if genericTopics[trimmed] {
		return false
	}
	return utf8.RuneCountInString(trimmed) >= 4
}

// Group is one issue and every video filed under it.
type Group struct {
	// EP is the issue number, 0 for the specials the source numbered none of.
	EP int
	// Items are the group's videos in the order the panel lists them.
	Items []Item
	// Special is true for the group of videos that carry no issue number.
	Special bool
}

// Section is one band inside a group: the trailers, the upper half, the lower
// half, the extras.
type Section struct {
	// Label says which band this is, so the view can name it in the viewer's
	// language.
	Label SectionLabel
	// Items are the band's videos, oldest first.
	Items []Item
}

// SectionLabel names a band of a group.
type SectionLabel uint8

const (
	SectionTrailer SectionLabel = iota
	SectionTop
	SectionBottom
	SectionMiddle
	SectionExtra
	SectionMain
	SectionPure
	SectionBehind
)

// The order bands appear in inside one group: what came before the issue, then
// the issue itself from the top down, then what came after it.
var sectionOrder = []SectionLabel{
	SectionTrailer,
	SectionTop,
	SectionBottom,
	SectionMiddle,
	SectionExtra,
	SectionMain,
	SectionPure,
	SectionBehind,
}

// labelOf files one video in a band.
func labelOf(item Item) SectionLabel {
	switch item.Kind {
	case KindTrailer:
		return SectionTrailer
	case KindExtra:
		return SectionExtra
	case KindBehind:
		if item.Part == PartNone {
			return SectionBehind
		}
	case KindPure:
		if item.Part == PartNone {
			return SectionPure
		}
	}
	switch item.Part {
	case PartTop:
		return SectionTop
	case PartBottom:
		return SectionBottom
	case PartMiddle:
		return SectionMiddle
	}
	if item.Kind == KindPure {
		return SectionPure
	}
	if item.Kind == KindBehind {
		return SectionBehind
	}
	return SectionMain
}

// Sections splits one group into its bands, in the panel's fixed order, leaving
// out the bands that hold nothing.
func Sections(group Group) []Section {
	buckets := map[SectionLabel][]Item{}
	for _, item := range group.Items {
		label := labelOf(item)
		buckets[label] = append(buckets[label], item)
	}
	out := make([]Section, 0, len(sectionOrder))
	for _, label := range sectionOrder {
		items := buckets[label]
		if len(items) == 0 {
			continue
		}
		sortItems(items)
		out = append(out, Section{Label: label, Items: items})
	}
	return out
}

// sortItems orders one band: oldest first, and on one date the main cut before
// the performance cut, the extra and the trailer.
func sortItems(items []Item) {
	order := func(kind Kind) int {
		switch kind {
		case KindMain:
			return 0
		case KindPure:
			return 1
		case KindExtra:
			return 2
		case KindTrailer:
			return 3
		default:
			return 4
		}
	}
	sortSliceStable(items, func(a, b Item) bool {
		if !a.AirDate.Equal(b.AirDate) {
			return a.AirDate.Before(b.AirDate)
		}
		if order(a.Kind) != order(b.Kind) {
			return order(a.Kind) < order(b.Kind)
		}
		return a.Index < b.Index
	})
}

// Groups files the items under their issues, newest issue first, with the
// specials in front of every issue as the panel's own group.
func Groups(items []Item) []Group {
	byIssue := map[int][]Item{}
	order := []int{}
	for _, item := range items {
		if _, ok := byIssue[item.EP]; !ok {
			order = append(order, item.EP)
		}
		byIssue[item.EP] = append(byIssue[item.EP], item)
	}
	specials := byIssue[0]
	issues := make([]int, 0, len(order))
	for _, ep := range order {
		if ep > 0 {
			issues = append(issues, ep)
		}
	}
	sortIntsDesc(issues)
	out := make([]Group, 0, len(issues)+1)
	if len(specials) > 0 {
		sortByDateDesc(specials)
		out = append(out, Group{EP: 0, Items: specials, Special: true})
	}
	for _, ep := range issues {
		out = append(out, Group{EP: ep, Items: byIssue[ep]})
	}
	return out
}

// sortByDateDesc puts the newest date first, keeping the source's order between
// videos of the same day.
func sortByDateDesc(items []Item) {
	sortSliceStable(items, func(a, b Item) bool {
		if a.AirDate.Equal(b.AirDate) {
			return a.Index < b.Index
		}
		return a.AirDate.After(b.AirDate)
	})
}

// Numbered is the items whose name or record carried a number, with the ones
// that carry none left out: a special has no place in a matrix of numbers.
func Numbered(items []Item) []Item {
	out := make([]Item, 0, len(items))
	for _, item := range items {
		if item.EP > 0 {
			out = append(out, item)
		}
	}
	return out
}

// Runs is whether the numbered items count up in one line, one video per
// number: a season of a series, an episode per entry, not a variety show whose
// numbers each hang several videos off them. A show with a second cut of a
// number (an upper and a lower half of one episode) is not a run either — the
// matrix has one cell per number and would hide the other video behind it.
func Runs(items []Item) bool {
	numbered := Numbered(items)
	if len(numbered) == 0 {
		return false
	}
	seen := map[int]bool{}
	low, high := numbered[0].EP, numbered[0].EP
	for _, item := range numbered {
		if right, ok := item.Episode.Number, item.Episode.Number > 0; ok && right != item.EP {
			// The record and the name disagree about which number this video
			// is: nothing here can be ordered into a line.
			return false
		}
		if seen[item.EP] {
			return false
		}
		seen[item.EP] = true
		if item.EP < low {
			low = item.EP
		}
		if item.EP > high {
			high = item.EP
		}
	}
	// A line is read by its numbers, so the numbers have to be dense: three
	// episodes numbered 1, 8 and 41 are three videos the source tagged, not a
	// season anyone reads as a matrix.
	return high-low+1 <= len(numbered)*2+2
}

// Segment is one span of the matrix a long show is split into.
type Segment struct {
	From int
	To   int
}

// SegmentSize is how many issues one segment of a long show holds.
const SegmentSize = 50

// Segments splits issues up to maxEP into spans of SegmentSize, the last one
// short.
func Segments(maxEP int) []Segment {
	if maxEP <= 0 {
		return nil
	}
	out := make([]Segment, 0, maxEP/SegmentSize+1)
	for from := 1; from <= maxEP; from += SegmentSize {
		to := from + SegmentSize - 1
		if to > maxEP {
			to = maxEP
		}
		out = append(out, Segment{From: from, To: to})
	}
	return out
}

// Match reports whether an item answers a search term, reading both the topic
// and the raw name and ignoring spacing and full-width/half-width differences.
func Match(item Item, term string) bool {
	needle := Normalize(term)
	if needle == "" {
		return true
	}
	return strings.Contains(Normalize(item.Topic), needle) ||
		strings.Contains(Normalize(item.Raw), needle)
}

// sortSliceStable orders items in place, keeping the original order of the ones
// the comparison calls equal.
func sortSliceStable(items []Item, less func(a, b Item) bool) {
	sort.SliceStable(items, func(i, j int) bool { return less(items[i], items[j]) })
}

// sortIntsDesc orders issue numbers newest first.
func sortIntsDesc(numbers []int) {
	sort.Sort(sort.Reverse(sort.IntSlice(numbers)))
}

// Normalize folds a string down to what a search compares: no spaces, no case,
// and no difference between full-width and half-width characters.
func Normalize(text string) string {
	var b strings.Builder
	for _, r := range text {
		switch {
		case unicode.IsSpace(r):
			continue
		case r >= 0xFF01 && r <= 0xFF5E:
			b.WriteRune(r - 0xFEE0)
		case r == 0x3000:
			continue
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}
