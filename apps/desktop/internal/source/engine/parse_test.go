package engine

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"luvia/apps/desktop/internal/source"
)

// parseRule is the shape a rule takes when the upstream only ever names a page:
// the line carries an address nobody can play, and the parse block asks the
// service for the stream behind it.
const parseRule = `{
	"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
	"resolve": {
		"steps": [{"op": "request", "as": "res", "path": "/play/{payload}"}],
		"lines": {
			"from": "res.lines[*]",
			"fields": {"id": "id", "label": "label", "url": "url"},
			"parse": {
				"steps": [{"op": "request", "as": "parsed", "path": "/jx",
					"query": [{"key": "url", "value": "{target}"}]}],
				"address": "parsed.url"
			}
		}
	}
}`

// parseClient answers the resolve request with the page address a source hands
// out and the parse request with what the service settles it into, recording
// what the service was asked.
func parseClient(t *testing.T, page string, settled func(request *http.Request) *http.Response) (*http.Client, *[]string) {
	t.Helper()
	asked := &[]string{}
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if strings.HasSuffix(request.URL.Path, "/jx") {
			*asked = append(*asked, request.URL.Query().Get("url"))
			return settled(request), nil
		}
		return reply(http.StatusOK, `{"lines":[{"id":"a","label":"A","url":"`+page+`"}]}`), nil
	})}
	return client, asked
}

func TestResolveSettlesAPageThroughTheParseService(t *testing.T) {
	client, asked := parseClient(t, "https://sample.test/watch/1", func(*http.Request) *http.Response {
		return reply(http.StatusOK, `{"url":"https://cdn.test/stream/index.m3u8"}`)
	})
	built := buildSource(t, parseRule, client)
	playback, err := built.Resolve(context.Background(), source.Episode{
		Media: source.Ref{Source: "sample", ID: "s1"}, ID: "e1", Payload: "p1",
	}, "")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if playback.URL != "https://cdn.test/stream/index.m3u8" || playback.URLKind != "hls" {
		t.Fatalf("playback = %+v", playback)
	}
	if len(*asked) != 1 || (*asked)[0] != "https://sample.test/watch/1" {
		t.Fatalf("service was asked for %v", *asked)
	}
}

// A line that already names a stream is never sent out: the service would have
// nothing to settle, and asking it would only slow the switch down.
func TestResolveSkipsTheServiceForAPlayableLine(t *testing.T) {
	client, asked := parseClient(t, "https://cdn.test/a.mp4", func(*http.Request) *http.Response {
		return reply(http.StatusOK, `{"url":"https://cdn.test/should-not-be-used.m3u8"}`)
	})
	built := buildSource(t, parseRule, client)
	playback, err := built.Resolve(context.Background(), source.Episode{
		Media: source.Ref{Source: "sample", ID: "s1"}, ID: "e1", Payload: "p1",
	}, "")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if playback.URL != "https://cdn.test/a.mp4" || playback.URLKind != "mp4" {
		t.Fatalf("playback = %+v", playback)
	}
	if len(*asked) != 0 {
		t.Fatalf("service was asked for %v", *asked)
	}
}

func TestResolveFailsWhenTheServiceHasNoAddress(t *testing.T) {
	client, _ := parseClient(t, "https://sample.test/watch/1", func(*http.Request) *http.Response {
		return reply(http.StatusOK, `{"msg":"unsupported"}`)
	})
	built := buildSource(t, parseRule, client)
	_, err := built.Resolve(context.Background(), source.Episode{
		Media: source.Ref{Source: "sample", ID: "s1"}, ID: "e1", Payload: "p1",
	}, "")
	if kind, ok := source.KindOf(err); !ok || kind != source.ErrNoPlayableLine {
		t.Fatalf("kind = %v (%v)", kind, err)
	}
	if err == nil || !strings.Contains(err.Error(), "parse response has no address") {
		t.Fatalf("reason = %v", err)
	}
}

func TestResolveFailsWhenTheServiceAnswersAPage(t *testing.T) {
	client, _ := parseClient(t, "https://sample.test/watch/1", func(*http.Request) *http.Response {
		return reply(http.StatusOK, `{"url":"/player?token=1"}`)
	})
	built := buildSource(t, parseRule, client)
	_, err := built.Resolve(context.Background(), source.Episode{
		Media: source.Ref{Source: "sample", ID: "s1"}, ID: "e1", Payload: "p1",
	}, "")
	if kind, ok := source.KindOf(err); !ok || kind != source.ErrNoPlayableLine {
		t.Fatalf("kind = %v (%v)", kind, err)
	}
}

// The condition is what lets one rule settle only the lines that need it, and it
// overrides the guess made from the address itself: an upstream that serves a
// page under a `.mp4` name is settled, one that names a stream outright is not.
func TestResolveHonoursTheParseCondition(t *testing.T) {
	build := func(when string) source.Source {
		text := `{
		"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
		"resolve": {
			"steps": [{"op": "request", "as": "res", "path": "/play/{payload}"}],
			"lines": {
				"from": "res.lines[*]",
				"fields": {"id": "id", "url": "url"},
				"parse": {
					"when": ` + when + `,
					"steps": [{"op": "request", "as": "parsed", "path": "/jx"}],
					"address": "parsed.url"
				}
			}
		}
	}`
		client, _ := parseClient(t, "https://cdn.test/a.mp4", func(*http.Request) *http.Response {
			return reply(http.StatusOK, `{"url":"https://cdn.test/settled.m3u8"}`)
		})
		return buildSource(t, text, client)
	}
	cases := map[string]struct {
		when string
		want string
	}{
		"a condition that asks for it":    {`{"fn": "not", "args": [{"fn": "empty", "args": ["target"]}]}`, "https://cdn.test/settled.m3u8"},
		"a condition that passes it over": {`{"fn": "empty", "args": ["target"]}`, "https://cdn.test/a.mp4"},
	}
	for name, testCase := range cases {
		playback, err := build(testCase.when).Resolve(context.Background(), source.Episode{
			Media: source.Ref{Source: "sample", ID: "s1"}, ID: "e1", Payload: "p1",
		}, "")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if playback.URL != testCase.want {
			t.Fatalf("%s: url = %q, want %q", name, playback.URL, testCase.want)
		}
	}
}

// A service that answers the address under a nested key is the common shape, so
// the selector is what tells the two apart rather than a special case.
func TestResolveReadsANestedParseAnswer(t *testing.T) {
	rule := `{
		"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
		"resolve": {
			"steps": [{"op": "request", "as": "res", "path": "/play/{payload}"}],
			"lines": {
				"from": "res.lines[*]",
				"fields": {"id": "id", "url": "url"},
				"parse": {
					"steps": [{"op": "request", "as": "parsed", "path": "/jx"}],
					"address": "parsed.data.url",
					"urlKind": "hls"
				}
			}
		}
	}`
	client, _ := parseClient(t, "https://sample.test/watch/1", func(*http.Request) *http.Response {
		return reply(http.StatusOK, `{"code":200,"data":{"url":"https://cdn.test/nested/index.m3u8"}}`)
	})
	built := buildSource(t, rule, client)
	playback, err := built.Resolve(context.Background(), source.Episode{
		Media: source.Ref{Source: "sample", ID: "s1"}, ID: "e1", Payload: "p1",
	}, "")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if playback.URL != "https://cdn.test/nested/index.m3u8" || playback.URLKind != "hls" {
		t.Fatalf("playback = %+v", playback)
	}
}

// An upstream that hands out a ticket and an address that names a page needs
// both phases: the exchange settles the ticket, and the service settles the
// page it returns.
func TestResolveSettlesAnExchangedAddress(t *testing.T) {
	rule := `{
		"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
		"resolve": {
			"steps": [{"op": "request", "as": "res", "path": "/play/{payload}"}],
			"lines": {
				"from": "res.lines[*]",
				"fields": {"id": "id", "url": "url", "ticket": "ticket"},
				"exchange": {"ticket": "ticket", "request": {"path": "/line"}, "url": "line.url"},
				"parse": {
					"steps": [{"op": "request", "as": "parsed", "path": "/jx"}],
					"address": "parsed.url"
				}
			}
		}
	}`
	var asked []string
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(request.URL.Path, "/jx"):
			asked = append(asked, "parse")
			return reply(http.StatusOK, `{"url":"https://cdn.test/final.m3u8"}`), nil
		case strings.HasSuffix(request.URL.Path, "/line"):
			asked = append(asked, "exchange")
			return reply(http.StatusOK, `{"line":{"url":"https://sample.test/watch/t1"}}`), nil
		default:
			return reply(http.StatusOK, `{"lines":[{"id":"a","url":"resolve://t1","ticket":"t1"}]}`), nil
		}
	})}
	built := buildSource(t, rule, client)
	playback, err := built.Resolve(context.Background(), source.Episode{
		Media: source.Ref{Source: "sample", ID: "s1"}, ID: "e1", Payload: "p1",
	}, "")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if playback.URL != "https://cdn.test/final.m3u8" {
		t.Fatalf("playback = %+v", playback)
	}
	if len(asked) != 2 || asked[0] != "exchange" || asked[1] != "parse" {
		t.Fatalf("phases ran as %v", asked)
	}
}

// One line the service cannot settle must not cost the episode: the engine keeps
// walking the other lines, as it does for any line that gives no address.
func TestResolveMovesOnWhenOneLineIsNotSettleable(t *testing.T) {
	rule := `{
		"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
		"resolve": {
			"steps": [{"op": "request", "as": "res", "path": "/play/{payload}"}],
			"lines": {
				"from": "res.lines[*]",
				"fields": {"id": "id", "url": "url"},
				"parse": {
					"steps": [{"op": "request", "as": "parsed", "path": "/jx",
						"query": [{"key": "url", "value": "{target}"}]}],
					"address": "parsed.url"
				}
			}
		}
	}`
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if strings.HasSuffix(request.URL.Path, "/jx") {
			if strings.Contains(request.URL.Query().Get("url"), "broken") {
				return reply(http.StatusOK, `{"msg":"unsupported"}`), nil
			}
			return reply(http.StatusOK, `{"url":"https://cdn.test/ok.m3u8"}`), nil
		}
		return reply(http.StatusOK, `{"lines":[{"id":"a","url":"https://sample.test/watch/broken"},
			{"id":"b","url":"https://sample.test/watch/fine"}]}`), nil
	})}
	built := buildSource(t, rule, client)
	playback, err := built.Resolve(context.Background(), source.Episode{
		Media: source.Ref{Source: "sample", ID: "s1"}, ID: "e1", Payload: "p1",
	}, "")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if playback.URL != "https://cdn.test/ok.m3u8" || playback.Line.ID != "b" {
		t.Fatalf("playback = %+v", playback)
	}
}
