package engine

import (
	"context"
	"net/http"
	"testing"

	"luvia/apps/desktop/internal/source"
	"luvia/apps/desktop/internal/source/rule"
)

// assignedPage is the shape a plain HTML site ships its player config in: the
// payload sits in a `player_aaaa = {...}` assignment inside a script tag.
func assignedPage(payload string) string {
	return `<!doctype html><html><head><script>var player_aaaa = ` + payload + `;</script></head>` +
		`<body><div id="player"></div></body></html>`
}

const extractRule = `{
	"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
	"episodes": {
		"steps": [{"op": "request", "as": "res", "path": "/detail/{id}",
			"response": "extract", "extract": "player_aaaa\\s*=\\s*(\\{.*\\})"}],
		"output": {"from": "res.list[*]",
			"fields": {"id": "id", "payload": "payload", "number": "index"}}
	}
}`

func TestExtractReadsAPayloadFromAScriptAssignment(t *testing.T) {
	body := assignedPage(`{"flag":"play","list":[{"id":"ep1","payload":"tok1"},{"id":"ep2","payload":"tok2"}]}`)
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return reply(http.StatusOK, body), nil
	})}
	episodes, err := buildSource(t, extractRule, client).Episodes(context.Background(), source.Ref{ID: "42"})
	if err != nil {
		t.Fatalf("episodes: %v", err)
	}
	if len(episodes) != 2 {
		t.Fatalf("episodes = %+v", episodes)
	}
	if episodes[0].ID != "ep1" || episodes[0].Payload != "tok1" || episodes[1].Number != 2 {
		t.Fatalf("episodes = %+v", episodes)
	}
}

func TestExtractReportsAnAnswerThatDoesNotMatch(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return reply(http.StatusOK, `<html><body>nothing here</body></html>`), nil
	})}
	_, err := buildSource(t, extractRule, client).Episodes(context.Background(), source.Ref{ID: "42"})
	if kind, ok := source.KindOf(err); !ok || kind != source.ErrInvalidResponse {
		t.Fatalf("kind = %v (%v)", kind, err)
	}
}

func TestExtractReportsACaptureThatIsNotJSON(t *testing.T) {
	body := assignedPage(`not json at all`)
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return reply(http.StatusOK, body), nil
	})}
	_, err := buildSource(t, extractRule, client).Episodes(context.Background(), source.Ref{ID: "42"})
	if kind, ok := source.KindOf(err); !ok || kind != source.ErrInvalidResponse {
		t.Fatalf("kind = %v (%v)", kind, err)
	}
}

// rawRule keeps a document as text, so a rule reads it with `regex` instead of
// asking the engine to decode something that is not JSON. The upstream answers
// JSON whose `body` field carries the HTML, which is the shape a page that
// fetches its player config over an endpoint takes.
const rawRule = `{
	"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
	"episodes": {
		"steps": [{"op": "request", "as": "res", "path": "/detail/{id}"}],
		"output": {"from": "res.list[*]",
			"fields": {"id": "id",
				"payload": {"fn": "regex", "args": ["html", {"literal": "src=\"([^\"]+)\""}]},
				"number": "index"}}
	}
}`

func TestRegexReadsAnAddressOutOfAField(t *testing.T) {
	body := `{"list":[{"id":"ep1","html":"<iframe src=\"https://cdn.test/ep1.m3u8\"></iframe>"}]}`
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return reply(http.StatusOK, body), nil
	})}
	episodes, err := buildSource(t, rawRule, client).Episodes(context.Background(), source.Ref{ID: "42"})
	if err != nil {
		t.Fatalf("episodes: %v", err)
	}
	if len(episodes) != 1 || episodes[0].Payload != "https://cdn.test/ep1.m3u8" {
		t.Fatalf("episodes = %+v", episodes)
	}
}

// TestRawKeepsTheBodyAsText checks the response shape itself: a document that
// is not JSON is handed back as text instead of failing to decode.
func TestRawKeepsTheBodyAsText(t *testing.T) {
	fail := func(_ callSite, kind source.ErrorKind, detail string, cause error) *source.Error {
		return &source.Error{Kind: kind, Detail: detail, Cause: cause}
	}
	got, err := decodeResponse(callSite{op: "episodes"}, []byte(`<html>not json</html>`), rule.ResponseRaw, "", fail)
	if err != nil {
		t.Fatalf("raw: %v", err)
	}
	if text, ok := got.(string); !ok || text != `<html>not json</html>` {
		t.Fatalf("raw = %#v", got)
	}
	// JSON still decodes, because raw only says the body is not decoded by the
	// engine; a rule that writes raw and then reads it with a selector gets the
	// document itself.
	if _, err := decodeResponse(callSite{op: "episodes"}, []byte(`{"a":1}`), rule.ResponseJSON, "", fail); err != nil {
		t.Fatalf("json: %v", err)
	}
}

func TestDecodeRejectsExtractWithoutAPattern(t *testing.T) {
	text := `{
		"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
		"home": {"steps": [{"op": "request", "as": "res", "path": "/", "response": "extract"}],
			"output": {"from": "res.sections[*]", "fields": {"id": "id", "title": "title"},
				"cards": {"from": "cards[*]", "fields": {"id": "id", "title": "title"}}}}
	}`
	parsed, err := rule.Decode([]byte(text))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if err := parsed.Validate(); err == nil {
		t.Fatal("extract without a pattern must be rejected")
	}
}

func TestDecodeRejectsExtractPatternWithoutAGroup(t *testing.T) {
	text := `{
		"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
		"home": {"steps": [{"op": "request", "as": "res", "path": "/", "response": "extract", "extract": "player_aaaa"}],
			"output": {"from": "res.sections[*]", "fields": {"id": "id", "title": "title"},
				"cards": {"from": "cards[*]", "fields": {"id": "id", "title": "title"}}}}
	}`
	parsed, err := rule.Decode([]byte(text))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if err := parsed.Validate(); err == nil {
		t.Fatal("an extract pattern without a capture group must be rejected")
	}
}

func TestDecodeRejectsAPatternOutsideExtract(t *testing.T) {
	text := `{
		"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
		"home": {"steps": [{"op": "request", "as": "res", "path": "/", "extract": "(x)"}],
			"output": {"from": "res.sections[*]", "fields": {"id": "id", "title": "title"},
				"cards": {"from": "cards[*]", "fields": {"id": "id", "title": "title"}}}}
	}`
	parsed, err := rule.Decode([]byte(text))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if err := parsed.Validate(); err == nil {
		t.Fatal("a pattern that no response reads must be rejected")
	}
}

func TestDecodeRejectsABrokenExtractPattern(t *testing.T) {
	text := `{
		"schemaVersion": 1, "id": "sample", "name": "Sample", "baseURL": "https://sample.test",
		"home": {"steps": [{"op": "request", "as": "res", "path": "/", "response": "extract", "extract": "([unclosed"}],
			"output": {"from": "res.sections[*]", "fields": {"id": "id", "title": "title"},
				"cards": {"from": "cards[*]", "fields": {"id": "id", "title": "title"}}}}
	}`
	parsed, err := rule.Decode([]byte(text))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if err := parsed.Validate(); err == nil {
		t.Fatal("a pattern that does not compile must be rejected")
	}
}
