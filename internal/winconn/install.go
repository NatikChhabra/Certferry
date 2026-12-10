package winconn

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/natikchhabra/certferry/internal/deploy"
)

// importScript adds the PFX to LocalMachine\My (key persisted in the machine
// key store), adds intermediates to LocalMachine\CA, and optionally lets a
// service account read the private key. It never removes anything.
const importScript = `
$flags = [Security.Cryptography.X509Certificates.X509KeyStorageFlags]'MachineKeySet,PersistKeySet'
$pfx = [Convert]::FromBase64String($in.pfx)
$c = [Security.Cryptography.X509Certificates.X509Certificate2]::new($pfx, $in.password, $flags)
if ($c.Thumbprint -ne $in.thumbprint) { throw "imported thumbprint $($c.Thumbprint) does not match $($in.thumbprint)" }
if ($in.friendly) { $c.FriendlyName = $in.friendly }
$my = [Security.Cryptography.X509Certificates.X509Store]::new('My', 'LocalMachine')
$my.Open('ReadWrite'); $my.Add($c); $my.Close()
$ca = [Security.Cryptography.X509Certificates.X509Store]::new('CA', 'LocalMachine')
$ca.Open('ReadWrite')
foreach ($b in @($in.chain)) {
  if ($b) { $ca.Add([Security.Cryptography.X509Certificates.X509Certificate2]::new([Convert]::FromBase64String($b))) }
}
$ca.Close()
$stored = Find-MachineCert $in.thumbprint
if (-not $stored) { throw "certificate $($in.thumbprint) missing from LocalMachine\My after import" }
if (-not $stored.HasPrivateKey) { throw "certificate stored without its private key" }
if ($in.grant) {
  $k = [Security.Cryptography.X509Certificates.RSACertificateExtensions]::GetRSAPrivateKey($stored)
  if (-not $k) { $k = [Security.Cryptography.X509Certificates.ECDsaCertificateExtensions]::GetECDsaPrivateKey($stored) }
  if ($k -is [Security.Cryptography.RSACng] -or $k -is [Security.Cryptography.ECDsaCng]) {
    $name = $k.Key.UniqueName
    $dirs = @("$env:ProgramData\Microsoft\Crypto\Keys", "$env:ProgramData\Microsoft\Crypto\SystemKeys")
  } else {
    $name = $k.CspKeyContainerInfo.UniqueKeyContainerName
    $dirs = @("$env:ProgramData\Microsoft\Crypto\RSA\MachineKeys")
  }
  $path = $null
  foreach ($d in $dirs) { $p = Join-Path $d $name; if (Test-Path -LiteralPath $p) { $path = $p; break } }
  if (-not $path) { throw "private key file for $($in.thumbprint) not found" }
  $sid = [Security.Principal.SecurityIdentifier]::new($in.grant)
  $acl = Get-Acl -LiteralPath $path
  $acl.AddAccessRule([Security.AccessControl.FileSystemAccessRule]::new($sid, 'Read', 'Allow'))
  Set-Acl -LiteralPath $path -AclObject $acl
}
@{ thumbprint = $stored.Thumbprint } | ConvertTo-Json -Compress
`

type importInput struct {
	PFX        string   `json:"pfx"`
	Password   string   `json:"password"`
	Thumbprint string   `json:"thumbprint"`
	Chain      []string `json:"chain"`
	Friendly   string   `json:"friendly,omitempty"`
	Grant      string   `json:"grant,omitempty"` // SID allowed to read the key
}

// SIDNetworkService is the account TermService runs as.
const SIDNetworkService = "S-1-5-20"

func importCert(ctx context.Context, ps PowerShell, m *deploy.Material, grant string) error {
	pfx, pw, err := m.PFX()
	if err != nil {
		return err
	}
	in := importInput{
		PFX:        base64.StdEncoding.EncodeToString(pfx),
		Password:   pw,
		Thumbprint: m.Thumbprint(),
		Friendly:   "certferry " + m.Leaf().NotAfter.UTC().Format("2006-01-02"),
		Grant:      grant,
	}
	for _, c := range m.Chain[1:] {
		in.Chain = append(in.Chain, base64.StdEncoding.EncodeToString(c.Raw))
	}
	out, err := ps.Run(ctx, importScript, in)
	if err != nil {
		return err
	}
	got, err := parseThumb(out)
	if err != nil {
		return err
	}
	if !strings.EqualFold(got, m.Thumbprint()) {
		return fmt.Errorf("store has %s, want %s", got, m.Thumbprint())
	}
	return nil
}
