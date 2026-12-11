// Package opnconn replaces the certificate the OPNsense web GUI serves.
//
// OPNsense has no API call that picks the GUI certificate. The workable path
// (reported on the OPNsense forum, topic 43138) is: the operator selects one
// certificate entry for the GUI once, in System > Settings > Administration,
// and boottop then rewrites that entry in place with /api/trust/cert/set/<uuid>
// and restarts the web GUI. The old entry content is read first and kept in
// memory so a rollback can write it back.
//
// STATUS: endpoints and field names were checked against the OPNsense core
// source (Trust CertController, Core ServiceController, webgui service) on
// 11 Dec 2026; the code is tested against a fake API, not yet a real box.
package opnconn

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/natikchhabra/boottop/internal/deploy"
	"github.com/natikchhabra/boottop/internal/pinned"
)

// Env names hold the API key and secret (System > Access > Users > API keys).
const (
	KeyEnv    = "BOOTTOP_OPNSENSE_KEY"
	SecretEnv = "BOOTTOP_OPNSENSE_SECRET" // #nosec G101 -- variable name //nolint:gosec
)

// Firewall is one OPNsense box.
type Firewall struct {
	API         string // host:443
	Key, Secret string
	UUID        string // the certificate entry the GUI uses
	Fingerprint string // SHA-256 of the GUI certificate now
	ProbeSNI    string

	mu      sync.Mutex
	newM    *deploy.Material
	prevThu string
	prevCrt string
	prevKey string
	descr   string
	allowed map[string]bool
}

func (f *Firewall) allow(fp string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.allowed == nil {
		f.allowed = map[string]bool{}
	}
	f.allowed[pinned.Norm(fp)] = true
}

func (f *Firewall) do(ctx context.Context, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	f.allow(f.Fingerprint)
	cl, err := pinned.Client(ctx, f.API, func(fp string) bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.allowed[fp]
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://"+f.API+path, rd)
	if err != nil {
		return err
	}
	req.SetBasicAuth(f.Key, f.Secret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := cl.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("opnsense %s %s: %s: %s", method, path, resp.Status, strings.TrimSpace(string(b)))
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	// OPNsense answers 200 with {"result":"failed","validations":{...}} for a rejected write.
	var r struct {
		Result      string         `json:"result"`
		Validations map[string]any `json:"validations"`
	}
	if json.Unmarshal(b, &r) == nil && (strings.EqualFold(r.Result, "failed") || len(r.Validations) > 0) {
		return fmt.Errorf("opnsense %s %s rejected: %s", method, path, strings.TrimSpace(string(b)))
	}
	return nil
}

type certBody struct {
	Cert struct {
		Action     string `json:"action,omitempty"`
		Descr      string `json:"descr,omitempty"`
		CertType   string `json:"cert_type,omitempty"`
		KeyPlace   string `json:"private_key_location,omitempty"`
		CrtPayload string `json:"crt_payload"`
		PrvPayload string `json:"prv_payload"`
		CsrPayload string `json:"csr_payload"`
	} `json:"cert"`
}

// fetch reads the entry's certificate and private key the way the OPNsense
// GUI does: POST /api/trust/cert/generate_file/<uuid>/crt and /prv, each
// answering {"status":"ok","payload":"<PEM>","descr":"..."} (OPNsense core,
// Trust/Api/CertController.php generateFileAction).
func (f *Firewall) fetch(ctx context.Context) (crt, key string, err error) {
	var c, k struct {
		Status  string `json:"status"`
		Payload string `json:"payload"`
		Descr   string `json:"descr"`
		Error   string `json:"error"`
	}
	if err = f.do(ctx, "POST", "/api/trust/cert/generate_file/"+f.UUID+"/crt", struct{}{}, &c); err != nil {
		return
	}
	if c.Status != "ok" {
		return "", "", fmt.Errorf("OPNsense would not give the certificate of entry %s: %s %s", f.UUID, c.Status, c.Error)
	}
	if err = f.do(ctx, "POST", "/api/trust/cert/generate_file/"+f.UUID+"/prv", struct{}{}, &k); err != nil {
		return
	}
	f.mu.Lock()
	f.descr = c.Descr
	f.mu.Unlock()
	if k.Status != "ok" {
		k.Payload = ""
	}
	return c.Payload, k.Payload, nil
}

func leafThumb(crt string) (string, error) {
	b, _ := pem.Decode([]byte(crt))
	if b == nil {
		return "", errors.New("OPNsense returned no PEM certificate for this entry (is -uuid right?)")
	}
	c, err := x509.ParseCertificate(b.Bytes)
	if err != nil {
		return "", err
	}
	return deploy.Thumbprint(c), nil
}

// Describe implements deploy.Target.
func (f *Firewall) Describe() string { return "OPNsense web GUI at " + f.API }

// Probe implements deploy.Target.
func (f *Firewall) Probe() deploy.Probe { return deploy.Probe{Addr: f.API, SNI: f.ProbeSNI} }

// Current implements deploy.Target and remembers the entry's content for a rollback.
func (f *Firewall) Current(ctx context.Context) (string, error) {
	crt, key, err := f.fetch(ctx)
	if err != nil {
		return "", err
	}
	th, err := leafThumb(crt)
	if err != nil {
		return "", err
	}
	f.mu.Lock()
	f.prevThu, f.prevCrt, f.prevKey = th, crt, key
	f.mu.Unlock()
	return th, nil
}

// Install implements deploy.Target. Nothing changes on the box until Bind.
func (f *Firewall) Install(_ context.Context, m *deploy.Material) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.prevKey == "" {
		return errors.New("OPNsense did not return the private key of the current entry, so a rollback could not restore it; stopping before any change")
	}
	f.newM = m
	return nil
}

// Bind implements deploy.Target: write the chosen certificate into the entry
// and restart the web GUI.
func (f *Firewall) Bind(ctx context.Context, thumb string) error {
	f.mu.Lock()
	newM, pt, pc, pk := f.newM, f.prevThu, f.prevCrt, f.prevKey
	f.mu.Unlock()
	var crt, key string
	switch {
	case newM != nil && strings.EqualFold(newM.Thumbprint(), thumb):
		var cb bytes.Buffer
		for _, c := range newM.Chain {
			_ = pem.Encode(&cb, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
		}
		kd, err := x509.MarshalPKCS8PrivateKey(newM.Key)
		if err != nil {
			return err
		}
		crt, key = cb.String(), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd}))
		s := pinned.Fingerprint(newM.Leaf())
		f.allow(s)
	case strings.EqualFold(pt, thumb):
		crt, key = pc, pk
	default:
		return fmt.Errorf("no key available for certificate %s", thumb)
	}
	var body certBody
	body.Cert.Action, body.Cert.CertType, body.Cert.KeyPlace = "import", "usr_cert", "firewall"
	f.mu.Lock()
	body.Cert.Descr = f.descr // the entry keeps its name
	f.mu.Unlock()
	body.Cert.CrtPayload, body.Cert.PrvPayload = crt, key
	if err := f.do(ctx, "POST", "/api/trust/cert/set/"+f.UUID, body, nil); err != nil {
		return err
	}
	return f.do(ctx, "POST", "/api/core/service/restart/webgui", struct{}{}, nil)
}
