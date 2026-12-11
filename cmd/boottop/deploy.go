package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/natikchhabra/boottop/internal/deploy"
	"github.com/natikchhabra/boottop/internal/javaconn"
	"github.com/natikchhabra/boottop/internal/opnconn"
	"github.com/natikchhabra/boottop/internal/pveconn"
	"github.com/natikchhabra/boottop/internal/sshconn"
	"github.com/natikchhabra/boottop/internal/winconn"
)

const deploySynopsis = `Usage:
  boottop deploy iis -cert fullchain.pem -key privkey.pem -site "Default Web Site" [-port 443] [-host name]
  boottop deploy rds -cert fullchain.pem -key privkey.pem [-listener RDP-Tcp]
  boottop deploy java -cert fullchain.pem -key privkey.pem -keystore keystore.p12 -restart "systemctl restart tomcat" -probe host:8443 [-alias tomcat]
  boottop deploy nginx -cert fullchain.pem -key privkey.pem -ssh user@host[:22] -ssh-key id_ed25519 -dir /etc/nginx/boottop [-probe host:443]
  boottop deploy haproxy -cert fullchain.pem -key privkey.pem -ssh user@host[:22] -ssh-key id_ed25519 -dir /etc/haproxy/certs [-probe host:443]
  boottop deploy proxmox -cert fullchain.pem -key privkey.pem -api host:8006 -node pve1 -fingerprint AA:BB:... [-prev-cert old.pem -prev-key old.key]
  boottop deploy opnsense -cert fullchain.pem -key privkey.pem -api host:443 -uuid <cert-entry-uuid> -fingerprint AA:BB:...
`

const deployIntro = `Run it on the server itself: as an administrator for iis and rds, as a user that
can write the keystore and restart the service for java. The old certificate
stays available; if the live service does not serve the new one, the old
binding is restored and checked.

java: the keystore password comes from the environment variable BOOTTOP_STORE_PASS,
never a flag. The keystore must be PKCS12 with one key entry. The new keystore is
written next to the old one as <keystore>.boottop-<thumbprint>; the old one is kept.
-restart is run directly, not through a shell; quotes group words ("C:\\Program Files\\x.bat").

proxmox: runs from your machine against the API. The token ("user@realm!id=secret") comes
from BOOTTOP_PVE_TOKEN. -fingerprint is the node's current SHA-256 fingerprint (Proxmox UI,
Node, Certificates); the API is never trusted without it. Proxmox does not return the old
key, so a node with a custom certificate needs -prev-cert/-prev-key to be rolled back; a node
on its built-in certificate rolls back by removing the custom one.

opnsense: OPNsense cannot pick the GUI certificate by API. Select one certificate entry for the
GUI once (System, Settings, Administration), give its uuid as -uuid; boottop rewrites that
entry in place and restarts the GUI. Key and secret come from BOOTTOP_OPNSENSE_KEY and
BOOTTOP_OPNSENSE_SECRET. EXPERIMENTAL: not yet confirmed on a real OPNsense.

nginx, haproxy: runs from your machine over SSH (key file only, host key must be in
known_hosts). Point your config at <dir>/boottop-live.crt and .key (haproxy:
boottop-live.pem). boottop writes boottop-<thumbprint> files, switches the links,
runs the config test (links go back if it fails), then reloads. Old files stay.
The remote host needs GNU coreutils (mv -T) and a POSIX shell; the default reload assumes systemd.
`

const deployHead = `boottop deploy: put a certificate on a service, prove it is served, roll back if not

` + deploySynopsis + `
` + deployIntro

const deployTail = `Examples:
  boottop deploy iis -cert fullchain.pem -key privkey.pem -site "Default Web Site"
  boottop deploy iis -cert fullchain.pem -key privkey.pem -site shop -port 8443 -host shop.example.com
  boottop deploy rds -cert fullchain.pem -key privkey.pem
  BOOTTOP_STORE_PASS=changeit boottop deploy java -cert fullchain.pem -key privkey.pem \\
      -keystore /opt/tomcat/conf/keystore.p12 -alias tomcat -restart "systemctl restart tomcat" -probe 127.0.0.1:8443

Exit codes:
  0   deployed, and the live service serves the new certificate
  1   failed with the service as before
  2   failed and NOT rolled back
  64  usage error
`

// deployOverview is shown for "boottop deploy --help": the flags belong to
// iis and rds, so they are listed by "boottop deploy iis --help" and "... rds --help".
const deployOverview = `boottop deploy: put a certificate on a service, prove it is served, roll back if not

` + deploySynopsis + `
` + deployIntro + `
Run "boottop deploy <target> --help" for the flags of one target.

` + deployTail

func runDeploy(args []string, stdout, stderr io.Writer, ps winconn.PowerShell) int {
	if len(args) > 0 {
		switch args[0] {
		case "-h", "-help", "--help", "help":
			say(stdout, "%s", deployOverview)
			return exitOK
		}
	}
	if len(args) == 0 || !isKind(args[0]) {
		msg := "boottop deploy: say what to deploy to: iis, rds, java, nginx, haproxy, proxmox or opnsense"
		if len(args) > 0 {
			msg = fmt.Sprintf("boottop deploy: unknown target %q", args[0])
			if s := nearest(args[0], kinds); s != "" {
				msg += fmt.Sprintf(", did you mean %q?", s)
			}
		}
		say(stderr, "%s\n\n%s\nRun \"boottop deploy --help\" for details.\n", msg, deploySynopsis)
		return exitUsage
	}
	kind := args[0]
	fs := flag.NewFlagSet("deploy "+kind, flag.ContinueOnError)
	certPath := fs.String("cert", "", "PEM file: leaf certificate first, then intermediates")
	keyPath := fs.String("key", "", "PEM private key file")
	site := fs.String("site", "", "iis: site name")
	port := fs.Int("port", 443, "iis: binding port")
	host := fs.String("host", "", "iis: binding host header (SNI); empty for an IP binding")
	listener := fs.String("listener", "RDP-Tcp", "rds: listener name")
	probe := fs.String("probe", "", "host:port to check after the bind (default: this machine; required for java)")
	keystore := fs.String("keystore", "", "java: PKCS12 keystore file the server loads")
	alias := fs.String("alias", "", "java: key entry name the server config uses (needs keytool)")
	restart := fs.String("restart", "", "java: command that makes the server reload, run without a shell")
	keytool := fs.String("keytool", "keytool", "java: keytool binary, used only to name the alias")
	sshTo := fs.String("ssh", "", "nginx, haproxy: user@host[:port]")
	sshKey := fs.String("ssh-key", "", "nginx, haproxy: SSH private key file (no passphrase)")
	knownHosts := fs.String("known-hosts", "", "nginx, haproxy: known_hosts file (default ~/.ssh/known_hosts)")
	dir := fs.String("dir", "", "nginx, haproxy: remote directory for the certificate files")
	testCmd := fs.String("test", "", "nginx, haproxy: remote config test (default: nginx -t / haproxy -c -f /etc/haproxy/haproxy.cfg)")
	reload := fs.String("reload", "", "nginx, haproxy: remote reload command (default: systemctl reload <server>)")
	api := fs.String("api", "", "proxmox: host:8006")
	node := fs.String("node", "", "proxmox: node name")
	fingerprint := fs.String("fingerprint", "", "proxmox: SHA-256 fingerprint of the node's current API certificate")
	prevCert := fs.String("prev-cert", "", "proxmox: current custom certificate PEM, to roll back to")
	prevKey := fs.String("prev-key", "", "proxmox: its key PEM")
	uuid := fs.String("uuid", "", "opnsense: uuid of the certificate entry the web GUI uses")
	legacy := fs.Bool("legacy-pkcs12", false, "java: write 3DES PKCS12 for Java 8")
	sni := fs.String("sni", "", "iis, java: server name to send when checking (iis default: -host)")
	attempts := fs.Int("attempts", 10, "checks after the bind before rolling back")
	wait := fs.Duration("wait", 2*time.Second, "time between checks")
	asJSON := fs.Bool("json", false, "JSON output")
	if code, done := parseFlags(fs, args[1:], "deploy "+kind, deploySynopsis, deployHead, deployTail, stdout, stderr); done {
		return code
	}
	if *certPath == "" || *keyPath == "" || (kind == "iis" && *site == "") ||
		(kind == "java" && (*keystore == "" || *restart == "" || *probe == "")) ||
		(isRemote(kind) && (*sshTo == "" || *sshKey == "" || *dir == "")) ||
		(kind == "proxmox" && (*api == "" || *node == "" || *fingerprint == "")) ||
		(kind == "opnsense" && (*api == "" || *uuid == "" || *fingerprint == "")) {
		need := "-cert and -key"
		if kind == "iis" {
			need += " and -site"
		}
		if kind == "java" {
			need += ", -keystore, -restart and -probe"
		}
		if isRemote(kind) {
			need += ", -ssh, -ssh-key and -dir"
		}
		if kind == "proxmox" {
			need += ", -api, -node and -fingerprint"
		}
		if kind == "opnsense" {
			need += ", -api, -uuid and -fingerprint"
		}
		say(stderr, "boottop deploy %s: %s required\n\n%s\nRun \"boottop deploy %s --help\" for all flags.\n", kind, need, deploySynopsis, kind)
		return exitUsage
	}
	m, err := deploy.LoadPEM(*certPath, *keyPath)
	if err != nil {
		say(stderr, "boottop deploy %s: %v\n", kind, err)
		return 1 // nothing was changed: "failed with the service as before"
	}
	var t deploy.Target
	switch kind {
	case "iis":
		t = winconn.IIS{PS: ps, Site: *site, Port: *port, Host: *host, ProbeTo: *probe, ProbeSNI: *sni}
	case "rds":
		t = winconn.RDS{PS: ps, Listener: *listener, ProbeTo: *probe}
	case "proxmox":
		tok := os.Getenv(pveconn.TokenEnv)
		if tok == "" {
			say(stderr, "boottop deploy proxmox: set %s to the API token (user@realm!id=secret)\n", pveconn.TokenEnv)
			return 1
		}
		n := &pveconn.Node{API: *api, Name: *node, Token: tok, Fingerprint: *fingerprint, ProbeSNI: *sni}
		if (*prevCert == "") != (*prevKey == "") {
			say(stderr, "boottop deploy proxmox: give both -prev-cert and -prev-key, or neither\n")
			return exitUsage
		}
		if *prevCert != "" {
			pm, perr := deploy.LoadPEM(*prevCert, *prevKey)
			if perr != nil {
				say(stderr, "boottop deploy proxmox: previous certificate: %v\n", perr)
				return 1
			}
			n.Prev = pm
		}
		t = n
	case "opnsense":
		key, secret := os.Getenv(opnconn.KeyEnv), os.Getenv(opnconn.SecretEnv)
		if key == "" || secret == "" {
			say(stderr, "boottop deploy opnsense: set %s and %s\n", opnconn.KeyEnv, opnconn.SecretEnv)
			return 1
		}
		t = &opnconn.Firewall{API: *api, Key: key, Secret: secret, UUID: *uuid, Fingerprint: *fingerprint, ProbeSNI: *sni}
	case "nginx", "haproxy":
		var err error
		t, err = remoteTarget(kind, *sshTo, *sshKey, *knownHosts, *dir, *testCmd, *reload, *probe, *sni)
		if err != nil {
			say(stderr, "boottop deploy %s: %v\n", kind, err)
			return exitUsage
		}
	default:
		pass := os.Getenv(javaconn.StorePassEnv)
		if pass == "" {
			say(stderr, "boottop deploy java: set %s to the keystore password\n", javaconn.StorePassEnv)
			return 1
		}
		restartArgv, serr := splitArgs(*restart)
		if serr != nil {
			say(stderr, "boottop deploy java: -restart: %v\n", serr)
			return exitUsage
		}
		t = &javaconn.Keystore{Path: *keystore, Alias: *alias, Pass: pass, Restart: restartArgv,
			Keytool: *keytool, Legacy: *legacy, ProbeTo: *probe, ProbeSNI: *sni}
	}
	r := deploy.Deploy(context.Background(), t, m, deploy.Options{Attempts: *attempts, Wait: *wait})
	var werr error
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		werr = enc.Encode(r)
	} else {
		werr = printReport(stdout, r)
	}
	if werr != nil {
		// The deploy already happened; its exit code below stays the truth.
		say(stderr, "boottop deploy %s: writing the report: %v\n", kind, werr)
	}
	switch {
	case r.Deployed:
		return 0
	case r.RolledBack, !r.Changed:
		return 1
	}
	return 2
}

func printReport(w io.Writer, r deploy.Report) error {
	var err error
	p := func(format string, a ...any) {
		if err == nil {
			_, err = fmt.Fprintf(w, format, a...)
		}
	}
	p("%s\n", r.Target)
	if r.Previous != "" {
		p("  was     %s\n", r.Previous)
	}
	p("  new     %s\n", r.New)
	for _, s := range r.Steps {
		mark := "ok  "
		if !s.OK {
			mark = "FAIL"
		}
		p("  %s    %s", mark, s.Name)
		if s.Note != "" {
			p(": %s", s.Note)
		}
		p("\n")
	}
	switch {
	case r.Deployed:
		p("  result  DEPLOYED, live service serves the new certificate\n")
	case r.RolledBack:
		p("  result  FAILED, rolled back, previous certificate is served again\n")
	case !r.Changed:
		p("  result  FAILED before any change, the service is as it was\n")
	default:
		p("  result  FAILED, NOT rolled back: check this service now\n")
	}
	return err
}

var kinds = []string{"iis", "rds", "java", "nginx", "haproxy", "proxmox", "opnsense"}

func isKind(k string) bool {
	for _, x := range kinds {
		if x == k {
			return true
		}
	}
	return false
}

func isRemote(k string) bool { return k == "nginx" || k == "haproxy" }

func remoteTarget(kind, sshTo, key, known, dir, testCmd, reload, probe, sni string) (deploy.Target, error) {
	user, host, ok := strings.Cut(sshTo, "@")
	if !ok || user == "" || host == "" {
		return nil, fmt.Errorf("-ssh must look like user@host or user@host:port, got %q", sshTo)
	}
	h, port, err := net.SplitHostPort(host)
	if err != nil {
		h, port = host, "22"
	}
	if known == "" {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return nil, herr
		}
		known = filepath.Join(home, ".ssh", "known_hosts")
	}
	k := sshconn.Nginx
	if kind == "haproxy" {
		k = sshconn.HAProxy
		if testCmd == "" {
			testCmd = "haproxy -c -f /etc/haproxy/haproxy.cfg"
		}
	} else if testCmd == "" {
		testCmd = "nginx -t"
	}
	if reload == "" {
		reload = "systemctl reload " + kind
	}
	if probe == "" {
		probe = net.JoinHostPort(h, "443")
	}
	if sni == "" && net.ParseIP(h) == nil {
		sni = h
	}
	return &sshconn.Target{Kind: k, Host: h, Dir: dir, TestCmd: testCmd, Reload: reload, ProbeTo: probe, ProbeSNI: sni,
		R: sshconn.SSH{Addr: net.JoinHostPort(h, port), User: user, KeyFile: key, KnownHosts: known}}, nil
}

// splitArgs splits a command line into arguments the way a shell would for
// quotes and backslash-free text: spaces separate, '...' and "..." group.
// Nothing is expanded or executed; unbalanced quotes are an error.
func splitArgs(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	inWord := false
	var q rune
	for _, r := range s {
		switch {
		case q != 0:
			if r == q {
				q = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			q, inWord = r, true
		case r == ' ' || r == '\t':
			if inWord {
				out = append(out, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if q != 0 {
		return nil, fmt.Errorf("unbalanced %c quote", q)
	}
	if inWord {
		out = append(out, cur.String())
	}
	return out, nil
}
