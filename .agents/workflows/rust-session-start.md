---
description: Session-start checklist for Rust and GPUI Kit desktop development in Stuarty
---

# Rust & GPUI Kit Session-Start Workflow

Run this checklist at the beginning of **every** development or review session in Stuarty:

1. **Read project context and status**:
   - Read `AGENTS.md`, `STATUS.md`, and `.agents/rules/rust.md`.
   - Review relevant screen mockups in `design/README.md` (Light & Dark PNGs and `.figcraft` sources) before building or changing any desktop UI view.
2. **Load BeautifulRust & GPUI Kit skills (mandatory)**:
   - Read `.agents/skills/rust-best-practices/SKILL.md` before writing, refactoring, or debugging any Rust code (`gpui-kit` desktop app, `renderer/`, `capture/`, `aihelper/`).
   - Read `.agents/skills/gpui-kit-desktop/SKILL.md` whenever working on native desktop screens, themes, docks, or `gpui-component` UI primitives.
   - Consult `.agents/skills/rust-best-practices/references/` when designing public crate APIs, error enums, ownership patterns, or async/concurrency boundaries.
3. **Follow Desktop-Only GPUI Kit boundaries**:
   - Build native desktop UI strictly with `gpui-kit` / `gpui-component` (no browser SPA, no Wails WebView, no Slint).
   - Keep business rules in the command core and treat the GPUI desktop UI, CLI, and MCP as thin adapters over the service layer.
4. **Run BeautifulRust review before committing**:
   - Load and apply `.agents/skills/rust-review/SKILL.md` to your Rust diff before committing or opening/updating a PR.
   - Run the mandatory Rust verification gate in every touched Rust crate:
     - `cargo fmt --check`
     - `cargo clippy --all-targets -- -D warnings`
     - `cargo test`
     - `cargo deny check` (when `deny.toml` is present)
5. **Update `STATUS.md` and keep release PR overview synced**:
   - Record completed tasks, next milestones, and verification results in `STATUS.md` before ending the session.
   - After pushing commits to any release pull request (`release/vX.Y.Z*`), always refresh the PR description (overview) so it matches the exact GitHub Release changelog format: run `bash scripts/release-pr-body.sh vX.Y.Z` (also synced automatically on GitHub by `.github/workflows/release-pr-description.yml`).
