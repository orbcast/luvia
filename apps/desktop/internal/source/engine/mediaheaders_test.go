package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"luvia/apps/desktop/internal/source"
)

// headersRule serves a catalogue whose playback address sits on the catalogue's
// own host, so a session cookie belongs on it, and declares the media headers a
// signed CDN would demand.
const headersRule = `{
	"schemaVersion": 1, "id": "signed", "name": "Signed", "baseURL": "%s",
	"http": {"headers": [
		{"name": "User-Agent", "value": "SignedProbe/1.0"},
		{"name": "Referer", "value": "https://signed.test/watch"},
		{"name": "Origin", "value": "https://signed.test"},
		{"name": "Accept", "value": "application/json"},
		{"name": "x-client-version", "value": "9"}
	]},
	"resolve": {
		"steps": [{"op": "request", "as": "res", "path": "/play/{payload}"}],
		"lines": {
			"from": "res.lines[*]",
			"fields": {"id": "id", "url": "url", "label": "label"}
		}
	}
}`

// mediaRequest is one request the fake upstream was asked, kept so a test can
// read what headers it carried.
type mediaRequest struct {
	path    string
	headers http.Header
}

// headersUpstream answers the catalogue and the CDN it points at, and records
// every request so a test can read the headers each one arrived with.
func headersUpstream(t *testing.T, address func(server string) string) (*httptest.Server, *[]mediaRequest) {
	t.Helper()
	asked := &[]mediaRequest{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, mediaRequest{path: r.URL.Path, headers: r.Header.Clone()})
		if strings.HasPrefix(r.URL.Path, "/play/") {
			_, _ = w.Write([]byte(`{"lines":[{"id":"a","label":"A","url":"` + address("") + `"}]}`))
			return
		}
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:4,\nseg0.ts\n"))
	}))
	t.Cleanup(server.Close)
	return server, asked
}

func resolveOnce(t *testing.T, built source.Source) source.Playback {
	t.Helper()
	playback, err := built.Resolve(context.Background(), source.Episode{
		Media: source.Ref{Source: "signed", ID: "s1"}, ID: "e1", Payload: "p1",
	}, "")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	return playback
}

// The address a line resolves to has to be fetched with the headers a browser
// would send to the site's own player: the rule's media headers are inherited,
// and the API-only ones are not, because a CDN has no use for an Accept of
// application/json or a client-version header.
func TestResolveCarriesTheRulesMediaHeaders(t *testing.T) {
	var server string
	upstream, _ := headersUpstream(t, func(string) string { return server + "/stream/one.m3u8" })
	server = upstream.URL
	built := buildSource(t, strings.Replace(headersRule, "%s", upstream.URL, 1), upstream.Client())
	playback := resolveOnce(t, built)

	for name, want := range map[string]string{
		"User-Agent": "SignedProbe/1.0",
		"Referer":    "https://signed.test/watch",
		"Origin":     "https://signed.test",
	} {
		if got := playback.Headers[name]; got != want {
			t.Fatalf("playback header %s = %q, want %q (all: %v)", name, got, want, playback.Headers)
		}
	}
	for _, name := range []string{"Accept", "x-client-version"} {
		if got, ok := playback.Headers[name]; ok {
			t.Fatalf("playback header %s = %q, want it left to the API request", name, got)
		}
	}
}

// A line may declare headers of its own, rendered against that line, and they
// win over what the rule contributes: the Referer a signed CDN checks is the
// page the line was listed on, not the catalogue's API.
func TestResolveRendersALinesPlaybackHeaders(t *testing.T) {
	var server string
	upstream, _ := headersUpstream(t, func(string) string { return server + "/stream/one.m3u8" })
	server = upstream.URL
	text := strings.Replace(headersRule, "%s", upstream.URL, 1)
	text = strings.Replace(text, `"fields": {"id": "id", "url": "url", "label": "label"}`,
		`"fields": {"id": "id", "url": "url", "label": "label"},
		"playbackHeaders": [
			{"name": "Referer", "value": "https://signed.test/watch/{item.label}"},
			{"name": "x-line", "value": "line-{index}"}
		]`, 1)
	built := buildSource(t, text, upstream.Client())
	playback := resolveOnce(t, built)

	if got, want := playback.Headers["Referer"], "https://signed.test/watch/A"; got != want {
		t.Fatalf("Referer = %q, want %q", got, want)
	}
	if got, want := playback.Headers["x-line"], "line-1"; got != want {
		t.Fatalf("x-line = %q, want %q", got, want)
	}
	if got, want := playback.Headers["User-Agent"], "SignedProbe/1.0"; got != want {
		t.Fatalf("User-Agent = %q, want the rule's %q kept", got, want)
	}
}

// A rule that declares no User-Agent still hands the player one: an empty one is
// not what a browser sends, and some CDNs answer it with a 403.
func TestResolveFillsInABrowserUserAgent(t *testing.T) {
	var server string
	upstream, _ := headersUpstream(t, func(string) string { return server + "/stream/one.m3u8" })
	server = upstream.URL
	text := `{
		"schemaVersion": 1, "id": "plain", "name": "Plain", "baseURL": "%s",
		"resolve": {
			"steps": [{"op": "request", "as": "res", "path": "/play/{payload}"}],
			"lines": {"from": "res.lines[*]", "fields": {"id": "id", "url": "url"}}
		}
	}`
	built := buildSource(t, strings.Replace(text, "%s", upstream.URL, 1), upstream.Client())
	playback := resolveOnce(t, built)
	if got := playback.Headers["User-Agent"]; !strings.Contains(got, "Mozilla/5.0") {
		t.Fatalf("User-Agent = %q, want a browser one", got)
	}
}

// A playback address on the catalogue's own host is fetched with the session
// cookie, and one on another host is not: a CDN was never given the cookie and
// has no business receiving it.
func TestResolveSendsTheSessionCookieOnlyToTheCatalogueHost(t *testing.T) {
	asked := make(chan http.Header, 4)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/users/anonymous":
			http.SetCookie(w, &http.Cookie{Name: "ai_movie_session", Value: "tok-1", Path: "/"})
			_, _ = w.Write([]byte(`{"ok":true}`))
		case strings.HasPrefix(r.URL.Path, "/play/"):
			own := "http://" + r.Host + "/own.m3u8"
			_, _ = w.Write([]byte(`{"lines":[{"id":"own","url":"` + own + `"},
				{"id":"far","url":"https://cdn.test/far.m3u8"}]}`))
		default:
			asked <- r.Header.Clone()
			_, _ = w.Write([]byte("#EXTM3U\n"))
		}
	}))
	defer upstream.Close()
	text := `{
		"schemaVersion": 1, "id": "own", "name": "Own", "baseURL": "%s",
		"session": {"request": {"method": "POST", "path": "/v1/users/anonymous"},
			"cookie": "ai_movie_session"},
		"resolve": {
			"steps": [{"op": "request", "as": "res", "path": "/play/{payload}"}],
			"lines": {"from": "res.lines[*]", "fields": {"id": "id", "url": "url"}}
		}
	}`
	built := buildSource(t, strings.Replace(text, "%s", upstream.URL, 1), upstream.Client())

	playback := resolveOnce(t, built)
	if got := playback.Headers["Cookie"]; got != "ai_movie_session=tok-1" {
		t.Fatalf("own-host Cookie = %q, want the session's", got)
	}

	far, err := built.Resolve(context.Background(), source.Episode{
		Media: source.Ref{Source: "own", ID: "s1"}, ID: "e1", Payload: "p1",
	}, "far")
	if err != nil {
		t.Fatalf("resolve far: %v", err)
	}
	if got, ok := far.Headers["Cookie"]; ok {
		t.Fatalf("other-host Cookie = %q, want none", got)
	}
}
