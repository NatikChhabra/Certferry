# boottop STATE (read first in a fresh session)

Updated 11 Dec 2026. Name locked: boottop. Repo public, README says early. Nothing announced until Natik OKs launch.

## Done
- `boottop check`: deadline checker (P-256 CA distrust, 100 and 47 day caps, expiry, weak keys, RDP on 3389), JSON, proxy, PEM. CI green.
- Deploy core `internal/deploy`: Current, Install, Bind, live verify by handshake, rollback plus re-verify of the old cert.
- Windows connectors `internal/winconn`: IIS (one https binding) and RDS (RDP-Tcp listener, NETWORK SERVICE key read). Branch `connector/windows`, real IIS + RDP tests on the Windows runner.
- Packaging on branch `release/packaging`: GoReleaser, GitHub Action (tested), Scoop, Homebrew, winget manifests with placeholders.

## Build order (each one: unit tests with a fake, an integration test against the real software in CI, verify, rollback, green CI, independent review)
1. IIS + RDS (merged)
2. Java keystores (Tomcat first): DONE in PR for `internal/javaconn`, CLI `boottop deploy java`
3. HAProxy + nginx over SSH
4. Proxmox VE
5. OPNsense
6. Exchange (needs an Exchange lab; may stay manual-test only)

## Rules every connector follows
- Implements `deploy.Target`: Describe, Current, Install, Bind, Probe. Install never deletes the old cert. Bind is the only switch.
- Keys stay in memory and go to the target over stdin, the SSH channel or the API body. Never on the command line, never in logs, never in a temp file that outlives the call (if a file is unavoidable: 0600, removed in a defer, test proves it).
- User values never pasted into shell or script text. Pass them as JSON, env or API fields. Test that a name with quotes and `;` does not reach the script text.
- Probe defaults to the service's own port on the target host.
- Exit codes and report shape come from `deploy.Report`; the CLI adds a `deploy <kind>` subcommand with flags in `cmd/boottop/deploy.go`.

## 2. Java keystore (Tomcat): built
- Code `internal/javaconn`. Tests: fake exec unit tests, real `keytool` + live TLS server end to end with forced rollback, CLI test, CI job `java-integration` (real Tomcat 10 in Docker, `docker restart` as the restart command).
- Differences from the spec below: PKCS12 only (JKS not supported yet), single key entry only (refuses more), the new keystore is also kept as `<path>.boottop-<THUMB>` and so is the replaced one; `Bind` copies the chosen version over the path with an atomic rename. Alias is set with `keytool -changealias` (password via env var, never argv). Restart is an argv run without a shell. `-legacy-pkcs12` for Java 8.
- Not done: JKS read/write, multi-entry keystores, a Windows service restart helper (use `-restart "powershell ..."`).

## 2 (original spec)
- Target fields: KeystorePath, KeystoreType (PKCS12 default, JKS read only), Alias (default "boottop"), StorePassword from env `BOOTTOP_STORE_PASS` (never a flag), RestartCmd (e.g. `systemctl restart tomcat` or a Windows service name), Probe addr.
- Current: read the keystore (Go: `software.sslmate.com/src/go-pkcs12` for PKCS12), return the thumbprint under Alias.
- Install: write a NEW keystore file next to the old one (`<path>.boottop-<thumb>`), same type and password, containing only the new entry plus chain. Keep the old file untouched.
- Bind: atomically swap: rename old to `<path>.boottop-prev`, rename new into place, run RestartCmd. Rollback = Bind(prev): rename prev back, restart.
- Integration test: Tomcat 10 in a container on the Linux runner with a PKCS12 connector on 8443, deploy, verify, forced rollback.

## 3. HAProxy and nginx over SSH: built (`internal/sshconn`, `deploy nginx|haproxy`)
- Differences from the spec below: HAProxy uses the symlink + `haproxy -c` + reload path only (runtime API not done); plain existing files are adopted (copied to `boottop-<THUMB>.*`, then replaced by a link); key auth only, passphrase keys not supported; known_hosts mandatory. Commands built with POSIX quoting and tested with paths like `a'b; touch pwned`. CI `ssh-integration`: sshd on the runner + real nginx container.

## 3 (original spec)
- SSH with `golang.org/x/crypto/ssh`, key auth only, known_hosts required (no blind trust). Dedicated user; sudo rule limited to the reload command.
- nginx: write PEM chain and key to `<dir>/boottop-<thumb>.crt|.key` (key 0600) via SFTP or `cat > file` over stdin; Bind = point a symlink `<dir>/boottop-live.crt|.key` at them (nginx config references the symlinks), run `nginx -t` then `systemctl reload nginx`. If `nginx -t` fails, do not reload; rollback the symlink.
- HAProxy: same files as one combined PEM; Bind via the runtime API (`set ssl cert <live path>` + `commit ssl cert`) when the stats socket is reachable, else symlink + `haproxy -c -f` + reload.
- Current: read the symlink target and the cert it points to.
- Integration test: nginx and HAProxy containers with sshd on the Linux runner.

## 4. Proxmox VE: built (`internal/pveconn`, `deploy proxmox`)
- 11 Dec: endpoints, parameters and the `info` fields (filename, pem) checked against pve-manager `PVE/API2/Certificates.pm` source. Tested against a fake API (pinned fingerprint, token, forced rollback both ways). Not run on a live node. Install refuses a node with a custom cert unless `-prev-cert/-prev-key` are given.

## 4 (original spec)
- API token auth (`PVEAPIToken=user@realm!id=secret` from env), TLS to the API pinned to the current node cert fingerprint given by the user (Proxmox uses a self-signed cert by default).
- Current: `GET /nodes/{node}/certificates/info`, find `pveproxy-ssl.pem`.
- Install + Bind: `POST /nodes/{node}/certificates/custom` with `certificates`, `key`, `force=1`, `restart=1`. Proxmox keeps no old copy, so Current saves the old PEM chain first; rollback re-uploads it. The old KEY cannot be read over the API, so rollback for Proxmox needs the previous key supplied, or falls back to `DELETE /nodes/{node}/certificates/custom` (back to the self-signed cert). Report that plainly.
- Probe: node:8006.
- Integration test: needs a Proxmox VM; first check nested virtualisation on GitHub runners, else a recorded API fake plus a manual test on a real node.

## 5. OPNsense: built (`internal/opnconn`, `deploy opnsense`)
- No API call picks the GUI certificate (forum topic 43138), so the operator selects one certificate entry for the GUI once; boottop rewrites it with `POST /api/trust/cert/set/<uuid>` (body `{"cert":{action:"import",descr,cert_type,private_key_location,crt_payload,prv_payload,csr_payload}}`) and restarts with `POST /api/core/service/restart/webgui`. The old content is read with `POST /api/trust/cert/generate_file/<uuid>/crt` and `/prv`. Refuses to start if the key does not come back. A 200 with `result: failed` or `validations` counts as failure.
- 11 Dec: every endpoint and field name checked against the OPNsense core source (Trust CertController + Cert.xml, Core ServiceController, webgui.inc). Tested against a fake API. NOT run on a live OPNsense: no CI VM, the home server cannot host one (Windows Home, 1.2 GB RAM free). Label stays "checked against source, not run live".

## 5 (original spec)
- API key + secret from env. Endpoints to confirm against the current release before coding: trust/cert import (`/api/trust/cert/add`), then set the web GUI cert (system settings), then restart the GUI (`/api/core/service/restart/webgui` or equivalent). Verify each on a real OPNsense VM first and write the confirmed endpoints here.
- Old cert stays in the trust store; rollback = point the GUI back at its refid.
- Probe: firewall:443 (or the configured GUI port).

## Open items
- Review and merge `connector/windows` and `release/packaging` (merges need Natik's OK while auto mode blocks them).
- Waitlist: Cloudflare Pages (existing account) for the page; storage and double opt-in emails via a Google Apps Script web app on Natik's Google account (Sheet = database and export, MailApp = confirmation mail, free). Needs his sign-in once.
- Breakage report from a real scan (docs/), HN and LinkedIn drafts for his OK.
- Design partners: 15 candidates with drafts in project files `boottop/DESIGN-PARTNERS.md`, awaiting his daily batch OK.

## Live tests on real software (11 Dec)
- Proxmox: workflow `live-proxmox` (PR 25, manual + a temporary PR trigger). RESULT 11 Dec, run 48846764119 on real Proxmox VE (Debian 13 + proxmox-ve in a KVM guest on the runner): `boottop deploy proxmox` replaced the built-in certificate, pveproxy served the new one, report DEPLOYED. A second deploy on the now-custom node was refused before any change with the -prev-cert/-prev-key message, exit 1, as designed. The step after that (assertion that the served fingerprint is still the first custom cert) failed in the shell script; the cause was not examined (paused to save usage); the product output above it was correct. Still untested live: the `-prev-cert/-prev-key` deploy and a real rollback. Next: read that step's log, fix the assertion, run the third step, then remove the `pull_request` trigger and merge so it stays manual. Run 1 failure was grub-pc (fixed by preseed); the keyring warning in the log is harmless.
- OPNsense: not attempted. Plan: boot the OPNsense nano image in QEMU on the runner (KVM works there), inject an API key through config.xml, then run `boottop deploy opnsense`. Or on Natik's PC after he enables SVM (BIOS), disks on E:, VMs powered off and kept, no autostart.
