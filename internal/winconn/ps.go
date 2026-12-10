// Package winconn holds the Windows connectors (IIS, RDS). They drive
// PowerShell on the same machine. Parameters and key material go in as JSON
// on stdin, never in the command line, so nothing leaks into process lists
// or event logs and names with quotes cannot inject script.
package winconn

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"unicode/utf16"
)

// PowerShell runs a script with a JSON object on stdin and returns the last
// non-empty stdout line, which scripts use for their JSON answer.
type PowerShell interface {
	Run(ctx context.Context, script string, input any) (string, error)
}

// Local runs Windows PowerShell 5.1 on this machine, hidden.
type Local struct{}

func (Local) Run(ctx context.Context, script string, input any) (string, error) {
	if runtime.GOOS != "windows" {
		return "", errors.New("this connector runs on Windows only")
	}
	in, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, "powershell.exe", // #nosec G204 -- fixed program and flags; the script is embedded and user data goes over stdin as JSON
		"-NoProfile", "-NonInteractive",
		"-ExecutionPolicy", "Bypass", "-EncodedCommand", encode(prelude+script))
	hide(cmd)
	cmd.Stdin = bytes.NewReader(asciiJSON(in))
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		return "", fmt.Errorf("powershell: %v: %s", err, firstLines(msg, 6))
	}
	return lastLine(out.String()), nil
}

// prelude: stop on any error, read the JSON input, print errors plainly.
const prelude = `$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
trap { [Console]::Error.WriteLine($_.Exception.Message); exit 1 }
$in = [Console]::In.ReadToEnd() | ConvertFrom-Json
# The Cert: drive is not always loaded under -EncodedCommand; use the store API.
function Find-MachineCert([string]$thumb, [string]$store = 'My') {
  $s = [Security.Cryptography.X509Certificates.X509Store]::new($store, 'LocalMachine')
  $s.Open('ReadOnly')
  try { $r = $s.Certificates.Find('FindByThumbprint', $thumb, $false) } finally { $s.Close() }
  if ($r.Count -gt 0) { return $r[0] }
  return $null
}
`

// asciiJSON escapes non-ASCII as \uXXXX: PowerShell reads stdin in the OEM
// code page, which would mangle UTF-8 site names.
func asciiJSON(b []byte) []byte {
	var out bytes.Buffer
	for _, r := range string(b) {
		if r < 0x80 {
			out.WriteRune(r)
			continue
		}
		for _, u := range utf16.Encode([]rune{r}) {
			fmt.Fprintf(&out, "\\u%04x", u)
		}
	}
	return out.Bytes()
}

func encode(s string) string {
	u := utf16.Encode([]rune(s))
	b := make([]byte, len(u)*2)
	for i, r := range u {
		b[2*i], b[2*i+1] = byte(r), byte(r>>8) // #nosec G115 -- UTF-16 code unit split into two bytes on purpose
	}
	return base64.StdEncoding.EncodeToString(b)
}

func lastLine(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r", ""), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(lines[i]); t != "" {
			return t
		}
	}
	return ""
}

func firstLines(s string, n int) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r", ""), "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, " | ")
}

// thumbAnswer is what bind/current scripts print.
type thumbAnswer struct {
	Thumbprint string `json:"thumbprint"`
}

func parseThumb(s string) (string, error) {
	var a thumbAnswer
	if err := json.Unmarshal([]byte(s), &a); err != nil {
		return "", fmt.Errorf("unexpected PowerShell output %q", s)
	}
	return strings.ToUpper(strings.TrimSpace(a.Thumbprint)), nil
}
