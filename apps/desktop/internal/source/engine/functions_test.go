package engine

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"testing"

	"luvia/apps/desktop/internal/source/rule"
)

func value(t *testing.T, raw string) rule.Value {
	t.Helper()
	var parsed rule.Value
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("decode value %s: %v", raw, err)
	}
	return parsed
}

func TestCallFunctionTable(t *testing.T) {
	all := func(values ...any) ([]any, []bool) {
		found := make([]bool, len(values))
		for index := range found {
			found[index] = true
		}
		return values, found
	}
	cases := []struct {
		name  string
		args  []any
		found []bool
		want  any
		ok    bool
	}{
		{"coalesce", []any{"", nil, "picked"}, []bool{true, true, true}, "picked", true},
		{"coalesce", []any{"", nil}, []bool{true, true}, nil, false},
		{"coalesce", []any{"missing", nil}, []bool{false, true}, nil, false},
		{"trimPrefix", []any{"resolve://ticket", "resolve://"}, []bool{true, true}, "ticket", true},
		{"trimPrefix", []any{"x"}, []bool{true}, nil, false},
		{"trimSuffix", []any{"ep.m3u8", ".m3u8"}, []bool{true, true}, "ep", true},
		{"trimSuffix", []any{"x"}, []bool{true}, nil, false},
		{"trim", []any{"  padded  "}, []bool{true}, "padded", true},
		{"trim", []any{"x"}, []bool{false}, nil, false},
		{"lower", []any{"ABC"}, []bool{true}, "abc", true},
		{"upper", []any{"abc"}, []bool{true}, "ABC", true},
		{"int", []any{json.Number("7")}, []bool{true}, 7, true},
		{"int", []any{"nope"}, []bool{true}, nil, false},
		{"int", nil, nil, nil, false},
		{"kind", []any{"documentary"}, []bool{true}, "movie", true},
		{"kind", []any{"x"}, []bool{false}, nil, false},
		{"urlKind", []any{"https://cdn.test/a.m3u8"}, []bool{true}, "hls", true},
		{"urlKind", nil, nil, nil, false},
		{"list", []any{[]any{"a", "", "b"}}, []bool{true}, []string{"a", "b"}, true},
		{"list", []any{"solo"}, []bool{true}, []string{"solo"}, true},
		{"list", []any{"x"}, []bool{false}, nil, false},
		{"first", []any{[]any{"a", "b"}}, []bool{true}, "a", true},
		{"first", []any{[]any{}}, []bool{true}, nil, false},
		{"last", []any{[]any{"a", "b"}}, []bool{true}, "b", true},
		{"last", nil, nil, nil, false},
		{"unknown", []any{"a"}, []bool{true}, nil, false},
	}
	for _, testCase := range cases {
		args, found := testCase.args, testCase.found
		if args == nil {
			args, found = all()
		}
		got, ok := callFunction(testCase.name, args, found, nil)
		if ok != testCase.ok {
			t.Fatalf("%s%v: ok = %v, want %v", testCase.name, testCase.args, ok, testCase.ok)
		}
		if !ok {
			continue
		}
		if stringOf(got) != stringOf(testCase.want) || kindOfValue(got) != kindOfValue(testCase.want) {
			t.Fatalf("%s%v: got %#v, want %#v", testCase.name, testCase.args, got, testCase.want)
		}
	}
}

func TestDecodingPrimitives(t *testing.T) {
	all := func(values ...any) ([]any, []bool) {
		found := make([]bool, len(values))
		for index := range found {
			found[index] = true
		}
		return values, found
	}
	cases := []struct {
		name  string
		args  []any
		found []bool
		want  any
		ok    bool
	}{
		{"regex", []any{`<iframe src="https://cdn.test/ep.m3u8"></iframe>`, `src="([^"]+)"`}, []bool{true, true}, "https://cdn.test/ep.m3u8", true},
		// A group that did not take part in the match reads as a failure, so a
		// rule that writes an optional group does not turn a missing value into
		// an empty string.
		{"regex", []any{"no match here", `(missing)`}, []bool{true, true}, nil, false},
		{"regex", []any{"a-1-b-2", `(\d+)-b-(\d+)`, json.Number("2")}, []bool{true, true, true}, "2", true},
		{"regex", []any{"a-1-b-2", `(\d+)-b-(\d+)`, json.Number("3")}, []bool{true, true, true}, nil, false},
		{"regex", []any{"a", `([unclosed`}, []bool{true, true}, nil, false},
		{"regex", []any{"a"}, []bool{true}, nil, false},
		{"replace", []any{"ep_1.mp4", "_", "-"}, []bool{true, true, true}, "ep-1.mp4", true},
		{"replace", []any{"ep.mp4"}, []bool{true}, nil, false},
		{"base64Decode", []any{"aHR0cHM6Ly9jZG4udGVzdC9lcC5tM3U4"}, []bool{true}, "https://cdn.test/ep.m3u8", true},
		// A URL-safe alphabet arrives in query strings, often without padding.
		{"base64Decode", []any{"aHR0cHM6Ly9jZG4udGVzdC9hP2I9Yz5k"}, []bool{true}, "https://cdn.test/a?b=c>d", true},
		{"base64Decode", []any{"not base64!"}, []bool{true}, nil, false},
		{"base64Decode", []any{"aHR0cHM6Ly9jZG4udGVzdC9lcC5tM3U4"}, []bool{false}, nil, false},
		{"base64Encode", []any{"https://cdn.test/ep.m3u8"}, []bool{true}, "aHR0cHM6Ly9jZG4udGVzdC9lcC5tM3U4", true},
		{"urlDecode", []any{"a%20b%2Fc"}, []bool{true}, "a b/c", true},
		{"urlDecode", []any{"%zz"}, []bool{true}, nil, false},
		{"urlEncode", []any{"a b/c"}, []bool{true}, "a+b%2Fc", true},
		{"urlEncode", []any{"x"}, []bool{false}, nil, false},
	}
	for _, testCase := range cases {
		args, found := testCase.args, testCase.found
		if args == nil {
			args, found = all()
		}
		got, ok := callFunction(testCase.name, args, found, nil)
		if ok != testCase.ok {
			t.Fatalf("%s%v: ok = %v, want %v", testCase.name, testCase.args, ok, testCase.ok)
		}
		if ok && stringOf(got) != stringOf(testCase.want) {
			t.Fatalf("%s%v: got %#v, want %#v", testCase.name, testCase.args, got, testCase.want)
		}
	}
}

func stringOf(value any) string {
	switch item := value.(type) {
	case []string:
		return "[]" + joinStrings(item)
	case nil:
		return "nil"
	default:
		return toString(item)
	}
}

func joinStrings(items []string) string {
	out := ""
	for index, item := range items {
		if index > 0 {
			out += ","
		}
		out += item
	}
	return out
}

func kindOfValue(value any) string {
	switch value.(type) {
	case nil:
		return "nil"
	case int:
		return "int"
	case string:
		return "string"
	case []string:
		return "list"
	default:
		return "other"
	}
}

func TestScalarConversion(t *testing.T) {
	for _, testCase := range []struct {
		in   any
		want string
	}{
		{json.Number("42"), "42"},
		{float64(1.5), "1.5"},
		{int(3), "3"},
		{int64(4), "4"},
		{true, "true"},
		{"text", "text"},
		{nil, ""},
	} {
		if got := toString(testCase.in); got != testCase.want {
			t.Fatalf("toString(%#v) = %q", testCase.in, got)
		}
	}

	for _, testCase := range []struct {
		in     any
		want   int
		wanted bool
	}{
		{json.Number("12"), 12, true},
		{json.Number("1.5"), 0, false},
		{float64(2.9), 2, true},
		{3, 3, true},
		{" 5 ", 5, true},
		{"x", 0, false},
		{true, 0, false},
	} {
		got, ok := toInt(testCase.in)
		if ok != testCase.wanted {
			t.Fatalf("toInt(%#v) ok = %v", testCase.in, ok)
		}
		if ok && got != testCase.want {
			t.Fatalf("toInt(%#v) = %v", testCase.in, got)
		}
	}

	for _, testCase := range []struct {
		in   any
		want bool
	}{
		{true, true},
		{"YES", true},
		{"no", false},
		{json.Number("1"), true},
		{json.Number("0"), false},
		{json.Number("x"), false},
		{2.5, true},
		{0, false},
		{nil, false},
	} {
		if got := toBool(testCase.in); got != testCase.want {
			t.Fatalf("toBool(%#v) = %v", testCase.in, got)
		}
	}

	if got := toStrings([]any{"a", "", 2}); len(got) != 2 || got[1] != "2" {
		t.Fatalf("toStrings list = %v", got)
	}
	if got := toStrings([]string{"a"}); len(got) != 1 || got[0] != "a" {
		t.Fatalf("toStrings fixed = %v", got)
	}
	if got := toStrings(nil); got != nil {
		t.Fatalf("toStrings nil = %v", got)
	}
	if got := toStrings(""); got != nil {
		t.Fatalf("toStrings empty = %v", got)
	}
	if got := toStrings(9); len(got) != 1 || got[0] != "9" {
		t.Fatalf("toStrings scalar = %v", got)
	}
}

func TestKindAndURLKindMapping(t *testing.T) {
	kinds := map[string]string{
		"movie": "movie", "FILM": "movie", "documentary": "movie", "doc": "movie",
		"anime": "anime", "animation": "anime", "donghua": "anime", "cartoon": "anime",
		"variety": "variety", "sports": "variety", "reality": "variety", "show": "variety",
		"series": "series", "tv": "series", "drama": "series", "short_drama": "series",
		"shortdrama": "series", "unknown": "series", "  ": "series",
	}
	for raw, want := range kinds {
		if got := mapKind(raw); got != want {
			t.Fatalf("mapKind(%q) = %q, want %q", raw, got, want)
		}
	}
	urlKinds := map[string]string{
		"": "mp4", "HLS": "hls", "m3u8": "hls", "https://cdn.test/a.m3u8": "hls",
		"https://cdn.test/a.mp4": "mp4", "https://cdn.test/a": "mp4",
		// A CDN address carries opaque tokens in its query. A token that
		// spells a format name is not evidence of that format: this is the
		// shape the hongguo playback address takes, and reading it as HLS
		// sends a plain mp4 to the playlist path.
		"https://v11.example/tos/cn/o8uBXAiHh6/?a=1&mime_type=video_mp4&rc=OWRkOTo2PDZnMzs1NDw3PEBpandvbXc5cmt3ZTMzNGhoM0AvNTE0": "mp4",
		"https://cdn.test/ep.mp4?sign=hls":  "mp4",
		"https://cdn.test/ep.m3u8?sign=mp4": "hls",
		"https://cdn.test/ep#hls":           "mp4",
	}
	for raw, want := range urlKinds {
		if got := inferURLKind(raw); got != want {
			t.Fatalf("inferURLKind(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestPlaybackURLKindPrefersAddressOverDeclared(t *testing.T) {
	cases := []struct {
		declared, address, want string
	}{
		// The bug this guards: an upstream marks a playlist as mp4.
		{"mp4", "https://cdn.test/ep-hd.m3u8", "hls"},
		{"mp4", "https://cdn.test/ep.m3u8?sign=x", "hls"},
		{"hls", "https://cdn.test/ep.mp4", "mp4"},
		{"hls", "https://cdn.test/ep", "hls"},
		{"mp4", "https://cdn.test/ep", "mp4"},
		{"", "https://cdn.test/ep.m3u8", "hls"},
		{"", "", "mp4"},
		// A resolve://ticket line carries no extension, so the declared kind wins.
		{"hls", "resolve://ticket-hls", "hls"},
	}
	for _, tc := range cases {
		if got := playbackURLKind(tc.declared, tc.address); got != tc.want {
			t.Fatalf("playbackURLKind(%q, %q) = %q, want %q", tc.declared, tc.address, got, tc.want)
		}
	}
}

func TestEvalPrefersItemThenVars(t *testing.T) {
	impl := &sourceImpl{}
	sc := scope{
		item: map[string]any{"title": "from item"},
		vars: map[string]any{"res": map[string]any{"title": "from vars"}, "shared": "vars"},
	}
	if got, ok := impl.eval(value(t, `"title"`), sc); !ok || got != "from item" {
		t.Fatalf("item selector = %#v (%v)", got, ok)
	}
	if got, ok := impl.eval(value(t, `"res.title"`), sc); !ok || got != "from vars" {
		t.Fatalf("vars selector = %#v (%v)", got, ok)
	}
	if got, ok := impl.eval(value(t, `{"literal": 5}`), sc); !ok || toString(got) != "5" {
		t.Fatalf("literal = %#v (%v)", got, ok)
	}
	if got, ok := impl.eval(value(t, `{"template": "{shared}-{res.title}"}`), sc); !ok || got != "vars-from vars" {
		t.Fatalf("template = %#v (%v)", got, ok)
	}
	if _, ok := impl.eval(value(t, `{"template": "{missing}"}`), sc); ok {
		t.Fatal("template with a missing hole must not resolve")
	}
	if got, ok := impl.eval(value(t, `{"fn": "upper", "args": ["shared"]}`), sc); !ok || got != "VARS" {
		t.Fatalf("function = %#v (%v)", got, ok)
	}
	if _, ok := impl.eval(rule.Value{}, sc); ok {
		t.Fatal("an unset value must not resolve")
	}
	if got := impl.evalString(value(t, `{"fn": "int", "args": ["res.missing"]}`), sc); got != "" {
		t.Fatalf("evalString of a failed call = %q", got)
	}
	if got, ok := impl.render("{shared}", sc); !ok || got != "vars" {
		t.Fatalf("render = %q (%v)", got, ok)
	}
	if _, ok := impl.render("{unclosed", sc); ok {
		t.Fatal("render of a broken template must fail")
	}
}

// TestSecondsKeepsTheFraction checks the unit conversion a millisecond-heavy
// upstream needs: a comment stamped at 312.5s has to stay on its half second,
// because a duration that rounds would drift from the line it comments on.
func TestSecondsKeepsTheFraction(t *testing.T) {
	impl := &sourceImpl{}
	cases := map[string]float64{
		`{"fn": "seconds", "args": [{"literal": 312500}]}`: 312.5,
		`{"fn": "seconds", "args": [{"literal": 17000}]}`:  17,
		`{"fn": "seconds", "args": [{"literal": 0}]}`:      0,
		`{"fn": "seconds", "args": [{"literal": 480000}]}`: 480,
	}
	for text, want := range cases {
		got, ok := impl.eval(value(t, text), scope{vars: map[string]any{}})
		if !ok {
			t.Fatalf("%s did not resolve", text)
		}
		number, ok := toFloat(got)
		if !ok || number != want {
			t.Fatalf("%s = %#v, want %v", text, got, want)
		}
	}
	if _, ok := impl.eval(value(t, `{"fn": "seconds", "args": [{"literal": "not a number"}]}`), scope{vars: map[string]any{}}); ok {
		t.Fatal("a non-number must not convert")
	}
}

// TestEvalIndexesAPackedComment covers an upstream that packs each comment into
// an array of positions: a bare number is the item itself, so the count is what
// the rule reads instead of a field name.
func TestEvalIndexesAPackedComment(t *testing.T) {
	impl := &sourceImpl{}
	sc := scope{
		item: []any{json.Number("17000"), json.Number("1"), json.Number("14463824"), json.Number("25"), "这是在练习台词吗", "dmc_1"},
		vars: map[string]any{"document": map[string]any{"items": []any{}}},
	}
	if got := impl.evalString(value(t, `"4"`), sc); got != "这是在练习台词吗" {
		t.Fatalf("text = %q", got)
	}
	if got, ok := impl.eval(value(t, `"0"`), sc); !ok || toString(got) != "17000" {
		t.Fatalf("timestamp = %#v (%v)", got, ok)
	}
	if got := impl.evalString(value(t, `{"fn": "seconds", "args": ["0"]}`), sc); got != "17" {
		t.Fatalf("converted timestamp = %q", got)
	}
	// A named path still reaches the block's variables, so a packed item does
	// not stop a block reading the document it came from.
	if got, ok := impl.eval(value(t, `"document.items[*]"`), sc); !ok {
		t.Fatal("a vars path must still resolve")
	} else if items, ok := got.([]any); !ok || len(items) != 0 {
		t.Fatalf("vars path = %#v", got)
	}
}

func TestEvalSubstrAndAESDecrypt(t *testing.T) {
	impl := &sourceImpl{}
	plainURL := "https://cdn.example.com/video/playlist.m3u8?auth_key=1790000000-0-0-abc"
	newSign := "abcd1234567890abcdef9999"
	key := newSign[4:20]
	iv := "b1da7878016e4e2b"

	cbcCipher := encryptBase64ForTest(t, []byte(plainURL), key, iv, "cbc")
	ecbCipher := encryptBase64ForTest(t, []byte(`{"ok":true}`), "3b744389882a4067", "", "ecb")

	sc := scope{vars: map[string]any{
		"newSign": newSign,
		"encUrl":  cbcCipher,
		"ecbText": ecbCipher,
		"plain":   plainURL,
	}}

	if got := impl.evalString(value(t, `{"fn": "substr", "args": ["newSign", {"literal": 4}, {"literal": 20}]}`), sc); got != key {
		t.Fatalf("substr(4,20) = %q, want %q", got, key)
	}
	if got := impl.evalString(value(t, `{"fn": "substr", "args": ["newSign", {"literal": 20}]}`), sc); got != "9999" {
		t.Fatalf("substr(20) = %q, want 9999", got)
	}
	if got := impl.evalString(value(t, `{"fn": "aesDecrypt", "args": ["encUrl", {"fn": "substr", "args": ["newSign", {"literal": 4}, {"literal": 20}]}, {"literal": "`+iv+`"}, {"literal": "cbc"}]}`), sc); got != plainURL {
		t.Fatalf("aesDecrypt cbc = %q, want %q", got, plainURL)
	}
	if got := impl.evalString(value(t, `{"fn": "aesDecrypt", "args": ["ecbText", {"literal": "3b744389882a4067"}, {"literal": ""}, {"literal": "ecb"}]}`), sc); got != `{"ok":true}` {
		t.Fatalf("aesDecrypt ecb = %q", got)
	}
	if got := impl.evalString(value(t, `{"fn": "aesDecrypt", "args": ["plain", {"fn": "substr", "args": ["newSign", {"literal": 4}, {"literal": 20}]}, {"literal": "`+iv+`"}]}`), sc); got != plainURL {
		t.Fatalf("aesDecrypt plain passthrough = %q, want %q", got, plainURL)
	}
}

func encryptBase64ForTest(t *testing.T, plain []byte, key, iv, mode string) string {
	t.Helper()
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	padded := append(append([]byte(nil), plain...), bytes.Repeat([]byte{byte(pad)}, pad)...)
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	out := make([]byte, len(padded))
	if mode == "ecb" {
		for i := 0; i < len(padded); i += aes.BlockSize {
			block.Encrypt(out[i:i+aes.BlockSize], padded[i:i+aes.BlockSize])
		}
	} else {
		cipher.NewCBCEncrypter(block, []byte(iv)).CryptBlocks(out, padded)
	}
	return base64.StdEncoding.EncodeToString(out)
}
