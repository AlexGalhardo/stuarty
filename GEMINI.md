# Stuarty — Session Instructions (Gemini / Antigravity)

Read [`AGENTS.md`](AGENTS.md), [`STATUS.md`](STATUS.md), and [`.agents/README.md`](.agents/README.md) first at the start of every session.

## Mandatory Session-Start Skills (BeautifulRust)

Before writing, editing, or reviewing **any Rust code** in this repository (including the **GPUI Kit** desktop application, `renderer/`, `capture/`, and `aihelper/`), you MUST load and follow BOTH skills from [`BeautifulRust`](https://github.com/morganlinton/BeautifulRust) installed locally:

1. **`.agents/skills/rust-best-practices/SKILL.md`** (and its `references/` digests) — required whenever writing, refactoring, or debugging Rust code.
2. **`.agents/skills/rust-review/SKILL.md`** — required whenever reviewing, auditing, or finalizing Rust changes before committing.
3. **`.agents/skills/gpui-kit-desktop/SKILL.md`** — required whenever building or changing Stuarty's native GPUI Kit desktop UI.

Always execute the session-start workflow in [`.agents/workflows/rust-session-start.md`](.agents/workflows/rust-session-start.md) and enforce [`.agents/rules/rust.md`](.agents/rules/rust.md) and [`.agents/rules/desktop-gpui.md`](.agents/rules/desktop-gpui.md).

## Product Focus: Desktop-Only Native GPUI Kit

- **Stuarty** is a **desktop-only**, local-first studio built with native Rust GUI using **[GPUI Kit](https://gpui-kit.com/)** (`gpui-kit` / `gpui-component`), retiring the legacy web browser SPA, Wails WebView shell, and Slint experiments.
- The legacy web browser version is preserved on the `legacy-web` branch. Do not reintroduce browser frontend code, Vite/React/Bun web UI bundles, Wails WebView, or Slint on `main` / desktop release branches.
- Editable desktop UI designs (Light & Dark themes) live in [`design/`](design/README.md).
- Keep [`STATUS.md`](STATUS.md) up to date as development progresses.
- Communicate with the author in Brazilian Portuguese; keep all repository code, docs, and commits in English.
