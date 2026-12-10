# One in four HTTPS sites chains to a CA key Chrome stops trusting on 15 Mar 2027

Draft, 10 Dec 2026. Scan run from a cloud host with `certferry check`. Not published.

## What changes

On 3 Dec 2026 Google said Chrome will stop trusting certificate authority keys that use ECDSA P-256 from 15 Mar 2027, with a full-page warning for sites whose certificate chains to one ([Google](https://blog.google/security/keeping-https-connections-safe-in-chrome/)). Coverage says it applies to certificates issued before that date too ([Hardware Busters](https://hwbusters.com/news/chrome-will-block-certificates-from-p-256-cas-on-march-15-and-googles-own-we1-is-caught-in-it/)). The same day, the CA/Browser Forum cap on public certificate lifetimes drops to 100 days, and to 47 days on 15 Mar 2029 ([SC-081v3](https://cabforum.org/2025/04/11/ballot-sc081v3-introduce-schedule-of-reducing-validity-and-data-reuse-periods/)).

## What we measured

Two samples from the Tranco top 1M list (downloaded 10 Dec 2026):

| | Top 2,000 | Random 3,000 from rank 2,001 to 1M |
|---|---|---|
| Hosts answering with a publicly trusted cert on 443 | 1,514 | 2,325 |
| Chain has a P-256 CA key | 386 (25.5%) | 708 (30.5%) |
| ... of those, the current cert already expires after 15 Mar 2027 | 4 | 1 |
| Cert issued for more than 100 days (renewals go up in 2027) | 710 (46.9%) | 437 (18.8%) |
| Expiring within 30 days at scan time | 79 | 83 |

P-256 CA keys found, by how often they appeared in the path:

| CA | Top 2,000 | Random 3,000 |
|---|---|---|
| Google Trust Services WE1 | 338 | 700 |
| Google Trust Services WE2 | 35 | 1 |
| Amazon Root CA 3 | 8 | 0 |
| Sectigo E36 (DV and OV) | 3 | 2 |
| Cloudflare TLS Issuing ECC CA 3 | 2 | 2 |
| Amazon ECDSA 256 M01 | 2 | 0 |
| ZeroSSL ECC DV SSL CA 2 | 0 | 3 |
| Apple Public (EV) Server ECC CA 1 - G1 | 2 | 0 |

Let's Encrypt's ECDSA chain (YE1, YE2 under Root YE and ISRG Root X2) uses P-384 and is not affected.

## What it means

- Almost none of these sites are broken today. A 90-day certificate issued on or after about 15 Dec 2026 from one of these CAs will still be valid on 15 Mar 2027, so from next week the "breaks before it expires" count starts climbing every day unless the CAs switch chains.
- Most WE1 sites sit behind a managed platform (Cloudflare is the big one) that renews for them. Those should move on their own once Google or the platform changes the issuing chain. The risk is everything that does not renew itself: certs pinned in apps, certs copied by hand to load balancers, firewalls, RDP gateways, Java keystores and appliances.
- The lifetime cap is the bigger day-to-day cost. Nearly half the top 2,000 still use certs longer than 100 days. Each of those goes from 1 or 2 renewals a year to at least 4 in 2027 and at least 8 in 2029.

## Method and limits

- Tool: `certferry check -json -workers 24 -timeout 8s` (this repo, commit on branch `connector/windows`). It reads the chain each server sends and the root the scanning host's trust store picks; a browser may build a different path.
- Apex domains only, port 443. 1,012 of 5,000 did not answer with TLS in time or refused the connection (many list entries are not websites); 147 answered with a cert that did not verify; 2 were seen through the scan host's TLS inspection and dropped. Percentages use publicly trusted hosts only.
- Random sample seed 20261210. Raw JSON is kept privately; per-site results are not published.
- The Chrome rule's exact scope (roots vs intermediates vs cross-signs, enterprise roots) is still being clarified. We count any P-256 key in the path.

## Check your own

```
go install github.com/natikchhabra/certferry/cmd/certferry@latest
certferry check -f hosts.txt
```

It also reads RDP certificates on 3389 and PEM files exported from machines it cannot reach.
