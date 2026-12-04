# 130: Native desktop: Video Editor

## Goal

A creator can edit videos end-to-end inside the standalone Rust + Slint desktop app — multi-track GPU timeline, live native preview with canvas handles, inspector, keyframes, speed ramps, color wheels, captions, transcript text-editing, history/checkpoints/revert and export — with full parity against the Go command core and zero browser.

## Context and related decisions

- Author decision D-175 (2026-12-02) and ADR-0055.
- SDD-002 (command core), SDD-012 (editor interactions, CapCut keymap §18.7), SDD-027 (native desktop UI), epics 31, 32, 34, 35, 36, 37, 60, 69, 71, 85, 105, 115.
- Every editing mutation goes strictly through Go `service.Service` via `desktop/nativebridge/` (`Edit`, `Undo`, `Redo`, `SnapPoints`, `ExportStart`, `History*`, `Checkpoint*`, `Revert*`).

## Scope

- `desktop/native/src/editors/video/`:
  - Standalone launcher and project editor mode.
  - GPU preview canvas with pan/zoom, safe-area guide (from `PlanWindow.SafeArea`), selection box, drag/resize/rotate/crop handles (translating coordinates to commands only).
  - Virtualized GPU multi-track timeline (ruler, playhead, video/audio/text/caption/shape tracks, waveform/strip thumbnails, snap lines from `SnapPoints`, split, trim, ripple delete, drag/reorder, keyframe diamonds, speed ramp markers).
  - Inspector panel (clip, audio FX/noise reduction, text/caption styles, blur, color wheels, transitions, stabilization, motion tracking, beat-sync montage, nested compositions), transcript text-edit panel, history/checkpoints/diff/revert sidebar, command palette (`Ctrl+K`), CapCut keymap (`?` cheat sheet), and export dialog (presets, batch queue, H.264/H.265/AV1).
- Updates to `docs/sdds/027-native-desktop-ui.md`.

## Out of scope

- Any timeline calculation, overlap resolution, snap computation or duration math inside Rust (every domain rule stays in Go `core/`).
- Image Editor and Sound Editor (epic 131).

## Dependencies

- Epics 128 and 129 (native shell/projects/assets and native `renderer/` GPU/audio playback engine).

## Technical design

1. **Strict thin client.** Pointer gestures translate screen coordinates to command arguments and call `service.Service.Edit` over `desktop/nativebridge/`; the timeline and preview redraw exclusively from the returned revision and document snapshot.
2. **Shared command palette and keymap.** Single Slint action/keymap table in `desktop/native/src/editors/video/keymap.rs` matching the CapCut defaults of SDD-012 §18.7, with user rebinding saved in local preferences.
3. **Live event sync.** Subscribes to `batch.committed` events over the bridge so edits performed by AI agents highlight live on the timeline and inspector.

## Tasks

- [x] 1. Document the Slint Video Editor layout, gesture-to-command mapping and keymap in `docs/sdds/027-native-desktop-ui.md`. Verify: `task lint:md` exits 0.
- [x] 2. Implement the preview viewport (backed by epic 129), transport bar, safe-area guide and canvas transform/crop handles. Verify: `cd desktop/native && cargo test editors::video::preview` passes.
- [x] 3. Implement the virtualized multi-track timeline (ruler, zoom, playhead, clips, waveforms, snap guides from `SnapPoints`, split, trim, ripple, keyframes, nested groups). Verify: `cd desktop/native && cargo test editors::video::timeline` passes.
- [x] 4. Implement the Inspector (all video/audio/caption/color/transition/tracking/speed controls), Transcript edit-by-text panel, History/Checkpoints/Revert sidebar, Command Palette and CapCut keymap. Verify: `cd desktop/native && cargo test editors::video::inspector && cargo test editors::video::history` passes.
- [x] 5. Implement standalone mode, Save/Attach to Project and Export dialog (presets, batch queue, progress), then run end-to-end native edit-to-export integration tests with pinned FFmpeg. Verify: every command of acceptance criterion 4 exits 0.

## Test strategy

- Slint headless tests driving keyboard-only edit flows (import, add to timeline, split, trim, nudge, add caption, undo, redo, checkpoint, revert, export) against a real `desktop/nativebridge/` workspace and verifying the exported MP4 with pinned LGPL FFmpeg.

## Acceptance criteria

1. A full edit flow (import clip, split, trim, caption, audio FX, color wheel, undo/redo, checkpoint/revert, export MP4) succeeds end-to-end inside `desktop/native/` over `service.Service` with zero browser/HTTP.
2. Keyboard-only editing matches the CapCut keymap of SDD-012 §18.7 and works in both EN and pt-BR, dark and light themes.
3. Standalone video editor opens a local file without a pre-created project and supports Save as Project / Attach to Project.
4. `cd desktop/native && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test && cargo deny check`, `go test ./desktop/nativebridge/...`, `task lint`, and `go run ./internal/tools/threatcheck` exit 0.

## Risks and mitigation

- **120 fps timeline scrolling with hundreds of clips and waveforms.** Mitigation: Slint viewport culling of visible tracks and the time span, with measured rendering and batching.
- **STOP** if any video editor feature requires duplicating `core/` logic in Rust or bypassing `renderer/`.

## Size

XL

## Hand-off for review

Commits, updated SDD-027, headless edit-to-export test output with pinned FFmpeg, Rust gate output, and manual Windows walkthrough notes.
