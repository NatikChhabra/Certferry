# How boottop changes reach prod, and how to undo them

## Environments
- **Local / branch:** work happens on a branch, never on main.
- **Preview:** every PR is tested by CI. If the Cloudflare Pages project is git-connected, each branch also gets its own preview URL; open it on desktop and phone before merging a site change.
- **Prod:** `main`. The site (boottop.pages.dev) deploys from main. The CLI ships only from a tag.

## The gates (all must be green to merge)
- `gate` (ci.yml): tests with race on Linux and Windows, gofmt, vet, golangci-lint, fuzz, govulncheck, gosec, coverage floors, real IIS and RDP on a Windows runner, the built binary against a live nginx on Linux, cross-builds for every platform.
- `site-gate` (site.yml): Playwright end to end (page loads with no console errors or failed requests, every link and anchor resolves, waitlist form with a mocked endpoint, calculator, no dashes in copy, phone overflow), visual baselines, and a perf budget under 6x CPU throttling.
- `security-gate` (security.yml): CodeQL for Go and JS, dependency review on PRs. Secret scanning and push protection are on at repo level. Dependabot opens weekly update PRs.
- A scheduled `watch` run every 30 minutes checks prod is up and that its own schedule fired on time. It opens an issue if not.

## Rules on main
- PR required, no direct push, no force push, all three gates required, branch up to date before merge.
- Review: a separate-model review (code-review skill) plus the owner's merge OK. Merges are done by the owner.

## Shipping the CLI
1. Merge to main with green gates.
2. Bump nothing by hand: `git tag vX.Y.Z && git push origin vX.Y.Z`.
3. release.yml re-runs the tests on the tag, builds all platforms with GoReleaser, writes checksums, smoke-tests the Linux binary, and uploads a **draft** release.
4. release.yml also signs build provenance for every archive and the Windows exe (Sigstore, keyless) and runs the real `boottop.exe` from the draft on a Windows runner: checksum, `version` matches the tag, `check example.com` exits 0 to 2.
5. Download one binary, run `boottop version` and `boottop check example.com`, then publish the draft.
6. Anyone can verify a download: `gh attestation verify boottop.exe -R NatikChhabra/boottop`. The exe is not Authenticode-signed (that needs a paid certificate), so Windows SmartScreen may warn on first run.

## Rollback
- **Site:** in the Cloudflare dashboard, Workers & Pages, boottop, Deployments, pick the last good deployment, "Rollback to this deployment" (instant, no rebuild). Then `git revert` the bad commit on a branch and merge through the gates so main matches prod again.
- **CLI:** unpublish the draft or mark the bad release as pre-release, tell users to install the previous tag, then ship a fixed tag. Never move or delete a published tag.
- **Anything else:** `git revert <sha>` on a branch, PR, gates, merge.

## Waitlist test rows
Tests never post to the real form endpoint (it is mocked). Manual checks use an address ending in `@boottop-test.invalid` or containing `+sitetest@`: the Apps Script drops those without storing or mailing, and `cleanTestRows()` removes any that got in earlier.

## Weekly
- Merge or close the Dependabot PRs.
- Look at the `watch` issues, if any.
