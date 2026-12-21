# Rust

Rust powers Stuarty's performance-critical native components: the **GPUI Kit** desktop GUI (`https://gpui-kit.com/`), the pixel renderer in `renderer/` (ADR-0029), the native capture helper in `capture/` (ADR-0049), and the local AI helper in `aihelper/` (ADR-0050).

## 0. Mandatory BeautifulRust Skills (Every Session)

At the start of every session that touches Rust code, agents MUST load and apply the two installed skills from `https://github.com/morganlinton/BeautifulRust`:

- **Authoring & refactoring**: `.agents/skills/rust-best-practices/SKILL.md` (and `.agents/skills/rust-best-practices/references/`).
- **Code review & pre-commit audit**: `.agents/skills/rust-review/SKILL.md`.
- Follow `.agents/workflows/rust-session-start.md` on every Rust session.

## Rules

1. **Scope & Architecture.** Rust lives in the GPUI Kit desktop application, `renderer/`, `capture/`, and `aihelper/`. The command core (`core/`), frame plan (`core/plan`), and service rules (`service/`) stay pure and authoritative; the GPUI desktop UI, CLI, and MCP remain thin adapters over the service layer, and `renderer/` never reads documents or decides frame plans (AGENTS.md rules 1 and 5). Slint and WebView/Wails shells are retired (preserved in `legacy-web`).
2. **Toolchain & Dependencies.** Use the stable Rust toolchain pinned in `rust-toolchain.toml` (`rustfmt`, `clippy`). Commit `Cargo.lock` and pin crate versions cleanly. Approved families:
   - Desktop UI: `gpui-kit` (and its workspace crates `gpui`, `gpui-base`, `gpui-component`, `gpui-kit-assets`, `gpui-platform`).
   - `renderer/`: `wgpu`, `wasm-bindgen`, `bytemuck`, `cargo-deny`, `harfrust`, `skrifa`, `unicode-bidi`, `unicode-linebreak`, `unicode-script` (D-035, P5-RND-006).
   - `capture/`: `windows-capture`, `wasapi`, `cpal`, `windows` (ADR-0049, D-142).
   - `aihelper/`: `ort` with `load-dynamic` (ADR-0050, D-139, D-141).
   - Any other external dependency requires the author's approval (AGENTS.md rule 9). No GPL or unknown-licence crates.
3. **Mandatory Verification Gate.** Before every commit touching any Rust crate, run:
   - `cargo fmt --check`
   - `cargo clippy --all-targets -- -D warnings`
   - `cargo test`
   - `cargo deny check` (for crates with `deny.toml`)
   - Review the diff against `.agents/skills/rust-review/SKILL.md`.
4. **Safety & Error Handling.** Make invalid states unrepresentable; avoid `unwrap()` / `expect()` / panicking indexing on reachable runtime paths. No `unsafe` outside reviewed boundary/FFI modules, and every `unsafe` block MUST carry a `// SAFETY:` comment. Never place `#![deny(warnings)]` in source files (enforce warnings-as-errors via `clippy -- -D warnings`).
5. **Deterministic Renderer CPU Path.** In `renderer/`, the CPU path is the truth and must remain bit-exact across Linux, macOS, Windows, and WebAssembly: integer/fixed-point arithmetic for pixel output, no `HashMap` iteration order leaking into output, and changes proven via `.agents/skills/renderer-parity/`.
6. **No cgo.** Go reaches the renderer via `wazero` or child process boundaries, never cgo.
7. **Input Validation at Boundaries.** Validate every frame plan, decoded frame, IPC payload, and font with explicit limits, returning typed errors instead of panicking.
8. **Reproducible Renderer Builds.** Keep `scripts/build-renderer.sh` reproducible (`SOURCE_DATE_EPOCH`, `--remap-path-prefix`).
