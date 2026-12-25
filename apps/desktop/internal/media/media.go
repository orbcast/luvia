// Package media loads remote artwork once and caches it: the bytes on disk and
// the decoded bitmap in memory. A page asks for a picture by URL inside a
// binding, which runs again when the loader has a new one.
package media

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	// maxDownload bounds one artwork fetch.
	maxDownload = 12 << 20
	parallelism = 4
	// defaultClientTimeout bounds a single artwork download so a hung image
	// host cannot permanently occupy all worker slots.
	defaultClientTimeout = 30 * time.Second

	// defaultDiskBytes bounds the artwork kept on disk. Posters average well
	// under a hundred kilobytes, so this holds a few thousand of them.
	defaultDiskBytes = 128 << 20
	// defaultMemoryBytes bounds the decoded bitmaps, counted as their pixels.
	// The mip levels made for drawing them smaller and the copies a GPU
	// renderer uploads are not counted, so the real footprint is a multiple of
	// this: a poster decodes to a few megabytes and this holds dozens of them.
	defaultMemoryBytes = 128 << 20
	// defaultMaxSide caps the longest edge of a decoded bitmap so multi-megapixel
	// upstream posters do not blow through the memory budget or stall the UI.
	defaultMaxSide = 960
	// backdropSide caps a picture that fills the window: the design's width at
	// two pixels a point.
	backdropSide = 2880
	// maxBackdrops is how many of those stay decoded: the one showing, the one
	// leaving and the next. Each takes the room of ten covers, and a turn of
	// slides would push the covers out over and over.
	maxBackdrops = 3

	// cacheSuffix names the artwork files. Only these take part in the disk
	// budget: the temporary file a write goes through is renamed away.
	cacheSuffix = ".img"
)

// picture names one decoding of an artwork: a cover and a full-window still of
// the same URL are decoded apart, each no larger than it shows.
type picture struct {
	url  string
	side int
}

// Art holds a decoded artwork and a small, heavily blurred copy used when the
// artwork is too small for the box it fills.
type Art struct {
	Sharp   *ui.Bitmap
	Blurred *ui.Bitmap
}

type entry struct {
	bitmap  *ui.Bitmap
	blurred *ui.Bitmap
	room    Room
	err     error
	loading bool
	// used is when a page last asked for this artwork, for the memory budget.
	used time.Time
	// size is what the decoded bitmap costs, zero until it decodes.
	size int64
}

// Options configures a Loader.
type Options struct {
	// Client fetches artwork. Nil uses an http.Client with defaultClientTimeout.
	Client *http.Client
	// MaxBytes bounds the artwork kept on disk. Zero takes the default and a
	// negative value keeps nothing.
	MaxBytes int64
	// MemoryBytes bounds the decoded bitmaps kept in memory. Zero takes the
	// default and a negative value keeps none.
	MemoryBytes int64
	// MaxSide caps the longest edge of decoded bitmaps in pixels. Zero takes
	// the default (960) and a negative value keeps the original size.
	MaxSide int
}

// Loader downloads artwork, decodes it in the background (scaled down to
// MaxSide), publishes the result on the main thread, and remembers both
// outcomes so a broken or slow URL is never fetched twice.
type Loader struct {
	client      *http.Client
	dir         string
	run         func(func())
	mu          sync.Mutex
	entries     map[picture]*entry
	sem         chan struct{}
	version     *ui.Signal[int]
	maxBytes    int64
	memoryBytes int64
	maxSide     int
	// disk counts the cache files, held counts the decoded bitmaps.
	disk int64
	held int64
}

// New prepares a loader that keeps downloaded bytes in dir.
func New(dir string, opts Options) *Loader {
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: defaultClientTimeout}
	}
	maxBytes := opts.MaxBytes
	if maxBytes == 0 {
		maxBytes = defaultDiskBytes
	}
	memoryBytes := opts.MemoryBytes
	if memoryBytes == 0 {
		memoryBytes = defaultMemoryBytes
	}
	maxSide := opts.MaxSide
	if maxSide == 0 {
		maxSide = defaultMaxSide
	}
	l := &Loader{
		client: client, dir: dir, run: mygo.RunOnMain,
		entries: map[picture]*entry{}, sem: make(chan struct{}, parallelism),
		version:  ui.NewSignal(0),
		maxBytes: maxBytes, memoryBytes: memoryBytes, maxSide: maxSide,
	}
	if dir != "" && maxBytes > 0 {
		l.mu.Lock()
		l.evict("")
		l.mu.Unlock()
	}
	return l
}

// SetRunner chooses where decoded bitmaps are handed back. Tests pass a
// synchronous runner; the app keeps the default, the main thread.
func (l *Loader) SetRunner(run func(func())) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.run = run
}

// Cover returns the artwork at url at a card's size once it is decoded, and
// starts loading it otherwise. It returns nil for an empty URL or one that
// failed to load. A binding calling it runs again as pictures arrive.
func (l *Loader) Cover(url string) *ui.Bitmap {
	return l.CoverArt(url).Sharp
}

// CoverArt returns the sharp and blurred cover bitmaps at url once decoded, and
// starts loading otherwise.
func (l *Loader) CoverArt(url string) Art {
	l.version.Get()
	e := l.look(picture{url, l.maxSide})
	return Art{Sharp: e.bitmap, Blurred: e.blurred}
}

// Backdrop is Cover for a picture filling the window.
func (l *Loader) Backdrop(url string) *ui.Bitmap {
	return l.BackdropArt(url).Sharp
}

// BackdropArt is CoverArt for a picture filling the window.
func (l *Loader) BackdropArt(url string) Art {
	l.version.Get()
	e := l.look(picture{url, backdropSide})
	return Art{Sharp: e.bitmap, Blurred: e.blurred}
}

// Room returns the page color drawn from the artwork at url, the zero Room until
// the artwork is decoded.
func (l *Loader) Room(url string) Room {
	l.version.Get()
	return l.look(picture{url, l.maxSide}).room
}

// look returns what is known of a picture, and starts loading one not asked for
// before.
func (l *Loader) look(key picture) entry {
	if key.url == "" {
		return entry{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if e, ok := l.entries[key]; ok {
		e.used = time.Now()
		return *e
	}
	e := &entry{loading: true, used: time.Now()}
	l.entries[key] = e
	go l.load(key, e)
	return entry{}
}

// Failed reports whether the cover at url could not be loaded.
func (l *Loader) Failed(url string) bool {
	l.version.Get()
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[picture{url, l.maxSide}]
	return ok && e.err != nil
}

func (l *Loader) load(key picture, e *entry) {
	l.sem <- struct{}{}
	data, err := l.bytes(key.url)
	<-l.sem
	if err != nil {
		l.publish(func() { l.finish(e, decoded{}, err) })
		return
	}
	art, err := decode(data, key.side)
	l.publish(func() { l.finish(e, art, err) })
}

// publish hands a finished load to the main thread, where signals change.
func (l *Loader) publish(done func()) {
	l.mu.Lock()
	run := l.run
	l.mu.Unlock()
	if run == nil {
		done()
		return
	}
	run(done)
}

func (l *Loader) bytes(url string) ([]byte, error) {
	path := l.cachePath(url)
	if data := l.read(path); len(data) > 0 {
		return data, nil
	}
	request, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("artwork %s: %w", url, err)
	}
	response, err := l.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("artwork %s: %w", url, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("artwork %s: upstream returned %d", url, response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxDownload+1))
	if err != nil {
		return nil, fmt.Errorf("artwork %s: %w", url, err)
	}
	if len(data) > maxDownload {
		return nil, fmt.Errorf("artwork %s: larger than %d bytes", url, maxDownload)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("artwork %s: empty response", url)
	}
	l.remember(path, data)
	return data, nil
}

// read returns a cache file and dates it now, so eviction sees the order pages
// asked for artwork in, not the order it was downloaded in.
func (l *Loader) read(path string) []byte {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return nil
	}
	now := time.Now()
	os.Chtimes(path, now, now)
	return data
}

// remember writes the cache file through a temporary name, so a killed process
// never leaves a truncated image behind, and drops the ones nobody read for
// longest when the disk budget is spent. A failing cache only costs a refetch.
func (l *Loader) remember(path string, data []byte) {
	if path == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.maxBytes <= 0 || int64(len(data)) > l.maxBytes {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".artwork-tmp-*")
	if err != nil {
		return
	}
	temp := file.Name()
	defer func() {
		if temp != "" {
			_ = os.Remove(temp)
		}
	}()
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return
	}
	if err := file.Close(); err != nil {
		return
	}
	if err := os.Chmod(temp, 0o644); err != nil {
		return
	}
	if err := os.Rename(temp, path); err != nil {
		return
	}
	temp = ""
	l.disk += int64(len(data))
	l.evict(path)
}

// evict counts the cache files and removes the ones nobody read for longest
// until the disk budget holds again. keep is the file just written.
func (l *Loader) evict(keep string) {
	if l.dir == "" || l.maxBytes <= 0 {
		return
	}
	type cached struct {
		path string
		used time.Time
		size int64
	}
	entries, err := os.ReadDir(l.dir)
	if err != nil {
		l.disk = 0
		return
	}
	var total int64
	var files []cached
	for _, item := range entries {
		if item.IsDir() || !strings.HasSuffix(item.Name(), cacheSuffix) {
			continue
		}
		info, err := item.Info()
		if err != nil {
			continue
		}
		total += info.Size()
		files = append(files, cached{
			path: filepath.Join(l.dir, item.Name()),
			used: info.ModTime(),
			size: info.Size(),
		})
	}
	l.disk = total
	if total <= l.maxBytes {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].used.Before(files[j].used) })
	for _, item := range files {
		if l.disk <= l.maxBytes {
			return
		}
		if item.path == keep {
			continue
		}
		if err := os.Remove(item.path); err != nil {
			continue
		}
		l.disk -= item.size
	}
}

func (l *Loader) finish(e *entry, art decoded, err error) {
	bitmap := art.bitmap
	l.mu.Lock()
	e.bitmap, e.blurred, e.room, e.err, e.loading = bitmap, art.blurred, art.room, err, false
	e.used = time.Now()
	if bitmap != nil {
		width, height := bitmap.Size()
		e.size = int64(width) * int64(height) * 4
		l.held += e.size
		l.trim(e)
	}
	l.mu.Unlock()
	l.version.Update(func(n int) int { return n + 1 })
}

// trim drops the decoded bitmaps nobody looked at for longest until the memory
// budget holds and no more than a few fill a window. Failed loads stay: they cost nothing and remember that the URL
// is broken. A page that asks for a dropped artwork again reads it from the
// disk cache and decodes it once more.
func (l *Loader) trim(keep *entry) {
	type bitmap struct {
		key picture
		e   *entry
	}
	var bitmaps []bitmap
	backdrops := 0
	for key, e := range l.entries {
		if e.bitmap != nil && key.side == backdropSide {
			backdrops++
		}
		if e.bitmap != nil && e != keep {
			bitmaps = append(bitmaps, bitmap{key: key, e: e})
		}
	}
	sort.Slice(bitmaps, func(i, j int) bool { return bitmaps[i].e.used.Before(bitmaps[j].e.used) })
	for _, item := range bitmaps {
		over := l.memoryBytes > 0 && l.held > l.memoryBytes
		if item.key.side == backdropSide && backdrops > maxBackdrops {
			backdrops--
		} else if !over {
			continue
		}
		l.held -= item.e.size
		delete(l.entries, item.key)
	}
}

func (l *Loader) cachePath(url string) string {
	if l.dir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(url))
	return filepath.Join(l.dir, hex.EncodeToString(sum[:])+cacheSuffix)
}
