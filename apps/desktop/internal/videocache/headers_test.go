package videocache

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// signedOrigin serves media only to a request that carries the Referer a signed
// CDN demands, and remembers what every request arrived with. It is the
// upstream that makes a cache without the player's headers useless: it answers
// 403, and the proxy turns that into a bad gateway.
type signedOrigin struct {
	routes  map[string][]byte
	referer string

	mu    sync.Mutex
	asked map[string][]http.Header
}

func newSignedOrigin(t *testing.T, referer string, routes map[string][]byte) (*httptest.Server, *signedOrigin) {
	t.Helper()
	origin := &signedOrigin{routes: routes, referer: referer, asked: map[string][]http.Header{}}
	server := httptest.NewServer(origin)
	t.Cleanup(server.Close)
	return server, origin
}

func (o *signedOrigin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	o.mu.Lock()
	o.asked[r.URL.Path] = append(o.asked[r.URL.Path], r.Header.Clone())
	o.mu.Unlock()
	if o.referer != "" && r.Header.Get("Referer") != o.referer {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	body, ok := o.routes[r.URL.Path]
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

// last reads what the most recent request for path carried.
func (o *signedOrigin) last(path string) http.Header {
	o.mu.Lock()
	defer o.mu.Unlock()
	asked := o.asked[path]
	if len(asked) == 0 {
		return nil
	}
	return asked[len(asked)-1]
}

// fetched reports how many times path was asked for, size probes aside.
func (o *signedOrigin) fetched(path string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	count := 0
	for _, header := range o.asked[path] {
		if header.Get("Range") == "bytes=0-0" {
			continue
		}
		count++
	}
	return count
}

// A signed CDN answers a request that arrives without the Referer with a 403,
// so the cache has to fetch with what the source resolved the address with.
func TestProxyFetchesWithTheHeadersTheSourceGave(t *testing.T) {
	const referer = "https://signed.test/watch"
	server, origin := newSignedOrigin(t, referer, map[string][]byte{"/movie.mp4": []byte("0123456789abc")})
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})

	proxy := cache.ProxyURLWithHeaders(server.URL+"/movie.mp4", map[string]string{
		"Referer":    referer,
		"User-Agent": "SignedProbe/1.0",
	})
	status, _, body := get(t, proxy)
	if status != http.StatusOK || string(body) != "0123456789abc" {
		t.Fatalf("read: %d %q", status, body)
	}
	if got := origin.last("/movie.mp4").Get("Referer"); got != referer {
		t.Fatalf("Referer = %q, want the source's", got)
	}
	if got := origin.last("/movie.mp4").Get("User-Agent"); got != "SignedProbe/1.0" {
		t.Fatalf("User-Agent = %q, want the source's", got)
	}
}

// The same address without the headers is refused, which is the failure the
// headers exist to avoid and the reason the player must pass them on.
func TestProxyWithoutTheHeadersIsRefused(t *testing.T) {
	server, _ := newSignedOrigin(t, "https://signed.test/watch", map[string][]byte{"/movie.mp4": []byte("0123456789abc")})
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})

	status, _, _ := get(t, cache.ProxyURL(server.URL+"/movie.mp4"))
	if status != http.StatusBadGateway {
		t.Fatalf("status = %d, want the upstream refusal reported", status)
	}
}

// An address registered without headers is still fetched as a client rather
// than as an anonymous request: an empty User-Agent is not what a player sends.
func TestProxySendsItsOwnUserAgentWhenNoneWasGiven(t *testing.T) {
	server, origin := newSignedOrigin(t, "", map[string][]byte{"/movie.mp4": []byte("0123456789abc")})
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})

	if status, _, _ := get(t, cache.ProxyURL(server.URL+"/movie.mp4")); status != http.StatusOK {
		t.Fatalf("read: %d", status)
	}
	if got := origin.last("/movie.mp4").Get("User-Agent"); got != defaultUserAgent {
		t.Fatalf("User-Agent = %q, want the cache's own", got)
	}
}

// A rewritten playlist is the only place the player ever learns of its
// variants, segments and keys, and the player asks the proxy for them without a
// header of its own. The headers of the playlist therefore have to reach every
// reference it names, or the episode plays its first seconds and stops.
func TestRewrittenPlaylistHandsItsHeadersToVariantsSegmentsAndKeys(t *testing.T) {
	const referer = "https://signed.test/watch"
	server, origin := newSignedOrigin(t, referer, map[string][]byte{
		"/master.m3u8": []byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000\nv/index.m3u8\n"),
		"/v/index.m3u8": []byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:4\n" +
			"#EXT-X-KEY:METHOD=AES-128,URI=\"../key.bin\"\n#EXTINF:4,\nseg0.ts\n#EXT-X-ENDLIST\n"),
		"/v/seg0.ts": []byte("SEG0"),
		"/key.bin":   []byte("KEYKEYKEYKEYKEYK"),
	})
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})

	status, _, body := get(t, cache.ProxyURLWithHeaders(server.URL+"/master.m3u8", map[string]string{"Referer": referer}))
	if status != http.StatusOK {
		t.Fatalf("master: %d", status)
	}
	variant := firstURILine(string(body))
	if !strings.Contains(variant, "/media?") || !strings.Contains(variant, "u=") {
		t.Fatalf("variant line = %q, want a proxy address", variant)
	}

	status, _, body = get(t, variant)
	if status != http.StatusOK {
		t.Fatalf("variant: %d, want the inherited Referer to be accepted", status)
	}
	text := string(body)
	segment := proxyLineWith(text, "seg0.ts")
	key := proxyAttrWith(text, "key.bin")
	if segment == "" || key == "" {
		t.Fatalf("playlist not rewritten: %q", text)
	}

	if status, _, seg := get(t, segment); status != http.StatusOK || string(seg) != "SEG0" {
		t.Fatalf("segment: %d %q", status, seg)
	}
	if status, _, material := get(t, key); status != http.StatusOK || string(material) != "KEYKEYKEYKEYKEYK" {
		t.Fatalf("key: %d %q", status, material)
	}
	for _, path := range []string{"/v/index.m3u8", "/v/seg0.ts", "/key.bin"} {
		if got := origin.last(path).Get("Referer"); got != referer {
			t.Fatalf("%s Referer = %q, want the playlist's", path, got)
		}
	}
}

// A reference the source already named keeps its own headers: a variant on
// another host may want a Referer of its own, and only the source knows.
func TestAPlaylistReferenceKeepsItsOwnHeaders(t *testing.T) {
	const playlistReferer = "https://signed.test/watch"
	const segmentReferer = "https://cdn.test/watch"
	server, origin := newSignedOrigin(t, "", map[string][]byte{
		"/v/index.m3u8": []byte("#EXTM3U\n#EXTINF:4,\nseg0.ts\n#EXT-X-ENDLIST\n"),
		"/v/seg0.ts":    []byte("SEG0"),
	})
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	// The segment is registered first with its own Referer, the way a source
	// that resolves a segment address itself would.
	cache.ProxyURLWithHeaders(server.URL+"/v/seg0.ts", map[string]string{"Referer": segmentReferer})

	_, _, body := get(t, cache.ProxyURLWithHeaders(server.URL+"/v/index.m3u8", map[string]string{"Referer": playlistReferer}))
	segment := proxyLineWith(string(body), "seg0.ts")
	if segment == "" {
		t.Fatalf("segment not rewritten: %q", body)
	}
	if status, _, seg := get(t, segment); status != http.StatusOK || string(seg) != "SEG0" {
		t.Fatalf("segment: %d %q", status, seg)
	}
	if got := origin.last("/v/seg0.ts").Get("Referer"); got != segmentReferer {
		t.Fatalf("segment Referer = %q, want the one the source gave it", got)
	}
}

// Warming an episode ahead of the viewer has to fetch the same way the playback
// would: a warm-up that arrives without the Referer stores nothing, and the
// viewer then waits on the very segment that was supposed to be ready.
func TestPrefetchWarmsWithTheHeadersTheSourceGave(t *testing.T) {
	const referer = "https://signed.test/watch"
	server, origin := newSignedOrigin(t, referer, map[string][]byte{
		"/v/index.m3u8": []byte("#EXTM3U\n#EXT-X-TARGETDURATION:4\n" +
			"#EXTINF:4,\nseg0.ts\n#EXTINF:4,\nseg1.ts\n#EXT-X-ENDLIST\n"),
		"/v/seg0.ts": []byte("SEG0"),
		"/v/seg1.ts": []byte("SEG1"),
	})
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	cache.PrefetchWithHeaders(server.URL+"/v/index.m3u8", map[string]string{"Referer": referer})
	waitFor(t, func() bool { return origin.fetched("/v/seg1.ts") == 1 })

	for _, path := range []string{"/v/index.m3u8", "/v/seg0.ts", "/v/seg1.ts"} {
		if got := origin.last(path).Get("Referer"); got != referer {
			t.Fatalf("%s warmed with Referer %q, want the source's", path, got)
		}
	}
}

// A prefetch of an address that refuses the headers stores nothing, and the
// viewer's own read then fails too rather than serving a half-warm episode.
func TestPrefetchOfARefusedAddressStoresNothing(t *testing.T) {
	server, origin := newSignedOrigin(t, "https://signed.test/watch", map[string][]byte{
		"/v/index.m3u8": []byte("#EXTM3U\n#EXTINF:4,\nseg0.ts\n#EXT-X-ENDLIST\n"),
		"/v/seg0.ts":    []byte("SEG0"),
	})
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	cache.PrefetchWithHeaders(server.URL+"/v/index.m3u8", map[string]string{"Referer": "https://wrong.test/"})
	// The refusal is a 403, so nothing is stored and no segment is asked for.
	time.Sleep(100 * time.Millisecond)
	if got := origin.fetched("/v/seg0.ts"); got != 0 {
		t.Fatalf("a refused playlist warmed %d segments", got)
	}
	if status, _, _ := get(t, cache.ProxyURLWithHeaders(server.URL+"/v/index.m3u8", map[string]string{"Referer": "https://wrong.test/"})); status != http.StatusBadGateway {
		t.Fatalf("status = %d, want the refusal reported", status)
	}
}

func TestCacheBoundsStoredHeaders(t *testing.T) {
	cache := newCache(t, t.TempDir(), Options{})
	cache.maxHeaders = 2

	cache.remember("https://cdn.test/1.mp4", map[string]string{"Referer": "https://a.test"})
	cache.remember("https://cdn.test/2.mp4", map[string]string{"Referer": "https://b.test"})
	cache.remember("https://cdn.test/3.mp4", map[string]string{"Referer": "https://c.test"})

	if got := cache.headersFor("https://cdn.test/1.mp4"); got != nil {
		t.Fatalf("oldest entry should be evicted, got %v", got)
	}
	if got := cache.headersFor("https://cdn.test/2.mp4"); got["Referer"] != "https://b.test" {
		t.Fatalf("second entry = %v", got)
	}
	if got := cache.headersFor("https://cdn.test/3.mp4"); got["Referer"] != "https://c.test" {
		t.Fatalf("third entry = %v", got)
	}
}

// proxyLineWith finds the rewritten proxy address of the playlist line that
// names name.
func proxyLineWith(playlist, name string) string {
	for _, line := range strings.Split(playlist, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if unescaped, err := url.QueryUnescape(trimmed); err == nil && strings.Contains(unescaped, name) {
			return trimmed
		}
	}
	return ""
}

// proxyAttrWith finds the rewritten proxy address of a URI="..." attribute that
// names name.
func proxyAttrWith(playlist, name string) string {
	for _, match := range uriAttr.FindAllStringSubmatch(playlist, -1) {
		if len(match) < 2 {
			continue
		}
		if unescaped, err := url.QueryUnescape(match[1]); err == nil && strings.Contains(unescaped, name) {
			return match[1]
		}
	}
	return ""
}
