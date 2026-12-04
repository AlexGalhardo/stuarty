# 128: Native desktop: Home, Projects, Asset Libraries, Brand Kit, Writing and History

## Goal

A creator using the standalone Rust + Slint desktop app can manage projects, run the guided briefing workflow, import and organize video/image/sound assets with native OS file pickers and drag-and-drop, edit their Brand Kit, write scripts/copy/blog posts and browse global and per-project activity history without opening a browser.

## Context and related decisions

- Author decision D-175 (2026-12-02) and ADR-0055 (native Rust + Slint desktop over `service.Service`).
- SDD-027 (native desktop UI), SDD-014..SDD-021, and `docs/design/final/` frames for Home, Projects, Briefing, Asset Libraries, Brand Kit, Writing and History.
- Calls all existing `service.Service` operations (`Project*`, `Workflow*`, `Asset*`, `Media*`, `BrandKit*`, `Write*`, `Activity*`) through `desktop/nativebridge/` with zero domain rules in Rust.

## Scope

- `desktop/native/src/screens/` for Home, Projects + Briefing/Workflow trail, Video/Image/Sound Asset Libraries (native OS file picker + window file drop + copy-to-library confirmation modal + project allocation panel), Brand Kit, Writing (scripts, commercial copy, captions, blog posts with AI draft approval trigger), and Global + Per-Project History.
- Typed request/response bindings in `desktop/nativebridge/` for these operations.
- Updates to `docs/sdds/027-native-desktop-ui.md`.

## Out of scope

- Video, image and sound editors (epics 130 and 131), media playback engine (epic 129), recording, chat, publishing and connections (epic 132).
- Any changes to `core/`, `service/` or `web/resources/` unless a missing read-only view helper is required (and specified first).

## Dependencies

- Epic 127 (ADR-0055, SDD-027, Slint shell, theme, i18n and `desktop/nativebridge/`).

## Technical design

1. **Direct `service.Service` bridge.** Every list, filter, search, import, rename, reveal-in-folder, trash/restore and workflow step calls `service.Service` through `desktop/nativebridge/` and subscribes to domain events for live updates.
2. **Native file import.** Native OS file dialogs and OS drag-and-drop events feed `AssetImport` / `MediaImport` directly from local paths (preserving the copy-to-library confirmation modal from epic 106 and storage-size/reveal/rename from epic 94).
3. **Untrusted text safety.** All project names, asset titles, prompts and AI-generated text render strictly as plain Slint text (never interpreted markup), with explicit origin badges.

## Tasks

- [x] 1. Specify screen layouts, shortcuts and native file-drop/picker flows in `docs/sdds/027-native-desktop-ui.md`. Verify: `task lint:md` exits 0.
- [x] 2. Implement Home dashboard, Projects list/detail, clickable workflow trail and guided Briefing screen. Verify: `cd desktop/native && cargo test home && cargo test projects` passes.
- [x] 3. Implement Video, Image and Sound Asset Libraries with native file picker, drag-and-drop, copy-to-library modal, allocation details, reveal-in-folder and Brand Kit screen. Verify: `cd desktop/native && cargo test assets && cargo test brandkit` passes.
- [x] 4. Implement Writing screens (scripts, copy, captions, blog posts) and Global + Per-Project History screens. Verify: `cd desktop/native && cargo test writing && cargo test history` passes.
- [x] 5. Run full Rust gate (`fmt`, `clippy`, `test`, `deny`), Go bridge tests and repository linters. Verify: every command of acceptance criterion 4 exits 0.

## Test strategy

- Slint headless tests over a real `desktop/nativebridge/` workspace covering create/edit/delete project, file import + copy modal, writing create/edit/revision, and history filtering in both EN and pt-BR.

## Acceptance criteria

1. A user can create a project, complete the briefing workflow, import video/image/sound files with copy-to-library confirmation, edit Brand Kit, write and save a script/post, and inspect Activity History completely inside `desktop/native/` without a browser or HTTP server.
2. Double-clicking workflow steps and asset cards triggers the same navigation actions as the web UI (epic 104).
3. Zero domain rules exist in `desktop/native/`.
4. `cd desktop/native && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test && cargo deny check`, `go test ./desktop/nativebridge/...`, `task lint`, and `go run ./internal/tools/threatcheck` exit 0.

## Risks and mitigation

- **Large asset grids and thumbnail decoding blocking GPU frame draw.** Mitigation: decode thumbnails on bounded background workers with bounded LRU GPU texture cache.
- **STOP** if any screen requires duplicating a domain rule outside `core/` or adding an unapproved crate.

## Size

L

## Hand-off for review

Commits, updated SDD-027, Slint headless and bridge test outputs, `cargo deny check`, and manual Windows walkthrough notes.
