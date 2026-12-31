package home

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"luvia/apps/desktop/internal/source"
)

func TestBannerCacheRoundTripAndIsolation(t *testing.T) {
	dir := t.TempDir()
	pathA := BannerCachePath(dir, "source-a")
	pathB := BannerCachePath(dir, "source-b")
	if pathA == "" || pathB == "" || pathA == pathB {
		t.Fatalf("unexpected cache paths: %q, %q", pathA, pathB)
	}
	if BannerCachePath("", "a") != "" || BannerCachePath(dir, "") != "" {
		t.Fatal("blank dir or source ID should yield empty path")
	}

	var cards []source.Card
	for i := range slideLimit + 2 {
		cards = append(cards, source.Card{
			Ref:         source.Ref{Source: "source-a", ID: fmt.Sprint(i)},
			Title:       fmt.Sprintf("Title %d", i),
			Kind:        source.Movie,
			Year:        2026,
			Tags:        []string{"Sci-Fi"},
			Overview:    "overview",
			PosterURL:   "https://cdn.example/p.jpg",
			BackdropURL: "https://cdn.example/b.jpg",
		})
	}
	if err := SaveBannerCache(pathA, cards); err != nil {
		t.Fatalf("save: %v", err)
	}
	got := LoadBannerCache(pathA)
	if len(got) != slideLimit || !sameCards(got, cards[:slideLimit]) {
		t.Fatalf("loaded %+v, want first %d cards", got, slideLimit)
	}
	if LoadBannerCache(pathB) != nil {
		t.Fatal("source-b should not see source-a cache")
	}

	// Saving empty removes the cache file.
	if err := SaveBannerCache(pathA, nil); err != nil {
		t.Fatalf("save empty: %v", err)
	}
	if LoadBannerCache(pathA) != nil {
		t.Fatal("cache should be empty after clearing")
	}
	if _, err := os.Stat(pathA); !os.IsNotExist(err) {
		t.Fatalf("cache file still exists: %v", err)
	}
}

func TestBannerCacheIgnoresCorruptOrWrongVersion(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if LoadBannerCache(bad) != nil {
		t.Fatal("corrupt cache should be ignored")
	}
	old := filepath.Join(dir, "old.json")
	if err := os.WriteFile(old, []byte(`{"version":99,"cards":[{"id":"1"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if LoadBannerCache(old) != nil {
		t.Fatal("mismatched version cache should be ignored")
	}
	if LoadBannerCache("") != nil || SaveBannerCache("", nil) != nil {
		t.Fatal("empty path should be a no-op")
	}
}

func TestSameCards(t *testing.T) {
	a := []source.Card{{Ref: source.Ref{Source: "s", ID: "1"}, Title: "Dune", Tags: []string{"Sci-Fi"}}}
	b := []source.Card{{Ref: source.Ref{Source: "s", ID: "1"}, Title: "Dune", Tags: []string{"Sci-Fi"}}}
	c := []source.Card{{Ref: source.Ref{Source: "s", ID: "1"}, Title: "Dune 2", Tags: []string{"Sci-Fi"}}}
	if !sameCards(a, b) {
		t.Fatal("identical cards reported different")
	}
	if sameCards(a, c) {
		t.Fatal("different titles reported equal")
	}
	if sameCards(a, nil) {
		t.Fatal("different lengths reported equal")
	}
}
