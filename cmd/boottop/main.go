// boottop: certificate deployment for machines that cannot renew themselves.
// This build ships the free deadline checker (`boottop check`) and the
// Windows deploy command (`boottop deploy`).
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/natikchhabra/boottop/internal/check"
	"github.com/natikchhabra/boottop/internal/winconn"
)

// Exit codes shared by every command. check adds 1 (needs action or could
// not be checked) and 2 (breaks); deploy adds 1 and 2 as listed in its help.
const (
	exitOK    = 0
	exitUsage = 64 // bad command, flag or missing argument; documented in --help and the README
)

const topHelp = `boottop: find certificates that break at the 2027 and 2029 changes, and deploy new ones on Windows and Java servers

Usage:
  boottop <command> [flags]

Commands:
  check     list which hosts or PEM files break or need action, and when
  deploy    put a certificate on IIS, RDS, a Java keystore, nginx, HAProxy, Proxmox or OPNsense, prove it is served, roll back if not
  version   print version, commit and build date

Examples:
  boottop check example.com mail.example.com:443
  boottop check -f hosts.txt
  boottop check -json -f hosts.txt > report.json
  boottop deploy iis -cert fullchain.pem -key privkey.pem -site "Default Web Site"

Exit codes:
  0   ok, or help or version was asked for
  1   check: something needs action or could not be checked
      deploy: failed, the service is as before
  2   check: something breaks
      deploy: failed and NOT rolled back
  64  usage error: unknown command or flag, or a missing argument

Run "boottop <command> --help" for the flags of one command.
`

const checkSynopsis = `Usage:
  boottop check [flags] host[:port] ...
  boottop check [flags] -f hosts.txt
  boottop check [flags] -pem cert.pem [-name host]
`

const checkHead = `boottop check: which of your certificates break at the 2027 and 2029 changes

` + checkSynopsis + `
Checks, per host:
  - Chrome stops trusting chains with an ECDSA P-256 CA key on 2027-03-15
  - public certs are capped at 100 days from 2027-03-15 (more renewals)
  - public certs are capped at 47 days from 2029-03-15 (hand renewal stops working)
  - expired or expiring within 30 days
`

const checkTail = `Flags may come before or after the hosts, with one or two dashes.

Examples:
  boottop check example.com mail.example.com:443
  boottop check -f hosts.txt
  boottop check -json -f hosts.txt > report.json
  boottop check -pem exported-cert.pem -name rds.example.local

Exit codes:
  0   all fine
  1   something needs action or could not be checked
  2   something breaks
  64  usage error
`

// Set at build time: -ldflags "-X main.version=v0.1.0 -X main.commit=abc1234 -X main.date=2026-12-10".
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	os.Exit(execute(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, winconn.Local{}))
}

// say writes talk for the person at the terminal. A failed write to stdout or
// stderr has nowhere left to be reported, so the error is dropped on purpose.
func say(w io.Writer, format string, a ...any) {
	_, _ = fmt.Fprintf(w, format, a...)
}

// execute is the whole CLI without the process: args exclude the program name.
func execute(args []string, stdin io.Reader, stdout, stderr io.Writer, ps winconn.PowerShell) int {
	if len(args) == 0 {
		say(stderr, "%s", topHelp)
		return exitUsage
	}
	switch args[0] {
	case "-h", "-help", "--help":
		say(stdout, "%s", topHelp)
		return exitOK
	case "help":
		if len(args) > 1 {
			return execute(append([]string{args[1]}, "--help"), stdin, stdout, stderr, ps)
		}
		say(stdout, "%s", topHelp)
		return exitOK
	case "version", "-version", "--version":
		say(stdout, "%s\n", versionLine())
		return exitOK
	case "check":
		return run(args[1:], stdin, stdout, stderr)
	case "deploy":
		return runDeploy(args[1:], stdout, stderr, ps)
	}
	msg := fmt.Sprintf("boottop: unknown command %q", args[0])
	if s := nearest(args[0], []string{"check", "deploy", "version", "help"}); s != "" {
		msg += fmt.Sprintf(", did you mean %q?", s)
	}
	say(stderr, "%s\n\nUsage:\n  boottop <command> [flags]\n\nCommands: check, deploy, version\nRun \"boottop --help\" for examples and exit codes.\n", msg)
	return exitUsage
}

func versionLine() string {
	v, c, d := buildInfo()
	return fmt.Sprintf("boottop %s (commit %s, built %s)", v, c, d)
}

// nearest returns the candidate closest to word, or "" when none is close.
func nearest(word string, candidates []string) string {
	word = strings.TrimLeft(word, "-")
	best, bestD := "", 3
	for _, c := range candidates {
		d := editDistance(word, c)
		if strings.HasPrefix(c, word) && word != "" {
			d = 1
		}
		if d < bestD {
			best, bestD = c, d
		}
	}
	return best
}

func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// parseFlags runs fs.Parse and turns its outcome into an exit code. done is
// true when the caller must return code now: help was asked for (stdout, 0)
// or the flags were wrong (stderr, with the nearest valid flag, 64).
func parseFlags(fs *flag.FlagSet, args []string, name, synopsis, head, tail string, stdout, stderr io.Writer) (code int, done bool) {
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	err := fs.Parse(args)
	if err == nil {
		return 0, false
	}
	if errors.Is(err, flag.ErrHelp) {
		printHelp(stdout, fs, head, tail)
		return exitOK, true
	}
	msg := fmt.Sprintf("boottop %s: %v", name, err)
	if bad, ok := strings.CutPrefix(err.Error(), "flag provided but not defined: "); ok {
		var names []string
		fs.VisitAll(func(f *flag.Flag) { names = append(names, f.Name) })
		if s := nearest(bad, names); s != "" {
			msg += fmt.Sprintf(", did you mean -%s?", s)
		}
	}
	say(stderr, "%s\n\n%s\nRun \"boottop %s --help\" for all flags.\n", msg, synopsis, name)
	return exitUsage, true
}

// printHelp writes head, the flag list (only when there are flags), then tail.
func printHelp(w io.Writer, fs *flag.FlagSet, head, tail string) {
	say(w, "%s", head)
	hasFlags := false
	fs.VisitAll(func(*flag.Flag) { hasFlags = true })
	if hasFlags {
		say(w, "\nFlags:\n")
		fs.SetOutput(w)
		fs.PrintDefaults()
		fs.SetOutput(io.Discard)
	}
	say(w, "\n%s", tail)
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	file := fs.String("f", "", "file with one host per line (- for stdin); # starts a comment")
	pemPath := fs.String("pem", "", "check a PEM file instead of a live host")
	pemName := fs.String("name", "", "with -pem: host name to verify against")
	asJSON := fs.Bool("json", false, "JSON output")
	workers := fs.Int("workers", 8, "hosts checked at once")
	timeout := fs.Duration("timeout", 10*time.Second, "per host timeout")
	noProxy := fs.Bool("no-proxy", false, "ignore HTTPS_PROXY and connect directly")
	// Go's flag package stops at the first host; keep parsing so
	// "boottop check host -json" works too.
	var hosts []string
	for {
		if code, done := parseFlags(fs, args, "check", checkSynopsis, checkHead, checkTail, stdout, stderr); done {
			return code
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
				say(stderr, "boottop check: %v\n", err)
				return exitUsage
			}
			targets = append(targets, more...)
		}
		if len(targets) == 0 {
			say(stderr, "boottop check: no host given\n\n%s\nRun \"boottop check --help\" for all flags.\n", checkSynopsis)
			return exitUsage
		}
		results = check.CheckAll(context.Background(), targets, *workers, o)
	}

	var werr error
	if *asJSON {
		werr = check.WriteJSON(stdout, results)
	} else {
		werr = check.WriteText(stdout, results)
	}
	if werr != nil {
		say(stderr, "boottop check: writing the report: %v\n", werr)
		return 1
	}
	return check.ExitCode(results)
}

func readTargets(path string, stdin io.Reader) ([]string, error) {
	r := stdin
	if path != "-" {
		f, err := os.Open(path) // #nosec G304 -- the operator names the hosts file
		if err != nil {
			return nil, err
		}
		// Read-only file: a Close error cannot lose data, and the scan error is returned below.
		defer func() { _ = f.Close() }()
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
