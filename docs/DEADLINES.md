# The dated changes the checker looks for

| Date (UTC) | Change | Source |
|---|---|---|
| 15 Mar 2026 | Public TLS certs max 200 days (already in force) | [CA/B Forum ballot SC-081v3](https://cabforum.org/2025/04/11/ballot-sc081v3-introduce-schedule-of-reducing-validity-and-data-reuse-periods/) |
| 15 Mar 2027 | Max 100 days; domain validation reuse 100 days | SC-081v3 |
| 15 Mar 2027 | Chrome stops trusting chains with an ECDSA P-256 CA key (full-page warning). Leaf keys are not affected for now. | [Google, 3 Dec 2026](https://blog.google/security/keeping-https-connections-safe-in-chrome/), [coverage](https://hwbusters.com/news/chrome-will-block-certificates-from-p-256-cas-on-march-15-and-googles-own-we1-is-caught-in-it/) |
| 15 Mar 2029 | Max 47 days; domain validation reuse 10 days | SC-081v3 |

Known P-256 CA intermediates seen in the wild (10 Dec 2026): Google Trust Services WE1 (used by Cloudflare and others), ZeroSSL ECC DV SSL CA 2, Sectigo DV E36. Let's Encrypt's ECDSA chain (E5 to E9, YE1, YE2) uses P-384 and is not affected.

Rules live in `internal/check/rules.go`. When a date or rule changes, update the constant, this table and the tests together.
