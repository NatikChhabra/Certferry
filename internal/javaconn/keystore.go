// Package javaconn deploys a certificate into a PKCS12 keystore used by a
// Java server (Tomcat first) and restarts the server so it loads it.
//
// The new keystore is written next to the old one and the old one is kept, so
// rollback is the same swap the other way. The private key only ever exists
// inside the new keystore file, encrypted with the store password.
package javaconn

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"

	"github.com/natikchhabra/boottop/internal/deploy"
	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

// StorePassEnv is the environment variable that holds the keystore password.
// It is never a flag: flags show up in process lists and shell history.
const StorePassEnv = "BOOTTOP_STORE_PASS" // #nosec G101 -- the name of a variable, not a password //nolint:gosec

// Exec runs an external program. Tests replace it.
type Exec interface {
	Run(ctx context.Context, env []string, name string, args ...string) ([]byte, error)
}

// OSExec runs real programs. The arguments are never passed through a shell.
type OSExec struct{}

// Run implements Exec.
func (OSExec) Run(ctx context.Context, env []string, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- the operator names their own restart command; no shell is involved
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		tail := out
		if len(tail) > 2000 {
			tail = tail[len(tail)-2000:]
		}
		return out, fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(tail)))
	}
	return out, nil
}

// Keystore is one PKCS12 keystore file used by one Java server.
type Keystore struct {
	Path     string   // the keystore file the server loads
	Alias    string   // key entry name; empty = the only entry (a new store is named by its key id)
	Pass     string   // store password, also the key password in PKCS12
	Restart  []string // argv that makes the server reload, e.g. ["systemctl","restart","tomcat"]
	Keytool  string   // keytool binary, only used to name the alias; default "keytool"
	Legacy   bool     // write 3DES/SHA-1 PKCS12 for Java 8
	ProbeTo  string   // host:port of the TLS connector
	ProbeSNI string
	Run      Exec // default OSExec
}

func (k *Keystore) exec() Exec {
	if k.Run != nil {
		return k.Run
	}
	return OSExec{}
}

// Describe implements deploy.Target.
func (k *Keystore) Describe() string { return "Java keystore " + k.Path }

// Probe implements deploy.Target.
func (k *Keystore) Probe() deploy.Probe {
	return deploy.Probe{Addr: k.ProbeTo, SNI: k.ProbeSNI}
}

func (k *Keystore) versionPath(thumb string) string {
	return k.Path + ".boottop-" + strings.ToUpper(thumb)
}

func (k *Keystore) readFile(p string) ([]byte, fs.FileInfo, error) {
	b, err := os.ReadFile(p) // #nosec G304 -- the operator names their own keystore
	if err != nil {
		return nil, nil, err
	}
	st, err := os.Stat(p)
	return b, st, err
}

// current reads the live keystore. A missing file is not an error: it means
// nothing is deployed yet.
func (k *Keystore) current() (entry, []byte, fs.FileInfo, bool, error) {
	b, st, err := k.readFile(k.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return entry{}, nil, nil, false, nil
	}
	if err != nil {
		return entry{}, nil, nil, false, err
	}
	es, err := readEntries(b, k.Pass)
	if err != nil {
		return entry{}, nil, nil, false, err
	}
	e, err := pick(es, k.Alias)
	if err != nil {
		return entry{}, nil, nil, false, err
	}
	return e, b, st, true, nil
}

// Current implements deploy.Target.
func (k *Keystore) Current(context.Context) (string, error) {
	e, _, _, ok, err := k.current()
	if err != nil || !ok {
		return "", err
	}
	return thumb(e), nil
}

// Install implements deploy.Target. It writes <path>.boottop-<THUMBPRINT> and
// changes nothing else.
func (k *Keystore) Install(ctx context.Context, m *deploy.Material) error {
	if k.Pass == "" {
		return fmt.Errorf("no keystore password: set %s", StorePassEnv)
	}
	mode := fs.FileMode(0o600)
	var owner fs.FileInfo
	if _, b, st, ok, err := k.current(); err != nil {
		return err
	} else if ok {
		// More than one key entry would be lost by writing a new store.
		es, err := readEntries(b, k.Pass)
		if err != nil {
			return err
		}
		if len(es) != 1 {
			return fmt.Errorf("keystore has %d key entries; boottop v0.1 replaces single-entry keystores only", len(es))
		}
		mode, owner = st.Mode().Perm(), st
	}
	enc := pkcs12.Modern
	if k.Legacy {
		enc = pkcs12.Legacy
	}
	data, err := enc.Encode(m.Key, m.Leaf(), m.Chain[1:], k.Pass)
	if err != nil {
		return err
	}
	dst := k.versionPath(m.Thumbprint())
	tmp := dst + ".tmp"
	if err := writeNew(tmp, data, mode, owner); err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp) }() // a failed install leaves nothing behind
	if k.Alias != "" {
		kt := k.Keytool
		if kt == "" {
			kt = "keytool"
		}
		if err := k.nameAlias(ctx, kt, tmp); err != nil {
			return err
		}
	}
	// Prove what we wrote is what we meant before anything is switched.
	b, _, err := k.readFile(tmp)
	if err != nil {
		return err
	}
	es, err := readEntries(b, k.Pass)
	if err != nil {
		return fmt.Errorf("written keystore does not read back: %w", err)
	}
	e, err := pick(es, k.Alias)
	if err != nil {
		return fmt.Errorf("written keystore: %w", err)
	}
	if thumb(e) != m.Thumbprint() {
		return fmt.Errorf("written keystore holds %s, want %s", thumb(e), m.Thumbprint())
	}
	return os.Rename(tmp, dst)
}

// Bind implements deploy.Target: put the keystore for this thumbprint in
// place (keeping the one it replaces) and restart the server.
func (k *Keystore) Bind(ctx context.Context, want string) error {
	want = strings.ToUpper(want)
	cand, cb, _, err := k.version(want)
	if err != nil {
		return err
	}
	if cand != want {
		return fmt.Errorf("%s holds %s, want %s", k.versionPath(want), cand, want)
	}
	live, lb, lst, ok, err := k.current()
	if err != nil {
		return err
	}
	if !ok || thumb(live) != want {
		if ok {
			// Keep the keystore being replaced under its own name, once.
			keep := k.versionPath(thumb(live))
			if _, err := os.Stat(keep); errors.Is(err, fs.ErrNotExist) {
				if err := writeNew(keep, lb, lst.Mode().Perm(), lst); err != nil {
					return err
				}
			}
		}
		var owner fs.FileInfo
		mode := fs.FileMode(0o600)
		if ok {
			mode, owner = lst.Mode().Perm(), lst
		}
		stage := fmt.Sprintf("%s.boottop-swap-%d", k.Path, os.Getpid())
		if err := writeNew(stage, cb, mode, owner); err != nil {
			return err
		}
		if err := os.Rename(stage, k.Path); err != nil { // atomic: the path never holds a half file
			_ = os.Remove(stage)
			return err
		}
	}
	if len(k.Restart) == 0 {
		return errors.New("no restart command: the server will not load the new keystore")
	}
	_, err = k.exec().Run(ctx, nil, k.Restart[0], k.Restart[1:]...)
	return err
}

func (k *Keystore) version(thumbU string) (string, []byte, fs.FileInfo, error) {
	b, st, err := k.readFile(k.versionPath(thumbU))
	if err != nil {
		return "", nil, nil, err
	}
	es, err := readEntries(b, k.Pass)
	if err != nil {
		return "", nil, nil, err
	}
	e, err := pick(es, k.Alias)
	if err != nil {
		return "", nil, nil, err
	}
	return thumb(e), b, st, nil
}

// nameAlias gives the only entry of the keystore at path the alias the
// server's config expects. Java names an entry without a friendly name by
// its own rules (a number, or the key id, depending on the version), so the
// current name is asked of keytool instead of guessed. The password goes in
// through the environment, never the command line.
func (k *Keystore) nameAlias(ctx context.Context, keytool, path string) error {
	env := []string{"BOOTTOP_KS_PASS=" + k.Pass}
	out, err := k.exec().Run(ctx, env, keytool, "-J-Duser.language=en", "-list", "-v",
		"-keystore", path, "-storetype", "PKCS12", "-storepass:env", "BOOTTOP_KS_PASS")
	if err != nil {
		return fmt.Errorf("list the new keystore: %w", err)
	}
	var cur string
	for _, l := range strings.Split(string(out), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "Alias name:"); ok {
			if cur != "" {
				return errors.New("new keystore has more than one entry")
			}
			cur = strings.TrimSpace(v)
		}
	}
	if cur == "" {
		return fmt.Errorf("keytool did not name the entry in the new keystore (output: %s)", tailStr(out))
	}
	want := strings.ToLower(k.Alias)
	if cur == want {
		return nil
	}
	if _, err := k.exec().Run(ctx, env, keytool, "-changealias", "-alias", cur, "-destalias", want,
		"-keystore", path, "-storetype", "PKCS12", "-storepass:env", "BOOTTOP_KS_PASS"); err != nil {
		return fmt.Errorf("name the alias %q: %w", k.Alias, err)
	}
	return nil
}

// writeNew writes a file that does not exist yet (or replaces a stale temp)
// with the given mode and, where the OS allows, the owner of ref.
func writeNew(path string, data []byte, mode fs.FileMode, ref fs.FileInfo) error {
	_ = os.Remove(path)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- next to the operator's own keystore
	if err != nil {
		return err
	}
	if _, err := bytes.NewReader(data).WriteTo(f); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	if mode != 0o600 {
		if err := os.Chmod(path, mode); err != nil {
			_ = os.Remove(path)
			return err
		}
	}
	if ref != nil {
		chownLike(path, ref) // best effort: only root can hand a file to the server's user
	}
	return nil
}

func tailStr(b []byte) string {
	if len(b) > 600 {
		b = b[:600]
	}
	return strings.TrimSpace(string(b))
}
