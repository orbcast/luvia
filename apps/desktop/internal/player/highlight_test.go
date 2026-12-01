package player

import "testing"

// TestHighlightCutsANameAtTheMatch covers the mark a search leaves on a row:
// the part that answers the word is cut out, and the rest keeps its own run so
// the row still reads as one name.
func TestHighlightCutsANameAtTheMatch(t *testing.T) {
	cases := []struct {
		name string
		text string
		term string
		want []span
	}{
		{
			name: "a hit in the middle",
			text: "泼水猎词花絮",
			term: "猎词",
			want: []span{{text: "泼水"}, {text: "猎词", hit: true}, {text: "花絮"}},
		},
		{
			name: "a hit at the start",
			text: "泼水猎词",
			term: "泼水",
			want: []span{{text: "泼水", hit: true}, {text: "猎词"}},
		},
		{
			name: "a hit at the end",
			text: "泼水猎词",
			term: "猎词",
			want: []span{{text: "泼水"}, {text: "猎词", hit: true}},
		},
		{
			name: "the whole name",
			text: "猎词",
			term: "猎词",
			want: []span{{text: "猎词", hit: true}},
		},
		{
			// The filter ignores the space, so the mark has to reach across
			// it as well rather than staying on the letters beside it.
			name: "a term with a space",
			text: "接力 英语猎词",
			term: "力英",
			want: []span{{text: "接"}, {text: "力 英", hit: true}, {text: "语猎词"}},
		},
		{
			name: "a term in another case",
			text: "Bonus Cut",
			term: "bonus",
			want: []span{{text: "Bonus", hit: true}, {text: " Cut"}},
		},
		{
			name: "no term",
			text: "泼水猎词",
			term: "",
			want: []span{{text: "泼水猎词"}},
		},
		{
			name: "no hit",
			text: "泼水猎词",
			term: "接力",
			want: []span{{text: "泼水猎词"}},
		},
		{
			name: "an empty name",
			text: "",
			term: "猎词",
			want: []span{{text: ""}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := highlight(tc.text, tc.term)
			if len(got) != len(tc.want) {
				t.Fatalf("highlight(%q, %q) = %v, want %v", tc.text, tc.term, got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("piece %d of %q = %v, want %v", i, tc.text, got[i], tc.want[i])
				}
			}
			// What the pieces say must still be what the name says: a mark
			// that loses or repeats a letter would make the row lie.
			joined := ""
			for _, piece := range got {
				joined += piece.text
			}
			if joined != tc.text {
				t.Fatalf("the pieces read %q, want %q", joined, tc.text)
			}
		})
	}
}

// TestHighlightKeepsANameItCannotCutInOne covers a name whose normalization
// changes its length: the search still finds the row, but the row is shown
// whole rather than marked on letters that are no longer there.
func TestHighlightKeepsANameItCannotCutInOne(t *testing.T) {
	text := "全角ＡＢ 花絮"
	got := highlight(text, "ab")
	if len(got) != 1 || got[0].hit {
		t.Fatalf("a name that cannot be cut was marked anyway: %v", got)
	}
	if got[0].text != text {
		t.Fatalf("the name came back as %q, want %q", got[0].text, text)
	}
}
