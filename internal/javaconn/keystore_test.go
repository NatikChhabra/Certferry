package javaconn

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/natikchhabra/boottop/internal/deploy"
	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

const pass = "s3cret-pass"

var serial int64 = 1000

func mat(t *testing.T, cn string) *deploy.Material {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	serial++
	caT := &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: "Test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), IsCA: true,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, _ := x509.CreateCertificate(rand.Reader, caT, caT, caKey.Public(), caKey)
	ca, _ := x509.ParseCertificate(caDER)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	serial++
	tpl := &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: cn}, DNSNames: []string{cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, ca, key.Public(), caKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	return &deploy.Material{Chain: []*x509.Certificate{leaf, ca}, Key: key}
}

func writeStore(t *testing.T, path string, m *deploy.Material) {
	t.Helper()
	b, err := pkcs12.Modern.Encode(m.Key, m.Leaf(), m.Chain[1:], pass)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o640); err != nil {
		t.Fatal(err)
	}
}

type recExec struct {
	mu    sync.Mutex
	calls [][]string
	envs  [][]string
	fn    func(name string, args []string) error
}

func (r *recExec) Run(_ context.Context, env []string, name string, args ...string) ([]byte, error) {
	r.mu.Lock()
	r.calls = append(r.calls, append([]string{name}, args...))
	r.envs = append(r.envs, env)
	r.mu.Unlock()
	if r.fn != nil {
		return nil, r.fn(name, args)
	}
	return nil, nil
}

func ls(t *testing.T, dir string) string {
	t.Helper()
	es, _ := os.ReadDir(dir)
	var n []string
	for _, e := range es {
		n = append(n, e.Name())
	}
	return strings.Join(n, " ")
}

func TestInstallBindRollbackFiles(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "keystore.p12")
	old, nw := mat(t, "old.test"), mat(t, "new.test")
	writeStore(t, p, old)
	rx := &recExec{}
	k := &Keystore{Path: p, Pass: pass, Restart: []string{"systemctl", "restart", "tomcat"}, Run: rx}
	ctx := context.Background()

	cur, err := k.Current(ctx)
	if err != nil || cur != old.Thumbprint() {
		t.Fatalf("current = %q, %v", cur, err)
	}
	if err := k.Install(ctx, nw); err != nil {
		t.Fatal(err)
	}
	// Install changes nothing live: same bytes, same thumbprint, no restart.
	if cur, _ := k.Current(ctx); cur != old.Thumbprint() || len(rx.calls) != 0 {
		t.Fatalf("install touched the live keystore: %s calls=%v", cur, rx.calls)
	}
	if err := k.Bind(ctx, nw.Thumbprint()); err != nil {
		t.Fatal(err)
	}
	if cur, _ := k.Current(ctx); cur != nw.Thumbprint() {
		t.Fatalf("after bind = %s", cur)
	}
	if len(rx.calls) != 1 || strings.Join(rx.calls[0], " ") != "systemctl restart tomcat" {
		t.Fatalf("restart calls = %v", rx.calls)
	}
	// The replaced keystore is kept under its thumbprint, readable, mode kept.
	st, err := os.Stat(p + ".boottop-" + old.Thumbprint())
	if err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o640) {
		t.Fatalf("old keystore not kept with its mode: %v %v", st, err)
	}
	if err := k.Bind(ctx, old.Thumbprint()); err != nil { // rollback
		t.Fatal(err)
	}
	if cur, _ := k.Current(ctx); cur != old.Thumbprint() {
		t.Fatalf("after rollback = %s", cur)
	}
	if err := k.Bind(ctx, nw.Thumbprint()); err != nil { // and forward again
		t.Fatal(err)
	}
	if strings.Contains(ls(t, dir), ".tmp") || strings.Contains(ls(t, dir), "swap") {
		t.Fatalf("stray files: %s", ls(t, dir))
	}
}

func TestPasswordNeverInArgsAndAliasThroughEnv(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "ks.p12")
	rx := &recExec{fn: func(name string, args []string) error { return errors.New("stop here") }}
	k := &Keystore{Path: p, Pass: pass, Alias: "tomcat", Keytool: "keytool", Run: rx}
	_ = k.Install(context.Background(), mat(t, "new.test"))
	if len(rx.calls) != 1 {
		t.Fatalf("calls = %v", rx.calls)
	}
	for _, a := range rx.calls[0] {
		if strings.Contains(a, pass) {
			t.Fatalf("password on the command line: %v", rx.calls[0])
		}
	}
	if len(rx.envs[0]) != 1 || !strings.HasSuffix(rx.envs[0][0], pass) {
		t.Fatalf("password not passed by environment: %v", rx.envs[0])
	}
	// A failed install leaves the directory as it was: no candidate, no temp.
	if got := ls(t, dir); got != "" {
		t.Fatalf("files after failed install: %s", got)
	}
}

func TestRestartArgvIsNotAShell(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "ks.p12")
	old, nw := mat(t, "a.test"), mat(t, "b.test")
	writeStore(t, p, old)
	rx := &recExec{}
	evil := "svc; rm -rf /"
	k := &Keystore{Path: p, Pass: pass, Restart: []string{"systemctl", "restart", evil}, Run: rx}
	if err := k.Install(context.Background(), nw); err != nil {
		t.Fatal(err)
	}
	if err := k.Bind(context.Background(), nw.Thumbprint()); err != nil {
		t.Fatal(err)
	}
	if rx.calls[0][2] != evil || len(rx.calls[0]) != 3 {
		t.Fatalf("argument was altered: %v", rx.calls[0])
	}
}

func TestRefusals(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "ks.p12")
	old := mat(t, "a.test")
	writeStore(t, p, old)
	ctx := context.Background()
	k := &Keystore{Path: p, Pass: "wrong", Run: &recExec{}}
	if _, err := k.Current(ctx); err == nil {
		t.Fatal("wrong password accepted")
	}
	k = &Keystore{Path: p, Pass: pass, Alias: "other", Run: &recExec{}}
	if _, err := k.Current(ctx); err == nil || !strings.Contains(err.Error(), "no key entry") {
		t.Fatalf("alias error = %v", err)
	}
	k = &Keystore{Path: p, Pass: "", Run: &recExec{}}
	if err := k.Install(ctx, mat(t, "b.test")); err == nil {
		t.Fatal("empty password accepted")
	}
	// Bind to a certificate that was never installed.
	k = &Keystore{Path: p, Pass: pass, Restart: []string{"x"}, Run: &recExec{}}
	if err := k.Bind(ctx, strings.Repeat("AB", 20)); err == nil {
		t.Fatal("bind of an uninstalled certificate succeeded")
	}
	// Missing restart command must not swap silently and report success.
	nw := mat(t, "c.test")
	k = &Keystore{Path: p, Pass: pass, Run: &recExec{}}
	_ = k.Install(ctx, nw)
	if err := k.Bind(ctx, nw.Thumbprint()); err == nil {
		t.Fatal("no restart command, yet Bind succeeded")
	}
}

func TestMissingKeystoreIsFirstDeploy(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "new.p12")
	k := &Keystore{Path: p, Pass: pass, Restart: []string{"x"}, Run: &recExec{}}
	if cur, err := k.Current(context.Background()); err != nil || cur != "" {
		t.Fatalf("current = %q, %v", cur, err)
	}
	nw := mat(t, "a.test")
	if err := k.Install(context.Background(), nw); err != nil {
		t.Fatal(err)
	}
	if err := k.Bind(context.Background(), nw.Thumbprint()); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(p); st == nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o600) {
		t.Fatalf("new keystore mode: %v", st)
	}
}

// ---- real keytool + a live TLS server that "restarts" by reloading the file ----

type liveServer struct {
	mu   sync.Mutex
	cert tls.Certificate
	ln   net.Listener
	addr string
}

func startServer(t *testing.T, path string) *liveServer {
	t.Helper()
	s := &liveServer{}
	s.reload(t, path)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return &s.cert, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	s.ln, s.addr = ln, ln.Addr().String()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _ = c.(*tls.Conn).Handshake(); _ = c.Close() }()
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return s
}

func (s *liveServer) reload(t *testing.T, path string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	key, leaf, cas, err := pkcs12.DecodeChain(b, pass)
	if err != nil {
		t.Fatalf("server cannot read keystore: %v", err)
	}
	raw := [][]byte{leaf.Raw}
	for _, c := range cas {
		raw = append(raw, c.Raw)
	}
	s.mu.Lock()
	s.cert = tls.Certificate{Certificate: raw, PrivateKey: key.(crypto.Signer)}
	s.mu.Unlock()
}

func needKeytool(t *testing.T) string {
	t.Helper()
	kt, err := exec.LookPath("keytool")
	if err != nil {
		t.Skip("keytool not installed")
	}
	return kt
}

func TestRealKeytoolEndToEnd(t *testing.T) {
	kt := needKeytool(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "keystore.p12")
	env := append(os.Environ(), "KS="+pass)
	gen := exec.Command(kt, "-genkeypair", "-alias", "tomcat", "-keyalg", "EC", "-groupname", "secp256r1",
		"-dname", "CN=127.0.0.1", "-validity", "30", "-storetype", "PKCS12", "-keystore", p, "-storepass:env", "KS")
	gen.Env = env
	out, err := gen.CombinedOutput()
	if err != nil {
		t.Fatalf("keytool genkeypair: %v\n%s", err, out)
	}
	srv := startServer(t, p)
	restarts := 0
	failNext := false
	rx := &recExec{fn: func(name string, args []string) error {
		restarts++
		if failNext { // a server that comes back up serving the old keystore
			return nil
		}
		srv.reload(t, p)
		return nil
	}}
	k := &Keystore{Path: p, Pass: pass, Alias: "tomcat", Keytool: kt, Restart: []string{"restart-tomcat"}, ProbeTo: srv.addr, Run: &realThenFake{fake: rx}}
	opt := deploy.Options{Attempts: 2, Wait: time.Millisecond}

	nw := mat(t, "new.test")
	r := deploy.Deploy(context.Background(), k, nw, opt)
	if !r.Deployed || r.Error != "" {
		t.Fatalf("deploy: %+v", r)
	}
	// Java itself must read what we wrote, under the alias the server config names.
	lc := exec.Command(kt, "-list", "-keystore", p, "-storetype", "PKCS12", "-storepass:env", "KS")
	lc.Env = env
	listing, err := lc.CombinedOutput()
	if err != nil || !strings.Contains(string(listing), "tomcat") || !strings.Contains(strings.ToLower(string(listing)), "privatekeyentry") {
		t.Fatalf("keytool -list: %v\n%s", err, listing)
	}

	// Forced rollback: the server restarts but keeps serving the old keystore.
	nw2 := mat(t, "newer.test")
	failNext = false
	rx.fn = func(name string, args []string) error {
		restarts++
		if restarts%2 == 1 { // the bind restart does not take; the rollback restart does
			return nil
		}
		srv.reload(t, p)
		return nil
	}
	restarts = 0
	r = deploy.Deploy(context.Background(), k, nw2, opt)
	if r.Deployed || !r.RolledBack {
		t.Fatalf("expected a rollback: %+v", r)
	}
	if cur, _ := k.Current(context.Background()); cur != nw.Thumbprint() {
		t.Fatalf("after rollback the keystore holds %s, want %s", cur, nw.Thumbprint())
	}
}

// realThenFake runs keytool for real and anything else through the fake, so
// the restart is the test server and the alias rename is the real Java tool.
type realThenFake struct{ fake *recExec }

func (r *realThenFake) Run(ctx context.Context, env []string, name string, args ...string) ([]byte, error) {
	if strings.HasSuffix(strings.TrimSuffix(strings.ToLower(name), ".exe"), "keytool") {
		return OSExec{}.Run(ctx, env, name, args...)
	}
	return r.fake.Run(ctx, env, name, args...)
}
