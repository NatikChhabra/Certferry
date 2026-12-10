package winconn

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/natikchhabra/certferry/internal/deploy"
	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

func testMaterial(t *testing.T, cn string) *deploy.Material {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "certferry test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(48 * time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign}
	caDER, _ := x509.CreateCertificate(rand.Reader, ca, ca, k.Public(), k)
	caCert, _ := x509.ParseCertificate(caDER)
	lk, _ := rsa.GenerateKey(rand.Reader, 2048)
	leaf := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn}, DNSNames: []string{cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(47 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, _ := x509.CreateCertificate(rand.Reader, leaf, caCert, lk.Public(), k)
	lc, _ := x509.ParseCertificate(der)
	return &deploy.Material{Chain: []*x509.Certificate{lc, caCert}, Key: lk}
}

type call struct {
	script string
	input  map[string]any
}

type fakePS struct {
	calls  []call
	answer func(c call) (string, error)
}

func (f *fakePS) Run(_ context.Context, script string, input any) (string, error) {
	b, _ := json.Marshal(input)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	c := call{script, m}
	f.calls = append(f.calls, c)
	return f.answer(c)
}

func TestIISCallsAndParams(t *testing.T) {
	m := testMaterial(t, "shop.example")
	bound := "AAAA"
	ps := &fakePS{answer: func(c call) (string, error) {
		switch {
		case strings.Contains(c.script, "X509KeyStorageFlags"):
			return `{"thumbprint":"` + c.input["thumbprint"].(string) + `"}`, nil
		case c.input["mode"] == "bind":
			bound = c.input["thumbprint"].(string)
		}
		return `{"thumbprint":"` + bound + `"}`, nil
	}}
	site := `Shop's "main" site; Remove-Item C:\`
	iis := IIS{PS: ps, Site: site, Port: 8443, Host: "shop.example"}
	if cur, err := iis.Current(context.Background()); err != nil || cur != "AAAA" {
		t.Fatalf("current %q %v", cur, err)
	}
	if err := iis.Install(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if err := iis.Bind(context.Background(), m.Thumbprint()); err != nil {
		t.Fatal(err)
	}
	for _, c := range ps.calls {
		if strings.Contains(c.script, site) {
			t.Fatal("user values must never be pasted into the script text")
		}
	}
	imp := ps.calls[1]
	if imp.input["grant"] != nil && imp.input["grant"] != "" {
		t.Fatal("IIS must not change key ACLs")
	}
	pfxB64, _ := imp.input["pfx"].(string)
	if pfxB64 == "" || imp.input["password"] == "" || len(imp.input["chain"].([]any)) != 1 {
		t.Fatalf("import input incomplete: %v", imp.input)
	}
	if strings.Contains(imp.script, pfxB64[:20]) {
		t.Fatal("key material must go on stdin, not in the script")
	}
	if ps.calls[2].input["site"] != site || ps.calls[2].input["port"].(float64) != 8443 || ps.calls[2].input["host"] != "shop.example" {
		t.Fatalf("bind params: %v", ps.calls[2].input)
	}
	p := iis.Probe()
	if p.Addr != "127.0.0.1:8443" || p.SNI != "shop.example" || p.Protocol != "tls" {
		t.Fatalf("probe %+v", p)
	}
}

func TestIISBindNotStuck(t *testing.T) {
	ps := &fakePS{answer: func(call) (string, error) { return `{"thumbprint":"OLD"}`, nil }}
	err := IIS{PS: ps, Site: "s", Port: 443}.Bind(context.Background(), "NEW")
	if err == nil || !strings.Contains(err.Error(), "still shows") {
		t.Fatalf("got %v", err)
	}
}

func TestRDSGrantsNetworkServiceAndProbesRDP(t *testing.T) {
	m := testMaterial(t, "rds.example")
	ps := &fakePS{answer: func(c call) (string, error) {
		if th, ok := c.input["thumbprint"].(string); ok {
			return `{"thumbprint":"` + th + `"}`, nil
		}
		return `{"thumbprint":""}`, nil
	}}
	r := RDS{PS: ps}
	if err := r.Install(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if ps.calls[0].input["grant"] != SIDNetworkService {
		t.Fatalf("RDS must grant NETWORK SERVICE read on the key: %v", ps.calls[0].input["grant"])
	}
	if err := r.Bind(context.Background(), m.Thumbprint()); err != nil {
		t.Fatal(err)
	}
	if ps.calls[1].input["listener"] != "RDP-Tcp" {
		t.Fatal("default listener")
	}
	if p := r.Probe(); p.Addr != "127.0.0.1:3389" || p.Protocol != "rdp" {
		t.Fatalf("probe %+v", p)
	}
}

func TestImportPFXIsReadable(t *testing.T) {
	m := testMaterial(t, "shop.example")
	var got map[string]any
	ps := &fakePS{answer: func(c call) (string, error) {
		got = c.input
		return `{"thumbprint":"` + c.input["thumbprint"].(string) + `"}`, nil
	}}
	if err := importCert(context.Background(), ps, m, ""); err != nil {
		t.Fatal(err)
	}
	raw := got["pfx"].(string)
	b, err := decodeB64(raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, leaf, _, err := pkcs12.DecodeChain(b, got["password"].(string)); err != nil || !leaf.Equal(m.Leaf()) {
		t.Fatalf("PFX not readable: %v", err)
	}
}

func TestPowerShellErrorsSurface(t *testing.T) {
	ps := &fakePS{answer: func(call) (string, error) { return "", errors.New("powershell: exit 1: no https binding") }}
	if _, err := (IIS{PS: ps, Site: "x", Port: 1}).Current(context.Background()); err == nil {
		t.Fatal("error lost")
	}
	ps.answer = func(call) (string, error) { return "WARNING: junk", nil }
	if _, err := (RDS{PS: ps}).Current(context.Background()); err == nil {
		t.Fatal("bad output must be an error")
	}
}

func TestEncodeAndLines(t *testing.T) {
	if encode("A") != "QQA=" {
		t.Fatalf("UTF-16LE base64: %s", encode("A"))
	}
	if lastLine("a\r\n{\"x\":1}\r\n\r\n") != `{"x":1}` {
		t.Fatal("lastLine")
	}
}

func decodeB64(s string) ([]byte, error) { return base64StdDecode(s) }

var base64StdDecode = base64.StdEncoding.DecodeString

func TestASCIIJSON(t *testing.T) {
	in, _ := json.Marshal(map[string]string{"site": "Café Ünïcode 日本"})
	out := asciiJSON(in)
	for _, b := range out {
		if b >= 0x80 {
			t.Fatalf("non-ASCII byte left: %s", out)
		}
	}
	var back map[string]string
	if err := json.Unmarshal(out, &back); err != nil || back["site"] != "Café Ünïcode 日本" {
		t.Fatalf("roundtrip: %v %q", err, back["site"])
	}
}
