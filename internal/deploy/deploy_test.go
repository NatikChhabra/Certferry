package deploy

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

var serial int64 = 100

func mkMaterial(t *testing.T, cn string, rsaKey bool) *Material {
	t.Helper()
	var key crypto.Signer
	var err error
	if rsaKey {
		key, err = rsa.GenerateKey(rand.Reader, 2048)
	} else {
		key, err = ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	}
	if err != nil {
		t.Fatal(err)
	}
	caKey, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	serial++
	caTpl := &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: "Test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour * 24 * 365), IsCA: true,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, _ := x509.CreateCertificate(rand.Reader, caTpl, caTpl, caKey.Public(), caKey)
	ca, _ := x509.ParseCertificate(caDER)
	serial++
	tpl := &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: cn}, DNSNames: []string{cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(90 * 24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, ca, key.Public(), caKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	return &Material{Chain: []*x509.Certificate{leaf, ca}, Key: key}
}

func (m *Material) tlsCert() tls.Certificate {
	var raw [][]byte
	for _, c := range m.Chain {
		raw = append(raw, c.Raw)
	}
	return tls.Certificate{Certificate: raw, PrivateKey: m.Key}
}

// ---- material ----

func TestParsePEMAndPFX(t *testing.T) {
	for _, useRSA := range []bool{true, false} {
		m := mkMaterial(t, "shop.example", useRSA)
		var certPEM []byte
		for _, c := range m.Chain {
			certPEM = append(certPEM, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})...)
		}
		kd, _ := x509.MarshalPKCS8PrivateKey(m.Key)
		keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd})
		dir := t.TempDir()
		cp, kp := filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem")
		_ = os.WriteFile(cp, certPEM, 0o600)
		_ = os.WriteFile(kp, keyPEM, 0o600)
		got, err := LoadPEM(cp, kp)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Chain) != 2 || got.Thumbprint() != m.Thumbprint() || len(got.Thumbprint()) != 40 {
			t.Fatalf("bad material: %d certs, %s", len(got.Chain), got.Thumbprint())
		}
		pfx, pw, err := got.PFX()
		if err != nil {
			t.Fatal(err)
		}
		k, leaf, cas, err := pkcs12.DecodeChain(pfx, pw)
		if err != nil || leaf.Equal(m.Leaf()) == false || len(cas) != 1 || k == nil {
			t.Fatalf("PFX roundtrip: %v", err)
		}
		if _, _, err := pkcs12.Decode(pfx, "wrong"); err == nil {
			t.Fatal("PFX must need its password")
		}
	}
	// Mismatched key.
	a, b := mkMaterial(t, "a.example", true), mkMaterial(t, "b.example", true)
	kd, _ := x509.MarshalPKCS8PrivateKey(b.Key)
	_, err := ParsePEM(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: a.Leaf().Raw}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd}))
	if err == nil || !strings.Contains(err.Error(), "does not belong") {
		t.Fatalf("want key mismatch, got %v", err)
	}
	// PKCS1 and SEC1 keys.
	r := a.Key.(*rsa.PrivateKey)
	if _, err := ParsePEM(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: a.Leaf().Raw}),
		pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(r)})); err != nil {
		t.Fatal(err)
	}
	e := mkMaterial(t, "e.example", false)
	ed, _ := x509.MarshalECPrivateKey(e.Key.(*ecdsa.PrivateKey))
	if _, err := ParsePEM(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: e.Leaf().Raw}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: ed})); err != nil {
		t.Fatal(err)
	}
}

// ---- a fake service whose certificate changes on Bind ----

type fakeTarget struct {
	mu        sync.Mutex
	store     map[string]tls.Certificate
	bound     string
	addr      string
	rdp       bool
	failBind  string // thumbprint whose bind errors
	ignore    string // thumbprint the "service" accepts but never serves (stale listener)
	installed int
	binds     []string
}

func newFake(t *testing.T, initial *Material, rdp bool) *fakeTarget {
	f := &fakeTarget{store: map[string]tls.Certificate{}, rdp: rdp}
	if initial != nil {
		f.store[initial.Thumbprint()] = initial.tlsCert()
		f.bound = initial.Thumbprint()
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	f.addr = ln.Addr().String()
	cfg := &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		c, ok := f.store[f.bound]
		if !ok || f.bound == f.ignore {
			for k, v := range f.store {
				if k != f.ignore {
					c = v
					break
				}
			}
		}
		return &c, nil
	}}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				if f.rdp {
					buf := make([]byte, 19)
					if _, err := io.ReadFull(c, buf); err != nil {
						return
					}
					_, _ = c.Write([]byte{0x03, 0, 0, 0x13, 0x0e, 0xd0, 0, 0, 0x12, 0x34, 0, 0x02, 0x1f, 0x08, 0, 0x01, 0, 0, 0})
				}
				_ = tls.Server(c, cfg).Handshake()
			}(c)
		}
	}()
	return f
}

func (f *fakeTarget) Describe() string { return "fake" }
func (f *fakeTarget) Current(context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bound, nil
}
func (f *fakeTarget) Install(_ context.Context, m *Material) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.store[m.Thumbprint()] = m.tlsCert()
	f.installed++
	return nil
}
func (f *fakeTarget) Bind(_ context.Context, th string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.binds = append(f.binds, th)
	if th == f.failBind {
		return errors.New("access denied")
	}
	if _, ok := f.store[th]; !ok {
		return errors.New("not in store")
	}
	f.bound = th
	return nil
}
func (f *fakeTarget) Probe() Probe {
	p := Probe{Addr: f.addr, SNI: "shop.example"}
	if f.rdp {
		p.Protocol = "rdp"
	}
	return p
}

var fast = Options{Attempts: 3, Wait: 20 * time.Millisecond}

func TestDeploySuccessTLSAndRDP(t *testing.T) {
	for _, rdp := range []bool{false, true} {
		old, nw := mkMaterial(t, "shop.example", true), mkMaterial(t, "shop.example", true)
		f := newFake(t, old, rdp)
		r := Deploy(context.Background(), f, nw, fast)
		if !r.Deployed || r.RolledBack || r.Error != "" || r.Previous != old.Thumbprint() {
			t.Fatalf("rdp=%v: %+v", rdp, r)
		}
		c, err := Served(context.Background(), f.Probe(), nil)
		if err != nil || Thumbprint(c) != nw.Thumbprint() {
			t.Fatalf("service should serve the new cert: %v", err)
		}
	}
}

func TestDeployRollsBackWhenNotServed(t *testing.T) {
	old, nw := mkMaterial(t, "shop.example", true), mkMaterial(t, "shop.example", true)
	f := newFake(t, old, false)
	f.ignore = nw.Thumbprint() // binding "works" but the service keeps the old cert
	r := Deploy(context.Background(), f, nw, fast)
	if r.Deployed || !r.RolledBack || r.Error == "" {
		t.Fatalf("want rollback: %+v", r)
	}
	if f.bound != old.Thumbprint() || f.binds[len(f.binds)-1] != old.Thumbprint() {
		t.Fatalf("old binding not restored: %v", f.binds)
	}
	if f.store[old.Thumbprint()].Certificate == nil {
		t.Fatal("old cert must stay in the store")
	}
}

func TestDeployRollsBackWhenBindFails(t *testing.T) {
	old, nw := mkMaterial(t, "shop.example", true), mkMaterial(t, "shop.example", true)
	f := newFake(t, old, false)
	f.failBind = nw.Thumbprint()
	r := Deploy(context.Background(), f, nw, fast)
	if !r.RolledBack || !strings.Contains(r.Error, "access denied") {
		t.Fatalf("got %+v", r)
	}
}

func TestDeployRollbackFailsLoudly(t *testing.T) {
	old, nw := mkMaterial(t, "shop.example", true), mkMaterial(t, "shop.example", true)
	f := newFake(t, old, false)
	f.ignore = nw.Thumbprint()
	f.failBind = old.Thumbprint()
	r := Deploy(context.Background(), f, nw, fast)
	if r.Deployed || r.RolledBack || !strings.Contains(r.Error, "ROLLBACK FAILED") {
		t.Fatalf("got %+v", r)
	}
}

func TestDeployAlreadyBound(t *testing.T) {
	m := mkMaterial(t, "shop.example", true)
	f := newFake(t, m, false)
	r := Deploy(context.Background(), f, m, fast)
	if !r.Deployed || r.Changed || f.installed != 0 || len(f.binds) != 0 {
		t.Fatalf("should only verify: %+v installs=%d binds=%v", r, f.installed, f.binds)
	}
}

func TestDeployNoPreviousCert(t *testing.T) {
	nw := mkMaterial(t, "shop.example", true)
	f := newFake(t, nil, false)
	f.failBind = nw.Thumbprint()
	r := Deploy(context.Background(), f, nw, fast)
	if r.Deployed || r.RolledBack || !strings.Contains(r.Steps[len(r.Steps)-1].Note, "no previous") {
		t.Fatalf("got %+v", r)
	}
}

func TestRDPRefusesTLS(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	defer func() { _ = ln.Close() }()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		buf := make([]byte, 19)
		_, _ = io.ReadFull(c, buf)
		// RDP_NEG_FAILURE, code 2 (SSL_NOT_ALLOWED_BY_SERVER)
		_, _ = c.Write([]byte{0x03, 0, 0, 0x13, 0x0e, 0xd0, 0, 0, 0x12, 0x34, 0, 0x03, 0, 0x08, 0, 0x02, 0, 0, 0})
	}()
	_, err := Served(context.Background(), Probe{Addr: ln.Addr().String(), Protocol: "rdp"}, nil)
	if err == nil || !strings.Contains(err.Error(), "refused TLS") {
		t.Fatalf("got %v", err)
	}
}

func TestRollbackSurvivesCancel(t *testing.T) {
	old, nw := mkMaterial(t, "shop.example", true), mkMaterial(t, "shop.example", true)
	f := newFake(t, old, false)
	f.ignore = nw.Thumbprint()
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	r := Deploy(ctx, f, nw, Options{Attempts: 50, Wait: 50 * time.Millisecond})
	if !r.RolledBack || f.bound != old.Thumbprint() {
		t.Fatalf("rollback must run after the caller's context ends: %+v", r)
	}
}
