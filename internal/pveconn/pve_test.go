package pveconn

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/natikchhabra/boottop/internal/deploy"
)

func mat(t *testing.T, cn string) *deploy.Material {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn}, DNSNames: []string{cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(der)
	return &deploy.Material{Chain: []*x509.Certificate{c}, Key: key}
}

// fakePVE is a Proxmox API that checks the token, keeps the node's certificates
// and, like pveproxy, serves the new one only after a "restart".
type fakePVE struct {
	mu      sync.Mutex
	def     *deploy.Material
	custom  *deploy.Material
	srv     *httptest.Server
	posts   []string
	failNow bool
}

func (f *fakePVE) serving() *deploy.Material {
	if f.custom != nil {
		return f.custom
	}
	return f.def
}

func pemOf(m *deploy.Material) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: m.Leaf().Raw}))
}

func newFake(t *testing.T, custom bool) (*fakePVE, *Node) {
	t.Helper()
	f := &fakePVE{def: mat(t, "pve.test")}
	if custom {
		f.custom = mat(t, "custom.test")
	}
	mux := http.NewServeMux()
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "PVEAPIToken=root@pam!bt=sekret" {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("/api2/json/nodes/pve1/certificates/info", auth(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		d := []map[string]string{{"filename": "pve-ssl.pem", "pem": pemOf(f.def)}}
		if f.custom != nil {
			d = append(d, map[string]string{"filename": "pveproxy-ssl.pem", "pem": pemOf(f.custom)})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": d})
	}))
	mux.HandleFunc("/api2/json/nodes/pve1/certificates/custom", auth(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.Method {
		case "POST":
			_ = r.ParseForm()
			if r.Form.Get("force") != "1" || r.Form.Get("restart") != "1" || !strings.Contains(r.Form.Get("key"), "PRIVATE KEY") {
				http.Error(w, "bad form", http.StatusBadRequest)
				return
			}
			if f.failNow {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			f.posts = append(f.posts, r.Form.Get("certificates"))
			p, _ := pem.Decode([]byte(r.Form.Get("certificates")))
			c, _ := x509.ParseCertificate(p.Bytes)
			f.setCustom(c, r.Form.Get("key"))
		case "DELETE":
			f.custom = nil
		}
		_, _ = fmt.Fprint(w, `{"data":null}`)
	}))
	f.srv = httptest.NewUnstartedServer(mux)
	f.srv.Listener = tls.NewListener(f.srv.Listener, &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		m := f.serving()
		return &tls.Certificate{Certificate: [][]byte{m.Leaf().Raw}, PrivateKey: m.Key}, nil
	}})
	f.srv.Start()
	t.Cleanup(f.srv.Close)
	fp := sha256.Sum256(f.serving().Leaf().Raw)
	return f, &Node{API: strings.TrimPrefix(f.srv.URL, "http://"), Name: "pve1", Token: "root@pam!bt=sekret",
		Fingerprint: hex.EncodeToString(fp[:])}
}

// setCustom makes the node serve an uploaded certificate it knows the key of; any other upload is accepted but never served.
var uploaded = map[string]*deploy.Material{}

func (f *fakePVE) setCustom(c *x509.Certificate, _ string) {
	if m := uploaded[deploy.Thumbprint(c)]; m != nil {
		f.custom = m
	}
}

var opt = deploy.Options{Attempts: 3, Wait: time.Millisecond}

func TestDeployFromDefaultCert(t *testing.T) {
	f, n := newFake(t, false)
	nw := mat(t, "new.test")
	uploaded[nw.Thumbprint()] = nw
	r := deploy.Deploy(context.Background(), n, nw, opt)
	if !r.Deployed {
		t.Fatalf("%+v", r)
	}
	if cur, _ := n.Current(context.Background()); cur != nw.Thumbprint() {
		t.Fatalf("current %s", cur)
	}
	_ = f
}

func TestRollbackDeletesCustomWhenNodeWasOnDefault(t *testing.T) {
	f, n := newFake(t, false)
	nw := mat(t, "new.test")
	// The upload is accepted but the node does not serve it (never registered in `uploaded`).
	r := deploy.Deploy(context.Background(), n, nw, opt)
	if r.Deployed || !r.RolledBack {
		t.Fatalf("%+v", r)
	}
	if f.custom != nil {
		t.Fatal("custom certificate left behind")
	}
}

func TestRefusesCustomNodeWithoutPrevKey(t *testing.T) {
	f, n := newFake(t, true)
	r := deploy.Deploy(context.Background(), n, mat(t, "new.test"), opt)
	if r.Deployed || r.Changed || !strings.Contains(r.Error, "-prev-key") {
		t.Fatalf("%+v", r)
	}
	if len(f.posts) != 0 {
		t.Fatal("changed the node anyway")
	}
}

func TestRollbackReuploadsPrevCert(t *testing.T) {
	f, n := newFake(t, true)
	n.Prev = f.custom
	uploaded[f.custom.Thumbprint()] = f.custom
	nw := mat(t, "new.test") // not registered: the node will not serve it
	r := deploy.Deploy(context.Background(), n, nw, opt)
	if r.Deployed || !r.RolledBack {
		t.Fatalf("%+v", r)
	}
	if cur, _ := n.Current(context.Background()); cur != n.Prev.Thumbprint() {
		t.Fatalf("not restored: %s", cur)
	}
}

func TestAPIErrorsAndPinning(t *testing.T) {
	_, n := newFake(t, false)
	n.Token = "wrong"
	if _, err := n.Current(context.Background()); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err %v", err)
	}
	_, n2 := newFake(t, false)
	n2.Fingerprint = strings.Repeat("ab", 32)
	if _, err := n2.Current(context.Background()); err == nil || !strings.Contains(err.Error(), "pinned") {
		t.Fatalf("wrong pin accepted: %v", err)
	}
	f3, n3 := newFake(t, false)
	f3.failNow = true
	nw := mat(t, "x.test")
	r := deploy.Deploy(context.Background(), n3, nw, opt)
	if r.Deployed || !strings.Contains(r.Error, "500") {
		t.Fatalf("%+v", r)
	}
	if strings.Contains(r.Error, "sekret") {
		t.Fatal("token in error")
	}
}
