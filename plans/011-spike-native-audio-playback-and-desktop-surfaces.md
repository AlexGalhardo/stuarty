# Plan 011: Spike native in-app audio playback and surface Drive/Figma/MCP, brush retouch, OTIO and face cuts in GPUI

> **FEITO (DONE).** Completed on 2026-12-26 with zero mutations to shipped `Cargo.toml` or `go.mod`. Drift-checked against `HEAD` (noting Plan 007 updates in `screens/video/player.rs` and `screens/sound/editor.rs`) and delivered three self-contained, codebase-verified design plans ready for approval and dispatch:
>
> - **Priority A (Native Audio Playback)**: [`plans/018-design-native-audio-playback.md`](018-design-native-audio-playback.md)
> - **Priority B (Zero-Dependency Desktop Surfaces — Connectors, Image Retouch, OTIO/Face Cuts/Gemini)**: [`plans/019-design-desktop-connectors-retouch-otio.md`](019-design-desktop-connectors-retouch-otio.md)
> - **Priority C (macOS & Linux Native Capture — Epics 67 & 68)**: [`plans/020-design-macos-linux-capture.md`](020-design-macos-linux-capture.md)

## Status

- **Priority**: P3
- **Effort**: L
- **Risk**: MED
- **Depends on**: plans/007-fix-gpui-texture-leaks-timers-and-ui-io.md
- **Category**: direction
- **Planned at**: commit `beed4a7fd`, 2026-12-25

## Why this matters

Stuarty's Go core, Rust renderer, and local AI/connector layers already implement high-value studio capabilities that are currently invisible or blocked in the native GPUI desktop UI:

1. **Silent video playback & external-player sound playback**: `screens/video/player.rs:1-3` explicitly notes *"there is no sound, which the toolkit cannot play"*, and `screens/sound/editor.rs:367-374` renders a full WAV and opens the OS player on every Play press. Adding native in-app audio playback is the single biggest daily-driver unlock for desktop creators.
2. **Unwired Drive, Figma, and external MCP connectors**: `service/connector_ops.go:13-32` already implements and tests Google Drive, Figma, and external MCP server connections (Epic 110 tasks 1–4), waiting only for `service.Service` + HTTP/CLI/MCP + GPUI Connections UI wiring.
3. **Unexposed Image Editor brush/eraser masking & AI retouch**: `core/image/parity.go:100` (`layer.mask_set`) and `service/image_retouch.go:23-115` (`magic_eraser`, `inpaint_fill`, `outpaint_expand`, `upscale`) already work in the backend, while `screens/image/canvas.rs` only supports bounding-box moves/resizes.
4. **Unexposed OTIO interchange, local face-tracked vertical cuts, and Gemini chat**: `service/otio_ops.go:123-280` and `service/facetrack.go:1-120` have zero GPUI entry points, and `service/chat_provider.go:63-66` still lacks the Gemini adapter (Epic 107).
5. **Windows-only native screen capture**: `capture/src/source.rs:41-70` gates all real capture behind `#[cfg(windows)]`; macOS (ScreenCaptureKit) and Linux (PipeWire/Portal) need separate platform spikes (Epics 67–68).

## Current state

- `desktop/app/src/screens/video/player.rs:1-3,206` — renders `"Silent preview · {rate:.0} frames/s"` polling frames over HTTP (`40 ms` tick, `IN_FLIGHT = 2`).
- `desktop/app/src/screens/sound/editor.rs:367-374,475` — exports a WAV file and calls `cx.open_with_system(...)`.
- `service/connector_ops.go:13-32` — `registerExternalKinds`, `validateExternalConnection`, and `externalConnectionWriter` exist as internal code not yet wired onto `service.Service`.
- `service/image_retouch.go:23-115` — approval- and ceiling-gated `inpaint_fill`, `magic_eraser`, `outpaint_expand`, `upscale`.
- `service/otio_ops.go:123-280` — `ProjectOtioExport` and `ProjectOtioImport` (dry-run, media match, undo).
- `service/facetrack.go:1-120` & `service/cuts.go` — local ONNX YuNet face tracking and vertical 9:16 cut proposals.
- `capture/src/source.rs:41-70` — non-Windows builds return empty sources and `"capture exists only on Windows in this version"`.

Documented constraints to honor:

- `AGENTS.md` section 3 rule 1 & 2: GPUI Kit desktop views remain thin clients — all audio mixing, retouch validation, approval gating, and connector credential storage stay in Go `core/` + `service/`.
- `AGENTS.md` section 3 rule 5 & 9: zero GPL/LGPL-linked Rust crates; every new Rust crate (e.g., `cpal`/`rodio`, macOS/Linux capture crates) requires explicit maintainer approval and SPDX verification in `desktop/app/deny.toml` and `internal/tools/notices/spdx.go`.
- `docs/sdds/007-security-model.md` T-220: local MCP server commands require `E_PRIVILEGED_SESSION` guards; `task lint:budget` must remain under the NFR-020 MCP token budget.

## Commands you will need

| Purpose | Command | Expected on success |
| --- | --- | --- |
| MCP surface budget check | `task lint:budget` | exit 0, within NFR-020 ceiling |
| Go contract & service tests | `go test -short -count=1 ./service/... ./web/contract/...` | exit 0 |
| Desktop Rust checks | `cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked` | exit 0 |
| Markdown lint | `task lint:md` | exit 0 |

## Suggested executor toolkit

- Invoke `gpui-kit-desktop`, `rust-best-practices`, and `lean-build` when scoping each design slice.

## Scope

**In scope** (design/spike deliverables only):

- Prototype/spike evaluation notes and proposed SDD amendments under `docs/plans/` or `plans/` for the 5 slices below
- Crate license & dependency-tree audit (`cargo tree` / SPDX check) for any proposed Rust audio or capture crate (in `spikes/`, never modifying shipped `Cargo.toml` without author sign-off)
- FigCraft design boards under `design/desktop/` for each new GPUI panel before implementation starts (`design/system/README.md` checklist)

**Out of scope**:

- Adding unapproved dependencies to `desktop/app/Cargo.toml`, `capture/Cargo.toml`, or `go.mod`.
- Implementing all 5 product features in one PR — each approved slice must become its own focused implementation plan.

## Git workflow

- Branch: `advisor/011-spike-desktop-direction` (or one branch per approved slice).
- Commit style: Conventional Commits (`docs(plan): ...`, `docs(sdd): ...`), header at most 100 chars, lowercase, no trailing period.
- Do NOT push or open a PR.

## Steps

### Step 1: Spike native in-app audio playback for GPUI Video & Sound Editors (Priority A)

1. Evaluate MIT/Apache-2.0 Rust audio crates (`rodio` vs `cpal` + minimal WAV/PCM ring buffer) in a disposable spike under `spikes/` verifying zero GPL/LGPL transitive deps and clean compilation on Windows/macOS/Linux.
2. Specify the local HTTP audio-preview streaming contract (leveraging existing `service/audio_preview.go` cached WAV windows) and master-clock synchronization between audio sample playback and `desktop/app/src/screens/video/player.rs` frame polling.
3. Produce a concrete dependency-approval checklist + standalone implementation plan (`plans/012-native-audio-playback.md`).

**Verify**: Written spike report lists exact crate versions, full license closure, API contract, and open questions for maintainer approval.

### Step 2: Specify thin-client wiring for already-built backend features (Priority B — zero new crates)

Draft narrow, zero-dependency implementation plans for the three backend-ready capabilities:

1. **Epic 110 completion (Drive, Figma, external MCP connectors)**: exact `service.Service` methods, `task lint:budget` impact analysis, `E_PRIVILEGED_SESSION` checks, and `screens/connections/add.rs` UI design.
2. **Image Editor interactive brush/eraser & AI retouch**: pointer stroke capture in `screens/image/canvas.rs` emitting `layer.mask_set` and inspector controls for `magic_eraser`, `inpaint_fill`, `outpaint_expand`, and `upscale`.
3. **Video Editor OTIO + Face-Tracked Vertical Cuts + Gemini Chat**: Import/Export `.otio` menu actions, Face Framing / Vertical Cuts panel calling `service/facetrack.go` & `service/cuts.go`, and Gemini tool-calling adapter in `service/providers/`.

**Verify**: `task lint:md` exits 0 on all written design/plan files and each plan passes the `shadcn/improve` quality bar.

### Step 3: Scope macOS and Linux capture spikes (Priority C — Epics 67 & 68)

Document the exact OS crate candidates (macOS ScreenCaptureKit + AVFoundation; Linux `ashpd` XDG Desktop Portal + PipeWire), permission UX flows, and CI matrix requirements behind `capture/src/source.rs`'s existing `RunningSource` and `AudioInput` traits so Epics 67 and 68 can be approved and dispatched independently.

**Verify**: `task lint:md` exits 0 and open questions/license approvals are listed clearly for maintainer sign-off.

## Test plan

- For this spike plan, verification is documentary and non-invasive: `task lint:md` exits 0, no shipped `Cargo.toml` or `go.mod` is mutated, and every proposed API/endpoint is verified against existing Go symbols in `service/`.

## Done criteria

- [x] Audio playback spike report completed with exact crate license audit and master-clock design (`plans/018-design-native-audio-playback.md`)
- [x] Implementation plans drafted for (a) Connectors (Epic 110), (b) Image Brush/Retouch, and (c) OTIO + Face Cuts + Gemini (`plans/019-design-desktop-connectors-retouch-otio.md`)
- [x] Cross-platform capture spike briefs drafted for macOS (Epic 67) and Linux (Epic 68) (`plans/020-design-macos-linux-capture.md`)
- [x] `markdownlint-cli2` exits 0
- [x] No shipped source files or manifests modified for Plan 011
- [ ] `plans/README.md` status row updated (handled by coordinator)

## STOP conditions

Stop and report back (do not improvise) if:

- Maintainer wants to prioritize one slice immediately before completing the other spike briefs — execute only the selected slice.
- Any candidate audio or capture crate pulls a copyleft/unapproved license — reject that candidate and propose an alternative.

## Maintenance notes

- Every new GPUI screen or panel designed during these spikes must follow `design/system/README.md` (FigCraft Dark/Light boards first, `palette(cx)` colors only, `ui::tokens` 4 px spacing grid).
- Re-check `task lint:budget` whenever wiring new MCP tools for Connectors or OTIO.
