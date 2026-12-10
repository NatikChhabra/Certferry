// certferry: certificate deployment for machines that cannot renew themselves.
// This build ships only the free deadline checker: `certferry check`.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/natikchhabra/certferry/internal/check"
	"github.com/natikchhabra/certferry/internal/winconn"
)

const usage = `certferry check: which of your certificates break at the 2027 and 2029 changes

Usage:
  certferry check [flags] host[:port] ...
  certferry check [flags] -f hosts.txt
  certferry check [flags] -pem cert.pem [-name host]

Checks, per host:
  - Chrome stops trusting chains with an ECDSA P-256 CA key on 2027-03-15
  - public certs are capped at 100 days from 2027-03-15 (more renewals)
  - public certs are capped at 47 days from 2029-03-15 (hand renewal stops working)
  - expired or expiring within 30 days

Exit code: 2 if anything breaks, 1 if anything needs action or could not be
checked, 0 if all fine.

Flags:
`

func main() {
	if len(os.Args) >= 2 {
		switch os.Args[1] {
		case "check":
			os.Exit(run(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
		case "deploy":
			os.Exit(runDeploy(os.Args[2:], os.Stdout, os.Stderr, winconn.Local{}))
		}
	}
	fmt.Fprint(os.Stderr, usage+"\n"+deployUsage)
	os.Exit(64)
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	file := fs.String("f", "", "file with one host per line (- for stdin); # starts a comment")
	pemPath := fs.String("pem", "", "check a PEM file instead of a live host")
	pemName := fs.String("name", "", "with -pem: host name to verify against")
	asJSON := fs.Bool("json", false, "JSON output")
	workers := fs.Int("workers", 8, "hosts checked at once")
	timeout := fs.Duration("timeout", 10*time.Second, "per host timeout")
	noProxy := fs.Bool("no-proxy", false, "ignore HTTPS_PROXY and connect directly")
	fs.Usage = func() { fmt.Fprint(stderr, usage); fs.PrintDefaults() }
	// Go's flag package stops at the first host; keep parsing so
	// "certferry check host -json" works too.
	var hosts []string
	for {
		if err := fs.Parse(args); err != nil {
			return 64
		}
		if fs.NArg() == 0 {
			break
		}
		hosts = append(hosts, fs.Arg(0))
		args = fs.Args()[1:]
	}

	o := check.Options{Timeout: *timeout}
	if !*noProxy {
		o.Dial = check.ProxyDialer()
	}
	var results []check.Result
	if *pemPath != "" {
		results = []check.Result{check.CheckPEM(*pemPath, *pemName, o)}
	} else {
		targets := hosts
		if *file != "" {
			more, err := readTargets(*file, stdin)
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 64
			}
			targets = append(targets, more...)
		}
		if len(targets) == 0 {
			fs.Usage()
			return 64
		}
		results = check.CheckAll(context.Background(), targets, *workers, o)
	}

	if *asJSON {
		if err := check.WriteJSON(stdout, results); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	} else {
		check.WriteText(stdout, results)
	}
	return check.ExitCode(results)
}

func readTargets(path string, stdin io.Reader) ([]string, error) {
	var r io.Reader = stdin
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		r = f
	}
	var out []string
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out, sc.Err()
}
