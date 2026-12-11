package pinned

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func serve(t *testing.T, notBefore, notAfter time.Time) (addr string, c *x509.Certificate) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "dev.test"},
		DNSNames: []string{"dev.test"}, NotBefore: notBefore, NotAfter: notAfter}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	c, _ = x509.ParseCertificate(der)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "hi") }))
	srv.Listener = tls.NewListener(srv.Listener, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
	srv.Start()
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://"), c
}

func get(t *testing.T, addr string, allowed func(string) bool) error {
	t.Helper()
	cl, err := Client(context.Background(), addr, allowed)
	if err != nil {
		return err
	}
	resp, err := cl.Get("https://" + addr + "/")
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func TestPinnedMatchMismatchAndExpired(t *testing.T) {
	now := time.Now()
	addr, c := serve(t, now.Add(-time.Hour), now.Add(time.Hour))
	if err := get(t, addr, func(fp string) bool { return fp == Fingerprint(c) }); err != nil {
		t.Fatalf("pinned cert refused: %v", err)
	}
	if err := get(t, addr, func(string) bool { return false }); err == nil || !strings.Contains(err.Error(), "not the pinned") {
		t.Fatalf("unpinned cert accepted: %v", err)
	}
	// An expired certificate is the case the tool exists for.
	addr2, c2 := serve(t, now.Add(-48*time.Hour), now.Add(-24*time.Hour))
	if err := get(t, addr2, func(fp string) bool { return fp == Fingerprint(c2) }); err != nil {
		t.Fatalf("expired but pinned cert refused: %v", err)
	}
	if got := Norm("AA:bb cc"); got != "aabbcc" {
		t.Fatalf("Norm = %q", got)
	}
}
