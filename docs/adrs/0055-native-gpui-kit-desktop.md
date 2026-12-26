# ADR-0055: Native GPUI Kit desktop application; browser SPA, Wails shell, Slint and Docker deployment retired

- Status: **Accepted** (2026-12-26; enacted in v0.66.0)
- Deciders: author
- Supersedes: ADR-0041, ADR-0023, ADR-0013
- Amends: ADR-0001 (adds `desktop/app/`), ADR-0007 (thin-client UI is native GPUI Kit instead of a browser SPA), ADR-0029 (desktop preview renders through the Go/Rust core and native GPUI instead of WebCodecs/WebGPU inside a WebView)
- Keeps intact: ADR-0002 (pure Go command core), ADR-0008 (one `service.Service` boundary), ADR-0015 and ADR-0043 (MCP), ADR-0016 (CLI), ADR-0017 (local HTTP JSON API), ADR-0032 (outbound gate, human approvals, no telemetry), ADR-0033 (encrypted local vault), ADR-0047 (vukem framework for the local server), ADR-0052 and ADR-0053 (local account and encrypted workspace)
- Links: `AGENTS.md`, `STATUS.md`, `design/README.md`, SDD-012, SDD-007, SDD-009

## Context

Under ADR-0041, Stuarty maintained one React/TypeScript browser UI (`web/resources/js/`) served by the Go server (`web/`) for both Docker/VPS network deployment and a Wails v3 system-webview desktop shell (`desktop/shell/`). Over releases v0.30.0 through v0.65.0, that stack accumulated structural friction for a local-first creative studio:

1. **WebView and browser constraints.** System WebViews differ across operating systems (WebView2 on Windows, WKWebView on macOS, WebKitGTK on Linux), lack uniform WebGPU/WebCodecs guarantees, require browser-session workarounds for local file paths and native screen capture, and add a JavaScript/Bun/Playwright toolchain alongside Go and Rust.
2. **Double surface overhead.** Supporting both a public/VPS Docker deployment (Caddy, remote auth, MediaRecorder browser upload) and a native desktop app expanded the security surface, release matrix, and maintenance cost while real usage focused on running Stuarty locally on a creator's workstation.
3. **Native Rust already in the repository.** Stuarty already ships native Rust crates for pixel rendering (`renderer/`), native OS capture (`capture/`, ADR-0049), and local AI inference (`aihelper/`, ADR-0050).

During v0.66.0, the author evaluated native Rust GUI toolkits (including brief Slint experiments) and adopted **[GPUI Kit](https://gpui-kit.com/)** (`gpui-kit`, `gpui-base`, `gpui-component`, `gpui-kit-assets`) for a GPU-accelerated, native desktop studio.

## Decision

1. **Stuarty is a native desktop-only application built in Rust with GPUI Kit (`desktop/app/`, crate `stuarty-desktop`).** All 25 studio screens are designed design-first in FigCraft (`design/system/` and `design/desktop/` in Ink Dark and Paper Light themes) and implemented natively in `desktop/app/`.
2. **The browser SPA, Wails shell, Slint experiments, and Docker/VPS web deployment are retired.** The complete legacy web version (v0.65.0) is preserved read-only on the `legacy-web` branch. On `main` and release branches from v0.66.0 onward, browser frontend bundles (`web/resources/js/`), Wails WebView (`desktop/shell/`), Slint files, and Docker/VPS deployment artifacts are removed and not reintroduced.
3. **The Go command core and local-first multi-surface architecture remain intact.** Every domain rule stays in pure Go (`core/`), mediated by `service.Service` (`service/`) and exposed through the local Go server (`web/`, built on vukem per ADR-0047). The GPUI Kit desktop application spawns and talks to the local `stuarty` server over loopback (`127.0.0.1`) via the same HTTP JSON API that backs the CLI and MCP server.
4. **Thin-client rules remain binding.** Per ADR-0007 and SDD-012 section 1, `desktop/app/` never computes edit results, timeline invariants, or optimistic mutations; it renders confirmed state returned by the Go core and sends commands.
5. **Local-first privacy and manual update flow.** Opening `stuarty-desktop` opens zero outbound network connections (ADR-0032). Checking for updates is a manual user action in **Settings → Updates** against official GitHub Releases, verified before installation.
6. **Rust quality bar.** All Rust crates (`desktop/app/`, `renderer/`, `capture/`, `aihelper/`) follow the pinned stable toolchain in `rust-toolchain.toml`, committed `Cargo.lock`, approved dependencies in `.agents/rules/rust.md`, and the `cargo fmt --check`, `cargo clippy --all-targets -- -D warnings`, `cargo test`, and `cargo deny check` gate.

## Alternatives

- **Keep the React SPA + Wails v3 shell (ADR-0041).** Rejected: preserves WebView fragmentation across platforms, browser media/file limitations, and parallel frontend/Docker maintenance.
- **Move to Electron.** Rejected: bundles a full Chromium runtime and Node/JavaScript process model when the repository already uses Rust for performance-critical native layers.
- **Use Slint.** Evaluated and retired: GPUI Kit provides native GPU-accelerated composition, rich dock/resizable/table/editor primitives (`gpui-component`), and direct alignment with Stuarty's desktop studio layout.
- **Rewrite the Go command core in Rust.** Rejected: `core/`, `engine/`, `service/`, SQLite migrations, MCP, CLI, and contract tests are mature and tested; keeping Go as the single authoritative core preserves multi-surface parity without a risky rewrite.

## Consequences

Positive: one native GPU-accelerated desktop UI with zero WebView inconsistencies, direct access to native file dialogs and OS capture helpers, smaller maintenance surface with browser/Docker deployment retired, and unchanged Go core + CLI + MCP parity.

Negative: browser-only and VPS/Docker self-hosted web access are no longer maintained on `main` (users needing them remain on `legacy-web`), and desktop contributors need the Rust toolchain pinned in `rust-toolchain.toml` in addition to Go.
