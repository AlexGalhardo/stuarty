# Plan 021: Harden release.yml desktop Cargo caching, macOS timeout, and goreleaser gate

> **FEITO (DONE).** Completed on 2026-12-26. Added pinned `actions/cache` Cargo registry + per-target build caching to `desktop-windows`, `desktop-linux`, and `desktop-macos`, raised `desktop-macos` `timeout-minutes` from `60` to `90`, and hardened the `goreleaser` job `if:` condition so cancelled or failed desktop builds can never trigger a partial release.

## Status

- **Priority**: P1
- **Effort**: S
- **Risk**: LOW
- **Depends on**: plans/002-wire-gpui-installers-release.md
- **Category**: ci
- **Found while running**: live `v0.67.0` release run `51821803433`, 2026-12-26

## Why this matters

In live release run `51821803433` for `v0.67.0`:

1. `desktop-windows`, `desktop-linux`, and `desktop-macos (arm64)` all succeeded, while `desktop-macos (amd64)` was cancelled at its 60-minute `timeout-minutes` limit because `.github/workflows/release.yml` performed a completely cold Rust `--release` build on every release with zero Cargo caching (`~/.cargo/registry` and `desktop/app/target` were never cached).
2. Even though `desktop-macos (amd64)` was cancelled, the `goreleaser` job still started because its condition was `if: ${{ !cancelled() && !failure() }}` (which in GitHub Actions evaluates to `true` when an upstream `needs` job is `cancelled` rather than `failed`!). As a result, `goreleaser` published a partial release with 23 of 25 assets before failing on `[ "$count" -eq 25 ]`.

## Steps

### Step 1: Add pinned Cargo caching to desktop release jobs

In `.github/workflows/release.yml`, add `actions/cache@55cc8345863c7cc4c66a329aec7e433d2d1c52a9 # v6.1.0` (the exact pinned SHA already used in `.github/workflows/desktop.yml`) to:

- `desktop-windows`: cache `~/.cargo/registry/index`, `~/.cargo/registry/cache`, `desktop/app/target`, and `capture/target`, keyed by `release-cargo-${{ runner.os }}-${{ runner.arch }}-x86_64-pc-windows-msvc-${{ hashFiles('rust-toolchain.toml', 'desktop/app/Cargo.lock', 'capture/Cargo.lock') }}`.
- `desktop-linux`: cache `~/.cargo/registry/index`, `~/.cargo/registry/cache`, and `desktop/app/target`, keyed by `release-cargo-${{ runner.os }}-${{ runner.arch }}-linux-${{ hashFiles('rust-toolchain.toml', 'desktop/app/Cargo.lock') }}`.
- `desktop-macos`: cache `~/.cargo/registry/index`, `~/.cargo/registry/cache`, and `desktop/app/target`, keyed per target (`release-cargo-${{ runner.os }}-${{ runner.arch }}-${{ matrix.target }}-${{ hashFiles('rust-toolchain.toml', 'desktop/app/Cargo.lock') }}`) so both host proc-macros and target artifacts are reused.

### Step 2: Raise `desktop-macos` timeout

Raise `desktop-macos` `timeout-minutes` from `60` to `90` so even a completely cold cross-compile of `x86_64-apple-darwin` on `macos-latest` has comfortable headroom.

### Step 3: Gate `goreleaser` on explicit `success` of every required upstream job

Replace `if: ${{ !cancelled() && !failure() }}` on `goreleaser` with:

```yaml
    if: >-
      ${{ !cancelled()
      && needs.tag.result == 'success'
      && (needs.preflight.result == 'success' || needs.preflight.result == 'skipped')
      && needs.binaries.result == 'success'
      && needs.desktop-windows.result == 'success'
      && needs.desktop-linux.result == 'success'
      && needs.desktop-macos.result == 'success' }}
```

This allows `preflight` to be `skipped` on pre-release tags while refusing to start `goreleaser` if any desktop build (including a single matrix entry of `desktop-macos`) fails or is cancelled.

## Verification

- `go test -count=1 ./internal/tools/release/...` (including `TestSecurity_T27_ReleaseWorkflowSigns` proving every `uses:` action in `release.yml` is pinned by 40-char commit SHA with a `# vN` comment).
- YAML syntax validation of `.github/workflows/release.yml`.
- Markdown lint (`markdownlint-cli2`) exits 0.

## Done criteria

- [x] Pinned `actions/cache` added to `desktop-windows`, `desktop-linux`, and `desktop-macos` in `.github/workflows/release.yml`
- [x] `desktop-macos` `timeout-minutes` raised to `90`
- [x] `goreleaser` `if:` requires explicit `success` from `binaries`, `desktop-windows`, `desktop-linux`, `desktop-macos` and `success`/`skipped` from `preflight`
- [x] `go test -count=1 ./internal/tools/release/...` passes
