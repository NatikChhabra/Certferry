package check

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

// FuzzParseTarget feeds ParseTarget the strings users put in hosts files. It
// must never panic, and a success must name a host that the dial address holds.
func FuzzParseTarget(f *testing.F) {
	for _, s := range []string{
		"example.com", "example.com:8443", "https://example.com/x", "rdp://10.0.0.5",
		"[::1]:443", "::1", "", " ", "://", "a:b:c", "https://", "rdp://[fe80::1%25eth0]:3389", "host:99999",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		host, addr, err := ParseTarget(in)
		if err != nil {
			return
		}
		if host == "" {
			t.Fatalf("%q: success with an empty host", in)
		}
		h, _, serr := net.SplitHostPort(addr)
		if serr != nil || h != host {
			t.Fatalf("%q: addr %q does not hold host %q (%v)", in, addr, host, serr)
		}
	})
}

func fuzzSeedCert(t testing.TB) []byte {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fuzz.example"}, DNSNames: []string{"fuzz.example"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(90 * 24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, k.Public(), k)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// FuzzCheckPEMData feeds the PEM parser and the chain analysis whatever bytes
// a file might hold (an exported cert is untrusted input). It must never
// panic, and every result must be printable as text and JSON.
func FuzzCheckPEMData(f *testing.F) {
	seed := fuzzSeedCert(f)
	f.Add(seed, "fuzz.example")
	f.Add(append(append([]byte{}, seed...), seed...), "")
	f.Add([]byte("-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"), "x")
	f.Add([]byte("-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"), "")
	f.Add([]byte{}, "")
	f.Add(seed[:len(seed)/2], "fuzz.example")
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, data []byte, name string) {
		r := CheckPEMData("fuzz.pem", data, name, Options{Now: func() time.Time { return now }, Roots: x509.NewCertPool()})
		if r.Error == "" && (r.NotAfter == nil || r.DaysLeft == nil || r.Lifetime == nil) {
			t.Fatalf("no error but missing dates: %+v", r)
		}
		var out bytes.Buffer
		if err := WriteText(&out, []Result{r}); err != nil {
			t.Fatal(err)
		}
		if err := WriteJSON(&out, []Result{r}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "fuzz.pem") {
			t.Fatal("report lost the target")
		}
	})
}
