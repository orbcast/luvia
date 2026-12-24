package tests

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"luvia/apps/desktop/internal/icons"
)

func TestIconsParseOnce(t *testing.T) {
	if got := icons.Parse("does-not-exist"); got != nil {
		t.Fatalf("Parse(unknown) = %v, want nil", got)
	}
	first := icons.Parse("player-play-filled")
	if first == nil {
		t.Fatal("the play icon is not embedded")
	}
	if icons.Parse("player-play-filled") != first {
		t.Fatal("an icon was parsed twice")
	}
}

// TestEveryIconNamedIsEmbedded covers a name the interface asks for that was
// never drawn: it would leave an empty button rather than fail.
func TestEveryIconNamedIsEmbedded(t *testing.T) {
	named := regexp.MustCompile(`Icon\("([a-z0-9-]+)"`)
	seen := 0
	err := filepath.WalkDir("../internal", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range named.FindAllStringSubmatch(string(body), -1) {
			seen++
			if icons.Parse(m[1]) == nil {
				t.Errorf("%s asks for %q, which is not embedded", path, m[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen == 0 {
		t.Fatal("no icon was found by name; the pattern no longer fits the code")
	}
}
