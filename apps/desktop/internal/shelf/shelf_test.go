package shelf

import (
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/source"
)

func TestSaveFrameAndForgetManageDiskAndState(t *testing.T) {
	dir := t.TempDir()
	libPath := filepath.Join(dir, "library.json")
	store, err := library.Open(libPath)
	if err != nil {
		t.Fatal(err)
	}
	sh := New(store)
	ref := source.Ref{Source: "fake", ID: "andor"}
	if err := sh.Record(library.Progress{
		Media:    ref,
		Title:    "Andor",
		Position: time.Minute,
		Duration: 10 * time.Minute,
	}); err != nil {
		t.Fatal(err)
	}

	// Saving a frame sets Frame on the progress entry and writes a JPEG.
	frame := image.NewRGBA(image.Rect(0, 0, 16, 9))
	frame.SetRGBA(4, 4, color.RGBA{R: 220, G: 80, B: 40, A: 255})
	path := sh.SaveFrame(ref, frame)
	if path == "" {
		t.Fatal("expected saved frame path")
	}

	// Subsequent Record without Frame preserves the saved frame name.
	if err := sh.Record(library.Progress{
		Media:    ref,
		Title:    "Andor",
		Position: 2 * time.Minute,
		Duration: 10 * time.Minute,
	}); err != nil {
		t.Fatal(err)
	}
	got, ok := sh.ProgressOf(ref)
	if !ok || sh.FramePath(got) != path {
		t.Fatalf("expected FramePath %q, got %q (ok=%v)", path, sh.FramePath(got), ok)
	}

	// Forgetting drops the entry and deletes its frame file after the write job.
	if err := sh.Forget(ref); err != nil {
		t.Fatal(err)
	}
	if len(sh.Continues()) != 0 {
		t.Fatalf("Continues still has %d entries after Forget", len(sh.Continues()))
	}
	sh.Close()

	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected frame file to be removed, stat err = %v", err)
	}
	reopened, err := library.Open(libPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.Snapshot().Continues) != 0 {
		t.Fatalf("reopened library still has continues: %+v", reopened.Snapshot().Continues)
	}
}

func TestSaveFrameSkipsUnknownProgressAndPathTraversal(t *testing.T) {
	dir := t.TempDir()
	store, err := library.Open(filepath.Join(dir, "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	sh := New(store)
	defer sh.Close()

	ref := source.Ref{Source: "fake", ID: "missing"}
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	if got := sh.SaveFrame(ref, img); got != "" {
		t.Fatalf("expected empty path for unknown progress, got %q", got)
	}
	if got := sh.FramePath(library.Progress{Media: ref, Frame: "../escape.jpg"}); got != "" {
		t.Fatalf("expected empty path for traversal filename, got %q", got)
	}
}

func TestSaveFramePersistsOnCloseAndReopen(t *testing.T) {
	dir := t.TempDir()
	libPath := filepath.Join(dir, "library.json")
	store, err := library.Open(libPath)
	if err != nil {
		t.Fatal(err)
	}
	sh := New(store)
	ref := source.Ref{Source: "fake", ID: "dune"}
	_ = sh.Record(library.Progress{Media: ref, Title: "Dune", Position: 5 * time.Minute, Duration: time.Hour})
	img := image.NewRGBA(image.Rect(0, 0, 12, 8))
	path := sh.SaveFrame(ref, img)
	sh.Close()

	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty frame file at %q: info=%v err=%v", path, info, err)
	}
	reopened, err := library.Open(libPath)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := reopened.ProgressOf(ref)
	if !ok || p.Frame != library.FrameFile(ref) {
		t.Fatalf("reopened progress missing frame: %+v (ok=%v)", p, ok)
	}
}
