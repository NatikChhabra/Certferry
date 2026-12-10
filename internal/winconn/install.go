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
$leaf = [Security.Cryptography.X509Certificates.X509Certificate2]::new([Convert]::FromBase64String($in.leaf))
if ($leaf.Thumbprint -ne $in.thumbprint) { throw "leaf thumbprint $($leaf.Thumbprint) does not match $($in.thumbprint)" }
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
  $sid = [Security.Principal.SecurityIdentifier]::new($in.grant)
  $k = [Security.Cryptography.X509Certificates.RSACertificateExtensions]::GetRSAPrivateKey($stored)
  if (-not $k) { $k = [Security.Cryptography.X509Certificates.ECDsaCertificateExtensions]::GetECDsaPrivateKey($stored) }
  $cspContainer = $null; $cspProvider = $null; $cspType = 24
  if ($k -is [Security.Cryptography.RSACryptoServiceProvider]) {
    $cspContainer = $k.CspKeyContainerInfo.KeyContainerName
    $cspProvider = $k.CspKeyContainerInfo.ProviderName
    $cspType = $k.CspKeyContainerInfo.ProviderType
  } elseif ($k.Key.Provider.Provider -notmatch 'Key Storage Provider|Platform Crypto Provider') {
    # A CAPI key seen through the CNG wrapper.
    $cspContainer = $k.Key.KeyName
    $cspProvider = $k.Key.Provider.Provider
    # PROV_RSA_AES (24) for the AES provider, PROV_RSA_FULL (1) for the others.
    if ($cspProvider -match 'AES') { $cspType = 24 } else { $cspType = 1 }
  }
  if ($cspContainer) {
    # CAPI key: set the ACL through the provider, the documented way.
    $p = [Security.Cryptography.CspParameters]::new($cspType, $cspProvider, $cspContainer)
    $p.Flags = [Security.Cryptography.CspProviderFlags]'UseMachineKeyStore,UseExistingKey'
    $rsa = [Security.Cryptography.RSACryptoServiceProvider]::new($p)
    $sec = $rsa.CspKeyContainerInfo.CryptoKeySecurity
    $sec.AddAccessRule([Security.AccessControl.CryptoKeyAccessRule]::new($sid, 'GenericRead', 'Allow'))
    $p.KeyNumber = [int]$rsa.CspKeyContainerInfo.KeyNumber
    $p.CryptoKeySecurity = $sec
    $rsa2 = [Security.Cryptography.RSACryptoServiceProvider]::new($p)
    $rsa2.PersistKeyInCsp = $true
    $rsa.Dispose(); $rsa2.Dispose()
  } else {
    # CNG key: the key file lives in ProgramData\Microsoft\Crypto\Keys.
    $name = $k.Key.UniqueName
    $path = $null
    foreach ($d in @("$env:ProgramData\Microsoft\Crypto\Keys", "$env:ProgramData\Microsoft\Crypto\SystemKeys")) {
      $c = Join-Path $d $name; if (Test-Path -LiteralPath $c) { $path = $c; break }
    }
    if (-not $path) { throw "CNG key file $name for $($in.thumbprint) not found (provider $($k.Key.Provider.Provider))" }
    $acl = Get-Acl -LiteralPath $path
    $acl.AddAccessRule([Security.AccessControl.FileSystemAccessRule]::new($sid, 'Read', 'Allow'))
    Set-Acl -LiteralPath $path -AclObject $acl
  }
}
@{ thumbprint = $stored.Thumbprint } | ConvertTo-Json -Compress
`

type importInput struct {
	PFX        string   `json:"pfx"`
	Password   string   `json:"password"`
	Thumbprint string   `json:"thumbprint"`
	Leaf       string   `json:"leaf"`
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
		Leaf:       base64.StdEncoding.EncodeToString(m.Leaf().Raw),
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
