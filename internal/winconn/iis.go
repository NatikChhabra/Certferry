package winconn

import (
	"context"
	"fmt"
	"net"
	"strconv"

	"github.com/natikchhabra/certferry/internal/deploy"
)

// IIS binds one HTTPS binding of one site.
type IIS struct {
	PS       PowerShell
	Site     string // IIS site name, e.g. "Default Web Site"
	Port     int    // binding port, e.g. 443
	Host     string // binding host header (SNI name); "" for an IP binding
	ProbeTo  string // where to check; default 127.0.0.1:<port>
	ProbeSNI string // server name for the check; default Host
}

const iisScript = `
Import-Module WebAdministration
function Get-Binding {
  # bindingInformation is "ip:port:host"; match port and host exactly, so an
  # empty host means the IP binding only, never an SNI one.
  @(Get-WebBinding -Name $in.site -Protocol https | Where-Object {
    $p = $_.bindingInformation.Split(':'); $p[-2] -eq [string]$in.port -and $p[-1] -eq [string]$in.host })
}
$b = @(Get-Binding)
if ($b.Count -eq 0) { throw "site '$($in.site)' has no https binding on port $($in.port) with host '$($in.host)'" }
if ($b.Count -gt 1) { throw "more than one matching https binding; give the IP-specific one" }
if ($in.mode -eq 'bind') {
  # A rollback target may live in WebHosting (IIS Centralized/SNI setups).
  $store = $null
  foreach ($s in @('My', 'WebHosting')) { if (Find-MachineCert $in.thumbprint $s) { $store = $s; break } }
  if (-not $store) { throw "certificate $($in.thumbprint) is not in LocalMachine\My or WebHosting" }
  $b[0].AddSslCertificate($in.thumbprint, $store)
  $b = @(Get-Binding)
}
# Read the cert from http.sys, which is what actually serves it; the
# binding object's certificateHash is not always filled in.
function Get-BoundThumb($bd) {
  $p = $bd.bindingInformation.Split(':'); $ip = $p[0]
  if ($ip -eq '*' -or $ip -eq '') { $ip = '0.0.0.0' }
  if ($in.host) { $q = "hostnameport=$($in.host):$($in.port)" } else { $q = "ipport=$($ip):$($in.port)" }
  $out = & netsh http show sslcert $q 2>$null | Out-String
  if ($out -match 'Certificate Hash\s*:\s*([0-9a-fA-F]{40})') { return $Matches[1].ToUpper() }
  # Non-English netsh output: fall back to what IIS reports.
  return ([string]$bd.certificateHash).ToUpper()
}
@{ thumbprint = [string](Get-BoundThumb $b[0]) } | ConvertTo-Json -Compress
`

type iisInput struct {
	Mode       string `json:"mode"`
	Site       string `json:"site"`
	Port       int    `json:"port"`
	Host       string `json:"host"`
	Thumbprint string `json:"thumbprint,omitempty"`
}

func (t IIS) Describe() string {
	h := t.Host
	if h == "" {
		h = "*"
	}
	return fmt.Sprintf("IIS site %q, https %s:%d", t.Site, h, t.Port)
}

func (t IIS) in(mode, thumb string) iisInput {
	return iisInput{Mode: mode, Site: t.Site, Port: t.Port, Host: t.Host, Thumbprint: thumb}
}

func (t IIS) Current(ctx context.Context) (string, error) {
	out, err := t.PS.Run(ctx, iisScript, t.in("current", ""))
	if err != nil {
		return "", err
	}
	return parseThumb(out)
}

func (t IIS) Install(ctx context.Context, m *deploy.Material) error {
	return importCert(ctx, t.PS, m, "")
}

func (t IIS) Bind(ctx context.Context, thumb string) error {
	out, err := t.PS.Run(ctx, iisScript, t.in("bind", thumb))
	if err != nil {
		return err
	}
	got, err := parseThumb(out)
	if err != nil {
		return err
	}
	if got != thumb {
		return fmt.Errorf("binding still shows %s after bind", got)
	}
	return nil
}

func (t IIS) Probe() deploy.Probe {
	addr := t.ProbeTo
	if addr == "" {
		addr = net.JoinHostPort("127.0.0.1", strconv.Itoa(t.Port))
	}
	sni := t.ProbeSNI
	if sni == "" {
		sni = t.Host
	}
	return deploy.Probe{Addr: addr, SNI: sni, Protocol: "tls"}
}
