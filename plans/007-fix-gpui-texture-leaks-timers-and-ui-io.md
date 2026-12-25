# Plan 007: Fix GPUI decoded-image leaks, duplicate timers, ChatDock races and main-thread disk I/O

> **FEITO (DONE).** Implemented on branch `subagent-Plan-007-GPUI-Stability-self-2f831529`.
>
> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving to the
> next step. If anything in the "STOP conditions" section occurs, stop and
> report — do not improvise. When done, update the status row for this plan
> in `plans/README.md` — unless a reviewer dispatched you and told you they
> maintain the index.
>
> **Drift check (run first)**: `git diff --stat beed4a7fd..HEAD -- desktop/app/src/app.rs desktop/app/src/screens/video/player.rs desktop/app/src/screens/video/editor.rs desktop/app/src/screens/video/shared/images.rs desktop/app/src/screens/projects/thumbs.rs desktop/app/src/screens/record.rs desktop/app/src/screens/writing/teleprompter.rs desktop/app/src/shell/chat.rs desktop/app/src/screens/settings/diagnostics.rs desktop/app/src/screens/brand.rs desktop/app/src/ui/account.rs desktop/app/src/screens/sound/editor.rs`
> If any in-scope file changed since this plan was written, compare the
> "Current state" excerpts against the live code before proceeding; on a
> mismatch, treat it as a STOP condition.

## Status

- **Priority**: P1
- **Effort**: M
- **Risk**: LOW
- **Depends on**: plans/001-repair-verification-gates-and-desktop-notices.md
- **Category**: bug
- **Planned at**: commit `beed4a7fd`, 2026-12-25

## Why this matters

Long editing sessions in the native GPUI Kit desktop app currently suffer from five cumulative stability and responsiveness bugs:

1. Decoded bitmaps and GPU atlas textures in `Thumbs` and `FrameView` are never released when screens are dropped on route changes, permanently leaking VRAM/RAM until exit.
2. Playback (`video/player.rs`), teleprompter (`record.rs`, `writing/teleprompter.rs`), and media-processing reload timers (`video/editor.rs`) spawn unguarded detached loops that stack concurrently on rapid pause/resume or edits, multiplying scroll speed and creating cascading 1 Hz reload storms.
3. `ChatDock::find_session` applies stale responses across project/profile switches without checking generation, and `ChatDock::poll` stacks overlapping `refresh()` calls.
4. Synchronous disk reads/writes (`diagnostics.rs`, `brand.rs`, `ui/account.rs`, `app.rs` `diagnostics::record`) run directly on the GPUI UI thread, stalling frame rendering on slow disks or antivirus scans.
5. `SoundEditor::fetch_peaks` invalidates every clip's waveform whenever the document revision changes (e.g. moving a master LUFS slider) and never prunes deleted clip IDs, while `assets.rs` and `projects.rs` spawn unbounded concurrent thumbnail/frame TCP connections.

## Current state

- `desktop/app/src/screens/video/shared/images.rs:25-90` and `desktop/app/src/screens/projects/thumbs.rs:13-41` — neither `Thumbs` nor `FrameView` releases retained `Arc<Image>` handles on teardown.
- `desktop/app/src/screens/video/player.rs:125-148` — `tick` checks `!ended && since >= loop_started`, so pausing and resuming within 40 ms lets two playback loops run simultaneously.
- `desktop/app/src/screens/record.rs:474-503` and `desktop/app/src/screens/writing/teleprompter.rs:39-68` — `toggle_prompter` / `Teleprompter::toggle` spawn detached 50 ms loops with no generation counter or stored `Task<()>`.
- `desktop/app/src/screens/video/editor.rs:221-226` — spawns a 1 s `reload()` timer with no `processing_poll: bool` guard (unlike `assets.rs:141-145`).
- `desktop/app/src/shell/chat.rs:307-375` — `find_session` has no `session_gen` check; `poll()` calls `refresh(cx)` without a `refreshing: bool` guard.
- `desktop/app/src/screens/settings/diagnostics.rs:26,39-42,72,138,142,212`, `desktop/app/src/screens/brand.rs:212-215`, `desktop/app/src/ui/account.rs:148-156`, `desktop/app/src/app.rs:219,230` — perform sync filesystem I/O on the UI thread; `diagnostics.rs:212` rebuilds the full Markdown report on every render frame.
- `desktop/app/src/screens/sound/editor.rs:174-200`, `desktop/app/src/screens/assets.rs:159-174`, `desktop/app/src/screens/projects.rs:68-78,128-146` — full waveform invalidation on every edit and unbounded concurrent thumbnail spawns.

Verified excerpt from `desktop/app/src/screens/video/player.rs:126-148`:

```rust
	fn tick(&mut self, loop_started: Instant, window: &mut Window, cx: &mut Context<Self>) -> bool {
		let (Some((since, from)), Some(document)) = (self.player.clock, self.document()) else {
			return false;
		};
		let (frame, ended) = played(from, since.elapsed(), document.fps(), document.length());
		self.playhead = frame;
		...
		!ended && since >= loop_started
	}
```

Verified excerpt from `desktop/app/src/shell/chat.rs:307-326`:

```rust
	fn find_session(&mut self, cx: &mut Context<Self>) {
		self.session = None;
		self.conversation = Conversation::default();
		self.error = None;

		let (Some(project), Some(profile)) = (self.project.clone(), self.profile.clone()) else {
			return;
		};

		load::call(
			cx,
			move |client| client.get::<Sessions>(&format!("/projects/{}/chat/sessions", encode(&project.id))),
			move |dock, result, cx| match result {
				Ok(found) => {
					dock.session = found.sessions.into_iter().find(|s| s.profile == profile);
					dock.refresh(cx);
				}
				Err(error) => dock.error = Some(error),
			},
		);
	}
```

Conventions to follow:

- Follow `rust-best-practices`, `rust-review`, and `gpui-kit-desktop` skills.
- Keep `unsafe_code = "forbid"` and zero clippy warnings (`-- -D warnings`).
- Storing `Option<Task<()>>` on a GPUI view cancels the previous task automatically on replacement or drop.

## Commands you will need

| Purpose | Command | Expected on success |
| --- | --- | --- |
| Desktop Rust format | `cargo fmt --manifest-path desktop/app/Cargo.toml --check` | exit 0 |
| Desktop Clippy | `cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings` | exit 0, 0 warnings |
| Desktop tests | `cargo test --manifest-path desktop/app/Cargo.toml --locked` | exit 0, all unit + smoke tests pass |

## Suggested executor toolkit

- Invoke `rust-best-practices`, `rust-review`, and `gpui-kit-desktop` before modifying `desktop/app/src/`.

## Scope

**In scope**:

- `desktop/app/src/app.rs`
- `desktop/app/src/screens/video/player.rs`
- `desktop/app/src/screens/video/editor.rs`
- `desktop/app/src/screens/video/shared/images.rs`
- `desktop/app/src/screens/projects/thumbs.rs`
- `desktop/app/src/screens/projects.rs`
- `desktop/app/src/screens/assets.rs`
- `desktop/app/src/screens/brand.rs`
- `desktop/app/src/screens/image/editor.rs`
- `desktop/app/src/screens/sound/editor.rs`
- `desktop/app/src/screens/record.rs`
- `desktop/app/src/screens/writing/teleprompter.rs`
- `desktop/app/src/shell/chat.rs`
- `desktop/app/src/screens/settings/diagnostics.rs`
- `desktop/app/src/screens/settings/system.rs`
- `desktop/app/src/screens/auth.rs`
- `desktop/app/src/ui/account.rs`

**Out of scope**:

- Moving/renaming `screens/` helper modules across crate boundaries — handled in Plan 010.
- Adding native audio playback — handled in Plan 011.

## Git workflow

- Branch: `advisor/007-fix-gpui-leaks-timers-io` from the active release branch.
- Commit style: Conventional Commits (`fix(desktop): ...`, `perf(desktop): ...`), header at most 100 chars, lowercase, no trailing period.
- Do NOT push or open a PR.

## Steps

### Step 1: Guard playback, teleprompter, and media-processing timers against concurrent loops

1. In `video/player.rs`, add a monotonic `play_gen: u64` (or store `play_task: Option<Task<()>>` on `Player`) incremented on every `play()`/`pause()`, and exit `tick()` immediately if `self.player.play_gen != gen`.
2. In `record.rs` (`toggle_prompter`) and `writing/teleprompter.rs` (`Teleprompter::toggle`), store `prompter_task: Option<Task<()>>` (dropping on stop/drop) or check a `prompter_gen: u64` counter (matching `record.rs:202` `countdown_gen`).
3. In `video/editor.rs:221-226`, store `processing_poll: Option<Task<()>>` (or a `processing_poll: bool` guard matching `assets.rs:141-145`) so only one 1-second reload timer is active at a time.

**Verify**: `cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked` → exit 0.

### Step 2: Release GPUI decoded images and textures on screen teardown

Add `clear(&mut self, window: &mut Window, cx: &mut App)` to `FrameView`, `video::shared::images::Thumbs`, and `projects::thumbs::Thumbs` calling `images::release(img, window, cx)` on every retained `Arc<Image>`. Add a `release_resources(&mut self, window: &mut Window, cx: &mut App)` (or `cx.on_release_in` / explicit hook invoked inside `Studio::open` and `Studio::lock` before dropping `self.screen`) for `ProjectsScreen`, `AssetsScreen`, `BrandScreen`, `VideoEditor`, and `ImageEditor`.

**Verify**: `cargo test --manifest-path desktop/app/Cargo.toml --locked` → exit 0 (including `smoke.rs` rendering every screen without panicking on drop).

### Step 3: Guard `ChatDock::find_session` and `refresh` against races and overlapping polls

In `desktop/app/src/shell/chat.rs`:

1. Add `session_gen: u64` incremented at the start of `find_session`; ignore responses where `dock.session_gen != gen`.
2. Add `refreshing: bool` set to `true` before starting `refresh` and cleared in its callback; skip `poll()` refreshes while `dock.refreshing` is `true`.

**Verify**: `cargo test --manifest-path desktop/app/Cargo.toml --locked shell::chat` → exit 0.

### Step 4: Move synchronous filesystem I/O off the GPUI UI thread and cache Diagnostics report

1. In `screens/settings/diagnostics.rs`, move `diagnostics::entries()`, `diagnostics::clear()`, and `std::fs::write` into `cx.background_spawn`, and cache the formatted `report_preview: SharedString` on the screen struct whenever `entries` updates instead of rebuilding it on every `render()`.
2. In `screens/brand.rs` (`export`) and `ui/account.rs` (`save_codes`), move serialization and file writes into `cx.background_spawn`.
3. Provide a non-blocking helper (e.g. `diagnostics::record_async` or spawn via `cx.background_spawn`) for `diagnostics::record` calls invoked from UI handlers (`app.rs:219,230`, `settings/system.rs:248,315`, `auth.rs:380`).

**Verify**: `cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked` → exit 0.

### Step 5: Key `SoundEditor` clip waveforms by clip audio identity and bound concurrent thumbnail fetches

1. In `screens/sound/editor.rs:174-200`, replace the `(revision, Peaks)` cache key with a tuple of the clip's waveform-affecting properties `(asset_id, source_in_ms, duration_ms, gain_or_trim)` and prune keys whose clip IDs no longer exist after reload.
2. In `screens/projects/thumbs.rs`, bound concurrent in-flight fetches (e.g., `MAX_IN_FLIGHT = 4` with a `VecDeque` queue drained as requests finish) so large workspaces never open dozens of simultaneous local TCP connections.

**Verify**: `cargo fmt --manifest-path desktop/app/Cargo.toml --check && cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked` → exit 0.

## Test plan

- Add unit tests in:
  - `video/player.rs`: rapid pause/resume increments `play_gen` and invalidates prior generation ticks.
  - `shell/chat.rs`: stale `session_gen` response is ignored; overlapping `refresh()` while `refreshing == true` is skipped.
  - `screens/sound/editor.rs`: clip waveform key stays unchanged on unrelated document revision bumps (e.g., master LUFS change) and prunes deleted clips.
  - `screens/projects/thumbs.rs`: queue caps concurrent in-flight fetches at `MAX_IN_FLIGHT`.

## Done criteria

- [ ] `cargo fmt --manifest-path desktop/app/Cargo.toml --check` exits 0
- [ ] `cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings` exits 0
- [ ] `cargo test --manifest-path desktop/app/Cargo.toml --locked` exits 0 with all existing and new unit + smoke tests passing
- [ ] No files outside the in-scope list are modified (`git status`)
- [ ] `plans/README.md` status row updated

## STOP conditions

Stop and report back (do not improvise) if:

- `cx.drop_image` inside `on_release_in` panics when called during window close (if so, perform explicit teardown in `Studio::open` / `Studio::lock` before replacing `self.screen` rather than inside `on_release_in`).
- `SoundEditor` waveform endpoint depends on track-level effects that are not represented in the clip struct (inspect `service/audio_waveform.go` before choosing the cache key).

## Maintenance notes

- Whenever a new GPUI screen caches `Arc<Image>` thumbnails or frames, wire it through the shared `Thumbs` / `FrameView` release hook so route navigation never leaks GPU textures.
- Prefer storing `Option<Task<()>>` on views over `.detach()` for any repeating timer loop.
