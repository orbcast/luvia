package videocache

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// segmentsAhead is how many segments past the one being read are fetched,
	// and aheadLanes how many at once.
	segmentsAhead = 6
	aheadLanes    = 2
	// headBytes is how much of an object a probe judges it by.
	headBytes = 512
	// tailBytes is what is fetched of an index lying at a film's end.
	tailBytes = 2 << 20
)

// listing is a playlist of segments, for fetching ahead of the one being read.
type listing struct {
	refs []string
	// at is where each segment starts, and length the whole.
	at     []time.Duration
	length time.Duration

	mu sync.Mutex
	// want is the segment read last, and running what is being fetched ahead of
	// it.
	want    int
	running map[int]context.CancelFunc
}

// place is a segment's place in its playlist.
type place struct {
	list *listing
	i    int
}

// maxPlaces bounds how many segments are remembered, some dozens of episodes.
const maxPlaces = 40000

// readListing reads the segments of a stored playlist, nil for one of variants.
func (c *Cache) readListing(body []byte, raw string) *listing {
	base, err := url.Parse(raw)
	if err != nil || bytes.Contains(body, []byte("#EXT-X-STREAM-INF")) || bytes.Contains(body, []byte("#EXT-X-BYTERANGE")) {
		return nil
	}
	l := &listing{want: -1, running: map[int]context.CancelFunc{}}
	var next time.Duration
	lines := bufio.NewScanner(bytes.NewReader(body))
	lines.Buffer(nil, playlistLimit)
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if length, ok := strings.CutPrefix(line, "#EXTINF:"); ok {
			length, _, _ = strings.Cut(length, ",")
			seconds, _ := strconv.ParseFloat(length, 64)
			next = time.Duration(seconds * float64(time.Second))
			continue
		}
		if line == "" || line[0] == '#' {
			continue
		}
		if ref, ok := c.resolveRef(base, line); ok {
			l.refs = append(l.refs, ref)
			l.at = append(l.at, l.length)
			l.length += next
		}
	}
	if len(l.refs) == 0 {
		return nil
	}
	return l
}

// know remembers the segments of a playlist about to be played.
func (c *Cache) know(l *listing) *listing {
	c.listMu.Lock()
	defer c.listMu.Unlock()
	if old, ok := c.lists[keyOf(l.refs[0])]; ok && len(old.list.refs) == len(l.refs) {
		return old.list
	}
	if len(c.lists) > maxPlaces {
		clear(c.lists)
	}
	for i, ref := range l.refs {
		c.lists[keyOf(ref)] = place{l, i}
	}
	return l
}

// segment is the one showing at a moment.
func (l *listing) segment(at time.Duration) int {
	i, found := slices.BinarySearch(l.at, at)
	if !found {
		i--
	}
	return min(max(i, 0), len(l.refs)-1)
}

// follow notes that a playback reads raw, and has what comes after it fetched.
func (c *Cache) follow(raw string) {
	c.listMu.Lock()
	at, ok := c.lists[keyOf(raw)]
	c.listMu.Unlock()
	if ok {
		at.list.move(c, at.i)
	}
}

// move takes the reading to segment i. What is fetched for another place stops.
func (l *listing) move(c *Cache, i int) {
	l.mu.Lock()
	l.want = i
	for j, cancel := range l.running {
		if j < i || j > i+segmentsAhead {
			cancel()
		}
	}
	l.mu.Unlock()
	l.fill(c)
}

// fill fetches the next segments, nearest first. The one being read keeps the
// network to itself but for the one after it, until it is there.
func (l *listing) fill(c *Cache) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.want < 0 || c.ctx.Err() != nil {
		return
	}
	space := aheadLanes
	if !c.stored(l.refs[l.want]) {
		space = 1
	}
	for j := l.want + 1; j <= min(l.want+segmentsAhead, len(l.refs)-1) && len(l.running) < space; j++ {
		if l.running[j] != nil || c.stored(l.refs[j]) {
			continue
		}
		ctx, cancel := context.WithCancel(c.ctx)
		l.running[j] = cancel
		c.pulling.Add(1)
		go func() {
			defer c.pulling.Done()
			err := c.fetch(ctx, l.refs[j])
			gone := ctx.Err() != nil
			cancel()
			l.mu.Lock()
			delete(l.running, j)
			l.mu.Unlock()
			if err == nil || gone {
				l.fill(c)
			}
		}()
	}
}

func (c *Cache) stored(raw string) bool { return partialSize(c.pathOf(keyOf(raw))) > 0 }

// Probe asks an address for its first bytes and has judge say from them whether
// it plays. What it brought stays for the playback when it does, which then
// begins on it.
func (c *Cache) Probe(ctx context.Context, raw string, headers map[string]string, judge func(kind string, head []byte) bool) bool {
	parsed, err := url.Parse(raw)
	if err != nil || c.checkTarget(parsed) != nil {
		return false
	}
	c.remember(raw, headers)
	path := c.pathOf(keyOf(raw))
	if c.stored(raw) {
		head := readHead(path)
		return judge(contentTypeOf(path, raw), head[:min(headBytes, len(head))])
	}
	s, err := c.spoolFor(raw)
	if err != nil {
		return false
	}
	defer s.leave()
	reading := s.enter(0, true, false)
	defer s.exit(reading)
	err = s.wait(ctx, func() bool {
		return s.done || s.opened && s.have.until(0) >= min(headBytes, max(s.size, 1))
	})
	if err != nil {
		return false
	}
	head := make([]byte, headBytes)
	n, _ := s.readAt(head, 0)
	s.mu.Lock()
	kind := s.ctype
	s.mu.Unlock()
	if !judge(kind, head[:n]) {
		return false
	}
	s.mu.Lock()
	s.kept = true
	s.mu.Unlock()
	return true
}

// Cancel stops background transfers kept alive for a playback of raw that has
// been dropped or switched away from, while leaving already-downloaded bytes on
// disk so returning to the line resumes from them.
func (c *Cache) Cancel(raw string) {
	if c == nil || raw == "" {
		return
	}
	c.spoolMu.Lock()
	s := c.spools[keyOf(raw)]
	c.spoolMu.Unlock()
	if s == nil {
		return
	}
	s.mu.Lock()
	s.kept = false
	if len(s.readers) == 0 {
		s.stop(func(*pull) bool { return true })
	}
	s.mu.Unlock()
}

// Prepare fetches what a playback of raw from at on asks for first, so that it
// is on its way before the player has read a byte.
func (c *Cache) Prepare(raw string, headers map[string]string, at time.Duration) {
	if c == nil || c.ctx == nil {
		return
	}
	if parsed, err := url.Parse(raw); err != nil || c.checkTarget(parsed) != nil {
		return
	}
	c.remember(raw, headers)
	c.pulling.Add(1)
	go func() {
		defer c.pulling.Done()
		c.prepare(raw, at, prefetchHops)
	}()
}

func (c *Cache) prepare(raw string, at time.Duration, hops int) {
	if !c.stored(raw) {
		s, err := c.spoolFor(raw)
		if err != nil {
			return
		}
		defer s.leave()
		c.ahead(s)
		reading := s.enter(0, true, false)
		defer s.exit(reading)
		if s.wait(c.ctx, func() bool { return s.done || s.have.until(0) >= min(headBytes, max(s.size, 1)) }) != nil {
			return
		}
		s.mu.Lock()
		s.kept = true
		list := s.list
		s.mu.Unlock()
		if !list {
			s.index(c.ctx)
			return
		}
	}
	body := readHead(c.pathOf(keyOf(raw)))
	if !bytes.HasPrefix(body, playlistTag) || hops <= 0 {
		return
	}
	if l := c.readListing(body, raw); l != nil {
		l, i := c.know(l), l.segment(at)
		c.pulling.Add(1)
		go func() {
			defer c.pulling.Done()
			_ = c.fetch(c.ctx, l.refs[i])
		}()
		l.move(c, i)
		return
	}
	base, err := url.Parse(raw)
	if err != nil {
		return
	}
	for _, ref := range playlistRefs(string(body)) {
		if target, ok := c.resolveRef(base, ref); ok {
			c.inherit(target, c.headersFor(raw))
			c.prepare(target, at, hops-1)
			return
		}
	}
}

// index fetches the index of a film that keeps it at its end: nothing plays
// without it, and a player finds that out one answer later.
func (s *spool) index(ctx context.Context) {
	var head [16]byte
	for at := int64(0); ; {
		if s.wait(ctx, func() bool { return s.done || s.have.until(at) >= at+int64(len(head)) }) != nil {
			return
		}
		if n, err := s.readAt(head[:], at); err != nil || n < len(head) {
			return
		}
		size, kind := int64(binary.BigEndian.Uint32(head[:])), string(head[4:8])
		if size == 1 {
			size = int64(binary.BigEndian.Uint64(head[8:]))
		}
		if kind == "moov" || size < 8 {
			return
		}
		at += size
		if kind != "mdat" {
			if at > chunkBytes {
				return
			}
			continue
		}
		tail := s.enter(at, true, false)
		defer s.exit(tail)
		s.mu.Lock()
		end := min(at+tailBytes, s.size)
		s.mu.Unlock()
		_ = s.wait(ctx, func() bool { return s.done || s.have.until(at) >= end })
		return
	}
}

// readHead returns as much of a stored object as reading a playlist needs.
func readHead(path string) []byte {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, playlistLimit))
	if err != nil {
		return nil
	}
	return body
}
