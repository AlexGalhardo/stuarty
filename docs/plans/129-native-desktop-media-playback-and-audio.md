# 129: Native desktop: GPU frame presentation and native audio engine

## Goal

The standalone Rust + Slint desktop app plays timelines at 60–120 fps, scrubs video frames in under 100 ms using the native Rust `renderer/` directly (no WASM/wazero overhead in preview), plays rendered sound mixes and captures microphone takes natively through OS audio devices with zero `<video>`, zero WebCodecs, zero Web Audio and zero browser context.

## Context and related decisions

- Author decision D-175 (2026-12-02) and ADR-0055.
- [ADR-0029](../adrs/0029-rust-renderer-in-wasm.md) (one pixel renderer in `renderer/` — preview and export compose identical pixels; `desktop/native/` links `renderer/` directly as a Rust crate while export/browser keep WASM), [ADR-0011](../adrs/0011-lgpl-ffmpeg.md) (LGPL FFmpeg as separate process), NFR-003 (100 ms scrub latency), NFR-061 (image pipeline budgets), SDD-026 (engine-rendered sound preview, D-166: never mix audio in the UI).

## Scope

- Amendment to ADR-0055 / `.agents/rules/rust.md` for exact approved native audio I/O crate (e.g. `cpal`, Apache-2.0 — zero GPL, **STOP** for author approval before task 2).
- `desktop/native/src/media/`:
  - Direct Rust crate linkage to `renderer/` (`renderer/` composes frame plans from Go `core/`/`service/` into RGBA buffers uploaded directly to Slint image surfaces, zero WASM overhead).
  - Frame prefetch ring buffer fed by `engine/` / LGPL FFmpeg decode worker, with instant stale-frame cancellation on scrub.
  - Native OS audio playback sink (`cpal`, WASAPI/CoreAudio/ALSA) driving the master A/V clock and ~80 ms scrub bursts over engine-rendered PCM.
  - Native OS microphone capture for Sound Editor punch-in with display-only input level bar and guaranteed handle release on stop/error/close.
- Updates to `docs/sdds/027-native-desktop-ui.md` and `docs/perf/` latency measurements.

## Out of scope

- Any second pixel compositor or GPU shader path that diverges from `renderer/` (preview and export MUST remain byte-identical, `skills/renderer-parity/`).
- Audio mixing or DSP inside `desktop/native/` (plays engine-rendered PCM only and hands raw mic PCM to `service.SoundImportFile`).
- Editor UI panels and timeline widgets (epics 130 and 131).

## Dependencies

- Epic 127 (ADR-0055, Rust + Slint workspace and `desktop/nativebridge/`).

## Technical design

1. **One pixel renderer, zero WASM overhead in native preview.** `desktop/native/` imports the existing `renderer/` crate natively in Rust and feeds it the exact frame plan produced by Go `core/`/`service/` (`PlanWindow` / `ImagePlan`), uploading the resulting RGBA surface directly to the Slint image surface. A parity test proves byte-for-byte identity with `engine/export` (WASM/wazero).
2. **Audio-master clock.** During playback, the native audio output stream (`cpal`) drives the master playback clock; video frames present in sync with the audio sample counter (dropping late frames cleanly without stalling audio).
3. **Native mic capture.** Captures PCM from the OS microphone, computes a display-only level bar (never stored or used by any rule), and submits the recorded take to `service.SoundImportFile`, closing the device handle on every exit path.
4. **Hardware-free testability.** Audio sink/source traits have deterministic in-memory fake implementations so all sync, seek, cancel, parity and mic-release tests run reliably in CI without physical audio devices.

## Tasks

- [x] 1. Specify the native `renderer/` linkage, frame scheduler, audio-master clock and native audio/mic trait boundary in `docs/sdds/027-native-desktop-ui.md`. **STOP for author approval of the exact audio crate pin (`cpal` or alternative) in `.agents/rules/rust.md` before task 2.** Verify: `task lint:md` exits 0.
- [x] 2. Link `renderer/` natively into `desktop/native/src/media/`, implement the async frame queue with stale-frame cancellation and Slint image presentation, and prove byte-for-byte parity with `engine/export` goldens (`skills/renderer-parity/`). Verify: `cd desktop/native && cargo test media::frame && cargo test media::parity` passes with the pinned LGPL FFmpeg.
- [x] 3. Implement the native audio playback sink, audio-master clock synchronization and ~80 ms scrub burst with deterministic fake-device tests. Verify: `cd desktop/native && cargo test media::audio && cargo test media::clock` passes.
- [x] 4. Implement native microphone capture for punch-in recording with guaranteed handle release on stop/cancel/error/close. Verify: `cd desktop/native && cargo test media::mic` passes.
- [x] 5. Measure scrub and playback latency on an idle machine (with all agents stopped) and record results in `docs/perf/`. Verify: every command of acceptance criterion 4 exits 0.

## Test strategy

- Renderer parity tests comparing native Rust `renderer/` output in `desktop/native/` byte-for-byte against `engine/export` goldens (`skills/renderer-parity/`).
- Fake audio clock tests for A/V drift over 60 s, rapid scrubbing cancellation, concurrent play/pause/seek, and mic handle release on every exit path.
- `cargo deny check` ensuring only the approved Slint licence exception and no GPL dependencies.

## Acceptance criteria

1. Native preview frames match `engine/export` output byte-for-byte on the reference fixtures using the single `renderer/` crate.
2. Paused scrub latency meets NFR-003 (<100 ms p95 on an idle machine) and rapid scrubbing leaks zero threads or FFmpeg processes.
3. Audio playback stays within ±30 ms of the video frame clock across 60 s on the fake clock, and microphone handles close on every stop/error/close path.
4. `cd desktop/native && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test && cargo deny check`, `task lint`, and `go run ./internal/tools/threatcheck` exit 0.

## Risks and mitigation

- **Native vs WASM floating-point determinism (`skills/deterministic-media/`).** Mitigation: test parity against `renderer/` WASM output on the golden suite; keep `renderer/` deterministic integer/fixed-order math unchanged.
- **GPL audio/video crates.** Mitigation: `cargo deny check` blocks GPL/AGPL/nonfree crates (AGENTS.md rule 5). **STOP** if any audio crate pulls a disallowed licence.

## Size

L

## Hand-off for review

Commits, updated SDD-027, crate licence approval record, renderer parity output, latency benchmark in `docs/perf/`, Rust gate results, and what was not tested on real audio hardware.
