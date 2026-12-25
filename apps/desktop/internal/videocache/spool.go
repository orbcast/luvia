package videocache

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// chunkBytes is how much one request of a large file asks for, and lanes how
	// many run at once: hosts that hold a connection to a pace serve several.
	chunkBytes = 4 << 20
	lanes      = 3
	// aheadBytes is how far past its reader a large file is fetched.
	aheadBytes = 48 << 20
	// nearBytes is how far ahead of a running request a reader waits for it
	// rather than opening one of its own.
	nearBytes = 512 << 10
	// leadBytes is what the request a reader waits on has brought before others
	// share the network with it.
	leadBytes = 256 << 10
	// splitWait is how much longer than two answers take a request somebody waits
	// on may still need before its rest is shared among helpers, and splitTrust
	// how much of it tells its speed.
	splitWait  = 300 * time.Millisecond
	splitTrust = 128 << 10
	helpers    = 2
	// patience is how long a request may bring nothing before a reader further
	// on stops counting on it, and stuck how long before it is given up.
	patience = 300 * time.Millisecond
	stuck    = 10 * time.Second
	// saveEvery is how many bytes go by between two notes of what a part holds.
	saveEvery = 8 << 20
	// transportTries and serverTries are how often a broken connection and an
	// upstream's own failure are tried again.
	transportTries, serverTries = 3, 1
)

// statusError is an upstream that answered with something else than the object.
type statusError struct {
	host string
	code int
}

func (e statusError) Error() string { return fmt.Sprintf("upstream %s: %d", e.host, e.code) }

// spool is one remote object while somebody reads or fetches it. What arrives is
// written where it belongs in a sparse file, and every reader is served from
// there as soon as its bytes are in, whoever asked for them. What a reader left
// behind stays for the next.
type spool struct {
	c        *Cache
	raw, key string
	parsed   *url.URL
	// users counts the readers and requests, under Cache.spoolMu.
	users int

	// fileMu guards file against the moment the finished object takes its name.
	fileMu sync.RWMutex
	file   *os.File

	mu   sync.Mutex
	have spans
	// size is the object's length, -1 until the upstream says.
	size  int64
	ctype string
	// opened is whether an upstream answered, or the part on disk tells as much.
	opened bool
	// ranged is whether the upstream gave a range it was asked for, and whole
	// whether it refuses to.
	ranged, whole bool
	// list is whether the object is a playlist, stored once it is rewritten.
	// closing is whether somebody is giving the object its name, and done
	// whether it has it, which never holds before have tells of every byte.
	list, closing, done bool
	err                 error
	fails               int
	pulls               []*pull
	readers             []*reader
	// kept is whether the bytes are wanted without a reader: a playback had
	// some, or they are fetched ahead of it.
	kept  bool
	moved *mover
	saved int64
	// news is closed when anything above changed.
	news chan struct{}
}

// reader is one place the object is read from.
type reader struct {
	pos int64
	// watch is whether a playback reads, rather than a fetch ahead of one.
	watch bool
}

// pull is one request running upstream: it writes at at and stops at end, which
// is -1 for the end of the object.
type pull struct {
	at, end, got int64
	plain, split bool
	// last is when it brought something, first when it began to, and answer how
	// long that took.
	last, first time.Time
	answer      time.Duration
	cancel      context.CancelFunc
}

// partNote is what a part file holds, kept beside it.
type partNote struct {
	Size int64  `json:"size"`
	Type string `json:"type,omitempty"`
	Have spans  `json:"have"`
}

func noteOf(part string) string { return part + ".idx" }

// readNote tells what a part holds. One without a note was written from its
// start on.
func readNote(part string) partNote {
	note := partNote{Size: -1}
	data, err := os.ReadFile(noteOf(part))
	if err != nil {
		if n := partialSize(part); n > 0 {
			note.Have = spans{{0, n}}
		}
		return note
	}
	if json.Unmarshal(data, &note) != nil {
		return partNote{Size: -1}
	}
	return note
}

// spoolFor is the object behind raw with one more user, which leave takes away.
func (c *Cache) spoolFor(raw string) (*spool, error) {
	key := keyOf(raw)
	c.spoolMu.Lock()
	defer c.spoolMu.Unlock()
	if s := c.spools[key]; s != nil {
		s.users++
		return s, nil
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	part := c.partOf(key)
	note := readNote(part)
	file, err := os.OpenFile(part, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	s := &spool{c: c, raw: raw, key: key, parsed: parsed, users: 1, file: file, have: note.Have, size: note.Size,
		ctype: note.Type, opened: note.Size >= 0, news: make(chan struct{})}
	// The note goes first: a part with holes and none would pass for a whole
	// beginning after a crash.
	s.save()
	c.spools[key] = s
	return s, nil
}

// leave drops one user. The last one closes the part.
func (s *spool) leave() {
	s.c.spoolMu.Lock()
	defer s.c.spoolMu.Unlock()
	if s.users--; s.users > 0 {
		return
	}
	delete(s.c.spools, s.key)
	s.mu.Lock()
	stored, done := s.have.total(), s.done
	s.mu.Unlock()
	s.fileMu.Lock()
	_ = s.file.Close()
	s.fileMu.Unlock()
	part := s.c.partOf(s.key)
	switch {
	case done:
	case stored == 0:
		_ = os.Remove(part)
		_ = os.Remove(noteOf(part))
	default:
		s.save()
	}
}

// save notes what the part holds.
func (s *spool) save() {
	s.mu.Lock()
	note := partNote{s.size, s.ctype, slices.Clone(s.have)}
	s.saved = s.have.total()
	s.mu.Unlock()
	if data, err := json.Marshal(note); err == nil {
		_ = os.WriteFile(noteOf(s.c.partOf(s.key)), data, 0o644)
	}
}

// tell wakes everyone waiting for the object. The caller holds mu.
func (s *spool) tell() {
	close(s.news)
	s.news = make(chan struct{})
}

// wait returns once ready holds, which is asked with mu held, or with why it
// never will.
func (s *spool) wait(ctx context.Context, ready func() bool) error {
	look := time.NewTicker(patience)
	defer look.Stop()
	for {
		s.mu.Lock()
		ok, err, news := ready(), s.err, s.news
		s.mu.Unlock()
		if ok {
			return nil
		}
		if err != nil {
			return err
		}
		select {
		case <-news:
		case <-look.C:
			s.mu.Lock()
			s.stop(func(p *pull) bool { return p.got > 0 && time.Since(p.last) > stuck })
			s.plan(true)
			s.mu.Unlock()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// enter starts reading at pos. ask is whether the first request may name a
// range: a reader that did not ask for one gets the plain object.
func (s *spool) enter(pos int64, ask, watch bool) *reader {
	r := &reader{pos: pos, watch: watch}
	s.mu.Lock()
	s.readers = append(s.readers, r)
	if watch {
		s.kept = true
		if s.moved == nil && !s.done {
			s.moved = s.c.begin(s.have.total(), true)
		}
	}
	s.plan(ask)
	s.mu.Unlock()
	return r
}

// exit ends a reader. Requests nobody else wants end with it.
func (s *spool) exit(r *reader) {
	s.mu.Lock()
	s.readers = slices.DeleteFunc(s.readers, func(o *reader) bool { return o == r })
	if len(s.readers) == 0 && !s.kept {
		s.stop(func(*pull) bool { return true })
	}
	s.mu.Unlock()
}

func (s *spool) stop(which func(*pull) bool) {
	for _, p := range s.pulls {
		if which(p) {
			p.cancel()
		}
	}
}

// large is an object fetched in chunks around its readers rather than whole.
func (s *spool) large() bool { return s.size > 2*chunkBytes && !s.whole }

// plan opens the requests the readers need, the newest reader first. The caller
// holds mu.
func (s *spool) plan(ask bool) {
	if s.done || s.err != nil || len(s.readers) == 0 || !s.opened && len(s.pulls) > 0 {
		return
	}
	if s.whole && len(s.pulls) > 0 {
		return
	}
	last := s.readers[len(s.readers)-1]
	if s.large() {
		// A jump leaves requests behind that nobody reads: they give the network
		// to the new place, and what they brought stays.
		s.stop(func(p *pull) bool {
			return !slices.ContainsFunc(s.readers, func(r *reader) bool {
				return p.at >= r.pos-chunkBytes && p.at <= r.pos+aheadBytes+chunkBytes
			})
		})
	}
	for _, r := range slices.Backward(s.readers) {
		s.need(r.pos, ask)
	}
	if !s.large() || !s.ranged {
		return
	}
	from := s.have.until(last.pos)
	if lead := s.pullAt(from); lead != nil && (lead.got < leadBytes || lead.split) {
		return
	}
	for at := from; len(s.pulls) < lanes && at < min(s.size, last.pos+aheadBytes); {
		if held := s.have.until(at); held > at {
			at = held
			continue
		}
		if p := s.pullAt(at); p != nil {
			at = p.end
			continue
		}
		s.open(at, s.gap(at), false)
	}
}

// need makes sure the byte at pos is on its way.
func (s *spool) need(pos int64, ask bool) {
	at := s.have.until(pos)
	if s.size >= 0 && at >= s.size || s.large() && at >= pos+aheadBytes {
		return
	}
	if p := s.pullAt(at); p != nil && (s.whole || p.at == at || at-p.at < nearBytes && time.Since(p.last) < patience) {
		return
	}
	if !s.opened && at == 0 && !ask {
		s.open(0, -1, true)
		return
	}
	s.open(at, s.gap(at), false)
}

// pullAt is the running request that will bring the byte at off.
func (s *spool) pullAt(off int64) *pull {
	for _, p := range s.pulls {
		if p.at <= off && (p.end < 0 || off < p.end) {
			return p
		}
	}
	return nil
}

// gap is where a request starting at at ends: at its chunk's end, or before what
// is stored or on its way already.
func (s *spool) gap(at int64) int64 {
	end := (at/chunkBytes + 1) * chunkBytes
	if s.size >= 0 && !s.large() {
		end = s.size
	}
	if s.size >= 0 {
		end = min(end, s.size)
	}
	if next, ok := s.have.after(at); ok {
		end = min(end, next)
	}
	for _, p := range s.pulls {
		if p.at > at {
			end = min(end, p.at)
		}
	}
	return end
}

func (s *spool) open(at, end int64, plain bool) *pull {
	ctx, cancel := context.WithCancel(s.c.ctx)
	p := &pull{at: at, end: end, plain: plain, last: time.Now(), cancel: cancel}
	for _, o := range s.pulls {
		// The one that would come here later stops short of it.
		if o.at < at && (o.end < 0 || o.end > at) && s.opened {
			o.end = at
		}
	}
	s.pulls = append(s.pulls, p)
	s.c.spoolMu.Lock()
	s.users++
	s.c.spoolMu.Unlock()
	s.c.pulling.Add(1)
	go func() {
		defer s.c.pulling.Done()
		defer s.leave()
		defer cancel()
		err := s.run(ctx, p)
		s.end(ctx, p, err)
	}()
	return p
}

// split shares the rest of a request a playback waits on among helpers, when it
// alone would take long: hosts that hold a connection to a pace serve several.
// The caller holds mu.
func (s *spool) split(p *pull) {
	if !s.ranged || s.whole || p.split || p.got < splitTrust || len(s.pulls) >= lanes+helpers {
		return
	}
	if !slices.ContainsFunc(s.readers, func(r *reader) bool { return r.watch && s.have.until(r.pos) == p.at }) {
		return
	}
	end := p.end
	if end < 0 {
		end = s.size
	}
	rest, took := end-p.at, time.Since(p.first)
	left := time.Duration(float64(took) * float64(rest) / float64(p.got))
	if left < 2*p.answer+splitWait {
		return
	}
	p.split = true
	for i := int64(helpers); i > 0; i-- {
		at := p.at + rest*i/(helpers+1)
		child := s.open(at, s.gap(at), false)
		child.split = true
	}
}

// end takes a request away and says what follows from how it went.
func (s *spool) end(ctx context.Context, p *pull, err error) {
	s.mu.Lock()
	s.pulls = slices.DeleteFunc(s.pulls, func(o *pull) bool { return o == p })
	if len(s.pulls) == 0 && s.moved != nil && (err != nil || len(s.readers) == 0) {
		s.moved.settle()
		s.moved = nil
	}
	if err == nil || ctx.Err() != nil || s.done || s.err != nil {
		if s.c.ctx.Err() != nil && s.err == nil {
			s.err = s.c.ctx.Err()
		}
		s.plan(true)
		s.tell()
		s.mu.Unlock()
		return
	}
	tries := transportTries
	var status statusError
	if errors.As(err, &status) {
		tries = 0
		if status.code >= http.StatusInternalServerError {
			tries = serverTries
		}
	} else if errors.Is(err, errTooLarge) || errors.Is(err, errRange) {
		tries = 0
	}
	if s.fails++; s.fails > tries || len(s.readers) == 0 {
		if len(s.pulls) == 0 {
			s.err = err
		}
		s.tell()
		s.mu.Unlock()
		return
	}
	pause := 100 * time.Millisecond << s.fails
	s.mu.Unlock()
	select {
	case <-time.After(pause):
	case <-s.c.ctx.Done():
	}
	s.mu.Lock()
	s.plan(!p.plain)
	s.tell()
	s.mu.Unlock()
}

// errRange marks an upstream that answered with other bytes than the ones asked
// for.
var errRange = errors.New("videocache: unexpected content range")

// run brings the bytes of one request.
func (s *spool) run(ctx context.Context, p *pull) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.raw, nil)
	if err != nil {
		return err
	}
	s.c.setHeaders(request, s.raw)
	if !p.plain {
		request.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", p.at, p.end-1))
	}
	began := time.Now()
	response, err := s.c.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusPartialContent {
		return statusError{s.parsed.Host, response.StatusCode}
	}
	buf := make([]byte, 64<<10)
	n, err := io.ReadAtLeast(response.Body, buf, 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	log.Printf("videocache_first_byte key=%s status=%d at=%d ttfb=%s", s.key[:12], response.StatusCode, p.at, time.Since(began).Round(time.Millisecond))
	more, err := s.accept(p, response, buf[:n])
	if err != nil || !more {
		return err
	}
	for {
		if n > 0 {
			if stop, err := s.put(p, buf[:n]); stop || err != nil {
				return err
			}
		}
		n, err = response.Body.Read(buf)
		if err != nil && n == 0 {
			break
		}
	}
	if !errors.Is(err, io.EOF) {
		return err
	}
	return s.finish(p)
}

// accept reads what an answer says of the object. more is false when nothing of
// its body is to be stored as it comes.
func (s *spool) accept(p *pull, response *http.Response, head []byte) (more bool, err error) {
	size := response.ContentLength
	partial := response.StatusCode == http.StatusPartialContent
	at := int64(0)
	if partial {
		size = totalFromRange(response.Header.Get("Content-Range"))
		if size == 0 {
			size = -1
		}
		if from, ok := startFromRange(response.Header.Get("Content-Range")); ok {
			at = from
		} else {
			at = p.at
		}
	}
	if at != p.at && at != 0 {
		return false, fmt.Errorf("%w: upstream %s started at %d, asked for %d", errRange, s.parsed.Host, at, p.at)
	}
	if at == 0 && p.at < int64(len(head)) && looksLikePlaylist(s.raw, response.Header.Get("Content-Type"), head) {
		return false, s.playlist(response, head)
	}
	if size > s.c.maxBytes {
		return false, errTooLarge
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !partial && !p.plain {
		// The upstream has one way to give the object: from its start.
		s.whole = true
		if len(s.pulls) > 1 {
			return false, nil
		}
	}
	if s.size >= 0 && size >= 0 && s.size != size {
		// Another object is behind the address now.
		s.have = nil
	}
	if size >= 0 {
		s.size = size
	}
	s.ranged = s.ranged || partial || p.plain && strings.EqualFold(response.Header.Get("Accept-Ranges"), "bytes")
	if p.at = at; !partial {
		p.end = -1
		if s.large() && s.ranged {
			p.end = chunkBytes
		}
	}
	if size >= 0 && p.end > size {
		p.end = size // it was opened before the length was known
	}
	if kind := response.Header.Get("Content-Type"); s.ctype == "" || at == 0 {
		if at > 0 {
			head = nil
		}
		s.ctype = mediaType(head, kind)
	}
	p.first = time.Now()
	p.answer = p.first.Sub(p.last)
	s.opened = true
	s.plan(true)
	s.tell()
	return true, nil
}

// put stores what a request brought and tells the readers. stop is whether the
// request has nothing left to bring.
func (s *spool) put(p *pull, data []byte) (stop bool, err error) {
	s.mu.Lock()
	at, end := p.at, p.end
	s.mu.Unlock()
	if end >= 0 && at+int64(len(data)) > end {
		data = data[:max(end-at, 0)]
	}
	s.fileMu.RLock()
	_, err = s.file.WriteAt(data, at)
	s.fileMu.RUnlock()
	if err != nil {
		return true, err
	}
	s.mu.Lock()
	before := s.have.total()
	have := s.have.with(at, at+int64(len(data)))
	added, full := have.total()-before, s.unnamed(have)
	s.closing = s.closing || full
	moved := s.moved
	s.mu.Unlock()
	_, _ = moved.Write(data)
	// The object takes its name, and the budget its bytes, before the last
	// reader hears of its end.
	if full {
		if err := s.complete(); err != nil {
			return true, err
		}
		s.c.addSize(s.c.pathOf(s.key), added)
	} else {
		s.c.addSize(s.c.partOf(s.key), added)
	}
	s.mu.Lock()
	s.have = s.have.with(at, at+int64(len(data)))
	s.done = s.done || full
	// Two requests may bring the last bytes at once, neither knowing of the
	// other's.
	late := s.unnamed(s.have)
	s.closing = s.closing || late
	p.last = time.Now()
	if added > 0 {
		s.fails = 0 // the same bytes over again are no way on
	}
	p.at, p.got = at+int64(len(data)), p.got+int64(len(data))
	if held := s.have.until(p.at); held > p.at && !s.whole {
		p.end = p.at // the rest is here already
	}
	stop = s.done || p.end >= 0 && p.at >= p.end
	if !stop {
		s.split(p)
	}
	if s.large() {
		s.plan(true)
	}
	due := !s.closing && s.have.total()-s.saved >= saveEvery
	s.tell()
	s.mu.Unlock()
	if late {
		if err := s.complete(); err != nil {
			return true, err
		}
		s.mu.Lock()
		s.done = true
		s.tell()
		s.mu.Unlock()
	}
	if due {
		s.save()
	}
	return stop, nil
}

// unnamed is whether have is all of an object nobody has given its name yet. The
// caller holds mu.
func (s *spool) unnamed(have spans) bool {
	return !s.closing && s.size >= 0 && have.until(0) >= s.size
}

// finish ends a request whose answer ended.
func (s *spool) finish(p *pull) error {
	s.mu.Lock()
	unknown, at, end := s.size < 0, p.at, p.end
	if unknown {
		s.size = at
	}
	size := s.size
	s.mu.Unlock()
	if unknown {
		err := s.complete()
		s.mu.Lock()
		s.done = err == nil
		s.tell()
		s.mu.Unlock()
		return err
	}
	if end < 0 {
		end = size
	}
	if at < end {
		return io.ErrUnexpectedEOF
	}
	return nil
}

// complete gives the finished object its name. The caller says that it is done,
// together with what is held.
func (s *spool) complete() error {
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	path, part := s.c.pathOf(s.key), s.c.partOf(s.key)
	// Windows renames no open file.
	_ = s.file.Close()
	err := os.Rename(part, path)
	if err != nil {
		path = part
	} else {
		_ = os.Remove(noteOf(part))
	}
	file, openErr := os.OpenFile(path, os.O_RDWR, 0o644)
	if openErr != nil {
		return openErr
	}
	s.file = file
	s.mu.Lock()
	s.moved.settle()
	s.moved = nil
	s.mu.Unlock()
	return err
}

// playlist stores a playlist with its references pointing at the proxy.
func (s *spool) playlist(response *http.Response, head []byte) error {
	rest, err := io.ReadAll(io.LimitReader(response.Body, playlistLimit))
	if err != nil {
		return err
	}
	body := s.c.rewritePlaylist(append(bytes.Clone(head), rest...), s.parsed, s.c.headersFor(s.raw))
	s.fileMu.RLock()
	err = s.file.Truncate(0)
	if err == nil {
		_, err = s.file.WriteAt(body, 0)
	}
	s.fileMu.RUnlock()
	if err != nil {
		return err
	}
	if err := s.complete(); err != nil {
		return err
	}
	n := int64(len(body))
	s.c.addSize(s.c.pathOf(s.key), n)
	s.mu.Lock()
	s.list, s.opened, s.done, s.size, s.have = true, true, true, n, spans{{0, n}}
	s.tell()
	s.mu.Unlock()
	return nil
}

// readAt copies stored bytes from pos on, as many as are there without a gap.
func (s *spool) readAt(buf []byte, pos int64) (int, error) {
	s.mu.Lock()
	n := min(int64(len(buf)), s.have.until(pos)-pos)
	s.mu.Unlock()
	if n <= 0 {
		return 0, nil
	}
	s.fileMu.RLock()
	defer s.fileMu.RUnlock()
	got, err := s.file.ReadAt(buf[:n], pos)
	if got == int(n) {
		err = nil
	}
	return got, err
}

// mediaType names an object from its first bytes, and from what its upstream
// says when they tell nothing: some hosts serve video as pictures.
func mediaType(head []byte, claimed string) string {
	switch {
	case bytes.HasPrefix(head, playlistTag):
		return playlistType
	case len(head) >= 8 && string(head[4:8]) == "ftyp":
		return "video/mp4"
	case len(head) > 188 && head[0] == 0x47 && head[188] == 0x47:
		return "video/mp2t"
	case claimed != "" && !strings.HasPrefix(claimed, "image/") && !strings.HasPrefix(claimed, "text/"):
		return claimed
	case len(head) > 0:
		return http.DetectContentType(head)
	}
	return "application/octet-stream"
}
