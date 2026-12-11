// Package pinned makes HTTPS clients for devices with self-signed
// certificates (Proxmox, OPNsense): the device is trusted only when it serves
// a certificate whose SHA-256 fingerprint the operator pinned.
package pinned

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/natikchhabra/boottop/internal/deploy"
)

// Norm lower-cases a fingerprint and drops colons and spaces.
func Norm(s string) string {
	return strings.ToLower(strings.NewReplacer(":", "", " ", "").Replace(s))
}

// Fingerprint is the SHA-256 of a certificate in the form Norm returns.
func Fingerprint(c *x509.Certificate) string {
	s := sha256.Sum256(c.Raw)
	return hex.EncodeToString(s[:])
}

// Client reads the certificate addr serves now, accepts it only when allowed
// says its fingerprint is pinned, and returns a client that verifies the real
// connection against exactly that certificate. A token sent through it only
// reaches a server that holds a pinned key.
func Client(ctx context.Context, addr string, allowed func(fp string) bool) (*http.Client, error) {
	c, err := deploy.Served(ctx, deploy.Probe{Addr: addr}, nil)
	if err != nil {
		return nil, err
	}
	if fp := Fingerprint(c); !allowed(fp) {
		return nil, fmt.Errorf("API certificate %s is not the pinned one", fp)
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	name := host
	if net.ParseIP(host) == nil || !hasIP(c, host) {
		switch {
		case len(c.DNSNames) > 0:
			name = c.DNSNames[0]
		case c.Subject.CommonName != "":
			name = c.Subject.CommonName
		default:
			return nil, errors.New("pinned certificate names no host")
		}
	}
	pool := x509.NewCertPool()
	pool.AddCert(c)
	cfg := &tls.Config{RootCAs: pool, ServerName: name, MinVersion: tls.VersionTLS12}
	// A pinned certificate is trusted by fingerprint even when it has expired:
	// renewing an expired certificate is the job. Validity is checked as of a
	// moment inside the certificate's own life.
	if now := time.Now(); now.Before(c.NotBefore) || now.After(c.NotAfter) {
		at := c.NotBefore.Add(time.Second)
		cfg.Time = func() time.Time { return at }
	}
	tr := &http.Transport{TLSClientConfig: cfg, DisableKeepAlives: true}
	return &http.Client{Transport: tr, Timeout: 30 * time.Second}, nil
}

func hasIP(c *x509.Certificate, host string) bool {
	ip := net.ParseIP(host)
	for _, x := range c.IPAddresses {
		if x.Equal(ip) {
			return true
		}
	}
	return false
}
