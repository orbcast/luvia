package videocache

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"regexp"
	"strings"
)

// Prefetch warms what a viewer is likely to open next, in the background and
// without an answer to wait for. Only an HLS playlist is warmed: it names the
// bytes an episode opens on, while a single media address does not, so fetching
// one would download a whole film the viewer may never watch.
func (c *Cache) Prefetch(raw string) {
	c.PrefetchWithHeaders(raw, nil)
}

// PrefetchWithHeaders is Prefetch for an address that has to be fetched with
// headers, which the warmed playlist and everything it names inherit.
func (c *Cache) PrefetchWithHeaders(raw string, headers map[string]string) {
	if c == nil || c.ctx == nil || !isPlaylistAddress(raw) {
		return
	}
	if parsed, err := url.Parse(raw); err != nil || c.checkTarget(parsed) != nil {
		return
	}
	c.remember(raw, headers)
	go c.prefetchPlaylist(raw, prefetchHops)
}

// isPlaylistAddress is a cheap guess from the address alone, used only to decide
// whether warming is worth a request. The playlist tag in the body is the real
// test; a wrong guess here costs one fetch and warms nothing.
func isPlaylistAddress(raw string) bool {
	return strings.Contains(strings.ToLower(raw), "m3u8")
}

// prefetchPlaylist fetches raw when it is not held yet and, while hops remain,
// warms the leading segments the playlist names.
func (c *Cache) prefetchPlaylist(raw string, hops int) {
	if c.ctx.Err() != nil {
		return
	}
	body, ok := c.prefetchObject(raw)
	if !ok || !bytes.HasPrefix(body, playlistTag) {
		return
	}
	if hops <= 0 {
		return
	}
	base, err := url.Parse(raw)
	if err != nil {
		return
	}
	refs := playlistRefs(string(body))
	headers := c.headersFor(raw)
	for _, ref := range refs[:min(prefetchSegments, len(refs))] {
		target, ok := c.resolveRef(base, ref)
		if !ok {
			continue
		}
		// A warmed segment sits behind the same CDN the playlist came from, so
		// it is fetched the same way the playback would fetch it.
		c.inherit(target, headers)
		if c.ctx.Err() != nil {
			return
		}
		if body, ok := c.prefetchObject(target); ok && bytes.HasPrefix(body, playlistTag) {
			c.prefetchPlaylist(target, hops-1)
		}
	}
}

// resolveRef is the upstream address of a playlist's reference. A stored
// playlist has been rewritten to point at this proxy, and fetching those would
// have the cache fetch itself.
func (c *Cache) resolveRef(base *url.URL, ref string) (string, bool) {
	target, err := url.Parse(c.originOf(ref))
	if err != nil {
		return "", false
	}
	if !target.IsAbs() {
		target = base.ResolveReference(target)
	}
	return target.String(), target.Scheme == "http" || target.Scheme == "https"
}

// prefetchObject stores raw when the cache does not hold it yet, and returns the
// bytes it holds either way so a playlist can be read without a second fetch.
func (c *Cache) prefetchObject(raw string) ([]byte, bool) {
	path := c.pathOf(keyOf(raw))
	if info, err := os.Stat(path); err == nil && info.Size() > 0 {
		return readHead(path), true
	}
	if c.running(path) != nil || !c.prefetchRoom() {
		// A playback fetching this object is the warm-up already.
		return nil, false
	}
	if c.fetch(c.ctx, raw) != nil {
		return nil, false
	}
	return readHead(path), true
}

// fetch brings a whole object ahead of need. A playback that comes for it
// meanwhile reads along, and it goes on when ctx ends only for that one.
func (c *Cache) fetch(ctx context.Context, raw string) error {
	s, err := c.spoolFor(raw)
	if err != nil {
		return err
	}
	defer s.leave()
	c.ahead(s)
	reading := s.enter(0, false, false)
	defer s.exit(reading)
	if err = s.wait(ctx, func() bool { return s.done || s.large() }); err != nil {
		// Nothing whole was stored, so nothing is warm.
		c.watched(s.key)
	}
	return err
}

// ahead marks an object as fetched ahead of need, unless a playback had some of
// it. It is marked before its first byte lands: counting bytes can evict, and one
// not marked yet would take the room of what is watched.
func (c *Cache) ahead(s *spool) {
	s.mu.Lock()
	kept := s.kept
	s.mu.Unlock()
	if kept {
		return
	}
	c.mu.Lock()
	c.unwatched[s.key] = struct{}{}
	c.mu.Unlock()
}

// originOf maps a reference back to its upstream address, undoing the proxy
// rewrite a stored playlist carries.
func (c *Cache) originOf(ref string) string {
	parsed, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	base, err := url.Parse(c.baseURL)
	if err != nil {
		return ref
	}
	if !strings.EqualFold(parsed.Scheme, base.Scheme) || !strings.EqualFold(parsed.Host, base.Host) || parsed.Path != "/media" {
		return ref
	}
	if raw := parsed.Query().Get("u"); raw != "" {
		return raw
	}
	return ref
}

// playlistRefs lists the media a playlist names, in order: a master names its
// variants, a variant names its segments, and the first entries of either are
// what an episode opens on. Tags are skipped; their URI attributes are not
// media a prefetch should fetch.
func playlistRefs(playlist string) []string {
	var refs []string
	for _, line := range strings.Split(playlist, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		refs = append(refs, trimmed)
	}
	return refs
}

var cachedProxyRef = regexp.MustCompile(`http://127\.0\.0\.1:\d+/media\?[^"'\s]+`)

func (c *Cache) rebindPlaylist(body []byte) []byte {
	return cachedProxyRef.ReplaceAllFunc(body, func(match []byte) []byte {
		parsed, err := url.Parse(string(match))
		if err != nil {
			return match
		}
		raw := parsed.Query().Get("u")
		if raw == "" {
			return match
		}
		return []byte(c.proxyURLFor(raw))
	})
}

var uriAttr = regexp.MustCompile(`URI="([^"]*)"`)

// rewritePlaylist points every URI in an HLS playlist at the proxy, resolving
// relative references against the playlist's own address. The headers the
// playlist was fetched with are handed to every reference it names: a variant,
// a segment and a key sit behind the same CDN that asked for the Referer, and
// the player asks the proxy for them without any header of its own.
func (c *Cache) rewritePlaylist(body []byte, base *url.URL, headers map[string]string) []byte {
	lines := strings.Split(string(body), "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#EXTM3U") {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			lines[i] = uriAttr.ReplaceAllStringFunc(line, func(match string) string {
				parts := uriAttr.FindStringSubmatch(match)
				if len(parts) < 2 {
					return match
				}
				return `URI="` + c.proxyRef(base, parts[1], headers) + `"`
			})
			continue
		}
		lines[i] = c.proxyRef(base, trimmed, headers)
	}
	return []byte(strings.Join(lines, "\n"))
}

// proxyRef routes one playlist reference through the proxy, carrying the
// playlist's headers to it.
func (c *Cache) proxyRef(base *url.URL, ref string, headers map[string]string) string {
	parsed, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	absolute := parsed
	if !parsed.IsAbs() {
		absolute = base.ResolveReference(parsed)
	}
	c.inherit(absolute.String(), headers)
	return c.ProxyURL(absolute.String())
}
