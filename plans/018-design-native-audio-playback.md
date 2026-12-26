# Plan 018: Design native in-app audio playback for GPUI Video and Sound Editors

> **PENDENTE (TODO).** Design and dependency-approval plan produced by Plan 011 (Priority A). Zero shipped `Cargo.toml` or `go.mod` files were changed. Implementation starts only after the maintainer approves the chosen Rust audio crate (`AGENTS.md` section 3 rule 9).

## Status

- **Priority**: P2
- **Effort**: M
- **Risk**: MED
- **Depends on**: plans/011-spike-native-audio-playback-and-desktop-surfaces.md
- **Category**: direction
- **Planned at**: 2026-12-26

## Why this matters

The GPUI Kit desktop application currently cannot play audio inside the window:

- `desktop/app/src/screens/video/player.rs:1-3,128-174` runs a `40 ms` UI timer (`TICK`) with `IN_FLIGHT = 2` HTTP frame fetches and renders silently (`"Silent preview · {rate:.0} frames/s"`).
- `desktop/app/src/screens/sound/editor.rs:423-429` (`Editor::play`) exports the full mix to a WAV file via `POST /audio-docs/{id}/export` and launches the OS default audio player (`cx.open_with_system(...)`) on every Play click.

Meanwhile, the Go backend already renders processed, content-addressed 48 kHz stereo 16-bit PCM WAV audio previews via `service/audio_preview.go` (`PreviewWindowSeconds = 2`, 4 bytes/sample after a 44-byte WAV header) and serves them at `GET /api/v1/projects/{id}/audio-previews/{key}` (`web/app/http/endpoints.go:1248`). Adding a thin native audio output ring buffer in `desktop/app` unlocks synchronized video+audio playback and instant Sound Editor auditioning without duplicating any audio mixing or DSP rules in Rust (`AGENTS.md` section 3 rules 1 and 2).

## 1. Crate evaluation: `cpal` vs `rodio`

Both candidates are dual-licensed permissive crates with zero GPL/LGPL linkage (`AGENTS.md` section 3 rule 5). Because the Go backend already renders normalized **48 kHz, 2-channel, signed 16-bit PCM WAV** (`service/audio_preview.go:336-339`), `desktop/app` does **not** need MP3/AAC/FLAC/Vorbis/Opus decoders or an extra software mixer.

| Criterion | `cpal` (minimal ring buffer, recommended) | `rodio` (default features) |
| --- | --- | --- |
| License | Apache-2.0 | MIT OR Apache-2.0 |
| Platform backends | Windows WASAPI (`windows`), macOS CoreAudio (`coreaudio-rs` / `objc2`), Linux ALSA (`alsa-sys`, dynamic `libasound2`) | Wraps `cpal` plus `symphonia` / `hound` / `lewton` / `claxon` decoders |
| Transitive dependency footprint | Small (~15 crates; `windows` is already in `desktop/app` via GPUI) | Large (~45+ crates; pulls codecs Stuarty never needs because Go renders PCM WAV) |
| License exceptions in `desktop/app/deny.toml` | Zero new copyleft licenses; verify `alsa-sys` (MIT), `coreaudio-sys` (MIT), `dasp_sample` (MIT OR Apache-2.0) | Higher audit surface across codec crates |
| Master-clock precision | Direct atomic `samples_played: AtomicU64` counter incremented inside the `cpal` output callback | Hidden behind `Sink` queue; sample-accurate clock requires a custom `Source` wrapper anyway |
| Scrub / seek latency | Instant: clear SPSC ring buffer and update epoch generation atomically | Requires stopping and recreating `Sink` |
| Sound mixing responsibility | None (reads pre-mixed PCM from Go backend, honoring `AGENTS.md` rule 1) | Tempts putting DSP/mixing in Rust UI |

**Recommendation**: approve **`cpal` (exact pinned version, e.g. `0.15.3` or current stable 0.15/0.16)** plus a zero-dependency 44-byte WAV header parser and lock-free SPSC ring buffer (either ~80 lines of std `VecDeque` under a `try_lock` or `ringbuf` MIT/Apache-2.0). Do **not** add `rodio`.

### Linux system-library impact

On Linux, `cpal` links against `libasound2-dev` (ALSA) at build time and `libasound2t64` / `libasound2` at runtime:

- `.github/workflows/desktop.yml` and `.github/workflows/release.yml` (`desktop-linux` job) add `libasound2-dev` to the `apt-get install` list.
- `desktop/packaging/linux/build-deb.sh` adds `libasound2t64 | libasound2` to Debian `Depends`.
- Windows (WASAPI) and macOS (CoreAudio) need zero extra system packages.

## 2. Dependency approval checklist (STOP gate before implementation)

Before modifying `desktop/app/Cargo.toml`, run this checklist in a disposable spike under `spikes/audio-playback/`:

- [ ] Maintainer approves adding `cpal` (and optionally `ringbuf`) to `.agents/rules/rust.md` and `desktop/app/Cargo.toml`.
- [ ] Run `cargo tree --manifest-path spikes/audio-playback/Cargo.toml --edges normal` on Windows, Linux, and macOS targets and record exact crate versions.
- [ ] Run `cargo deny check` with `desktop/app/deny.toml` rules (`MIT`, `Apache-2.0`, `BSD-2-Clause`, `BSD-3-Clause`, `ISC`, `Zlib`, `0BSD`) and confirm zero new `exceptions` entries are required.
- [ ] Verify `go run ./internal/tools/notices -check` recognizes every new transitive crate's SPDX license in `internal/tools/notices/spdx.go`.
- [ ] Confirm headless CI runners (no sound card) handle `cpal::default_host().default_output_device() == None` cleanly with graceful fallback to silent playback and zero panics.

## 3. HTTP audio-preview streaming contract

The desktop client stays a thin HTTP client of the local loopback server (`desktop/app/src/api/http.rs`):

### Video Editor (`screens/video/player.rs`)

1. The existing timeline window plan (`WindowPlan.Audio`) hands out content-addressed 64-hex keys (`Processed.Key`, `Processed.Start`, `Processed.Frames`) registered in `service/audio_preview.go:196-211`.
2. To start playback from frame `F`, the desktop audio worker requests:
   - First, `GET /api/v1/projects/{id}/audio-previews/{key}?from={file_frame}` to fetch the fast 2-second window (`PreviewWindowSeconds = 2`, header `X-Stuarty-Window: <first>-<last>`).
   - If the server returns `202 Accepted` (`File.Pending == true`), the worker retries after `100 ms` (bounded by playback generation; cancelled immediately on pause/seek/drop).
   - Once the 2-second window arrives (`200 OK`, `audio/wav`, immutable `ETag`), the worker validates the 44-byte RIFF/WAVE header (48 kHz, 16-bit LE, 2 channels) and feeds frames into the output ring buffer while prefetching the whole-item WAV (`GET /api/v1/projects/{id}/audio-previews/{key}`, which `service/audio_preview.go:416-421` already triggers automatically right after the first window completes).
3. Multi-track timeline audio mixing: if a timeline has multiple active audio items overlapping at frame `F`, add one thin Go service endpoint `GET /api/v1/projects/{id}/audio-mix?from={frame}&seconds={n}` (or extend `audio_preview.go`) that mixes active tracks in Go using the existing export mixer (`engine/export`) so **all mixing, envelopes, loudness gain, and mute/solo rules stay strictly in Go `core/` + `engine/`** (`AGENTS.md` rule 1).

### Sound Editor (`screens/sound/editor.rs`)

1. Instead of `export_mix` + `cx.open_with_system(&path)`, add a lightweight preview endpoint (or reuse `POST /audio-docs/{id}/export` with `format: "wav", to_library: false` / cached preview window) returning `audio/wav` bytes directly over loopback HTTP.
2. `Editor::play` starts the shared `AudioOutput` player from `self.cursor`, updates a playhead indicator on the waveform via the audio clock, and toggles into `Stop` on a second click or Spacebar.

## 4. Master-clock synchronization (`screens/video/player.rs`)

Currently `Player` tracks wall-clock time via `clock: Option<(Instant, i64)>` (`player.rs:32`) and computes the playhead frame with `played(from, since.elapsed(), fps, length)`.

With native audio output:

1. **Audio device as master clock**: the `cpal` output callback owns an `Arc<AudioClock>` containing:
   - `generation: AtomicU64` (matches `Player::play_gen`; stale callbacks output silence immediately).
   - `samples_played: AtomicU64` (stereo frames consumed by the DAC since play started).
   - `sample_rate: AtomicU32` (device sample rate; resampled linearly if device != 48 kHz, or 48 kHz direct).
   - `underruns: AtomicU64` (telemetry for diagnostics badge; never blocks the real-time audio callback).
2. **Playhead derivation**:
   - When an audio stream is active and outputting samples, `elapsed_secs = samples_played as f64 / sample_rate as f64`, and `playhead = start_frame + (elapsed_secs * fps) as i64`.
   - When the machine has no audio device, audio is muted, or a project has zero audio tracks, `Player` falls back transparently to the existing `Instant::now()` wall clock.
3. **Seek and pause**:
   - `seek(frame)` increments `generation`, drains the ring buffer, resets `samples_played = 0`, and begins fetching the window starting at `frame`.
   - `stop_play()` increments `generation`, pauses the `cpal::Stream`, and drops any in-flight HTTP audio fetch task.
   - `Drop` on `Player` drops the `cpal::Stream` cleanly with zero blocking I/O on the GPUI UI thread.
4. **UI polish** (following `design/system/README.md`, `palette(cx)`, and `ui::tokens` 4 px grid):
   - Replace `"Silent preview"` badge in `player.rs` with a mute/volume button and live audio status indicator (`"Audio · 48 kHz"` / `"Muted"` / `"No audio device"`).
   - Replace external-player launch in `screens/sound/editor.rs` with in-app Play/Stop transport and live playhead cursor.

## 5. Follow-up implementation slices

1. **Slice 1 (Spike + Approval)**: build `spikes/audio-playback/` with `cpal`, run `cargo deny` + `notices`, obtain author approval to add `cpal` to `desktop/app/Cargo.toml`.
2. **Slice 2 (Core Audio Output Module)**: add `desktop/app/src/audio.rs` (WAV parser, lock-free ring buffer, `cpal` stream wrapper, `AudioClock`, headless mock tests).
3. **Slice 3 (Sound Editor Integration)**: wire `screens/sound/editor.rs` to play the rendered WAV in-app with Spacebar play/stop and cursor sync.
4. **Slice 4 (Video Editor Master-Clock Sync)**: wire `screens/video/player.rs` to fetch `audio-previews` (and mixed preview endpoint for multi-track timelines) and drive the video playhead from `AudioClock`.

## Open questions for the maintainer

1. Approve `cpal` (and optional `ringbuf`) in `.agents/rules/rust.md` and `desktop/app/Cargo.toml`?
2. For multi-track video timelines, approve adding `GET /api/v1/projects/{id}/audio-mix?from=<frame>&seconds=<n>` in `service/audio_preview.go` (reusing the Go export mixer) so Rust never mixes tracks?
