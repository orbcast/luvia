// Package media loads remote artwork once and caches it: the bytes on disk and
// the decoded bitmap in memory. A page asks for a picture by URL inside a
// binding, which runs again when the loader has a new one.
package media

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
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
	// defaultMemoryBytes bounds the decoded cover bitmaps kept in memory,
	// counted as their pixels. Backdrops are capped separately by maxBackdrops.
	defaultMemoryBytes = 32 << 20
	// defaultMaxSide caps the longest edge of a decoded poster bitmap. At 640px
	// covers stay crisp on 2x displays while using less than half the memory of
	// 960px decodes.
	defaultMaxSide = 640
	// backdropSide caps a picture that fills the window at native 4K width.
	// Smaller images are never enlarged, so 1080p/720p sources cost no extra
	// memory, while 4K sources avoid both downscale CPU cost and premature
	// blur on 4K/ultrawide displays.
	backdropSide = 3840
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
	url   string
	side  int
	local bool
}

// Art holds a decoded artwork and a small, heavily blurred copy used when the
// artwork is too small for the box it fills.
type Art struct {
	Sharp   *ui.Bitmap
	Blurred *ui.Bitmap
}

type entry struct {
	bitmap     *ui.Bitmap
	blurred    *ui.Bitmap
	room       Room
	err        error
	loading    bool
	restorable bool
	released   bool
	// gen drops an in-flight disk load superseded by PutLocal or DropLocal.
	gen uint64
	// changed notifies only bindings waiting on this specific artwork, so an
	// unrelated load or eviction never invalidates or reloads other cards.
	changed *ui.Signal[int]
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
	failedVer   *ui.Signal[int]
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
		failedVer: ui.NewSignal(0),
		maxBytes:  maxBytes, memoryBytes: memoryBytes, maxSide: maxSide,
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
	e := l.look(picture{url: url, side: l.maxSide})
	return Art{Sharp: e.bitmap, Blurred: e.blurred}
}

// Backdrop is Cover for a picture filling the window.
func (l *Loader) Backdrop(url string) *ui.Bitmap {
	return l.BackdropArt(url).Sharp
}

// BackdropArt is CoverArt for a picture filling the window.
func (l *Loader) BackdropArt(url string) Art {
	e := l.look(picture{url: url, side: backdropSide})
	return Art{Sharp: e.bitmap, Blurred: e.blurred}
}

// ReleaseCover drops the CPU pixels of a decoded cover bitmap once it has been
// shown, restoring them from the local disk cache if a renderer ever needs them
// again. Call on the main thread after first paint.
func (l *Loader) ReleaseCover(url string, b *ui.Bitmap) {
	l.release(picture{url: url, side: l.maxSide}, b)
}

// ReleaseBackdrop drops the CPU pixels of a decoded backdrop bitmap once it has
// been shown, restoring them from the local disk cache if needed. Call on the
// main thread after first paint.
func (l *Loader) ReleaseBackdrop(url string, b *ui.Bitmap) {
	l.release(picture{url: url, side: backdropSide}, b)
}

// LocalArt returns the sharp and blurred bitmaps decoded from a local file
// path, starting a background read when it has not been loaded yet.
func (l *Loader) LocalArt(path string) Art {
	e := l.look(picture{url: path, side: l.maxSide, local: true})
	return Art{Sharp: e.bitmap, Blurred: e.blurred}
}

// LocalFailed reports whether the local image at path could not be loaded.
func (l *Loader) LocalFailed(path string) bool {
	return l.failed(picture{url: path, side: l.maxSide, local: true})
}

// PutLocal replaces the cached bitmap for a local file path immediately, so a
// freshly captured video exit frame shows before or without a disk re-read.
// Call on the main thread.
func (l *Loader) PutLocal(path string, img image.Image) {
	if path == "" || img == nil {
		return
	}
	scaled := shrinkImage(img, l.maxSide)
	art := decoded{bitmap: ui.NewBitmap(scaled), blurred: blurImage(scaled), room: RoomOf(scaled)}
	key := picture{url: path, side: l.maxSide, local: true}
	l.mu.Lock()
	e, ok := l.entries[key]
	if !ok {
		e = &entry{changed: ui.NewSignal(0)}
		l.entries[key] = e
	}
	e.gen++
	if e.bitmap != nil {
		l.held -= e.size
		e.size = 0
	}
	e.bitmap, e.blurred, e.room, e.err, e.loading, e.restorable, e.released = art.bitmap, art.blurred, art.room, nil, false, false, false
	e.used = time.Now()
	if art.bitmap != nil {
		width, height := art.bitmap.Size()
		e.size = int64(width) * int64(height) * 4
		l.held += e.size
		l.trim(e)
	}
	ch := e.changed
	l.mu.Unlock()
	if ch != nil {
		ch.Update(func(n int) int { return n + 1 })
	}
}

// DropLocal removes a local file entry from the in-memory cache.
func (l *Loader) DropLocal(path string) {
	if path == "" {
		return
	}
	key := picture{url: path, side: l.maxSide, local: true}
	var ch *ui.Signal[int]
	l.mu.Lock()
	e, ok := l.entries[key]
	if ok {
		e.gen++
		l.held -= e.size
		ch = e.changed
		delete(l.entries, key)
	}
	l.mu.Unlock()
	if ch != nil {
		ch.Update(func(n int) int { return n + 1 })
	}
	if ok {
		l.failedVer.Update(func(n int) int { return n + 1 })
	}
}

// ReleaseLocal drops the CPU pixels of a local bitmap once it has been shown,
// restoring them directly from path if needed again.
func (l *Loader) ReleaseLocal(path string, b *ui.Bitmap) {
	l.release(picture{url: path, side: l.maxSide, local: true}, b)
}

func (l *Loader) release(key picture, b *ui.Bitmap) {
	if key.url == "" || b == nil {
		return
	}
	path := key.url
	if !key.local {
		if l.dir == "" || l.maxBytes <= 0 {
			return
		}
		path = l.cachePath(key.url)
		if path == "" {
			return
		}
	}
	l.mu.Lock()
	e := l.entries[key]
	if e == nil || e.bitmap != b || e.released || !e.restorable {
		l.mu.Unlock()
		return
	}
	e.released = true
	l.mu.Unlock()
	b.ReleasePixelsWith(func() (image.Image, error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return decodeToImage(data, key.side)
	})
}

// Room returns the page color drawn from the artwork at url, the zero Room until
// the artwork is decoded.
func (l *Loader) Room(url string) Room {
	return l.look(picture{url: url, side: l.maxSide}).room
}

// look returns what is known of a picture, subscribing only to that picture's
// own change signal, and starts loading one not asked for before.
func (l *Loader) look(key picture) entry {
	if key.url == "" {
		return entry{}
	}
	l.mu.Lock()
	if e, ok := l.entries[key]; ok {
		e.used = time.Now()
		ch := e.changed
		got := *e
		l.mu.Unlock()
		if ch != nil {
			ch.Get()
		}
		return got
	}
	ch := ui.NewSignal(0)
	e := &entry{loading: true, used: time.Now(), changed: ch}
	gen := e.gen
	l.entries[key] = e
	l.mu.Unlock()
	ch.Get()
	go l.load(key, e, gen)
	return entry{}
}

// Failed reports whether the cover at url could not be loaded.
func (l *Loader) Failed(url string) bool {
	return l.failed(picture{url: url, side: l.maxSide})
}

func (l *Loader) failed(key picture) bool {
	if key.url == "" {
		return false
	}
	l.mu.Lock()
	if e, ok := l.entries[key]; ok {
		ch, failed := e.changed, e.err != nil
		l.mu.Unlock()
		if ch != nil {
			ch.Get()
		}
		return failed
	}
	l.mu.Unlock()
	l.failedVer.Get()
	return false
}

func (l *Loader) load(key picture, e *entry, gen uint64) {
	var (
		data []byte
		err  error
	)
	if key.local {
		data, err = os.ReadFile(key.url)
		if err == nil && len(data) == 0 {
			err = fmt.Errorf("artwork %s: empty file", key.url)
		}
	} else {
		l.sem <- struct{}{}
		data, err = l.bytes(key.url)
		<-l.sem
	}
	if err != nil {
		l.publish(func() { l.finish(e, gen, decoded{}, err) })
		return
	}
	art, err := decode(data, key.side)
	l.publish(func() { l.finish(e, gen, art, err) })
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

func (l *Loader) finish(e *entry, gen uint64, art decoded, err error) {
	bitmap := art.bitmap
	l.mu.Lock()
	if e.gen != gen {
		l.mu.Unlock()
		return
	}
	e.bitmap, e.blurred, e.room, e.err, e.loading, e.restorable = bitmap, art.blurred, art.room, err, false, art.restorable
	e.used = time.Now()
	if bitmap != nil {
		width, height := bitmap.Size()
		e.size = int64(width) * int64(height) * 4
		l.held += e.size
		l.trim(e)
	}
	ch := e.changed
	l.mu.Unlock()
	if ch != nil {
		ch.Update(func(n int) int { return n + 1 })
	}
	if err != nil {
		l.failedVer.Update(func(n int) int { return n + 1 })
	}
}

// trim drops the decoded bitmaps nobody looked at for longest until the cover
// memory budget and backdrop count hold separately. Failed loads stay: they cost
// nothing and remember that the URL is broken. A page that asks for a dropped
// artwork again reads it from the disk cache and decodes it once more.
func (l *Loader) trim(keep *entry) {
	type bitmap struct {
		key picture
		e   *entry
	}
	var bitmaps []bitmap
	var coverHeld int64
	backdrops := 0
	for key, e := range l.entries {
		if e.bitmap == nil {
			continue
		}
		if key.side == backdropSide {
			backdrops++
		} else {
			coverHeld += e.size
		}
		if e != keep {
			bitmaps = append(bitmaps, bitmap{key: key, e: e})
		}
	}
	sort.Slice(bitmaps, func(i, j int) bool { return bitmaps[i].e.used.Before(bitmaps[j].e.used) })
	for _, item := range bitmaps {
		if item.key.side == backdropSide {
			if backdrops <= maxBackdrops {
				continue
			}
			backdrops--
		} else {
			if l.memoryBytes <= 0 || coverHeld <= l.memoryBytes {
				continue
			}
			coverHeld -= item.e.size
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
