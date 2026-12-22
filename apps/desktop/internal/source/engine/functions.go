package engine

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"luvia/apps/desktop/internal/source/rule"
)

// scope is what a mapping or template sees: the current item when one is being
// mapped, plus every variable bound by the block's steps.
type scope struct {
	item any
	vars map[string]any
	// overrides replace a declared query value for this call, by key.
	overrides map[string]string
}

// itemScope binds one item of a mapping walk. A list of plain strings, such as
// an episode list of bare ids, reads its value as `item` and its position as
// `index`, one-based. A list of objects keeps reading its own fields, because a
// field lookup runs before these two names.
func itemScope(item any, index int, vars map[string]any) scope {
	bound := make(map[string]any, len(vars)+2)
	for key, value := range vars {
		bound[key] = value
	}
	bound["item"] = item
	bound["index"] = index
	return scope{item: item, vars: bound}
}

func (s *sourceImpl) resolveSelector(sel rule.Selector, sc scope) (any, bool) {
	// A number-only selector reads the item being mapped, which is how a rule
	// reaches into an upstream that packs a comment into an array instead of an
	// object. Any other selector starts at a step variable.
	if sel.ReadsItem() {
		return sel.Resolve(sc.item)
	}
	// "item" names the entry a walk is on: a flat list of names maps each of
	// them through the same call the rule writes once.
	if sel.IsBareItem() && sc.item != nil {
		return sc.item, true
	}
	if _, ok := sc.item.(map[string]any); ok {
		if value, found := sel.Resolve(sc.item); found {
			return value, true
		}
	}
	if sc.item != nil {
		// An entry a mapping walks may be a plain string rather than an
		// object: a roster of bare names reads each of them as the item, and a
		// selector that names no variable is what reaches it.
		if value, found := sel.Resolve(sc.item); found && sel.Root() == "" {
			return value, true
		}
	}
	return sel.Resolve(sc.vars)
}

func (s *sourceImpl) render(text string, sc scope) (string, bool) {
	parsed, err := rule.ParseTemplate(text)
	if err != nil {
		return "", false
	}
	return parsed.Render(func(sel rule.Selector) (string, bool) {
		value, ok := s.resolveSelector(sel, sc)
		if !ok {
			return "", false
		}
		return toString(value), true
	})
}

// eval resolves a field mapping. The bool is false when the mapping refers to a
// missing value; callers then leave the field empty instead of failing the call.
func (s *sourceImpl) eval(value rule.Value, sc scope) (any, bool) {
	if sel, ok := value.Selector(); ok {
		return s.resolveSelector(sel, sc)
	}
	if tpl, ok := value.Template(); ok {
		rendered, ok := tpl.Render(func(sel rule.Selector) (string, bool) {
			found, exists := s.resolveSelector(sel, sc)
			if !exists {
				return "", false
			}
			return toString(found), true
		})
		if !ok {
			return nil, false
		}
		return rendered, true
	}
	if name, args, ok := value.Func(); ok {
		values := make([]any, len(args))
		found := make([]bool, len(args))
		for index, arg := range args {
			values[index], found[index] = s.eval(arg, sc)
		}
		if name == "each" {
			return s.each(values, found, args, sc)
		}
		if name == "anonId" {
			// The identity a session is claimed under has to be the same one
			// after a reclaim, so it is held by the source rather than drawn
			// per evaluation.
			if s.session == nil {
				return nil, false
			}
			return s.session.anonymousID(), true
		}
		return callFunction(name, values, found, value.ArgumentKeys())
	}
	if literal, ok := value.Literal(); ok {
		return literal, true
	}
	return nil, false
}

// each walks the list its first argument holds and evaluates the mapping its
// second argument names once per entry, with the entry as the current item.
// A roster therefore maps every person with one call, the way a nested walk in
// a rule declaration used to spell out one field path per attribute.
func (s *sourceImpl) each(values []any, found []bool, args []rule.Value, sc scope) (any, bool) {
	if len(args) != 2 || !found[0] {
		return nil, false
	}
	entries, ok := values[0].([]any)
	if !ok {
		return nil, false
	}
	inner := scope{item: sc.item, vars: sc.vars, overrides: sc.overrides}
	out := make([]any, 0, len(entries))
	for index, entry := range entries {
		inner.item = entry
		value, ok := s.eval(args[1], inner)
		if !ok || value == nil {
			continue
		}
		out = append(out, value)
		_ = index
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

// evalString evaluates a mapping that feeds a text field such as a title.
func (s *sourceImpl) evalString(value rule.Value, sc scope) string {
	result, _ := s.eval(value, sc)
	return toString(result)
}

func callFunction(name string, args []any, found []bool, keys []string) (any, bool) {
	switch name {
	case "coalesce":
		for index, arg := range args {
			if !found[index] {
				continue
			}
			if text := toString(arg); text != "" {
				return text, true
			}
		}
		return "", false
	case "trimPrefix":
		value, ok := stringArgs(args, found, 0)
		if !ok {
			return nil, false
		}
		prefix, ok := stringArgs(args, found, 1)
		if !ok {
			return nil, false
		}
		return strings.TrimPrefix(value, prefix), true
	case "trimSuffix":
		value, ok := stringArgs(args, found, 0)
		if !ok {
			return nil, false
		}
		suffix, ok := stringArgs(args, found, 1)
		if !ok {
			return nil, false
		}
		return strings.TrimSuffix(value, suffix), true
	case "trim":
		value, ok := stringArgs(args, found, 0)
		if !ok {
			return nil, false
		}
		return strings.TrimSpace(value), true
	case "lower":
		value, ok := stringArgs(args, found, 0)
		if !ok {
			return nil, false
		}
		return strings.ToLower(value), true
	case "upper":
		value, ok := stringArgs(args, found, 0)
		if !ok {
			return nil, false
		}
		return strings.ToUpper(value), true
	case "int":
		if len(args) == 0 || !found[0] {
			return nil, false
		}
		return toInt(args[0])
	case "seconds":
		// An upstream that stamps its comments in milliseconds has to be read
		// in seconds, because that is the unit a mapped `at` is written in.
		// Dividing here keeps that conversion in the rule rather than making
		// every reader of the field guess which unit it got. The result is an
		// exact value, so a comment at 312.5s stays on its half second instead
		// of drifting to the nearest whole one.
		if len(args) == 0 || !found[0] {
			return nil, false
		}
		milliseconds, ok := toFloat(args[0])
		if !ok {
			return nil, false
		}
		return milliseconds / 1000, true
	case "kind":
		if len(args) == 0 || !found[0] {
			return nil, false
		}
		return string(mapKind(toString(args[0]))), true
	case "urlKind":
		if len(args) == 0 || !found[0] {
			return nil, false
		}
		return inferURLKind(toString(args[0])), true
	case "list":
		if len(args) == 0 || !found[0] {
			return nil, false
		}
		return toStrings(args[0]), true
	case "record":
		// A roster entry is built from several fields of one upstream item at
		// once: the name, the role it plays, the picture beside them. Each
		// argument names the key it fills, so the rule decides where every
		// part of a member comes from while the engine keeps the shape the
		// roster renderer reads. An argument without a key fills the member's
		// name, and one that is itself an object with no key named for it is
		// merged in as it stands.
		entry := make(map[string]any, len(args))
		for index, arg := range args {
			if !found[index] {
				continue
			}
			key := ""
			if index < len(keys) {
				key = keys[index]
			}
			if fields, ok := arg.(map[string]any); ok {
				for name, value := range fields {
					entry[name] = value
				}
				continue
			}
			if key == "" {
				key = "name"
			}
			entry[key] = arg
		}
		if len(entry) == 0 {
			return nil, false
		}
		return entry, true
	case "first":
		list := asList(args, found)
		if len(list) == 0 {
			return nil, false
		}
		return list[0], true
	case "last":
		list := asList(args, found)
		if len(list) == 0 {
			return nil, false
		}
		return list[len(list)-1], true
	case "empty":
		// A missing value counts as empty, which lets a rule ask whether a
		// keyword was typed without checking the variable twice.
		if !found[0] {
			return true, true
		}
		if list, ok := args[0].([]any); ok {
			return len(list) == 0, true
		}
		return toString(args[0]) == "", true
	case "not":
		if !found[0] {
			return nil, false
		}
		return !toBool(args[0]), true
	case "regex":
		// A page that keeps its playback address in a script assignment is
		// read by capturing the address out of the document. The group is the
		// second argument so the common case — the first capture — needs no
		// third: a rule that writes `regex` reads the payload it named.
		value, ok := stringArgs(args, found, 0)
		if !ok {
			return nil, false
		}
		pattern, ok := stringArgs(args, found, 1)
		if !ok || pattern == "" {
			return nil, false
		}
		group := 1
		if len(args) > 2 && found[2] {
			index, ok := toInt(args[2])
			if !ok {
				return nil, false
			}
			group, _ = index.(int)
		}
		return regexGroup(value, pattern, group)
	case "replace":
		value, ok := stringArgs(args, found, 0)
		if !ok {
			return nil, false
		}
		old, ok := stringArgs(args, found, 1)
		if !ok {
			return nil, false
		}
		fresh, ok := stringArgs(args, found, 2)
		if !ok {
			return nil, false
		}
		return strings.ReplaceAll(value, old, fresh), true
	case "substr":
		value, ok := stringArgs(args, found, 0)
		if !ok || len(args) < 2 || !found[1] {
			return nil, false
		}
		startRaw, ok := toInt(args[1])
		if !ok {
			return nil, false
		}
		start := startRaw.(int)
		if start < 0 || start > len(value) {
			return nil, false
		}
		if len(args) == 2 {
			return value[start:], true
		}
		if !found[2] {
			return nil, false
		}
		endRaw, ok := toInt(args[2])
		if !ok {
			return nil, false
		}
		end := endRaw.(int)
		if end < start || end > len(value) {
			return nil, false
		}
		return value[start:end], true
	case "base64Decode":
		value, ok := stringArgs(args, found, 0)
		if !ok {
			return nil, false
		}
		return decodeBase64(value)
	case "base64Encode":
		value, ok := stringArgs(args, found, 0)
		if !ok {
			return nil, false
		}
		return base64.StdEncoding.EncodeToString([]byte(value)), true
	case "urlDecode":
		value, ok := stringArgs(args, found, 0)
		if !ok {
			return nil, false
		}
		decoded, err := url.QueryUnescape(value)
		if err != nil {
			return nil, false
		}
		return decoded, true
	case "urlEncode":
		value, ok := stringArgs(args, found, 0)
		if !ok {
			return nil, false
		}
		return url.QueryEscape(value), true
	case "aesDecrypt":
		value, ok := stringArgs(args, found, 0)
		if !ok {
			return nil, false
		}
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			return "", true
		}
		if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
			return trimmed, true
		}
		key, ok := stringArgs(args, found, 1)
		if !ok || key == "" {
			return nil, false
		}
		iv, ok := stringArgs(args, found, 2)
		if !ok {
			iv = ""
		}
		mode := "cbc"
		if len(args) == 4 {
			if m, mok := stringArgs(args, found, 3); mok && m != "" {
				mode = m
			}
		}
		plain, err := decryptAESBase64(trimmed, expandEnv(key), expandEnv(iv), mode)
		if err != nil {
			return nil, false
		}
		return strings.TrimSpace(string(plain)), true
	default:
		return nil, false
	}
}

// regexGroup returns the capture group of pattern in text. A group that did
// not participate in the match reads as a failure, so a rule that writes an
// optional group does not turn a missing value into an empty string.
func regexGroup(text, pattern string, group int) (any, bool) {
	compiled, err := regexp.Compile(pattern)
	if err != nil {
		return nil, false
	}
	found := compiled.FindStringSubmatch(text)
	if group < 0 || group >= len(found) {
		return nil, false
	}
	return found[group], true
}

// decodeBase64 reads the alphabets a playback address is packed in. A URL-safe
// alphabet with or without padding is what a query carries, so both are tried
// before the standard one rejects them.
func decodeBase64(text string) (any, bool) {
	trimmed := strings.TrimSpace(text)
	for _, encoding := range []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding,
	} {
		if decoded, err := encoding.DecodeString(trimmed); err == nil {
			return string(decoded), true
		}
	}
	return nil, false
}

func stringArgs(args []any, found []bool, index int) (string, bool) {
	if index >= len(args) || !found[index] {
		return "", false
	}
	return toString(args[index]), true
}

func asList(args []any, found []bool) []any {
	if len(args) == 0 || !found[0] {
		return nil
	}
	if list, ok := args[0].([]any); ok {
		return list
	}
	return []any{args[0]}
}

// toString renders a decoded JSON value as text. Numbers keep their literal
// form because JSON is decoded with UseNumber.
func toString(value any) string {
	switch item := value.(type) {
	case nil:
		return ""
	case string:
		return item
	case bool:
		return strconv.FormatBool(item)
	case json.Number:
		return item.String()
	case float64:
		return strconv.FormatFloat(item, 'f', -1, 64)
	case int:
		return strconv.Itoa(item)
	case int64:
		return strconv.FormatInt(item, 10)
	default:
		return fmt.Sprint(item)
	}
}

func toInt(value any) (any, bool) {
	switch item := value.(type) {
	case json.Number:
		parsed, err := item.Int64()
		if err != nil {
			return nil, false
		}
		return int(parsed), true
	case float64:
		return int(item), true
	case int:
		return item, true
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(item))
		if err != nil {
			return nil, false
		}
		return parsed, true
	default:
		return nil, false
	}
}

// toFloat reads a number as a float so a conversion can keep its fraction.
func toFloat(value any) (float64, bool) {
	switch item := value.(type) {
	case json.Number:
		parsed, err := item.Float64()
		if err != nil {
			return 0, false
		}
		return parsed, true
	case float64:
		return item, true
	case int:
		return float64(item), true
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(item), 64)
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

func toBool(value any) bool {
	switch item := value.(type) {
	case bool:
		return item
	case string:
		switch strings.ToLower(strings.TrimSpace(item)) {
		case "true", "1", "yes":
			return true
		}
		return false
	case json.Number:
		parsed, err := item.Int64()
		return err == nil && parsed != 0
	case float64:
		return item != 0
	case int:
		return item != 0
	default:
		return false
	}
}

func toStrings(value any) []string {
	switch item := value.(type) {
	case []any:
		out := make([]string, 0, len(item))
		for _, entry := range item {
			if text := toString(entry); text != "" {
				out = append(out, text)
			}
		}
		return out
	case []string:
		return item
	case nil:
		return nil
	default:
		if text := toString(item); text != "" {
			return []string{text}
		}
		return nil
	}
}

// mapKind folds an upstream category onto the player's closed kind set.
func mapKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "movie", "film", "documentary", "doc":
		return "movie"
	case "anime", "animation", "donghua", "cartoon":
		return "anime"
	case "variety", "sports", "reality", "show":
		return "variety"
	case "series", "tv", "drama", "short_drama", "shortdrama":
		return "series"
	default:
		return "series"
	}
}

// kindSignal reads an mp4 or hls hint from a declared kind or an address and
// returns "" when the text says neither. An HLS marker anywhere wins over an
// mp4 one: an address that serves a playlist is HLS even when it also looks
// like an mp4.
func kindSignal(raw string) string {
	text := strings.ToLower(strings.TrimSpace(raw))
	// A bare word is the declared kind, not an address.
	switch text {
	case "":
		return ""
	case "hls", "m3u8", "m3u":
		return "hls"
	case "mp4", "m4v", "mov":
		return "mp4"
	}
	// An address is judged by its path, never by its query or fragment: a
	// CDN address carries opaque tokens in the query, and a token that happens
	// to spell a format name is not evidence of that format.
	path := text
	if parsed, err := url.Parse(text); err == nil && parsed.Path != "" {
		path = strings.ToLower(parsed.Path)
	} else if cut := strings.IndexAny(path, "?#"); cut >= 0 {
		path = path[:cut]
	}
	switch {
	case strings.Contains(path, ".m3u8"), strings.Contains(path, ".m3u"):
		return "hls"
	case strings.HasSuffix(path, ".mp4"), strings.HasSuffix(path, ".m4v"), strings.HasSuffix(path, ".mov"):
		return "mp4"
	}
	return ""
}

// inferURLKind decides mp4 versus hls from one string, defaulting to mp4.
func inferURLKind(raw string) string {
	if kind := kindSignal(raw); kind != "" {
		return kind
	}
	return "mp4"
}

// playbackURLKind decides the kind of a playable line. The address is the
// authority: an upstream may declare "mp4" for a URL that actually serves an
// HLS playlist, so a signal in the address always beats the declared kind.
func playbackURLKind(declared, address string) string {
	if kind := kindSignal(address); kind != "" {
		return kind
	}
	if kind := kindSignal(declared); kind != "" {
		return kind
	}
	return "mp4"
}
