package check

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/natikchhabra/boottop/internal/rdp"
)

// Result is the report for one target.
type Result struct {
	Target     string     `json:"target"`
	Address    string     `json:"address,omitempty"`
	Error      string     `json:"error,omitempty"`
	Subject    string     `json:"subject,omitempty"`
	Issuer     string     `json:"issuer,omitempty"`
	KeyType    string     `json:"key_type,omitempty"`
	NotAfter   *time.Time `json:"not_after,omitempty"`
	DaysLeft   *int       `json:"days_left,omitempty"`
	Lifetime   *int       `json:"lifetime_days,omitempty"`
	Chain      []Link     `json:"chain,omitempty"`
	Trusted    bool       `json:"trusted"`
	TrustError string     `json:"trust_error,omitempty"`
	Findings   []Finding  `json:"findings"`
}

// Link is one certificate in the chain shown to the user.
type Link struct {
	Name    string `json:"name"`
	KeyType string `json:"key_type"`
	From    string `json:"from"` // "served" or "trust store"
}

// Worst is the most severe finding, or -1 when there are none.
func (r Result) Worst() Severity {
	w := Severity(-1)
	for _, f := range r.Findings {
		if f.Severity > w {
			w = f.Severity
		}
	}
	return w
}

// Options control how hosts are fetched.
type Options struct {
	Timeout time.Duration
	Roots   *x509.CertPool // nil = OS trust store
	Now     func() time.Time
	// Dial lets tests replace the network. nil = net.Dialer.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

// ParseTarget turns "example.com", "example.com:8443" or
// "https://example.com/x" into a server name and dial address.
func ParseTarget(t string) (serverName, addr string, err error) {
	t = strings.TrimSpace(t)
	if t == "" {
		return "", "", errors.New("empty target")
	}
	defPort := "443"
	if strings.Contains(t, "://") {
		u, perr := url.Parse(t)
		if perr != nil {
			return "", "", perr
		}
		if strings.EqualFold(u.Scheme, "rdp") {
			defPort = "3389"
		}
		t = u.Host
	}
	host, port, splitErr := net.SplitHostPort(t)
	if splitErr != nil {
		host, port = strings.Trim(t, "[]"), defPort
	}
	if host == "" {
		return "", "", fmt.Errorf("no host in %q", t)
	}
	addr = net.JoinHostPort(host, port)
	// Found by fuzzing: input like "0]0" used to pass and fail later at dial with a confusing address error.
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return "", "", fmt.Errorf("not a host name or address: %q", t)
	}
	return host, addr, nil
}

// CheckHost connects, reads the chain the server sends and analyses it.
func CheckHost(ctx context.Context, target string, o Options) Result {
	r := Result{Target: target}
	host, addr, err := ParseTarget(target)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	r.Address = addr
	timeout := o.Timeout
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	dial := o.Dial
	if dial == nil {
		d := &net.Dialer{}
		dial = d.DialContext
	}
	raw, err := dial(ctx, "tcp", addr)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	// The connection is only read from (the RDP request is a few bytes whose Write error is checked); a Close error changes nothing.
	defer func() { _ = raw.Close() }()
	if dl, ok := ctx.Deadline(); ok {
		_ = raw.SetDeadline(dl)
	}
	// RDP (port 3389 or rdp://) needs its connection request before TLS.
	if _, port, _ := net.SplitHostPort(addr); port == "3389" || strings.HasPrefix(strings.ToLower(target), "rdp://") {
		if err := rdp.Negotiate(raw); err != nil {
			r.Error = err.Error()
			return r
		}
	}
	sni := host
	if net.ParseIP(host) != nil {
		sni = "" // no SNI for IP literals
	}
	// We verify ourselves below so we can still report on broken or private
	// chains instead of failing the handshake.
	conn := tls.Client(raw, &tls.Config{ServerName: sni, InsecureSkipVerify: true}) // #nosec G402 -- checker inspects broken chains; trust is verified separately below //nolint:gosec
	if err := conn.HandshakeContext(ctx); err != nil {
		r.Error = "TLS handshake: " + err.Error()
		return r
	}
	served := conn.ConnectionState().PeerCertificates
	return analyseChain(r, host, served, o)
}

// CheckPEM reads a PEM file (leaf first, then any intermediates), for certs
// exported from servers the checker cannot reach.
func CheckPEM(path, dnsName string, o Options) Result {
	data, err := os.ReadFile(path) // #nosec G304 -- the operator names the file
	if err != nil {
		return Result{Target: path, Error: err.Error()}
	}
	return CheckPEMData(path, data, dnsName, o)
}

// CheckPEMData is CheckPEM for PEM bytes already in memory; label names the
// source in the report. data is untrusted input and may be anything.
func CheckPEMData(label string, data []byte, dnsName string, o Options) Result {
	r := Result{Target: label}
	var certs []*x509.Certificate
	for {
		var b *pem.Block
		b, data = pem.Decode(data)
		if b == nil {
			break
		}
		if b.Type != "CERTIFICATE" {
			continue
		}
		c, perr := x509.ParseCertificate(b.Bytes)
		if perr != nil {
			r.Error = perr.Error()
			return r
		}
		certs = append(certs, c)
	}
	if len(certs) == 0 {
		r.Error = "no CERTIFICATE blocks found"
		return r
	}
	if dnsName == "" && len(certs[0].DNSNames) > 0 {
		dnsName = certs[0].DNSNames[0]
	}
	return analyseChain(r, dnsName, certs, o)
}

func analyseChain(r Result, host string, served []*x509.Certificate, o Options) Result {
	if len(served) == 0 {
		r.Error = "server sent no certificate"
		return r
	}
	now := o.now()
	leaf := served[0]
	inter := x509.NewCertPool()
	for _, c := range served[1:] {
		inter.AddCert(c)
	}
	// Full check: name and time, like a browser.
	vo := x509.VerifyOptions{Roots: o.Roots, Intermediates: inter, CurrentTime: now}
	isIP := net.ParseIP(host) != nil
	if !isIP {
		vo.DNSName = host
	}
	chains, verr := leaf.Verify(vo)
	if verr == nil && isIP && host != "" {
		verr = leaf.VerifyHostname(host)
	}
	if verr == nil {
		r.Trusted = true
	} else {
		r.TrustError = verr.Error()
		// Build the path again without the name and time checks, so a wrong
		// name or an expired leaf still shows which root it chains to.
		at := now
		if now.After(leaf.NotAfter) || now.Before(leaf.NotBefore) {
			at = leaf.NotBefore.Add(leaf.NotAfter.Sub(leaf.NotBefore) / 2)
		}
		chains, _ = leaf.Verify(x509.VerifyOptions{Roots: o.Roots, Intermediates: inter, CurrentTime: at})
	}
	var verified []*x509.Certificate
	if len(chains) > 0 {
		verified = chains[0]
	}

	r.Subject = name(leaf)
	r.Issuer = leaf.Issuer.CommonName
	r.KeyType = KeyType(leaf)
	na, dl, lt := leaf.NotAfter, DaysLeft(leaf, now), LifetimeDays(leaf)
	r.NotAfter, r.DaysLeft, r.Lifetime = &na, &dl, &lt
	for _, c := range served {
		r.Chain = append(r.Chain, Link{name(c), KeyType(c), "served"})
	}
	if len(verified) > 0 {
		last := verified[len(verified)-1]
		if string(last.Raw) != string(served[len(served)-1].Raw) {
			r.Chain = append(r.Chain, Link{name(last), KeyType(last), "trust store"})
		}
	}
	r.Findings = Analyze(Input{Served: served, Chains: chains, Trusted: r.Trusted, Now: now})
	if r.Findings == nil {
		r.Findings = []Finding{}
	}
	return r
}

// CheckAll runs CheckHost over many targets with a worker limit, keeping
// input order.
func CheckAll(ctx context.Context, targets []string, workers int, o Options) []Result {
	if workers < 1 {
		workers = 1
	}
	out := make([]Result, len(targets))
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, t string) {
			defer wg.Done()
			defer func() { <-sem }()
			out[i] = CheckHost(ctx, t, o)
		}(i, t)
	}
	wg.Wait()
	return out
}
