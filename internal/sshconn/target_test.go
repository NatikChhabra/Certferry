//go:build unix

package sshconn

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/natikchhabra/boottop/internal/deploy"
	"golang.org/x/crypto/ssh"
)

func mat(t *testing.T, cn string) *deploy.Material {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(der)
	return &deploy.Material{Chain: []*x509.Certificate{c}, Key: key}
}

// local runs the command text through a real sh, like sshd would.
type local struct{ cmds []string }

func (l *local) Run(ctx context.Context, cmd string, stdin []byte) ([]byte, error) {
	l.cmds = append(l.cmds, cmd)
	c := exec.CommandContext(ctx, "sh", "-c", cmd)
	if stdin != nil {
		c.Stdin = bytes.NewReader(stdin)
	}
	out, err := c.CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("%w: %s", err, tail(out))
	}
	return out, nil
}

func readLink(t *testing.T, p string) string {
	t.Helper()
	s, err := os.Readlink(p)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNginxInstallBindRollback(t *testing.T) {
	dir := t.TempDir()
	l := &local{}
	tg := &Target{Kind: Nginx, R: l, Dir: dir, TestCmd: "true", Reload: "touch " + filepath.Join(dir, "reloaded"), Host: "h"}
	ctx := context.Background()
	a, b := mat(t, "a.test"), mat(t, "b.test")
	if cur, err := tg.Current(ctx); err != nil || cur != "" {
		t.Fatalf("empty dir: %q %v", cur, err)
	}
	for _, m := range []*deploy.Material{a, b} {
		if err := tg.Install(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "boottop-live.crt")); err == nil {
		t.Fatal("install changed the live path")
	}
	if err := tg.Bind(ctx, a.Thumbprint()); err != nil {
		t.Fatal(err)
	}
	if err := tg.Bind(ctx, b.Thumbprint()); err != nil {
		t.Fatal(err)
	}
	if cur, _ := tg.Current(ctx); cur != b.Thumbprint() {
		t.Fatalf("current %s", cur)
	}
	if got := readLink(t, filepath.Join(dir, "boottop-live.key")); got != "boottop-"+b.Thumbprint()+".key" {
		t.Fatalf("key link -> %s", got)
	}
	st, _ := os.Stat(filepath.Join(dir, "boottop-"+b.Thumbprint()+".key"))
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("key mode %v", st.Mode())
	}
	if err := tg.Bind(ctx, a.Thumbprint()); err != nil { // rollback
		t.Fatal(err)
	}
	if cur, _ := tg.Current(ctx); cur != a.Thumbprint() {
		t.Fatalf("after rollback %s", cur)
	}
	// The private key never travels in command text.
	for _, c := range l.cmds {
		if strings.Contains(c, "PRIVATE KEY") || strings.Contains(c, "MIGH") {
			t.Fatalf("key material in a command: %s", c)
		}
	}
}

func TestConfigTestFailurePutsLinksBackAndDoesNotReload(t *testing.T) {
	dir := t.TempDir()
	flag := filepath.Join(dir, "fail")
	reloaded := filepath.Join(dir, "reloaded")
	tg := &Target{Kind: Nginx, R: &local{}, Dir: dir, TestCmd: "! test -e " + flag, Reload: "touch " + reloaded}
	ctx := context.Background()
	a, b := mat(t, "a.test"), mat(t, "b.test")
	_ = tg.Install(ctx, a)
	_ = tg.Install(ctx, b)
	if err := tg.Bind(ctx, a.Thumbprint()); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(reloaded)
	_ = os.WriteFile(flag, nil, 0o600)
	if err := tg.Bind(ctx, b.Thumbprint()); err == nil || !strings.Contains(err.Error(), "config test failed") {
		t.Fatalf("err = %v", err)
	}
	if cur, _ := tg.Current(ctx); cur != a.Thumbprint() {
		t.Fatalf("links not put back: %s", cur)
	}
	if _, err := os.Stat(reloaded); err == nil {
		t.Fatal("reloaded despite a failed config test")
	}
}

func TestHAProxyOnePem(t *testing.T) {
	dir := t.TempDir()
	tg := &Target{Kind: HAProxy, R: &local{}, Dir: dir, TestCmd: "true", Reload: "true"}
	m := mat(t, "h.test")
	ctx := context.Background()
	if err := tg.Install(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := tg.Bind(ctx, m.Thumbprint()); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "boottop-live.pem"))
	if !bytes.Contains(b, []byte("BEGIN CERTIFICATE")) || !bytes.Contains(b, []byte("BEGIN PRIVATE KEY")) {
		t.Fatal("combined pem lacks cert or key")
	}
	if cur, _ := tg.Current(ctx); cur != m.Thumbprint() {
		t.Fatalf("current %s", cur)
	}
}

// A config that points at plain files today is adopted, not overwritten.
func TestAdoptsExistingRegularFiles(t *testing.T) {
	dir := t.TempDir()
	old, nw := mat(t, "old.test"), mat(t, "new.test")
	tg := &Target{Kind: Nginx, R: &local{}, Dir: dir, TestCmd: "true", Reload: "true"}
	var cp bytes.Buffer
	_ = pem.Encode(&cp, &pem.Block{Type: "CERTIFICATE", Bytes: old.Leaf().Raw})
	kd, _ := x509.MarshalPKCS8PrivateKey(old.Key)
	_ = os.WriteFile(filepath.Join(dir, "boottop-live.crt"), cp.Bytes(), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "boottop-live.key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd}), 0o600)
	ctx := context.Background()
	if cur, _ := tg.Current(ctx); cur != old.Thumbprint() {
		t.Fatalf("current %s", cur)
	}
	_ = tg.Install(ctx, nw)
	if err := tg.Bind(ctx, nw.Thumbprint()); err != nil {
		t.Fatal(err)
	}
	if err := tg.Bind(ctx, old.Thumbprint()); err != nil {
		t.Fatalf("cannot roll back to the adopted files: %v", err)
	}
	if cur, _ := tg.Current(ctx); cur != old.Thumbprint() {
		t.Fatalf("after rollback %s", cur)
	}
}

func TestPathsWithQuotesAreLiteral(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "a'b; touch pwned; '")
	_ = os.MkdirAll(dir, 0o755)
	tg := &Target{Kind: Nginx, R: &local{}, Dir: dir, TestCmd: "true", Reload: "true"}
	m := mat(t, "q.test")
	ctx := context.Background()
	if err := tg.Install(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := tg.Bind(ctx, m.Thumbprint()); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(base, "pwned"), "pwned", filepath.Join(dir, "pwned")} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("injected command ran: %s", p)
		}
	}
}

func TestBindNeedsTestAndReload(t *testing.T) {
	tg := &Target{Kind: Nginx, R: &local{}, Dir: t.TempDir()}
	if err := tg.Bind(context.Background(), "AA"); err == nil {
		t.Fatal("bind without a config test or reload succeeded")
	}
}

// ---- the SSH client against an in-process sshd that runs commands with sh ----

func sshd(t *testing.T) (addr string, hostKey ssh.PublicKey, clientKeyFile string) {
	t.Helper()
	_, hpriv, _ := ed25519.GenerateKey(rand.Reader)
	hs, _ := ssh.NewSignerFromKey(hpriv)
	cpub, cpriv, _ := ed25519.GenerateKey(rand.Reader)
	csp, _ := ssh.NewPublicKey(cpub)
	blk, _ := ssh.MarshalPrivateKey(cpriv, "")
	clientKeyFile = filepath.Join(t.TempDir(), "id")
	_ = os.WriteFile(clientKeyFile, pem.EncodeToMemory(blk), 0o600)
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if bytes.Equal(k.Marshal(), csp.Marshal()) {
			return nil, nil
		}
		return nil, fmt.Errorf("unknown key")
	}}
	cfg.AddHostKey(hs)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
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
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					ch, creqs, _ := nc.Accept()
					go func() {
						for r := range creqs {
							if r.Type != "exec" {
								_ = r.Reply(false, nil)
								continue
							}
							_ = r.Reply(true, nil)
							cmd := string(r.Payload[4:])
							x := exec.Command("sh", "-c", cmd)
							x.Stdin, x.Stdout, x.Stderr = ch, ch, ch
							code := byte(0)
							if err := x.Run(); err != nil {
								code = 1
							}
							_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, code})
							_ = ch.Close()
						}
					}()
				}
			}()
		}
	}()
	return ln.Addr().String(), hs.PublicKey(), clientKeyFile
}

func TestSSHRunsCommandsAndChecksHostKey(t *testing.T) {
	addr, hk, keyFile := sshd(t)
	kh := filepath.Join(t.TempDir(), "known_hosts")
	host, _, _ := net.SplitHostPort(addr)
	_ = os.WriteFile(kh, []byte(fmt.Sprintf("[%s]:%s %s\n", host, strings.Split(addr, ":")[1], strings.TrimSpace(string(ssh.MarshalAuthorizedKey(hk))))), 0o600)
	s := SSH{Addr: addr, User: "u", KeyFile: keyFile, KnownHosts: kh}
	out, err := s.Run(context.Background(), "cat; echo done", []byte("in:"))
	if err != nil || string(out) != "in:done\n" {
		t.Fatalf("out %q err %v", out, err)
	}
	if _, err := s.Run(context.Background(), "exit 3", nil); err == nil {
		t.Fatal("failing command reported success")
	}
	// A different host key must be refused.
	other := filepath.Join(t.TempDir(), "kh2")
	pub2, _, _ := ed25519.GenerateKey(rand.Reader)
	sp, _ := ssh.NewPublicKey(pub2)
	_ = os.WriteFile(other, []byte(fmt.Sprintf("[%s]:%s %s\n", host, strings.Split(addr, ":")[1], strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sp))))), 0o600)
	if _, err := (SSH{Addr: addr, User: "u", KeyFile: keyFile, KnownHosts: other}).Run(context.Background(), "true", nil); err == nil {
		t.Fatal("accepted a changed host key")
	}
	if _, err := (SSH{Addr: addr, User: "u", KeyFile: keyFile}).Run(context.Background(), "true", nil); err == nil {
		t.Fatal("ran without a known_hosts file")
	}
}
