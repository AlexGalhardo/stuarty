# SDD-027: Native desktop UI

Status: specified for epics 127 to 132. Packaging, tray, updater and cutover
are extended in epic 133.

## Workspace and transport

The desktop window opens a local workspace through an application-owned
Go helper. The helper starts through an absolute installed path and
receives only local workspace configuration from the process environment.
It uses the same release guard and exclusive workspace lock as the CLI.
The presence of a lock or an incompatible workspace produces a localized
startup error. A second process must not override the owner.

Requests and responses are length-prefixed binary frames. The prefix is a
four-byte unsigned big-endian payload length. The payload is a sequence of
UTF-8 fields, each with a four-byte length prefix. The first request is
`hello` with protocol version `1`. Each request names an operation and
carries a fixed number of positional values. A response starts with `ok`
or `error`. Failures return a stable public code and optionally field
identifiers or existing localization keys. Frames are capped at 4 MiB
and contain at most 64 fields. Malformed or truncated frames end the
session. The UI sends one request at a time on its bridge worker. No
credentials appear in stderr, terminal output, process arguments or
arbitrary errors. EOF or closing the UI closes the owner and its lock.

The initial operations cover account status, setup, sign-in, recovery,
lock, workspace switch and same-service shell reads. The Go adapter
validates the shape of each request and builds any service caller locally.
Operations that require an unlocked account pass through the existing
service gate. The UI refreshes account state while open. A lock, switch
or lost connection clears the protected views and history. Results for a
previous workspace are discarded.

| Operation | Input fields after the operation | Fields after `ok` |
| --- | --- | --- |
| `hello` | Protocol version | Protocol version |
| `open` | Absolute workspace path, or empty for the configured workspace | Account state, username, resolved workspace path, project event sequence |
| `status`, `activity`, `lock` | None | Account state, username, resolved workspace path, project event sequence |
| `create` | Username, email, password, confirmation | One-time recovery key, former copy path if present, username |
| `login` | Username or email, password | Account state, username, resolved workspace path, project event sequence |
| `recover` | Recovery key, new password, confirmation | Account state, username, resolved workspace path, project event sequence |
| `home` | None | Recent project names returned by `ProjectList` |
| `call` | Domain method name, UTF-8 JSON request payload | UTF-8 JSON response payload from `service.Service` |

Domain `call` operations require an unlocked local account (`E_LOCKED` while
locked) and always build `service.Caller{Actor: "local:ui", Scopes:
service.AllScopes, Browser: true}` inside the Go helper. Rust never supplies
caller identity, scopes or vault keys.

## Studio screens (epic 128)

The unlocked sidebar exposes Home, Projects, Video Assets, Image Assets,
Sound Assets, Brand Kit, Writing, History and Settings, preserving the back
navigation stack and breadcrumb.

- **Home and Projects.** Home lists recent projects with production kind,
  workflow progress and quick navigation. Projects supports listing, search,
  creating a project (name, description, SMART goal and kind), inspecting a
  project detail view, trashing/restoring, adding items and double-clicking
  any project card or clickable workflow step to jump directly to its target
  screen (briefing, writing, assets or editors). Optional workflow steps can
  be skipped or restored via `ProjectStepSkip`.
- **Guided Briefing.** Loads questions from `BriefingQuestions` for the
  selected project or production kind, submits structured answers through
  `BriefingAnswer`, and also supports free Markdown brief editing via
  `BriefGet` and `BriefSet`.
- **Asset Libraries (Video, Image, Sound).** Each library tab queries
  `AssetList` by section (`video`, `visual`, `audio`) with text search,
  origin/reusable/sound-kind filtering, storage-size summary, rename
  (`AssetRename`), tagging (`AssetTag`), reveal-in-folder (`AssetReveal`
  validated through `shell.Revealer`), unlink (`AssetUnlink`) and project
  allocation details (`AssetGet`). Importing local files uses the native OS
  file picker (`dialog.pick_files`) or window drag-and-drop paths and opens
  a copy-to-library confirmation modal before invoking `AssetImport`
  (`save_to_library` true or false when linked to a project). Double-clicking
  an asset card opens its details or target editor.
- **Brand Kit.** Loads and saves the workspace Brand Kit (`BrandKitGet`,
  `BrandKitSet`): logo asset hash selection, named hex colour tokens and
  font family weights.
- **Writing.** Lists and filters scripts, commercial copy, captions and blog
  posts across or within projects (`TextList`), edits and saves revisions
  (`TextGet`, `TextWrite`), inspects and restores revisions (`TextRevisions`,
  `TextRevert`), validates captions (`CaptionValidate`), estimates script
  read duration (`ScriptEstimate`), checks blog posts (`PostCheck`) and
  requests AI drafts through `TextDraft` (entering the approval queue when
  required).
- **Global and Per-Project History.** Queries `ActivityList` globally or
  scoped to a project with actor-kind (`all`, `human`, `agent`, `system`)
  and domain filters plus cursor pagination.
- **Untrusted text.** Every project title, asset filename, origin label,
  prompt, script, blog preview and activity actor label renders strictly as
  plain Slint `Text` (never interpreted HTML or markup), paired with explicit
  origin or actor badges.

## Native media presentation and audio engine (epic 129)

`desktop/native/src/media/` renders frames and plays or captures audio
without `<video>`, WebCodecs, Web Audio, WASM or a browser context:

- **Single pixel renderer (`stuarty-renderer`).** `desktop/native/` links
  `renderer/stuarty-renderer` directly as a Rust crate (`rlib`). Go
  `core/plan` produces the frame plan (`PlanWindow` / `ImageFrame`) and
  passes it over the private bridge. `NativeRenderer` feeds the exact plan
  bytes into `stuarty_renderer::host::Renderer` (and `TextHost` for
  rasterized text/shapes) and uploads the resulting premultiplied RGBA8
  buffer directly into `slint::Image::from_rgba8_premultiplied`. Preview
  and `engine/export` remain byte-identical.
- **Bounded prefetch ring buffer and stale-frame cancellation.**
  `FrameScheduler` keeps a bounded frame ring buffer (`capacity <= 32`)
  tagged with a monotonic scrub generation counter. Any seek or scrub
  increments the generation atomically, cancelling in-flight stale renders
  before they touch the UI surface and preventing thread or child leaks.
- **Audio-master clock and engine-rendered PCM.** `AudioEngine` plays only
  engine-rendered PCM (`SoundPreview` / rendered timeline audio) and never
  performs DSP or mixing in Rust (D-166). During playback,
  `AudioMasterClock` derives playback time from the sink's played-sample
  counter so video frames present, hold or drop cleanly within `±30 ms`
  without stalling audio. Paused scrubbing triggers an ~80 ms PCM burst
  around the playhead.
- **Native OS audio and microphone boundary.** Audio output (`AudioSink`)
  and punch-in microphone capture (`MicSource`) are isolated behind
  deterministic traits so CI tests use in-memory fake devices. On Windows,
  an isolated OS boundary module (`os_audio_windows.rs`) calls `winmm.dll`
  (`waveOut*` / `waveIn*`) directly with zero additional third-party crates
  and zero GPL dependencies; macOS/Linux backends or an author-approved
  `cpal` crate plug into the same traits. `MicRecorder` computes a
  display-only input level meter (`0.0..=1.0`), writes standard PCM WAV
  bytes for `service.SoundImportFile`, and guarantees device handle release
  on stop, cancel, error and `Drop`.

## Native Video Editor (epic 130)

`desktop/native/src/editors/video/` implements the standalone and
project-attached Video Editor over `desktop/nativebridge/` with zero domain
or timeline rules in Rust:

- **Strict thin-client gesture mapping.** Canvas transform/crop/rotate
  handles, timeline split/trim/ripple/drag gestures, inspector controls
  (audio FX, captions, blur, color wheels, transitions, speed ramps,
  stabilization, tracking, nested groups) and transcript deletions translate
  UI coordinates or field values directly into typed `service.Edit`,
  `service.Undo`, `service.Redo`, `service.HistoryRevert` and
  `service.Checkpoint*` calls. The preview and timeline redraw solely from
  the committed revision snapshot and `PlanWindow` / `SnapPoints` replies.
- **Virtualized multi-track timeline.** Track rows and clips are culled to
  the visible time span (`[viewport_start_ms, viewport_end_ms]`) and visible
  track window before populating the Slint model so scrolling remains smooth
  with hundreds of clips. Snap guides draw exclusively from `SnapPoints`.
- **CapCut keymap and Command Palette.** `editors/video/keymap.rs` defines
  one action table matching SDD-012 §18.7 (`Space` play/pause, `Ctrl+B`
  split, `Delete` delete, `Ctrl+Z` undo, `Ctrl+Shift+Z` redo, `Ctrl+K`
  command palette, `?` shortcut cheat sheet, `J`/`K`/`L` shuttle,
  `Left`/`Right` frame step, `M` marker, `V` select, `B` blade) with
  rebindable shortcuts and localized labels in EN and pt-BR.
- **Standalone and Export.** Users can open a standalone session
  (`StandaloneVideoCreate`), promote it to a full project
  (`StandalonePromote`), inspect export presets (`ExportPresetList`), check
  constraints (`ExportCheck`), and start single or batch exports
  (`JobStart` / `ExportBatch`, H.264/H.265/AV1).

## Native Image Editor and Sound Editor (epic 131)

- **Native Image Editor (`desktop/native/src/editors/image/`).** Opens
  standalone or project image documents via `ImageCreate` /
  `ImageOpenFromAsset`, renders image plans directly through the single
  native `stuarty-renderer` crate (byte-identical with `engine/export`),
  and sends all edits (`ImageEdit`, `ImageUndo`, `ImageRedo`,
  `ImageCheckpoint*`, `ImageRevert`) over `desktop/nativebridge/`: layers,
  smart guides, transform/flip, Magic Resize, linear/radial gradients,
  curved text, vector frames, LUT/adjustments, and normalized brush-mask /
  spot-heal strokes committed on pointer-up (SDD-012 §24.16). AI retouching
  (`ImageModelEdit`: remove background, generative fill, magic eraser,
  magic expand, upscale) displays plain-text privacy and cost notices and
  enters the approval queue. Export supports PNG, JPEG and WebP via
  `ImageExport`.
- **Native Sound Editor (`desktop/native/src/editors/sound/`).** Opens
  standalone or project audio documents (`SoundCreate`, `SoundDescribe`,
  `SoundEdit`, `SoundUndo`, `SoundRedo`, `SoundCheckpoint*`, `SoundRevert`)
  and displays waveform/spectrogram summaries (`SoundWaveform`,
  `SoundSpectrogram`), trim/fade handles, markers, mastering FX rack,
  parametric EQ bands and loudness meters (`SoundAnalyze`). Playback plays
  exclusively engine-rendered `SoundPreview` PCM via `media::audio` (zero
  UI audio mixing, D-166), displaying "Updating preview" when an edit
  invalidates the rendered buffer. Punch-in recording uses `media::mic`
  with "Hear mix" / "Hear microphone" switches, guaranteed handle release
  on every exit path, and WAV upload to `SoundImportFile`. Export supports
  WAV/MP3/FLAC/AAC with "Save to Sound Assets" and "Send to Video Editor".

## Native studio surfaces (epic 132)

- **Screen Recording and Teleprompter (`screens/record.rs`).** Lists capture
  sources (`RecordingSources`), lets the creator select standalone format
  (`16:9`, `9:16`, `1:1`, `4:5`), start/pause/resume/stop/cancel/confirm
  recordings (`Recording*`), and attach/move a recording to a project. The
  native Teleprompter opens as a dedicated always-on-top window and invokes
  `SetWindowDisplayAffinity(WDA_EXCLUDEFROMCAPTURE)` on Windows so screen
  capture excludes it cleanly.
- **Agent Chat dock, Scene Bar and Library (`screens/chat.rs`, `screens/agent.rs`).**
  Streams hosted ACP and provider chat sessions (`Chat*`), presents
  Allow/Deny permission confirmations (`ChatAnswerPermission`), shows
  curated vs third-party provenance on Skills (`Skill*`), and manages
  Prompts (`Prompt*`) and Memory (`Memory*`). All external tool
  descriptions, agent outputs and filenames render strictly as plain Slint
  text with untrusted badges.
- **Approvals, Cost Ceilings and Publishing Calendar (`screens/approvals.rs`, `screens/publish.rs`).**
  Exposes the unified inbox (`InboxList`), approval decisions
  (`ApprovalDecide`), auto-approval rules with daily budget explanations
  (`ApprovalRule*`), cost ceilings (`CostSummary`, `CostCeilingSet`), and
  month/week/day Publishing Calendar (`CalendarPlan`, `CalendarDaySet`,
  `CalendarQuietSet`, `CalendarSlot*`, `CalendarExport` `.ics`,
  `Publication*`).
- **Connections, Ephemeral OAuth, Webhooks, Local Models and API Keys (`screens/connect.rs`).**
  Normal desktop launches bind zero TCP ports. Only when the user clicks
  Connect for an OAuth flow does `EphemeralOAuthListener` open on
  `127.0.0.1:0`, validate the exact matching `state` parameter, and close
  immediately upon callback, cancel or timeout (SDD-007 T-313). Local
  Models (`ToolsStatus` / `ToolsInstall`) performs zero network downloads
  until explicit user consent is checked (T-314). API keys (`KeyCreate`)
  display the raw secret once and never return it on subsequent reads.

## Packaging, tray service, signed updater and Wails cutover (epic 133)

- **Background service and tray (`desktop/native/src/tray/`, `desktop/nativebridge/rpc_system.go`).**
  Bridges `desktop.service_get` and `desktop.service_set` to `desktop/service`
  (`background.json` in the desktop state folder and per-user `HKCU\...\Run`
  `StuartyDesktop` registration on Windows with zero administrator rights,
  using an in-memory registrar in tests). Supports close-to-tray when
  scheduled posts or an active recording are present, red recording tray
  indicator, Open / Pause publishing / Quit menu transitions with pending
  scheduled-post warning, and automatic normalization (`start_at_sign_in`
  requires `keep_running`).
- **Signed auto-updater (`desktop/native/src/updater/`, `desktop/nativebridge/rpc_system.go`).**
  Bridges `desktop.update_status` and `desktop.update_check` to `desktop/update`
  (SDD-009 §10.5): auto-check is off by default (zero outbound connections),
  explicit checks verify Ed25519 signatures and SHA-256 checksums, download
  progress is tracked cleanly, and a staged update that fails to reach
  healthy boot rolls back to the previous version via the watchdog state
  machine.
- **Standalone packaging and Wails retirement.**
  Windows (`desktop/packaging/windows/stuarty-desktop.iss`), macOS
  (`desktop/packaging/macos/build-dmg.sh`) and Linux
  (`desktop/packaging/linux/build-deb.sh`, `build-appimage.sh`) ship the
  native Rust + Slint `stuarty-desktop` executable alongside its private pipe
  helper `stuarty-nativebridge`, pinned LGPL FFmpeg (Windows),
  `THIRD_PARTY_NOTICES.md`, `licenses/` and `Slint-Royalty-free-2.0.txt`,
  with no WebView2/WebKitGTK runtime and no bundled `stuarty` HTTP server
  process. The legacy Wails v3 module (`desktop/shell/app`) is retired
  (preserved on `legacy/wails-v3-webview`), while `web/` and the
  web/CLI/MCP/Docker `stuarty` binary remain intact.

Account state is `none`, `locked` or `unlocked`. The status poll cannot
extend an active account session. The `activity` call records a user
action. A refused workspace switch keeps the current owner open. Once
the target is successfully opened, the helper closes the previous owner.
Committed project events advance a workspace-local sequence. An unlocked
Home view reloads its project names when the sequence advances. The
sequence is zero while locked and the pipe carries no event payloads.

## Shell and account

One window has a sidebar, top bar and content region. Its visual
hierarchy, semantic light and dark colours, spacing, type and focus
borders use [Stuarty's design system](../design-system.md). The shell
supplies a breadcrumb, back navigation, preferences, keyboard traversal,
status and error messages and a top-level About screen. Feature navigation
lands on implemented views. Project and creative screens land through the
later epics rather than placeholder actions that suggest data was changed.

First run shows the local account form and identifies the workspace.
Creation shows the recovery key once and then returns to sign-in. Login
shows the account identity and uses the same password and validation
rules as the web client. A locked workspace shows the unlock and recovery
actions. Recovery replaces the password through the account manager.
Switching accounts selects another workspace, since ADR-0052 defines one
local account per workspace. The previous workspace is locked and closed
and the next one opens in its own initial account state. Password and key
fields are masked, cleared when submitted or left, and excluded from
copyable diagnostic messages.

Build the UI catalogue from `web/resources/lang/en.json` and
`web/resources/lang/pt-BR.json`. Add missing shared strings there.
Use the existing English fallback and named placeholders. Domain errors
use their public codes or translation keys with safe arguments and never
show a raw helper error. Theme and language preferences can be set from
the account screen without unlocking the workspace.

## Component interaction

Use Slint's editable widgets for selection, keyboard input and IME.
Pair every field with a persistent label and localized help. Tooltip help
appears on hover or focus and dismisses with Escape. Dialogs move focus
inside and restore it to the opener on close. Buttons have accessible
names, keyboard activation, an obvious disabled state and a visible focus
ring under both themes. Status uses text in addition to colour. Use the
Slint Kit examples for reference behaviour across dialogs, sidebar,
breadcrumbs, help and notifications.

Exercise the real window on Windows for Tab and Shift+Tab, Enter, Escape,
a Portuguese dead-key sequence, keyboard-only account recovery and a screen
reader. Re-run on macOS and Linux before cutover. Headless tests exercise
state, focus order and the bridge without a monitor. An OS-level process
check confirms the default launch opens no TCP listener and makes no
outbound connections.
