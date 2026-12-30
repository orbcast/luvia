package media

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// artwork returns a tiny valid PNG so the decoder has something real to read.
func artwork(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for x := 0; x < 4; x++ {
		img.Set(x, x, color.RGBA{R: 200, G: 160, B: 90, A: 255})
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// counting serves one body and counts how often it was asked for.
type counting struct {
	mu       sync.Mutex
	requests int
	status   int
	body     []byte
}

func (c *counting) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	c.requests++
	status, body := c.status, c.body
	c.mu.Unlock()
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	w.Write(body)
}

func (c *counting) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.requests
}

// wait blocks until the loader reports a finished download.
func wait(t *testing.T, changed <-chan struct{}) {
	t.Helper()
	select {
	case <-changed:
	case <-time.After(5 * time.Second):
		t.Fatal("loader never finished")
	}
}

func newLoader(t *testing.T, dir string, client *http.Client) (*Loader, <-chan struct{}) {
	t.Helper()
	loader := New(dir, Options{Client: client})
	changed := make(chan struct{}, 8)
	loader.SetRunner(func(fn func()) {
		fn()
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	return loader, changed
}

// newBounded prepares a loader with explicit budgets and a synchronous runner.
func newBounded(t *testing.T, dir string, client *http.Client, opts Options) (*Loader, <-chan struct{}) {
	t.Helper()
	opts.Client = client
	loader := New(dir, opts)
	changed := make(chan struct{}, 8)
	loader.SetRunner(func(fn func()) {
		fn()
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	return loader, changed
}

// cacheFiles lists the artwork files a directory holds.
func cacheFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, item := range entries {
		if strings.HasSuffix(item.Name(), cacheSuffix) {
			names = append(names, item.Name())
		}
	}
	return names
}

// age backdates a cache file so eviction treats it as older than the rest.
func age(t *testing.T, path string, when time.Time) {
	t.Helper()
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
}

func TestBitmapDecodesAndCachesOnDisk(t *testing.T) {
	server := httptest.NewServer(&counting{body: artwork(t)})
	defer server.Close()
	dir := t.TempDir()
	loader, changed := newLoader(t, dir, server.Client())

	if loader.Cover("") != nil {
		t.Fatal("empty URL must not load")
	}
	if loader.Cover(server.URL+"/a.png") != nil {
		t.Fatal("first call returns nil while loading")
	}
	wait(t, changed)
	bitmap := loader.Cover(server.URL + "/a.png")
	if bitmap == nil {
		t.Fatal("artwork did not load")
	}
	if width, height := bitmap.Size(); width != 4 || height != 4 {
		t.Fatalf("decoded %dx%d", width, height)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("cache files: %d", len(entries))
	}

	reopened, reopenedChanges := newLoader(t, dir, server.Client())
	reopened.Cover(server.URL + "/a.png")
	wait(t, reopenedChanges)
	if reopened.Cover(server.URL+"/a.png") == nil {
		t.Fatal("cached artwork not reused")
	}
}

func TestCachedFileSkipsNetwork(t *testing.T) {
	counter := &counting{body: artwork(t)}
	endpoint := httptest.NewServer(counter)
	defer endpoint.Close()
	dir := t.TempDir()

	first, changed := newLoader(t, dir, endpoint.Client())
	first.Cover(endpoint.URL + "/b.png")
	wait(t, changed)
	if counter.count() != 1 {
		t.Fatalf("requests: %d", counter.count())
	}

	second, secondChanges := newLoader(t, dir, endpoint.Client())
	second.Cover(endpoint.URL + "/b.png")
	wait(t, secondChanges)
	if counter.count() != 1 {
		t.Fatalf("cache miss hit the network: %d", counter.count())
	}
}

func TestFailedLoadIsRemembered(t *testing.T) {
	counter := &counting{status: http.StatusNotFound}
	server := httptest.NewServer(counter)
	defer server.Close()
	loader, changed := newLoader(t, t.TempDir(), server.Client())

	loader.Cover(server.URL + "/missing.png")
	wait(t, changed)
	if !loader.Failed(server.URL + "/missing.png") {
		t.Fatal("failure not recorded")
	}
	if loader.Cover(server.URL+"/missing.png") != nil {
		t.Fatal("failed artwork returned a bitmap")
	}
	if counter.count() != 1 {
		t.Fatalf("failed artwork retried: %d", counter.count())
	}
}

func TestUndecodableBodyFails(t *testing.T) {
	server := httptest.NewServer(&counting{body: []byte("not an image")})
	defer server.Close()
	loader, changed := newLoader(t, "", server.Client())
	loader.Cover(server.URL + "/broken.png")
	wait(t, changed)
	if !loader.Failed(server.URL + "/broken.png") {
		t.Fatal("decode failure not recorded")
	}
}

func TestBitmapSurvivesMissingCacheDir(t *testing.T) {
	server := httptest.NewServer(&counting{body: artwork(t)})
	defer server.Close()
	loader, changed := newLoader(t, filepath.Join(t.TempDir(), "missing"), server.Client())
	loader.Cover(server.URL + "/c.png")
	wait(t, changed)
	if loader.Cover(server.URL+"/c.png") == nil {
		t.Fatal("artwork in a missing cache dir did not load")
	}
}

func TestDiskBudgetDropsTheLeastRecentlyRead(t *testing.T) {
	server := httptest.NewServer(&counting{body: artwork(t)})
	defer server.Close()
	dir := t.TempDir()

	// Two files fill a budget that holds exactly two.
	first, changed := newBounded(t, dir, server.Client(), Options{})
	first.Cover(server.URL + "/a.png")
	wait(t, changed)
	first.Cover(server.URL + "/b.png")
	wait(t, changed)
	files := cacheFiles(t, dir)
	if len(files) != 2 {
		t.Fatalf("cache files: %d", len(files))
	}
	info, err := os.Stat(filepath.Join(dir, files[0]))
	if err != nil {
		t.Fatal(err)
	}
	size := info.Size()

	// b.png is the newest; a.png was written first.
	old := time.Now().Add(-time.Hour)
	for _, name := range files {
		age(t, filepath.Join(dir, name), old)
	}
	newest := filepath.Join(dir, filepath.Base(first.cachePath(server.URL+"/b.png")))
	age(t, newest, time.Now())

	// A third artwork must go in, so the least recently read one goes out.
	bounded, boundedChanges := newBounded(t, dir, server.Client(), Options{MaxBytes: size * 2})
	bounded.Cover(server.URL + "/c.png")
	wait(t, boundedChanges)
	files = cacheFiles(t, dir)
	if len(files) != 2 {
		t.Fatalf("cache files after eviction: %d", len(files))
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.Base(first.cachePath(server.URL+"/a.png")))); !os.IsNotExist(err) {
		t.Fatal("the least recently read artwork was not evicted")
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.Base(first.cachePath(server.URL+"/c.png")))); err != nil {
		t.Fatalf("the new artwork was not stored: %v", err)
	}
}

func TestReadingAnArtworkDatesItAgain(t *testing.T) {
	counter := &counting{body: artwork(t)}
	server := httptest.NewServer(counter)
	defer server.Close()
	dir := t.TempDir()

	first, changed := newBounded(t, dir, server.Client(), Options{})
	first.Cover(server.URL + "/a.png")
	wait(t, changed)
	path := filepath.Join(dir, filepath.Base(first.cachePath(server.URL+"/a.png")))
	age(t, path, time.Now().Add(-time.Hour))

	// A second loader reads it from disk, which dates the file now.
	second, secondChanges := newBounded(t, dir, server.Client(), Options{})
	second.Cover(server.URL + "/a.png")
	wait(t, secondChanges)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(info.ModTime()) > time.Minute {
		t.Fatalf("reading did not date the cache file: %v", info.ModTime())
	}
	if counter.count() != 1 {
		t.Fatalf("the cached artwork was fetched again: %d", counter.count())
	}
}

func TestMemoryBudgetDropsTheLeastRecentlyUsed(t *testing.T) {
	server := httptest.NewServer(&counting{body: artwork(t)})
	defer server.Close()
	loader, changed := newBounded(t, t.TempDir(), server.Client(), Options{MemoryBytes: 64})

	loader.Cover(server.URL + "/a.png")
	wait(t, changed)
	loader.Cover(server.URL + "/b.png")
	wait(t, changed)

	loader.mu.Lock()
	held := len(loader.entries)
	total := loader.held
	loader.mu.Unlock()
	if held != 1 {
		t.Fatalf("decoded bitmaps kept: %d", held)
	}
	if total > 64 {
		t.Fatalf("memory budget exceeded: %d", total)
	}
	if loader.Failed(server.URL + "/a.png") {
		t.Fatal("an evicted artwork was remembered as failed")
	}
}

// TestBackdropsDoNotPushCoversOut turns through more full-window pictures than
// are kept, with covers on the page.
func TestBackdropsDoNotPushCoversOut(t *testing.T) {
	server := httptest.NewServer(&counting{body: artwork(t)})
	defer server.Close()
	loader, changed := newBounded(t, t.TempDir(), server.Client(), Options{})
	loader.Cover(server.URL + "/cover.png")
	wait(t, changed)
	for _, name := range []string{"/1.png", "/2.png", "/3.png", "/4.png", "/5.png"} {
		loader.Backdrop(server.URL + name)
		wait(t, changed)
	}
	loader.Cover(server.URL + "/other.png")
	wait(t, changed)

	loader.mu.Lock()
	defer loader.mu.Unlock()
	kept := func(path string, side int) bool {
		return loader.entries[picture{url: server.URL + path, side: side}] != nil
	}
	for path, want := range map[string]bool{"/1.png": false, "/2.png": false, "/3.png": true, "/4.png": true, "/5.png": true} {
		if kept(path, backdropSide) != want {
			t.Errorf("backdrop %s kept: %v, want %v", path, !want, want)
		}
	}
	if !kept("/cover.png", loader.maxSide) || !kept("/other.png", loader.maxSide) {
		t.Error("a cover gave way to backdrops")
	}
	var size int64
	for _, e := range loader.entries {
		size += e.size
	}
	if size != loader.held {
		t.Errorf("held %d, the entries take %d", loader.held, size)
	}
}

func TestFailedLoadsStayOutsideTheMemoryBudget(t *testing.T) {
	counter := &counting{status: http.StatusNotFound}
	server := httptest.NewServer(counter)
	defer server.Close()
	loader, changed := newBounded(t, t.TempDir(), server.Client(), Options{MemoryBytes: 64})

	loader.Cover(server.URL + "/missing.png")
	wait(t, changed)
	if !loader.Failed(server.URL + "/missing.png") {
		t.Fatal("a failure was dropped by the memory budget")
	}
	if counter.count() != 1 {
		t.Fatalf("failed artwork retried: %d", counter.count())
	}
}

func TestNegativeDiskBudgetKeepsNothing(t *testing.T) {
	server := httptest.NewServer(&counting{body: artwork(t)})
	defer server.Close()
	dir := t.TempDir()
	loader, changed := newBounded(t, dir, server.Client(), Options{MaxBytes: -1})

	loader.Cover(server.URL + "/a.png")
	wait(t, changed)
	if loader.Cover(server.URL+"/a.png") == nil {
		t.Fatal("artwork did not load")
	}
	if files := cacheFiles(t, dir); len(files) != 0 {
		t.Fatalf("cache files written with no budget: %d", len(files))
	}
}

func TestBitmapScalesDownLargeArtwork(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1200, 1800))
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(&counting{body: buffer.Bytes()})
	defer server.Close()
	loader, changed := newLoader(t, t.TempDir(), server.Client())

	loader.Cover(server.URL + "/tall.png")
	wait(t, changed)
	bitmap := loader.Cover(server.URL + "/tall.png")
	if bitmap == nil {
		t.Fatal("large artwork did not load")
	}
	width, height := bitmap.Size()
	wantW := 1200 * defaultMaxSide / 1800
	if width != wantW || height != defaultMaxSide {
		t.Fatalf("scaled size = %dx%d, want %dx%d", width, height, wantW, defaultMaxSide)
	}
}

func TestBackdropKeeps4KAndCapsLargerArtwork(t *testing.T) {
	encode := func(w, h int) []byte {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	native4K := encode(3840, 2160)
	oversize := encode(4200, 2100)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		if r.URL.Path == "/oversize.png" {
			_, _ = w.Write(oversize)
			return
		}
		_, _ = w.Write(native4K)
	}))
	defer server.Close()
	loader, changed := newLoader(t, t.TempDir(), server.Client())

	loader.Backdrop(server.URL + "/4k.png")
	wait(t, changed)
	got4K := loader.Backdrop(server.URL + "/4k.png")
	if got4K == nil {
		t.Fatal("4K backdrop did not load")
	}
	if w, h := got4K.Size(); w != 3840 || h != 2160 {
		t.Fatalf("4K backdrop size = %dx%d, want 3840x2160", w, h)
	}

	loader.Backdrop(server.URL + "/oversize.png")
	wait(t, changed)
	gotOver := loader.Backdrop(server.URL + "/oversize.png")
	if gotOver == nil {
		t.Fatal("oversize backdrop did not load")
	}
	if w, h := gotOver.Size(); w != backdropSide || h != backdropSide/2 {
		t.Fatalf("oversize backdrop size = %dx%d, want %dx%d", w, h, backdropSide, backdropSide/2)
	}
}

// TestEvictionDoesNotNotifyOtherEntries ensures finishing or evicting one
// artwork never invalidates reactive bindings subscribed to a different URL,
// preventing an eviction-reload thrash loop when many posters are mounted.
func TestEvictionDoesNotNotifyOtherEntries(t *testing.T) {
	server := httptest.NewServer(&counting{body: artwork(t)})
	defer server.Close()
	loader, changed := newBounded(t, t.TempDir(), server.Client(), Options{MemoryBytes: 64})

	urlA := server.URL + "/a.png"
	urlB := server.URL + "/b.png"
	loader.CoverArt(urlA)
	wait(t, changed)

	calls := 0
	var memo *ui.Memo[Art]
	tt := ui.NewTester(func() {
		memo = ui.NewMemo(func() Art {
			calls++
			return loader.CoverArt(urlA)
		})
		_ = memo.Get()
	}, 64, 64)
	defer tt.Close()
	tt.Frame()
	if calls != 1 {
		t.Fatalf("initial memo calls = %d, want 1", calls)
	}

	// Loading urlB exceeds the 64-byte cover budget and evicts urlA.
	// urlA's already-mounted memo must NOT re-run or re-trigger a load.
	loader.CoverArt(urlB)
	wait(t, changed)
	tt.Frame()
	if calls != 1 {
		t.Fatalf("unrelated eviction invalidated urlA memo: calls = %d, want 1", calls)
	}
}

func TestReleaseCoverDropsAndRestoresFromDisk(t *testing.T) {
	server := httptest.NewServer(&counting{body: artwork(t)})
	defer server.Close()
	loader, changed := newBounded(t, t.TempDir(), server.Client(), Options{})

	url := server.URL + "/r.png"
	loader.CoverArt(url)
	wait(t, changed)
	bmp := loader.Cover(url)
	if bmp == nil {
		t.Fatal("expected decoded bitmap")
	}
	loader.ReleaseCover(url, bmp)
	loader.ReleaseCover(url, bmp) // idempotent

	loader.mu.Lock()
	e := loader.entries[picture{url: url, side: loader.maxSide}]
	released := e != nil && e.released
	loader.mu.Unlock()
	if !released {
		t.Fatal("expected entry to be marked released")
	}

	// Software tester must still render pixels by restoring from disk.
	tt := ui.NewTester(func() {
		ui.Box().Style().Draw(func(p *ui.Painter, r ui.Rect) {
			p.ImageRegion(bmp, ui.Rect{W: 4, H: 4}, ui.Rect{W: 4, H: 4})
		})
	}, 4, 4)
	defer tt.Close()
	tt.Frame()
	r, g, b, _ := tt.Image().At(0, 0).RGBA()
	if r>>8 < 180 || g>>8 < 140 || b>>8 < 70 {
		t.Fatalf("restored pixel = (%d,%d,%d), want ~(200,160,90)", r>>8, g>>8, b>>8)
	}
}

func TestBackdropsRespectSeparateBudgetFromCovers(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(&counting{body: buf.Bytes()})
	defer server.Close()
	// Budget fits exactly one 16x16 cover (1024 bytes). Backdrops must not evict it.
	loader, changed := newBounded(t, t.TempDir(), server.Client(), Options{MemoryBytes: 16 * 16 * 4})
	loader.Cover(server.URL + "/cover.png")
	wait(t, changed)
	loader.Backdrop(server.URL + "/back1.png")
	wait(t, changed)
	loader.Backdrop(server.URL + "/back2.png")
	wait(t, changed)

	loader.mu.Lock()
	coverKept := loader.entries[picture{url: server.URL + "/cover.png", side: loader.maxSide}] != nil
	loader.mu.Unlock()
	if !coverKept {
		t.Fatal("backdrops pushed cover out of the cover budget")
	}
}

func TestNewUsesTimeoutClientByDefault(t *testing.T) {
	loader := New(t.TempDir(), Options{})
	if loader.client == nil || loader.client == http.DefaultClient {
		t.Fatalf("default client = %v, want dedicated client", loader.client)
	}
	if loader.client.Timeout != defaultClientTimeout {
		t.Fatalf("default client.Timeout = %v, want %v", loader.client.Timeout, defaultClientTimeout)
	}
}

func TestLocalArtLoadsPutsAndDrops(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "frame.png")
	if err := os.WriteFile(path, artwork(t), 0o644); err != nil {
		t.Fatal(err)
	}
	loader, changed := newLoader(t, dir, http.DefaultClient)
	if art := loader.LocalArt(path); art.Sharp != nil {
		t.Fatal("first read must load asynchronously")
	}
	wait(t, changed)
	art := loader.LocalArt(path)
	if art.Sharp == nil || loader.LocalFailed(path) {
		t.Fatalf("expected loaded local art, got %+v failed=%v", art, loader.LocalFailed(path))
	}

	// PutLocal overrides immediately even when the file is later removed.
	red := image.NewRGBA(image.Rect(0, 0, 8, 6))
	red.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	loader.PutLocal(path, red)
	got := loader.LocalArt(path).Sharp
	if got == nil {
		t.Fatal("PutLocal must populate the entry immediately")
	}
	if w, h := got.Size(); w != 8 || h != 6 {
		t.Fatalf("PutLocal bitmap size = %dx%d, want 8x6", w, h)
	}

	// DropLocal forgets the entry so a missing file now fails cleanly.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	loader.DropLocal(path)
	if art := loader.LocalArt(path); art.Sharp != nil {
		t.Fatal("dropped local art should reload")
	}
	wait(t, changed)
	if !loader.LocalFailed(path) {
		t.Fatal("missing local file must report LocalFailed")
	}
}
