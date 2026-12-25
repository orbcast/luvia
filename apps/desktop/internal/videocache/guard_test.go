package videocache

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestCheckTargetRejectsUnsafeAddresses(t *testing.T) {
	c := &Cache{}
	blocked := []string{
		"",
		"file:///etc/passwd",
		"http://localhost/video.mp4",
		"https://sub.localhost./video.mp4",
		"http://127.0.0.1:8080/a.mp4",
		"http://[::1]/a.mp4",
		"http://10.0.0.5/a.mp4",
		"http://172.16.0.1/a.mp4",
		"http://192.168.1.1/a.mp4",
		"http://169.254.169.254/latest/meta-data/",
		"http://0.0.0.0/a.mp4",
		"http://224.0.0.1/a.mp4",
	}
	for _, raw := range blocked {
		parsed, _ := url.Parse(raw)
		if err := c.checkTarget(parsed); err == nil {
			t.Fatalf("checkTarget(%q) = nil, want error", raw)
		}
	}
	allowed, _ := url.Parse("https://cdn.example.com/video.mp4")
	if err := c.checkTarget(allowed); err != nil {
		t.Fatalf("checkTarget(public) = %v, want nil", err)
	}
	c.allowPrivate = true
	loopback, _ := url.Parse("http://127.0.0.1:8080/a.mp4")
	if err := c.checkTarget(loopback); err != nil {
		t.Fatalf("checkTarget(loopback with AllowPrivate) = %v, want nil", err)
	}
}

func TestDialContextFiltersResolvedPrivateIPs(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr == nil {
			_ = conn.Close()
		}
	}()

	dialer := &net.Dialer{Timeout: time.Second}
	c := &Cache{
		lookupIP: func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{
				{IP: net.ParseIP("127.0.0.1")},
				{IP: net.ParseIP("10.0.0.2")},
				{IP: net.ParseIP("169.254.169.254")},
			}, nil
		},
	}
	if _, err := c.dialContext(dialer)(t.Context(), "tcp", "evil.example:80"); err == nil {
		t.Fatal("expected dial to fail when all resolved IPs are blocked")
	}

	c.lookupIP = func(context.Context, string) ([]net.IPAddr, error) {
		return nil, errors.New("dns down")
	}
	if _, err := c.dialContext(dialer)(t.Context(), "tcp", "evil.example:80"); err == nil {
		t.Fatal("expected dns error to propagate")
	}

	if _, err := c.dialContext(dialer)(t.Context(), "tcp", "missing-port"); err == nil {
		t.Fatal("expected SplitHostPort error for address without port")
	}

	c.allowPrivate = true
	conn, err := c.dialContext(dialer)(t.Context(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("expected AllowPrivate dial to succeed: %v", err)
	}
	_ = conn.Close()
}

func TestDialContextSkipsPrivateAndDialsPublicIP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())

	// Supply a loopback IP first and an unreachable public TEST-NET-1 IP second.
	// The dial must skip 127.0.0.1 and never accept on our local listener.
	accepted := make(chan struct{}, 1)
	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr == nil {
			accepted <- struct{}{}
			_ = conn.Close()
		}
	}()

	c := &Cache{
		lookupIP: func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{
				{IP: net.ParseIP("127.0.0.1")},
				{IP: net.ParseIP("192.0.2.1")},
			}, nil
		},
	}
	dialer := &net.Dialer{Timeout: 100 * time.Millisecond}
	conn, err := c.dialContext(dialer)(t.Context(), "tcp", net.JoinHostPort("mixed.example", port))
	if err == nil {
		// A machine behind a tunnel may have any address answer. What counts is
		// which one was dialled.
		remote := conn.RemoteAddr().String()
		_ = conn.Close()
		if want := net.JoinHostPort("192.0.2.1", port); remote != want {
			t.Fatalf("connected to %s, want the public address %s", remote, want)
		}
	}
	select {
	case <-accepted:
		t.Fatal("dialContext connected to blocked loopback IP")
	default:
	}
}

func TestGuardTokenAndNilIP(t *testing.T) {
	if !isBlockedIP(nil) {
		t.Fatal("nil IP must be blocked")
	}
	var c Cache
	if c.checkToken("") || c.checkToken("abc") {
		t.Fatal("empty token must reject all inputs")
	}
	tok, err := randomToken()
	if err != nil || len(tok) != 32 {
		t.Fatalf("randomToken() = %q, %v", tok, err)
	}
	c.token = tok
	if !c.checkToken(tok) || c.checkToken(tok+"x") {
		t.Fatal("checkToken did not match expected token")
	}
}

func TestLoopbackEnvProxyAllowedWhileDirectPrivateBlocked(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = io.WriteString(w, "proxied-video")
	}))
	defer proxy.Close()

	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("http_proxy", proxy.URL)
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")

	c, err := New(t.TempDir(), Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer c.Close()

	// Going through the configured loopback HTTP proxy to a public hostname must work.
	resp, err := http.Get(c.ProxyURL("http://media.example.com/clip.mp4"))
	if err != nil {
		t.Fatalf("GET via cache proxy: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != "proxied-video" {
		t.Fatalf("status=%d body=%q, want 200 %q", resp.StatusCode, body, "proxied-video")
	}

	// Direct requests to the loopback proxy address itself must remain blocked.
	parsed, _ := url.Parse(proxy.URL)
	if err := c.checkTarget(parsed); err == nil {
		t.Fatalf("checkTarget(%q) = nil, want private ip blocked", proxy.URL)
	}

	// A DNS-rebinding dial to a hostname on the proxy port must still be blocked.
	_, port, _ := net.SplitHostPort(parsed.Host)
	c.lookupIP = func(context.Context, string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
	}
	dialer := &net.Dialer{Timeout: time.Second}
	if _, err := c.dialContext(dialer)(t.Context(), "tcp", net.JoinHostPort("rebind.example", port)); err == nil || !strings.Contains(err.Error(), "private ip blocked") {
		t.Fatalf("rebind dial err = %v, want private ip blocked", err)
	}
}

func TestProxyHostPort(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"http://127.0.0.1:7890", "127.0.0.1:7890"},
		{"http://PROXY.Example", "proxy.example:80"},
		{"https://proxy.example", "proxy.example:443"},
		{"socks5://[::1]", "[::1]:1080"},
		{"socks5h://127.0.0.1", "127.0.0.1:1080"},
		{"ftp://proxy.example", ""},
		{"http://", ""},
	}
	for _, tc := range cases {
		u, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatalf("url.Parse(%q): %v", tc.raw, err)
		}
		if got := proxyHostPort(u); got != tc.want {
			t.Errorf("proxyHostPort(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}
