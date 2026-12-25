package videocache

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
)

func randomToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func (c *Cache) checkToken(given string) bool {
	if c.token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(given), []byte(c.token)) == 1
}

// checkTarget blocks loopback, private, link-local, unspecified, and multicast
// targets unless AllowPrivate is set, preventing the local proxy from relaying
// requests to internal services.
func (c *Cache) checkTarget(parsed *url.URL) error {
	if parsed == nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return errors.New("videocache: bad media url")
	}
	if c.allowPrivate {
		return nil
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "" {
		return errors.New("videocache: empty host")
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return errors.New("videocache: private host blocked")
	}
	if ip := net.ParseIP(host); ip != nil && isBlockedIP(ip) {
		return errors.New("videocache: private ip blocked")
	}
	return nil
}

func (c *Cache) wrapProxy(fn func(*http.Request) (*url.URL, error)) func(*http.Request) (*url.URL, error) {
	return func(req *http.Request) (*url.URL, error) {
		proxyURL, err := fn(req)
		if err != nil || proxyURL == nil {
			return proxyURL, err
		}
		if addr := proxyHostPort(proxyURL); addr != "" {
			c.proxyMu.Lock()
			if c.proxyAddrs == nil {
				c.proxyAddrs = map[string]struct{}{}
			}
			c.proxyAddrs[addr] = struct{}{}
			c.proxyMu.Unlock()
		}
		return proxyURL, nil
	}
}

func (c *Cache) isProxyAddr(addr string) bool {
	key := strings.ToLower(addr)
	c.proxyMu.RLock()
	_, ok := c.proxyAddrs[key]
	c.proxyMu.RUnlock()
	return ok
}

func proxyHostPort(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return ""
	}
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "http":
			port = "80"
		case "https":
			port = "443"
		case "socks5", "socks5h":
			port = "1080"
		default:
			return ""
		}
	}
	return net.JoinHostPort(host, port)
}

func (c *Cache) dialContext(dialer *net.Dialer) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if c.allowPrivate || c.isProxyAddr(addr) {
			return dialer.DialContext(ctx, network, addr)
		}
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		lookup := c.lookupIP
		if lookup == nil {
			lookup = net.DefaultResolver.LookupIPAddr
		}
		ips, err := lookup(ctx, host)
		if err != nil {
			return nil, err
		}
		var allowed []net.IPAddr
		for _, ip := range ips {
			if !isBlockedIP(ip.IP) {
				allowed = append(allowed, ip)
			}
		}
		if len(allowed) == 0 {
			return nil, errors.New("videocache: private ip blocked")
		}
		var lastErr error
		for _, ip := range allowed {
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		return nil, lastErr
	}
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}
