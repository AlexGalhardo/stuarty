# Plan 010: Retire remaining web/Wails/Docker dead code, deduplicate GPUI screen helpers and align ADRs/site docs

> **FEITO (DONE).** Executed on `release/v0.68.0` (commits `e9de02b05`, `7ff933e6e`, `59caba226`, `bf436d229`). All Step 1–4 deliverables are complete and verified: dead web/Wails/Docker files and notices removed, `desktop/app/src/` helpers consolidated (`cargo fmt`, `cargo clippy --all-targets -- -D warnings`, `cargo test` green), `ADR-0055` recorded and `ADR-0041`/`SDD-012`/`docs/README.md`/`docs/plans/00-roadmap.md` aligned, and `site/content/docs/en/` updated with `check:last-updated`, `check:mdx`, `check:command-mentions`, `test:scripts`, `build`, `check:built`, and `markdownlint-cli2` all passing. `desktop/app/src/diagnostics.rs` was left untouched to respect concurrent plan scope; `service/recording_upload.go` remains intentionally out of scope per the STOP condition.
>
> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving to the
> next step. If anything in the "STOP conditions" section occurs, stop and
> report — do not improvise. When done, update the status row for this plan
> in `plans/README.md` — unless a reviewer dispatched you and told you they
> maintain the index.
>
> **Drift check (run first)**: `git diff --stat beed4a7fd..HEAD -- desktop/service/ desktop/README.md scripts/assert-web-build.sh scripts/image-smoke.sh .dockerignore service/recording_upload.go desktop/app/src/screens/ docs/adrs/ docs/sdds/012-ui-architecture.md docs/README.md site/content/docs/`
> If any in-scope file changed since this plan was written, compare the
> "Current state" excerpts against the live code before proceeding; on a
> mismatch, treat it as a STOP condition.

## Status

- **Priority**: P2
- **Effort**: M
- **Risk**: LOW
- **Depends on**: plans/001-repair-verification-gates-and-desktop-notices.md, plans/002-wire-gpui-installers-release.md
- **Category**: tech-debt
- **Planned at**: commit `beed4a7fd`, 2026-12-25

## Why this matters

Three layers of post-migration debt slow down engineers and agents working on Stuarty v0.67.0+:

1. **Retired web/Wails/Docker dead code**: `desktop/service/` (zero non-test callers), `scripts/assert-web-build.sh`, `scripts/image-smoke.sh`, `.dockerignore`, dead `npmPackages()` / Debian base-image sections in `internal/tools/notices/`, and the 947-line browser-only MediaRecorder upload subsystem (`service/recording_upload.go` + `/recordings/upload*` HTTP routes) remain compiled and tested even though browser UI and Docker deployment moved to `legacy-web`.
2. **Sideways cross-screen coupling in `desktop/app/src/screens/`**: 115 cross-screen imports across 22 edges (`approvals/common`, `projects/{dialog,format,thumbs}`, `video/shared`, `history/clock`) and duplicated divergent utilities (`epoch_seconds` vs `parse_instant`, base-10 vs base-2 byte formatting both labeled `MB`/`GB`, two `Thumbs` image sniffers, 10 copies of `home_dir()`, 3 copies of editor `follow()`).
3. **Architecture and site docs drift**: `ADR-0041` (`one-web-ui-and-the-wails-shell`) is still `Accepted` with no `ADR-0055` recording the GPUI Kit desktop-only pivot; `SDD-012`, `docs/README.md`, `desktop/README.md`, and ~25 pages in `site/content/docs/en/` (including `desktop-updates.mdx`, `guide/desktop.mdx`, `install-windows.mdx`, `record-your-screen.mdx`, `one-renderer.mdx`, `repository-layout.mdx`) still instruct users to download `stuarty-web-localhost`, open the browser UI, or use Wails menus.

## Current state

- `desktop/service/` (`settings.go`, `registrar.go`, `registry_*.go`) — zero non-test imports anywhere in the repository.
- `scripts/assert-web-build.sh`, `scripts/image-smoke.sh`, `.dockerignore` — orphaned web bundle and Docker image artifacts.
- `service/recording_upload.go` (947 lines) + `web/app/http/endpoints.go:659-681` — browser-only MediaRecorder chunk upload endpoints (`RecordingUploadBegin`/`Chunk`/`Finish`) with zero desktop/CLI/MCP callers.
- `desktop/app/src/screens/` — duplicated helpers across `projects/format.rs`, `history/clock.rs`, `record/model.rs`, `video/shared/images.rs`, `projects/thumbs.rs`, `video/editor.rs`, `image/editor.rs`, `sound/editor.rs`, and 10 `USERPROFILE`/`HOME` sites.
- `docs/adrs/0041-one-web-ui-and-the-wails-shell.md`, `docs/sdds/012-ui-architecture.md`, `docs/README.md`, `docs/plans/00-roadmap.md`, `desktop/README.md`, and `site/content/docs/en/**/*.mdx` — outdated web/Wails/Docker references.

Conventions to follow:

- `AGENTS.md` section 3 rule 4: whenever code or architecture diverges from an ADR/SDD, record the new ADR and mark superseded ADRs in the same change.
- `AGENTS.md` section 3 rule 8: all repository docs and code must be in English.
- All `site/content/docs/` edits must pass `cd site && bun run check:last-updated && bun run check:mdx && bun run build && bun run check:built`.

## Commands you will need

| Purpose | Command | Expected on success |
| --- | --- | --- |
| Go lint & tests | `task lint:go && go test -short -count=1 ./...` | exit 0 |
| Desktop Rust checks | `cargo fmt --manifest-path desktop/app/Cargo.toml --check && cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked` | exit 0 |
| Markdown lint | `task lint:md` | exit 0 |
| Site docs checks & build | `cd site && bun run check:last-updated && bun run check:mdx && bun run test:scripts && bun run build && bun run check:built` | exit 0 |

## Suggested executor toolkit

- Invoke `rust-best-practices`, `rust-review`, and `safe-refactor` before restructuring `desktop/app/src/` helpers.

## Scope

**In scope**:

- Delete `scripts/assert-web-build.sh`, `scripts/image-smoke.sh`, `.dockerignore`, and `desktop/service/` (after verifying zero live callers)
- `internal/tools/notices/components.go` and `internal/tools/notices/render.go` (remove dead `npmPackages()` and Debian base-image notice section)
- `desktop/README.md` (rewrite for GPUI Kit `desktop/app/`)
- `desktop/app/src/ui/`, `desktop/app/src/format.rs` (new), `desktop/app/src/screens/` (promote shared utilities, deduplicate `Thumbs`/formatters/`home_dir`/`follow`)
- `docs/adrs/0055-native-gpui-kit-desktop.md` (create), `docs/adrs/0041-one-web-ui-and-the-wails-shell.md` (mark Superseded), `docs/sdds/012-ui-architecture.md` (amendment header), `docs/README.md`, `docs/plans/00-roadmap.md`
- `site/content/docs/en/self-hosting/desktop-updates.mdx`, `site/content/docs/en/guide/desktop.mdx`, `site/content/docs/en/getting-started/install-windows.mdx`, `site/content/docs/en/guide/record-your-screen.mdx`, `site/content/docs/en/concepts/one-renderer.mdx`, `site/content/docs/en/contributing/repository-layout.mdx`, and remaining stale `.mdx` pages referencing retired web/Wails/Docker flows

**Out of scope**:

- Removing `service/recording_upload.go` until SDD-025 section 18 retirement and OpenAPI contract regeneration are confirmed in a dedicated slice (or include as a final verified step only if `web/contract/` tests stay green; see STOP conditions).
- Modifying `web/app/http/signin_page.go` or `stuarty open` behavior without updating `web/app/http/security_test.go`.

## Git workflow

- Branch: `advisor/010-retire-web-remnants-and-align-docs` from the active release branch.
- Commit style: Conventional Commits (`chore(repo): ...`, `refactor(desktop): ...`, `docs(adr): ...`, `docs(site): ...`), header at most 100 chars, lowercase, no trailing period.
- Do NOT push or open a PR.

## Steps

### Step 1: Delete orphaned web/Wails/Docker files and clean up `internal/tools/notices/`

1. Verify zero non-test imports of `desktop/service`: `git grep -n "stuarty/desktop/service"`. Delete `desktop/service/`, `scripts/assert-web-build.sh`, `scripts/image-smoke.sh`, and `.dockerignore`.
2. Remove dead `npmPackages()` (`web/package.json`) and Debian base-image notice generation from `internal/tools/notices/components.go` and `render.go`, then run `go run ./internal/tools/notices`.
3. Rewrite `desktop/README.md` to document building, running, and testing `desktop/app/` (GPUI Kit) and `capture/`.

**Verify**: `go test -short -count=1 ./internal/tools/notices/... ./desktop/... && go run ./internal/tools/notices -check && task lint:go` → exit 0.

### Step 2: Deduplicate shared helpers in `desktop/app/src/`

1. Extract `desktop/app/src/format.rs` consolidating RFC 3339 parsing, clock formatting, and one consistent byte-size formatter (matching the Go server's unit convention), plus one shared `home_dir()` helper (e.g. `crate::api::home_dir` or `crate::ui::paths::home_dir`) replacing all 10 ad-hoc `USERPROFILE`/`HOME` blocks.
2. Promote unified `Thumbs`, `FrameView`, and magic-byte `decode` (PNG/JPEG/WebP/GIF/SVG) from `screens/projects/thumbs.rs` and `screens/video/shared/images.rs` into `desktop/app/src/ui/media.rs`.
3. Extract a shared `percent_encode` helper (removing the duplicate in `diagnostics.rs:501`) and consolidate `screens/approvals/testing.rs` + `screens/projects/testkit.rs` into a single `#[cfg(test)] mod testkit`.
4. Extract the triplicated editor revision-polling `follow()` loop (`video/editor.rs`, `image/editor.rs`, `sound/editor.rs`) into a shared helper.

**Verify**: `cargo fmt --manifest-path desktop/app/Cargo.toml --check && cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked` → exit 0.

### Step 3: Record `ADR-0055` and align `docs/` index and SDD-012

1. Create `docs/adrs/0055-native-gpui-kit-desktop.md` documenting the v0.66.0 pivot to native Rust GPUI Kit, retirement of the browser SPA/Wails/Slint/Docker deployment to `legacy-web`, and preservation of the Go `core/` + local HTTP/CLI/MCP architecture.
2. Mark `docs/adrs/0041-one-web-ui-and-the-wails-shell.md` as `Superseded by ADR-0055`, add an amendment notice at the top of `docs/sdds/012-ui-architecture.md`, update `docs/README.md` (`design/system/` + `design/desktop/` + ADR-0055), and update `docs/plans/00-roadmap.md` active release-train pointer.

**Verify**: `task lint:md && go test -short -count=1 ./internal/tools/... ./web/contract/...` → exit 0.

### Step 4: Update retired browser/Wails/VPS instructions in `site/content/docs/en/`

Update `self-hosting/desktop-updates.mdx`, `guide/desktop.mdx`, `getting-started/install-windows.mdx`, `guide/record-your-screen.mdx`, `concepts/one-renderer.mdx`, `contributing/repository-layout.mdx`, and any remaining `.mdx` pages matching `stuarty-web-localhost`, `Wails`, `web/resources/js`, or `WebCodecs` so every published doc accurately describes the native GPUI Kit desktop studio and actual GitHub Releases updater (aligned with Plan 003). Refresh `lastUpdated` front matter dates as required by `check:last-updated`.

**Verify**: `cd site && bun run check:last-updated && bun run check:mdx && bun run test:scripts && bun run build && bun run check:built && cd .. && task lint:md` → exit 0.

## Test plan

- Add unit tests in `desktop/app/src/format.rs` and `desktop/app/src/ui/media.rs` covering RFC 3339 parsing, byte formatting, clock formatting, and PNG/JPEG/WebP/GIF/SVG magic-byte sniffing.
- Run `task lint:go`, `task lint:md`, `cargo test` in `desktop/app`, and full `site/` checks (`check:last-updated`, `check:mdx`, `test:scripts`, `build`, `check:built`).

## Done criteria

- [x] `desktop/service/`, `scripts/assert-web-build.sh`, `scripts/image-smoke.sh`, and `.dockerignore` are removed and `go test -short ./...` exits 0
- [x] `cargo fmt --manifest-path desktop/app/Cargo.toml --check && cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked` exits 0
- [x] `docs/adrs/0055-native-gpui-kit-desktop.md` exists and `ADR-0041` is marked superseded
- [x] `git grep -n "stuarty-web-localhost\|web/resources/js" site/content/docs/` returns no matches
- [x] `cd site && bun run check:last-updated && bun run check:mdx && bun run build && bun run check:built` exits 0
- [x] `task lint:go && task lint:md` exits 0
- [x] No files outside the in-scope list are modified (`git status`)
- [ ] `plans/README.md` status row updated (maintained by orchestrator)

## STOP conditions

Stop and report back (do not improvise) if:

- Deleting `desktop/service/` or updating `docs/sdds/012-ui-architecture.md` breaks any contract test that parses SDD-012 or imports `desktop/service`.
- Removing `service/recording_upload.go` is attempted — keep it as a separate approved plan since it changes `service.Service`, SDD-000, SDD-025, and generated OpenAPI contracts.

## Maintenance notes

- New shared desktop helpers belong in `desktop/app/src/ui/` or `desktop/app/src/format.rs`; reject new sibling imports between unrelated `screens/*` modules in code review.
- Keep `site/content/docs/en/self-hosting/desktop-updates.mdx` and `what-leaves-your-machine.mdx` synchronized with any updater changes from Plan 003.
