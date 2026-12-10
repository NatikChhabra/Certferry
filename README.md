# certferry

Early work in progress. Not ready for production use.

certferry will renew TLS certificates and deploy them to machines that cannot do it on their own: IIS, RDS and Exchange on Windows, Java apps, HAProxy and nginx, Proxmox and OPNsense. It is aimed at MSPs and small IT teams. Private keys are made on an agent inside your network and never leave it.

Today only one piece works: a free deadline checker.

## Install

certferry is early. These all give you the same `certferry` binary.

```
go install github.com/natikchhabra/certferry/cmd/certferry@latest
```

Scoop, Homebrew and winget manifests are kept in [packaging/](packaging/) and are filled in by a release. They are not published yet, so for now use `go install` or download an archive from the GitHub releases page once one exists.

```
scoop install https://raw.githubusercontent.com/natikchhabra/certferry/main/packaging/scoop/certferry.json
brew install natikchhabra/tap/certferry   # once the tap exists
winget install NatikChhabra.certferry     # once published
```

In GitHub Actions:

```yaml
- uses: natikchhabra/certferry@main
  with:
    hosts: |
      example.com
      mail.example.com:443
    fail-on: breaks   # breaks | action | never
```

The step writes the report to the job summary and sets the output `exit-code`.

## The deadline checker

Three dated changes will break or burden a lot of certificates:

- 15 Mar 2027: Chrome stops trusting certs that chain to an ECDSA P-256 CA key (Google Trust Services WE1 and ZeroSSL's ECC CA are two common ones).
- 15 Mar 2027: public certs last at most 100 days.
- 15 Mar 2029: public certs last at most 47 days, so renewing by hand stops being realistic.

`certferry check` tells you which of your hosts are hit and when.

```
go install github.com/natikchhabra/certferry/cmd/certferry@latest

certferry check example.com mail.example.com:443
certferry check -f hosts.txt
certferry check -json -f hosts.txt > report.json
certferry check -pem exported-cert.pem -name rds.example.local
```

Sample, from real public hosts on 10 Dec 2026 (full run in [docs/sample-output.txt](docs/sample-output.txt)):

```
medium.com
  cert    medium.com, ECDSA P-256, 90-day cert, 53 days left (2027-02-01)
  chain   medium.com [ECDSA P-256] -> WE1 [ECDSA P-256] -> GTS Root R4 [ECDSA P-384] (self-signed copy in trust store)
  trust   trusted
  ACTION  chain has a P-256 CA key (WE1); this cert expires first, but a renewal from the same CA breaks in Chrome from 2027-03-15. Make sure the next one comes from a CA without a P-256 key

reddit.com
  cert    *.reddit.com, RSA 2048, 180-day cert, 69 days left (2027-02-16)
  ACTION  issued for 180 days; any public cert issued from 2027-03-15 lasts at most 100 days, so renewals go from 3 to at least 4 a year
```

Exit codes: 2 if anything breaks, 1 if anything needs action or could not be checked, 0 if all fine. Works behind an HTTP(S) proxy (`HTTPS_PROXY`), or use `-no-proxy`.

Limits: it reads the chain your server sends plus the root your OS picks; a browser may build a different path. TLS inspection boxes show their own cert, so run it from a network without inspection. SMTP STARTTLS and RDP are not checked yet.

Where the dates come from: [docs/DEADLINES.md](docs/DEADLINES.md). Design of the full tool: [docs/DESIGN.md](docs/DESIGN.md).

## Licence

AGPL-3.0. You can use it for your clients. Security reports: [SECURITY.md](SECURITY.md).
