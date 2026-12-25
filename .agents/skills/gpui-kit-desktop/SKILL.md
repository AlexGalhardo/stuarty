---
name: gpui-kit-desktop
description: >-
  Build and maintain Stuarty's native GPU-accelerated Rust desktop application using
  GPUI Kit (https://gpui-kit.com/ — gpui-kit, gpui-base, gpui-component, gpui-kit-assets).
  Load alongside rust-best-practices and rust-review whenever designing, implementing, or
  refactoring desktop screens, themes, docks, editors, or service bridges.
---

# GPUI Kit Desktop Development for Stuarty

Use this skill together with `.agents/skills/rust-best-practices/SKILL.md` and `.agents/skills/rust-review/SKILL.md` for all native desktop GUI work in Stuarty.

## 1. Visual Source of Truth

Before coding any screen, open its Light and Dark PNG renders and `.figcraft` source in `design/` (structured like `AlexGalhardo/booby/design/`):

- Design system tokens & rules: `design/system/README.md` (`design/system/stuarty-design-system.figcraft`, `design/system/{colors,scales,components}/*-{dark,light}-theme.png`)
- Master desktop editable files: `design/desktop/stuarty-desktop*.figcraft`
- Visual gallery & component mapping: `design/README.md`
- Per-screen Dark (Ink) & Light (Paper) renders: `design/desktop/<screen>/<screen>-dark-theme.png` and `<screen>-light-theme.png`

## 2. Shell & Layout Mapping (`gpui-component`)

- **Window & `TitleBar` (38px):** Use `TitleBar::window_options()` and `TitleBar::new()` with Stuarty clapperboard mark, breadcrumb / back-to-studio button, centered `Ctrl+K` Command Palette trigger, Approvals bell badge, Agent Chat toggle, theme toggle, and native window controls.
- **Collapsible `Sidebar` (226px):** Grouped navigation (`Home`, `CREATE`, `ASSETS`, `AGENT`, `PUBLISH`, `CONNECT`) + bottom `Settings` and version/GPUI badge. Automatically collapses to a 44px tool rail inside full-window editors (`Video Editor`, `Image Editor`, `Sound Editor`).
- **Split Panes & `DockArea`:** Use `Resizable` / `DockArea` / `TabBar` for multi-pane studios (Writing, Record, Video/Image/Sound Editors, Agent Studio, Activity History) and the toggleable right-side **Agent Chat** dock.
- **`StatusBar` (28px):** Left agent state (teal dot + loaded skill + active tool), center GPU/vault status, right next step + `Ctrl+J` chat shortcut.

## 3. Theme Tokens (Ink Dark / Paper Light)

Register two Stuarty `gpui-component` themes matching `design/dark/00-design-system-dark.png` and `design/light/00-design-system-light.png` (WCAG 2.2 AA):

- **Dark (Ink, default):** background `#15161C`, sunken `#0F1015`, surface `#1B1C24`, raised `#22242D`, hover `#2A2C37`, selected `#1C1C45`, border `#2D3040`, text `#EEEFF4`, accent `#5B5DEA`, agent `#3DDCC8`, success `#35A85F`, warning `#E3A32B`, danger `#C9303E`.
- **Light (Paper):** background `#FAF9F5`, sunken `#F3F1EA`, surface `#FFFFFF`, hover `#EAE7DD`, selected `#E9E8FC`, border `#DCD8CB`, text `#1E1D18`, accent `#4339CC`, agent `#0F6F67`, success `#166A38`, warning `#9A6500`, danger `#B12532`.

## 4. Architecture & Rust Quality Gate

- **Thin UI adapter:** Every edit, approval, project transition, or generation calls Stuarty's Go `service.Service` bridge and renders confirmed state only (never optimistic edit calculations).
- **BeautifulRust compliance:** Apply `rust-best-practices` while coding (idiomatic ownership, typed state enums, no panicking `unwrap()`/`expect()` on runtime paths, clean error types, zero `#![deny(warnings)]` in source) and run `rust-review` before committing.
- **Verification commands:**

  ```bash
  cargo fmt --check
  cargo clippy --all-targets -- -D warnings
  cargo test
  ```
