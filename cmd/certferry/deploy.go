package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/natikchhabra/certferry/internal/deploy"
	"github.com/natikchhabra/certferry/internal/winconn"
)

const deployUsage = `certferry deploy: put a certificate on a service, prove it is served, roll back if not

Usage:
  certferry deploy iis -cert fullchain.pem -key privkey.pem -site "Default Web Site" [-port 443] [-host name]
  certferry deploy rds -cert fullchain.pem -key privkey.pem [-listener RDP-Tcp]

Run it on the Windows server itself, as an administrator. The old certificate
stays in the store; if the live service does not serve the new one, the old
binding is restored and checked.

Exit code: 0 deployed, 1 failed with the service as before, 2 failed and NOT rolled back.

Flags:
`

func runDeploy(args []string, stdout, stderr io.Writer, ps winconn.PowerShell) int {
	if len(args) == 0 || (args[0] != "iis" && args[0] != "rds") {
		fmt.Fprint(stderr, deployUsage)
		return 64
	}
	kind := args[0]
	fs := flag.NewFlagSet("deploy "+kind, flag.ContinueOnError)
	fs.SetOutput(stderr)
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
	fs.Usage = func() { fmt.Fprint(stderr, deployUsage); fs.PrintDefaults() }
	if err := fs.Parse(args[1:]); err != nil {
		return 64
	}
	if *certPath == "" || *keyPath == "" || (kind == "iis" && *site == "") {
		fs.Usage()
		return 64
	}
	m, err := deploy.LoadPEM(*certPath, *keyPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	var t deploy.Target
	if kind == "iis" {
		t = winconn.IIS{PS: ps, Site: *site, Port: *port, Host: *host, ProbeTo: *probe, ProbeSNI: *sni}
	} else {
		t = winconn.RDS{PS: ps, Listener: *listener, ProbeTo: *probe}
	}
	r := deploy.Deploy(context.Background(), t, m, deploy.Options{Attempts: *attempts, Wait: *wait})
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(r)
	} else {
		printReport(stdout, r)
	}
	switch {
	case r.Deployed:
		return 0
	case r.RolledBack, !r.Changed:
		return 1
	}
	return 2
}

func printReport(w io.Writer, r deploy.Report) {
	fmt.Fprintf(w, "%s\n", r.Target)
	if r.Previous != "" {
		fmt.Fprintf(w, "  was     %s\n", r.Previous)
	}
	fmt.Fprintf(w, "  new     %s\n", r.New)
	for _, s := range r.Steps {
		mark := "ok  "
		if !s.OK {
			mark = "FAIL"
		}
		fmt.Fprintf(w, "  %s    %s", mark, s.Name)
		if s.Note != "" {
			fmt.Fprintf(w, ": %s", s.Note)
		}
		fmt.Fprintln(w)
	}
	switch {
	case r.Deployed:
		fmt.Fprintln(w, "  result  DEPLOYED, live service serves the new certificate")
	case r.RolledBack:
		fmt.Fprintln(w, "  result  FAILED, rolled back, previous certificate is served again")
	case !r.Changed:
		fmt.Fprintln(w, "  result  FAILED before any change, the service is as it was")
	default:
		fmt.Fprintln(w, "  result  FAILED, NOT rolled back: check this service now")
	}
}
