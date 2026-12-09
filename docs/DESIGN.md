# certferry technical design (draft, 10 Dec 2026)

Status: draft. Only the deadline checker exists in code today.

## 1. What it is

certferry renews TLS certificates and puts them on the machines that cannot do it themselves: Windows servers (IIS, RDS, Exchange), Java apps, HAProxy and nginx boxes, Proxmox hosts and OPNsense firewalls. It is built for MSPs and small IT teams who look after many client networks.

Why now: public certs are capped at 100 days from 15 Mar 2027 and 47 days from 15 Mar 2029, and Chrome stops trusting chains with an ECDSA P-256 CA key on 15 Mar 2027. Anything renewed by hand once a year becomes 4 then 8+ jobs a year per host. Sources: [DEADLINES.md](DEADLINES.md).

Licence: AGPL-3.0. MSPs may use it for clients (unlike source-available tools whose licence bans third-party commercial use).

## 2. Rule #1: private keys never leave the customer's network

Everything else follows from this.

- Keys are generated on the agent inside the client network and stay there. The control plane never receives, stores or relays a private key, a PFX, or a DNS provider secret.
- The control plane only coordinates: inventory metadata (host, port, subject, expiry, fingerprint), schedules, job status, alerts.
- Agents connect outbound over HTTPS only. No inbound port on the client network, no VPN.
- A compromised control plane can at worst schedule a renewal or show wrong status. It cannot read keys or push an arbitrary cert, because the agent only deploys certs it issued itself (or imported locally) for names on its local allowlist.

## 3. Architecture

```
 client network                                     certferry control plane
 +--------------------------------------+          (hosted or self-hosted)
 | certferry agent (Go, one binary)     |  HTTPS   +----------------------+
 |  - ACME client (keys made here)      | -------> | job queue, inventory |
 |  - local secret store (DPAPI/ 0600)  |  mTLS    | tenants, alerts, UI  |
 |  - connectors: IIS RDS Exch Java ... | <------- | no keys, no secrets  |
 |  - checker + verify + rollback       |  jobs    +----------------------+
 +--------------------------------------+
        | WinRM / SSH / local API
        v
   target machines (IIS box, firewall, Proxmox, ...)
```

Agent
- One static Go binary. Runs as a Windows service or a systemd unit. One agent per client site can manage many targets.
- Enrolls with a one-time token, then gets an agent cert for mTLS to the control plane. Agent identity rotates like any other cert.
- Pulls jobs (long poll). Every job is checked against the agent's local policy file (allowed names, allowed targets), so a bad job from the server is refused locally.
- Secrets (DNS API tokens, SSH keys, EAB keys) live in the OS store: DPAPI machine scope on Windows, a root-only file on Linux. Never sent upstream.
- Works fully offline from the control plane in "standalone" mode: a local config file and a schedule. This is the free homelab and single-site path.

Control plane
- Go service plus Postgres. Single-tenant self-hosted build is AGPL and free.
- Stores metadata only. Every job and result goes to an append-only audit log.
- Hosted multi-tenant version (per-client collections for MSPs) is the paid product.

## 4. ACME and issuance

- Library: lego (MIT, Go, 150+ DNS providers). No custom ACME code.
- Challenges: DNS-01 first (no port 80 needed, works for internal hosts and wildcards). HTTP-01 and TLS-ALPN-01 where the target can serve them.
- CAs: Let's Encrypt, ZeroSSL, Google Trust Services, Buypass, plus any ACME CA with External Account Binding (Sectigo, DigiCert, SSL.com) for clients who pay a CA.
- CA chain policy: by default refuse to issue from a chain with a P-256 CA key (the 15 Mar 2027 Chrome rule). Prefer RSA or P-384 chains.
- Key policy: new key on every renewal (no key reuse). RSA 2048 for old Windows and Java targets, ECDSA P-384 elsewhere. ARI (ACME Renewal Information) decides when to renew where the CA supports it.
- Imports: can pick up certs already issued by certbot, acme.sh, win-acme or Caddy on the same box, so a client can start with deploy only.

## 5. Connectors (v0.1 targets)

Every connector implements the same four steps: Discover (find current cert and bindings), Deploy, Verify (live TLS handshake shows the new fingerprint), Rollback (put the previous cert back if verify fails). Deploy never deletes the old cert until verify passes.

| Target | How it deploys | Verify |
|---|---|---|
| IIS | import PFX to LocalMachine\My, update HTTPS bindings (WebAdministration or `netsh http update sslcert`) | handshake on each binding |
| RDS | RD Session Host listener: set `SSLCertificateSHA1Hash` on Win32_TSGeneralSetting. Gateway, Web Access, Broker: `Set-RDCertificate` | handshake on 443 and RDP TLS on 3389 |
| Exchange | `Import-ExchangeCertificate` then `Enable-ExchangeCertificate -Services IIS,SMTP` | HTTPS 443 and SMTP STARTTLS 25 |
| Java (Tomcat and others) | write PKCS12 keystore, swap file atomically, restart service | handshake on the connector port |
| HAProxy / nginx over SSH | write PEM, `nginx -t` then reload; HAProxy runtime API `set ssl cert` + `commit ssl cert` (no restart) | handshake |
| Proxmox VE | API `POST /nodes/{node}/certificates/custom` | handshake on 8006 |
| OPNsense | API: import cert into the trust store, set it as the web GUI cert, restart the GUI (exact endpoints to confirm against the current release) | handshake on the GUI port |

Windows targets are reached locally (agent on the box) or over WinRM with Kerberos. Linux and appliances over SSH or their API. Each connector gets a CI test against the real software: Linux targets in containers, IIS on GitHub's Windows runners, Proxmox and OPNsense in nested VMs (to prove free CI can run these; otherwise a test VM on the dev PC).

Later: Postfix and Dovecot, TrueNAS, MikroTik, FortiGate, Synology, VoIP SBCs, Kubernetes secrets.

## 6. The free deadline checker (built)

`certferry check host ...` connects, reads the chain the server sends, verifies it against the OS trust store, and reports:

- P256_CA: a CA key in the path to the root is ECDSA P-256. BREAKS if the cert expires after 15 Mar 2027 or the date has passed; ACTION if the cert expires first (the renewal is what breaks). Paths are built even for expired or wrong-name certs so the real root is still checked. If one path is clean and another is not, it says ACTION and to serve only the clean chain.
- LIFETIME_100 / LIFETIME_47: how many renewals a year the host will need, and a hand-renewal flag when a long cert comes from a CA that is not ACME-first.
- EXPIRED, EXPIRES_SOON (30 days), WEAK_KEY (RSA under 2048).
- Private CAs: findings are softened, since the browser rules cover public chains.
- Text or JSON output, host lists from a file or stdin, PEM files for hosts it cannot reach, HTTP or HTTPS proxy with CONNECT. Exit code 2 = something breaks, 1 = action, 0 = fine (fits RMM scripts).

Next for the checker: STARTTLS (SMTP, IMAP), RDP on 3389, subnet and port discovery, CSV and HTML report, a Windows cert store scan (finds certs bound to services that no port scan sees), and a public "breakage report" page from a sample of hosts.

Known limits today: it reports the chain the server sends plus the root the local OS picks. Chrome may build a different path. TLS inspection proxies show their own cert, so run it from a network without inspection.

## 7. Security model

- Threats covered: control plane breach (no keys there), stolen agent cert (scoped to one site, revocable, local allowlist still applies), malicious job (local policy refuses), failed deploy (verify plus rollback), supply chain (reproducible builds, signed releases, pinned dependencies, `govulncheck` in CI).
- Least privilege: the agent's Windows service account gets only cert store and binding rights where possible. SSH targets use a dedicated user with a sudo rule limited to the reload command.
- Logs never contain key material or secrets. Tests check this.
- Reporting: [SECURITY.md](../SECURITY.md).

## 8. Free vs paid (paid lands by May 2027)

Free forever (AGPL): agent, all connectors, the checker, standalone mode, single-tenant self-hosted control plane.

Paid by May 2027 (hosted, per managed client):
1. Multi-tenant control plane: one view across all clients, per-client collections and policies.
2. Alerts: email, Teams, Slack, webhooks; weekly expiry and deadline report per client.
3. RMM integrations: NinjaOne and ConnectWise (deploy the agent, push status into tickets).
4. Roles, SSO, full audit export.
5. Scheduled fleet checks with the checker against every client's public and internal hosts.

Not before revenue: a web UI beyond the basics, SOC 2, phone support.

## 9. Plan

- 21 Dec to 3 Jan: agent with standalone mode, lego issuance, IIS, RDS, Java, HAProxy/nginx, Proxmox, OPNsense connectors with verify and rollback. CI per target.
- 4 Jan: public launch of the checker plus v0.1.
- Jan to Apr: control plane, MSP tenancy, alerts, RMM integrations.
- May: paid hosted tier opens.

## 10. Open questions

- OPNsense API endpoints and Exchange hybrid setups need testing on real installs.
- Whether free GitHub runners can host Proxmox and OPNsense VMs for CI.
- How far the agent should go on WinRM versus one agent per Windows box.
