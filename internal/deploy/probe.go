package deploy

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/natikchhabra/boottop/internal/rdp"
)

// Probe says how to reach the live service after a deploy.
type Probe struct {
	Addr     string // host:port
	SNI      string // server name to send; empty for none
	Protocol string // "tls" (default) or "rdp"
}

// Dialer opens a TCP connection. Tests replace it.
type Dialer func(ctx context.Context, network, addr string) (net.Conn, error)

// Served connects and returns the leaf certificate the service presents.
func Served(ctx context.Context, p Probe, dial Dialer) (*x509.Certificate, error) {
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	c, err := dial(ctx, "tcp", p.Addr)
	if err != nil {
		return nil, err
	}
	// Only a certificate is read from this connection; a Close error cannot change the answer.
	defer func() { _ = c.Close() }()
	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(dl)
	}
	if p.Protocol == "rdp" {
		if err := rdp.Negotiate(c); err != nil {
			return nil, err
		}
	}
	// Verification is not the point here: we compare the exact certificate.
	tc := tls.Client(c, &tls.Config{ServerName: p.SNI, InsecureSkipVerify: true}) // #nosec G402 -- we compare the exact served certificate, not trust //nolint:gosec
	if err := tc.HandshakeContext(ctx); err != nil {
		return nil, fmt.Errorf("TLS handshake with %s: %w", p.Addr, err)
	}
	certs := tc.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return nil, errors.New("service sent no certificate")
	}
	return certs[0], nil
}

// sameCert compares a served leaf to a thumbprint.
func sameCert(c *x509.Certificate, thumb string) bool {
	return c != nil && bytes.EqualFold([]byte(Thumbprint(c)), []byte(thumb))
}
