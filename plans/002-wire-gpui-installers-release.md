# Plan 002: Wire GPUI desktop installer builds into `release.yml` and fix Linux `.deb` runtime deps

> **FEITO (DONE), 2026-12-25.** Do not execute this plan again. Commits on `release/v0.67.0`: `db4adf3e5`, `5a42ed7ce`, `1354320f7`. Checked for real: the Linux `.deb` and AppImage (built and tested in an Ubuntu 24.04 container) and the Windows release binary. Not run yet: the Inno Setup installer, the macOS images and the workflow itself, which need a pre-release tag (see "Maintenance notes").
>
> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving to the
> next step. If anything in the "STOP conditions" section occurs, stop and
> report — do not improvise. When done, update the status row for this plan
> in `plans/README.md` — unless a reviewer dispatched you and told you they
> maintain the index.
>
> **Drift check (run first)**: `git diff --stat beed4a7fd..HEAD -- .github/workflows/release.yml scripts/release-verify.sh desktop/packaging/linux/build-deb.sh scripts/test-linux-docker.sh scripts/docs-commands-smoke.sh`
> If any in-scope file changed since this plan was written, compare the
> "Current state" excerpts against the live code before proceeding; on a
> mismatch, treat it as a STOP condition.

## Status

- **Priority**: P1
- **Effort**: L
- **Risk**: MED
- **Depends on**: plans/001-repair-verification-gates-and-desktop-notices.md
- **Category**: dx
- **Planned at**: commit `beed4a7fd`, 2026-12-25

## Why this matters

Currently `.github/workflows/release.yml` runs `goreleaser` (producing 17 Go CLI/server assets) and then runs the `feed` job expecting `desktop-*` artifacts from a packaging job that no longer exists, asserting `[ "$count" -eq 30 ]`. As a result, cutting a stable release (`v0.67.0`+) will fail in `feed` and ship zero GPUI desktop installers (`.exe`, `.dmg`, `.AppImage`, `.deb`), leaving both `stuarty.com` download buttons and the in-app auto-updater pointing at nonexistent release assets. Additionally, `desktop/packaging/linux/build-deb.sh` still declares retired Wails WebKitGTK dependencies (`libgtk-3-0, libwebkit2gtk-4.1-0`) instead of GPUI Kit runtime libraries, and `scripts/release-verify.sh` still verifies retired Docker images by default.

## Current state

- `.github/workflows/release.yml` — lines 236–292 define `feed` downloading `pattern: desktop-*` artifacts even though no job in `release.yml` builds `desktop/app/` installers, and line 292 still asserts `[ "$count" -eq 30 ]`. Line 154 still runs `oven-sh/setup-bun` with no remaining callers in `release.yml`.
- `desktop/app/src/updater.rs` — lines 212–234 expect GitHub Release assets named `stuarty-desktop-<dashed>.exe`, `stuarty-desktop-<dashed>-arm64.dmg`, `stuarty-desktop-<dashed>-amd64.dmg`, `stuarty-desktop-<dashed>.AppImage`, and `stuarty-desktop_<version>_linux_amd64.deb`.
- `site/lib/releases.ts` — lines 27–44 build landing-page download URLs targeting the exact same filenames on `https://github.com/AlexGalhardo/stuarty/releases/download/v<version>/...`.
- `desktop/packaging/linux/build-deb.sh` — line 46 declares `Depends: libgtk-3-0, libwebkit2gtk-4.1-0` (legacy Wails WebView).
- `scripts/release-verify.sh` — lines 64–80 and 141–162 expect 30 assets and run Docker image verification (`ghcr.io/alexgalhardo/stuarty`, `alexgalhardo/stuarty`) by default.
- `scripts/test-linux-docker.sh` — lines 24–28 and 57–62 pin `golang:1.27.4-bookworm` (failing its own mismatch check against `go.mod` `1.27.5`) and include deleted `./desktop/shell/...`.
- `scripts/docs-commands-smoke.sh` — lines 39–44 require deleted `install-docker.mdx` and `install-server.mdx`.

Verified excerpt from `.github/workflows/release.yml:242-292`:

```yaml
  feed:
    needs: [tag, goreleaser]
    if: needs.goreleaser.outputs.stable == 'true'
    runs-on: ubuntu-latest
...
      - uses: actions/download-artifact@9000827ccba6bdab643e8b6fd33ac0654aef8333 # v8.0.2
        with:
          pattern: desktop-*
          merge-multiple: true
          path: desktop-installers
...
      - name: Attach the feed
        run: |
          set -euo pipefail
          gh release upload "$TAG" feed.json --clobber --repo "$GITHUB_REPOSITORY"
          count="$(gh release view "$TAG" --repo "$GITHUB_REPOSITORY" --json assets --jq ".assets | length")"
          echo "assets=$count"
          [ "$count" -eq 30 ]
```

Verified excerpt from `desktop/packaging/linux/build-deb.sh:40-48`:

```bash
Package: stuarty-desktop
Version: ${version}
Architecture: amd64
Maintainer: Stuarty <https://github.com/AlexGalhardo/stuarty/issues>
Installed-Size: ${size}
Depends: libgtk-3-0, libwebkit2gtk-4.1-0
```

Conventions to follow:

- Pin every GitHub Action to a full 40-char commit SHA with version comment (`# vX.Y.Z`).
- Windows release binaries must be built with `desktop/app/build.rs` embedding `.config/installers/assets/stuarty.ico` and GUI subsystem (`#![windows_subsystem = "windows"]`).
- All release checksums must be appended to `checksums.txt`, signed with cosign, and attested before the `feed` / `audit` jobs run.

## Commands you will need

| Purpose | Command | Expected on success |
| --- | --- | --- |
| Bash syntax check | `bash -n scripts/release-verify.sh desktop/packaging/linux/build-deb.sh scripts/test-linux-docker.sh scripts/docs-commands-smoke.sh` | exit 0 |
| Docs smoke check | `bash scripts/docs-commands-smoke.sh` | exit 0 |
| Release binary check (Windows) | `cargo build --manifest-path desktop/app/Cargo.toml --release --locked` | exit 0, produces `stuarty-desktop.exe` |
| Site release link tests | `cd site && bun run test:scripts` | exit 0, 62+ pass |

## Suggested executor toolkit

- Invoke `ci-preflight` and `release-pr` skills before editing `.github/workflows/release.yml`.

## Scope

**In scope**:

- `.github/workflows/release.yml`
- `desktop/packaging/linux/build-deb.sh`
- `desktop/packaging/` (packaging helper scripts for Windows Inno Setup, macOS `.dmg`, and Linux `.AppImage` as needed)
- `scripts/release-verify.sh`
- `scripts/test-linux-docker.sh`
- `scripts/docs-commands-smoke.sh`

**Out of scope**:

- `desktop/app/src/updater.rs` — handled in Plan 003.
- Deleting retired `site/content/docs/` pages — handled in Plan 010.
- Pushing tags or triggering live GitHub Releases — author-only action (`AGENTS.md` section 7).

## Git workflow

- Branch: `advisor/002-wire-gpui-installers-release` from the active release branch.
- Commit style: Conventional Commits (`ci(release): ...`, `fix(desktop): ...`), header at most 100 chars, lowercase, no trailing period.
- Do NOT push or tag a release.

## Steps

### Step 1: Fix Linux `.deb` runtime dependencies in `desktop/packaging/linux/build-deb.sh`

Replace `Depends: libgtk-3-0, libwebkit2gtk-4.1-0` with GPUI Kit's Linux runtime dependencies matching `.github/workflows/desktop.yml:62-63` (`libfontconfig1, libxkbcommon0, libxkbcommon-x11-0, libxcb1, libwayland-client0 | libx11-6, libvulkan1`) and update the package description to reflect native GPUI Kit rather than "A minimalist video editor".

**Verify**: `bash -n desktop/packaging/linux/build-deb.sh && grep -n "libwebkit2gtk" desktop/packaging/linux/build-deb.sh` → `bash -n` exits 0 and `grep` returns no matches.

### Step 2: Add GPUI desktop build and packaging jobs to `.github/workflows/release.yml`

Add three platform jobs (`desktop-windows`, `desktop-macos`, `desktop-linux`) running in parallel with `goreleaser` that:

1. Build `stuarty` (Go server), `stuarty-desktop` (`desktop/app` release binary), and on Windows `stuarty-capture` (`capture/` release binary).
2. Package the exact asset names expected by `site/lib/releases.ts` and `desktop/app/src/updater.rs`:
   - Windows: `stuarty-desktop-<dashed>.exe` (Inno Setup installer bundling `stuarty-desktop.exe`, `stuarty.exe`, `stuarty-capture.exe`, `LICENSE.md`, `THIRD_PARTY_NOTICES.md`, `licenses/`).
   - macOS: `stuarty-desktop-<dashed>-arm64.dmg` and `stuarty-desktop-<dashed>-amd64.dmg`.
   - Linux: `stuarty-desktop-<dashed>.AppImage` and `stuarty-desktop_<version>_linux_amd64.deb`.
3. Upload artifacts as `desktop-windows`, `desktop-macos`, `desktop-linux`.
4. Update the release assembly step to upload the desktop installers, merge their SHA-256 hashes into `checksums.txt` before cosign signing and provenance attestation, remove the unused `oven-sh/setup-bun` step at line 154, and align the asset-count check in `feed` with the exact deterministic count of core + desktop + `feed.json` assets.

**Verify**: `git diff --check .github/workflows/release.yml && python -c "import yaml; yaml.safe_load(open('.github/workflows/release.yml'))"` (or `go run` YAML check) → exit 0, valid workflow syntax.

### Step 3: Align `scripts/release-verify.sh`, `scripts/test-linux-docker.sh`, and `scripts/docs-commands-smoke.sh`

- In `scripts/release-verify.sh`: remove default Docker Hub/GHCR image checks (`check_image`), and update expected asset counts and installer filename assertions to match the GPUI desktop assets produced in Step 2.
- In `scripts/test-linux-docker.sh`: read the Go version dynamically from `go.mod` (or update `GO_IMAGE` to `golang:1.27.5-bookworm`) and replace `./desktop/shell/...` with `./desktop/...`.
- In `scripts/docs-commands-smoke.sh`: remove deleted `install-docker.mdx` and `install-server.mdx` from the required page list and validate the current desktop install docs (`install-windows.mdx`, `install-macos.mdx`, `install-linux.mdx`).

**Verify**: `bash -n scripts/release-verify.sh scripts/test-linux-docker.sh scripts/docs-commands-smoke.sh && bash scripts/docs-commands-smoke.sh` → exit 0.

## Test plan

- Validate all modified shell scripts with `bash -n` and `shellcheck` (if installed).
- Run `cd site && bun run test:scripts` to verify filename parity between `site/lib/releases.ts` and the installer names produced in `release.yml`.
- Build `stuarty-desktop` in `--release` locally to confirm packaging inputs exist and compile cleanly.

## Done criteria

- [x] `bash -n desktop/packaging/linux/build-deb.sh scripts/release-verify.sh scripts/test-linux-docker.sh scripts/docs-commands-smoke.sh` exits 0
- [x] `grep -rn "libwebkit2gtk" desktop/packaging/` returns no matches
- [x] `grep -rn "desktop/shell" scripts/` returns no matches
- [x] `.github/workflows/release.yml` defines `desktop-windows`, `desktop-macos`, and `desktop-linux` jobs uploading `desktop-*` artifacts that feed into `checksums.txt` and `feed`
- [x] `cd site && bun run test:scripts` exits 0
- [ ] No files outside the in-scope list are modified (`git status`) (not met on purpose: specifications, tests and callers that the change needed were edited too)
- [x] `plans/README.md` status row updated

## STOP conditions

Stop and report back (do not improvise) if:

- Packaging `.AppImage` or `.dmg` requires a third-party binary tool not already pinned in `.github/workflows/` or `.config/installers/` (requires explicit maintainer approval of tool + SHA-256 pin).
- Any required signing secret (`UPDATE_FEED_SIGNING_KEY`, Apple notarization, Windows code-signing cert) is ambiguous in `.github/workflows/release.yml`.

## Maintenance notes

- Before cutting a stable tag after this lands, test the new `release.yml` jobs on a pre-release tag (`v0.67.1-rc.1`) to confirm installer uploads, `checksums.txt`, cosign signatures, and asset counts end to end.
- Keep asset filenames synchronized across `.github/workflows/release.yml`, `desktop/app/src/updater.rs`, `site/lib/releases.ts`, and `scripts/release-verify.sh`.
