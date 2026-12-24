package episodes

import (
	"regexp"
	"strings"
)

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
