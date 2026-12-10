package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/natikchhabra/boottop/internal/deploy"
	"github.com/natikchhabra/boottop/internal/winconn"
)

const deploySynopsis = `Usage:
  boottop deploy iis -cert fullchain.pem -key privkey.pem -site "Default Web Site" [-port 443] [-host name]
  boottop deploy rds -cert fullchain.pem -key privkey.pem [-listener RDP-Tcp]
`

const deployIntro = `Run it on the Windows server itself, as an administrator. The old certificate
stays in the store; if the live service does not serve the new one, the old
binding is restored and checked.
`

const deployHead = `boottop deploy: put a certificate on a service, prove it is served, roll back if not

` + deploySynopsis + `
` + deployIntro

const deployTail = `Examples:
  boottop deploy iis -cert fullchain.pem -key privkey.pem -site "Default Web Site"
  boottop deploy iis -cert fullchain.pem -key privkey.pem -site shop -port 8443 -host shop.example.com
  boottop deploy rds -cert fullchain.pem -key privkey.pem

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
Run "boottop deploy iis --help" or "boottop deploy rds --help" for the flags.

` + deployTail

func runDeploy(args []string, stdout, stderr io.Writer, ps winconn.PowerShell) int {
	if len(args) > 0 {
		switch args[0] {
		case "-h", "-help", "--help", "help":
			say(stdout, "%s", deployOverview)
			return exitOK
		}
	}
	if len(args) == 0 || (args[0] != "iis" && args[0] != "rds") {
		msg := "boottop deploy: say what to deploy to: iis or rds"
		if len(args) > 0 {
			msg = fmt.Sprintf("boottop deploy: unknown target %q", args[0])
			if s := nearest(args[0], []string{"iis", "rds"}); s != "" {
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
	probe := fs.String("probe", "", "host:port to check after the bind (default: this machine)")
	sni := fs.String("sni", "", "iis: server name to send when checking (default: -host)")
	attempts := fs.Int("attempts", 10, "checks after the bind before rolling back")
	wait := fs.Duration("wait", 2*time.Second, "time between checks")
	asJSON := fs.Bool("json", false, "JSON output")
	if code, done := parseFlags(fs, args[1:], "deploy "+kind, deploySynopsis, deployHead, deployTail, stdout, stderr); done {
		return code
	}
	if *certPath == "" || *keyPath == "" || (kind == "iis" && *site == "") {
		need := "-cert and -key"
		if kind == "iis" {
			need += " and -site"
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
	if kind == "iis" {
		t = winconn.IIS{PS: ps, Site: *site, Port: *port, Host: *host, ProbeTo: *probe, ProbeSNI: *sni}
	} else {
		t = winconn.RDS{PS: ps, Listener: *listener, ProbeTo: *probe}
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
