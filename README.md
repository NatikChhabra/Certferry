# boottop

Early work in progress. Not ready for production use.

boottop will renew TLS certificates and deploy them to machines that cannot do it on their own: IIS, RDS and Exchange on Windows, Java apps, HAProxy and nginx, Proxmox and OPNsense. It is aimed at MSPs and small IT teams. Private keys are made on an agent inside your network and never leave it.

Today only one piece works: a free deadline checker.

## The deadline checker

Three dated changes will break or burden a lot of certificates:

- 15 Mar 2027: Chrome stops trusting certs that chain to an ECDSA P-256 CA key (Google Trust Services WE1 and ZeroSSL's ECC CA are two common ones).
- 15 Mar 2027: public certs last at most 100 days.
- 15 Mar 2029: public certs last at most 47 days, so renewing by hand stops being realistic.

`boottop check` tells you which of your hosts are hit and when.

```
go install github.com/natikchhabra/boottop/cmd/boottop@latest

boottop check example.com mail.example.com:443
boottop check -f hosts.txt
boottop check -json -f hosts.txt > report.json
boottop check -pem exported-cert.pem -name rds.example.local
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

Works behind an HTTP(S) proxy (`HTTPS_PROXY`), or use `-no-proxy`.

## Commands

```
boottop check [flags] host[:port] ...
boottop check [flags] -f hosts.txt
boottop check [flags] -pem cert.pem [-name host]
boottop deploy iis -cert fullchain.pem -key privkey.pem -site "Default Web Site" [-port 443] [-host name]
boottop deploy rds -cert fullchain.pem -key privkey.pem [-listener RDP-Tcp]
boottop version
```

`boottop --help` lists the commands, examples and exit codes; `boottop <command> --help` lists that command's flags. Help goes to stdout and exits 0. Flags take one or two dashes and may come before or after the hosts. A mistyped command or flag prints the nearest valid one and exits 64.

`boottop version` (also `--version`) prints the version, the commit and the build date.

### check flags

| Flag | Meaning | Default |
|---|---|---|
| `-f file` | file with one host per line (`-` for stdin); `#` starts a comment | |
| `-pem file` | check a PEM file instead of a live host | |
| `-name host` | with `-pem`: host name to verify against | |
| `-json` | JSON output | off |
| `-workers n` | hosts checked at once | 8 |
| `-timeout d` | per host timeout | 10s |
| `-no-proxy` | ignore `HTTPS_PROXY` and connect directly | off |

### deploy flags

Run `deploy` on the Windows server itself, as an administrator. The old certificate stays in the store; if the live service does not serve the new one, the old binding is restored and checked.

| Flag | Meaning | Default |
|---|---|---|
| `-cert file` | PEM file: leaf certificate first, then intermediates | |
| `-key file` | PEM private key file | |
| `-site name` | iis: site name (required for iis) | |
| `-port n` | iis: binding port | 443 |
| `-host name` | iis: binding host header (SNI); empty for an IP binding | |
| `-listener name` | rds: listener name | RDP-Tcp |
| `-probe host:port` | host:port to check after the bind | this machine |
| `-sni name` | iis: server name to send when checking | the `-host` value |
| `-attempts n` | checks after the bind before rolling back | 10 |
| `-wait d` | time between checks | 2s |
| `-json` | JSON output | off |

### Exit codes

| Code | `check` | `deploy` |
|---|---|---|
| 0 | all fine | deployed, and the live service serves the new certificate |
| 1 | something needs action or could not be checked | failed, the service is as before |
| 2 | something breaks | failed and NOT rolled back |
| 64 | usage error | usage error |

Help and version exit 0. 64 means the command line was wrong (unknown command or flag, missing argument); 2 is kept for what the command found or did.

Limits: it reads the chain your server sends plus the root your OS picks; a browser may build a different path. TLS inspection boxes show their own cert, so run it from a network without inspection. SMTP STARTTLS and RDP are not checked yet.

Where the dates come from: [docs/DEADLINES.md](docs/DEADLINES.md). Design of the full tool: [docs/DESIGN.md](docs/DESIGN.md).

## Licence

AGPL-3.0. You can use it for your clients. Security reports: [SECURITY.md](SECURITY.md).
