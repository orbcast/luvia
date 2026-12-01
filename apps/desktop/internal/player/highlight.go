package player

import (
	"strings"

	"luvia/apps/desktop/internal/episodes"
)

// span is one piece of a name, and whether it is the part a search matched.
type span struct {
	text string
	hit  bool
}

// highlight cuts a name into the runs that answer the search and the runs that
// do not, so a row can tint the hit instead of leaving the viewer to find it.
// The match ignores case, spaces and full-width forms exactly as the filter
// does, which is why the cuts are taken back from the normalized text: a
// normalization that drops a letter would put every later cut one place off,
// so the rest of the name stays plain rather than marked in the wrong spot.
func highlight(text, term string) []span {
	term = episodes.Normalize(term)
	if term == "" || text == "" {
		return []span{{text: text}}
	}
	normalized := episodes.Normalize(text)
	at := strings.Index(normalized, term)
	if at < 0 {
		return []span{{text: text}}
	}
	start, end, ok := locate(text, at, at+len(term))
	if !ok {
		return []span{{text: text}}
	}
	out := make([]span, 0, 3)
	if start > 0 {
		out = append(out, span{text: text[:start]})
	}
	out = append(out, span{text: text[start:end], hit: true})
	if end < len(text) {
		out = append(out, span{text: text[end:]})
	}
	return out
}

// locate maps a byte range of the normalized name back onto the name itself.
// A rune that survives normalization keeps its width in bytes, so walking both
// strings side by side recovers the cut points; one that does not keeps the
// mapping honest by refusing it.
func locate(text string, from, to int) (int, int, bool) {
	origin, kept := 0, 0
	start, end := -1, -1
	for _, r := range text {
		width := len(string(r))
		piece := episodes.Normalize(string(r))
		if start < 0 && kept+len(piece) > from {
			start = origin
		}
		kept += len(piece)
		if start >= 0 && end < 0 && kept >= to {
			end = origin + width
		}
		origin += width
	}
	if start < 0 || end < 0 || end <= start {
		return 0, 0, false
	}
	return start, end, true
}
