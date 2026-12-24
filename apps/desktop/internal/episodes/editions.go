package episodes

import (
	"regexp"
	"slices"
	"strconv"
	"time"
)

// Edition is one issue of a show and its videos, or one day of a show that
// numbers none.
type Edition struct {
	// EP is the issue's number, 0 for a day.
	EP    int
	Day   time.Time
	Items []Item
}

// ID tells an edition from the others of its show and is never 0: its number,
// or its day as eight digits.
func (e Edition) ID() int {
	if e.EP > 0 {
		return e.EP
	}
	y, m, d := e.Day.Date()
	return (y*100+int(m))*100 + d
}

// Number is the edition's, the run of them that a single video covers, or
// nothing for a day.
func (e Edition) Number() string {
	if e.EP == 0 {
		return ""
	}
	if len(e.Items) == 1 {
		if run := e.Items[0].run(); run != "" {
			return run
		}
	}
	return strconv.Itoa(e.EP)
}

// run is the numbers a video covers, where its name is nothing but those.
func (i Item) run() string {
	m := runOnly.FindStringSubmatch(i.Topic)
	if m == nil {
		return ""
	}
	return m[1] + "-" + m[2]
}

var runOnly = regexp.MustCompile(`^\s*(?:` + hanDi + `\s*)?(\d+)\s*[-~\x{2013}]\s*(\d+)\s*[` + hanQi + hanJi + hanHua + `]?\s*$`)

// Days are the days its videos came out on, the first one first.
func (e Edition) Days() []time.Time {
	var out []time.Time
	for _, i := range e.Items {
		if !i.AirDate.IsZero() && !slices.ContainsFunc(out, i.AirDate.Equal) {
			out = append(out, i.AirDate)
		}
	}
	slices.SortFunc(out, time.Time.Compare)
	return out
}

// Editions files videos by issue, or by day where none has a number, the newest
// first. rest are those that belong to none. Within an edition the full cuts
// come first, each kind in the order of its parts.
func Editions(items []Item) (all []Edition, rest []Item) {
	byDay := MaxEP(items) == 0
	at := map[int]int{}
	for _, item := range items {
		e := Edition{EP: max(item.EP, 0)}
		if byDay {
			e.Day = item.AirDate
		}
		if e.EP == 0 && e.Day.IsZero() {
			rest = append(rest, item)
			continue
		}
		i, ok := at[e.ID()]
		if !ok {
			i = len(all)
			at[e.ID()] = i
			all = append(all, e)
		}
		all[i].Items = append(all[i].Items, item)
	}
	slices.SortStableFunc(all, func(a, b Edition) int {
		if a.EP != b.EP {
			return b.EP - a.EP
		}
		return b.Day.Compare(a.Day)
	})
	for _, e := range all {
		slices.SortStableFunc(e.Items, func(a, b Item) int {
			if a.Kind != b.Kind {
				return int(a.Kind) - int(b.Kind)
			}
			return partRank(a.Part) - partRank(b.Part)
		})
	}
	return all, rest
}

func partRank(p Part) int { return slices.Index([]Part{PartNone, PartTop, PartMiddle, PartBottom}, p) }

// Singles reports whether every edition is one video.
func Singles(all []Edition) bool {
	return !slices.ContainsFunc(all, func(e Edition) bool { return len(e.Items) != 1 })
}

// Telling reports whether a name says more than which edition it is.
func (e Edition) Telling() bool {
	return slices.ContainsFunc(e.Items, func(i Item) bool { return i.Topic != "" && !i.Dated() && i.run() == "" && i.Subject("") != "" })
}
