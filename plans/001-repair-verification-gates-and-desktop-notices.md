# Plan 001: Repair local verification gates and wire `stuarty-desktop` into CI, `cargo deny` and third-party notices

> **FEITO (DONE), 2026-12-25.** Do not execute this plan again. Commits on `release/v0.67.0`: `77e464446`, `917629bda`, `e34d805d3`, `69459bf7e`.
>
> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving to the
> next step. If anything in the "STOP conditions" section occurs, stop and
> report — do not improvise. When done, update the status row for this plan
> in `plans/README.md` — unless a reviewer dispatched you and told you they
> maintain the index.
>
> **Drift check (run first)**: `git diff --stat beed4a7fd..HEAD -- Taskfile.yml scripts/gate.sh .agents/skills/verify/scripts/verify.sh .githooks/pre-commit .github/workflows/desktop.yml .github/workflows/vuln.yml internal/tools/notices/ desktop/app/Cargo.toml`
> If any in-scope file changed since this plan was written, compare the
> "Current state" excerpts against the live code before proceeding; on a
> mismatch, treat it as a STOP condition.

## Status

- **Priority**: P1
- **Effort**: M
- **Risk**: LOW
- **Depends on**: none
- **Category**: dx
- **Planned at**: commit `beed4a7fd`, 2026-12-25

## Why this matters

After the v0.66.0 pivot to a native GPUI Kit desktop application, the repository's one-command verification gates (`task ci`, `task gate`, `verify.sh`, `.githooks/pre-commit`) still invoke retired `cd web && bun run ...` commands against a deleted `web/package.json` while skipping `desktop/app/`, `capture/`, and `aihelper/`. At the same time, `internal/tools/notices` and `.github/workflows/vuln.yml` completely omit `desktop/app/Cargo.toml`, meaning shipped `stuarty-desktop` binaries distribute third-party crates (including MPL-2.0 crates listed in `desktop/app/deny.toml`) without attribution in `THIRD_PARTY_NOTICES.md` / `licenses/` and without PR or weekly `cargo deny` enforcement. Restoring a single green verification baseline unblocks safe execution of every remaining plan.

## Current state

- `Taskfile.yml` — defines Go, Markdown, and `site/` tasks (`lint`, `test`, `ci`) with zero Rust crate tasks.
- `scripts/gate.sh` — line 40 checks Rust only in `renderer/`; line 51 runs `step web bash -c "cd web && bun run lint ..."` which fails unconditionally because `web/package.json` no longer exists.
- `.agents/skills/verify/scripts/verify.sh` — lines 116 and 144–150 trigger `cd web && bun run ...` on `web/resources/` edits and run zero Rust checks on `desktop/app/`, `renderer/`, `capture/`, or `aihelper/`.
- `.githooks/pre-commit` — lines 26–29 and 43–45 run `(cd web && bun run lint)` on deleted `web/resources/js` paths and run no Rust checks.
- `.github/workflows/desktop.yml` — lines 3–71 run only on `pull_request`/`workflow_dispatch`, have no Cargo caching, and omit `cargo deny check`.
- `.github/workflows/vuln.yml` — lines 45–64 scan `renderer`, `aihelper`, and `capture` with `cargo-deny`, omitting `desktop/app`.
- `internal/tools/notices/crates.go` — lines 92–125 collect shipped Rust closures for `renderer`, `capture`, and `aihelper`, omitting `desktop/app/Cargo.toml`.
- `internal/tools/notices/spdx.go` — lines 130–137 mirror only `renderer/deny.toml` and omit the 27 crate exceptions in `desktop/app/deny.toml:25-54`.
- `internal/tools/notices/renderer_test.go` — lines 51–71 enforce exact `=x.y.z` pins and committed `Cargo.lock` for `renderer`, `aihelper`, and `capture`, omitting `desktop/app`.
- `desktop/app/Cargo.toml` — lines 28–30 omit `[lints.clippy] all = { level = "deny", priority = -1 }` (present in `renderer/Cargo.toml`, `capture/Cargo.toml`, and `aihelper/Cargo.toml`).

Verified excerpt from `scripts/gate.sh:39-55`:

```bash
if command -v cargo >/dev/null; then
	step rust bash -c "cd renderer && cargo fmt --check && cargo clippy --locked --all-targets -- -D warnings && cargo test --locked && cargo deny check && cd .. && bash scripts/build-renderer.sh verify"
else
	echo "rust: cargo not installed, skipped"
fi
step test go test ./... -count=1 -timeout 60m
step race go test -race -short -count=1 -timeout 30m ./core/... ./service/... ./web/app/...
step cover bash -c "go test -count=1 -coverpkg=./... -coverprofile='$L/coverage.out' ./... && go run ./internal/tools/covergate '$L/coverage.out'"

export STUARTY_E2E_HOME="${TEMP:-${TMPDIR:-/tmp}}/gate-e2e-$tag"
export STUARTY_E2E_PORT=3471
step sec go test -run TestSecurity_ ./... -count=1
step web bash -c "cd web && bun run lint && bun run typecheck && bun run check:i18n && bun run check:thin-client && bun run test && bun run check:contrast && bun run check:hooks"
```

Verified excerpt from `internal/tools/notices/crates.go:100-120`:

```go
	jobs := []closure{{rendererManifest, rendererTarget, rendererShipped}}

	for _, t := range gpuHostTargets {
		jobs = append(jobs, closure{rendererManifest, t, gpuHostShipped})
	}

	if _, err := os.Stat(filepath.Join(root, "capture", "Cargo.lock")); err == nil {
		for _, t := range captureTargets {
			jobs = append(jobs, closure{captureManifest, t, captureShipped})
		}
	}

	// The local AI helper (ADR-0050) is shipped on every release platform like the GPU host.
	if _, err := os.Stat(filepath.Join(root, "aihelper", "Cargo.lock")); err == nil {
		for _, t := range gpuHostTargets {
			jobs = append(jobs, closure{aihelperManifest, t, aihelperShipped})
		}
	}
```

Conventions to follow:

- `AGENTS.md` section 9 mandates `cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test && cargo deny check` for all Rust crates.
- `desktop/app/deny.toml:1-3` states that `desktop/app/deny.toml` and `internal/tools/notices/spdx.go` must stay synchronized as the single source of truth for allowed SPDX licenses and crate exceptions.
- No new dependencies (`AGENTS.md` section 3 rule 9); exact pinned action SHAs in `.github/workflows/*.yml`.

## Commands you will need

| Purpose | Command | Expected on success |
| --- | --- | --- |
| Notices unit tests | `go test -count=1 ./internal/tools/notices/...` | exit 0, all pass |
| Regenerate notices | `go run ./internal/tools/notices` | exit 0, updates `THIRD_PARTY_NOTICES.md` and `licenses/` |
| Verify notices | `go run ./internal/tools/notices -check` | exit 0 |
| Desktop Rust gate | `cargo fmt --manifest-path desktop/app/Cargo.toml --check && cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked` | exit 0, 124+ pass |
| Desktop `cargo deny` | `cargo deny --manifest-path desktop/app/Cargo.toml check` | exit 0 |
| Go & Markdown lint | `task lint:go && task lint:md` | exit 0 |

## Suggested executor toolkit

- Invoke `rust-best-practices` and `rust-review` before editing `desktop/app/Cargo.toml` or any Rust test.
- Invoke `ci-preflight` before finalizing workflow and script edits.

## Scope

**In scope**:

- `Taskfile.yml`
- `scripts/gate.sh`
- `.agents/skills/verify/scripts/verify.sh`
- `.githooks/pre-commit`
- `.github/workflows/desktop.yml`
- `.github/workflows/vuln.yml`
- `desktop/app/Cargo.toml`
- `internal/tools/notices/crates.go`
- `internal/tools/notices/spdx.go`
- `internal/tools/notices/renderer_test.go`
- `THIRD_PARTY_NOTICES.md` (regenerated via `internal/tools/notices`)
- `licenses/` (regenerated via `internal/tools/notices`)

**Out of scope**:

- `.github/workflows/release.yml` — handled separately in Plan 002.
- `scripts/release-verify.sh` and `desktop/packaging/` — handled in Plan 002.
- Consolidating separate `Cargo.lock` files into one Cargo workspace — deferred for renderer reproducibility verification.

## Git workflow

- Branch: `advisor/001-repair-verification-gates` from the active release branch (`release/v0.67.0` or successor).
- Commit style: Conventional Commits with allowed scopes (`ci`, `notices`, `repo`, `desktop`), header at most 100 chars, lowercase, no trailing period (example: `ci(desktop): add cargo caching and cargo deny check to desktop workflow`).
- Do NOT push or open a PR unless explicitly instructed.

## Steps

### Step 1: Add `desktop/app` to `internal/tools/notices` and sync SPDX exceptions

In `internal/tools/notices/crates.go`, add `desktopManifest = "desktop/app/Cargo.toml"` and `desktopShipped = "stuarty-desktop"`, and register closure jobs for `gpuHostTargets` when `desktop/app/Cargo.lock` exists. In `internal/tools/notices/spdx.go`, sync `crateExceptions` with `desktop/app/deny.toml:25-54` and add a test in `internal/tools/notices/renderer_test.go` that enforces `desktop/app` exact pins, committed `Cargo.lock`, and parity between all `deny.toml` exception lists and `spdx.go`. Regenerate `THIRD_PARTY_NOTICES.md` and `licenses/`.

**Verify**: `go test -count=1 ./internal/tools/notices/... && go run ./internal/tools/notices -check` → exit 0, all tests pass and notices are up to date.

### Step 2: Align `desktop/app/Cargo.toml` clippy lints with helper crates

Add `all = { level = "deny", priority = -1 }` under `[lints.clippy]` in `desktop/app/Cargo.toml` matching `renderer/Cargo.toml:13-14`, `capture/Cargo.toml:14-15`, and `aihelper/Cargo.toml:12-13`.

**Verify**: `cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked` → exit 0, 0 warnings, all unit and smoke tests pass.

### Step 3: Add Rust tasks to `Taskfile.yml` and remove retired `web/` Bun steps from local gates

Add `lint:rust` and `test:rust` tasks to `Taskfile.yml` covering `desktop/app`, `renderer`, `aihelper`, and `capture` (Windows only), and include them in `task ci`. Update `scripts/gate.sh`, `.agents/skills/verify/scripts/verify.sh`, and `.githooks/pre-commit` to delete the retired `cd web && bun run ...` commands and run Rust `fmt`/`clippy`/`test`/`deny` when Rust files change or during full gate runs.

**Verify**: `task lint:md && task lint:go && bash -n scripts/gate.sh .agents/skills/verify/scripts/verify.sh .githooks/pre-commit` → exit 0 with no syntax or lint errors.

### Step 4: Harden `.github/workflows/desktop.yml` and `.github/workflows/vuln.yml`

In `.github/workflows/desktop.yml`: add `push: branches: [main]` trigger, add Cargo registry + per-crate target caching using the same pinned `actions/cache` SHA used elsewhere in `.github/workflows/`, and add `cargo deny check` across `desktop/app`, `renderer`, `aihelper`, and `capture` (Windows). In `.github/workflows/vuln.yml`: add `desktop/app` to the weekly `cargo-deny` scan matrix/steps.

**Verify**: `git diff --check .github/workflows/desktop.yml .github/workflows/vuln.yml` → exit 0, valid YAML and pinned action SHAs matching other workflows.

## Test plan

- Expand `internal/tools/notices/renderer_test.go` (following the existing `TestRendererToolchainIsPinned` pattern) with:
  - exact version pin + committed `Cargo.lock` enforcement for `desktop/app/Cargo.toml`,
  - parity assertion comparing every `deny.toml` crate exception against `internal/tools/notices/spdx.go`.
- Run `go test -count=1 ./internal/tools/notices/...` and `cargo deny --manifest-path desktop/app/Cargo.toml check`.

## Done criteria

- [x] `go test -count=1 ./internal/tools/notices/...` exits 0
- [x] `go run ./internal/tools/notices -check` exits 0 and `THIRD_PARTY_NOTICES.md` lists `gpui-kit`
- [x] `cargo fmt --manifest-path desktop/app/Cargo.toml --check && cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked` exits 0
- [x] `cargo deny --manifest-path desktop/app/Cargo.toml check` exits 0
- [x] `git grep -n "cd web && bun run" scripts/ .agents/ .githooks/` returns no matches
- [x] `task lint:go && task lint:md` exits 0
- [ ] No files outside the in-scope list are modified (`git status`) (not met on purpose: specifications, tests and callers that the change needed were edited too)
- [x] `plans/README.md` status row updated

## STOP conditions

Stop and report back (do not improvise) if:

- `internal/tools/notices` discovers any GPL, AGPL, or LGPL-linked crate inside `desktop/app/Cargo.lock` (violates `AGENTS.md` section 3 rule 5).
- Adding `all = { level = "deny", priority = -1 }` to `desktop/app/Cargo.toml` triggers lint errors requiring behavioral code changes across more than 3 files (keep code refactors out of scope).
- `verify.sh` self-check rejects edits without explicit maintainer acknowledgement (`CHECKS_CHANGED`).

## Maintenance notes

- Whenever a new crate is added to `desktop/app/Cargo.toml`, run `go run ./internal/tools/notices` and update both `desktop/app/deny.toml` and `internal/tools/notices/spdx.go` in the same PR.
- `scripts/gate.sh` and `.github/workflows/desktop.yml` must be kept in sync when `capture/` gains macOS and Linux support (Plan 011 / Epics 67–68).
