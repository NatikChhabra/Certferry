package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/natikchhabra/boottop/internal/deploy"
	"github.com/natikchhabra/boottop/internal/javaconn"
	"github.com/natikchhabra/boottop/internal/winconn"
)

const deploySynopsis = `Usage:
  boottop deploy iis -cert fullchain.pem -key privkey.pem -site "Default Web Site" [-port 443] [-host name]
  boottop deploy rds -cert fullchain.pem -key privkey.pem [-listener RDP-Tcp]
  boottop deploy java -cert fullchain.pem -key privkey.pem -keystore keystore.p12 -restart "systemctl restart tomcat" -probe host:8443 [-alias tomcat]
`

const deployIntro = `Run it on the server itself: as an administrator for iis and rds, as a user that
can write the keystore and restart the service for java. The old certificate
stays available; if the live service does not serve the new one, the old
binding is restored and checked.

java: the keystore password comes from the environment variable BOOTTOP_STORE_PASS,
never a flag. The keystore must be PKCS12 with one key entry. The new keystore is
written next to the old one as <keystore>.boottop-<thumbprint>; the old one is kept.
-restart is run directly, not through a shell.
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
Run "boottop deploy iis --help", "... rds --help" or "... java --help" for the flags.

` + deployTail

func runDeploy(args []string, stdout, stderr io.Writer, ps winconn.PowerShell) int {
	if len(args) > 0 {
		switch args[0] {
		case "-h", "-help", "--help", "help":
			say(stdout, "%s", deployOverview)
			return exitOK
		}
	}
	if len(args) == 0 || (args[0] != "iis" && args[0] != "rds" && args[0] != "java") {
		msg := "boottop deploy: say what to deploy to: iis, rds or java"
		if len(args) > 0 {
			msg = fmt.Sprintf("boottop deploy: unknown target %q", args[0])
			if s := nearest(args[0], []string{"iis", "rds", "java"}); s != "" {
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
	legacy := fs.Bool("legacy-pkcs12", false, "java: write 3DES PKCS12 for Java 8")
	sni := fs.String("sni", "", "iis, java: server name to send when checking (iis default: -host)")
	attempts := fs.Int("attempts", 10, "checks after the bind before rolling back")
	wait := fs.Duration("wait", 2*time.Second, "time between checks")
	asJSON := fs.Bool("json", false, "JSON output")
	if code, done := parseFlags(fs, args[1:], "deploy "+kind, deploySynopsis, deployHead, deployTail, stdout, stderr); done {
		return code
	}
	if *certPath == "" || *keyPath == "" || (kind == "iis" && *site == "") ||
		(kind == "java" && (*keystore == "" || *restart == "" || *probe == "")) {
		need := "-cert and -key"
		if kind == "iis" {
			need += " and -site"
		}
		if kind == "java" {
			need += ", -keystore, -restart and -probe"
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
	default:
		pass := os.Getenv(javaconn.StorePassEnv)
		if pass == "" {
			say(stderr, "boottop deploy java: set %s to the keystore password\n", javaconn.StorePassEnv)
			return 1
		}
		t = &javaconn.Keystore{Path: *keystore, Alias: *alias, Pass: pass, Restart: strings.Fields(*restart),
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
