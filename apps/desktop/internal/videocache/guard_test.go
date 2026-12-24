package videocache

import (
	"context"
	"errors"
	"net"
	"net/url"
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
