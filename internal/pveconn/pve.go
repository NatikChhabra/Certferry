// Package pveconn deploys a certificate to a Proxmox VE node through its API.
//
// The API cannot hand back a private key, so the old custom certificate can
// only be restored when the operator gives its key; Install refuses to start
// a deploy it could not undo. A node on its built-in certificate rolls back
// by deleting the custom one.
package pveconn

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/natikchhabra/boottop/internal/deploy"
)

// TokenEnv holds "user@realm!tokenid=secret".
const TokenEnv = "BOOTTOP_PVE_TOKEN" // #nosec G101 -- variable name //nolint:gosec

// Node is one Proxmox node.
type Node struct {
	API         string // host:8006
	Name        string // node name in the API path
	Token       string
	Fingerprint string // SHA-256 of the node's current API certificate, as shown in the Proxmox UI
	Prev        *deploy.Material
	ProbeSNI    string

	mu      sync.Mutex
	newM    *deploy.Material
	allowed map[string]bool
	prev    string // thumbprint of the cert replaced
	prevPEM bool   // a custom cert was in place
}

func normFP(s string) string {
	return strings.ToLower(strings.NewReplacer(":", "", " ", "").Replace(s))
}

func (n *Node) client() *http.Client {
	tr := &http.Transport{TLSClientConfig: &tls.Config{
		InsecureSkipVerify: true, // #nosec G402 -- replaced by the pin below //nolint:gosec
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 {
				return errors.New("no certificate")
			}
			s := sha256.Sum256(raw[0])
			n.mu.Lock()
			ok := n.allowed[hex.EncodeToString(s[:])]
			n.mu.Unlock()
			if !ok {
				return fmt.Errorf("API certificate %x is not the pinned one", s[:])
			}
			return nil
		}}, DisableKeepAlives: true}
	return &http.Client{Transport: tr, Timeout: 30 * time.Second}
}

func (n *Node) allow(fp string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.allowed == nil {
		n.allowed = map[string]bool{}
	}
	n.allowed[normFP(fp)] = true
}

func (n *Node) do(ctx context.Context, method, path string, form url.Values, out any) error {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://"+n.API+"/api2/json/nodes/"+url.PathEscape(n.Name)+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "PVEAPIToken="+n.Token)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	n.allow(n.Fingerprint)
	resp, err := n.client().Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("proxmox %s %s: %s: %s", method, path, resp.Status, strings.TrimSpace(string(b)))
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

type certInfo struct {
	Filename string `json:"filename"`
	PEM      string `json:"pem"`
}

func (n *Node) infos(ctx context.Context) ([]certInfo, error) {
	var r struct {
		Data []certInfo `json:"data"`
	}
	if err := n.do(ctx, "GET", "/certificates/info", nil, &r); err != nil {
		return nil, err
	}
	return r.Data, nil
}

// Describe implements deploy.Target.
func (n *Node) Describe() string { return "Proxmox VE node " + n.Name + " at " + n.API }

// Probe implements deploy.Target.
func (n *Node) Probe() deploy.Probe { return deploy.Probe{Addr: n.API, SNI: n.ProbeSNI} }

// Current implements deploy.Target: the certificate pveproxy serves.
func (n *Node) Current(ctx context.Context) (string, error) {
	is, err := n.infos(ctx)
	if err != nil {
		return "", err
	}
	var pick *certInfo
	for i := range is {
		if is[i].Filename == "pveproxy-ssl.pem" {
			pick = &is[i]
		}
	}
	if pick == nil {
		for i := range is {
			if is[i].Filename == "pve-ssl.pem" {
				pick = &is[i]
			}
		}
	}
	if pick == nil {
		return "", errors.New("proxmox reports no certificate")
	}
	b, _ := pem.Decode([]byte(pick.PEM))
	if b == nil {
		return "", errors.New("proxmox certificate is not PEM")
	}
	c, err := x509.ParseCertificate(b.Bytes)
	if err != nil {
		return "", err
	}
	n.mu.Lock()
	n.prev, n.prevPEM = deploy.Thumbprint(c), pick.Filename == "pveproxy-ssl.pem"
	n.mu.Unlock()
	return deploy.Thumbprint(c), nil
}

// Install implements deploy.Target. The API takes the certificate and the
// key together at bind time, so this keeps them in memory, after checking
// the deploy could be undone.
func (n *Node) Install(_ context.Context, m *deploy.Material) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.prevPEM && n.Prev == nil {
		return errors.New("this node serves a custom certificate whose key Proxmox will not return, so a rollback could not restore it: " +
			"pass the current certificate and key as -prev-cert and -prev-key")
	}
	n.newM = m
	return nil
}

func chainPEM(m *deploy.Material) ([]byte, []byte, error) {
	var c bytes.Buffer
	for _, x := range m.Chain {
		_ = pem.Encode(&c, &pem.Block{Type: "CERTIFICATE", Bytes: x.Raw})
	}
	kd, err := x509.MarshalPKCS8PrivateKey(m.Key)
	if err != nil {
		return nil, nil, err
	}
	return c.Bytes(), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd}), nil
}

// Bind implements deploy.Target. The thumbprint names the material to
// install: the new one, or the one that was replaced.
func (n *Node) Bind(ctx context.Context, thumb string) error {
	n.mu.Lock()
	newM, prevM, prev, prevCustom := n.newM, n.Prev, n.prev, n.prevPEM
	n.mu.Unlock()
	var m *deploy.Material
	switch {
	case newM != nil && strings.EqualFold(newM.Thumbprint(), thumb):
		m = newM
	case prevM != nil && strings.EqualFold(prevM.Thumbprint(), thumb):
		m = prevM
	case strings.EqualFold(prev, thumb) && !prevCustom:
		// Back to the node's own certificate: remove the custom one.
		return n.do(ctx, "DELETE", "/certificates/custom?restart=1", nil, nil)
	default:
		return fmt.Errorf("no key available for certificate %s", thumb)
	}
	cp, kp, err := chainPEM(m)
	if err != nil {
		return err
	}
	// After the restart the API serves this certificate, so pin it too.
	s := sha256.Sum256(m.Leaf().Raw)
	n.allow(hex.EncodeToString(s[:]))
	form := url.Values{"certificates": {string(cp)}, "key": {string(kp)}, "force": {"1"}, "restart": {"1"}}
	return n.do(ctx, "POST", "/certificates/custom", form, nil)
}
