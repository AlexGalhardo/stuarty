# 131: Native desktop: Image Editor and Sound Editor

## Goal

A creator can design thumbnails/graphics in the native Rust + Slint Image Editor (with Canva/Photoshop parity and direct `renderer/` GPU preview) and edit/master audio in the native Sound Editor (GPU waveforms/spectrograms, mastering FX rack, EQ curve and live native microphone punch-in) completely inside the standalone desktop binary with zero browser.

## Context and related decisions

- Author decision D-175 (2026-12-02) and ADR-0055.
- SDD-021 (image documents), SDD-026 (sound documents and Sound Editor, D-166: preview comes from engine render, never UI mixing), SDD-027 (native desktop UI), epics 27–30, 48–50, 86, 105, 114, 118.

## Scope

- `desktop/native/src/editors/image/`:
  - Standalone launcher and project image editor.
  - GPU canvas backed directly by the Rust `renderer/` crate (zero WASM overhead), layer panel, smart guides & equal-gap snapping, transform/flip handles, Magic Resize dialog, gradients, curved text & pills, vector shapes/frames, adjustments/filters/LUTs, brush mask & spot-heal stamp, AI retouching dialog (remove background, generative fill, magic eraser, magic expand, upscale — all through approval queue), history/checkpoints/revert and PNG/JPEG/WebP export.
- `desktop/native/src/editors/sound/`:
  - Standalone launcher and project sound editor.
  - Multi-track GPU waveform and spectrogram canvases (drawn from `SoundWaveform` / `SoundSpectrogram`), trim/fade handles, markers and chapters.
  - Playback via epic 129 native audio engine over `SoundPreview` render (never UI mixing), display-only preview/input level bars, loudness meters and interactive parametric EQ curve backed by `SoundAnalyze`, mastering FX rack, native microphone punch-in recording (with "Hear mix" / "Hear microphone" switches and guaranteed handle release), and multi-format export ("Save to Sound Assets" / "Send to Video Editor").
- Updates to `docs/sdds/027-native-desktop-ui.md`.

## Out of scope

- Any pixel rendering outside `renderer/` or any audio DSP/mixing inside `desktop/native/`.
- Video editor (epic 130) and recording/platform screens (epic 132).

## Dependencies

- Epics 128 and 129 (native shell/assets and native `renderer/` GPU/audio/mic engine).

## Technical design

1. **Image canvas parity.** Image plans from Go `core/` render directly through the native Rust `renderer/` crate and upload to Slint image surfaces, guaranteeing byte-identical preview and export (`skills/renderer-parity/`).
2. **Sound preview fidelity.** Sound playback plays the exact `SoundPreview` WAV/PCM buffer rendered by `engine/`, swapping cleanly at the playhead after an edit while showing "Updating preview".
3. **Standalone parity.** Both editors open directly on local files without a project and offer Save as Project / Attach to Project.

## Tasks

- [x] 1. Specify the Slint Image Editor and Sound Editor panels, tools and gestures in `docs/sdds/027-native-desktop-ui.md`. Verify: `task lint:md` exits 0.
- [x] 2. Implement the native Image Editor canvas (direct `renderer/`), layer panel, transform/smart guides, Magic Resize, gradients, curved text, vector frames, masks, brush/stamp and LUT/adjustments inspector. Verify: `cd desktop/native && cargo test editors::image` passes.
- [x] 3. Implement Image Editor AI retouching dialog (with approval/estimate strip), history/checkpoints/revert and export. Verify: `cd desktop/native && cargo test editors::image::model && cargo test editors::image::export` passes.
- [x] 4. Implement the native Sound Editor timeline (waveforms, spectrograms, trim/fade, markers), inspector, mastering FX rack, EQ curve and loudness meters over `SoundAnalyze` and `SoundPreview`. Verify: `cd desktop/native && cargo test editors::sound` passes.
- [x] 5. Implement Sound Editor native mic punch-in recording and multi-format export, then run all Rust and Go bridge checks. Verify: every command of acceptance criterion 4 exits 0.

## Test strategy

- Slint headless tests covering image creation, Magic Resize, brush mask, spot heal, undo/redo, export PNG (verified byte-identical against `engine/export`), and sound import, trim, EQ band set, normalize, fake-mic punch-in recording (verifying mic release on close) and WAV/MP3 export with pinned FFmpeg.

## Acceptance criteria

1. Native Image Editor creates, edits (text, gradient, curved text, frame, brush mask, Magic Resize), undoes and exports a PNG matching `renderer/` output with zero browser/HTTP.
2. Native Sound Editor loads audio, displays waveforms/spectrograms, applies mastering FX + EQ, plays rendered `SoundPreview`, records a fake-mic punch-in take (releasing the mic on close) and exports WAV/MP3 with measured loudness.
3. AI retouching operations go through the approval queue and show plain-text privacy/cost notices before running.
4. `cd desktop/native && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test && cargo deny check`, `go test ./desktop/nativebridge/...`, `task lint`, and `go run ./internal/tools/threatcheck` exit 0.

## Risks and mitigation

- **Brush stroke and EQ drag responsiveness.** Mitigation: draw live stroke preview overlay in Slint and commit normalized points on pointer up (same contract as SDD-012 §24.16).
- **STOP** if any operation requires mixing audio or computing pixels outside `renderer/`.

## Size

XL

## Hand-off for review

Commits, updated SDD-027, headless image and sound editor test outputs, parity checks, Rust gate results, and manual Windows walkthrough notes.
