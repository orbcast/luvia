package home

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"luvia/apps/desktop/internal/source"
)

const bannerCacheVersion = 1

type bannerCacheFile struct {
	Version int           `json:"version"`
	Cards   []source.Card `json:"cards,omitempty"`
}

// BannerCachePath returns the per-source cache file path under dir, or empty
// when either input is blank.
func BannerCachePath(dir, sourceID string) string {
	if dir == "" || sourceID == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(sourceID))
	return filepath.Join(dir, hex.EncodeToString(sum[:])+".json")
}

// LoadBannerCache returns cached hero cards from path, or nil when absent,
// unreadable, or written with another format version.
func LoadBannerCache(path string) []source.Card {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var disk bannerCacheFile
	if err := json.Unmarshal(data, &disk); err != nil || disk.Version != bannerCacheVersion || len(disk.Cards) == 0 {
		return nil
	}
	return disk.Cards[:min(len(disk.Cards), slideLimit)]
}

// SaveBannerCache atomically writes hero cards to path. An empty slice removes
// the cache file so a source with no featured titles does not leave stale data.
func SaveBannerCache(path string, cards []source.Card) error {
	if path == "" {
		return nil
	}
	if len(cards) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove banner cache: %w", err)
		}
		return nil
	}
	saved := make([]source.Card, min(len(cards), slideLimit))
	copy(saved, cards)
	data, err := json.MarshalIndent(bannerCacheFile{Version: bannerCacheVersion, Cards: saved}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode banner cache: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create banner cache dir: %w", err)
	}
	file, err := os.CreateTemp(dir, ".banner-*")
	if err != nil {
		return fmt.Errorf("temp banner cache: %w", err)
	}
	tmp := file.Name()
	defer func() {
		if tmp != "" {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := file.Write(append(data, '\n')); err != nil {
		_ = file.Close()
		return fmt.Errorf("write banner cache: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close banner cache: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("rename banner cache: %w", err)
	}
	tmp = ""
	return nil
}

func sameCards(a, b []source.Card) bool {
	return slices.EqualFunc(a, b, func(x, y source.Card) bool {
		return x.Ref == y.Ref &&
			x.Title == y.Title &&
			x.Kind == y.Kind &&
			x.Year == y.Year &&
			x.Area == y.Area &&
			x.Remarks == y.Remarks &&
			x.Overview == y.Overview &&
			x.PosterURL == y.PosterURL &&
			x.BackdropURL == y.BackdropURL &&
			slices.Equal(x.Tags, y.Tags)
	})
}
