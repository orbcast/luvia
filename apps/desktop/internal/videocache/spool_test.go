package videocache

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// film is an upstream that serves ranges and can be made to hold its answers.
type film struct {
	data []byte
	mu   sync.Mutex
	asks []string
	sent int64
	// pace is a pause after every piece of 64 KiB.
	pace time.Duration
}

func (f *film) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.asks = append(f.asks, r.Header.Get("Range"))
	pace := f.pace
	f.mu.Unlock()
	from, to := int64(0), int64(len(f.data))-1
	code := http.StatusOK
	if n, _ := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &from, &to); n > 0 {
		to = min(to, int64(len(f.data))-1)
		code = http.StatusPartialContent
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, len(f.data)))
	}
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Content-Length", fmt.Sprint(to-from+1))
	w.WriteHeader(code)
	for at := from; at <= to; {
		n, err := w.Write(f.data[at:min(at+64<<10, to+1)])
		if err != nil {
			return
		}
		at += int64(n)
		f.mu.Lock()
		f.sent += int64(n)
		f.mu.Unlock()
		if pace > 0 {
			w.(http.Flusher).Flush()
			select {
			case <-time.After(pace):
			case <-r.Context().Done():
				return
			}
		}
	}
}

func (f *film) asked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.asks...)
}

func newFilm(t *testing.T, size int, pace time.Duration) (*film, *httptest.Server) {
	t.Helper()
	data := make([]byte, size)
	for i := 0; i+4 <= size; i += 4 {
		binary.LittleEndian.PutUint32(data[i:], uint32(i))
	}
	f := &film{data: data, pace: pace}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	return f, server
}

func TestSpans(t *testing.T) {
	var s spans
	s = s.with(10, 20).with(30, 40).with(0, 5)
	if fmt.Sprint(s) != "[{0 5} {10 20} {30 40}]" {
		t.Fatalf("runs = %v", s)
	}
	if got := s.with(20, 30); fmt.Sprint(got) != "[{0 5} {10 40}]" {
		t.Fatalf("filling a gap gives %v", got)
	}
	if got := s.with(3, 35); fmt.Sprint(got) != "[{0 40}]" {
		t.Fatalf("covering several gives %v", got)
	}
	if got := s.with(7, 7); fmt.Sprint(got) != fmt.Sprint(s) {
		t.Fatalf("an empty run changed %v to %v", s, got)
	}
	if s.until(12) != 20 || s.until(20) != 20 || s.until(7) != 7 {
		t.Fatalf("until: %d %d %d", s.until(12), s.until(20), s.until(7))
	}
	if next, ok := s.after(12); !ok || next != 30 {
		t.Fatalf("after 12 comes %d %v", next, ok)
	}
	if _, ok := s.after(30); ok || s.total() != 25 {
		t.Fatalf("total %d", s.total())
	}
}

// Two readers of the same bytes cost one download.
func TestReadersShareOneDownload(t *testing.T) {
	f, server := newFilm(t, 1<<20, 5*time.Millisecond)
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	proxy := cache.ProxyURL(server.URL + "/film.mp4")
	var wait sync.WaitGroup
	for range 4 {
		wait.Go(func() {
			if got := readRange(t, proxy, "bytes=0-"); !bytes.Equal(got, f.data) {
				t.Errorf("a reader got %d other bytes", len(got))
			}
		})
	}
	wait.Wait()
	if asks := f.asked(); len(asks) != 1 {
		t.Fatalf("upstream was asked %d times: %v", len(asks), asks)
	}
}

// A jump into a large film is answered from there, without what lies between,
// and going back reads what was stored.
func TestAJumpFetchesFromThereAndKeepsWhatWasRead(t *testing.T) {
	const size = 160 << 20
	f, server := newFilm(t, size, time.Millisecond)
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	proxy := cache.ProxyURL(server.URL + "/film.mp4")

	head := readRange(t, proxy, "bytes=0-1048575")
	if !bytes.Equal(head, f.data[:1<<20]) {
		t.Fatal("the beginning is wrong")
	}
	const far = 120 << 20
	began := time.Now()
	if got := readRange(t, proxy, fmt.Sprintf("bytes=%d-%d", far, far+99999)); !bytes.Equal(got, f.data[far:far+100000]) {
		t.Fatal("the jump read other bytes")
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Fatalf("the jump took %v", took)
	}
	asked := false
	for _, ask := range f.asked() {
		asked = asked || strings.HasPrefix(ask, fmt.Sprintf("bytes=%d-", far))
	}
	if !asked {
		t.Fatalf("no request began at the jump: %v", f.asked())
	}

	waitFor(t, func() bool { return cache.running(cache.pathOf(keyOf(server.URL+"/film.mp4"))) == nil })
	before := len(f.asked())
	if got := readRange(t, proxy, "bytes=1000-200000"); !bytes.Equal(got, f.data[1000:200001]) {
		t.Fatal("going back read other bytes")
	}
	for _, ask := range f.asked()[before:] {
		var from int64
		if _, _ = fmt.Sscanf(ask, "bytes=%d-", &from); from < 200000 {
			t.Fatalf("stored bytes were fetched again: %q", ask)
		}
	}
}

// What a film's part holds is known to the next launch, holes and all.
func TestAPartWithHolesOutlivesTheProcess(t *testing.T) {
	const size = 64 << 20
	f, server := newFilm(t, size, 0)
	dir := t.TempDir()
	raw := server.URL + "/film.mp4"
	first := newCache(t, dir, Options{Client: server.Client()})
	readRange(t, first.ProxyURL(raw), "bytes=0-99999")
	readRange(t, first.ProxyURL(raw), "bytes=50000000-50099999")
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	note := readNote(first.partOf(keyOf(raw)))
	if note.Size != size || note.Have.until(0) < 100000 || note.Have.until(50000000) < 50100000 {
		t.Fatalf("the note says %+v", note)
	}
	server.Close()

	second := newCache(t, dir, Options{Client: server.Client()})
	if second.total != note.Have.total() {
		t.Fatalf("the next launch counts %d bytes, want %d", second.total, note.Have.total())
	}
	for _, from := range []int{0, 50000000} {
		got := readRange(t, second.ProxyURL(raw), fmt.Sprintf("bytes=%d-%d", from, from+99999))
		if !bytes.Equal(got, f.data[from:from+100000]) {
			t.Fatalf("the bytes at %d are wrong after a restart", from)
		}
	}
}

// A film being read is fetched ahead of its reader, but not to its end.
func TestALargeFilmIsFetchedOnlySoFarAhead(t *testing.T) {
	f, server := newFilm(t, 200<<20, 0)
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	response, err := http.Get(cache.ProxyURL(server.URL + "/film.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if _, err := io.ReadFull(response.Body, make([]byte, 1<<20)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(700 * time.Millisecond)
	f.mu.Lock()
	sent := f.sent
	f.mu.Unlock()
	if sent < 16<<20 || sent > aheadBytes+(lanes+4)*chunkBytes {
		t.Fatalf("%d MiB were fetched ahead: %v", sent>>20, f.asked())
	}
}

func segments(n int) (map[string][]byte, string) {
	routes := map[string][]byte{}
	list := "#EXTM3U\n#EXT-X-TARGETDURATION:5\n"
	for i := range n {
		list += fmt.Sprintf("#EXTINF:5.0,\nseg%d.ts\n", i)
		routes[fmt.Sprintf("/v/seg%d.ts", i)] = fmt.Appendf(nil, "SEGMENT%d", i)
	}
	routes["/v/index.m3u8"] = []byte(list + "#EXT-X-ENDLIST\n")
	return routes, "/v/index.m3u8"
}

// Reading a segment has the ones after it fetched, and a jump moves that along.
func TestSegmentsAreFetchedAheadOfTheReader(t *testing.T) {
	routes, list := segments(60)
	server, origin := newMediaServer(t, routes)
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	get(t, cache.ProxyURL(server.URL+list))
	get(t, cache.ProxyURL(server.URL+"/v/seg3.ts"))
	waitFor(t, func() bool { return origin.count(fmt.Sprintf("/v/seg%d.ts", 3+segmentsAhead)) == 1 })
	get(t, cache.ProxyURL(server.URL+"/v/seg40.ts"))
	waitFor(t, func() bool { return origin.count(fmt.Sprintf("/v/seg%d.ts", 40+segmentsAhead)) == 1 })
	time.Sleep(50 * time.Millisecond)
	for i := range 60 {
		want := 0
		if i >= 3 && i <= 3+segmentsAhead || i >= 40 && i <= 40+segmentsAhead {
			want = 1
		}
		if got := origin.count(fmt.Sprintf("/v/seg%d.ts", i)); got != want {
			t.Errorf("segment %d was fetched %d times, want %d", i, got, want)
		}
	}
}

// Preparing a playback fetches the segment it resumes in, not the first one.
func TestPrepareFetchesWhereThePlaybackBegins(t *testing.T) {
	routes, list := segments(60)
	routes["/master.m3u8"] = []byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nv/index.m3u8\n")
	server, origin := newMediaServer(t, routes)
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	cache.Prepare(server.URL+"/master.m3u8", nil, 101*time.Second)
	waitFor(t, func() bool { return origin.count("/v/seg20.ts") == 1 && origin.count("/v/seg21.ts") == 1 })
	if n := origin.count("/v/seg0.ts"); n != 0 {
		t.Fatalf("the first segment was fetched %d times", n)
	}
	get(t, cache.ProxyURL(server.URL+"/master.m3u8"))
	get(t, cache.ProxyURL(server.URL+list))
	get(t, cache.ProxyURL(server.URL+"/v/seg20.ts"))
	for _, path := range []string{"/master.m3u8", list, "/v/seg20.ts"} {
		if origin.count(path) != 1 {
			t.Errorf("%s was fetched %d times", path, origin.count(path))
		}
	}
}

// A film with its index at the end has that fetched along with its beginning.
func TestPrepareFetchesAnIndexAtTheEnd(t *testing.T) {
	const size, index = 60 << 20, 55 << 20
	f, server := newFilm(t, size, 0)
	binary.BigEndian.PutUint32(f.data, 32)
	copy(f.data[4:], "ftypisom")
	binary.BigEndian.PutUint32(f.data[32:], index-32)
	copy(f.data[36:], "mdat")
	binary.BigEndian.PutUint32(f.data[index:], size-index)
	copy(f.data[index+4:], "moov")
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	raw := server.URL + "/film.mp4"
	cache.Prepare(raw, nil, 0)
	part := cache.partOf(keyOf(raw))
	waitFor(t, func() bool {
		if s := cache.running(part); s != nil {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.have.until(index) >= index+tailBytes
		}
		return readNote(part).Have.until(index) >= index+tailBytes
	})
}

// What a probe brought is what the playback begins on.
func TestAProbeIsTheBeginningOfThePlayback(t *testing.T) {
	f, server := newFilm(t, 1<<20, 0)
	copy(f.data[4:], "ftypisom")
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	raw := server.URL + "/film.mp4"
	var kind string
	if !cache.Probe(t.Context(), raw, nil, func(k string, head []byte) bool {
		kind = k
		return len(head) == headBytes
	}) {
		t.Fatal("a film did not pass")
	}
	if kind != "video/mp4" {
		t.Fatalf("the probe calls it %q", kind)
	}
	if got := readRange(t, cache.ProxyURL(raw), "bytes=0-"); !bytes.Equal(got, f.data) {
		t.Fatal("the playback read other bytes")
	}
	if asks := f.asked(); len(asks) != 1 {
		t.Fatalf("upstream was asked %d times: %v", len(asks), asks)
	}

	bad := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(bad.Close)
	if cache.Probe(t.Context(), bad.URL+"/film.mp4", nil, func(string, []byte) bool { return true }) {
		t.Fatal("a missing film passed")
	}
	waitFor(t, func() bool {
		_, err := os.Stat(cache.partOf(keyOf(bad.URL + "/film.mp4")))
		return os.IsNotExist(err)
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if cache.Probe(ctx, server.URL+"/other.mp4", nil, func(string, []byte) bool { return true }) {
		t.Fatal("a probe nobody waits for passed")
	}
}

// A segment somebody waits on over a slow connection comes over several.
func TestASlowSegmentIsSharedAmongConnections(t *testing.T) {
	const size, pace = 2 << 20, 60 * time.Millisecond // two seconds over one
	f, server := newFilm(t, size, pace)
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	began := time.Now()
	_, _, got := get(t, cache.ProxyURL(server.URL+"/seg.ts"))
	took := time.Since(began)
	if !bytes.Equal(got, f.data) {
		t.Fatal("the segment came back changed")
	}
	if took > 1400*time.Millisecond {
		t.Fatalf("it took %v over %v", took, f.asked())
	}
	if n := len(f.asked()); n < 3 || n > 12 {
		t.Fatalf("it took %d requests: %v", n, f.asked())
	}

	// One fetched ahead of need keeps to its own.
	if err := cache.fetch(t.Context(), server.URL+"/ahead.ts"); err != nil {
		t.Fatal(err)
	}
	if n := len(f.asked()); n > 13 {
		t.Fatalf("a fetch ahead took %d requests", n-3)
	}
}

// A slow first chunk splits at most once instead of cascading into extra
// concurrent requests that compete with the initial range.
func TestSlowChunkSplitsOnlyOnce(t *testing.T) {
	f, server := newFilm(t, 20<<20, 40*time.Millisecond)
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	raw := server.URL + "/film.mp4"

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cache.ProxyURL(raw), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if _, err := io.ReadFull(resp.Body, make([]byte, 512<<10)); err != nil {
		t.Fatal(err)
	}
	cancel()
	cache.Cancel(raw)
	if asks := f.asked(); len(asks) > 1+helpers {
		t.Fatalf("first chunk cascaded to %d requests (max %d): %v", len(asks), 1+helpers, asks)
	}
}

// Once a chunk has been split, its helper pulls must not split again and plan
// must not jump past the first chunk while a split pull still blocks the reader.
func TestSplitChildrenDoNotCascadeAndPlanWaitsForHole(t *testing.T) {
	const size = 20 << 20
	data := make([]byte, size)
	for i := 0; i+4 <= size; i += 4 {
		binary.LittleEndian.PutUint32(data[i:], uint32(i))
	}
	var mu sync.Mutex
	var asks []string
	var child1From int64 = -1
	release := make(chan struct{})
	child1Ready := make(chan struct{})
	var readyOnce sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rng := r.Header.Get("Range")
		mu.Lock()
		asks = append(asks, rng)
		var from, to int64 = 0, size - 1
		code := http.StatusOK
		if n, _ := fmt.Sscanf(rng, "bytes=%d-%d", &from, &to); n > 0 {
			to = min(to, size-1)
			code = http.StatusPartialContent
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, size))
		}
		if from > 0 && from < 2<<20 && child1From < 0 {
			child1From = from
		}
		isChild1 := from == child1From && from > 0
		mu.Unlock()
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", fmt.Sprint(to-from+1))
		w.WriteHeader(code)
		for at := from; at <= to; {
			n, err := w.Write(data[at:min(at+64<<10, to+1)])
			if err != nil {
				return
			}
			at += int64(n)
			w.(http.Flusher).Flush()
			if from == 0 {
				// Slow enough to trigger split() on the initial chunk.
				select {
				case <-time.After(40 * time.Millisecond):
				case <-r.Context().Done():
					return
				}
			}
			if isChild1 && at-from >= 512<<10 {
				// Hold child1 open after exceeding both splitTrust and leadBytes.
				readyOnce.Do(func() { close(child1Ready) })
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
			}
		}
	}))
	t.Cleanup(server.Close)

	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	raw := server.URL + "/film.mp4"
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cache.ProxyURL(raw), nil)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
	}()

	select {
	case <-child1Ready:
	case <-time.After(5 * time.Second):
		t.Fatal("child1 did not reach 512 KiB")
	}
	// Give split()/plan() ample time to misbehave while child1 blocks the reader.
	time.Sleep(600 * time.Millisecond)

	mu.Lock()
	got := append([]string(nil), asks...)
	mu.Unlock()
	if len(got) != 1+helpers {
		t.Fatalf("expected exactly %d requests while split hole is open, got %d: %v", 1+helpers, len(got), got)
	}
	for _, ask := range got {
		var from int64
		if _, err := fmt.Sscanf(ask, "bytes=%d-", &from); err == nil && from >= chunkBytes {
			t.Fatalf("plan jumped ahead to %q while split hole was still open: %v", ask, got)
		}
	}
	close(release)
	cancel()
	cache.Cancel(raw)
}

// Cancelling a playback stops background transfers that were kept alive for it,
// while leaving any bytes already fetched on disk.
func TestCancelStopsKeptPlaybackPullsAndKeepsPartialBytes(t *testing.T) {
	f, server := newFilm(t, 40<<20, 40*time.Millisecond)
	cache := newCache(t, t.TempDir(), Options{Client: server.Client()})
	raw := server.URL + "/film.mp4"

	ctx, cancel := context.WithCancel(t.Context())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cache.ProxyURL(raw), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=0-524287")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(resp.Body, make([]byte, 128<<10)); err != nil {
		resp.Body.Close()
		t.Fatal(err)
	}
	cancel()
	resp.Body.Close()

	part := cache.partOf(keyOf(raw))
	waitFor(t, func() bool {
		s := cache.running(part)
		if s == nil {
			return true
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.readers) == 0
	})
	cache.Cancel(raw)
	waitFor(t, func() bool { return cache.running(part) == nil })

	f.mu.Lock()
	afterCancel := f.sent
	f.mu.Unlock()
	time.Sleep(150 * time.Millisecond)
	f.mu.Lock()
	later := f.sent
	f.mu.Unlock()
	if later > afterCancel+256<<10 {
		t.Fatalf("cancelled playback kept downloading: sent %d -> %d", afterCancel, later)
	}
	if note := readNote(part); note.Have.total() == 0 {
		t.Fatalf("expected downloaded prefix to remain on disk after Cancel, got %+v", note)
	}
}
