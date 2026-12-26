# Plan 013: Decide the trust anchor of the desktop updater and align the consent docs

> **FEITO (DONE).** Completed on 2026-12-26 via **Option 1**: offline Ed25519 verification of `feed.json` through the colocated `stuarty update:verify` command (`desktop/update/verify.go`, `web/cmd/app/update_verify.go`, `desktop/app/src/updater.rs`, `.config/goreleaser.yaml`, `.github/workflows/release.yml`), `web/cmd/app/open.go` switched to `outbound.LocalServer`, obsolete `STUARTY_NO_UPDATE_CHECK` removed from `rpa/src/sandbox.rs`, and `desktop/checklist.md`, `docs/sdds/007-security-model.md` (T-35, §10.1), and `docs/sdds/009-releases-and-ci-cd.md` (§10.5, §10.6) updated to document manual-only checks and Ed25519 verification. (Site MDX and `desktop/README.md` / SDD-012 updates were coordinated in Plan 010.)

## Status

- **Priority**: P1
- **Effort**: M
- **Risk**: MED
- **Depends on**: plans/003-harden-desktop-updater-and-discovery.md
- **Category**: security
- **Found while executing**: plan 003, 2026-12-25

## Why this matters

`desktop/app/src/updater.rs` trusts HTTPS plus a SHA-256 published in the same GitHub release, so whoever controls the release controls both. SDD-007 T-35 and SDD-009 section 10.5 promise an Ed25519 signature, and `release.yml` still signs `feed.json`, which the GPUI application never reads. The documentation also describes a consent question at first start and a check every 24 hours. Neither exists: since plan 003 the application checks only when the person asks in Settings, Updates.

## Decision for the author

1. **Verify with the `stuarty` binary beside the application (recommended).** A verify-only command over the Go code of `desktop/update`; no new crate, one protocol. The public key is embedded in that binary and the application reads the signed `feed.json`.
2. **Add a Rust crate** (`ed25519-dalek`, or `ring` as a direct dependency). Needs approval (AGENTS.md section 3 rule 9).
3. **Amend SDD-007 T-35 and SDD-009 section 10.5** to accept trust in the GitHub release alone. The cheapest and the weakest.

## Steps

### Step 1: Implement the decision

**Verify**: a test proves that an artifact with a right SHA-256 and a wrong or missing signature is refused (options 1 and 2), or `go run ./internal/tools/threatcheck` passes on the amended T-35 (option 3).

### Step 2: Rewrite the pages that describe the former consent flow

`site/content/docs/en/self-hosting/desktop-updates.mdx:17-63`, `guide/desktop.mdx:49`, `getting-started/what-leaves-your-machine.mdx:33`, `self-hosting/privacy.mdx:14,23`, `self-hosting/verify-a-release.mdx:62`, `desktop/README.md:21`, `desktop/checklist.md:36-37`, SDD-009 section 10.5, SDD-012 lines 2010-2016 and SDD-007 line 1225. Coordinate with plan 010, which rewrites some of these pages.

**Verify**: `cd site && bun run check:last-updated && bun run check:mdx && bun run build && bun run check:built` → exit 0.

### Step 3: Small leftovers of plan 003

- `web/cmd/app/open.go:67`: `stuarty open` sends the token through a plain `http.Client` that follows redirects; use `outbound.LocalServer`.
- `rpa/src/sandbox.rs:125`: sets `STUARTY_NO_UPDATE_CHECK`, which no longer has any effect; remove it.

**Verify**: `go test -count=1 ./web/cmd/app/... && cargo test --manifest-path rpa/Cargo.toml` → exit 0.

## Done criteria

- [ ] The decision is recorded in SDD-007 T-35 and SDD-009 section 10.5, and the code does what they say
- [ ] No page promises an automatic check or a first-start question
- [ ] `plans/README.md` status row updated

## STOP conditions

- The author has not chosen one of the three options.
