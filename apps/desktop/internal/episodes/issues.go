package episodes

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// Day is one day an issue was published on, and its videos in the source's
// order. A video without a date is filed under a day of none.
type Day struct {
	Date  time.Time
	Items []Item
}

// Issue is one issue and the days it was published on, the newest first.
// EP is 0 for the videos the source numbered none of.
type Issue struct {
	EP   int
	Days []Day
}

// Count is how many videos the issue holds.
func (i Issue) Count() int {
	n := 0
	for _, d := range i.Days {
		n += len(d.Items)
	}
	return n
}

// Issues files videos by issue and day, the newest first.
func Issues(items []Item) []Issue {
	type key struct {
		date string
		ep   int
	}
	type filed struct {
		Day
		ep int
	}
	var days []filed
	at := map[key]int{}
	for _, item := range items {
		k := key{ep: item.EP}
		if !item.AirDate.IsZero() {
			k.date = item.AirDate.Format(time.DateOnly)
		}
		i, ok := at[k]
		if !ok {
			i = len(days)
			at[k] = i
			days = append(days, filed{Day{Date: item.AirDate}, item.EP})
		}
		days[i].Items = append(days[i].Items, item)
	}
	slices.SortStableFunc(days, func(a, b filed) int {
		switch {
		case a.Date.Equal(b.Date):
			return b.ep - a.ep
		case a.Date.IsZero():
			return 1
		case b.Date.IsZero():
			return -1
		default:
			return b.Date.Compare(a.Date)
		}
	})
	var out []Issue
	for _, d := range days {
		i := slices.IndexFunc(out, func(x Issue) bool { return x.EP == d.ep })
		if i < 0 {
			i = len(out)
			out = append(out, Issue{EP: d.ep})
		}
		out[i].Days = append(out[i].Days, d.Day)
	}
	return out
}

var (
	// subjectDate is a day in front of a name, with or without punctuation.
	subjectDate = regexp.MustCompile(`^\s*\d{4}[-./]?\d{1,2}[-./]?\d{1,2}\s*`)
	// subjectIssue is an issue number in front of a name, with whatever
	// separates it from the subject.
	subjectIssue = regexp.MustCompile(
		`^\s*(?:\x{7b2c}\s*)?\d+\s*[\x{671f}\x{96c6}\x{8bdd}][\s\x{00b7}\x{3001},:-]*`)
	// onlyDate is a name that is a day and nothing else.
	onlyDate = regexp.MustCompile(`^\d{6,8}$`)
)

// cutMarks are left between a name's markers and its subject.
const cutMarks = " -\u00b7\u3001\uff0c"

// Subject is what a video is about, without what its row already says: the day,
// the issue and cut, the word for its version. It is empty for a name holding
// nothing else.
func (i Item) Subject(cut string) string {
	raw := strings.TrimSpace(i.Raw)
	name := strings.TrimSpace(i.Topic)
	if name == "" {
		name = raw
	}
	name = subjectIssue.ReplaceAllString(subjectDate.ReplaceAllString(name, ""), "")
	if cut != "" {
		name = strings.TrimPrefix(strings.TrimSpace(name), cut)
	}
	name = strings.Trim(name, cutMarks)
	switch {
	case name == "" || name == cut:
		return ""
	case name == raw && onlyDate.MatchString(raw):
		return ""
	default:
		return name
	}
}
