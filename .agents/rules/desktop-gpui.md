# Desktop-Only GPUI Kit Architecture

Stuarty is a **desktop-only** native application built in **Rust** using **[GPUI Kit](https://gpui-kit.com/)** (`gpui-kit` / `gpui-component`), retiring the legacy browser web SPA, Wails WebView shell, Docker/VPS web deployment, and Slint experiments (preserved in the `legacy-web` branch).

## Core Rules

1. **Desktop-Only Surface.** Never reintroduce browser frontend bundles (`web/resources/js`, Vite, React, Tailwind CSS, Playwright E2E), Wails WebView (`desktop/shell/`), Slint (`.slint`), or Docker web deployment on `main` or desktop release branches.
2. **GPUI Kit Native Primitives.** Build every desktop screen using `gpui-kit` / `gpui-component` primitives (`TitleBar`, `Sidebar`, `StatusBar`, `DockArea`, `Resizable`, `TabBar`, `Tree`, `Table`, `Dialog`, `Input`, `Slider`, `Switch`, `Badge`) matching the Light (Paper) and Dark (Ink) designs in `design/`.
3. **Thin Client Over Go Core.** Domain rules live in `core/` (Go, pure, no I/O) and `service/` (`service.Service`). The GPUI desktop UI, CLI, and MCP remain thin adapters over the same command core; the UI never computes edit results optimistically.
4. **Mandatory BeautifulRust Skills.** Every session writing or reviewing Rust code MUST load `.agents/skills/rust-best-practices/SKILL.md`, `.agents/skills/rust-review/SKILL.md`, and `.agents/skills/gpui-kit-desktop/SKILL.md` per `.agents/workflows/rust-session-start.md`.
5. **Local-First & Human Approval Boundary.** Zero telemetry, encrypted local vault, no outbound network connections unless configured, and explicit human approval before paid AI generation or publishing.
