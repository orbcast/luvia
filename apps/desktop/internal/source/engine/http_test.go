package engine

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/source/rule"
)

// roundTripFunc lets a test answer HTTP without a server.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func reply(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func buildSource(t *testing.T, text string, client *http.Client) source.Source {
	t.Helper()
	parsed, err := rule.Decode([]byte(text))
	if err != nil {
		t.Fatalf("decode rule: %v", err)
	}
	built, err := New(parsed, Options{Client: client})
	if err != nil {
		t.Fatalf("build source: %v", err)
	}
	return built
}

const homeRule = `{
	"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
	"home": {
		"steps": [{"op": "request", "as": "res", "path": "/v1/home"}],
		"output": {"from": "res.sections[*]", "fields": {"id": "id", "title": "title"},
			"cards": {"from": "cards[*]", "fields": {"id": "id", "title": "title"}}}
	}
}`

func TestHomeClassifiesUpstreamFailures(t *testing.T) {
	cases := map[string]struct {
		status int
		body   string
		kind   source.ErrorKind
	}{
		"unauthorized": {http.StatusUnauthorized, `{}`, source.ErrUnauthorized},
		"forbidden":    {http.StatusForbidden, `{}`, source.ErrUnauthorized},
		"not found":    {http.StatusNotFound, `{}`, source.ErrNotFound},
		"rate limited": {http.StatusTooManyRequests, `{}`, source.ErrRateLimited},
		"server error": {http.StatusBadGateway, `upstream exploded`, source.ErrNetwork},
		"not json":     {http.StatusOK, `<html>`, source.ErrInvalidResponse},
		"empty body":   {http.StatusOK, ``, source.ErrInvalidResponse},
	}
	for name, testCase := range cases {
		body := testCase.body
		client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return reply(testCase.status, body), nil
		})}
		built := buildSource(t, homeRule, client)
		_, err := built.Home(context.Background())
		if err == nil {
			t.Fatalf("%s: want an error", name)
		}
		if kind, ok := source.KindOf(err); !ok || kind != testCase.kind {
			t.Fatalf("%s: kind = %v (%v)", name, kind, err)
		}
		var diagnostic *source.Error
		if !errors.As(err, &diagnostic) || diagnostic.Source != "sample" || diagnostic.Op != "home" {
			t.Fatalf("%s: diagnostic = %#v", name, diagnostic)
		}
	}
}

func TestHomeRetriesServerErrors(t *testing.T) {
	var mu sync.Mutex
	attempts := 0
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		attempts++
		if attempts < 3 {
			return reply(http.StatusInternalServerError, `{}`), nil
		}
		return reply(http.StatusOK, `{"sections":[]}`), nil
	})}
	built := buildSource(t, homeRule, client)
	home, err := built.Home(context.Background())
	if err != nil {
		t.Fatalf("home after retries: %v", err)
	}
	if len(home.Sections) != 0 {
		t.Fatalf("sections = %+v", home.Sections)
	}
	if attempts != 3 {
		t.Fatalf("attempts = %d, want 3", attempts)
	}
}

func TestHomeStopsOnCancelledContext(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		<-request.Context().Done()
		return nil, request.Context().Err()
	})}
	built := buildSource(t, homeRule, client)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := built.Home(ctx)
	if kind, ok := source.KindOf(err); !ok || kind != source.ErrCanceled {
		t.Fatalf("kind = %v (%v)", kind, err)
	}

	ctx, cancel = context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := built.Home(ctx); err == nil {
		t.Fatal("a deadline must fail the call")
	} else if kind, ok := source.KindOf(err); !ok || kind != source.ErrTimeout {
		t.Fatalf("timeout kind = %v (%v)", kind, err)
	}
}

func TestRequestSendsSignedBodyAndHeaders(t *testing.T) {
	var captured *http.Request
	var capturedBody string
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		encoded, _ := io.ReadAll(request.Body)
		captured, capturedBody = request, string(encoded)
		return reply(http.StatusOK, `{"list":[]}`), nil
	})}
	text := `{
		"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
		"http": {"headers": [{"name": "x-static", "value": "1"}]},
		"sign": {"secret": "s", "message": "{method} {path} {timestamp} {nonce}",
			"headers": [{"name": "x-signature", "value": "{signature}"}]},
		"list": {
			"steps": [{"op": "request", "as": "res", "method": "POST", "path": "/v1/items",
				"headers": [{"name": "x-step", "value": "{keyword}"}],
				"body": {"page": {"template": "{page}"}, "keyword": {"template": "{keyword}"}}}],
			"output": {"from": "res", "cards": {"from": "list[*]", "fields": {"id": "id", "title": "title"}}}
		}
	}`
	built := buildSource(t, text, client)
	if _, err := built.List(context.Background(), source.ListQuery{Keyword: "hello", Page: 3}); err != nil {
		t.Fatalf("list: %v", err)
	}
	if captured == nil {
		t.Fatal("no request captured")
	}
	if captured.Method != http.MethodPost {
		t.Fatalf("method = %s", captured.Method)
	}
	if got := captured.Header.Get("Content-Type"); got != "application/json" {
		t.Fatalf("content type = %q", got)
	}
	if captured.Header.Get("x-static") != "1" || captured.Header.Get("x-step") != "hello" {
		t.Fatalf("headers = %v", captured.Header)
	}
	if captured.Header.Get("x-signature") == "" {
		t.Fatalf("signed request has no signature header: %v", captured.Header)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(capturedBody), &body); err != nil {
		t.Fatalf("body %q: %v", capturedBody, err)
	}
	if body["page"] != "3" || body["keyword"] != "hello" {
		t.Fatalf("body = %v", body)
	}
}

// A rule that names a secret the machine has no value for fails as a missing
// credential, not as a refusal from upstream: the reader can fix it, so the app
// says which key to fill in instead of blaming the site.
func TestSignedRequestWithoutSecretIsAMissingCredential(t *testing.T) {
	t.Setenv("LUVIA_TEST_SIGN_SECRET", "")
	os.Unsetenv("LUVIA_TEST_SIGN_SECRET")
	sent := false
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		sent = true
		return reply(http.StatusOK, `{"sections":[]}`), nil
	})}
	text := `{
		"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
		"sign": {"secret": "${env:LUVIA_TEST_SIGN_SECRET}", "message": "{method} {path}",
			"headers": [{"name": "x-signature", "value": "{signature}"}]},
		"home": {
			"steps": [{"op": "request", "as": "res", "path": "/v1/home"}],
			"output": {"from": "res.sections[*]", "fields": {"id": "id", "title": "title"},
				"cards": {"from": "cards[*]", "fields": {"id": "id", "title": "title"}}}
		}
	}`
	built := buildSource(t, text, client)
	_, err := built.Home(context.Background())
	if kind, ok := source.KindOf(err); !ok || kind != source.ErrMissingCredential {
		t.Fatalf("missing secret kind = %v (%v)", kind, err)
	}
	if !strings.Contains(err.Error(), "LUVIA_TEST_SIGN_SECRET") {
		t.Fatalf("error must name the missing variable: %v", err)
	}
	if sent {
		t.Fatal("a request must not leave with an unresolved secret")
	}
}

func TestSignedRequestExpandsSecretFromEnvironment(t *testing.T) {
	t.Setenv("LUVIA_TEST_SIGN_SECRET", "hunter2")
	var captured *http.Request
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		captured = request
		return reply(http.StatusOK, `{"sections":[]}`), nil
	})}
	text := `{
		"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
		"sign": {"secret": "${env:LUVIA_TEST_SIGN_SECRET}", "message": "{method} {path}",
			"headers": [{"name": "x-signature", "value": "{signature}"}]},
		"home": {
			"steps": [{"op": "request", "as": "res", "path": "/v1/home"}],
			"output": {"from": "res.sections[*]", "fields": {"id": "id", "title": "title"},
				"cards": {"from": "cards[*]", "fields": {"id": "id", "title": "title"}}}
		}
	}`
	built := buildSource(t, text, client)
	if _, err := built.Home(context.Background()); err != nil {
		t.Fatalf("home: %v", err)
	}
	if captured == nil {
		t.Fatal("no request captured")
	}
	// The default message joins the four parts with newlines and the rule
	// below overrides it with a single space, so the digest covers that form.
	// `path` is the catalogue's own route, query included, not the absolute
	// address the request travels to.
	message := captured.Method + " " + captured.URL.RequestURI()
	mac := hmac.New(sha256.New, []byte("hunter2"))
	mac.Write([]byte(message))
	if want := hex.EncodeToString(mac.Sum(nil)); captured.Header.Get("x-signature") != want {
		t.Fatalf("signature = %q, want %q", captured.Header.Get("x-signature"), want)
	}
	if strings.Contains(captured.Header.Get("x-signature"), "env:") {
		t.Fatal("placeholder leaked into the signature")
	}
}

func TestPaginateOffsetStopsOnEndOfPages(t *testing.T) {
	var offsets []string
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		offset := request.URL.Query().Get("offset")
		offsets = append(offsets, offset)
		return reply(http.StatusOK, `{"episodes":[{"id":"e-`+offset+`"}]}`), nil
	})}
	text := `{
		"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
		"episodes": {
			"steps": [{"op": "paginate", "as": "pages", "mode": "offset", "size": 100, "maxPages": 2,
				"path": "/v1/episodes/{id}", "query": [{"key": "offset", "value": "{offset}"}],
				"items": "episodes[*]"}],
			"output": {"from": "pages[*]", "fields": {"id": "id", "title": "id"}}
		}
	}`
	built := buildSource(t, text, client)
	episodes, err := built.Episodes(context.Background(), source.Ref{Source: "sample", ID: "s1"})
	if err != nil {
		t.Fatalf("episodes: %v", err)
	}
	if len(episodes) != 2 || len(offsets) != 2 || offsets[1] != "100" {
		t.Fatalf("episodes = %+v offsets = %v", episodes, offsets)
	}
}

const resolveRule = `{
	"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
	"resolve": {
		"steps": [{"op": "request", "as": "res", "path": "/play/{payload}"}],
		"lines": {
			"from": "res.lines[*]",
			"fields": {"id": "id", "label": "label", "url": "url", "ticket": "ticket"},
			"exchange": {"ticket": "ticket", "request": {"method": "POST", "path": "/line",
				"body": {"ticket": {"template": "{ticket}"}}}, "url": "line.url"},
			"expiresIn": "res.expires_in"
		}
	}
}`

func TestResolveEdgeCases(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		status int
		url    string
		kind   string
		err    source.ErrorKind
	}{
		{"absolute url", `{"lines":[{"id":"a","label":"A","url":"https://cdn.test/a.m3u8"}]}`, http.StatusOK,
			"https://cdn.test/a.m3u8", "hls", ""},
		{"no lines", `{"lines":[]}`, http.StatusOK, "", "", source.ErrNoPlayableLine},
		{"unusable line", `{"lines":[{"id":"a"}]}`, http.StatusOK, "", "", source.ErrNoPlayableLine},
	}
	for _, testCase := range cases {
		body := testCase.body
		client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return reply(testCase.status, body), nil
		})}
		built := buildSource(t, resolveRule, client)
		playback, err := built.Resolve(context.Background(), source.Episode{
			Media: source.Ref{Source: "sample", ID: "s1"}, ID: "e1", Payload: "p1",
		}, "")
		if testCase.err != "" {
			if kind, ok := source.KindOf(err); !ok || kind != testCase.err {
				t.Fatalf("%s: kind = %v (%v)", testCase.name, kind, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", testCase.name, err)
		}
		if playback.URL != testCase.url || playback.URLKind != testCase.kind {
			t.Fatalf("%s: playback = %+v", testCase.name, playback)
		}
	}
}

func TestResolveMarksExpiryAndExchanges(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if strings.HasSuffix(request.URL.Path, "/line") {
			return reply(http.StatusOK, `{"line":{"url":"https://cdn.test/final.mp4","url_kind":"mp4"}}`), nil
		}
		return reply(http.StatusOK, `{"expires_in":120,"lines":[{"id":"a","url":"resolve://t1","ticket":"t1"}]}`), nil
	})}
	built := buildSource(t, resolveRule, client)
	playback, err := built.Resolve(context.Background(), source.Episode{
		Media: source.Ref{Source: "sample", ID: "s1"}, ID: "e1", Payload: "p1",
	}, "")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if playback.URL != "https://cdn.test/final.mp4" || playback.URLKind != "mp4" {
		t.Fatalf("playback = %+v", playback)
	}
	if playback.ExpiresIn != 120*time.Second {
		t.Fatalf("expiry = %v", playback.ExpiresIn)
	}
	if playback.Line.Label != "a" {
		t.Fatalf("label falls back to id, got %q", playback.Line.Label)
	}
}

func TestMissingClientUsesDefaultTransport(t *testing.T) {
	parsed, err := rule.Decode([]byte(homeRule))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, err := New(parsed, Options{}); err != nil {
		t.Fatalf("New without options: %v", err)
	}
	if _, err := New(parsed, Options{Client: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, &url.Error{Op: "Get", URL: "https://sample.test", Err: errors.New("boom")}
	})}}); err != nil {
		t.Fatalf("New with client: %v", err)
	}
	if _, err := New(&rule.Rule{SchemaVersion: 1}, Options{}); err == nil {
		t.Fatal("New must reject an invalid rule")
	}
}

// A rule can name the answers its upstream dresses up as a timeout, which
// kanju does: 503 with project_auth_unavailable while its auth service is
// down, and an empty page for the same reason.
func TestHomeRetriesTheAnswersTheRuleNames(t *testing.T) {
	ruleText := `{
	"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
	"http": {"retries": 2, "retryWhen": [{"status": 503, "contains": "project_auth_unavailable"}]},
	"home": {
		"steps": [{"op": "request", "as": "res", "path": "/v1/home"}],
		"output": {"from": "res.sections[*]", "fields": {"id": "id", "title": "title"},
			"cards": {"from": "cards[*]", "fields": {"id": "id", "title": "title"}}}
	}
}`
	const unavailable = `{"error":"project_auth_unavailable","retryable":true}`
	var mu sync.Mutex
	attempts := 0
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		attempts++
		if attempts < 3 {
			return reply(http.StatusServiceUnavailable, unavailable), nil
		}
		return reply(http.StatusOK, `{"sections":[]}`), nil
	})}
	built := buildSource(t, ruleText, client)
	if _, err := built.Home(context.Background()); err != nil {
		t.Fatalf("home after retries: %v", err)
	}
	if attempts != 3 {
		t.Fatalf("attempts = %d, want 3", attempts)
	}
}

func TestHomeGivesUpWhenTheNamedAnswerRepeats(t *testing.T) {
	ruleText := `{
	"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
	"http": {"retries": 1, "retryWhen": [{"status": 503, "contains": "project_auth_unavailable"}]},
	"home": {
		"steps": [{"op": "request", "as": "res", "path": "/v1/home"}],
		"output": {"from": "res.sections[*]", "fields": {"id": "id", "title": "title"},
			"cards": {"from": "cards[*]", "fields": {"id": "id", "title": "title"}}}
	}
}`
	var mu sync.Mutex
	attempts := 0
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		attempts++
		return reply(http.StatusServiceUnavailable, `{"error":"project_auth_unavailable"}`), nil
	})}
	built := buildSource(t, ruleText, client)
	_, err := built.Home(context.Background())
	if err == nil {
		t.Fatal("want an error once the budget is spent")
	}
	if kind, ok := source.KindOf(err); !ok || kind != source.ErrNetwork {
		t.Fatalf("kind = %v (%v)", kind, err)
	}
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
}

// An answer the rule does not name keeps passing straight through: a body
// that is not empty is content, whatever a neighbouring entry says.
func TestHomeKeepsAnAnswerTheRuleDoesNotName(t *testing.T) {
	ruleText := `{
	"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
	"http": {"retries": 2, "retryWhen": [{"status": 200, "empty": true}]},
	"home": {
		"steps": [{"op": "request", "as": "res", "path": "/v1/home"}],
		"output": {"from": "res.sections[*]", "fields": {"id": "id", "title": "title"},
			"cards": {"from": "cards[*]", "fields": {"id": "id", "title": "title"}}}
	}
}`
	var mu sync.Mutex
	attempts := 0
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		attempts++
		return reply(http.StatusOK, `{"sections":[]}`), nil
	})}
	built := buildSource(t, ruleText, client)
	if _, err := built.Home(context.Background()); err != nil {
		t.Fatalf("home: %v", err)
	}
	if attempts != 1 {
		t.Fatalf("attempts = %d, want 1", attempts)
	}
}

func TestHomeRetriesAnEmptyPageTheRuleNames(t *testing.T) {
	ruleText := `{
	"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
	"http": {"retries": 2, "retryWhen": [{"status": 200, "empty": true}]},
	"home": {
		"steps": [{"op": "request", "as": "res", "path": "/v1/home"}],
		"output": {"from": "res.sections[*]", "fields": {"id": "id", "title": "title"},
			"cards": {"from": "cards[*]", "fields": {"id": "id", "title": "title"}}}
	}
}`
	var mu sync.Mutex
	attempts := 0
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		attempts++
		if attempts < 2 {
			return reply(http.StatusOK, ""), nil
		}
		return reply(http.StatusOK, `{"sections":[]}`), nil
	})}
	built := buildSource(t, ruleText, client)
	if _, err := built.Home(context.Background()); err != nil {
		t.Fatalf("home after retries: %v", err)
	}
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
}

func TestFallbackBaseURLAndResponseDecryptAndSignOptions(t *testing.T) {
	ecbKey := "3b744389882a4067"
	cbcIV := "b1da7878016e4e2b"
	newSign := "xxxx0123456789abcdefzzzz"
	playURL := "https://cdn.example.com/stream.m3u8"
	encPlay := encryptBase64ForTest(t, []byte(playURL), newSign[4:20], cbcIV, "cbc")
	encBody := encryptBase64ForTest(t, []byte(fmt.Sprintf(`{"lines":[{"id":"default","label":"HD","url":%q}],"newSign":%q}`, encPlay, newSign)), ecbKey, "", "ecb")

	ruleText := fmt.Sprintf(`{
		"schemaVersion": 1, "id": "sample", "name": "Sample",
		"baseURL": "https://primary.test",
		"fallbackBaseURLs": ["https://fallback.test"],
		"http": {"retries": 1, "minIntervalMs": 20},
		"sign": {
			"secret": "test-secret",
			"message": "{method}\n{path}\n{timestamp}",
			"encoding": "base64",
			"sortQuery": true,
			"clockHeader": "servertimestamp",
			"headers": [
				{"name": "t", "value": "{timestamp}"},
				{"name": "x-ca-sign", "value": "{signature}"}
			]
		},
		"resolve": {
			"steps": [{
				"op": "request", "as": "res", "path": "/play",
				"query": [{"key": "z", "value": "2"}, {"key": "a", "value": "1"}],
				"decrypt": {"mode": "aes-128-ecb", "key": %q}
			}],
			"lines": {
				"from": "res.lines[*]",
				"fields": {
					"id": "id",
					"label": "label",
					"url": {"fn": "aesDecrypt", "args": ["url", {"fn": "substr", "args": ["res.newSign", {"literal": 4}, {"literal": 20}]}, {"literal": %q}, {"literal": "cbc"}]}
				}
			}
		}
	}`, ecbKey, cbcIV)

	var seenHosts []string
	var seenQueries []string
	var seenTimestamps []int64
	attempts := 0
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		attempts++
		seenHosts = append(seenHosts, r.URL.Host)
		seenQueries = append(seenQueries, r.URL.RawQuery)
		ts, _ := strconv.ParseInt(r.Header.Get("t"), 10, 64)
		seenTimestamps = append(seenTimestamps, ts)
		// First call on primary hits 429, second call on primary hits 503, then fallback succeeds.
		if r.URL.Host == "primary.test" {
			if attempts == 1 {
				resp := reply(http.StatusTooManyRequests, "rate limit")
				resp.Header.Set("servertimestamp", strconv.FormatInt(time.Now().UnixMilli()+60000, 10))
				return resp, nil
			}
			return reply(http.StatusServiceUnavailable, "down"), nil
		}
		return reply(http.StatusOK, `"`+encBody+`"`), nil
	})}

	built := buildSource(t, ruleText, client)
	start := time.Now()
	pb, err := built.Resolve(context.Background(), source.Episode{ID: "ep1", Media: source.Ref{ID: "m1"}}, "")
	if err != nil {
		t.Fatalf("resolve with fallback & decrypt: %v", err)
	}
	if pb.URL != playURL {
		t.Fatalf("pb.URL = %q, want %q", pb.URL, playURL)
	}
	if len(seenHosts) != 3 || seenHosts[0] != "primary.test" || seenHosts[1] != "primary.test" || seenHosts[2] != "fallback.test" {
		t.Fatalf("seenHosts = %v", seenHosts)
	}
	if seenQueries[0] != "a=1&z=2" {
		t.Fatalf("query = %q, want sorted a=1&z=2", seenQueries[0])
	}
	// Fallback attempt (index 2) should pick up the +60000ms server clock offset.
	if seenTimestamps[2]-seenTimestamps[0] < 50000 {
		t.Fatalf("clock offset not applied: %v", seenTimestamps)
	}

	// Second call must respect minIntervalMs (20ms).
	if _, err := built.Resolve(context.Background(), source.Episode{ID: "ep2", Media: source.Ref{ID: "m1"}}, ""); err != nil {
		t.Fatalf("second resolve: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 20*time.Millisecond {
		t.Fatalf("minIntervalMs not respected: elapsed %v", elapsed)
	}
}

func TestDefaultHTTPClientRedirectSafeguards(t *testing.T) {
	client := defaultHTTPClient()
	tr, ok := client.Transport.(*http.Transport)
	if !ok || tr.ResponseHeaderTimeout <= 0 || tr.TLSHandshakeTimeout <= 0 {
		t.Fatalf("default transport missing timeouts: %#v", client.Transport)
	}
	origin, _ := http.NewRequest(http.MethodGet, "https://api.example/v1/list", nil)
	downgrade, _ := http.NewRequest(http.MethodGet, "http://api.example/v1/list", nil)
	if err := checkEngineRedirect(downgrade, []*http.Request{origin}); err == nil {
		t.Fatal("expected HTTPS-to-HTTP redirect downgrade to be rejected")
	}

	crossHost, _ := http.NewRequest(http.MethodGet, "https://cdn.other.example/file", nil)
	crossHost.Header.Set("Authorization", "Bearer secret")
	crossHost.Header.Set("Cookie", "sid=123")
	crossHost.Header.Set("Referer", "https://api.example/")
	if err := checkEngineRedirect(crossHost, []*http.Request{origin}); err != nil {
		t.Fatalf("cross-host https redirect rejected: %v", err)
	}
	if crossHost.Header.Get("Authorization") != "" || crossHost.Header.Get("Cookie") != "" {
		t.Fatalf("credentials leaked across host redirect: %v", crossHost.Header)
	}
	if crossHost.Header.Get("Referer") != "https://api.example/" {
		t.Fatalf("referer unexpectedly removed: %v", crossHost.Header)
	}

	sameHost, _ := http.NewRequest(http.MethodGet, "https://api.example/v2/list", nil)
	sameHost.Header.Set("Authorization", "Bearer secret")
	if err := checkEngineRedirect(sameHost, []*http.Request{origin}); err != nil {
		t.Fatalf("same-host redirect rejected: %v", err)
	}
	if sameHost.Header.Get("Authorization") != "Bearer secret" {
		t.Fatal("authorization removed on same-host redirect")
	}

	via := make([]*http.Request, 10)
	if err := checkEngineRedirect(sameHost, via); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("hop limit err = %v, want ErrUseLastResponse", err)
	}
}
