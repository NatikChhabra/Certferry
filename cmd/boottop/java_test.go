//go:build unix

package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

func javaMat(t *testing.T, cn string) (certPEM, keyPEM []byte, key *ecdsa.PrivateKey, leaf *x509.Certificate) {
	t.Helper()
	key, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn}, DNSNames: []string{cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ = x509.ParseCertificate(der)
	kd, _ := x509.MarshalPKCS8PrivateKey(key)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd}), key, leaf
}

// A server that reads its keystore on every handshake stands in for a
// restarted Tomcat; the restart command is "true".
func TestDeployJavaEndToEnd(t *testing.T) {
	dir := t.TempDir()
	ks := filepath.Join(dir, "keystore.p12")
	const pw = "t3st-pass"
	_, _, oldKey, oldLeaf := javaMat(t, "old.test")
	b, err := pkcs12.Modern.Encode(oldKey, oldLeaf, nil, pw)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ks, b, 0o600); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		mu.Lock()
		defer mu.Unlock()
		data, err := os.ReadFile(ks)
		if err != nil {
			return nil, err
		}
		k, c, _, err := pkcs12.DecodeChain(data, pw)
		if err != nil {
			return nil, err
		}
		return &tls.Certificate{Certificate: [][]byte{c.Raw}, PrivateKey: k}, nil
	}})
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
	certPEM, keyPEM, _, newLeaf := javaMat(t, "new.test")
	cp, kp := filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem")
	_ = os.WriteFile(cp, certPEM, 0o600)
	_ = os.WriteFile(kp, keyPEM, 0o600)
	args := []string{"deploy", "java", "-cert", cp, "-key", kp, "-keystore", ks, "-restart", "true", "-probe", ln.Addr().String(), "-attempts", "2", "-wait", "10ms"}

	// No password in the environment: refused, nothing changed.
	t.Setenv("BOOTTOP_STORE_PASS", "")
	if code, _, errs := exec(args...); code != 1 || !strings.Contains(errs, "BOOTTOP_STORE_PASS") {
		t.Fatalf("no password: code %d err %q", code, errs)
	}
	t.Setenv("BOOTTOP_STORE_PASS", pw)
	code, out, errs := exec(args...)
	if code != 0 || !strings.Contains(out, "DEPLOYED") {
		t.Fatalf("deploy: code %d\n%s\n%s", code, out, errs)
	}
	if strings.Contains(out+errs, pw) {
		t.Fatal("password printed")
	}
	// The same call again is a no-op that still verifies the live service.
	if code, out, _ := exec(args...); code != 0 || !strings.Contains(out, "already bound") {
		t.Fatalf("second run: code %d\n%s", code, out)
	}
	_ = newLeaf
	// A restart that fails after the swap puts the old keystore back and restarts again: exit 1.
	certPEM2, keyPEM2, _, _ := javaMat(t, "newer.test")
	_ = os.WriteFile(cp, certPEM2, 0o600)
	_ = os.WriteFile(kp, keyPEM2, 0o600)
	// First restart fails (script makes a marker, exits 1), the second one works.
	script := filepath.Join(dir, "restart.sh")
	marker := filepath.Join(dir, "marker")
	_ = os.WriteFile(script, []byte("#!/bin/sh\nif [ -e "+marker+" ]; then exit 0; fi\n: > "+marker+"\nexit 1\n"), 0o700)
	bad := append([]string{}, args...)
	for i, a := range bad {
		if a == "true" {
			bad[i] = script
		}
	}
	code, out, _ = exec(bad...)
	if code != 1 || !strings.Contains(out, "rolled back") {
		t.Fatalf("failing restart: code %d\n%s", code, out)
	}
}
