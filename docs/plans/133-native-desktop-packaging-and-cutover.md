# 133: Native desktop: single-binary packaging, tray service, updater and Wails cutover

## Goal

The distributed Stuarty Desktop installer ships a standalone native Rust + Slint executable (`stuarty-desktop.exe` / `.app` / `.AppImage`) with no WebView runtime, no bundled `stuarty.exe` web server process, native system tray + background scheduled-post runner, signed auto-updater, and clean retirement of the old Wails WebView shell (already preserved on `legacy/wails-v3-webview`) while keeping the web/Docker `stuarty` server binary intact.

## Context and related decisions

- Author decision D-175 (2026-12-02) and ADR-0055.
- SDD-009 (releases, installers, signed update feed), SDD-027 (native desktop UI), epics 21 (background service & tray), 100 (silent Windows processes), 101 (explicit web-localhost installer naming & desktop auto-updater), 43 (macOS/Linux desktop).

## Scope

- `desktop/native/src/tray/` (system tray icon, recording indicator, Open / Pause publishing / Quit with pending-posts warning, start-at-sign-in toggle bridged to `desktop/service`).
- `desktop/native/src/updater/` (in-app update control & auto-update toggle bridged to `desktop/update` signed feed & watchdog rollback).
- Packaging updates in `desktop/packaging/windows/stuarty-desktop.iss`, `desktop/packaging/macos/`, `desktop/packaging/linux/` and `.github/workflows/installers.yml` (separate review commit per `REVIEW.md` item 9) so desktop installers bundle the native Slint binary (plus pinned LGPL FFmpeg and third-party licence notices) instead of Wails + child `stuarty.exe`.
- Retirement of `desktop/shell/app` (Wails WebView shell, preserved on `legacy/wails-v3-webview`) once all parity checks pass, keeping `web/` and the `stuarty` web/CLI/MCP/Docker binary untouched.
- Documentation and site updates (`docs/`, `site/content/docs/`).

## Out of scope

- Removing `web/` or `stuarty-web-localhost-X-Y-Z` installers (the web/VPS/Docker product stays supported per D-175).
- Code signing keys or publishing a live GitHub release (author action).

## Dependencies

- Epics 130, 131 and 132 (all native desktop screens and editors complete and reviewed).

## Technical design

1. **Standalone native desktop package.** The installed desktop app ships the Rust + Slint executable (`stuarty-desktop`), its native bridge runtime if separate, external LGPL FFmpeg binaries and third-party licence notices. No `stuarty.exe` HTTP server process is spawned and no WebView2 runtime check is required.
2. **Background service and tray.** Reuses `desktop/service` startup registration and runs the publishing scheduler while hidden in the tray, showing pending scheduled posts on Quit and a red tray indicator while capturing.
3. **Signed auto-updater.** Reuses `desktop/update` (Ed25519 signature check, SHA-256 verification, watchdog rollback) wired to the native Login and sidebar footer controls (epic 101).
4. **CI workflow separation.** Any edits to `.github/workflows/` or smoke scripts live in a dedicated commit flagged for author review (`REVIEW.md` item 9).

## Tasks

- [ ] 1. Wire `desktop/service` (start-at-sign-in, tray menu, recording indicator, close-to-tray) and `desktop/update` (signed feed check, progress dialog, watchdog rollback) into `desktop/native/`. Verify: `cd desktop/native && cargo test tray && cargo test updater` passes.
- [ ] 2. Update Windows/macOS/Linux desktop packaging scripts to package the standalone Slint desktop without Wails or child `stuarty.exe`, preserving `THIRD_PARTY_NOTICES.md`, `licenses/` and LGPL FFmpeg. Verify: Windows `.iss` consistency tests and packaging lint checks pass.
- [ ] 3. Run full parity checklist comparing native desktop against every section of SDD-027, verify zero regressions in the `stuarty` web/CLI/MCP/Docker binary, and retire `desktop/shell/app`. Verify: `go build ./...`, `cd desktop/native && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test && cargo deny check`, `task lint`, `task test`, and `task test:web` pass.
- [ ] 4. Update user guides and documentation site (`site/content/docs/`, `site/content/last-updated.json`) to describe the standalone native desktop binary alongside the web/Docker server. Verify: `task lint:site` and `task lint:md` exit 0.

## Test strategy

- Unit tests for tray state transitions, pending-post quit warning, startup registry wiring (in-memory), update watchdog recovery, and installer script consistency.
- Manual Windows installer smoke check documented in `development/QUESTIONS.md` for the author (Inno Setup).

## Acceptance criteria

1. `stuarty-desktop.exe` launches standalone with no `stuarty.exe` HTTP server beside it, no WebView2 dependency, and zero TCP ports opened by default.
2. Tray icon, close-to-tray background scheduler, recording indicator and signed auto-updater pass all automated tests.
3. The web/CLI/MCP/Docker `stuarty` binary and `web/resources/` continue building and passing all existing Go, Vitest and Playwright tests unchanged.
4. `cd desktop/native && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test && cargo deny check`, `go test ./desktop/nativebridge/...`, `task lint`, `task test`, `task test:web`, `go run ./internal/tools/threatcheck`, and `go run ./internal/tools/surfacebudget` exit 0.

## Risks and mitigation

- **Breaking macOS/Linux builds without local hardware.** Mitigation: document macOS/Linux verification cleanly in `Not verified` (epic 43) and keep platform-specific modules isolated.
- **STOP** before editing `.github/workflows/` in the same commit as product code (`REVIEW.md` item 9) or if uninstall scripts could touch the author's installed app.

## Size

M

## Hand-off for review

Commits, packaging diff, parity checklist, Rust and Go test outputs, binary size report, and manual installer verification steps for the author.
