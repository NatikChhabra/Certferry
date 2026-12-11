package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/natikchhabra/boottop/internal/winconn"
)

func exec(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = execute(args, strings.NewReader(""), &out, &errb, winconn.Local{})
	return code, out.String(), errb.String()
}

// Help that was asked for is a success: stdout, exit 0, nothing on stderr.
func TestHelpExitsZeroOnStdout(t *testing.T) {
	for _, args := range [][]string{
		{"--help"}, {"-h"}, {"help"},
		{"check", "--help"}, {"check", "-h"}, {"check", "127.0.0.1:1", "-help"}, {"help", "check"},
		{"deploy", "--help"}, {"deploy", "iis", "--help"}, {"deploy", "rds", "-h"}, {"help", "deploy"},
	} {
		code, out, errs := exec(args...)
		if code != 0 || out == "" || errs != "" {
			t.Errorf("%v: code %d, stdout %d bytes, stderr %q", args, code, len(out), errs)
		}
	}
}

// No help screen may contain a heading with nothing under it.
func TestHelpHasNoEmptySections(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"check", "--help"}, {"deploy", "--help"}, {"deploy", "iis", "--help"}} {
		_, out, _ := exec(args...)
		lines := strings.Split(out, "\n")
		for i, l := range lines {
			if !strings.HasSuffix(l, ":") || strings.HasPrefix(l, " ") {
				continue
			}
			next := ""
			if i+1 < len(lines) {
				next = lines[i+1]
			}
			if strings.TrimSpace(next) == "" {
				t.Errorf("%v: section %q is empty", args, l)
			}
		}
	}
}

func TestTopHelpListsCommandsExamplesAndExitCodes(t *testing.T) {
	_, out, _ := exec("--help")
	for _, want := range []string{"check ", "deploy ", "version ", "Examples:", "boottop check -f hosts.txt", "Exit codes:", "64"} {
		if !strings.Contains(out, want) {
			t.Errorf("top help lacks %q", want)
		}
	}
}

func TestCheckHelpListsEveryFlag(t *testing.T) {
	_, out, _ := exec("check", "--help")
	for _, f := range []string{"-f ", "-pem ", "-name ", "-json", "-workers ", "-timeout ", "-no-proxy"} {
		if !strings.Contains(out, f) {
			t.Errorf("check help lacks flag %q", f)
		}
	}
	if strings.Contains(out, "Flags:\n\n") {
		t.Error("empty Flags block")
	}
}

func TestUnknownCommandSuggestsNearest(t *testing.T) {
	code, out, errs := exec("chek")
	if code != exitUsage || out != "" || !strings.Contains(errs, `did you mean "check"`) {
		t.Fatalf("code %d out %q err %q", code, out, errs)
	}
	code, _, errs = exec("nosuch")
	if code != exitUsage || strings.Contains(errs, "did you mean") || !strings.Contains(errs, "boottop --help") {
		t.Fatalf("code %d err %q", code, errs)
	}
}

func TestNoArgsIsUsageError(t *testing.T) {
	code, out, errs := exec()
	if code != exitUsage || out != "" || !strings.Contains(errs, "Commands:") {
		t.Fatalf("code %d out %q err %q", code, out, errs)
	}
}

func TestUnknownFlagSuggestsNearestAndShowsUsage(t *testing.T) {
	code, out, errs := exec("check", "-jsn", "example.com")
	if code != exitUsage || out != "" {
		t.Fatalf("code %d out %q", code, out)
	}
	for _, want := range []string{"not defined: -jsn", "did you mean -json?", "boottop check [flags] host", "boottop check --help"} {
		if !strings.Contains(errs, want) {
			t.Errorf("stderr lacks %q: %s", want, errs)
		}
	}
	code, _, errs = exec("check", "-timeout", "soon", "example.com")
	if code != exitUsage || !strings.Contains(errs, "timeout") {
		t.Fatalf("bad value: code %d err %q", code, errs)
	}
}

func TestDeployUsageErrors(t *testing.T) {
	code, _, errs := exec("deploy", "iiss")
	if code != exitUsage || !strings.Contains(errs, `did you mean "iis"`) {
		t.Fatalf("code %d err %q", code, errs)
	}
	code, _, errs = exec("deploy", "iis", "-cert", "a.pem", "-key", "k.pem")
	if code != exitUsage || !strings.Contains(errs, "-site") {
		t.Fatalf("missing site: code %d err %q", code, errs)
	}
	code, _, errs = exec("deploy", "rds", "-bogus")
	if code != exitUsage || !strings.Contains(errs, "not defined: -bogus") {
		t.Fatalf("code %d err %q", code, errs)
	}
}

func TestVersionPrintsAllThreeFields(t *testing.T) {
	oldV, oldC, oldD := version, commit, date
	t.Cleanup(func() { version, commit, date = oldV, oldC, oldD })
	version, commit, date = "v1.2.3", "abc1234", "2026-12-10"
	for _, args := range [][]string{{"version"}, {"--version"}} {
		code, out, errs := exec(args...)
		if code != 0 || errs != "" || out != "boottop v1.2.3 (commit abc1234, built 2026-12-10)\n" {
			t.Errorf("%v: code %d out %q err %q", args, code, out, errs)
		}
	}
}

// The exit-code contract of check stays 0 / 1 / 2: an unreachable host is 1.
func TestCheckExitCodeContractUnchanged(t *testing.T) {
	code, _, _ := exec("check", "-timeout", "1s", "127.0.0.1:1")
	if code != 1 {
		t.Fatalf("unreachable host: want 1, got %d", code)
	}
}

// A certificate file that cannot be read fails before any change, which is
// exit 1 in the documented contract ("failed with the service as before").
func TestDeployUnreadableCertIsExit1(t *testing.T) {
	code, _, errs := exec("deploy", "iis", "-cert", "/nonexistent/c.pem", "-key", "/nonexistent/k.pem", "-site", "x")
	if code != 1 || !strings.Contains(errs, "boottop deploy iis:") {
		t.Fatalf("code %d err %q", code, errs)
	}
}

func TestSplitArgs(t *testing.T) {
	got, err := splitArgs(`powershell -Command "Restart-Service Tomcat10" 'a b'  c`)
	want := []string{"powershell", "-Command", "Restart-Service Tomcat10", "a b", "c"}
	if err != nil || strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := splitArgs(`a "b`); err == nil {
		t.Fatal("unbalanced quote accepted")
	}
	if g, _ := splitArgs(`  `); len(g) != 0 {
		t.Fatalf("%q", g)
	}
}
