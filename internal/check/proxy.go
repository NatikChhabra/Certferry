package check

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// ProxyDialer returns a dial func that tunnels through the HTTPS_PROXY /
// NO_PROXY settings with HTTP CONNECT, or nil when no proxy applies to any
// host. Many MSP networks only reach the internet through a proxy.
func ProxyDialer() func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		req := &http.Request{URL: &url.URL{Scheme: "https", Host: addr}}
		pu, err := http.ProxyFromEnvironment(req)
		d := &net.Dialer{}
		if err != nil || pu == nil {
			return d.DialContext(ctx, network, addr)
		}
		return connectVia(ctx, d, pu, addr)
	}
}

func connectVia(ctx context.Context, d *net.Dialer, pu *url.URL, addr string) (net.Conn, error) {
	port := pu.Port()
	switch pu.Scheme {
	case "http", "":
		if port == "" {
			port = "80"
		}
	case "https":
		if port == "" {
			port = "443"
		}
	default:
		return nil, fmt.Errorf("proxy scheme %q not supported (use http or https)", pu.Scheme)
	}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(pu.Hostname(), port))
	if err != nil {
		return nil, fmt.Errorf("proxy %s: %w", pu.Hostname(), err)
	}
	if pu.Scheme == "https" {
		tc := tls.Client(c, &tls.Config{ServerName: pu.Hostname()})
		if err := tc.HandshakeContext(ctx); err != nil {
			_ = c.Close() // already failing; the error returned below is the one that matters
			return nil, fmt.Errorf("proxy TLS: %w", err)
		}
		c = tc
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(dl)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n", addr, addr)
	if pu.User != nil {
		pw, _ := pu.User.Password()
		tok := base64.StdEncoding.EncodeToString([]byte(pu.User.Username() + ":" + pw))
		fmt.Fprintf(&b, "Proxy-Authorization: Basic %s\r\n", tok)
	}
	b.WriteString("\r\n")
	if _, err := c.Write([]byte(b.String())); err != nil {
		_ = c.Close() // already failing; the error returned below is the one that matters
		return nil, err
	}
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, &http.Request{Method: "CONNECT"})
	if err != nil {
		_ = c.Close() // already failing; the error returned below is the one that matters
		return nil, fmt.Errorf("proxy CONNECT: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = c.Close() // already failing; the error returned below is the one that matters
		return nil, fmt.Errorf("proxy CONNECT %s: %s", addr, resp.Status)
	}
	if br.Buffered() > 0 {
		_ = c.Close() // already failing; the error returned below is the one that matters
		return nil, fmt.Errorf("proxy sent data before the tunnel opened")
	}
	return c, nil
}
