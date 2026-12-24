// Package shelf is the viewer's library as the pages read it: what they follow
// and where they stopped, in signals. A change shows at once and is written to
// disk in the background, so no press waits for a file.
package shelf

import (
	"log"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/library"
	"luvia/apps/desktop/internal/source"
)

// Shelf holds one library. Its methods run on the main thread.
type Shelf struct {
	// now is the library in memory, and disk the one on file, which only the
	// writer touches after New.
	now  *library.Store
	disk *library.Store
	snap *ui.Signal[library.Snapshot]

	jobs chan func(*library.Store) error
	done chan struct{}
}

// New reads disk, which may be nil when the library could not be opened.
func New(disk *library.Store) *Shelf {
	now, _ := library.Open("")
	var first library.Snapshot
	if disk != nil {
		first = disk.Snapshot()
	}
	for _, p := range first.Continues {
		_ = now.RecordProgress(p)
	}
	for _, f := range first.Follows {
		_ = now.Follow(f)
	}
	sh := &Shelf{
		now: now, disk: disk, snap: ui.NewSignalFunc(now.Snapshot(), nil),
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

// Record saves where playback of an episode stopped.
func (sh *Shelf) Record(p library.Progress) error {
	if p.UpdatedAt.IsZero() {
		p.UpdatedAt = now()
	}
	return sh.change(func(st *library.Store) error { return st.RecordProgress(p) })
}

// now dates a change once, so the library in memory and the one on disk agree.
func now() time.Time { return time.Now().UTC() }
