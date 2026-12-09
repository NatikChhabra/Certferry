package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestReadTargets(t *testing.T) {
	in := strings.NewReader("# fleet\nrds.client-a.example\n\n  mail.client-b.example:443  # exchange\n")
	got, err := readTargets("-", in)
	if err != nil || len(got) != 2 || got[0] != "rds.client-a.example" || got[1] != "mail.client-b.example:443" {
		t.Fatalf("got %v %v", got, err)
	}
}

func TestRunNoTargets(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run(nil, strings.NewReader(""), &out, &errb); code != 64 {
		t.Fatalf("want usage exit 64, got %d", code)
	}
	if !strings.Contains(errb.String(), "certferry check") {
		t.Fatal("usage should print")
	}
}

func TestRunUnreachableJSON(t *testing.T) {
	var out, errb bytes.Buffer
	code := run([]string{"-json", "-timeout", "2s", "127.0.0.1:1"}, nil, &out, &errb)
	if code != 1 || !strings.Contains(out.String(), `"error"`) {
		t.Fatalf("code %d out %s err %s", code, out.String(), errb.String())
	}
}

func TestRunFlagsAfterHosts(t *testing.T) {
	var out, errb bytes.Buffer
	code := run([]string{"127.0.0.1:1", "-json", "-timeout", "1s", "127.0.0.1:2"}, nil, &out, &errb)
	if code != 1 || !strings.HasPrefix(strings.TrimSpace(out.String()), "{") || strings.Count(out.String(), `"target"`) != 2 {
		t.Fatalf("code %d out %s", code, out.String())
	}
}
