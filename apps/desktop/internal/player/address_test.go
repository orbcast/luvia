package player

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"luvia/apps/desktop/internal/source"
)

// isoHead is the opening of an ISO base media file: a size, then ftyp.
var isoHead = append([]byte{0x00, 0x00, 0x00, 0x20}, []byte("ftypisom\x00\x00\x02\x00isomiso2avc1mp41")...)

// mediaServer answers media on /good, a JPEG on /poster and refuses anything
// that arrives without the Referer a signed CDN demands. Every request is kept
// so a test can read what headers it carried.
type mediaServer struct {
	*httptest.Server
	mu       sync.Mutex
	asked    []http.Header
	refusals atomic.Int32
}

func newMediaServer(t *testing.T, referer string) *mediaServer {
	t.Helper()
	media := &mediaServer{}
	media.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		media.mu.Lock()
		media.asked = append(media.asked, r.Header.Clone())
		media.mu.Unlock()
		if referer != "" && r.Header.Get("Referer") != referer {
			media.refusals.Add(1)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/poster") {
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F'})
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write(isoHead)
	}))
	t.Cleanup(media.Close)
	return media
}

// headers reads what the last request carried.
func (m *mediaServer) last() http.Header {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.asked) == 0 {
		return nil
	}
	return m.asked[len(m.asked)-1]
}

// A probe of a signed CDN has to carry the headers the source resolved the
// address with. Without them the CDN answers 403 and a line that plays is ruled
// out, which is how an episode that resolves fine still shows a black stage.
func TestMediaOffersCarriesTheResolvedHeaders(t *testing.T) {
	media := newMediaServer(t, "https://signed.test/watch")
	target := probeTarget{url: media.URL + "/good.mp4", headers: map[string]string{
		"Referer":    "https://signed.test/watch",
		"User-Agent": "SignedProbe/1.0",
	}}
	if !mediaOffers(context.Background(), target) {
		t.Fatal("a line that answers with media under its headers must be offered")
	}
	if got := media.refusals.Load(); got != 0 {
		t.Fatalf("%d requests arrived without the Referer", got)
	}
	last := media.last()
	if last.Get("Referer") != "https://signed.test/watch" {
		t.Fatalf("Referer = %q", last.Get("Referer"))
	}
	if last.Get("User-Agent") != "SignedProbe/1.0" {
		t.Fatalf("User-Agent = %q, want the source's", last.Get("User-Agent"))
	}
}

// Without the headers the same address is refused, which is the failure the
// headers exist to avoid: the check has to judge the address, not its own
// anonymity.
func TestMediaOffersWithoutHeadersIsRefused(t *testing.T) {
	media := newMediaServer(t, "https://signed.test/watch")
	if mediaOffers(context.Background(), probeTarget{url: media.URL + "/good.mp4"}) {
		t.Fatal("a 403 must not be taken for media")
	}
	if got := media.refusals.Load(); got == 0 {
		t.Fatal("the probe carried a Referer it was never given")
	}
}

// A probe with no User-Agent of its own still sends a browser one: an empty
// User-Agent is not what a player sends, and some CDNs answer it with a 403.
func TestProbeSendsABrowserUserAgentByDefault(t *testing.T) {
	media := newMediaServer(t, "")
	if !mediaOffers(context.Background(), probeTarget{url: media.URL + "/good.mp4"}) {
		t.Fatal("plain media must be offered")
	}
	if got := media.last().Get("User-Agent"); !strings.Contains(got, "Mozilla/5.0") {
		t.Fatalf("User-Agent = %q, want a browser one", got)
	}
}

// A poster that claims to be an mp4 is still a poster: the opening bytes decide
// before the Content-Type does.
func TestMediaOffersRejectsAPosterThatClaimsMedia(t *testing.T) {
	media := newMediaServer(t, "")
	if mediaOffers(context.Background(), probeTarget{url: media.URL + "/poster.mp4"}) {
		t.Fatal("a JPEG must not be taken for a stream")
	}
}

// A redirect must not drop what the line was fetched with: a signed CDN answers
// with a 302 to its own edge and refuses the request that arrives there without
// the Referer the original carried.
func TestProbeKeepsItsHeadersAcrossARedirect(t *testing.T) {
	var edge http.Header
	edgeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		edge = r.Header.Clone()
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write(isoHead)
	}))
	defer edgeServer.Close()
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, edgeServer.URL+"/edge.mp4", http.StatusFound)
	}))
	defer front.Close()

	target := probeTarget{url: front.URL + "/good.mp4", headers: map[string]string{
		"Referer":    "https://signed.test/watch",
		"User-Agent": "SignedProbe/1.0",
	}}
	if !mediaOffers(context.Background(), target) {
		t.Fatal("the edge serves media, so the line must be offered")
	}
	if edge.Get("Referer") != "https://signed.test/watch" {
		t.Fatalf("edge Referer = %q, want the original", edge.Get("Referer"))
	}
	if edge.Get("User-Agent") != "SignedProbe/1.0" {
		t.Fatalf("edge User-Agent = %q, want the original", edge.Get("User-Agent"))
	}
	// The edge serves the same object, so the ranged probe stays ranged.
	if got := edge.Get("Range"); got == "" {
		t.Fatal("the ranged probe lost its Range on the redirect")
	}
}

// A redirect to another host must not carry the session cookie with it: the
// probe would hand the credential to whoever the address points at.
func TestProbeDoesNotForwardACookieToAnotherHost(t *testing.T) {
	var edge http.Header
	edgeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		edge = r.Header.Clone()
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write(isoHead)
	}))
	defer edgeServer.Close()
	// A different name for the same loopback address: the probe has to treat
	// it as another host, the way a CDN edge on its own domain would be.
	elsewhere := strings.Replace(edgeServer.URL, "127.0.0.1", "localhost", 1)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere+"/edge.mp4", http.StatusFound)
	}))
	defer front.Close()

	target := probeTarget{url: front.URL + "/good.mp4", headers: map[string]string{
		"Referer": "https://signed.test/watch",
		"Cookie":  "ai_movie_session=tok-1",
	}}
	if !mediaOffers(context.Background(), target) {
		t.Fatal("the edge serves media, so the line must be offered")
	}
	if got := edge.Get("Cookie"); got != "" {
		t.Fatalf("edge Cookie = %q, want it dropped", got)
	}
	if edge.Get("Referer") != "https://signed.test/watch" {
		t.Fatalf("edge Referer = %q, want the original", edge.Get("Referer"))
	}
}

// The head checks recognize the container formats a direct line serves, not only
// an mp4 and a playlist: a transport stream, an FLV and a Matroska file are all
// media, and a playlist may open on a byte order mark.
func TestRecognizeHeadKnowsTheContainerFormats(t *testing.T) {
	cases := map[string]struct {
		got  head
		want bool
	}{
		"playlist": {head{status: 200, body: []byte("#EXTM3U\n#EXTINF:4,\nseg.ts\n")}, true},
		"playlist with a byte order mark": {
			head{status: 200, body: []byte("\uFEFF\n\n#EXTM3U\n#EXTINF:4,\nseg.ts\n")}, true,
		},
		"transport stream": {head{status: 200, body: transportStream()}, true},
		"flv":              {head{status: 200, body: append([]byte("FLV\x01"), make([]byte, 16)...)}, true},
		"matroska":         {head{status: 200, body: append([]byte{0x1A, 0x45, 0xDF, 0xA3}, make([]byte, 16)...)}, true},
		"mp4":              {head{status: 200, body: isoHead}, true},
		"jpeg":             {head{status: 200, body: []byte{0xFF, 0xD8, 0xFF, 0xE0}}, false},
		"html":             {head{status: 200, body: []byte("<!DOCTYPE html><html>")}, false},
		"forbidden":        {head{status: 403, body: nil}, false},
	}
	for name, test := range cases {
		got, known := recognizeHead(test.got)
		if !known {
			t.Fatalf("%s: the head was not recognized at all", name)
		}
		if got != test.want {
			t.Fatalf("%s: recognizeHead = %v, want %v", name, got, test.want)
		}
	}
}

// transportStream is two MPEG-TS packets, whose sync byte repeats every 188
// bytes: one sync byte alone is weak evidence.
func transportStream() []byte {
	body := make([]byte, 376)
	for offset := 0; offset < len(body); offset += 188 {
		body[offset] = 0x47
	}
	return body
}

// raceSource answers each line with an address on a server the test drives, and
// records what it was asked in order.
type raceSource struct {
	addresses map[string]string
	delay     map[string]time.Duration
	mu        sync.Mutex
	asked     []string
	cancelled atomic.Int32
}

func (s *raceSource) ID() string   { return "race" }
func (s *raceSource) Name() string { return "Race" }

func (s *raceSource) Home(context.Context) (source.Home, error) { return source.Home{}, nil }
func (s *raceSource) List(context.Context, source.ListQuery) (source.Page, error) {
	return source.Page{}, nil
}
func (s *raceSource) Updates(context.Context, source.Day) ([]source.Update, error) { return nil, nil }
func (s *raceSource) Detail(context.Context, source.Ref) (source.Detail, error) {
	return source.Detail{}, nil
}
func (s *raceSource) Episodes(context.Context, source.Ref) ([]source.Episode, error) {
	return nil, nil
}

func (s *raceSource) Resolve(ctx context.Context, _ source.Episode, line string) (source.Playback, error) {
	s.mu.Lock()
	s.asked = append(s.asked, line)
	delay := s.delay[line]
	s.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			s.cancelled.Add(1)
			return source.Playback{}, ctx.Err()
		}
	}
	address, ok := s.addresses[line]
	if !ok {
		return source.Playback{}, &source.Error{Kind: source.ErrNoPlayableLine, Source: s.ID(), Op: "resolve"}
	}
	return source.Playback{
		URL:   address,
		Line:  source.Line{ID: line, Label: line},
		Lines: s.lines(),
	}, nil
}

func (s *raceSource) lines() []source.Line {
	lines := make([]source.Line, 0, len(s.addresses))
	for id := range s.addresses {
		lines = append(lines, source.Line{ID: id, Label: id})
	}
	return lines
}

// The lines are raced, not walked: a live line behind a dead one is opened
// without waiting for the dead line's probe to time out, which is what a viewer
// on a black stage notices.
func TestFirstPlayableDoesNotWaitForADeadLine(t *testing.T) {
	media := newMediaServer(t, "")
	dead := newMediaServer(t, "https://signed.test/watch")
	src := &raceSource{
		addresses: map[string]string{
			// The first line answers, but never with media: it is the line
			// that gave no picture.
			"dead": dead.URL + "/poster.mp4",
			"live": media.URL + "/good.mp4",
		},
		// The dead line takes most of the probe timeout to answer at all.
		delay: map[string]time.Duration{"dead": mediaProbeTimeout / 2},
	}
	current := source.Playback{
		Line:  source.Line{ID: "dead"},
		Lines: []source.Line{{ID: "dead", Label: "dead"}, {ID: "live", Label: "live"}},
	}
	started := time.Now()
	next, err := asking(src).firstPlayable(context.Background(), source.Episode{ID: "e1"}, current, nil)
	if err != nil {
		t.Fatalf("firstPlayable: %v", err)
	}
	if next.Line.ID != "live" {
		t.Fatalf("settled on line %q, want the live one", next.Line.ID)
	}
	// A serial walk would have spent the dead line's delay first. The race
	// starts both at once, so the live line lands well before the dead one
	// answers.
	if elapsed := time.Since(started); elapsed >= mediaProbeTimeout/2 {
		t.Fatalf("the live line waited %v for the dead one", elapsed)
	}
}

// A line that answered after the race was settled is cancelled, so its probe
// does not go on downloading a picture nobody is going to watch.
func TestFirstPlayableCancelsTheLosingLines(t *testing.T) {
	media := newMediaServer(t, "")
	src := &raceSource{
		addresses: map[string]string{
			"fast":   media.URL + "/good.mp4",
			"slow":   media.URL + "/good.mp4",
			"slower": media.URL + "/good.mp4",
		},
		delay: map[string]time.Duration{"slow": time.Second, "slower": time.Second},
	}
	current := source.Playback{
		Lines: []source.Line{{ID: "fast", Label: "fast"}, {ID: "slow", Label: "slow"}, {ID: "slower", Label: "slower"}},
	}
	next, err := asking(src).firstPlayable(context.Background(), source.Episode{ID: "e1"}, current, nil)
	if err != nil {
		t.Fatalf("firstPlayable: %v", err)
	}
	if next.Line.ID != "fast" {
		t.Fatalf("settled on line %q, want the fast one", next.Line.ID)
	}
	// The losing resolves are cancelled rather than awaited: the wait that
	// follows is bounded by the probe, not by the slowest line's own delay.
	deadline := time.Now().Add(mediaProbeTimeout)
	for src.cancelled.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := src.cancelled.Load(); got < 2 {
		t.Fatalf("%d losing lines were cancelled, want both", got)
	}
}

// A caller that gives up cancels the race, and the lines still running are
// abandoned rather than left to finish on their own.
func TestFirstPlayableGivesUpWithItsCaller(t *testing.T) {
	media := newMediaServer(t, "")
	src := &raceSource{
		addresses: map[string]string{"a": media.URL + "/good.mp4", "b": media.URL + "/good.mp4"},
		delay:     map[string]time.Duration{"a": 2 * time.Second, "b": 2 * time.Second},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	current := source.Playback{Lines: []source.Line{{ID: "a", Label: "a"}, {ID: "b", Label: "b"}}}
	next, err := asking(src).firstPlayable(ctx, source.Episode{ID: "e1"}, current, nil)
	if err != nil {
		t.Fatalf("firstPlayable: %v", err)
	}
	if next.URL != "" {
		t.Fatalf("a race nobody won returned %q", next.URL)
	}
	if got := src.cancelled.Load(); got != 2 {
		t.Fatalf("%d lines were cancelled, want both", got)
	}
}

// An episode whose lines were all given up on settles with no address, so the
// stage says so instead of opening the same stream again.
func TestFirstPlayableSettlesWhenEveryLineWasPassedOver(t *testing.T) {
	media := newMediaServer(t, "")
	src := &raceSource{addresses: map[string]string{"a": media.URL + "/good.mp4"}}
	current := source.Playback{Lines: []source.Line{{ID: "a", Label: "a"}}}
	next, err := asking(src).firstPlayable(context.Background(), source.Episode{ID: "e1"}, current, []string{"a"})
	if err != nil {
		t.Fatalf("firstPlayable: %v", err)
	}
	if next.URL != "" {
		t.Fatalf("a line already passed over was opened again: %+v", next)
	}
	if len(next.Lines) != 1 {
		t.Fatalf("the lines must stay for the panel, got %+v", next.Lines)
	}
}

// A line list longer than the budget is cut at the budget, so a source that
// reports a hundred lines does not turn a failure into a hundred probes.
func TestFirstPlayableStopsAtTheLineBudget(t *testing.T) {
	media := newMediaServer(t, "")
	src := &raceSource{addresses: map[string]string{}, delay: map[string]time.Duration{}}
	lines := make([]source.Line, 0, lineBudget+3)
	for i := 0; i < lineBudget+3; i++ {
		id := "line" + string(rune('a'+i))
		src.addresses[id] = media.URL + "/poster.mp4"
		lines = append(lines, source.Line{ID: id, Label: id})
	}
	current := source.Playback{Lines: lines}
	if _, err := asking(src).firstPlayable(context.Background(), source.Episode{ID: "e1"}, current, nil); err != nil {
		t.Fatalf("firstPlayable: %v", err)
	}
	src.mu.Lock()
	defer src.mu.Unlock()
	if len(src.asked) != lineBudget {
		t.Fatalf("%d lines were probed, want the budget of %d", len(src.asked), lineBudget)
	}
}

// asking is a finder that remembers nothing and checks addresses itself.
func asking(src source.Source) finder { return finder{resolve: src.Resolve, offers: mediaOffers} }
