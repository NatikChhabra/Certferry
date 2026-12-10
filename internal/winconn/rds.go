package winconn

import (
	"context"
	"fmt"

	"github.com/natikchhabra/certferry/internal/deploy"
)

// RDS sets the certificate of the Remote Desktop listener (Session Host or
// any machine with RDP on). Gateway, Web Access and Broker roles come later.
type RDS struct {
	PS       PowerShell
	Listener string // WMI TerminalName, default "RDP-Tcp"
	ProbeTo  string // default 127.0.0.1:3389
}

const rdsScript = `
$ts = Get-CimInstance -Namespace root/cimv2/TerminalServices -ClassName Win32_TSGeneralSetting -Filter ("TerminalName='" + ($in.listener -replace "'", "''") + "'")
if (-not $ts) { throw "RDP listener '$($in.listener)' not found" }
if ($in.mode -eq 'bind') {
  if (-not (Test-Path ("Cert:\LocalMachine\My\" + $in.thumbprint))) { throw "certificate $($in.thumbprint) is not in LocalMachine\My" }
  Set-CimInstance -InputObject $ts -Property @{ SSLCertificateSHA1Hash = $in.thumbprint }
  $ts = Get-CimInstance -Namespace root/cimv2/TerminalServices -ClassName Win32_TSGeneralSetting -Filter ("TerminalName='" + ($in.listener -replace "'", "''") + "'")
}
@{ thumbprint = [string]$ts.SSLCertificateSHA1Hash } | ConvertTo-Json -Compress
`

type rdsInput struct {
	Mode       string `json:"mode"`
	Listener   string `json:"listener"`
	Thumbprint string `json:"thumbprint,omitempty"`
}

func (t RDS) listener() string {
	if t.Listener == "" {
		return "RDP-Tcp"
	}
	return t.Listener
}

func (t RDS) Describe() string { return fmt.Sprintf("RDP listener %q", t.listener()) }

func (t RDS) Current(ctx context.Context) (string, error) {
	out, err := t.PS.Run(ctx, rdsScript, rdsInput{Mode: "current", Listener: t.listener()})
	if err != nil {
		return "", err
	}
	return parseThumb(out)
}

// Install also lets NETWORK SERVICE (TermService) read the private key;
// without that the listener silently keeps its old certificate.
func (t RDS) Install(ctx context.Context, m *deploy.Material) error {
	return importCert(ctx, t.PS, m, SIDNetworkService)
}

func (t RDS) Bind(ctx context.Context, thumb string) error {
	out, err := t.PS.Run(ctx, rdsScript, rdsInput{Mode: "bind", Listener: t.listener(), Thumbprint: thumb})
	if err != nil {
		return err
	}
	got, err := parseThumb(out)
	if err != nil {
		return err
	}
	if got != thumb {
		return fmt.Errorf("listener still shows %s after bind", got)
	}
	return nil
}

func (t RDS) Probe() deploy.Probe {
	addr := t.ProbeTo
	if addr == "" {
		addr = "127.0.0.1:3389"
	}
	return deploy.Probe{Addr: addr, Protocol: "rdp"}
}
