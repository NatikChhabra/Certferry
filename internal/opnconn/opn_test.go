package opnconn

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/natikchhabra/boottop/internal/deploy"
	"github.com/natikchhabra/boottop/internal/pinned"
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

func pemCert(m *deploy.Material) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: m.Leaf().Raw}))
}

type fake struct {
	mu      sync.Mutex
	entry   *deploy.Material // what the entry holds
	serving *deploy.Material // what the GUI serves (changes on restart only)
	known   map[string]*deploy.Material
	restart bool // whether restart reloads
	prvOut  bool // whether get returns the private key
}

func newFake(t *testing.T) (*fake, *Firewall) {
	t.Helper()
	f := &fake{entry: mat(t, "fw.test"), known: map[string]*deploy.Material{}, restart: true, prvOut: true}
	f.serving = f.entry
	f.known[pemCert(f.entry)] = f.entry
	mux := http.NewServeMux()
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if u, p, ok := r.BasicAuth(); !ok || u != "k" || p != "s" {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			h(w, r)
		}
	}
	gen := func(kind string) http.HandlerFunc {
		return auth(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" {
				http.Error(w, "post only", http.StatusMethodNotAllowed)
				return
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			p := pemCert(f.entry)
			if kind == "prv" {
				p = "KEYTEXT:" + pemCert(f.entry)
				if !f.prvOut {
					p = ""
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "payload": p, "descr": "gui"})
		})
	}
	mux.HandleFunc("/api/trust/cert/generate_file/U1/crt", gen("crt"))
	mux.HandleFunc("/api/trust/cert/generate_file/U1/prv", gen("prv"))
	mux.HandleFunc("/api/trust/cert/set/U1", auth(func(w http.ResponseWriter, r *http.Request) {
		var b certBody
		_ = json.NewDecoder(r.Body).Decode(&b)
		f.mu.Lock()
		defer f.mu.Unlock()
		if b.Cert.Descr != "gui" || b.Cert.PrvPayload == "" {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		if m := f.known[b.Cert.CrtPayload]; m != nil {
			f.entry = m
		}
		_, _ = w.Write([]byte(`{"result":"saved"}`))
	}))
	mux.HandleFunc("/api/core/service/restart/webgui", auth(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.restart {
			f.serving = f.entry
		}
		_, _ = w.Write([]byte(`{"response":"OK"}`))
	}))
	srv := httptest.NewUnstartedServer(mux)
	srv.Listener = tls.NewListener(srv.Listener, &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		return &tls.Certificate{Certificate: [][]byte{f.serving.Leaf().Raw}, PrivateKey: f.serving.Key}, nil
	}})
	srv.Start()
	t.Cleanup(srv.Close)
	return f, &Firewall{API: strings.TrimPrefix(srv.URL, "http://"), Key: "k", Secret: "s", UUID: "U1", Fingerprint: pinned.Fingerprint(f.serving.Leaf())}
}

var opt = deploy.Options{Attempts: 3, Wait: time.Millisecond}

func TestDeploy(t *testing.T) {
	f, fw := newFake(t)
	nw := mat(t, "new.test")
	f.known[pemCert(nw)] = nw
	r := deploy.Deploy(context.Background(), fw, nw, opt)
	if !r.Deployed {
		t.Fatalf("%+v", r)
	}
	if f.serving != nw {
		t.Fatal("GUI does not serve the new certificate")
	}
}

func TestRollsBackWhenGUIKeepsOldCert(t *testing.T) {
	f, fw := newFake(t)
	old := f.entry
	nw := mat(t, "new.test")
	f.known[pemCert(nw)] = nw
	f.restart = false // the GUI does not pick the new entry up
	// ...but the second restart works, as it would after a real service restart
	r := deploy.Deploy(context.Background(), fw, nw, deploy.Options{Attempts: 1, Wait: time.Millisecond})
	if r.Deployed {
		t.Fatalf("deployed although not served: %+v", r)
	}
	if f.entry != old {
		t.Fatal("entry not restored to the old certificate")
	}
}

func TestRefusesWithoutPrivateKeyOfCurrentEntry(t *testing.T) {
	f, fw := newFake(t)
	f.prvOut = false
	r := deploy.Deploy(context.Background(), fw, mat(t, "x.test"), opt)
	if r.Changed || r.Deployed || !strings.Contains(r.Error, "rollback") {
		t.Fatalf("%+v", r)
	}
}

func TestAuthAndPin(t *testing.T) {
	_, fw := newFake(t)
	fw.Secret = "bad"
	if _, err := fw.Current(context.Background()); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("%v", err)
	}
	_, fw2 := newFake(t)
	fw2.Fingerprint = strings.Repeat("0", 64)
	if _, err := fw2.Current(context.Background()); err == nil || !strings.Contains(err.Error(), "not the pinned") {
		t.Fatalf("%v", err)
	}
}
