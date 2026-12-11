// Package sshconn deploys a certificate to nginx or HAProxy on a Linux host
// over SSH. Files are written under a directory next to the config, the
// config points at "boottop-live" symlinks, and a bind is one atomic symlink
// switch, a config test, then a reload. Old files stay for rollback.
package sshconn

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/natikchhabra/boottop/internal/deploy"
)

// Kind is the server flavour.
type Kind string

// The supported servers.
const (
	Nginx   Kind = "nginx"   // boottop-<T>.crt (full chain) + boottop-<T>.key
	HAProxy Kind = "haproxy" // boottop-<T>.pem (chain then key, as HAProxy wants it)
)

// Target is nginx or HAProxy on one host.
type Target struct {
	Kind     Kind
	R        Remote
	Dir      string // directory that holds the certificate files
	TestCmd  string // config test, e.g. "nginx -t"; shell text from the operator
	Reload   string // e.g. "systemctl reload nginx"
	ProbeTo  string
	ProbeSNI string
	Host     string // for Describe
}

func (t *Target) exts() []string {
	if t.Kind == HAProxy {
		return []string{"pem"}
	}
	return []string{"crt", "key"}
}

func (t *Target) file(thumb, ext string) string {
	return path.Join(t.Dir, "boottop-"+strings.ToUpper(thumb)+"."+ext)
}
func (t *Target) live(ext string) string { return path.Join(t.Dir, "boottop-live."+ext) }

// Describe implements deploy.Target.
func (t *Target) Describe() string {
	return fmt.Sprintf("%s on %s, files in %s", t.Kind, t.Host, t.Dir)
}

// Probe implements deploy.Target.
func (t *Target) Probe() deploy.Probe { return deploy.Probe{Addr: t.ProbeTo, SNI: t.ProbeSNI} }

// leafThumb finds the thumbprint of the first certificate in PEM bytes.
func leafThumb(b []byte) (string, error) {
	for rest := b; ; {
		var blk *pem.Block
		blk, rest = pem.Decode(rest)
		if blk == nil {
			return "", errors.New("no certificate in file")
		}
		if blk.Type == "CERTIFICATE" {
			c, err := x509.ParseCertificate(blk.Bytes)
			if err != nil {
				return "", err
			}
			return deploy.Thumbprint(c), nil
		}
	}
}

func (t *Target) certExt() string { return t.exts()[0] }

// Current implements deploy.Target: the certificate behind the live path.
// A missing live path means nothing is deployed yet.
func (t *Target) Current(ctx context.Context) (string, error) {
	lp := t.live(t.certExt())
	out, err := t.R.Run(ctx, "if [ -e "+quote(lp)+" ]; then cat -- "+quote(lp)+"; else echo BOOTTOP-NONE; fi", nil)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(string(out)) == "BOOTTOP-NONE" {
		return "", nil
	}
	return leafThumb(out)
}

// Install implements deploy.Target: write the new files, change nothing live.
func (t *Target) Install(ctx context.Context, m *deploy.Material) error {
	th := m.Thumbprint()
	var certPEM, keyPEM bytes.Buffer
	for _, c := range m.Chain {
		_ = pem.Encode(&certPEM, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
	}
	kd, err := marshalKey(m)
	if err != nil {
		return err
	}
	_ = pem.Encode(&keyPEM, &pem.Block{Type: "PRIVATE KEY", Bytes: kd})
	files := map[string][]byte{}
	if t.Kind == HAProxy {
		files[t.file(th, "pem")] = append(certPEM.Bytes(), keyPEM.Bytes()...)
	} else {
		files[t.file(th, "crt")] = certPEM.Bytes()
		files[t.file(th, "key")] = keyPEM.Bytes()
	}
	for p, data := range files {
		// Written by name under umask 077; the key never appears in the command text.
		cmd := "set -e; umask 077; cat > " + quote(p+".tmp") + " && mv -f " + quote(p+".tmp") + " " + quote(p)
		if _, err := t.R.Run(ctx, cmd, data); err != nil {
			_, _ = t.R.Run(ctx, "rm -f "+quote(p+".tmp"), nil)
			return fmt.Errorf("write %s: %w", p, err)
		}
	}
	return nil
}

// switchTo points the live names at the files for thumb. A live path that is
// a regular file (a config that was never switched) is kept first under the
// thumbprint of what it holds, then replaced by the link.
func (t *Target) switchTo(ctx context.Context, thumb string) error {
	for _, ext := range t.exts() {
		lp, target := t.live(ext), t.file(thumb, ext)
		cmd := "set -e; test -f " + quote(target) + "; " +
			"ln -sfn " + quote(path.Base(target)) + " " + quote(lp+".tmp") + "; " +
			"mv -Tf " + quote(lp+".tmp") + " " + quote(lp)
		if _, err := t.R.Run(ctx, cmd, nil); err != nil {
			return fmt.Errorf("switch %s: %w", lp, err)
		}
	}
	return nil
}

// adopt keeps a live regular file as a version of its own before it is replaced by a link.
func (t *Target) adopt(ctx context.Context) error {
	lp := t.live(t.certExt())
	out, err := t.R.Run(ctx, "if [ -f "+quote(lp)+" ] && [ ! -L "+quote(lp)+" ]; then cat -- "+quote(lp)+"; fi", nil)
	if err != nil || len(bytes.TrimSpace(out)) == 0 {
		return err
	}
	th, err := leafThumb(out)
	if err != nil {
		return err
	}
	for _, ext := range t.exts() {
		cmd := "set -e; [ -e " + quote(t.file(th, ext)) + " ] || cp -p -- " + quote(t.live(ext)) + " " + quote(t.file(th, ext))
		if _, err := t.R.Run(ctx, cmd, nil); err != nil {
			return err
		}
	}
	return nil
}

// Bind implements deploy.Target: switch the links, test the config (and put
// the old links back if it fails), then reload.
func (t *Target) Bind(ctx context.Context, thumb string) error {
	if t.TestCmd == "" || t.Reload == "" {
		return errors.New("a config test command and a reload command are required")
	}
	if err := t.adopt(ctx); err != nil {
		return fmt.Errorf("keep the existing live files: %w", err)
	}
	prev, err := t.Current(ctx)
	if err != nil {
		return fmt.Errorf("read the live certificate before switching: %w", err)
	}
	undo := func() {
		if prev != "" {
			_ = t.switchTo(ctx, prev)
			return
		}
		// First deploy: nothing to go back to, so take the new links away.
		for _, ext := range t.exts() {
			_, _ = t.R.Run(ctx, "rm -f "+quote(t.live(ext)), nil)
		}
	}
	if err := t.switchTo(ctx, thumb); err != nil {
		undo()
		return err
	}
	if out, err := t.R.Run(ctx, t.TestCmd, nil); err != nil {
		undo()
		return fmt.Errorf("config test failed, links put back, nothing reloaded: %w (%s)", err, tail(out))
	}
	if _, err := t.R.Run(ctx, t.Reload, nil); err != nil {
		return fmt.Errorf("reload: %w", err)
	}
	return nil
}
