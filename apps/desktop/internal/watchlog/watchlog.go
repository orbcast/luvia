// Package watchlog remembers which videos of a title a viewer has finished.
//
// A source lists the same videos under a different line, in a different order,
// with names written slightly differently, so an index means nothing across a
// line switch. Entries are therefore keyed by what a video is — its issue, part
// and kind, as the episodes package reads them — and grouped by the media they
// belong to.
//
// The log is the viewer's own state, so a missing, half-written or unreadable
// file reads as "nothing watched yet" instead of an error: a preference is
// never worth keeping someone from playing.
package watchlog

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"luvia/apps/desktop/internal/source"
)

// Entry is what the log knows about one video.
type Entry struct {
	// Duration is how long the video runs, once a playback has said so.
	Duration time.Duration
	// Finished is true once the viewer watched the video to its end.
	Finished bool
	// UpdatedAt is when the entry last changed.
	UpdatedAt time.Time
}

// media is one title's entries, kept with the reference that names it so the
// file is written back without taking a key apart again.
type media struct {
	ref     source.Ref
	entries map[string]Entry
}

// Log is a concurrency-safe view of the watch file. Every change is written
// through, so a crash loses at most the change in flight.
type Log struct {
	mu sync.Mutex
	// saving orders the writes. It is not mu, so a read never waits for a disk.
	saving sync.Mutex
	path   string
	media  map[string]*media
}

const formatVersion = 1

type fileFormat struct {
	Version int           `json:"version"`
	Media   []storedMedia `json:"media,omitempty"`
}

type storedMedia struct {
	Media   source.Ref             `json:"media"`
	Entries map[string]storedEntry `json:"entries,omitempty"`
}

type storedEntry struct {
	DurationMs int64     `json:"durationMs,omitempty"`
	Finished   bool      `json:"finished,omitempty"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// Open reads the log at path. An empty path keeps the log in memory only, which
// is what a test or a first run without a data directory gets.
func Open(path string) *Log {
	log := &Log{path: path, media: map[string]*media{}}
	if path == "" {
		return log
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return log
	}
	var disk fileFormat
	if err := json.Unmarshal(data, &disk); err != nil {
		return log
	}
	if disk.Version != formatVersion {
		return log
	}
	for _, stored := range disk.Media {
		key := stored.Media.String()
		if key == "" || len(stored.Entries) == 0 {
			continue
		}
		entries := make(map[string]Entry, len(stored.Entries))
		for item, entry := range stored.Entries {
			entries[item] = Entry{
				Duration:  time.Duration(entry.DurationMs) * time.Millisecond,
				Finished:  entry.Finished,
				UpdatedAt: entry.UpdatedAt,
			}
		}
		log.media[key] = &media{ref: stored.Media, entries: entries}
	}
	return log
}

// Path is where the log is written, empty when it lives in memory only.
func (l *Log) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

// Seen copies the entries of one media, so a caller reads a snapshot rather
// than a map another task is writing.
func (l *Log) Seen(media source.Ref) map[string]Entry {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	stored := l.media[media.String()]
	if stored == nil || len(stored.entries) == 0 {
		return nil
	}
	out := make(map[string]Entry, len(stored.entries))
	for key, entry := range stored.entries {
		out[key] = entry
	}
	return out
}

// Record notes what a playback said about one video: how long it runs, and
// whether it reached the end. It writes only when something changed, so the
// per-frame calls of a playing picture do not turn into per-frame writes.
func (l *Log) Record(ref source.Ref, key string, duration time.Duration, finished bool, at time.Time) error {
	if !l.Note(ref, key, duration, finished, at) {
		return nil
	}
	return l.Save()
}

// Note is Record without the write: it reports whether anything changed, which
// Save then puts on disk.
func (l *Log) Note(ref source.Ref, key string, duration time.Duration, finished bool, at time.Time) bool {
	if l == nil || key == "" || ref.IsZero() {
		return false
	}
	if duration < 0 {
		duration = 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	bucket := l.media[ref.String()]
	if bucket == nil {
		bucket = &media{ref: ref, entries: map[string]Entry{}}
		l.media[ref.String()] = bucket
	}
	entry := bucket.entries[key]
	changed := false
	// A duration is kept once a playback states one; a source that later
	// reports nothing must not erase what the player measured.
	if duration > 0 && duration != entry.Duration {
		entry.Duration = duration
		changed = true
	}
	if finished && !entry.Finished {
		entry.Finished = true
		changed = true
	}
	if !changed {
		return false
	}
	if at.IsZero() {
		at = time.Now()
	}
	entry.UpdatedAt = at.UTC()
	bucket.entries[key] = entry
	return true
}

// Forget drops one media's entries, for a title that left the library.
func (l *Log) Forget(ref source.Ref) error {
	if l == nil || ref.IsZero() {
		return nil
	}
	l.mu.Lock()
	_, ok := l.media[ref.String()]
	delete(l.media, ref.String())
	l.mu.Unlock()
	if !ok {
		return nil
	}
	return l.Save()
}

// Prune drops the media a caller no longer keeps, so the file does not grow
// with titles that were removed long ago. An empty keep set prunes nothing: a
// caller with no opinion must not empty the log.
func (l *Log) Prune(keep map[string]bool) error {
	if l == nil || len(keep) == 0 {
		return nil
	}
	l.mu.Lock()
	changed := false
	for key := range l.media {
		if !keep[key] {
			delete(l.media, key)
			changed = true
		}
	}
	l.mu.Unlock()
	if !changed {
		return nil
	}
	return l.Save()
}

// Save writes the whole file, replacing it so a reader never sees half of one.
// A log without a path keeps its entries in memory and reports no error.
func (l *Log) Save() error {
	if l == nil || l.path == "" {
		return nil
	}
	l.saving.Lock()
	defer l.saving.Unlock()
	disk := l.document()
	data, err := json.MarshalIndent(disk, "", "  ")
	if err != nil {
		return fmt.Errorf("save watch log: %w", err)
	}
	dir := filepath.Dir(l.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("save watch log: %w", err)
	}
	file, err := os.CreateTemp(dir, ".watch-*")
	if err != nil {
		return fmt.Errorf("save watch log: %w", err)
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		file.Close()
		return fmt.Errorf("save watch log: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("save watch log: %w", err)
	}
	if err := os.Rename(file.Name(), l.path); err != nil {
		return fmt.Errorf("save watch log: %w", err)
	}
	return nil
}

// document copies the log as the file holds it.
func (l *Log) document() fileFormat {
	l.mu.Lock()
	defer l.mu.Unlock()
	disk := fileFormat{Version: formatVersion}
	for _, stored := range l.media {
		if len(stored.entries) == 0 {
			continue
		}
		entries := make(map[string]storedEntry, len(stored.entries))
		for item, entry := range stored.entries {
			entries[item] = storedEntry{
				DurationMs: int64(entry.Duration / time.Millisecond),
				Finished:   entry.Finished,
				UpdatedAt:  entry.UpdatedAt,
			}
		}
		disk.Media = append(disk.Media, storedMedia{Media: stored.ref, Entries: entries})
	}
	return disk
}
