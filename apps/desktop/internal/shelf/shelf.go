// Package shelf is the viewer's library as the pages read it: what they follow
// and where they stopped, in signals. A change shows at once and is written to
// disk in the background, so no press waits for a file.
package shelf

import (
	"errors"
	"image"
	"image/jpeg"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/source"
)

const frameJPEGQuality = 82

// Shelf holds one library. Its methods run on the main thread.
type Shelf struct {
	// now is the library in memory, and disk the one on file, which only the
	// writer touches after New.
	now      *library.Store
	disk     *library.Store
	frameDir string
	snap     *ui.Signal[library.Snapshot]

	jobs chan func(*library.Store) error
	done chan struct{}
}

// New reads disk, which may be nil when the library could not be opened.
func New(disk *library.Store) *Shelf {
	now, _ := library.Open("")
	var first library.Snapshot
	frameDir := ""
	if disk != nil {
		first = disk.Snapshot()
		if dir := disk.Dir(); dir != "" {
			frameDir = filepath.Join(dir, "frames")
		}
	}
	for _, p := range first.Continues {
		_ = now.RecordProgress(p)
	}
	for _, f := range first.Follows {
		_ = now.Follow(f)
	}
	sh := &Shelf{
		now: now, disk: disk, frameDir: frameDir, snap: ui.NewSignalFunc(now.Snapshot(), nil),
		jobs: make(chan func(*library.Store) error, 64), done: make(chan struct{}),
	}
	go sh.write()
	return sh
}

func (sh *Shelf) write() {
	defer close(sh.done)
	for job := range sh.jobs {
		if sh.disk == nil {
			continue
		}
		if err := job(sh.disk); err != nil {
			log.Printf("library: %v", err)
		}
	}
}

// Close waits until every change is on disk. Nothing changes after it.
func (sh *Shelf) Close() {
	close(sh.jobs)
	<-sh.done
}

func (sh *Shelf) change(job func(*library.Store) error) error {
	if err := job(sh.now); err != nil {
		return err
	}
	sh.snap.Set(sh.now.Snapshot())
	sh.jobs <- job
	return nil
}

// Continues are the titles left halfway, the latest first.
func (sh *Shelf) Continues() []library.Progress { return sh.snap.Get().Continues }

// Follows are the followed titles, the latest first.
func (sh *Shelf) Follows() []library.Follow { return sh.snap.Get().Follows }

// Following reports whether the viewer follows ref.
func (sh *Shelf) Following(ref source.Ref) bool {
	return slices.ContainsFunc(sh.snap.Get().Follows, func(f library.Follow) bool { return f.Media == ref })
}

// Toggle follows a title, or stops following it, and returns which it did.
func (sh *Shelf) Toggle(ref source.Ref, title, posterURL string) (on bool) {
	if ui.Untrack(func() bool { return sh.Following(ref) }) {
		_ = sh.change(func(st *library.Store) error { return st.Unfollow(ref) })
		return false
	}
	f := library.Follow{Media: ref, Title: title, PosterURL: posterURL, UpdatedAt: now()}
	return sh.change(func(st *library.Store) error { return st.Follow(f) }) == nil
}

// ProgressOf is where the viewer stopped in ref.
func (sh *Shelf) ProgressOf(ref source.Ref) (library.Progress, bool) { return sh.now.ProgressOf(ref) }

// FramePath returns the absolute path to p's saved exit-frame image, or empty
// when none is stored or the library lives in memory only.
func (sh *Shelf) FramePath(p library.Progress) string {
	if sh == nil || sh.frameDir == "" || p.Frame == "" || filepath.Base(p.Frame) != p.Frame {
		return ""
	}
	return filepath.Join(sh.frameDir, p.Frame)
}

// SaveFrame records img as the exit frame of ref's progress entry and writes it
// as JPEG in the background. It returns the destination path, or empty when ref
// has no progress entry or the library lives in memory only.
func (sh *Shelf) SaveFrame(ref source.Ref, img image.Image) string {
	if sh == nil || sh.frameDir == "" || ref.IsZero() || img == nil {
		return ""
	}
	p, ok := sh.now.ProgressOf(ref)
	if !ok {
		return ""
	}
	name := library.FrameFile(ref)
	path := filepath.Join(sh.frameDir, name)
	if p.Frame != name {
		p.Frame = name
		if err := sh.change(func(st *library.Store) error { return st.RecordProgress(p) }); err != nil {
			log.Printf("library_frame_record_failed: %v", err)
			return ""
		}
	}
	sh.jobs <- func(*library.Store) error {
		return writeFrameJPEG(path, img)
	}
	return path
}

// Forget removes ref from Continue Watching and deletes its saved exit frame.
func (sh *Shelf) Forget(ref source.Ref) error {
	if sh == nil || ref.IsZero() {
		return nil
	}
	old, _ := sh.now.ProgressOf(ref)
	var removePath string
	if sh.frameDir != "" {
		name := old.Frame
		if name == "" || filepath.Base(name) != name {
			name = library.FrameFile(ref)
		}
		if name != "" {
			removePath = filepath.Join(sh.frameDir, name)
		}
	}
	err := sh.change(func(st *library.Store) error { return st.Forget(ref) })
	if err != nil {
		return err
	}
	if removePath != "" {
		sh.jobs <- func(*library.Store) error {
			if rmErr := os.Remove(removePath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				return rmErr
			}
			return nil
		}
	}
	return nil
}

// Record saves where playback of an episode stopped.
func (sh *Shelf) Record(p library.Progress) error {
	if p.UpdatedAt.IsZero() {
		p.UpdatedAt = now()
	}
	if p.Frame == "" {
		if old, ok := sh.now.ProgressOf(p.Media); ok && old.Frame != "" {
			p.Frame = old.Frame
		}
	}
	return sh.change(func(st *library.Store) error { return st.RecordProgress(p) })
}

func writeFrameJPEG(path string, img image.Image) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".frame-*")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer func() {
		if tmp != "" {
			_ = os.Remove(tmp)
		}
	}()
	if err := jpeg.Encode(file, img, &jpeg.Options{Quality: frameJPEGQuality}); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	tmp = ""
	return nil
}

// now dates a change once, so the library in memory and the one on disk agree.
func now() time.Time { return time.Now().UTC() }
