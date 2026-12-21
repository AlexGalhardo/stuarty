# Stuarty

The team protocol, repository layout, and project rules are in `AGENTS.md`. Read it first, then `STATUS.md` and `.agents/README.md`.

@AGENTS.md

## Mandatory Session-Start Skills (BeautifulRust)

At the start of **every session** touching Rust code (GPUI Kit desktop UI, `renderer/`, `capture/`, `aihelper/`), ALWAYS load and follow both installed skills from `https://github.com/morganlinton/BeautifulRust`:

- `.agents/skills/rust-best-practices/SKILL.md` (plus `references/` when needed) for all Rust authoring and refactoring.
- `.agents/skills/rust-review/SKILL.md` for auditing every Rust diff before commit or hand-off.
- `.agents/skills/gpui-kit-desktop/SKILL.md` for all GPUI Kit native desktop UI work.

Follow `.agents/workflows/rust-session-start.md`, `.agents/rules/rust.md`, and `.agents/rules/desktop-gpui.md`.

## Current Product Direction (Desktop-Only GPUI Kit)

- **Stuarty** is focused exclusively on the **native desktop studio** using **[GPUI Kit](https://gpui-kit.com/)** (`gpui-kit` / `gpui-component`), retiring the web-browser UI, Wails WebView shell, and Slint.
- The legacy web version is preserved in the `legacy-web` branch.
- The canonical GPUI Kit desktop designs (Light & Dark `.figcraft` + `.png`) live in `design/`; track active development progress in `STATUS.md`.
- Core domain rules remain in `core/` (Go, pure, no I/O), media engine in `engine/`, service layer in `service/`, CLI & MCP in `web/app/`, and native Rust crates in `renderer/`, `capture/`, `aihelper/`, and the GPUI desktop app.
- Local work files: `development/` (git-ignored, in Portuguese; `.agents/rules/development-folder.md`). Versioned documents are in English (except `STATUS.md` / `design/README.md` when noted).
- Git: release train (ADR-0048). Never push directly to `main`, never force push.
