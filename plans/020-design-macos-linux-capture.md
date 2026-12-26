# Plan 020: Design cross-platform native screen and audio capture for macOS and Linux (Epics 67 & 68)

> **PENDENTE (TODO).** Design and dependency-approval plan produced by Plan 011 (Priority C). Zero shipped `Cargo.toml` or `go.mod` files were changed. Platform crates below require maintainer approval (`AGENTS.md` section 3 rule 9) before creating `capture/src/macos.rs` or `capture/src/linux.rs`.

## Status

- **Priority**: P3
- **Effort**: L (two independent OS epics: Epic 67 macOS, Epic 68 Linux)
- **Risk**: HIGH (OS permission prompts, PipeWire/Portal sandboxes, CI headless constraints)
- **Depends on**: plans/011-spike-native-audio-playback-and-desktop-surfaces.md
- **Category**: direction
- **Planned at**: 2026-12-26

## Why this matters

`capture/` (`stuarty-capture`, ADR-0049, SDD-025) currently compiles on all platforms but gates real screen, window, camera, microphone, and system-audio capture behind `#[cfg(windows)]`:

- `capture/src/source.rs:41-70` returns empty display/window lists and `SourceError("unsupported", "capture exists only on Windows in this version")` on macOS and Linux.
- `capture/src/audio.rs` implements the platform-neutral `AudioInput` trait (`fn channels(&self) -> u16`, `fn read(&mut self, wait: Duration) -> Result<Option<Packet>, String>`) and `Timeline` clock drift compensator, with only `capture/src/audio_wasapi.rs` implemented today.
- `capture/src/camera.rs` implements only `capture/src/camera_mf.rs` (Windows Media Foundation).

Because the `RunningSource` (`source.rs:28-31`), `AudioInput` (`audio.rs:30-34`), `Mailbox`, `Clock`, `WavWriter`, and JSON-line protocol (`protocol.rs`) are already OS-agnostic, macOS (Epic 67) and Linux (Epic 68) can plug cleanly behind those exact traits without altering the Go server's recording protocol.

---

## 1. macOS capture design (Epic 67)

### Target OS & APIs

- Minimum target: **macOS 13.0 Ventura** (matches `MACOSX_DEPLOYMENT_TARGET: "13.0"` already pinned in `.github/workflows/release.yml:265` and `desktop/packaging/macos/Info.plist`).
- **Display, window, and system audio**: Apple **ScreenCaptureKit** (`SCShareableContent`, `SCStream`, `SCContentFilter`, `SCStreamConfiguration` with `capturesAudio = true` — native system loopback audio with zero virtual audio driver!).
- **Camera and microphone**: Apple **AVFoundation** (`AVCaptureDevice`, `AVCaptureSession`, `AVCaptureVideoDataOutput`, `AVCaptureAudioDataOutput`) or **CoreAudio** (`AudioUnit` / `AVAudioEngine`) for 48 kHz PCM microphone capture.

### Crate candidates & license audit

| Crate | Purpose | License | Notes |
| --- | --- | --- | --- |
| `objc2` + `objc2-foundation` + `objc2-core-media` + `objc2-core-video` + `objc2-screen-capture-kit` + `objc2-av-foundation` | Safe, generated Objective-C bindings for ScreenCaptureKit & AVFoundation | MIT / Apache-2.0 / Zlib | Preferred over legacy `cocoa`/`objc` crates (already maintained by the `objc2` ecosystem used by `gpui-kit` on macOS). |
| `screencapturekit` (high-level wrapper) | Alternative Swift-bridge wrapper around ScreenCaptureKit | MIT OR Apache-2.0 | **Not recommended** if it invokes `swiftc` in `build.rs` (complicates reproducible arm64/amd64 cross-builds on one Apple Silicon runner in `release.yml`). |

**Recommendation**: target **`objc2-*` bindings** under `[target.'cfg(target_os = "macos")'.dependencies]` in `capture/Cargo.toml` so both `aarch64-apple-darwin` and `x86_64-apple-darwin` cross-compile cleanly on `macos-latest` with pure Rust + Apple SDK frameworks (`-framework ScreenCaptureKit -framework AVFoundation -framework CoreMedia -framework CoreVideo`).

### Implementation modules behind existing traits

- `capture/src/macos.rs` (implements `source::list()`, `source::open()`, and `RunningSource` via `SCStream`):
  - Converts `CMSampleBuffer` BGRA frames directly into `Frame { width, height, data }` and pushes to `Mailbox` on the ScreenCaptureKit dispatch queue.
  - Emits `source_gone` when the captured window closes (`stream(_:didStopWithError:)`).
- `capture/src/audio_coreaudio.rs` (implements `AudioInput` for `Kind::Microphone` and `Kind::System`):
  - `Kind::System` consumes the audio `CMSampleBuffer` stream from `SCStream` (48 kHz stereo PCM converted to interleaved i16) stamped with monotonic `mach_absolute_time` matching `capture/src/clock.rs`.
  - `Kind::Microphone` uses `AVCaptureAudioDataOutput` / CoreAudio AUHAL at 48 kHz.
- `capture/src/camera_avf.rs`: implements camera enumeration and `RunningSource` via `AVCaptureVideoDataOutput`.

### macOS permission UX & entitlements

1. Update `desktop/packaging/macos/Info.plist` with usage strings:
   - `NSCameraUsageDescription`
   - `NSMicrophoneUsageDescription`
   - `NSScreenCaptureUsageDescription` (or runtime `CGPreflightScreenCaptureAccess()` check)
2. Never trigger an unexpected permission dialog during `list()` when permission is denied; instead return a structured `permission_denied` error code in `protocol.rs` so the GPUI Record screen can show a clear button opening `x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture`.
3. Because `Stuarty.app` uses ad-hoc signing (`codesign --sign -`, D-033), document in the Record screen and docs that macOS TCC ties Screen Recording permission to the ad-hoc CDHash and requires re-enabling after an app update.

---

## 2. Linux capture design (Epic 68)

### Target OS & APIs

- Target modern Wayland **and** X11 desktops uniformly via **XDG Desktop Portal** (`org.freedesktop.portal.ScreenCast`) + **PipeWire** (`libpipewire-0.3`).
- Avoid X11-only `XShmGetImage` capture as the primary path (Ubuntu 24.04+, Fedora, and GNOME/KDE default to Wayland).
- **Microphone and system loopback audio**: **PipeWire** native audio streams (capture node + sink monitor node for system loopback, matching 48 kHz stereo PCM).
- **Camera**: `org.freedesktop.portal.Camera` (PipeWire video node) or `v4l2` fallback when Portal Camera is absent.

### Crate candidates & license audit

| Crate | Purpose | License | Notes |
| --- | --- | --- | --- |
| `ashpd` (with `zbus`) | XDG Desktop Portal ScreenCast & Camera D-Bus client | MIT | Pure Rust D-Bus (`zbus` MIT); zero GPL/LGPL dependencies. |
| `pipewire` (`pipewire-rs` + `libspa`) | PipeWire video/audio stream client | MIT | Dynamically links system `libpipewire-0.3` (MIT); requires `libpipewire-0.3-dev` and `libclang-dev` at build time (`bindgen`). |

**Important build-system check**: `pipewire-sys` runs `bindgen`, which needs `libclang-dev` and `libpipewire-0.3-dev` on the Ubuntu 24.04 build runner. Confirm `cargo deny check` permits all transitive crates of `ashpd` and `pipewire` (zero GPL/LGPL; check `zbus` and `bindgen` build-deps).

### Implementation modules behind existing traits

- `capture/src/linux.rs` (implements `source::list()`, `source::open()`, and `RunningSource`):
  - **Portal UX nuance**: Unlike Windows WGC and macOS ScreenCaptureKit, XDG Desktop Portal does **not** allow silently enumerating all user windows/monitors in advance—the desktop compositor displays its own native picker dialog when `ScreenCast::Start` is called, returning a PipeWire node ID and a `restore_token` for subsequent sessions.
  - Therefore, `source::list()` on Linux returns a single synthetic portal picker entry (`id: "portal:picker"`, `name: "Choose screen or window…"`) plus any saved restore-token entry if supported, and `open()` drives `CreateSession` -> `SelectSources` -> `Start` -> `OpenPipeWireRemote` -> `pw_stream` BGRA frames into `Mailbox`.
- `capture/src/audio_pipewire.rs` (implements `AudioInput` for `Kind::Microphone` and `Kind::System`):
  - Opens a 48 kHz interleaved `S16LE` PipeWire capture stream; for `Kind::System`, sets `PW_KEY_STREAM_CAPTURE_SINK = "true"` to capture desktop monitor audio without user PulseAudio hacks.
- `capture/src/camera_pipewire.rs`: captures webcam frames via Portal Camera PipeWire FD.

### Linux packaging & permission UX

- `.deb` (`desktop/packaging/linux/build-deb.sh`): add `libpipewire-0.3-0t64 | libpipewire-0.3-0` to `Depends` and ship `stuarty-capture` beside `stuarty-desktop` in `/usr/lib/stuarty-desktop/`.
- `.AppImage` (`desktop/packaging/linux/build-appimage.sh`): include `stuarty-capture` in `usr/bin/`, relying on host `libpipewire-0.3.so.0` (do not bundle system PipeWire/D-Bus daemons).
- Handle portal cancellation (`ashpd::Error::Response(ResponseError::Cancelled)`) as a clean user cancel (`cancelled`), not a crash.

---

## 3. CI matrix & testing strategy

| Runner | Compile & lint (`capture/`) | Offline unit tests | Real-device / portal E2E |
| --- | --- | --- | --- |
| `windows-latest` | `cargo fmt/clippy/test/deny` (already active in `desktop.yml`) | `Fake` source + WASAPI unit tests | Manual / RPA on desktop |
| `macos-latest` | Enable `capture` job in `desktop.yml` + `scripts/build-capture.sh` in `release.yml` (`desktop-macos` for `arm64` and `amd64`) | `Fake` source + pixel format/clock conversion tests (no screen permission on headless runner) | Manual checklist on Apple Silicon + Intel Mac (`desktop/checklist.md`) |
| `ubuntu-24.04` | Install `libpipewire-0.3-dev libclang-dev`; enable `capture` job in `desktop.yml` + `scripts/build-capture.sh` in `release.yml` (`desktop-linux`) | `Fake` source + PipeWire format/SPA parser unit tests (no D-Bus session portal on headless runner) | Manual checklist on Ubuntu 24.04 Wayland + X11 |

`scripts/build-capture.sh` and `release.yml` must also bundle `stuarty-capture` into the macOS `.dmg`/`.app.zip` (`desktop/packaging/macos/build-dmg.sh`) and Linux `.deb`/`.AppImage` once each platform lands, with `THIRD_PARTY_NOTICES.md` regenerated via `go run ./internal/tools/notices`.

## 4. Dependency approval checklist (STOP gate before Epics 67 & 68)

- [ ] Maintainer approves `objc2-*` macOS crates for `capture/Cargo.toml` (Epic 67) after spike license verification in `spikes/capture-macos/`.
- [ ] Maintainer approves `ashpd` + `pipewire` Linux crates for `capture/Cargo.toml` (Epic 68) after spike license verification in `spikes/capture-linux/`.
- [ ] Confirm `capture/deny.toml` and `internal/tools/notices/spdx.go` accept every transitive dependency with zero GPL/LGPL linkage (`AGENTS.md` rule 5).
- [ ] Confirm whether `capture/src/protocol.rs` should add a `permission_denied` / `portal_picker` capability field (and amend `docs/sdds/025-capture.md` in the same PR).

## Open questions for the maintainer

1. Prioritize **macOS ScreenCaptureKit (Epic 67)** or **Linux PipeWire + Portal (Epic 68)** first?
2. On Linux, is the native XDG Desktop Portal picker UX (`source::list()` returning `"Choose screen or window…"`) acceptable for the GPUI Record screen, or should X11 window enumeration be supported separately?
