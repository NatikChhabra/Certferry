package check

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ---- test PKI helpers ----

type node struct {
	cert *x509.Certificate
	key  crypto.Signer
}

var serial int64

func newKey(t *testing.T, kind string) crypto.Signer {
	t.Helper()
	var k crypto.Signer
	var err error
	switch kind {
	case "p256":
		k, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case "p384":
		k, err = ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	case "rsa2048":
		k, err = rsa.GenerateKey(rand.Reader, 2048)
	case "rsa1024":
		k, err = rsa.GenerateKey(rand.Reader, 1024)
	default:
		t.Fatalf("unknown key %s", kind)
	}
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// issue makes a cert. parent nil = self-signed root.
func issue(t *testing.T, parent *node, cn, org, kind string, isCA bool, from, to time.Time, dns ...string) *node {
	t.Helper()
	serial++
	k := newKey(t, kind)
	tpl := &x509.Certificate{
		SerialNumber:          big.NewInt(serial),
		Subject:               pkix.Name{CommonName: cn, Organization: []string{org}},
		NotBefore:             from,
		NotAfter:              to,
		IsCA:                  isCA,
		BasicConstraintsValid: true,
		DNSNames:              dns,
	}
	if isCA {
		tpl.KeyUsage = x509.KeyUsageCertSign | x509.KeyUsageCRLSign
	} else {
		tpl.KeyUsage = x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment
		tpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
		tpl.IPAddresses = []net.IP{net.ParseIP("127.0.0.1")}
	}
	signerCert, signerKey := tpl, k
	if parent != nil {
		signerCert, signerKey = parent.cert, parent.key
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, signerCert, k.Public(), signerKey)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &node{c, k}
}

var (
	now     = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	longAgo = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	farOut  = time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC)
)

type pki struct {
	root, inter, leaf *node
	roots             *x509.CertPool
}

// build makes root -> intermediate -> leaf for host "shop.example".
func build(t *testing.T, rootKind, interKind, leafKind, leafOrg string, leafFrom, leafTo time.Time) pki {
	t.Helper()
	root := issue(t, nil, "Test Root", "Test CA", rootKind, true, longAgo, farOut)
	inter := issue(t, root, "Test Issuing CA", leafOrg, interKind, true, longAgo, farOut)
	leaf := issue(t, inter, "shop.example", "", leafKind, false, leafFrom, leafTo, "shop.example")
	pool := x509.NewCertPool()
	pool.AddCert(root.cert)
	return pki{root, inter, leaf, pool}
}

func days(n int) time.Duration { return time.Duration(n) * 24 * time.Hour }

func codes(fs []Finding) map[string]Severity {
	m := map[string]Severity{}
	for _, f := range fs {
		m[f.Code] = f.Severity
	}
	return m
}

func analyse(t *testing.T, p pki, at time.Time) Result {
	t.Helper()
	o := Options{Roots: p.roots, Now: func() time.Time { return at }}
	return analyseChain(Result{Target: "shop.example"}, "shop.example",
		[]*x509.Certificate{p.leaf.cert, p.inter.cert}, o)
}

// ---- rule tests ----

func TestP256IntermediateBreaksBeforeExpiry(t *testing.T) {
	// 90-day cert issued 20 Dec 2026 expires 20 Mar 2027: past the distrust date.
	p := build(t, "p384", "p256", "p256", "Google Trust Services", now.Add(-days(1)), now.Add(days(89)))
	r := analyse(t, p, now)
	if !r.Trusted {
		t.Fatalf("expected trusted, got %s", r.TrustError)
	}
	c := codes(r.Findings)
	if c["P256_CA"] != Breaks {
		t.Fatalf("want P256_CA BREAKS, got %v", r.Findings)
	}
	if r.Findings[0].Code != "P256_CA" {
		t.Fatalf("most severe finding should come first: %v", r.Findings)
	}
	if !strings.Contains(r.Findings[0].Message, "before this cert expires") {
		t.Fatalf("message should say it breaks before expiry: %s", r.Findings[0].Message)
	}
	if _, ok := c["LEAF_P256"]; !ok {
		t.Fatalf("want LEAF_P256 info, got %v", r.Findings)
	}
	if _, ok := c["LIFETIME_100"]; ok {
		t.Fatalf("a 90-day cert is not hit by the 100-day cap")
	}
}

func TestP256IntermediateRenewalWarning(t *testing.T) {
	// Expires 1 Feb 2027, before the date: the renewal is what breaks.
	p := build(t, "p384", "p256", "p256", "ZeroSSL", now.Add(-days(47)), time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC))
	r := analyse(t, p, now)
	f := r.Findings[0]
	if f.Code != "P256_CA" || f.Severity != Action || !strings.Contains(f.Message, "renewal from the same CA") {
		t.Fatalf("got %+v", f)
	}
}

func TestP256AfterEnforcement(t *testing.T) {
	at := time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
	p := build(t, "p384", "p256", "rsa2048", "ZeroSSL", at.Add(-days(10)), at.Add(days(80)))
	r := analyse(t, p, at)
	if !strings.Contains(r.Findings[0].Message, "distrusts it since") {
		t.Fatalf("got %v", r.Findings)
	}
}

func TestP256RootOnlyInTrustStore(t *testing.T) {
	// Server sends leaf + P-384 intermediate; the root (not sent) is P-256.
	p := build(t, "p256", "p384", "rsa2048", "Let's Encrypt", now.Add(-days(10)), now.Add(days(95)))
	r := analyse(t, p, now)
	if codes(r.Findings)["P256_CA"] != Breaks {
		t.Fatalf("P-256 root from the trust store must be caught: %v", r.Findings)
	}
	last := r.Chain[len(r.Chain)-1]
	if last.From != "trust store" || last.KeyType != "ECDSA P-256" {
		t.Fatalf("chain should show the store root: %+v", r.Chain)
	}
}

func TestP384ChainIsFine(t *testing.T) {
	// Let's Encrypt style: P-384 root and intermediate, 90-day leaf.
	p := build(t, "p384", "p384", "p256", "Let's Encrypt", now.Add(-days(30)), now.Add(days(60)))
	r := analyse(t, p, now)
	c := codes(r.Findings)
	if _, ok := c["P256_CA"]; ok {
		t.Fatalf("P-384 chain must not be flagged: %v", r.Findings)
	}
	if c["LIFETIME_47"] != Info {
		t.Fatalf("ACME 90-day cert should get only INFO for 2029, got %v", r.Findings)
	}
	if r.Worst() != Info {
		t.Fatalf("worst should be INFO, got %v", r.Worst())
	}
}

func TestHandBoughtYearCert(t *testing.T) {
	// 199-day RSA cert from a CA that is not ACME-first: the renewal load case.
	p := build(t, "rsa2048", "rsa2048", "rsa2048", "Example Commercial CA Ltd", now.Add(-days(9)), now.Add(days(190)))
	r := analyse(t, p, now)
	c := codes(r.Findings)
	if c["LIFETIME_100"] != Action {
		t.Fatalf("want LIFETIME_100 ACTION, got %v", r.Findings)
	}
	if c["LIFETIME_47"] != Action {
		t.Fatalf("want LIFETIME_47 ACTION for a hand-renewed host, got %v", r.Findings)
	}
	for _, f := range r.Findings {
		if f.Code == "LIFETIME_100" && !strings.Contains(f.Message, "from 2 to at least 4") {
			t.Fatalf("renewal count wrong: %s", f.Message)
		}
		if f.Code == "LIFETIME_47" && !strings.Contains(f.Message, "at least 8") {
			t.Fatalf("renewal count wrong: %s", f.Message)
		}
	}
}

func TestShortNonACMECertIsInfo(t *testing.T) {
	// A 91-day cert from a commercial CA is already automated somewhere.
	p := build(t, "rsa2048", "rsa2048", "rsa2048", "Example Commercial CA Ltd", now.Add(-days(30)), now.Add(days(61)))
	r := analyse(t, p, now)
	if codes(r.Findings)["LIFETIME_47"] != Info {
		t.Fatalf("got %v", r.Findings)
	}
}

func TestPrivateCAIsSoftened(t *testing.T) {
	p := build(t, "p384", "p256", "p256", "Internal", now.Add(-days(1)), now.Add(days(300)))
	p.roots = x509.NewCertPool() // root not trusted: looks like a private CA
	r := analyse(t, p, now)
	if r.Trusted {
		t.Fatal("should not be trusted")
	}
	c := codes(r.Findings)
	if c["P256_CA"] != Action {
		t.Fatalf("untrusted chain: P256 should be ACTION, got %v", r.Findings)
	}
	if c["LIFETIME_100"] != Info || c["LIFETIME_47"] != Info {
		t.Fatalf("lifetime caps apply to public certs only: %v", r.Findings)
	}
}

func TestExpiredAndExpiringSoon(t *testing.T) {
	p := build(t, "p384", "p384", "rsa2048", "Let's Encrypt", now.Add(-days(100)), now.Add(-days(10)))
	r := analyse(t, p, now)
	if r.Findings[0].Code != "EXPIRED" || r.Findings[0].Severity != Breaks {
		t.Fatalf("got %v", r.Findings)
	}
	p = build(t, "p384", "p384", "rsa2048", "Let's Encrypt", now.Add(-days(80)), now.Add(days(10)))
	r = analyse(t, p, now)
	if codes(r.Findings)["EXPIRES_SOON"] != Action || *r.DaysLeft != 10 {
		t.Fatalf("got %v days=%d", r.Findings, r.DaysLeft)
	}
}

func TestWeakKey(t *testing.T) {
	p := build(t, "p384", "p384", "rsa1024", "Let's Encrypt", now.Add(-days(10)), now.Add(days(80)))
	r := analyse(t, p, now)
	if codes(r.Findings)["WEAK_KEY"] != Breaks {
		t.Fatalf("got %v", r.Findings)
	}
}

func TestAfter2029NoLifetimeFindings(t *testing.T) {
	at := time.Date(2029, 6, 1, 0, 0, 0, 0, time.UTC)
	p := build(t, "p384", "p384", "rsa2048", "Let's Encrypt", at.Add(-days(10)), at.Add(days(37)))
	r := analyse(t, p, at)
	c := codes(r.Findings)
	if _, ok := c["LIFETIME_100"]; ok {
		t.Fatal("past deadlines should not be reported as upcoming")
	}
	if _, ok := c["LIFETIME_47"]; ok {
		t.Fatal("past deadlines should not be reported as upcoming")
	}
}

// ---- input parsing ----

func TestParseTarget(t *testing.T) {
	cases := map[string][2]string{
		"example.com":                {"example.com", "example.com:443"},
		" example.com:8443 ":         {"example.com", "example.com:8443"},
		"https://example.com/a?b=c":  {"example.com", "example.com:443"},
		"https://example.com:9443/x": {"example.com", "example.com:9443"},
		"10.0.0.5:3391":              {"10.0.0.5", "10.0.0.5:3391"},
		"[2001:db8::1]:443":          {"2001:db8::1", "[2001:db8::1]:443"},
		"rdp://ts.example":           {"ts.example", "ts.example:3389"},
	}
	for in, want := range cases {
		h, a, err := ParseTarget(in)
		if err != nil || h != want[0] || a != want[1] {
			t.Errorf("%q: got %q %q %v, want %v", in, h, a, err, want)
		}
	}
	if _, _, err := ParseTarget("  "); err == nil {
		t.Error("empty target should fail")
	}
}

// ---- live TLS, end to end over a real handshake ----

func serve(t *testing.T, p pki) string {
	t.Helper()
	cert := tls.Certificate{
		Certificate: [][]byte{p.leaf.cert.Raw, p.inter.cert.Raw},
		PrivateKey:  p.leaf.key,
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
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
			go func() { _ = c.(*tls.Conn).Handshake(); _ = c.Close() }()
		}
	}()
	return ln.Addr().String()
}

func TestCheckHostLive(t *testing.T) {
	// Expires after the distrust date, so it breaks whenever the test runs.
	p := build(t, "p384", "p256", "p256", "Google Trust Services", time.Now().Add(-days(1)), time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC))
	addr := serve(t, p)
	// Dial the local listener whatever name we ask for, so SNI and name
	// checks run for "shop.example" like on a real host.
	o := Options{Roots: p.roots, Timeout: 5 * time.Second,
		Dial: func(ctx context.Context, n, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, n, addr)
		}}
	rs := CheckAll(context.Background(), []string{"shop.example", "https://shop.example:8443/x"}, 2, o)
	for _, r := range rs {
		if r.Error != "" {
			t.Fatalf("%s: %s", r.Target, r.Error)
		}
		if !r.Trusted || r.Subject != "shop.example" || len(r.Chain) < 2 {
			t.Fatalf("bad result %+v", r)
		}
		if r.Worst() != Breaks {
			t.Fatalf("live P-256 chain should break (today %s): %v", time.Now().Format("2006-01-02"), r.Findings)
		}
	}
	if rs[1].Address != "shop.example:8443" {
		t.Fatalf("address %q", rs[1].Address)
	}
}

func TestCheckHostWrongName(t *testing.T) {
	p := build(t, "p384", "p384", "rsa2048", "Let's Encrypt", time.Now().Add(-days(1)), time.Now().Add(days(89)))
	addr := serve(t, p)
	o := Options{Roots: p.roots, Timeout: 5 * time.Second,
		Dial: func(ctx context.Context, n, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, n, addr)
		}}
	r := CheckHost(context.Background(), "other.example", o)
	if r.Error != "" || r.Trusted || !strings.Contains(r.TrustError, "other.example") {
		t.Fatalf("want name mismatch reported, got %+v", r)
	}
}

func TestCheckHostUnreachable(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	_ = ln.Close()
	r := CheckHost(context.Background(), addr, Options{Timeout: 2 * time.Second})
	if r.Error == "" {
		t.Fatal("closed port should give an error")
	}
	if ExitCode([]Result{r}) != 1 {
		t.Fatal("an unreachable host should exit 1")
	}
}

// ---- PEM input and output ----

func TestCheckPEMAndReports(t *testing.T) {
	p := build(t, "p384", "p256", "p256", "ZeroSSL", now.Add(-days(1)), now.Add(days(89)))
	var buf bytes.Buffer
	for _, c := range []*x509.Certificate{p.leaf.cert, p.inter.cert} {
		_ = pem.Encode(&buf, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
	}
	path := filepath.Join(t.TempDir(), "chain.pem")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	r := CheckPEM(path, "", Options{Roots: p.roots, Now: func() time.Time { return now }})
	if r.Error != "" || !r.Trusted || r.Worst() != Breaks {
		t.Fatalf("got %+v", r)
	}

	var txt bytes.Buffer
	if err := WriteText(&txt, []Result{r, {Target: "down.example", Error: "dial tcp: refused"}}); err != nil {
		t.Fatal(err)
	}
	out := txt.String()
	for _, want := range []string{"BREAKS", "ECDSA P-256", "ERROR", "2 checked: 1 break, 0 need action, 0 fine, 1 could not be checked"} {
		if !strings.Contains(out, want) {
			t.Fatalf("text report missing %q:\n%s", want, out)
		}
	}
	if strings.ContainsAny(out, "\u2014\u2013") {
		t.Fatal("no em or en dashes in output")
	}

	var js bytes.Buffer
	if err := WriteJSON(&js, []Result{r}); err != nil {
		t.Fatal(err)
	}
	var back struct {
		Results []struct {
			Findings []struct{ Code, Severity string }
		}
	}
	if err := json.Unmarshal(js.Bytes(), &back); err != nil {
		t.Fatal(err)
	}
	if back.Results[0].Findings[0].Severity != "BREAKS" || strings.Contains(js.String(), "0001-01-01") || !strings.Contains(js.String(), `"date": "2027-03-15"`) {
		t.Fatalf("json severity should be text: %s", js.String())
	}
	if ExitCode([]Result{r}) != 2 {
		t.Fatal("breaks should exit 2")
	}
}

func TestCheckPEMBadInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.pem")
	_ = os.WriteFile(path, []byte("not a cert"), 0o600)
	if r := CheckPEM(path, "", Options{}); r.Error == "" {
		t.Fatal("garbage should give an error")
	}
}

// ---- review fixes ----

func TestCrossSignedP256PathIsNotBreaks(t *testing.T) {
	// Intermediate key K is P-384 and signed both by a P-384 root and by a
	// P-256 root (cross-sign). The server sends the P-256 cross-cert too.
	rootA := issue(t, nil, "Root P384", "Test CA", "p384", true, longAgo, farOut)
	rootB := issue(t, nil, "Root P256", "Test CA", "p256", true, longAgo, farOut)
	inter := issue(t, rootA, "Issuing CA", "Let's Encrypt", "p384", true, longAgo, farOut)
	tpl := *inter.cert
	der, err := x509.CreateCertificate(rand.Reader, &tpl, rootB.cert, inter.cert.PublicKey, rootB.key)
	if err != nil {
		t.Fatal(err)
	}
	crossFromB, _ := x509.ParseCertificate(der)
	// A P-256 "bridge" so the P-256 path has a P-256 CA in it: use rootB itself.
	leaf := issue(t, inter, "shop.example", "", "rsa2048", false, now.Add(-days(1)), now.Add(days(89)), "shop.example")
	pool := x509.NewCertPool()
	pool.AddCert(rootA.cert)
	pool.AddCert(rootB.cert)
	o := Options{Roots: pool, Now: func() time.Time { return now }}
	r := analyseChain(Result{}, "shop.example", []*x509.Certificate{leaf.cert, inter.cert, crossFromB}, o)
	c := codes(r.Findings)
	if c["P256_CA"] != Action {
		t.Fatalf("mixed clean and P-256 paths should be ACTION, got %v", r.Findings)
	}

	// Only rootA trusted: the P-256 cross-cert is sent but unused.
	pool2 := x509.NewCertPool()
	pool2.AddCert(rootA.cert)
	r = analyseChain(Result{}, "shop.example", []*x509.Certificate{leaf.cert, inter.cert, issue(t, rootA, "Spare CA", "x", "p256", true, longAgo, farOut).cert}, Options{Roots: pool2, Now: func() time.Time { return now }})
	if codes(r.Findings)["P256_CA"] != Info {
		t.Fatalf("unused P-256 cert should be INFO, got %v", r.Findings)
	}
}

func TestBrokenCertStillShowsP256Root(t *testing.T) {
	// Expired leaf with a P-256 root that is not served.
	p := build(t, "p256", "p384", "rsa2048", "Let's Encrypt", now.Add(-days(100)), now.Add(-days(10)))
	r := analyse(t, p, now)
	if r.Trusted || codes(r.Findings)["P256_CA"] != Action || codes(r.Findings)["EXPIRED"] != Breaks {
		t.Fatalf("expired cert should still show its P-256 root: %v", r.Findings)
	}
	// Wrong name, same idea.
	p = build(t, "p256", "p384", "rsa2048", "Let's Encrypt", now.Add(-days(1)), now.Add(days(99)))
	o := Options{Roots: p.roots, Now: func() time.Time { return now }}
	r = analyseChain(Result{}, "other.example", []*x509.Certificate{p.leaf.cert, p.inter.cert}, o)
	if r.Trusted || codes(r.Findings)["P256_CA"] != Breaks {
		t.Fatalf("wrong-name cert should still show its P-256 root: %v", r.Findings)
	}
}

func TestIPTargetNameCheck(t *testing.T) {
	p := build(t, "p384", "p384", "rsa2048", "Let's Encrypt", now.Add(-days(1)), now.Add(days(89)))
	o := Options{Roots: p.roots, Now: func() time.Time { return now }}
	ok := analyseChain(Result{}, "127.0.0.1", []*x509.Certificate{p.leaf.cert, p.inter.cert}, o)
	bad := analyseChain(Result{}, "10.9.9.9", []*x509.Certificate{p.leaf.cert, p.inter.cert}, o)
	if !ok.Trusted || bad.Trusted {
		t.Fatalf("IP SAN check: 127.0.0.1 trusted=%v, 10.9.9.9 trusted=%v", ok.Trusted, bad.Trusted)
	}
}

func TestLifetimeJustOver100(t *testing.T) {
	from := now.Add(-days(1))
	p := build(t, "p384", "p384", "rsa2048", "Example Commercial CA Ltd", from, from.Add(days(100)+10*time.Hour))
	r := analyse(t, p, now)
	if codes(r.Findings)["LIFETIME_100"] != Action {
		t.Fatalf("100 days and 10 hours is over the cap: %v", r.Findings)
	}
}

func TestErrorJSONHasNoZeroFields(t *testing.T) {
	var js bytes.Buffer
	_ = WriteJSON(&js, []Result{{Target: "down.example", Error: "refused", Findings: []Finding{}}})
	for _, bad := range []string{"0001-01-01", "days_left", "lifetime_days"} {
		if strings.Contains(js.String(), bad) {
			t.Fatalf("error result should not carry %s: %s", bad, js.String())
		}
	}
}

type failWriter struct{ after int }

func (w *failWriter) Write(p []byte) (int, error) {
	if w.after <= 0 {
		return 0, errors.New("disk full")
	}
	w.after--
	return len(p), nil
}

func TestWriteTextReturnsWriteError(t *testing.T) {
	rs := []Result{{Target: "a.example", Error: "refused"}, {Target: "b.example", Error: "refused"}}
	for _, after := range []int{0, 1, 3} {
		if err := WriteText(&failWriter{after: after}, rs); err == nil || !strings.Contains(err.Error(), "disk full") {
			t.Errorf("after %d writes: got %v", after, err)
		}
	}
	if err := WriteText(&failWriter{after: 1000}, rs); err != nil {
		t.Fatal(err)
	}
}
