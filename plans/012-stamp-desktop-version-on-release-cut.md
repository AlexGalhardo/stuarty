# Plan 012: Stamp the desktop application version when the release train cuts a release

> **FEITO (DONE), 2026-12-25.** Do not execute this plan again. Commits on `release/v0.67.0`: `8238068a8`. The stamp was checked on copies of `Cargo.toml` and `Cargo.lock`, not in a real release cut.
>
> **Executor instructions**: Follow this plan step by step, run every verification command, and update the status row of this plan in `plans/README.md` when done.
>
> **Drift check (run first)**: `git diff --stat f5d97244e..HEAD -- .agents/skills/release-pr/scripts/release-train.sh desktop/app/Cargo.toml`

## Status

- **Priority**: P1
- **Effort**: S
- **Risk**: LOW
- **Depends on**: plans/002-wire-gpui-installers-release.md
- **Category**: bug
- **Found while executing**: plan 002, 2026-12-25

## Why this matters

`release-train.sh` stamps the version of a release into `web/app/agentdocs/agentdocs.go` only. The version of the desktop application is `version` in `desktop/app/Cargo.toml`, edited by hand once (`0.67.0`). From the next release on, the installed application would report the old version, and `desktop/app/src/updater.rs` (`CURRENT_VERSION = env!("CARGO_PKG_VERSION")`) would offer the release that is already installed, forever. Plan 002 added a check to the `binaries` job of `release.yml` that refuses such a tag, so without this plan every release after `v0.67.0` stops there.

## Current state

- `.agents/skills/release-pr/scripts/release-train.sh`, `stamp_version`: writes `agentdocs.go`, regenerates `web/app/agentdocs/out`, commits.
- `desktop/app/Cargo.toml:3` and the `stuarty-desktop` entry of `desktop/app/Cargo.lock` hold the version.
- `desktop/app/build.rs:33` has a fallback `"0.67.0"` for `CARGO_PKG_VERSION`, which cargo always sets.

## Scope

**In scope**: `.agents/skills/release-pr/scripts/release-train.sh`, `.agents/skills/release-pr/SKILL.md`, `desktop/app/build.rs`.

**Out of scope**: turning the `release` workflow back on during a cut (`publish_notes` disables it by a decision of the author, ADR-0048 item 5).

## Steps

### Step 1: Stamp `desktop/app/Cargo.toml` and `Cargo.lock` in `stamp_version`

Write the version into both files (`cargo update --workspace --offline` refreshes the lock entry and nothing else), in the commit that stamps the agent docs. Skip only when both the agent docs and the crate already carry the version.

**Verify**: in a throwaway clone, run `stamp_version 9.9.9` → one commit that changes `agentdocs.go`, `web/app/agentdocs/out`, `Cargo.toml` and one line of `Cargo.lock`; a second run changes nothing.

### Step 2: Remove the stale fallback of `build.rs`

Cargo always sets `CARGO_PKG_VERSION` for a build script: read it with `env!` or fail with a clear message, never with an old version.

**Verify**: `cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings` → exit 0.

## Done criteria

- [x] `stamp_version` changes the crate version and its lock entry, and is idempotent
- [x] `grep -n '0.67.0' desktop/app/build.rs` returns no match
- [x] `plans/README.md` status row updated

## STOP conditions

- `cargo update --workspace --offline` changes any entry of `Cargo.lock` other than `stuarty-desktop`.
