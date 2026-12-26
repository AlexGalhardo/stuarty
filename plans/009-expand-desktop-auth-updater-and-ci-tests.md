# Plan 009: Expand automated test coverage for auth/2FA, updater, desktop shell, ignored GPUI tests and RPA

> **PARCIAL — Steps 1, 2, 4 e 5 FEITOS (DONE); Step 3 BLOQUEADO (STOP condition).**
> Steps 1, 4 and 5 landed earlier on `release/v0.68.0`, and Step 2 (desktop Rust unit tests in `updater.rs`,
> `api/mod.rs`, `screens/auth.rs`, and headless GPUI smoke tests in `tests/smoke.rs`) is now complete.
> Step 3 (`.github/workflows/desktop.yml` live-server CI job) stopped at the plan's STOP condition because
> 2 of the 21 existing live-server `screens::` tests fail against a seeded local `stuarty` server:
>
> - `screens::assets::live::imports_tags_and_renames_a_file` (`desktop/app/src/screens/assets/live.rs:21,59`):
>   copies `STUARTY_TEST_IMAGE` to `{name}.svg`, while the server rejects SVG files (`E_UNSUPPORTED_MEDIA`)
>   and preserves the `.svg` extension on rename when fed PNG bytes (`"renamed-by-test.png.svg"` != `"renamed-by-test.png"`).
> - `screens::publishing::tests::a_person_plans_edits_schedules_and_cancels_a_post`
>   (`desktop/app/src/screens/publishing/tests.rs:25-42`): passes in isolation, but fails in a shared
>   `--test-threads=1` run because earlier `screens::projects::live::*` tests leave active projects without
>   blog posts at the top of `GET /projects`, and `PublishingScreen::start_post` selects `projects.first()`.
>
> Note also that `updater::tests::reads_a_published_release_through_its_redirect` is a 22nd `#[ignore]`
> test (`#[ignore = "reaches GitHub"]`) that contacts GitHub over the network; CI must filter to
> `--lib screens::` once those two tests are fixed in a targeted follow-up.
>
> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving to the
> next step. If anything in the "STOP conditions" section occurs, stop and
> report — do not improvise. When done, update the status row for this plan
> in `plans/README.md` — unless a reviewer dispatched you and told you they
> maintain the index.
>
> **Drift check (run first)**: `git diff --stat beed4a7fd..HEAD -- web/app/http/account_test.go web/app/owner/ desktop/app/src/updater.rs desktop/app/src/api/ desktop/app/tests/smoke.rs .github/workflows/desktop.yml aihelper/src/runtime.rs renderer/stuarty-renderer/src/ffi.rs rpa/src/`
> If any in-scope file changed since this plan was written, compare the
> "Current state" excerpts against the live code before proceeding; on a
> mismatch, treat it as a STOP condition.

## Status

- **Priority**: P2
- **Effort**: M
- **Risk**: LOW
- **Depends on**: plans/001-repair-verification-gates-and-desktop-notices.md, plans/003-harden-desktop-updater-and-discovery.md, plans/004-harden-account-totp-sessions-and-diagnostics.md, plans/005-harden-workspace-backup-restore-and-acls.md
- **Category**: tests
- **Planned at**: commit `beed4a7fd`, 2026-12-25

## Why this matters

Several of the highest-churn, highest-risk paths introduced in v0.66.0–v0.67.0 have minimal or zero automated test coverage:

1. HTTP endpoints for TOTP 2FA (`/totp/setup`, `/totp/enable`, `/totp/disable`, `two_factor_required` login) and workspace backup/restore (`/backup/export`, `/backup/restore`, `StateNone` local-UI authorization), plus `Owner.applyPendingRestore()` on server startup, have zero integration tests.
2. `desktop/app/src/updater.rs` (981 lines) has only 3 unit tests, leaving `stream_to_file`, `lock_verified`, `swap_and_launch` rollback, `StagedUpdate::drop`, `OneAtATime`, and `cleanup_leftovers` untested despite being cleanly factored for tempdir/fake-reader tests.
3. High-churn desktop modules (`screens/auth.rs`, `screens/account.rs`, `app.rs`, `shell/mod.rs`, `api/mod.rs`, `settings/{updates,diagnostics,system}.rs`) have little or no unit/GPUI coverage, and 21 interactive GPUI screen tests marked `#[ignore = "drives a real server"]` never execute in CI.
4. `aihelper/src/runtime.rs` (211 lines) and `renderer/stuarty-renderer/src/ffi.rs` (316 lines, the renderer's sole `unsafe` C-ABI surface) have zero Rust unit tests.
5. `rpa/src/scenarios/editors.rs` and `rpa/src/runner.rs` contain blind sleeps without verifying output files and carry mutated credentials forward even after a scenario fails.

## Current state

- `web/app/http/account_test.go` — does not exercise `/auth/account/totp/*` or `/auth/account/backup/*`.
- `web/app/owner/` — no test covering `Owner.applyPendingRestore()` before `store.Open()`.
- `desktop/app/src/updater.rs:896-981` — only 3 unit tests; lines 607–893 (`stream_to_file`, `lock_verified`, `swap_and_launch`, `StagedUpdate`, `OneAtATime`, `detect_install_kind`, `cleanup_leftovers`) have 0 tests.
- `desktop/app/src/api/mod.rs:29-185` — `Client::send` (cookie/bearer exclusivity, `Problem` decoding, 5xx diagnostic capture) has 0 tests.
- `.github/workflows/desktop.yml:67-71` — runs only `cargo test --locked`, skipping all 21 `#[ignore = "drives a real server"]` screen integration tests.
- `aihelper/src/runtime.rs:1-211` and `renderer/stuarty-renderer/src/ffi.rs:1-316` — 0 direct Rust unit tests.
- `rpa/src/scenarios/editors.rs:47-202` and `rpa/src/runner.rs:242-246` — unverified PNG/loudness steps and credential mutation committed even on scenario failure.

Conventions to follow:

- Follow `web/app/http/account_test.go` for Go HTTP integration test structure.
- Follow `desktop/app/tests/smoke.rs` (`#[gpui_kit::test]`) for headless GPUI view rendering tests.
- Follow `rust-best-practices` and `rust-review` for all Rust tests; never hit external network hosts in unit or CI tests.

## Commands you will need

| Purpose | Command | Expected on success |
| --- | --- | --- |
| Go HTTP & owner tests | `go test -race -count=1 ./web/app/http/... ./web/app/owner/...` | exit 0 |
| Desktop Rust tests | `cargo test --manifest-path desktop/app/Cargo.toml --locked` | exit 0 |
| Renderer & AI helper tests | `cargo test --manifest-path renderer/Cargo.toml --locked && cargo test --manifest-path aihelper/Cargo.toml --locked` | exit 0 |
| RPA clippy & tests | `cargo clippy --manifest-path rpa/Cargo.toml --all-targets -- -D warnings && cargo test --manifest-path rpa/Cargo.toml` | exit 0 |

## Suggested executor toolkit

- Invoke `rust-best-practices` and `rust-review` before writing Rust tests.

## Scope

**In scope**:

- `web/app/http/account_test.go`
- `web/app/owner/owner_test.go` (or new `web/app/owner/restore_test.go`)
- `desktop/app/src/updater.rs` (`#[cfg(test)] mod tests`)
- `desktop/app/src/api/mod.rs` (`#[cfg(test)] mod tests`)
- `desktop/app/tests/smoke.rs`
- `desktop/app/src/screens/auth.rs` (`#[cfg(test)] mod tests`)
- `.github/workflows/desktop.yml` (add live-server ignored GPUI test step)
- `aihelper/src/runtime.rs` (`#[cfg(test)] mod tests`)
- `renderer/stuarty-renderer/src/ffi.rs` (`#[cfg(test)] mod tests`)
- `rpa/src/runner.rs` and `rpa/src/scenarios/editors.rs`

**Out of scope**:

- Modifying production behavior outside testability seams (all security/bug fixes live in Plans 003–007).
- Running `rpa/` inside GitHub Actions CI (`AGENTS.md` section 2).

## Git workflow

- Branch: `advisor/009-expand-test-coverage` from the active release branch.
- Commit style: Conventional Commits (`test(auth): ...`, `test(desktop): ...`, `test(renderer): ...`, `test(rpa): ...`), header at most 100 chars, lowercase, no trailing period.
- Do NOT push or open a PR.

## Steps

### Step 1: Add Go HTTP tests for TOTP 2FA and backup/restore plus `Owner.applyPendingRestore()` startup test

1. In `web/app/http/account_test.go`, add end-to-end HTTP tests covering:
   - `POST /auth/account/totp/setup` -> `/totp/enable` (wrong code -> 4xx, valid code -> 200) -> lock -> login without code (`two_factor_required: true`) -> login with code (200) -> `/totp/disable`.
   - `POST /auth/account/backup/export` and `/restore` authorization: person succeeds, agent/API-key caller is rejected, `StateNone` local-UI restore is allowed while non-local/agent is rejected, and corrupt `.zip` returns `CodeValidation`.
2. In `web/app/owner/restore_test.go`, stage a valid `.pending-restore/` in a temp workspace, open `Owner`, and verify `applyPendingRestore()` restores the database cleanly before `store.Open()` runs and removes `.pending-restore/`.

**Verify**: `go test -race -count=1 ./web/app/http/... ./web/app/owner/...` → exit 0.

### Step 2: Expand `desktop/app/src/updater.rs`, `api/mod.rs`, `auth.rs`, and `tests/smoke.rs` tests

1. In `updater.rs` `mod tests`, test `stream_to_file` (exact size, size overflow, cancellation), `lock_verified` (SHA-256 mismatch, truncation), `swap_and_launch` (success, launch-failure rollback, existing locked `.old`), `StagedUpdate::drop`, `OneAtATime`, `detect_install_kind`, `plan_update` (`checksums.txt` fallback, draft/prerelease/oversized), and `is_leftover`/`cleanup_leftovers` using unique tempdirs and injectable readers/closures.
2. In `api/mod.rs` `mod tests`, spin up a `std::net::TcpListener` on `127.0.0.1:0` to test `Client::send` cookie persistence/clearing, bearer-vs-cookie exclusivity, `Problem` decoding, and 5xx error handling.
3. In `tests/smoke.rs`, extend headless rendering to cover `AuthView` steps (`Create`, `SignIn`, `TwoFactor`, `Recover`) and Settings sub-tabs (`Updates`, `Diagnostics`, `System`).

**Verify**: `cargo test --manifest-path desktop/app/Cargo.toml --locked` → exit 0.

### Step 3: Wire the 21 ignored GPUI live-server tests into `.github/workflows/desktop.yml`

Add a job/step on Linux (or Windows) in `.github/workflows/desktop.yml` that builds `stuarty` (`go build ./web/cmd/app`), initializes a throwaway `STUARTY_HOME`, boots the local server, runs `cargo test --manifest-path desktop/app/Cargo.toml --locked -- --ignored --test-threads=1`, and cleanly stops the server in an `if: always()` teardown step.

**Verify**: Run the exact same live-server command sequence locally on Windows and confirm all 21 previously ignored GPUI tests pass (or document any genuinely broken test as a STOP condition).

### Step 4: Add direct Rust unit tests for `aihelper/src/runtime.rs` and `renderer/stuarty-renderer/src/ffi.rs`

1. In `aihelper/src/runtime.rs`, test `read_frame` (clean EOF, split-chunk read, truncated `short_frame` error) and `write_faces` JSON line output using `std::io::Cursor` / `Vec<u8>`.
2. In `renderer/stuarty-renderer/src/ffi.rs`, add unit tests exercising `vr_alloc`/`vr_free`, `rgba_len` overflow guard, non-UTF-8 texture ID rejection, and `vr_error` buffer truncation.

**Verify**: `cargo test --manifest-path aihelper/Cargo.toml --locked && cargo test --manifest-path renderer/Cargo.toml --locked` → exit 0.

### Step 5: Harden RPA assertions and credential-state isolation in `rpa/src/`

1. In `rpa/src/scenarios/editors.rs`, assert concrete file/state postconditions (`out.exists() && metadata.len() > 0` after PNG export; CLI/state checks for clip/title/undo/redo/loudness) instead of blind sleeps.
2. In `rpa/src/runner.rs:242-246`, only commit mutated `(username, password, codes)` back to the runner state when the scenario returns `Ok(())`.

**Verify**: `cargo clippy --manifest-path rpa/Cargo.toml --all-targets -- -D warnings && cargo test --manifest-path rpa/Cargo.toml` → exit 0.

## Test plan

Every step above is directly verified by running its ecosystem test suite (`go test -race`, `cargo test --locked`, and `cargo clippy`). Ensure zero new `#[ignore]` annotations are added.

## Done criteria

- [x] `go test -race -count=1 ./web/app/http/... ./web/app/owner/...` exits 0 with new TOTP, backup, and startup-restore tests passing
- [x] `cargo test --manifest-path desktop/app/Cargo.toml --locked` exits 0 with new updater, API client, and AuthView/Settings smoke tests passing
- [x] `cargo test --manifest-path aihelper/Cargo.toml --locked && cargo test --manifest-path renderer/Cargo.toml --locked` exits 0 with new runtime and FFI tests passing
- [x] `cargo clippy --manifest-path rpa/Cargo.toml --all-targets -- -D warnings && cargo test --manifest-path rpa/Cargo.toml` exits 0
- [ ] Step 3: `.github/workflows/desktop.yml` live-server GPUI job (blocked on STOP condition — see header)
- [x] `task lint:go && task lint:md` exits 0
- [x] No files outside the in-scope list are modified (`git status`)
- [ ] `plans/README.md` status row updated (maintained by reviewer/orchestrator)

## STOP conditions

Stop and report back (do not improvise) if:

- Any of the 21 existing `#[ignore = "drives a real server"]` GPUI tests fails against the live `stuarty` server due to an API or UI regression (report the exact failing test names and errors so a targeted bug fix can precede enabling CI).
- Headless GPUI rendering in Linux CI requires `xvfb-run` or software Vulkan (`mesa-vulkan-drivers` / `lavapipe`) that is not yet installed in `.github/workflows/desktop.yml` (check existing Linux setup in `desktop.yml:62-64` first).

## Maintenance notes

- Keep `desktop/app` live-server integration tests running with `--test-threads=1` against an isolated `STUARTY_HOME` so scenarios do not contend on the same SQLite workspace.
- Never add real external URLs or live tokens to any test fixture.
