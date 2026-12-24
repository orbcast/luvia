package player

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"luvia/apps/desktop/internal/source"
)

// mediaProbeTimeout bounds the head check a line gets before its neighbours
// are tried instead. A dead line has to be ruled out quickly: the viewer is
// waiting on a black stage, and a probe that may take two full timeouts per
// line turns a bad list into half a minute of nothing.
const mediaProbeTimeout = 3 * time.Second

// probeClient answers the head checks. The default transport keeps a
// connection apiece to a host, so probing a line costs no new handshake.
var probeClient = &http.Client{
	Transport: &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     30 * time.Second,
	},
	// A redirect must not drop what the line was fetched with: a signed CDN
	// answers with a 302 to its own edge and rejects the request that arrives
	// there without the Referer the original carried.
	CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if len(via) >= maxProbeRedirects {
			return http.ErrUseLastResponse
		}
		if len(via) > 0 {
			copyProbeHeaders(via[0], next)
		}
		return nil
	},
}

// maxProbeRedirects bounds how many hops a probe follows, the same budget the
// standard client uses.
const maxProbeRedirects = 10

// defaultProbeUserAgent is sent when a line names no User-Agent. An empty one
// is not what a browser sends and some CDNs answer it with a 403.
const defaultProbeUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// probeTarget is one address to check together with the headers the source
// says it has to be fetched with. A line that serves a signed CDN needs its
// Referer to answer at all, so the check without it judges the wrong thing.
type probeTarget struct {
	url     string
	headers map[string]string
}

// probeHeaders is what a probe request carries: the source's own headers, with
// a browser User-Agent filled in when the source names none.
func (t probeTarget) probeHeaders() map[string]string {
	if len(t.headers) == 0 {
		return map[string]string{"User-Agent": defaultProbeUserAgent}
	}
	return t.headers
}

// copyProbeHeaders copies the headers a probe request was built with onto the
// request a redirect produced, so the edge a CDN redirects to is asked the same
// way as the front it redirected from. A credential only follows a redirect
// that stays on the same host: forwarding the session cookie to whatever host
// the address points at would hand it away, and the transport's own rule is
// kept rather than overridden.
func copyProbeHeaders(from, to *http.Request) {
	credential := strings.EqualFold(from.URL.Host, to.URL.Host)
	for name, values := range from.Header {
		switch http.CanonicalHeaderKey(name) {
		case "Host", "Content-Length":
			continue
		case "Cookie", "Cookie2", "Authorization":
			if !credential {
				continue
			}
		}
		for _, value := range values {
			to.Header.Set(name, value)
		}
	}
}

// playableURL reports whether a resolved address is a media stream the player
// can open: an HLS playlist, a progressive file, or a plainly ranged endpoint.
// A poster image, a blank address and a web page all fail here.
func playableURL(raw string) bool {
	if raw == "" {
		return false
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return false
	}
	full := strings.ToLower(parsed.Path)
	switch {
	case strings.HasSuffix(full, ".m3u8"), strings.Contains(strings.ToLower(parsed.RawQuery), "m3u8"):
		return true
	case strings.HasSuffix(full, ".mp4"), strings.HasSuffix(full, ".m4v"), strings.HasSuffix(full, ".ts"):
		return true
	}
	// Neither an image extension nor a picture host is trusted here: a
	// signed CDN names the picture pipeline (byteimg) and still serves the
	// video, so those cases are left to mediaOffers.
	return true
}

// finder looks for an address that plays.
type finder struct {
	// resolve asks the source, and offers whether an address answers with
	// media.
	resolve func(context.Context, source.Episode, string) (source.Playback, error)
	offers  func(context.Context, probeTarget) bool
}

// finder is the page's: what it asks is remembered, and what it checks is kept
// by the cache, so that the picture begins on it.
func (p *Page) finder(src source.Source) finder {
	f := finder{offers: mediaOffers, resolve: func(ctx context.Context, e source.Episode, line string) (source.Playback, error) {
		return p.answers.resolve(ctx, src, e, line)
	}}
	if cache := p.deps.Cache; cache != nil {
		f.offers = func(ctx context.Context, target probeTarget) bool {
			if !playableURL(target.url) {
				return false
			}
			ctx, cancel := context.WithTimeout(ctx, mediaProbeTimeout)
			defer cancel()
			return cache.Probe(ctx, target.url, target.headers, func(kind string, body []byte) bool {
				media, known := recognizeHead(head{status: http.StatusOK, ctype: kind, body: body})
				return media && known
			})
		}
	}
	return f
}

// hedgeAfter is how long the source's own line may keep silent before the others
// are tried beside it.
const hedgeAfter = 800 * time.Millisecond

// address finds where an episode plays: on a line, or on the first that answers
// with media once some have been passed over. It returns the line it asked for.
func (f finder) address(ctx context.Context, episode source.Episode, line string, passed []string, known source.Playback) (source.Playback, string, error) {
	playback := known
	if line != "" || len(passed) == 0 {
		var err error
		playback, err = f.resolve(ctx, episode, line)
		if source.IsKind(err, source.ErrNotFound) && line != "" {
			// A line's id belongs to one episode's list: the next episode
			// starts on its own default line.
			line = ""
			playback, err = f.resolve(ctx, episode, "")
		}
		if err != nil {
			return playback, line, err
		}
	}
	if len(passed) == 0 {
		found, ok := f.checked(ctx, episode, playback, line == "")
		if ok {
			return found, line, nil
		}
	}
	// Some lines answer with a poster or nothing while claiming a video.
	if passesOver(passed, playback.Line.ID) {
		playback = source.Playback{Lines: playback.Lines}
	}
	playback, err := f.firstPlayable(ctx, episode, playback, passed)
	return playback, line, err
}

// checked is playback once it answers with media, or, for one nobody chose, the
// first of the others when that is slow to.
func (f finder) checked(ctx context.Context, episode source.Episode, playback source.Playback, hedge bool) (source.Playback, bool) {
	target := probeTarget{url: playback.URL, headers: playback.Headers}
	if !hedge || len(playback.Lines) < 2 {
		return playback, f.offers(ctx, target)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	own := make(chan bool, 1)
	go func() { own <- f.offers(ctx, target) }()
	select {
	case ok := <-own:
		return playback, ok
	case <-time.After(hedgeAfter):
	}
	others := make(chan source.Playback, 1)
	go func() {
		found, _ := f.firstPlayable(ctx, episode, playback, nil)
		others <- found
	}()
	for range 2 {
		select {
		case ok := <-own:
			if ok {
				return playback, true
			}
		case found := <-others:
			if found.Line.ID != playback.Line.ID {
				return found, true
			}
		}
	}
	return playback, false
}

// mediaOffers reports whether an address serves media rather than a picture or
// a page. Some lines answer with a .jpg URL that the CDN serves as an ISO base
// media file, and its Content-Type says image/jpeg all the same, so the
// leading bytes decide and the header only speaks when they say nothing. A
// still that is really a still fails on those bytes. The check carries the
// headers the source resolved the address with: a signed CDN answers a request
// without them with a 403, and that would rule out a line that plays.
func mediaOffers(ctx context.Context, target probeTarget) bool {
	if !playableURL(target.url) {
		return false
	}
	if snapshot, ok := recognizeHead(fetchHead(ctx, target)); ok {
		return snapshot
	}
	// A server that ignores the ranged request, or one whose first bytes
	// say nothing (a web page that names itself late), gets one more look
	// with the whole file offered.
	return fetchAndJudge(ctx, target)
}

// probeConcurrency is how many neighbouring lines are resolved and checked at
// once. A line that is dead costs the whole probe timeout before it is ruled
// out, so checking them one at a time spends the viewer's patience on the
// first dead line of a long list; more than a few at once only floods a CDN
// with requests that the winner cancels anyway.
const probeConcurrency = 3

// firstPlayable races the lines the source reported and takes the first that
// answers with media, resolving up to lineBudget of them. A line in passed, one
// that opened without a picture or failed on the engine, is not offered again.
// The first line to answer wins and the rest are cancelled, so a dead line no
// longer delays a live one behind it. The original playback stands when none
// answers.
func (f finder) firstPlayable(ctx context.Context, episode source.Episode, current source.Playback, passed []string) (source.Playback, error) {
	candidates := make([]source.Line, 0, lineBudget)
	for _, line := range current.Lines {
		if line.ID == "" || line.ID == current.Line.ID || passesOver(passed, line.ID) {
			continue
		}
		if len(candidates) == lineBudget {
			break
		}
		candidates = append(candidates, line)
	}
	if len(candidates) == 0 {
		return settledPlayback(current, passed), nil
	}
	if len(candidates) == 1 {
		// A race of one is not a race: the only line left is resolved and
		// checked on this goroutine, which is the common case of an episode
		// with two lines.
		next, err := f.resolve(ctx, episode, candidates[0].ID)
		if err == nil && f.offers(ctx, probeTarget{url: next.URL, headers: next.Headers}) {
			return next, nil
		}
		return settledPlayback(current, passed), nil
	}

	raceCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	// The channel holds one answer per candidate, so a line that answers after
	// the race is settled finishes its send and exits instead of blocking.
	answers := make(chan source.Playback, len(candidates))
	slots := make(chan struct{}, probeConcurrency)
	var pending sync.WaitGroup
	for _, line := range candidates {
		pending.Add(1)
		go func(line source.Line) {
			defer pending.Done()
			select {
			case slots <- struct{}{}:
			case <-raceCtx.Done():
				return
			}
			defer func() { <-slots }()
			next, err := f.resolve(raceCtx, episode, line.ID)
			if err != nil || !f.offers(raceCtx, probeTarget{url: next.URL, headers: next.Headers}) {
				return
			}
			select {
			case answers <- next:
			case <-raceCtx.Done():
			}
		}(line)
	}
	finished := make(chan struct{})
	go func() {
		pending.Wait()
		close(finished)
	}()

	select {
	case next := <-answers:
		// Cancelling stops the lines still in flight from downloading a
		// picture nobody is going to watch.
		cancel()
		return next, nil
	case <-finished:
	case <-ctx.Done():
	}
	// Every candidate is done, or the caller gave up. Either way an answer
	// that landed is taken: a line that answered as the race ended is a line
	// that plays, and dropping it would send the viewer to a worse one.
	select {
	case next := <-answers:
		cancel()
		return next, nil
	default:
	}
	cancel()
	pending.Wait()
	return settledPlayback(current, passed), nil
}

// settledPlayback is what stands when no neighbouring line answered: once a
// line has already been given up on, the episode has none left and the stage
// says so rather than opening the same stream again.
func settledPlayback(current source.Playback, passed []string) source.Playback {
	if len(passed) > 0 {
		return source.Playback{Lines: current.Lines}
	}
	return current
}

// passesOver reports whether id is one of the lines an episode already gave up
// on, which neither the resolve nor the walk over its lines offers again.
func passesOver(passed []string, id string) bool {
	for _, line := range passed {
		if line == id {
			return true
		}
	}
	return false
}

// lineBudget bounds how many neighbouring lines are resolved and checked
// before the original playback stands.
const lineBudget = 8

// headBytes is how many leading bytes tell media from a picture. It holds two
// MPEG-TS packets, because one sync byte is weak evidence and the repeat at
// 188 bytes is what makes a transport stream.
const headBytes = 376

// fetchHead reads the first bytes of a target with a ranged request.
func fetchHead(ctx context.Context, target probeTarget) head {
	probeCtx, cancel := context.WithTimeout(ctx, mediaProbeTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(probeCtx, http.MethodGet, target.url, nil)
	if err != nil {
		return head{err: err}
	}
	setProbeHeaders(request, target.probeHeaders())
	request.Header.Set("Range", "bytes=0-"+strconv.Itoa(headBytes-1))
	return readHead(probeCtx, request)
}

// fetchAndJudge asks for the whole address and judges by its opening bytes.
func fetchAndJudge(ctx context.Context, target probeTarget) bool {
	probeCtx, cancel := context.WithTimeout(ctx, mediaProbeTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(probeCtx, http.MethodGet, target.url, nil)
	if err != nil {
		return false
	}
	setProbeHeaders(request, target.probeHeaders())
	got := readHead(probeCtx, request)
	// Reading 64 bytes is enough to tell; the rest is not downloaded.
	if got.err != nil && len(got.body) == 0 {
		return false
	}
	answer, ok := recognizeHead(got)
	return ok && answer
}

// setProbeHeaders puts the source's headers on a probe request. Range is left
// to the caller: only the ranged probe asks for a slice.
func setProbeHeaders(request *http.Request, headers map[string]string) {
	for name, value := range headers {
		if value == "" || strings.EqualFold(name, "Host") || strings.EqualFold(name, "Content-Length") {
			continue
		}
		request.Header.Set(name, value)
	}
}

// head is what a request for the first bytes of an address showed.
type head struct {
	status int
	ctype  string
	body   []byte
	err    error
}

func readHead(ctx context.Context, request *http.Request) head {
	response, err := probeClient.Do(request.WithContext(ctx))
	if err != nil {
		return head{err: err}
	}
	defer response.Body.Close()
	// Each head reads into a buffer of its own. A pool would hand a second line
	// check the bytes the first one is still reading: a retry starts the next
	// resolve while the last one is walking its lines, so two reads overlap.
	body := make([]byte, headBytes)
	n, err := io.ReadAtLeast(response.Body, body, 1)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return head{err: err}
	}
	return head{
		status: response.StatusCode,
		ctype:  strings.ToLower(response.Header.Get("Content-Type")),
		body:   body[:n],
	}
}

// recognizeHead decides from the opening bytes first, then from the header.
// The second result is false when neither speaks, which asks the caller for a
// plain fetch. A playlist is allowed a byte order mark and leading blank lines
// before its tag: a CDN that serves the file from a text pipeline writes both,
// and the tag is what makes it a playlist, not its first byte.
func recognizeHead(got head) (bool, bool) {
	if got.status >= http.StatusBadRequest || got.err != nil {
		return false, true
	}
	prefix := string(got.body)
	opening := strings.TrimLeft(prefix, "\uFEFF \t\r\n")
	switch {
	case strings.HasPrefix(opening, "#EXTM3U") || strings.Contains(got.ctype, "mpegurl"):
		return true, true
	case isISOMedia(got.body):
		return true, true
	case isTransportStream(got.body):
		return true, true
	case hasPrefix(got.body, []byte("FLV\x01")):
		return true, true
	case hasPrefix(got.body, []byte{0x1A, 0x45, 0xDF, 0xA3}):
		// Matroska and WebM share one opening signature.
		return true, true
	case hasPrefix(got.body, []byte{0x89, 'P', 'N', 'G'}),
		hasPrefix(got.body, []byte{0xFF, 0xD8}),
		hasPrefix(got.body, []byte("GIF8")),
		hasPrefix(got.body, []byte("RIFF")) && strings.Contains(prefix, "WEBP"),
		hasPrefix(got.body, []byte("<svg")),
		hasPrefix(got.body, []byte("<?xml")):
		return false, true
	case looksLikeMarkup(got.body):
		return false, true
	case strings.HasPrefix(got.ctype, "image/"):
		return false, true
	case strings.HasPrefix(got.ctype, "video/"):
		return true, true
	case strings.HasPrefix(got.ctype, "text/html"):
		return false, true
	}
	return false, false
}

// isTransportStream reports an MPEG-TS file by its packet sync byte. The byte
// alone would be weak evidence, but the stream repeats it every 188 bytes, so
// a second packet is checked when the head is long enough to hold one.
func isTransportStream(body []byte) bool {
	if len(body) < 1 || body[0] != 0x47 {
		return false
	}
	const packetSize = 188
	return len(body) <= packetSize || body[packetSize] == 0x47
}

// isISOMedia reports the box layout of an mp4 or a fragmented mp4, whose
// first box is ftyp. Some CDNs prefix a small free box, so the opening boxes
// are walked rather than only the first four bytes checked.
func isISOMedia(body []byte) bool {
	for offset := 0; offset+8 <= len(body); {
		size := int(uint32(body[offset])<<24 | uint32(body[offset+1])<<16 | uint32(body[offset+2])<<8 | uint32(body[offset+3]))
		kind := string(body[offset+4 : offset+8])
		if kind == "ftyp" {
			return true
		}
		if kind != "free" && kind != "skip" && kind != "wide" {
			return false
		}
		if size < 8 {
			return false
		}
		offset += size
	}
	return false
}

// looksLikeMarkup reports the opening of a web page or an error document.
func looksLikeMarkup(body []byte) bool {
	trimmed := strings.TrimLeft(string(body), " \t\r\n")
	lower := strings.ToLower(trimmed)
	return strings.HasPrefix(lower, "<!doctype") || strings.HasPrefix(lower, "<html") ||
		strings.HasPrefix(lower, "{")
}

func hasPrefix(body, prefix []byte) bool {
	if len(body) < len(prefix) {
		return false
	}
	for i := range prefix {
		if body[i] != prefix[i] {
			return false
		}
	}
	return true
}
