package check

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// fakeProxy answers CONNECT and pipes to target, or refuses with 403.
func fakeProxy(t *testing.T, target string, allow bool, gotAuth *string) *url.URL {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				req, err := http.ReadRequest(bufio.NewReader(c))
				if err != nil {
					return
				}
				if gotAuth != nil {
					*gotAuth = req.Header.Get("Proxy-Authorization")
				}
				if !allow || req.Method != "CONNECT" {
					_, _ = io.WriteString(c, "HTTP/1.1 403 Forbidden\r\n\r\n")
					return
				}
				up, err := net.Dial("tcp", target)
				if err != nil {
					return
				}
				defer func() { _ = up.Close() }()
				// A broken pipe here shows up as a failed client call in the test itself.
				_, _ = io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n")
				go func() { _, _ = io.Copy(up, c) }()
				_, _ = io.Copy(c, up)
			}(c)
		}
	}()
	return &url.URL{Scheme: "http", Host: ln.Addr().String(), User: url.UserPassword("u", "p")}
}

func TestConnectViaProxy(t *testing.T) {
	p := build(t, "p384", "p256", "p256", "Google Trust Services", time.Now().Add(-days(1)), time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC))
	addr := serve(t, p)
	var auth string
	pu := fakeProxy(t, addr, true, &auth)
	o := Options{Roots: p.roots, Timeout: 5 * time.Second,
		Dial: func(ctx context.Context, n, a string) (net.Conn, error) {
			return connectVia(ctx, &net.Dialer{}, pu, a)
		}}
	r := CheckHost(context.Background(), "shop.example", o)
	if r.Error != "" || !r.Trusted || r.Worst() != Breaks {
		t.Fatalf("through proxy: %+v", r)
	}
	if !strings.HasPrefix(auth, "Basic ") {
		t.Fatalf("proxy auth not sent: %q", auth)
	}
}

func TestConnectViaProxyRefused(t *testing.T) {
	pu := fakeProxy(t, "127.0.0.1:1", false, nil)
	_, err := connectVia(context.Background(), &net.Dialer{}, pu, "shop.example:443")
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("want 403 error, got %v", err)
	}
}

func TestProxyDialerDirectWhenNoProxy(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "")
	t.Setenv("https_proxy", "")
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	defer func() { _ = ln.Close() }()
	c, err := ProxyDialer()(context.Background(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
}

func TestProxySchemeRejected(t *testing.T) {
	_, err := connectVia(context.Background(), &net.Dialer{}, &url.URL{Scheme: "socks5", Host: "127.0.0.1:1080"}, "a:443")
	if err == nil || !strings.Contains(err.Error(), "socks5") {
		t.Fatalf("got %v", err)
	}
}
