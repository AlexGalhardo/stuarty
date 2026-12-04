# ADR-0055: Native standalone desktop in Slint

Status: accepted (2026-12-04, author approval of Slint 1.19.1 and its royalty-free licence).

## Context

The native desktop needs a fast local workspace and the same Go command
core as the web, CLI and MCP surfaces. The author chose Slint for the full
desktop interface and suggested Slint Kit as a component reference. The
web surface remains available for self-hosted deployments. The Wails
shell stays available until epic 133 qualifies the native package.

## Decision

1. Build the desktop presentation layer in `desktop/native/` with Rust
   and compiled Slint. Use the repository toolchain, Rust 1.100.0,
   and pin `slint`, `slint-build` and the development-only
   `i-slint-backend-testing` to `=1.19.1`. Commit `Cargo.lock`.
   Start with Winit, accessibility, FemtoVG and the software fallback.
   These target the Windows window system, macOS, and X11/Wayland on Linux.
   The GPU path needs working OpenGL drivers. Qualify rendering, IME and
   AccessKit with actual desktops before cutover. Slint draws application
   chrome. Media pixels still come from the existing renderer of ADR-0029.
2. Select [Slint's royalty-free desktop licence v2.0][licence] for the
   approved Slint crates. This is a scoped exception to the permissive-only
   crate policy. The Stuarty source remains MIT and the desktop ships with
   the Slint licence notices and the upstream `AboutSlint` widget in the
   top-level About screen. No APIs of Slint are exported to callers.
   Review the resolved dependency graph and notices with `cargo deny check`
   before distribution. Slint Kit's published code is GPL-3.0-or-later.
   Use its [component catalogue][kit] to check interaction patterns.
   Implement Stuarty's controls with Slint primitives and standard widgets.
3. Run the Go workspace owner as a private helper reached over anonymous
   inherited stdin/stdout pipes. An explicit local-only helper avoids cgo,
   foreign pointer lifetime rules and a shared Go/Rust address space. Use
   bounded requests and responses as specified by SDD-027. The helper
   opens the workspace with `owner.Open`, which owns the existing
   workspace guard, process lock, resources and account. There is no web
   server, socket listener or public agent endpoint on this path. Release
   packaging binds the helper to the native application in epic 133.
4. The Go helper derives the caller from local account state. The desktop
   cannot send caller flags or obtain the vault master key. The bridge
   calls typed `service.Service` methods and the existing local-account
   lifecycle. The service retains the existing lock, scope and approval
   checks. A future authenticated agent transport requires an explicit
   opt-in and its own unprivileged actor, separate from the UI pipes.
5. Use the existing semantic design roles and the two web translation
   catalogues. Slint runs without WebView2, WKWebView, WebKitGTK or a
   JavaScript runtime. Preserve both the browser renderer and the desktop
   view of the same domain operations.

## Consequences

ADR-0041 remains the description of the legacy Wails build through epic
133. This decision supersedes its single-UI architecture and amends
ADR-0023 and ADR-0030 for the new native client. AGENTS.md rule 5 and
the Rust rules permit the new presentation layer. ADR-0008, ADR-0032,
ADR-0052 and ADR-0053 continue to govern the service, egress and account.

[licence]: https://slint.dev/terms-and-conditions#royalty-free
[kit]: https://slint-kit.dev/components/
