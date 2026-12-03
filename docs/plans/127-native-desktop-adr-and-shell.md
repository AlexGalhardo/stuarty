# 127: Native standalone desktop: ADR-0055, specification and Rust+GPUI shell

## Goal

A creator can run a single native Stuarty desktop executable built with Rust and GPUI — with no browser, no WebView and no mandatory localhost HTTP server — opening directly over the local workspace through `service.Service` via a local in-process or pipe bridge, with native GPU rendering, theming, both languages, navigation and local account login.

## Context and related decisions

- Author decision D-175 (2026-12-02): build a 100% native standalone desktop application in **Rust + GPUI + `gpui-kit`** (`https://gpui-kit.com/`, Apache-2.0, GPU-accelerated native rendering across Windows DirectX/Blade, macOS Metal and Linux Vulkan), calling `service.Service` in Go without a browser, WebView or mandatory localhost TCP server, while keeping the web UI (`web/resources/`) in parallel for Docker/VPS self-hosted deployments. The Wails v3 WebView implementation is preserved on `legacy/wails-v3-webview`.
- Supersedes [ADR-0041](../adrs/0041-one-web-ui-and-the-wails-shell.md) (one web UI / Wails shell) and amends [ADR-0023](../adrs/0023-desktop-shell-deferred.md), [ADR-0030](../adrs/0030-desktop-gio-editor.md) and `AGENTS.md` section 3 rule 5 (allowing Rust in `desktop/native/` as the presentation layer only, while keeping every domain rule strictly in `core/` Go).
- Preserves [ADR-0002](../adrs/0002-command-core-in-go.md) and [ADR-0008](../adrs/0008-service-layer-boundary.md) (every rule lives in `core/`; every UI action calls `service.Service`), [ADR-0029](../adrs/0029-rust-renderer-in-wasm.md) (one pixel renderer in `renderer/` — now callable natively in Rust from `desktop/native/` with zero WASM overhead while keeping WASM for browser/export), [ADR-0032](../adrs/0032-no-egress-and-approvals.md), [ADR-0033](../adrs/0033-secret-vault.md), [ADR-0052](../adrs/0052-local-account-and-encrypted-workspace.md), and [ADR-0053](../adrs/0053-encrypted-library-documents-and-log.md).
- Reserves **SDD-027** (`docs/sdds/027-native-desktop-ui.md`) for the native desktop UI architecture, Rust-to-Go `service.Service` bridge protocol, thin-client enforcement, security model and widget design tokens.

## Scope

- `docs/adrs/0055-native-standalone-desktop-in-gpui.md` (proposed in task 1; **STOP** for author approval before any code or crate dependency): pins exact Rust crates (`gpui` and `gpui-kit` from `https://gpui-kit.com/`, `Cargo.lock` committed, Apache-2.0/MIT only — zero GPL via `cargo deny check`), defines the Rust↔Go bridge (embedded Go `c-archive`/`c-shared` or framed local IPC pipe with zero TCP port by default), updates `.agents/rules/rust.md`, and amends `AGENTS.md` rule 5.
- `docs/sdds/027-native-desktop-ui.md` and amendments to `docs/sdds/007-security-model.md` (privileged-person actor over the native bridge, single-instance workspace lock, optional opt-in local MCP/CLI bridge, zero unintended egress).
- Native Rust workspace `desktop/native/` (`Cargo.toml`, `Cargo.lock`, `deny.toml`, `src/app/`, `src/bridge/`, `src/theme/`, `src/i18n/`, `src/shell/`) plus Go bridge package `desktop/nativebridge/` (exposing `owner.Open` and `service.Service` to `desktop/native/` with zero HTTP/TCP server).
- Design-system tokens (dark/light from `docs/design-system.md` mapped onto `gpui-kit` theme tokens), `gpui-kit` component wrappers (buttons, inputs with placeholders and FieldHelp tooltips, dialogs, menus, lists, docks, error banners), EN/pt-BR localization reading `web/resources/lang/*.json` directly (single source of truth), sidebar + top bar + back navigation stack, and local account login/lock/recovery screens.

## Out of scope

- Deleting or altering `web/resources/` or `desktop/shell/app` (Wails stays working until epic 133 cutover).
- Video/image/sound editors, media playback, screen recording studio, and platform screens (epics 128 to 132).
- Any domain rule inside Rust (`desktop/native/` computes no edit results, validation rules, approvals or cost ceilings).
- Replacing the `stuarty` web/CLI/MCP/Docker binary.

## Dependencies

- Author approval of ADR-0055, the amendment to `AGENTS.md` rule 5, and the exact pinned Rust crates in `.agents/rules/rust.md` (task 1 STOP).

## Technical design

1. **Zero browser, zero HTTP server.** `desktop/native/` compiles to a standalone native GPU executable (`stuarty-desktop.exe` on Windows, `.app` on macOS, binary on Linux) using GPUI (`DirectX`/`Blade` on Windows, `Metal` on macOS, `Vulkan` on Linux). No WebView2, no WKWebView, no WebKitGTK, no Node/Bun runtime and no localhost HTTP server are started for the desktop UI.
2. **Rust↔Go `service.Service` bridge (`desktop/nativebridge/`).** ADR-0055 compares the two zero-TCP options — (a) in-process Go shared/static library (`-buildmode=c-archive`/`c-shared`) linked into the binary, vs (b) a private stdio/named-pipe framed JSON-RPC bridge to an embedded/bundled Go engine — and selects the cleanest deterministic cross-platform option. In both options: zero TCP ports open by default, workspace resolution checks `workspace.Release` (VV-421), single-instance lock is held, and every call passes through `service.Service` with explicit privileged-person or locked context (ADR-0052).
3. **Optional local agent/CLI bridge.** Only when the user opts in for external MCP/CLI agents to reach the open workspace does an authenticated local transport open, documented in ADR-0055 and SDD-007.
4. **Strict thin client.** `desktop/native/` never touches SQLite, vault keys or `core/` mutation rules: it renders view models from `service.Service`, listens to domain events over the bridge, and sends commands. A static check (`cargo test` / lint script) enforces the boundary.
5. **Single translation catalogue.** `desktop/native/src/i18n/` loads `web/resources/lang/en.json` and `web/resources/lang/pt-BR.json` and formats placeholders and error codes (`E_*`, `L_*`, `X_*`) identically to the web UI.
6. **Rust quality gate.** `desktop/native/` obeys `.agents/rules/rust.md`: pinned stable toolchain in `rust-toolchain.toml`, `Cargo.lock` committed, `cargo fmt --check`, `cargo clippy --all-targets -- -D warnings`, `cargo test`, and `cargo deny check` (zero GPL/nonfree crates).

## Tasks

- [ ] 1. Write `docs/adrs/0055-native-standalone-desktop-in-gpui.md` (exact pinned GPUI crates, licence audit, Rust↔Go bridge choice, Linux/macOS/Windows GPU requirements, security model, and amendment to `AGENTS.md` rule 5 and `.agents/rules/rust.md`) and `docs/sdds/027-native-desktop-ui.md` + SDD-007 updates. **STOP: the author approves ADR-0055 and the crate pins before task 2.** Verify: `task lint:md` and `go run ./internal/tools/threatcheck` exit 0.
- [ ] 2. Initialize `desktop/native/` (with `Cargo.lock` and `deny.toml`) and `desktop/nativebridge/` (Go `owner.Open` lifecycle, single-instance lock, clean shutdown, zero TCP sockets by default). Verify: `go test ./desktop/nativebridge/...` and `cd desktop/native && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test && cargo deny check` exit 0.
- [ ] 3. Implement `desktop/native/src/theme/` (dark/light tokens from `docs/design-system.md`, typography, focus ring, base widgets with `FieldHelp` tooltips) and `desktop/native/src/i18n/` reading `web/resources/lang/*.json` with localized error formatting. Verify: `cd desktop/native && cargo test theme i18n` passes.
- [ ] 4. Implement the GPUI shell (sidebar, top bar, breadcrumb, back navigation stack, theme and language toggles, status/error toasts) and local account screens (first-run sign-up, login, lock screen, password recovery, account switch) over the `service.Service` bridge. Verify: `cd desktop/native && cargo test shell auth` passes with GPUI headless test context.
- [ ] 5. Add security tests (locked-studio isolation, sealed fields inaccessible while locked, zero TCP sockets bound by default, VV-421 release workspace guard, single-instance guard) and run all checks. Verify: every command of acceptance criterion 5 exits 0.

## Test strategy

- GPUI headless test context (`#[gpui::test]`) exercising every shell state, keyboard traversal, theme toggle, language switch and lock/unlock flow without requiring a physical monitor.
- Go bridge integration tests in `desktop/nativebridge/` over a real temporary workspace with `STUARTY_MASTER_KEY_FILE`.
- Security tests (`TestSecurity_`) proving zero listening sockets by default, `E_LOCKED` enforcement, sealed-field protection, and zero GPL dependencies (`cargo deny check`).

## Acceptance criteria

1. ADR-0055 and the crate pins are approved by the author before any code or `Cargo.toml` commit, and `cargo deny check` proves zero GPL/nonfree dependencies.
2. `desktop/native/` builds a native GPUI desktop binary that opens over `desktop/nativebridge/` (`owner.Open`) with no browser, no WebView2, and zero listening TCP ports by default (verified by test).
3. Local account login, lock, unlock, recovery, theme switch (dark/light), language switch (EN/pt-BR), sidebar navigation and back stack all work over `service.Service` with zero domain logic in Rust.
4. `TestSecurity_` tests prove locked-studio isolation, zero outbound connections by default, and workspace release safety (VV-421).
5. `cd desktop/native && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test && cargo deny check`, `go test ./desktop/nativebridge/...`, `go test -run TestSecurity_ ./...`, `task lint`, `go run ./internal/tools/threatcheck`, and `go run ./internal/tools/surfacebudget` exit 0.

## Risks and mitigation

- **GPUI pre-1.0 API churn and Windows GPU driver edge cases.** Mitigation: pin exact crate versions in `Cargo.lock`, isolate GPUI primitives behind `desktop/native/src/theme/`, and test on real Windows hardware. **STOP** if pinned GPUI fails to compile on the repository's pinned `rust-toolchain.toml` on Windows.
- **Accessibility and IME maturity in GPUI.** Mitigation: document current AccessKit/IME support and gaps honestly in ADR-0055 and SDD-027 before task 2.
- **Domain logic leaking into Rust.** Mitigation: `desktop/native/` holds only view state and bridge calls; every domain rule stays in Go `core/`. **STOP** if any feature would duplicate a `core/` rule in Rust.

## Size

L

## Hand-off for review

ADR-0055, SDD-027, commits, `cargo deny check` licence report, zero-TCP-port proof, GPUI headless and bridge test results, and what was not tested on macOS/Linux.
