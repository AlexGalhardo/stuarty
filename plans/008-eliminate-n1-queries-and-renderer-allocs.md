# Plan 008: Eliminate Go library/project N+1 scans and per-frame allocations in GPU renderer and capture

> **FEITO (DONE).** Implemented and verified across `capture/`, `renderer/stuarty-renderer-gpu/`, `service/`, and `web/app/store/`. (`plans/README.md` left to the coordinator.)
>
> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving to the
> next step. If anything in the "STOP conditions" section occurs, stop and
> report — do not improvise. When done, update the status row for this plan
> in `plans/README.md` — unless a reviewer dispatched you and told you they
> maintain the index.
>
> **Drift check (run first)**: `git diff --stat beed4a7fd..HEAD -- service/asset_ops.go service/asset_library.go service/asset_storage.go service/projects.go renderer/stuarty-renderer-gpu/src/gpu.rs renderer/stuarty-renderer-gpu/src/proto.rs capture/src/audio.rs capture/src/events.rs`
> If any in-scope file changed since this plan was written, compare the
> "Current state" excerpts against the live code before proceeding; on a
> mismatch, treat it as a STOP condition.

## Status

- **Priority**: P2
- **Effort**: M
- **Risk**: MED
- **Depends on**: plans/001-repair-verification-gates-and-desktop-notices.md
- **Category**: perf
- **Planned at**: commit `beed4a7fd`, 2026-12-25

## Why this matters

Three high-frequency hotspots degrade responsiveness and throughput as workspaces grow:

1. In Go (`service/asset_ops.go`, `service/asset_library.go`, `service/projects.go`), every single-asset call (`AssetGet`, `AssetUses`, `AssetSetInfo`, `AssetTag`, `AssetRename`, `AssetReveal`) scans every timeline and production across the entire workspace via `libraryHeld`, `AssetList` stats every asset on disk before filtering/paginating, and `ProjectList` issues `1 + 2N` SQLite queries per page (up to 201+ queries for 100 projects).
2. In `renderer/stuarty-renderer-gpu/src/gpu.rs` and `proto.rs`, every rendered frame allocates fresh RGBA8 `target`, unconditional `backdrop`, and `readback` staging buffers (~100 MB+ at 4K), executes one render pass per layer instead of batching consecutive `BlendMode::Normal` layers, omits output `width`/`height` limit validation before `create_texture`, and decodes the JSON render plan twice per frame.
3. In `capture/src/audio.rs` and `capture/src/events.rs`, real-time audio capture allocates and drops a 19,200-byte zeroed `Vec<u8>` on every 10 ms packet (~3.8 MB/s with mic + system audio) even when `frames == 0`, while pointer recording flushes its `BufWriter` on every cursor move (~60 syscalls/s).

## Current state

- `service/asset_ops.go:88-107` — `heldFile` calls `s.libraryHeld(ctx, c, true)` (scanning up to 2,000 projects/timelines) to find one asset by hash; `AssetRename` (`:459-490`) performs a second full scan via `renameTargets`.
- `service/projects.go:304-325` — `ProjectList` calls `s.store.Productions().Items(ctx, heads[i].ID)` and `s.publicationsOf(ctx, heads[i].ID)` inside the per-project loop.
- `renderer/stuarty-renderer-gpu/src/gpu.rs:249-360` — validates layer sizes against `max_texture_dimension_2d` but not output `width`/`height`; allocates `frame`, `target`, `backdrop`, and `readback` every frame; opens one render pass per layer.
- `renderer/stuarty-renderer-gpu/src/proto.rs:231-235` + `gpu.rs:187-188` — decodes the JSON `input` twice per `proto::render` call.
- `capture/src/audio.rs:140-156` — `Writer::silence` allocates `vec![0u8; SILENCE_CHUNK_FRAMES as usize * self.frame_bytes()]` before checking `while frames > 0`.
- `capture/src/events.rs:120-122,186` — calls `self.out.flush()?` inside `step()` on every written pointer move.

Verified excerpt from `capture/src/audio.rs:140-149`:

```rust
	fn silence(&mut self, mut frames: u64) -> std::io::Result<()> {
		let zeros = vec![0u8; SILENCE_CHUNK_FRAMES as usize * self.frame_bytes()];
		while frames > 0 {
			let n = frames.min(SILENCE_CHUNK_FRAMES);
			self.wav.write(&zeros[..n as usize * self.frame_bytes()])?;
			frames -= n;
		}
		Ok(())
	}
```

Verified excerpt from `service/projects.go:297-315`:

```go
	for i := range heads {
		sum := productionSummary(&heads[i])

		// The kind and the summary of the text come from the items, so each project of the page is read once.
		rows, ierr := s.store.Productions().Items(ctx, heads[i].ID)
		if ierr != nil {
			return nil, asError(ierr)
		}

		sum.TextSummary = textSummaryOf(rows)

		// The publications give the next post and, with the items, the step the project stands at.
		pubs, known := s.publicationsOf(ctx, heads[i].ID)
```

Documented constraints to honor:

- `SDD-007 T-20`: a hash nobody holds and a hash held only by another user's project must return the identical `not_found` error so the library cannot be probed.
- `renderer-parity` skill: GPU renderer optimizations must keep exact parity with CPU compositor (`cargo test --manifest-path renderer/Cargo.toml`).

## Commands you will need

| Purpose | Command | Expected on success |
| --- | --- | --- |
| Go library & project tests | `go test -race -count=1 ./service/... ./web/app/servicetest/... ./web/app/store/...` | exit 0 |
| Go security probe tests | `go test -run TestSecurity_ -count=1 ./...` | exit 0 |
| Rust renderer tests | `cargo fmt --manifest-path renderer/Cargo.toml --check && cargo clippy --manifest-path renderer/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path renderer/Cargo.toml --locked` | exit 0 |
| Rust capture tests (Windows) | `cargo fmt --manifest-path capture/Cargo.toml --check && cargo clippy --manifest-path capture/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path capture/Cargo.toml --locked` | exit 0 |

## Suggested executor toolkit

- Invoke `renderer-parity`, `rust-best-practices`, and `rust-review` before editing `renderer/` and `capture/`.

## Scope

**In scope**:

- `service/asset_ops.go`, `service/asset_library.go`, `service/asset_storage.go`
- `service/projects.go`, `service/store.go` (optional batch read methods), `web/app/store/` (SQLite batch implementations)
- `renderer/stuarty-renderer-gpu/src/gpu.rs`, `renderer/stuarty-renderer-gpu/src/proto.rs`
- `capture/src/audio.rs`, `capture/src/events.rs`

**Out of scope**:

- Changing the JSON wire protocol of `stuarty-renderer-gpu` or `stuarty-capture`.
- Changing SQLite schema migrations.

## Git workflow

- Branch: `advisor/008-eliminate-n1-and-renderer-allocs` from the active release branch.
- Commit style: Conventional Commits (`perf(service): ...`, `perf(renderer): ...`, `perf(desktop): ...`), header at most 100 chars, lowercase, no trailing period.
- Do NOT push or open a PR.

## Steps

### Step 1: Fix `capture/src/audio.rs` and `capture/src/events.rs` hot-path allocations and flushes

1. In `capture/src/audio.rs`, early-return `if frames == 0 { return Ok(()); }` in `Writer::silence` and store a lazily allocated reusable `zeros: Vec<u8>` buffer on `Writer` so silence insertion allocates at most once per recording.
2. In `capture/src/events.rs`, throttle `BufWriter::flush()` to once every `1s` (matching `WavWriter::SYNC_EVERY`) plus immediate flush on button-up events and `finish()`.

**Verify**: `cargo fmt --manifest-path capture/Cargo.toml --check && cargo clippy --manifest-path capture/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path capture/Cargo.toml --locked` → exit 0.

### Step 2: Cache frame targets, batch `BlendMode::Normal` passes, and decode JSON once in `stuarty-renderer-gpu`

1. In `renderer/stuarty-renderer-gpu/src/gpu.rs`:
   - Validate `width` and `height` against `1..=limit` (`max_texture_dimension_2d`) before creating textures, returning `Reason::LimitExceeded` / `Reason::Invalid` cleanly instead of panicking in `wgpu`.
   - Store reusable `(width, height)`-keyed `target`, lazy `backdrop` (allocated only when at least one layer has `blend != BlendMode::Normal`), `readback` buffer, and `frame` uniform buffer inside `GpuRenderer` (or a `RefCell`/`Mutex` scratch holder if `compose` takes `&self`).
   - Batch consecutive `BlendMode::Normal` layers into a single `begin_render_pass`, splitting passes only when a non-Normal blend layer requires copying `target` to `backdrop`.
2. In `renderer/stuarty-renderer-gpu/src/proto.rs` and `gpu.rs`: expose `GpuRenderer::render_input(&self, input: &RenderInput, dst: &mut [u8])` so `proto::render` decodes JSON once instead of twice.

**Verify**: `cargo fmt --manifest-path renderer/Cargo.toml --check && cargo clippy --manifest-path renderer/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path renderer/Cargo.toml --locked` → exit 0, all CPU/GPU parity tests pass.

### Step 3: Replace single-asset full scans and batch `ProjectList` queries in `service/`

1. In `service/asset_ops.go` (`heldFile` and `renameTargets`), look up the target asset directly by `hash` via `s.store.Assets().Get(ctx, hash)` + `ProjectsReferencing(ctx, hash)` (plus loose library check) and filter visibility against `c` while preserving the exact `SDD-007 T-20` non-disclosure error response.
2. In `service/asset_library.go`, apply non-filesystem metadata filters (`Kind`, `Project`, `Tag`, `Text`) before invoking `os.Stat` (`checkStored`) on the paginated result slice.
3. In `service/projects.go` (`ProjectList`) and `web/app/store/`, add batch queries `ItemsForProjects(ctx, ids []string)` and `PublicationsForProjects(ctx, ids []string)` (using `IN (?, ?, ...)`), reducing `1 + 2N` queries per page to 3 constant queries.

**Verify**: `go test -race -short -count=1 ./service/... ./web/app/store/... ./web/app/servicetest/... && go test -run TestSecurity_ -count=1 ./... && task lint:go` → exit 0.

## Test plan

- `capture/src/audio.rs`: unit test verifying `Writer::feed` with zero silence produces identical WAV bytes without allocating silence chunks.
- `renderer/stuarty-renderer-gpu/`: add tests verifying (a) out-of-bounds/zero output dimensions return a structured `Error` instead of panicking, (b) consecutive Normal-blend layers match CPU compositor pixels, and (c) multi-frame reuse across size changes matches single-frame output.
- `web/app/store/` & `web/app/servicetest/`: test `ItemsForProjects` / `PublicationsForProjects` batching parity and `TestSecurity_` T-20 non-disclosure on `heldFile`.

## Done criteria

- [ ] `cargo test --manifest-path capture/Cargo.toml --locked` exits 0 (Windows)
- [ ] `cargo test --manifest-path renderer/Cargo.toml --locked` exits 0 with all GPU parity tests green
- [ ] `go test -race -short -count=1 ./service/... ./web/app/store/... ./web/app/servicetest/...` exits 0
- [ ] `go test -run TestSecurity_ -count=1 ./... && task lint:go` exits 0
- [ ] No files outside the in-scope list are modified (`git status`)
- [ ] `plans/README.md` status row updated

## STOP conditions

Stop and report back (do not improvise) if:

- Any GPU vs CPU compositor parity test fails after batching Normal-blend passes (revert pass batching to inspect blend state / pipeline attachment state).
- Adding batch methods to `service.Store` requires touching more than 2 test fake implementations (consider an optional interface type-assertion `batchStore` fallback so minimal test mocks stay untouched).

## Maintenance notes

- Always measure throughput gains only when the machine is idle and no background agents are running (`AGENTS.md` section 9).
- Do not change the `stuarty-renderer` WASM target in this plan; keep WASM reproducible per `scripts/build-renderer.sh check`.
