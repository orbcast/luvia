package watchlog_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/watchlog"
)

var ref = source.Ref{Source: "demo", ID: "show-1"}

func TestRecordKeepsWhatAPlaybackSaid(t *testing.T) {
	log := watchlog.Open("")
	at := time.Date(2026, 11, 28, 20, 0, 0, 0, time.UTC)
	if err := log.Record(ref, "8:1:0", 18*time.Minute, false, at); err != nil {
		t.Fatal(err)
	}
	seen := log.Seen(ref)
	entry, ok := seen["8:1:0"]
	if !ok {
		t.Fatalf("the entry is missing from %v", seen)
	}
	if entry.Duration != 18*time.Minute {
		t.Fatalf("duration is %v, not 18m", entry.Duration)
	}
	if entry.Finished {
		t.Fatal("an entry that did not finish must not read as watched")
	}
	if !entry.UpdatedAt.Equal(at) {
		t.Fatalf("updated at %v, not %v", entry.UpdatedAt, at)
	}
}

func TestRecordKeepsTheFirstDurationWhenNothingIsReported(t *testing.T) {
	log := watchlog.Open("")
	if err := log.Record(ref, "1:0:0", 40*time.Minute, false, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := log.Record(ref, "1:0:0", 0, false, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := log.Seen(ref)["1:0:0"].Duration; got != 40*time.Minute {
		t.Fatalf("the measured duration became %v", got)
	}
}

func TestFinishedSticksAndTheKeyIsWhatIdentifiesTheVideo(t *testing.T) {
	log := watchlog.Open("")
	if err := log.Record(ref, "8:1:0", 0, true, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if !log.Seen(ref)["8:1:0"].Finished {
		t.Fatal("the finished video reads as unwatched")
	}
	// Another line lists the same video under another index; the key is the
	// same, so it is still watched.
	other := source.Ref{Source: "demo", ID: "show-1"}
	if !log.Seen(other)["8:1:0"].Finished {
		t.Fatal("the entry is not reachable through the same media")
	}
	if _, ok := log.Seen(other)["0:0:0"]; ok {
		t.Fatal("a video that was never watched must not be in the log")
	}
}

func TestEntriesSurviveAReload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "watch.json")
	log := watchlog.Open(path)
	if err := log.Record(ref, "3:0:0", 22*time.Minute, true, time.Time{}); err != nil {
		t.Fatal(err)
	}
	again := watchlog.Open(path)
	entry, ok := again.Seen(ref)["3:0:0"]
	if !ok {
		t.Fatal("the entry did not survive the reload")
	}
	if entry.Duration != 22*time.Minute || !entry.Finished {
		t.Fatalf("reloaded entry is %+v", entry)
	}
	if again.Path() != path {
		t.Fatalf("path is %q, not %q", again.Path(), path)
	}
}

func TestMissingBrokenAndForeignFilesReadAsEmpty(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "nope.json")
	if entries := watchlog.Open(missing).Seen(ref); entries != nil {
		t.Fatalf("a missing file read %v", entries)
	}

	broken := filepath.Join(dir, "broken.json")
	if err := os.WriteFile(broken, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if entries := watchlog.Open(broken).Seen(ref); entries != nil {
		t.Fatalf("a broken file read %v", entries)
	}

	foreign := filepath.Join(dir, "foreign.json")
	data, _ := json.Marshal(map[string]any{"version": 99, "media": []any{}})
	if err := os.WriteFile(foreign, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if entries := watchlog.Open(foreign).Seen(ref); entries != nil {
		t.Fatalf("a newer format read %v", entries)
	}
}

func TestForgetAndPruneDropWhatIsGone(t *testing.T) {
	log := watchlog.Open("")
	other := source.Ref{Source: "demo", ID: "show-2"}
	if err := log.Record(ref, "1:0:0", time.Minute, false, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := log.Record(other, "1:0:0", time.Minute, false, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := log.Forget(other); err != nil {
		t.Fatal(err)
	}
	if entries := log.Seen(other); entries != nil {
		t.Fatalf("forget left %v", entries)
	}
	if err := log.Prune(map[string]bool{"demo:other": true}); err != nil {
		t.Fatal(err)
	}
	if entries := log.Seen(ref); entries != nil {
		t.Fatalf("prune left %v", entries)
	}
	// A caller with no opinion prunes nothing.
	if err := log.Record(ref, "2:0:0", time.Minute, false, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := log.Prune(nil); err != nil {
		t.Fatal(err)
	}
	if entries := log.Seen(ref); len(entries) != 1 {
		t.Fatalf("an empty keep set emptied the log: %v", entries)
	}
}

func TestSaveLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "watch.json")
	log := watchlog.Open(path)
	if err := log.Record(ref, "1:0:0", time.Minute, false, time.Time{}); err != nil {
		t.Fatal(err)
	}
	names, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name.Name() != "watch.json" {
			t.Fatalf("the save left %q behind", name.Name())
		}
	}
}

func TestRecordIgnoresWhatItCannotStore(t *testing.T) {
	var nilLog *watchlog.Log
	if err := nilLog.Record(ref, "1:0:0", time.Minute, false, time.Time{}); err != nil {
		t.Fatalf("a nil log reported %v", err)
	}
	log := watchlog.Open("")
	if err := log.Record(source.Ref{}, "1:0:0", time.Minute, false, time.Time{}); err != nil {
		t.Fatalf("an empty media reported %v", err)
	}
	if err := log.Record(ref, "", time.Minute, false, time.Time{}); err != nil {
		t.Fatalf("an empty key reported %v", err)
	}
	if entries := log.Seen(ref); entries != nil {
		t.Fatalf("nothing was stored, but the log holds %v", entries)
	}
	if err := log.Record(ref, "1:0:0", -time.Minute, false, time.Time{}); err != nil {
		t.Fatalf("a negative duration reported %v", err)
	}
}
