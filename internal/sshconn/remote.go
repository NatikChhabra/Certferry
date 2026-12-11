package sshconn

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Remote runs one command on the target and returns its output. stdin may be
// nil. The command text is a shell command line: every value in it goes
// through quote().
type Remote interface {
	Run(ctx context.Context, cmd string, stdin []byte) ([]byte, error)
}

// SSH connects with a key file and a known_hosts file. There is no option to
// skip host key checking.
type SSH struct {
	Addr       string // host:port
	User       string
	KeyFile    string
	KnownHosts string
}

// Run implements Remote. One connection per command: a deploy is a handful.
func (s SSH) Run(ctx context.Context, cmd string, stdin []byte) ([]byte, error) {
	keyBytes, err := os.ReadFile(s.KeyFile) // #nosec G304 -- the operator names their own SSH key
	if err != nil {
		return nil, err
	}
	signer, err := ssh.ParsePrivateKey(keyBytes)
	if err != nil {
		return nil, fmt.Errorf("ssh key %s: %w (passphrase-protected keys are not supported yet)", s.KeyFile, err)
	}
	if s.KnownHosts == "" {
		return nil, errors.New("a known_hosts file is required: boottop does not trust unknown host keys")
	}
	hk, err := knownhosts.New(s.KnownHosts)
	if err != nil {
		return nil, fmt.Errorf("known_hosts: %w", err)
	}
	cfg := &ssh.ClientConfig{User: s.User, Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: hk, Timeout: 15 * time.Second}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", s.Addr)
	if err != nil {
		return nil, err
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, s.Addr, cfg)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	client := ssh.NewClient(c, chans, reqs)
	defer func() { _ = client.Close() }()
	sess, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	defer func() { _ = sess.Close() }()
	out := &syncBuf{}
	sess.Stdout, sess.Stderr = out, out
	if stdin != nil {
		sess.Stdin = bytes.NewReader(stdin)
	}
	done := make(chan error, 1)
	go func() { done <- sess.Run(cmd) }()
	select {
	case err := <-done:
		if err != nil {
			return out.bytes(), fmt.Errorf("%w: %s", err, tail(out.bytes()))
		}
		return out.bytes(), nil
	case <-ctx.Done():
		_ = sess.Close()
		return out.bytes(), ctx.Err()
	}
}

func tail(b []byte) string {
	if len(b) > 1500 {
		b = b[len(b)-1500:]
	}
	return strings.TrimSpace(string(b))
}

// quote makes s one literal word for a POSIX shell.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// syncBuf collects stdout and stderr, which the SSH session writes from two goroutines.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) bytes() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.b.Bytes()...)
}
