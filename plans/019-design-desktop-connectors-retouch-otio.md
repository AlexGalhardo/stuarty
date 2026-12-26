# Plan 019: Design zero-dependency GPUI surfaces for Connectors, Image Retouch, OTIO, Face Cuts, and Gemini Chat

> **PENDENTE (TODO).** Design plan produced by Plan 011 (Priority B). Requires **zero new Rust or Go dependencies**. Every backend capability below already exists in `core/` and `service/`; this plan specifies the exact thin-client wiring and security/budget checks for three independent implementation PRs.

## Status

- **Priority**: P2
- **Effort**: L (split into 3 independent M-sized implementation slices)
- **Risk**: LOW
- **Depends on**: plans/011-spike-native-audio-playback-and-desktop-surfaces.md
- **Category**: direction
- **Planned at**: 2026-12-26

## Why this matters

Three major studio features are already implemented and tested in Go `core/` and `service/` but have no native GPUI Kit entry points yet:

1. **Drive, Figma, and external MCP connectors** (`service/connector_ops.go`, Epic 110 tasks 1–4) are internal helpers not yet wired onto `service.Service`, HTTP/CLI/MCP, or `desktop/app/src/screens/connections/add.rs`.
2. **Image Editor brush/eraser masks and AI retouch** (`core/image/parity.go` `layer.mask_set` + `service/image_retouch.go` `inpaint_fill`, `magic_eraser`, `outpaint_expand`, `upscale`) work in the backend while `desktop/app/src/screens/image/canvas.rs` only moves and resizes layer bounding boxes.
3. **Video Editor OTIO import/export, local face-tracked vertical cuts, and Gemini chat** (`service/otio_ops.go`, `service/facetrack.go`, `service/cuts.go`, `service/chat_provider.go`) already expose HTTP endpoints (`GET/POST /projects/{id}/otio`, `POST /projects/{id}/jobs` `kind: "face_track"`, `GET /projects/{id}/cuts`) with zero GPUI buttons, while `service/providers/chat.go` lacks a Gemini `ChatProvider` adapter.

All three slices require **zero new crates or Go modules** and keep every business rule, approval gate, cost ceiling, and security check strictly inside Go `core/` + `service/` (`AGENTS.md` section 3 rules 1 and 2).

---

## Slice A: External Connectors — Google Drive, Figma, and External MCP (Epic 110)

### Backend symbols already built

- `service/connector_ops.go:25-33`: `registerExternalKinds(m *connections.Manager, version string) *mcpclient.Manager` registers `coreconn.KindGoogleDrive`, `coreconn.KindFigma`, and `coreconn.KindMCPServer`.
- `service/connector_ops.go:38-48`: `validateExternalConnection(spec connections.Spec, secret []byte) error` validates specs and credential documents via `core/connection.Validate`.
- `service/connector_ops.go:57-76`: `(*svc).externalConnectionWriter(ctx, kind, hosts, secret, previous)` enforces `ScopeAdmin`, forbids project-limited keys, and returns `E_PRIVILEGED_SESSION` unless `c.Browser == true` whenever `coreconn.WriteNeedsPerson(...)` is true (SDD-014 §14.6, SDD-007 T-220 — above all local MCP stdio commands, tool allowlists, agent sharing, image hosts, and Drive exports).

### Wiring specification

1. **Service lifecycle (`service/service.go`, `service/new.go`, `service/connections_ops.go`)**:
   - Call `s.mcpClients = registerExternalKinds(s.conns, s.version)` in `service.New`.
   - Call `validateExternalConnection` inside `ConnectionCreate` after `connections.Normalize`.
   - Route `ConnectionCreate`, `ConnectionRemove`, and external MCP configuration writes through `externalConnectionWriter` so T-220 holds on every surface (HTTP, CLI, MCP).
   - Stop a removed MCP server connection via `s.mcpClients.Stop(id)` in `ConnectionRemove` and stop all servers on shutdown via `s.mcpClients.Close()`.
2. **HTTP & CLI routes (`web/app/http/endpoints.go`, `web/app/cli/`)**:
   - Reuse existing `GET/POST/DELETE /api/v1/connections` and `POST /api/v1/connections/{id}/test` for Google Drive, Figma, and external MCP CRUD.
   - Add read/list endpoints for Drive browse/import, Figma frame import, and external MCP tool discovery/toggle (all write actions for local MCP server commands and allowlists require `Caller.Browser`, returning `E_PRIVILEGED_SESSION` to local tokens, API keys, CLI, and MCP).
   - **MCP surface budget check (`task lint:budget`, NFR-020)**: do **not** add new top-level MCP tools for creating/modifying external connections (SDD-007 T-43 & T-220 forbid agent writes to connections). If external MCP/Drive/Figma read actions are surfaced to agents, fold them into existing consolidated tool schemas or keep them out of the MCP tool list until `task lint:budget` confirms headroom under the NFR-020 ceiling.
3. **GPUI Connections UI (`desktop/app/src/screens/connections/add.rs` & `cards.rs`)**:
   - Design FigCraft Light/Dark boards first (`design/system/README.md`, `palette(cx)`, 4 px `ui::tokens` grid).
   - Extend `Way` enum in `add.rs:28-33` with `Way::Connectors` (or tabs for **Google Drive**, **Figma**, **External MCP**).
   - External MCP form supports remote HTTPS MCP endpoint (with host allowlist display) and local stdio MCP command (explicitly warned as executing a local command, editable only in the privileged desktop session).
   - Show discovered tools with per-tool enable checkboxes and an explicit `"Share with agents"` opt-in toggle (off by default).

### Acceptance checks for Slice A

- `go test -race -count=1 ./core/connection/... ./service/... ./web/app/http/...`
- `go test -run TestSecurity_T220 ./...` and `go run ./internal/tools/threatcheck`
- `task lint:budget` exits 0 within NFR-020
- `cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked`

---

## Slice B: Image Editor Brush/Eraser Masking & AI Retouch

### Backend symbols already built

- `core/image/parity.go` & `core/image/cases_look_test.go`: `layer.mask_set` supports geometric masks (`rect`, `rounded_rect`, `layer`) and brush stroke arrays (`Base`, `Strokes []coreimage.Stroke`, validated by `coreimage.BrushViolations`, bounded by `coreimage.MaxStrokes`).
- `service/image_retouch.go:23-155`: `prepareRetouch` and `checkRetouchArgs` implement approval- and cost-ceiling-gated `image.edit` jobs for:
  - `magic_eraser` (`strokes`, optional `base`, no prompt)
  - `inpaint_fill` (`strokes`, optional `base`, required `prompt`)
  - `outpaint_expand` (`expand: {left, top, right, bottom}`, each `0..=2048`, optional `prompt`)
  - `upscale` (`scale: 2 | 4`, no prompt)

### Wiring specification

1. **Canvas pointer stroke capture (`desktop/app/src/screens/image/canvas.rs`)**:
   - Introduce a thin UI tool enum `CanvasTool { Select, BrushMask, EraserMask, RetouchMask }` (never a `bool` flag).
   - When `BrushMask`, `EraserMask`, or `RetouchMask` is active on a non-locked image layer, pointer-down/move/up records canvas-pixel polyline points via existing `Editor::local(event.position)` (`canvas.rs:64-72`), simplifies dense points client-side only for display/payload compactness, and paints a translucent overlay preview in GPUI `canvas(...)`.
   - On stroke completion in `BrushMask`/`EraserMask` mode, send a single undoable `layer.mask_set` command to the server and re-render the authoritative composited bitmap from the server (`AGENTS.md` rule 2: UI never computes the final masked pixels).
   - In `RetouchMask` mode, hold the recorded `Vec<Stroke>` in temporary tool state until the user submits `magic_eraser` or `inpaint_fill`, then clear the overlay upon job start.
2. **Inspector Retouch panel (`desktop/app/src/screens/image/inspector.rs`)**:
   - Add a **Mask & Retouch** collapsible section for selected image layers:
     - Brush diameter slider (`4..256 px`), hardness/feather control, Clear mask button.
     - Action buttons: **Magic Eraser**, **Inpaint Fill** (with prompt input), **Outpaint Expand** (L/T/R/B pixel inputs, `0..2048`), **Upscale** (`2x` / `4x`), plus a provider connection selector (filtered to connections supporting `image_edit`).
   - Submitting any AI retouch action calls `POST /api/v1/projects/{id}/jobs` (`kind: "image.edit"`, `args: {operation, layer_id, connection_id, ...}`).
   - Respect the approval queue and cost ceilings: if the job enters `awaiting_approval`, display an inline banner with a button navigating straight to `Route::Approvals` (never auto-approving).

### Acceptance checks for Slice B

- `go test -race -count=1 ./core/image/... ./service/... -run "TestImage|TestRetouch|TestMask"`
- Unit tests in `desktop/app/src/screens/image/` verifying pointer coordinate mapping (`local`), stroke serialization matching `coreimage.Stroke` JSON schema, and `OutpaintExpand` bounds validation.
- `cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked`

---

## Slice C: Video Editor OTIO Interchange, Face-Tracked Vertical Cuts & Gemini Chat

### Backend symbols already built

- **OTIO (`service/otio_ops.go`, `web/app/http/endpoints.go:145-150`)**:
  - `GET /api/v1/projects/{id}/otio` (`ProjectOtioExport`) returns `{file_name, content, lost, revision}`.
  - `POST /api/v1/projects/{id}/otio` (`ProjectOtioImport`) accepts `{base_revision, path, dry_run, allow_partial}` and returns `{applied, unresolved_media, matched_media, lost, warnings, revision}`.
- **Face tracking & vertical cuts (`service/facetrack.go`, `service/cuts.go`, `web/app/http/endpoints.go:436-442`)**:
  - `POST /api/v1/projects/{id}/jobs` with `kind: "face_track"` and `args: {asset_id, fps?, start_ms?, end_ms?}` runs the local ONNX YuNet face helper (returns `E_TRANSCRIBE_UNAVAILABLE` with exact `missing` files and `install_command` if the local AI helper is not installed yet).
  - `GET /api/v1/projects/{id}/cuts?asset_id=<id>&count=<n>&min_ms=<m>&max_ms=<m>` (`CutsPropose`) returns `{media_file, proposals: [{n, title, start_ms, end_ms, words, face_share, batch}]}` without mutating the project.
- **Gemini chat provider (`service/providers/chat.go`, `service/chat_provider.go:63-66`, Epic 107)**:
  - `providers.ChatProvider` defines `Framing() int` and `ChatStep(ctx, cred, ChatStepRequest) (ChatStepResult, error)` using the gated outbound client of `connections.Credential`.

### Wiring specification

1. **Video Editor OTIO menu (`desktop/app/src/screens/video/`)**:
   - Add **Export OpenTimelineIO (.otio)…** and **Import OpenTimelineIO (.otio)…** items to the Video Editor toolbar/menu.
   - Export calls `GET /projects/{id}/otio`, opens a native save dialog defaulting to `file_name`, writes `content`, and shows a summary notification listing `lost.len()` items if non-zero.
   - Import opens a native file picker for `.otio`, calls `POST /projects/{id}/otio` with `dry_run: true` first, shows a review modal listing `matched_media`, `unresolved_media`, `lost`, and `warnings` (all rendered as plain untrusted text), and lets the person confirm full import or `allow_partial: true` (one undoable batch).
2. **Face Framing & Vertical Cuts panel (`desktop/app/src/screens/video/`)**:
   - Add a **Vertical Cuts (9:16)** panel/drawer on selected video assets:
     - Step 1: check readiness / trigger `face_track` job via `POST /projects/{id}/jobs`. If the server returns `E_TRANSCRIBE_UNAVAILABLE`, render the exact missing files, byte size, and install action (`tools:install`) without auto-downloading (`SDD-007 T-26`).
     - Step 2: once transcript + face track exist, call `GET /projects/{id}/cuts` and render each proposal card (`title`, duration `start_ms..end_ms`, word count, `face_share / 10`%).
     - Step 3: clicking **Create 9:16 timeline** executes the three-step sequence documented in `service/cuts.go:30-32`: `ProjectItemAdd` (9:16 timeline) -> `MediaImport` (`media_file`) -> apply `proposal.batch`.
3. **Gemini `ChatProvider` adapter (`service/providers/gemini_chat.go`, Epic 107)**:
   - Implement `ChatProvider` on the existing Gemini provider adapter using Google's `generateContent` JSON endpoint through the connection's gated `http.Client` (no new Go SDK dependency, no outbound call outside the Gemini connection's allowed host).
   - Map `ChatTool` -> `functionDeclarations`, `ChatMessage` (`RoleUser`, `RoleAssistant`, `RoleTool`) -> `contents` (`functionCall` / `functionResponse`), and preserve `Raw` assistant parts for thought/signature continuity.
   - Register in `service/providers/registry.go`, update the hint in `service/chat_provider.go:65` to include Gemini, and add offline unit tests in `service/providers/` matching `adapters_test.go` and `nonet_test.go`.

### Acceptance checks for Slice C

- `go test -race -count=1 ./service/providers/... ./service/... -run "TestGemini|TestOtio|TestCuts|TestFaceTrack"`
- `go test -run TestSecurity_T10 ./...` (proves zero unintended outbound connections)
- `cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked`

## Open questions for the maintainer

1. Which slice should be dispatched first: **Slice A (Epic 110 Connectors)**, **Slice B (Image Brush & Retouch)**, or **Slice C (OTIO + Vertical Cuts + Gemini Chat)**?
2. For Slice A, should external MCP / Drive / Figma read operations remain HTTP + GPUI only for v0.69.0 (zero MCP token-budget impact), or also expose MCP tools within the NFR-020 ceiling?
