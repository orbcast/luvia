// Package videocache serves remote video through a local HTTP proxy backed by a
// bounded disk cache. A repeated watch is answered from disk instead of the
// network, and an HLS playlist is rewritten so its variant, segment and key
// URIs also travel through the proxy and are cached the same way.
//
// The player opens the proxy URL; the proxy is transparent at the HTTP level,
// so mp4 and HLS both work without parsing media. Only the bytes a playback asks
// for are fetched, and a partial object is kept as a growing prefix that later
// ranges are cut from. An object larger than the whole cache budget is passed
// straight through, the player's own request and all. Prefetch warms a playlist
// the viewer is likely to open next, out of a share of the budget the playback
// itself never has to give up.
package videocache

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultMaxBytes  int64 = 2 << 30 // 2 GiB on disk
	defaultUserAgent       = "Luvia/1.0 (+videocache)"
)

// prefetchSegments is how many leading entries of a playlist a prefetch warms.
// An episode opens on its first seconds, so a few segments cover the gap between
// the viewer choosing it and the player asking for its first bytes.
const prefetchSegments = 3

// prefetchHops is how deep a prefetch follows playlists: a master playlist
// names variants, and a variant names the segments that are worth warming.
const prefetchHops = 2

// playlistLimit bounds how much of a prefetched object is read for parsing.
const playlistLimit = 1 << 20

// prefetchShare is the fraction of the byte budget the bytes written ahead of
// need may occupy. Warming is a guess about what comes next; it must never take
// the room a playback needs for what the viewer is actually watching.
const prefetchShare = 4

// playlistTag opens every HLS playlist.
var playlistTag = []byte("#EXTM3U")

// errTooLarge reports an object bigger than MaxBytes; it is passed through
// without being cached.
var errTooLarge = errors.New("videocache: object exceeds the cache byte budget")

// playlistType is what a playlist is served as.
const playlistType = "application/vnd.apple.mpegurl"

// Options tune a Cache. The zero value of each field uses a default.
type Options struct {
	MaxBytes int64
	Client   *http.Client
	// AllowPrivate permits fetching loopback, private, and link-local addresses.
	// It defaults to false so the loopback proxy cannot be used to probe local
	// services; tests backed by httptest.Server opt in explicitly.
	AllowPrivate bool
}

// Cache is a loopback HTTP proxy over a bounded on-disk cache. Point a player at
// ProxyURL and call Close when the app quits.
type Cache struct {
	dir          string
	maxBytes     int64
	client       *http.Client
	allowPrivate bool
	lookupIP     func(context.Context, string) ([]net.IPAddr, error)
	proxyMu      sync.RWMutex
	proxyAddrs   map[string]struct{}

	listener net.Listener
	server   *http.Server
	baseURL  string
	token    string

	// ctx aborts the transfers a prefetch started when the cache closes.
	ctx    context.Context
	cancel context.CancelFunc

	mu    sync.Mutex
	total int64
	// shown is the transfer a wait reads a speed from, and shownSeq the place
	// of the transfer it came from in the order transfers began.
	shown    Transfer
	shownSeq uint64
	begun    uint64
	// now is the clock transfers are timed by. Tests move it to read a speed
	// without waiting on a network.
	now func() time.Time
	// strained is when eviction last found too little to drop, so that a
	// playback filling the budget by itself does not have it tried at every
	// chunk.
	strained time.Time

	// spoolMu guards spools, the objects being read or fetched, by key. Closing
	// one writes to disk, so mu, which the main thread takes, is another.
	spoolMu sync.Mutex
	spools  map[string]*spool
	// pulling counts the requests running upstream.
	pulling sync.WaitGroup

	// lists are the playlists served, by the key of each reference.
	listMu sync.Mutex
	lists  map[string]place

	// headerMu guards headers and headerOrder, which hold the request headers
	// each upstream object has to be fetched with. Bounded so a long binge
	// session across many HLS segments does not grow the map without limit.
	headerMu    sync.RWMutex
	headers     map[string]map[string]string
	headerOrder []string
	maxHeaders  int

	// unwatched holds the keys stored ahead of need and not read since. Those
	// bytes are evicted before anything a playback asked for, so scrubbing back
	// into what was just watched does not have to download it again.
	unwatched map[string]struct{}
}

// New opens the cache in dir and starts its loopback proxy.
func New(dir string, opts Options) (*Cache, error) {
	if dir == "" {
		return nil, errors.New("videocache: empty cache directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("videocache: %w", err)
	}
	token, err := randomToken()
	if err != nil {
		return nil, fmt.Errorf("videocache: token: %w", err)
	}
	c := &Cache{
		dir: dir, maxBytes: opts.MaxBytes,
		client: opts.Client, allowPrivate: opts.AllowPrivate,
		token: token, spools: map[string]*spool{}, lists: map[string]place{},
		unwatched: map[string]struct{}{}, headers: map[string]map[string]string{},
		maxHeaders: maxHeaderEntries, now: time.Now,
	}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	if c.maxBytes <= 0 {
		c.maxBytes = defaultMaxBytes
	}
	if c.client == nil {
		// Leave Client.Timeout unset so slow or large video bodies are not cut
		// off mid-stream; bound connection setup and header wait instead.
		dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
		c.client = &http.Client{
			Transport: &http.Transport{
				Proxy:                 c.wrapProxy(http.ProxyFromEnvironment),
				DialContext:           c.dialContext(dialer),
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: 30 * time.Second,
				IdleConnTimeout:       60 * time.Second,
				MaxIdleConnsPerHost:   8,
				ForceAttemptHTTP2:     true,
			},
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 10 {
					return http.ErrUseLastResponse
				}
				return c.checkTarget(req.URL)
			},
		}
	}
	c.total = c.scanSize()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("videocache: listen: %w", err)
	}
	c.listener = listener
	c.baseURL = "http://" + listener.Addr().String()
	mux := http.NewServeMux()
	mux.HandleFunc("/media", c.handle)
	c.server = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = c.server.Serve(listener) }()
	return c, nil
}

// ProxyURL returns the local proxy URL for an http(s) address, or the address
// unchanged when it is not a remote URL the proxy can fetch.
func (c *Cache) ProxyURL(raw string) string {
	return c.ProxyURLWithHeaders(raw, nil)
}

// ProxyURLWithHeaders returns the local proxy URL for an http(s) address and
// remembers the headers that address has to be fetched with. The player opens
// the returned address, so the cache is the only party that can carry a
// Referer to a CDN that requires one; an address registered without headers is
// fetched the way an anonymous request would be. The headers of a rewritten
// playlist are handed to every reference it names, so its variants, segments
// and keys inherit them.
func (c *Cache) ProxyURLWithHeaders(raw string, headers map[string]string) string {
	if c == nil || c.baseURL == "" {
		return raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return raw
	}
	c.remember(raw, headers)
	return c.proxyURLFor(raw)
}

func (c *Cache) proxyURLFor(raw string) string {
	return c.baseURL + "/media?t=" + c.token + "&u=" + url.QueryEscape(raw)
}

// maxHeaderEntries caps how many URL -> header mappings are retained in memory.
const maxHeaderEntries = 2048

// remember stores the headers raw is fetched with, if any.
func (c *Cache) remember(raw string, headers map[string]string) {
	c.storeHeaders(raw, headers, true)
}

// inherit hands the headers of a playlist to a reference it names, unless the
// source already said what that reference needs: a variant on another host may
// want a Referer of its own, and the source is the only party that knows.
func (c *Cache) inherit(raw string, headers map[string]string) {
	c.storeHeaders(raw, headers, false)
}

func (c *Cache) storeHeaders(raw string, headers map[string]string, overwrite bool) {
	if len(headers) == 0 {
		return
	}
	copied := make(map[string]string, len(headers))
	for name, value := range headers {
		if value != "" {
			copied[name] = value
		}
	}
	if len(copied) == 0 {
		return
	}
	c.headerMu.Lock()
	defer c.headerMu.Unlock()
	if _, known := c.headers[raw]; known {
		if overwrite {
			c.headers[raw] = copied
		}
		return
	}
	limit := c.maxHeaders
	if limit <= 0 {
		limit = maxHeaderEntries
	}
	for len(c.headers) >= limit && len(c.headerOrder) > 0 {
		oldest := c.headerOrder[0]
		c.headerOrder = c.headerOrder[1:]
		delete(c.headers, oldest)
	}
	c.headers[raw] = copied
	c.headerOrder = append(c.headerOrder, raw)
}

// headersFor is what a request for raw carries upstream. An object with none of
// its own inherits nothing: a CDN that needs a Referer needs it named by the
// source, and guessing one would send a header the site never sends.
func (c *Cache) headersFor(raw string) map[string]string {
	c.headerMu.RLock()
	defer c.headerMu.RUnlock()
	return c.headers[raw]
}

// setHeaders puts what raw has to be fetched with onto an upstream request. The
// cache's own User-Agent is the fallback, so an address registered without
// headers is still fetched as a client rather than as an anonymous one.
func (c *Cache) setHeaders(request *http.Request, raw string) {
	headers := c.headersFor(raw)
	if headers == nil {
		request.Header.Set("User-Agent", defaultUserAgent)
		request.Header.Set("Accept", "*/*")
		return
	}
	for name, value := range headers {
		if value == "" || strings.EqualFold(name, "Host") || strings.EqualFold(name, "Content-Length") {
			continue
		}
		request.Header.Set(name, value)
	}
	if request.Header.Get("User-Agent") == "" {
		request.Header.Set("User-Agent", defaultUserAgent)
	}
	if request.Header.Get("Accept") == "" {
		request.Header.Set("Accept", "*/*")
	}
}

// Close stops the proxy and abandons the prefetches still running.
func (c *Cache) Close() error {
	if c == nil || c.server == nil {
		return nil
	}
	c.cancel()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := c.server.Shutdown(ctx)
	c.pulling.Wait() // for the notes of what the parts hold
	return err
}

func (c *Cache) handle(w http.ResponseWriter, r *http.Request) {
	if !c.checkToken(r.URL.Query().Get("t")) {
		http.Error(w, "videocache: forbidden", http.StatusForbidden)
		return
	}
	raw := r.URL.Query().Get("u")
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		http.Error(w, "videocache: bad media url", http.StatusBadRequest)
		return
	}
	if err := c.checkTarget(parsed); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	path := c.pathOf(keyOf(raw))
	if info, statErr := os.Stat(path); statErr == nil && info.Size() > 0 {
		c.touch(path)
		c.follow(raw)
		c.serveFile(w, r, path, raw)
		return
	}
	start, end, ranged, present := requestedRange(r.Header.Get("Range"))
	if !ranged {
		c.passthrough(w, r, raw)
		return
	}
	s, err := c.spoolFor(raw)
	if err != nil {
		c.fail(w, raw, err)
		return
	}
	defer s.leave()
	c.watched(s.key)
	reading := s.enter(start, present, true)
	defer s.exit(reading)
	c.follow(raw)
	err = s.wait(r.Context(), func() bool { return s.opened })
	switch {
	case r.Context().Err() != nil:
		return
	case errors.Is(err, errTooLarge), errors.Is(err, errRange):
		c.passthrough(w, r, raw)
		return
	case err != nil:
		c.fail(w, raw, err)
		return
	}
	s.mu.Lock()
	list, size, kind := s.list, s.size, s.ctype
	s.mu.Unlock()
	if list {
		c.serveFile(w, r, path, raw)
		return
	}
	c.serveSpool(w, r, s, reading, start, end, size, kind, present)
}

// serveSpool answers from an object still arriving, each byte as soon as it is
// there.
func (c *Cache) serveSpool(w http.ResponseWriter, r *http.Request, s *spool, reading *reader, start, end, size int64, kind string, present bool) {
	if size >= 0 {
		if start >= size && size > 0 {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
			http.Error(w, "videocache: range beyond the object", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		if end < 0 || end >= size {
			end = size - 1
		}
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	}
	w.Header().Set("Content-Type", kind)
	if present && size >= 0 {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
		w.WriteHeader(http.StatusPartialContent)
	}
	if r.Method == http.MethodHead {
		return
	}
	flusher, _ := w.(http.Flusher)
	buf := make([]byte, 256<<10)
	for at := start; end < 0 || at <= end; {
		err := s.wait(r.Context(), func() bool { return s.done || s.have.until(at) > at })
		if err != nil {
			// The answer has begun: breaking it off is how the player hears.
			if r.Context().Err() == nil {
				log.Printf("videocache_read_broken key=%s at=%d err=%v", s.key[:12], at, err)
			}
			panic(http.ErrAbortHandler)
		}
		want := buf
		if end >= 0 {
			want = buf[:min(int64(len(buf)), end-at+1)]
		}
		n, err := s.readAt(want, at)
		if err != nil || n == 0 {
			return // the end of an object that never told its size
		}
		if _, err := w.Write(want[:n]); err != nil {
			return
		}
		if flusher != nil {
			flusher.Flush()
		}
		at += int64(n)
		s.mu.Lock()
		reading.pos = at
		if s.large() {
			s.plan(true)
		}
		s.mu.Unlock()
	}
}

func (c *Cache) fail(w http.ResponseWriter, raw string, err error) {
	host := ""
	if parsed, parseErr := url.Parse(raw); parseErr == nil {
		host = parsed.Host
	}
	shown := safeErr(err)
	log.Printf("videocache_upstream_failed key=%s host=%s err=%v", keyOf(raw)[:12], host, shown)
	http.Error(w, "videocache: "+shown.Error(), http.StatusBadGateway)
}

// safeErr strips URLs (and any signed query tokens) from *url.Error before
// logging or returning upstream failures.
func safeErr(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		return urlErr.Err
	}
	return err
}

// looksLikePlaylist checks URL, Content-Type, and leading bytes before deciding
// whether to buffer & rewrite an HLS playlist.
func looksLikePlaylist(raw, contentType string, head []byte) bool {
	if bytes.HasPrefix(head, playlistTag) {
		return true
	}
	if strings.Contains(strings.ToLower(contentType), "mpegurl") {
		return true
	}
	path, _, _ := strings.Cut(strings.ToLower(raw), "?")
	return strings.HasSuffix(path, ".m3u8")
}

// requestedRange reads the byte range a playback asked for. end is -1 for an
// open range, and ranged reports whether the header could be understood at all.
func requestedRange(header string) (start, end int64, ranged, present bool) {
	header = strings.TrimSpace(header)
	if header == "" {
		return 0, -1, true, false
	}
	spec, found := strings.CutPrefix(header, "bytes=")
	if !found || strings.Contains(spec, ",") {
		return 0, -1, false, true
	}
	from, to, found := strings.Cut(spec, "-")
	if !found {
		return 0, -1, false, true
	}
	if from == "" {
		// A suffix range asks for the last bytes; it is passed through.
		return 0, -1, false, true
	}
	start, err := strconv.ParseInt(strings.TrimSpace(from), 10, 64)
	if err != nil || start < 0 {
		return 0, -1, false, true
	}
	if strings.TrimSpace(to) == "" {
		return start, -1, true, true
	}
	end, err = strconv.ParseInt(strings.TrimSpace(to), 10, 64)
	if err != nil || end < start {
		return 0, -1, false, true
	}
	return start, end, true, true
}

// totalFromRange reads the object size out of Content-Range.
func totalFromRange(header string) int64 {
	value, found := strings.CutPrefix(strings.TrimSpace(header), "bytes ")
	if !found {
		return 0
	}
	_, total, found := strings.Cut(value, "/")
	if !found {
		return 0
	}
	size, err := strconv.ParseInt(strings.TrimSpace(total), 10, 64)
	if err != nil {
		return 0
	}
	return size
}

// startFromRange reads the first byte offset out of a Content-Range header.
func startFromRange(header string) (int64, bool) {
	value, found := strings.CutPrefix(strings.TrimSpace(header), "bytes ")
	if !found {
		return 0, false
	}
	span, _, found := strings.Cut(value, "/")
	if !found {
		return 0, false
	}
	from, _, found := strings.Cut(span, "-")
	if !found {
		return 0, false
	}
	start, err := strconv.ParseInt(strings.TrimSpace(from), 10, 64)
	if err != nil || start < 0 {
		return 0, false
	}
	return start, true
}

// partialSize reports how many bytes a path holds, or zero.
func partialSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

// passthrough streams the original request upstream without caching, preserving
// Range so big files still seek.
func (c *Cache) passthrough(w http.ResponseWriter, r *http.Request, raw string) {
	request, err := http.NewRequestWithContext(r.Context(), http.MethodGet, raw, nil)
	if err != nil {
		c.fail(w, raw, err)
		return
	}
	c.setHeaders(request, raw)
	for _, name := range []string{"Range", "If-Range"} {
		if value := r.Header.Get(name); value != "" {
			request.Header.Set(name, value)
		}
	}
	response, err := c.client.Do(request)
	if err != nil {
		c.fail(w, raw, err)
		return
	}
	defer response.Body.Close()
	for name, values := range response.Header {
		for _, value := range values {
			w.Header().Add(name, value)
		}
	}
	w.WriteHeader(response.StatusCode)
	_, _ = io.Copy(w, response.Body)
}

// serveFile serves a cached object, honouring Range for seeking.
func (c *Cache) serveFile(w http.ResponseWriter, r *http.Request, path, raw string) {
	file, err := os.Open(path)
	if err != nil {
		c.fail(w, raw, err)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		c.fail(w, raw, err)
		return
	}
	contentType := contentTypeOf(path, raw)
	w.Header().Set("Content-Type", contentType)
	c.watched(keyOf(raw))
	if contentType == playlistType {
		if body, readErr := os.ReadFile(path); readErr == nil {
			// Refresh cached proxy URIs with the current port and session token
			// so playlists survive cache restarts with a new ephemeral listener.
			if l := c.readListing(body, raw); l != nil {
				c.know(l)
			}
			refreshed := c.rebindPlaylist(body)
			http.ServeContent(w, r, "", info.ModTime(), bytes.NewReader(refreshed))
			return
		}
	}
	http.ServeContent(w, r, "", info.ModTime(), file)
}

// contentTypeOf names a cached object from its bytes.
func contentTypeOf(path, raw string) string {
	file, err := os.Open(path)
	if err != nil {
		return "application/octet-stream"
	}
	defer file.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(file, head)
	return mediaType(head[:n], "")
}

func keyOf(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (c *Cache) pathOf(key string) string {
	return filepath.Join(c.dir, key+".cache")
}

// partOf is where an object still being transferred grows. Its name ends in
// .part so the cache never mistakes it for a complete object on startup, but it
// is a cache file all the same: a range-read object may never complete, so its
// bytes have to be counted and evicted like any other.
func (c *Cache) partOf(key string) string {
	return filepath.Join(c.dir, key+".cache.part")
}

// touch marks an object as recently used for the LRU order.
func (c *Cache) touch(path string) {
	now := time.Now()
	_ = os.Chtimes(path, now, now)
}

// addSize records bytes written to path and evicts the least recently used
// objects when the cache grows past its byte budget.
func (c *Cache) addSize(path string, size int64) {
	c.mu.Lock()
	c.total += size
	over := c.total > c.maxBytes && time.Since(c.strained) > time.Second
	c.mu.Unlock()
	if over {
		c.evict(path, size)
	}
}

// prefetchRoom reports whether a transfer written ahead of need still fits. The
// budget keeps a quarter of itself for warming, so a guess about what comes next
// cannot push out what is being watched; a viewer who scrubs through more than
// that simply stops being warmed.
func (c *Cache) prefetchRoom() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.unwatched) == 0 {
		// The playlist is the first object warmed and the one that names the
		// rest; refusing it would leave nothing to warm at all.
		return true
	}
	return c.warmBytes() < c.maxBytes/prefetchShare
}

// warmBytes sums the stored bytes nothing has read yet. The caller holds mu.
func (c *Cache) warmBytes() int64 {
	var total int64
	for key := range c.unwatched {
		total += c.sizeOf(c.pathOf(key)) + c.sizeOf(c.partOf(key))
	}
	return total
}

// watched drops key from the warm set: a playback read it, so its bytes are
// wanted data now rather than a guess, and eviction may drop them last.
func (c *Cache) watched(key string) {
	c.mu.Lock()
	delete(c.unwatched, key)
	c.mu.Unlock()
}

// isCacheFile reports whether name is an object the cache owns bytes in. A part
// file is a transfer still growing, and it counts: an object a player reads by
// range never becomes complete, so leaving parts out would let them fill the
// disk while eviction found nothing to remove.
func isCacheFile(name string) bool {
	return strings.HasSuffix(name, ".cache") || strings.HasSuffix(name, ".cache.part")
}

// evict removes the oldest objects until the cache is back within budget,
// never removing keep, the object being stored, which coming more bytes are
// about to be counted in.
//
// Bytes written ahead of need go first, oldest first, because nothing has asked
// for them yet; only then does the cache fall back to the least recently read
// object. Without that order a warm-up could take the room a playback needs and
// make scrubbing back into what was just watched download it again.
func (c *Cache) evict(keep string, coming int64) {
	type entry struct {
		path string
		size int64
		mod  time.Time
	}
	descriptors, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	entries := make([]entry, 0, len(descriptors))
	var total int64
	for _, descriptor := range descriptors {
		if descriptor.IsDir() || !isCacheFile(descriptor.Name()) {
			continue
		}
		full := filepath.Join(c.dir, descriptor.Name())
		info, infoErr := descriptor.Info()
		if infoErr != nil {
			continue
		}
		entries = append(entries, entry{path: full, size: c.sizeOf(full), mod: info.ModTime()})
		total += c.sizeOf(full)
	}
	if strings.HasSuffix(keep, ".part") {
		total += coming
	}
	sort.Slice(entries, func(i, j int) bool {
		warmI, warmJ := c.warm(entries[i].path), c.warm(entries[j].path)
		if warmI != warmJ {
			return warmI
		}
		return entries[i].mod.Before(entries[j].mod)
	})
	for _, item := range entries {
		if total <= c.maxBytes {
			break
		}
		if item.path == keep || c.transferring(item.path) {
			continue
		}
		if removeErr := os.Remove(item.path); removeErr == nil {
			_ = os.Remove(noteOf(item.path))
			total -= item.size
			c.forget(item.path)
		}
	}
	c.mu.Lock()
	c.total = total
	if total > c.maxBytes {
		c.strained = time.Now()
	}
	c.mu.Unlock()
}

// sizeOf is how many bytes a cache file holds. A part has holes, which its
// length counts.
func (c *Cache) sizeOf(path string) int64 {
	if !strings.HasSuffix(path, ".part") || partialSize(path) == 0 {
		return partialSize(path)
	}
	if s := c.running(path); s != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.have.total()
	}
	return readNote(path).Have.total()
}

// running is the object being read or fetched behind a cache file.
func (c *Cache) running(path string) *spool {
	c.spoolMu.Lock()
	defer c.spoolMu.Unlock()
	return c.spools[keyOfPath(path)]
}

// warm reports whether path holds bytes stored ahead of need.
func (c *Cache) warm(path string) bool {
	key := keyOfPath(path)
	c.mu.Lock()
	defer c.mu.Unlock()
	_, warm := c.unwatched[key]
	return warm
}

// forget drops an evicted file from the warm set.
func (c *Cache) forget(path string) {
	key := keyOfPath(path)
	c.mu.Lock()
	delete(c.unwatched, key)
	c.mu.Unlock()
}

// keyOfPath recovers the cache key a file name carries.
func keyOfPath(path string) string {
	name := filepath.Base(path)
	if trimmed, found := strings.CutSuffix(name, ".cache.part"); found {
		return trimmed
	}
	return strings.TrimSuffix(name, ".cache")
}

// transferring reports whether path is the file of an object being read or
// fetched. Removing one would leave the transfer writing to an unlinked file and
// the playback asking for bytes it can no longer read.
func (c *Cache) transferring(path string) bool { return c.running(path) != nil }

// scanSize sums the cache directory at startup.
func (c *Cache) scanSize() int64 {
	descriptors, err := os.ReadDir(c.dir)
	if err != nil {
		return 0
	}
	var total int64
	for _, descriptor := range descriptors {
		if descriptor.IsDir() || !isCacheFile(descriptor.Name()) {
			continue
		}
		total += c.sizeOf(filepath.Join(c.dir, descriptor.Name()))
	}
	return total
}
