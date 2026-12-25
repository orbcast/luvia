package videocache

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// mediaServer serves fixed bodies, counts hits and honours HEAD with a length.
type mediaServer struct {
	routes map[string][]byte
	mu     sync.Mutex
	hits   map[string]int
}

func newMediaServer(t *testing.T, routes map[string][]byte) (*httptest.Server, *mediaServer) {
	t.Helper()
	m := &mediaServer{routes: routes, hits: map[string]int{}}
	server := httptest.NewServer(m)
	t.Cleanup(server.Close)
	return server, m
}

func (m *mediaServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	body, ok := m.routes[r.URL.Path]
	// The cache asks how large an object is before fetching it; that probe is
	// not a fetch of the object.
	if r.Method == http.MethodGet && !isSizeProbe(r.Header.Get("Range")) {
		m.hits[r.URL.Path]++
	}
	m.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	if r.Method == http.MethodHead {
		return
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}

func isSizeProbe(rangeHeader string) bool {
	return rangeHeader == "bytes=0-0"
}

func (m *mediaServer) count(path string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hits[path]
}

func newCache(t *testing.T, dir string, opts Options) *Cache {
	t.Helper()
	if opts.Client != nil {
		// Tests backed by httptest.Server opt in to loopback targets explicitly.
		opts.AllowPrivate = true
	}
	cache, err := New(dir, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cache.Close() })
	return cache
}

func get(t *testing.T, rawURL string) (int, http.Header, []byte) {
	t.Helper()
	resp, err := http.Get(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, body
}

func TestProxyCachesFileAndReuses(t *testing.T) {
	server, origin := newMediaServer(t, map[string][]byte{"/movie.mp4": []byte("0123456789abc")})
	dir := t.TempDir()
	cache := newCache(t, dir, Options{Client: server.Client()})
	proxy := cache.ProxyURL(server.URL + "/movie.mp4")

	status, _, body := get(t, proxy)
	if status != http.StatusOK || string(body) != "0123456789abc" {
		t.Fatalf("first read: %d %q", status, body)
	}
	status, _, body = get(t, proxy)
	if status != http.StatusOK || string(body) != "0123456789abc" {
		t.Fatalf("second read: %d %q", status, body)
	}
	if origin.count("/movie.mp4") != 1 {
		t.Fatalf("cache miss hit upstream %d times", origin.count("/movie.mp4"))
	}

	// The object survives a restart: a new cache over the same dir refetches
	// nothing.
	if err := cache.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := newCache(t, dir, Options{Client: server.Client()})
	status, _, body = get(t, reopened.ProxyURL(server.URL+"/movie.mp4"))
	if status != http.StatusOK || string(body) != "0123456789abc" {
		t.Fatalf("reopened read: %d %q", status, body)
	}
	if origin.count("/movie.mp4") != 1 {
		t.Fatalf("reopened cache hit upstream: %d", origin.count("/movie.mp4"))
	}
}

func TestProxyServesRangeFromCache(t *testing.T) {
	server, _ := newMediaServer(t, map[string][]byte{"/clip.mp4": []byte("0123456789abc")})
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	proxy := cache.ProxyURL(server.URL + "/clip.mp4")
	get(t, proxy)

	request, _ := http.NewRequest(http.MethodGet, proxy, nil)
	request.Header.Set("Range", "bytes=2-5")
	resp, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusPartialContent || string(body) != "2345" {
		t.Fatalf("range read: %d %q", resp.StatusCode, body)
	}
}

func TestProxyRewritesPlaylistKeysAndSegments(t *testing.T) {
	server, origin := newMediaServer(t, map[string][]byte{
		"/master.m3u8": []byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000\nv/index.m3u8\n"),
		"/v/index.m3u8": []byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:4\n" +
			"#EXT-X-KEY:METHOD=AES-128,URI=\"../key.bin\"\n#EXTINF:4,\nseg0.ts\n#EXTINF:4,\nseg1.ts\n#EXT-X-ENDLIST\n"),
		"/v/seg0.ts": []byte("SEG0"),
		"/v/seg1.ts": []byte("SEG1"),
		"/key.bin":   []byte("KEYKEYKEYKEYKEYK"),
	})
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})

	status, header, body := get(t, cache.ProxyURL(server.URL+"/master.m3u8"))
	if status != http.StatusOK {
		t.Fatalf("master: %d", status)
	}
	if ct := header.Get("Content-Type"); !strings.Contains(ct, "mpegurl") {
		t.Fatalf("master content-type: %q", ct)
	}
	variantLine := firstURILine(string(body))
	wantVariant := cache.ProxyURL(server.URL + "/v/index.m3u8")
	if variantLine != wantVariant {
		t.Fatalf("variant line = %q, want %q", variantLine, wantVariant)
	}

	status, _, body = get(t, variantLine)
	if status != http.StatusOK {
		t.Fatalf("variant: %d", status)
	}
	text := string(body)
	if !strings.Contains(text, cache.ProxyURL(server.URL+"/v/seg0.ts")) {
		t.Fatalf("segment not rewritten: %q", text)
	}
	if !strings.Contains(text, `URI="`+cache.ProxyURL(server.URL+"/key.bin")+`"`) {
		t.Fatalf("key not rewritten: %q", text)
	}

	// Fetching a rewritten segment caches it and returns the real bytes.
	status, _, seg := get(t, cache.ProxyURL(server.URL+"/v/seg0.ts"))
	if status != http.StatusOK || string(seg) != "SEG0" {
		t.Fatalf("segment read: %d %q", status, seg)
	}
	if origin.count("/v/seg0.ts") != 1 {
		t.Fatalf("segment fetched %d times", origin.count("/v/seg0.ts"))
	}
}

func firstURILine(playlist string) string {
	for _, line := range strings.Split(playlist, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			return trimmed
		}
	}
	return ""
}

func TestProxyPassesTooLargeThroughWithoutCaching(t *testing.T) {
	big := []byte(strings.Repeat("x", 64))
	server, _ := newMediaServer(t, map[string][]byte{"/big.mp4": big})
	dir := t.TempDir()
	cache := newCache(t, dir, Options{Client: server.Client(), MaxBytes: 16})

	status, _, body := get(t, cache.ProxyURL(server.URL+"/big.mp4"))
	if status != http.StatusOK || len(body) != len(big) {
		t.Fatalf("passthrough: %d len=%d", status, len(body))
	}
	if cached := countCacheFiles(t, dir); cached != 0 {
		t.Fatalf("object over the budget was cached: %d files", cached)
	}
}

// An oversized object must keep serving the player's byte ranges: a player that
// asks for the first bytes and is handed the whole file instead stalls before
// the first frame.
func TestProxyKeepsRangeOnObjectOverBudget(t *testing.T) {
	big := []byte(strings.Repeat("x", 64))
	server, _ := newMediaServer(t, map[string][]byte{"/big.mp4": big})
	dir := t.TempDir()
	cache := newCache(t, dir, Options{Client: server.Client(), MaxBytes: 16})
	proxy := cache.ProxyURL(server.URL + "/big.mp4")
	get(t, proxy) // warms the size check the way a player's first request does

	request, _ := http.NewRequest(http.MethodGet, proxy, nil)
	request.Header.Set("Range", "bytes=0-7")
	resp, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusPartialContent || len(body) != 8 {
		t.Fatalf("oversized range read: %d len=%d", resp.StatusCode, len(body))
	}
	if closeErr := cache.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
}

func TestProxyEvictsLeastRecentlyUsed(t *testing.T) {
	server, _ := newMediaServer(t, map[string][]byte{
		"/a.mp4": []byte("AAAAAA"),
		"/b.mp4": []byte("BBBBBB"),
	})
	dir := t.TempDir()
	cache := newCache(t, dir, Options{Client: server.Client(), MaxBytes: 10})

	get(t, cache.ProxyURL(server.URL+"/a.mp4"))
	time.Sleep(10 * time.Millisecond)
	get(t, cache.ProxyURL(server.URL+"/b.mp4"))

	if _, err := os.Stat(cache.pathOf(keyOf(server.URL + "/a.mp4"))); !os.IsNotExist(err) {
		t.Fatalf("oldest object was not evicted: %v", err)
	}
	if _, err := os.Stat(cache.pathOf(keyOf(server.URL + "/b.mp4"))); err != nil {
		t.Fatalf("newest object missing: %v", err)
	}
}

func TestProxyURLPassesThroughLocalAddresses(t *testing.T) {
	cache := newCache(t, t.TempDir(), Options{})
	for _, raw := range []string{"", "file:///tmp/x.mp4", "mem://clip", "/relative/path"} {
		if got := cache.ProxyURL(raw); got != raw {
			t.Fatalf("ProxyURL(%q) = %q, want unchanged", raw, got)
		}
	}
	proxied := cache.ProxyURL("https://cdn.test/a.m3u8")
	if !strings.HasPrefix(proxied, cache.baseURL+"/media?") || !strings.Contains(proxied, "t="+cache.token) || !strings.Contains(proxied, "u=") {
		t.Fatalf("http url not proxied with token: %q", proxied)
	}
}

func countCacheFiles(t *testing.T, dir string) int {
	t.Helper()
	descriptors, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, descriptor := range descriptors {
		if !descriptor.IsDir() && strings.HasSuffix(descriptor.Name(), ".cache") {
			count++
		}
	}
	return count
}

func countCacheBytes(t *testing.T, dir string) int64 {
	t.Helper()
	descriptors, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, descriptor := range descriptors {
		if descriptor.IsDir() || !isCacheFile(descriptor.Name()) {
			continue
		}
		if info, infoErr := descriptor.Info(); infoErr == nil {
			total += info.Size()
		}
	}
	return total
}

func TestNewRequiresDirectory(t *testing.T) {
	if _, err := New("", Options{}); err == nil {
		t.Fatal("empty dir must fail")
	}
}

func TestProxyRejectsNonRemoteURL(t *testing.T) {
	cache := newCache(t, t.TempDir(), Options{})
	for _, query := range []string{"?t=" + cache.token, "?t=" + cache.token + "&u=" + "file%3A%2F%2F%2Ftmp%2Fx"} {
		resp, err := http.Get(cache.baseURL + "/media" + query)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("query %q: status %d", query, resp.StatusCode)
		}
	}
	var absent *Cache
	if got := absent.ProxyURL("http://cdn.test/a.m3u8"); got != "http://cdn.test/a.m3u8" {
		t.Fatalf("nil cache proxied: %q", got)
	}
}

func TestProxyRejectsMissingOrInvalidToken(t *testing.T) {
	server, _ := newMediaServer(t, map[string][]byte{"/movie.mp4": []byte("secret")})
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	for _, query := range []string{
		"?u=" + server.URL + "/movie.mp4",
		"?t=wrong&u=" + server.URL + "/movie.mp4",
	} {
		resp, err := http.Get(cache.baseURL + "/media" + query)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("query %q: status %d, want 403", query, resp.StatusCode)
		}
	}
}

func TestProxyBlocksPrivateTargetsByDefault(t *testing.T) {
	cache := newCache(t, t.TempDir(), Options{})
	for _, raw := range []string{
		"http://127.0.0.1:8080/a.mp4",
		"http://localhost/a.mp4",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/internal.mp4",
		"http://[::1]/a.mp4",
	} {
		resp, err := http.Get(cache.ProxyURL(raw))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("target %q: status %d, want 403", raw, resp.StatusCode)
		}
	}
}

func TestReopenedPlaylistRebindsPortAndToken(t *testing.T) {
	server, _ := newMediaServer(t, map[string][]byte{
		"/index.m3u8": []byte("#EXTM3U\n#EXTINF:4,\nseg0.ts\n#EXT-X-ENDLIST\n"),
		"/seg0.ts":    []byte("SEG0"),
	})
	dir := t.TempDir()
	first := newCache(t, dir, Options{Client: server.Client()})
	status, _, _ := get(t, first.ProxyURL(server.URL+"/index.m3u8"))
	if status != http.StatusOK {
		t.Fatalf("first playlist: %d", status)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second := newCache(t, dir, Options{Client: server.Client()})
	status, _, body := get(t, second.ProxyURL(server.URL+"/index.m3u8"))
	if status != http.StatusOK {
		t.Fatalf("reopened playlist: %d", status)
	}
	text := string(body)
	if !strings.Contains(text, second.baseURL+"/media?t="+second.token+"&u=") {
		t.Fatalf("reopened playlist kept stale proxy URL/token: %q", text)
	}
	var segURL string
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "seg0.ts") {
			segURL = strings.TrimSpace(line)
		}
	}
	if status, _, seg := get(t, segURL); status != http.StatusOK || string(seg) != "SEG0" {
		t.Fatalf("segment via rebound playlist: %d %q", status, seg)
	}
}

func TestProxyReturnsBadGatewayWhenUpstreamFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusNotFound)
	}))
	defer server.Close()
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	resp, err := http.Get(cache.ProxyURL(server.URL + "/missing.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", resp.StatusCode)
	}
}

func TestProxyDetectsPlaylistByContentType(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list":
			if r.Method == http.MethodHead {
				return
			}
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			w.Write([]byte("#EXTM3U\n#EXTINF:4,\nseg.ts\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	status, header, body := get(t, cache.ProxyURL(server.URL+"/list"))
	if status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if ct := header.Get("Content-Type"); !strings.Contains(ct, "mpegurl") {
		t.Fatalf("content-type %q", ct)
	}
	if want := cache.ProxyURL(server.URL + "/seg.ts"); !strings.Contains(string(body), want) {
		t.Fatalf("segment not rewritten by content-type: %q", body)
	}
}

func TestProxySharesOneDownloadAcrossRequests(t *testing.T) {
	var mu sync.Mutex
	gets := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", "5")
			return
		}
		mu.Lock()
		gets++
		mu.Unlock()
		time.Sleep(100 * time.Millisecond)
		w.Write([]byte("HELLO"))
	}))
	defer server.Close()
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	proxy := cache.ProxyURL(server.URL + "/x.mp4")

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := http.Get(proxy)
			if err != nil {
				errs <- err
				return
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			if string(body) != "HELLO" {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	// Whole-file streaming skips the redundant size probe, so upstream is opened once.
	if gets != 1 {
		t.Fatalf("upstream opened %d times, want 1", gets)
	}
}

// A player asking for the first bytes of a large film must not wait for the
// whole download: the response carries the prefix as it arrives, and the bytes
// it was handed come from the start of the object, not from an offset upstream
// answered at random.
func TestProxyAnswersRangeFromTheGrowingPrefix(t *testing.T) {
	big := []byte(strings.Repeat("y", 1<<16))
	server, _ := newMediaServer(t, map[string][]byte{"/film.mp4": big})
	dir := t.TempDir()
	cache := newCache(t, dir, Options{Client: server.Client()})
	proxy := cache.ProxyURL(server.URL + "/film.mp4")

	request, _ := http.NewRequest(http.MethodGet, proxy, nil)
	request.Header.Set("Range", "bytes=0-63")
	start := time.Now()
	resp, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	head, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if rangeHeader := resp.Header.Get("Content-Range"); !strings.HasPrefix(rangeHeader, "bytes 0-") {
		t.Fatalf("range answered from %q", rangeHeader)
	}
	if len(head) != 64 || head[0] != 'y' {
		t.Fatalf("first bytes: %d %q", len(head), head[:min(4, len(head))])
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("the player waited %s for its first bytes", elapsed)
	}
}

// A player that asks for a different part of the same film must be served from
// the transfer already open, not from nowhere: the response carries the bytes it
// asked for as soon as the prefix has reached them.
func TestProxyServesLaterRangeWhileTheTransferGrows(t *testing.T) {
	big := []byte(strings.Repeat("z", 1<<16))
	server, _ := newMediaServer(t, map[string][]byte{"/film.mp4": big})
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	proxy := cache.ProxyURL(server.URL + "/film.mp4")

	first, _ := http.NewRequest(http.MethodGet, proxy, nil)
	first.Header.Set("Range", "bytes=0-1023")
	resp, err := http.DefaultClient.Do(first)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	second, _ := http.NewRequest(http.MethodGet, proxy, nil)
	second.Header.Set("Range", "bytes=0-511")
	resp, err = http.DefaultClient.Do(second)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusPartialContent || len(body) != 512 {
		t.Fatalf("second read: %d len=%d", resp.StatusCode, len(body))
	}
}

// An object a player reads by range never becomes complete: it lives in a part
// file forever. Those bytes must count against the budget and must be evictable,
// or a cache of parts grows without limit while eviction finds nothing to remove.
func TestPartsCountAgainstTheBudgetAndAreEvicted(t *testing.T) {
	big := []byte(strings.Repeat("p", 96)) // 64 of them are read
	server, _ := newMediaServer(t, map[string][]byte{"/a.mp4": big, "/b.mp4": big})
	dir := t.TempDir()
	cache := newCache(t, dir, Options{Client: server.Client(), MaxBytes: 100})

	// A player seeking into the middle of a film asks for the rest of it; the
	// transfer stores the object in a part file that never becomes complete.
	readRange(t, cache.ProxyURL(server.URL+"/a.mp4"), "bytes=32-")
	if got := countCacheBytes(t, dir); got == 0 {
		t.Fatal("a part file was not counted against the budget")
	}

	time.Sleep(10 * time.Millisecond)
	readRange(t, cache.ProxyURL(server.URL+"/b.mp4"), "bytes=32-")
	if _, err := os.Stat(cache.partOf(keyOf(server.URL + "/a.mp4"))); !os.IsNotExist(err) {
		t.Fatalf("the older part was not evicted: %v", err)
	}
	if got := countCacheBytes(t, dir); got > 100 {
		t.Fatalf("the cache holds %d bytes over a 100 byte budget", got)
	}
}

// A part file written before the last quit is part of the cache a new process
// opens, not invisible bytes on disk.
func TestPartsAreCountedAtStartup(t *testing.T) {
	dir := t.TempDir()
	part := filepath.Join(dir, "stale.cache.part")
	if err := os.WriteFile(part, []byte(strings.Repeat("s", 32)), 0o644); err != nil {
		t.Fatal(err)
	}
	cache := newCache(t, dir, Options{MaxBytes: 100})
	if cache.total != 32 {
		t.Fatalf("startup total = %d, want 32", cache.total)
	}
}

// The transfer a playback is reading must not be evicted under it: removing its
// part file would leave the player asking for bytes the cache can no longer
// serve.
func TestEvictionLeavesTheOpenTransferAlone(t *testing.T) {
	big := []byte(strings.Repeat("t", 96)) // 64 of them are read
	server, _ := newMediaServer(t, map[string][]byte{"/a.mp4": big, "/b.mp4": big})
	dir := t.TempDir()
	cache := newCache(t, dir, Options{Client: server.Client(), MaxBytes: 100})

	readRange(t, cache.ProxyURL(server.URL+"/a.mp4"), "bytes=32-")
	open := cache.partOf(keyOf(server.URL + "/a.mp4"))
	held, err := cache.spoolFor(server.URL + "/a.mp4")
	if err != nil {
		t.Fatal(err)
	}
	defer held.leave()

	readRange(t, cache.ProxyURL(server.URL+"/b.mp4"), "bytes=32-")
	if _, err := os.Stat(open); err != nil {
		t.Fatalf("the transfer in flight was evicted: %v", err)
	}
}

// Prefetching an episode warms the playlist and its leading segments, so the
// switch to it starts on stored bytes.
func TestPrefetchWarmsPlaylistAndLeadingSegments(t *testing.T) {
	server, origin := newMediaServer(t, map[string][]byte{
		"/v/index.m3u8": []byte("#EXTM3U\n#EXT-X-TARGETDURATION:4\n" +
			"#EXTINF:4,\nseg0.ts\n#EXTINF:4,\nseg1.ts\n#EXTINF:4,\nseg2.ts\n" +
			"#EXTINF:4,\nseg3.ts\n#EXTINF:4,\nseg4.ts\n#EXT-X-ENDLIST\n"),
		"/v/seg0.ts": []byte("SEG0"),
		"/v/seg1.ts": []byte("SEG1"),
		"/v/seg2.ts": []byte("SEG2"),
		"/v/seg3.ts": []byte("SEG3"),
		"/v/seg4.ts": []byte("SEG4"),
	})
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	cache.Prefetch(server.URL + "/v/index.m3u8")
	waitFor(t, func() bool { return origin.count("/v/seg2.ts") == 1 })

	for _, path := range []string{"/v/index.m3u8", "/v/seg0.ts", "/v/seg1.ts", "/v/seg2.ts"} {
		if origin.count(path) != 1 {
			t.Fatalf("%s fetched %d times, want 1", path, origin.count(path))
		}
	}
	// Only the leading segments are warmed: the rest of the episode is fetched
	// when the viewer actually gets there.
	for _, path := range []string{"/v/seg3.ts", "/v/seg4.ts"} {
		if origin.count(path) != 0 {
			t.Fatalf("%s was prefetched %d times", path, origin.count(path))
		}
	}
}

// A master playlist names variants rather than segments, so the warm-up has to
// follow one level down to reach the bytes an episode opens on.
func TestPrefetchFollowsMasterPlaylistToSegments(t *testing.T) {
	server, origin := newMediaServer(t, map[string][]byte{
		"/master.m3u8": []byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000\nv/index.m3u8\n"),
		"/v/index.m3u8": []byte("#EXTM3U\n#EXT-X-TARGETDURATION:4\n" +
			"#EXTINF:4,\nseg0.ts\n#EXTINF:4,\nseg1.ts\n#EXT-X-ENDLIST\n"),
		"/v/seg0.ts": []byte("SEG0"),
		"/v/seg1.ts": []byte("SEG1"),
	})
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	cache.Prefetch(server.URL + "/master.m3u8")
	waitFor(t, func() bool { return origin.count("/v/seg1.ts") == 1 })

	if origin.count("/v/index.m3u8") != 1 {
		t.Fatalf("the variant was fetched %d times", origin.count("/v/index.m3u8"))
	}
	if origin.count("/v/seg0.ts") != 1 {
		t.Fatalf("the first segment was fetched %d times", origin.count("/v/seg0.ts"))
	}
}

// Warming an episode already held refetches nothing.
func TestPrefetchSkipsWhatIsAlreadyStored(t *testing.T) {
	server, origin := newMediaServer(t, map[string][]byte{
		"/v/index.m3u8": []byte("#EXTM3U\n#EXTINF:4,\nseg0.ts\n#EXT-X-ENDLIST\n"),
		"/v/seg0.ts":    []byte("SEG0"),
	})
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	get(t, cache.ProxyURL(server.URL+"/v/index.m3u8"))
	get(t, cache.ProxyURL(server.URL+"/v/seg0.ts"))

	cache.Prefetch(server.URL + "/v/index.m3u8")
	time.Sleep(200 * time.Millisecond)
	if origin.count("/v/index.m3u8") != 1 || origin.count("/v/seg0.ts") != 1 {
		t.Fatalf("prefetch refetched: playlist %d, segment %d",
			origin.count("/v/index.m3u8"), origin.count("/v/seg0.ts"))
	}
}

// A playback already fetching an object is its own warm-up; a prefetch must not
// open a second transfer for the same bytes.
func TestPrefetchLeavesARunningTransferAlone(t *testing.T) {
	server, origin := newMediaServer(t, map[string][]byte{
		"/v/index.m3u8": []byte("#EXTM3U\n#EXT-X-ENDLIST\n"),
	})
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	held, err := cache.spoolFor(server.URL + "/v/index.m3u8")
	if err != nil {
		t.Fatal(err)
	}
	defer held.leave()

	cache.Prefetch(server.URL + "/v/index.m3u8")
	time.Sleep(200 * time.Millisecond)
	if origin.count("/v/index.m3u8") != 0 {
		t.Fatalf("prefetch opened a second transfer: %d", origin.count("/v/index.m3u8"))
	}
}

// A single media address says nothing about which bytes a player will want, so
// warming one would download a whole film the viewer may never open.
func TestPrefetchIgnoresASingleMediaAddress(t *testing.T) {
	server, origin := newMediaServer(t, map[string][]byte{"/film.mp4": []byte("FILM")})
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})

	cache.Prefetch(server.URL + "/film.mp4")
	time.Sleep(200 * time.Millisecond)
	if origin.count("/film.mp4") != 0 {
		t.Fatalf("a single media address was prefetched: %d", origin.count("/film.mp4"))
	}
}

// Warming is a guess about what comes next, so it may only use a share of the
// budget: a viewer who has already warmed more than that stops being warmed
// rather than pushing out what is being watched.
func TestPrefetchStopsOnceWarmingFilledItsShare(t *testing.T) {
	server, origin := newMediaServer(t, map[string][]byte{
		"/v/index.m3u8": []byte("#EXTM3U\n#EXTINF:4,\nseg0.ts\n#EXTINF:4,\nseg1.ts\n#EXT-X-ENDLIST\n"),
		"/v/seg0.ts":    []byte(strings.Repeat("0", 240)),
		"/v/seg1.ts":    []byte(strings.Repeat("1", 240)),
	})
	// A budget of 1600 leaves a quarter, 400, for warming: the rewritten
	// playlist (including its session token) and one segment fill it, so the
	// second segment is left to the playback.
	cache := newCache(t, t.TempDir(), Options{Client: server.Client(), MaxBytes: 1600})
	cache.Prefetch(server.URL + "/v/index.m3u8")
	waitFor(t, func() bool { return origin.count("/v/seg0.ts") == 1 })
	time.Sleep(200 * time.Millisecond)
	if origin.count("/v/seg1.ts") != 0 {
		t.Fatalf("warming went past its share: seg1 fetched %d times", origin.count("/v/seg1.ts"))
	}
}

// Bytes stored ahead of need are the first thing eviction may drop, even when
// they are newer than what a playback read: a warm-up must not take the room
// that scrubbing back into the watched episode needs.
func TestEvictionTakesUnwatchedBytesBeforeWatchedOnes(t *testing.T) {
	watched := []byte(strings.Repeat("w", 600))
	extra := []byte(strings.Repeat("e", 300))
	server, _ := newMediaServer(t, map[string][]byte{
		"/film.mp4":     watched,
		"/extra.mp4":    extra,
		"/v/index.m3u8": []byte("#EXTM3U\n#EXTINF:4,\nseg0.ts\n#EXT-X-ENDLIST\n"),
		"/v/seg0.ts":    []byte(strings.Repeat("s", 64)),
	})
	dir := t.TempDir()
	cache := newCache(t, dir, Options{Client: server.Client(), MaxBytes: 950})

	get(t, cache.ProxyURL(server.URL+"/film.mp4"))
	stored := cache.pathOf(keyOf(server.URL + "/film.mp4"))
	if _, err := os.Stat(stored); err != nil {
		t.Fatalf("the watched object was not stored: %v", err)
	}

	cache.Prefetch(server.URL + "/v/index.m3u8")
	segment := cache.pathOf(keyOf(server.URL + "/v/seg0.ts"))
	waitFor(t, func() bool {
		_, err := os.Stat(segment)
		return err == nil
	})

	// A playback stores another object and pushes the cache over budget. What
	// has to go is the warm-up, not the episode already watched.
	get(t, cache.ProxyURL(server.URL+"/extra.mp4"))
	if _, err := os.Stat(segment); !os.IsNotExist(err) {
		t.Fatalf("the warm-up survived eviction: %v", err)
	}
	if _, err := os.Stat(stored); err != nil {
		t.Fatalf("the watched object was evicted for a warm-up: %v", err)
	}
}

// A warm-up is warm from the first byte it writes, not from the moment its
// transfer ends: counting the bytes can evict, and an object half written ahead
// of need that is not yet marked would be dropped as though a playback had read
// it. The warm-up would then vanish the moment it grew large enough to matter.
func TestAWarmUpIsWarmWhileItIsStillArriving(t *testing.T) {
	release := make(chan struct{})
	arriving := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".m3u8") {
			body := "#EXTM3U\n#EXTINF:4,\nseg0.ts\n#EXT-X-ENDLIST\n"
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			_, _ = io.WriteString(w, body)
			return
		}
		body := strings.Repeat("s", 400)
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		select {
		case arriving <- struct{}{}:
		default:
		}
		<-release // hold the transfer open while the test reads the cache
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })

	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	cache.Prefetch(server.URL + "/v/index.m3u8")
	<-arriving
	key := keyOf(server.URL + "/v/seg0.ts")
	if !cache.warm(cache.pathOf(key)) {
		t.Fatal("a warm-up was not warm while its transfer was still arriving")
	}
}

// A playback reading a warmed object turns it into wanted data, so eviction
// stops preferring it as the first thing to drop.
func TestReadingAWarmedObjectMakesItWanted(t *testing.T) {
	server, _ := newMediaServer(t, map[string][]byte{
		"/v/index.m3u8": []byte("#EXTM3U\n#EXT-X-ENDLIST\n"),
	})
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	key := keyOf(server.URL + "/v/index.m3u8")

	cache.Prefetch(server.URL + "/v/index.m3u8")
	waitFor(t, func() bool { return cache.warm(cache.pathOf(key)) })

	get(t, cache.ProxyURL(server.URL+"/v/index.m3u8"))
	if cache.warm(cache.pathOf(key)) {
		t.Fatal("a warmed object stayed in the warm set after a playback read it")
	}
}

func TestFetchPartRewritesWhenUpstreamIgnoresRange(t *testing.T) {
	const full = "0123456789abcdef"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, full)
	}))
	t.Cleanup(server.Close)

	dir := t.TempDir()
	cache := newCache(t, dir, Options{Client: server.Client()})
	raw := server.URL + "/video.mp4"
	part := cache.partOf(keyOf(raw))
	if err := os.WriteFile(part, []byte("012345"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cache.fetch(t.Context(), raw); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	got, err := os.ReadFile(cache.pathOf(keyOf(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != full {
		t.Fatalf("stored = %q, want %q", got, full)
	}
	if left := partialSize(part) + partialSize(noteOf(part)); left != 0 {
		t.Fatalf("%d bytes of the part stayed beside the finished object", left)
	}
}

func TestFetchPartRejectsMismatchedContentRange(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Range", "bytes 2-5/16")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = io.WriteString(w, "2345")
	}))
	t.Cleanup(server.Close)

	dir := t.TempDir()
	cache := newCache(t, dir, Options{Client: server.Client()})
	raw := server.URL + "/video.mp4"
	part := cache.partOf(keyOf(raw))
	if err := os.WriteFile(part, []byte("012345"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cache.fetch(t.Context(), raw); !errors.Is(err, errRange) {
		t.Fatalf("fetch: %v, want a mismatched Content-Range start", err)
	}
	got, err := os.ReadFile(part)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "012345" {
		t.Fatalf("part modified on mismatch: %q", got)
	}
}

// A body that breaks off is never stored as the whole object. What arrived is
// kept, and the next read asks only for the rest.
func TestABrokenBodyIsKeptAsAPartAndResumed(t *testing.T) {
	const full = "0123456789abcdef"
	var broken atomic.Bool
	broken.Store(true)
	var mu sync.Mutex
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.Header.Get("Range"))
		mu.Unlock()
		if broken.Load() {
			if asks := r.Header.Get("Range"); asks != "" && !strings.HasPrefix(asks, "bytes=0-") {
				panic(http.ErrAbortHandler)
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(full)))
			_, _ = io.WriteString(w, full[:6])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		http.ServeContent(w, r, "clip.mp4", time.Unix(0, 0), strings.NewReader(full))
	}))
	t.Cleanup(server.Close)

	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	raw := server.URL + "/clip.mp4"
	if err := cache.fetch(t.Context(), raw); err == nil {
		t.Fatal("expected error from truncated upstream body")
	}
	key := keyOf(raw)
	if _, err := os.Stat(cache.pathOf(key)); !os.IsNotExist(err) {
		t.Fatalf("a broken body was stored as the whole object: %v", err)
	}
	waitFor(t, func() bool { return cache.running(cache.pathOf(key)) == nil })
	if have := readNote(cache.partOf(key)).Have; len(have) != 1 || have[0] != (span{0, 6}) {
		t.Fatalf("the part holds %v, want the 6 bytes that arrived", have)
	}

	broken.Store(false)
	mu.Lock()
	asked = nil
	mu.Unlock()
	if _, _, got := get(t, cache.ProxyURL(raw)); string(got) != full {
		t.Fatalf("read %q, want %q", got, full)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 1 || !strings.HasPrefix(asked[0], "bytes=6-") {
		t.Fatalf("upstream was asked for %q, want the rest alone", asked)
	}
}

func TestDefaultClientAndServerTimeouts(t *testing.T) {
	cache := newCache(t, t.TempDir(), Options{})
	if cache.client.Timeout != 0 {
		t.Fatalf("default client.Timeout = %v, want 0 so long videos do not abort", cache.client.Timeout)
	}
	tr, ok := cache.client.Transport.(*http.Transport)
	if !ok || tr.ResponseHeaderTimeout <= 0 {
		t.Fatalf("default transport missing ResponseHeaderTimeout: %#v", cache.client.Transport)
	}
	if cache.server.ReadHeaderTimeout <= 0 {
		t.Fatalf("server.ReadHeaderTimeout = %v, want > 0", cache.server.ReadHeaderTimeout)
	}
}

func readRange(t *testing.T, rawURL, rangeHeader string) []byte {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Range", rangeHeader)
	resp, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusOK {
		t.Fatalf("range read: %d", resp.StatusCode)
	}
	return body
}

func waitFor(t *testing.T, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if done() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for the prefetch")
}

// A whole-file response must stream its leading bytes to the player immediately,
// without waiting for the rest of the upstream body to arrive.
func TestProxyStreamsFirstBytesBeforeDownloadFinishes(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", "16")
		_, _ = w.Write([]byte("HEAD1234"))
		w.(http.Flusher).Flush()
		<-release
		_, _ = w.Write([]byte("TAIL5678"))
	}))
	t.Cleanup(server.Close)

	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	proxy := cache.ProxyURL(server.URL + "/video.mp4")

	resp, err := http.Get(proxy)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	first := make([]byte, 8)
	done := make(chan error, 1)
	go func() {
		_, rerr := io.ReadFull(resp.Body, first)
		done <- rerr
	}()
	select {
	case rerr := <-done:
		if rerr != nil {
			t.Fatalf("read leading bytes: %v", rerr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("proxy blocked leading bytes until upstream finished")
	}
	if string(first) != "HEAD1234" {
		t.Fatalf("leading bytes = %q, want HEAD1234", first)
	}

	// Concurrent tail range (like an MP4 moov atom read) must not block behind
	// the ongoing whole-file stream either.
	unblock()
	rest, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(rest) != "TAIL5678" {
		t.Fatalf("trailing bytes = %q, want TAIL5678", rest)
	}
}

func TestProxyTailRangeNotBlockedByWholeStream(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)

	data := []byte("0123456789ABCDEF")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rng := r.Header.Get("Range"); rng != "" {
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data[:4])
		w.(http.Flusher).Flush()
		<-release
		_, _ = w.Write(data[4:])
	}))
	t.Cleanup(server.Close)

	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	proxy := cache.ProxyURL(server.URL + "/film.mp4")

	resp, err := http.Get(proxy)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 4)
	if _, err := io.ReadFull(resp.Body, buf); err != nil {
		t.Fatal(err)
	}

	tailCh := make(chan []byte, 1)
	go func() {
		tailCh <- readRange(t, proxy, "bytes=12-15")
	}()
	select {
	case got := <-tailCh:
		if string(got) != "CDEF" {
			t.Fatalf("tail range = %q, want CDEF", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("tail range blocked behind whole-file stream")
	}
	unblock()
	_, _ = io.Copy(io.Discard, resp.Body)
}

func TestFailLogsUpstreamHostWithoutSignedQuery(t *testing.T) {
	cache := newCache(t, t.TempDir(), Options{})
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })

	const raw = "https://cdn.example.com/video.mp4?verify=SECRET_TOKEN"
	rec := httptest.NewRecorder()
	cache.fail(rec, raw, &url.Error{Op: "Get", URL: raw, Err: errors.New("dial timeout")})

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	logged := buf.String()
	for _, want := range []string{"videocache_upstream_failed", "host=cdn.example.com", "dial timeout"} {
		if !strings.Contains(logged, want) {
			t.Errorf("log %q missing %q", logged, want)
		}
	}
	if strings.Contains(logged, "SECRET_TOKEN") || strings.Contains(rec.Body.String(), "SECRET_TOKEN") {
		t.Fatalf("signed query leaked: log=%q body=%q", logged, rec.Body.String())
	}
}
