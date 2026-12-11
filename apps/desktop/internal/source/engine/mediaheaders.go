package engine

import (
	"context"
	"net/url"
	"strings"

	"luvia/apps/desktop/internal/source/rule"
)

// defaultPlaybackUserAgent is sent when neither the rule nor a line names one.
// A signed CDN that filters on the User-Agent answers an empty one with a 403,
// and a request without any is not what a browser makes.
const defaultPlaybackUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// mediaHeaders are the rule-level headers that belong to a media request. The
// rule's own headers describe its API — an Accept of application/json or a
// client-version header — and sending those to a CDN would be wrong, so only
// the ones a browser also sends to a video URL are inherited.
var mediaHeaders = []string{"User-Agent", "Referer", "Origin", "Accept-Language"}

// playbackHeaders works out the headers the resolved address has to be fetched
// with: the media headers the rule declares, the session cookie when the
// address is on the catalogue's own host, and the line's own playbackHeaders,
// which win over both. The player and the cache only pass the result on.
func (s *sourceImpl) playbackHeaders(ctx context.Context, site callSite, lines rule.Lines, option lineOption, vars map[string]any, address string) map[string]string {
	headers := map[string]string{}
	for _, name := range mediaHeaders {
		for _, header := range s.rule.HTTP.Headers {
			if !strings.EqualFold(header.Name, name) {
				continue
			}
			if rendered, ok := s.render(expandEnv(header.Value), scope{vars: vars}); ok && rendered != "" {
				headers[name] = rendered
			}
		}
	}
	// The cookie is the catalogue's own credential. A CDN on another host has
	// no use for it and would only be handed a credential it never asked for.
	if s.session != nil && sameHost(s.rule.BaseURL, address) {
		if cookie, err := s.session.cookie(ctx, site); err == nil && cookie != "" {
			headers["Cookie"] = s.session.spec.Cookie + "=" + cookie
		}
	}
	sc := itemScope(option.item, option.index, vars)
	sc.vars["ticket"] = option.ticket
	for _, header := range lines.PlaybackHeaders {
		name := strings.TrimSpace(header.Name)
		if name == "" {
			continue
		}
		rendered, ok := s.render(expandEnv(header.Value), sc)
		if !ok {
			// A hole the line's own data could not fill is dropped rather than
			// sent as a literal template, which no CDN would accept.
			continue
		}
		headers[name] = rendered
	}
	if headers["User-Agent"] == "" {
		headers["User-Agent"] = defaultPlaybackUserAgent
	}
	return headers
}

// sameHost reports whether address is served by the host the rule is written
// against. A rule that names no baseURL owns no host, so nothing is same-host.
func sameHost(baseURL, address string) bool {
	base, err := url.Parse(baseURL)
	if err != nil || base.Host == "" {
		return false
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" {
		return false
	}
	return strings.EqualFold(base.Host, parsed.Host)
}
