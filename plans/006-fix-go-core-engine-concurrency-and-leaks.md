# Plan 006: Fix Go core/engine job retries, compositor memory leak, ACP late replies, Whisper race and Windows capture settle

> **FEITO (DONE), 2026-12-25.** Do not execute this plan again. Commits on `release/v0.67.0`: `46ba544f4`, `156e60ee1`, `ff239d34c`, `38e783078`, `9daddf265`, `285d0d1dd`, `7a99838ab`, `4e1aba406`. `go test -race -short ./service/...` did not exit 0 in one single run, because of the intermittent Windows cleanup failures of plan 014; the leftover folders are plan 015.
>
> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving to the
> next step. If anything in the "STOP conditions" section occurs, stop and
> report — do not improvise. When done, update the status row for this plan
> in `plans/README.md` — unless a reviewer dispatched you and told you they
> maintain the index.
>
> **Drift check (run first)**: `git diff --stat beed4a7fd..HEAD -- service/transcribe.go service/facetrack.go service/videoanalysis.go engine/compositor/compositor.go service/agenthost/acp.go engine/transcribe/whisper.go service/export_batch.go service/audio_preview.go service/recording_ops.go`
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

Seven concrete, high-confidence Go backend bugs cause permanent retry failures after crashes, unbounded export memory growth, dropped live agent sessions, data races under concurrent transcription, orphaned batch export children, leaked FFmpeg preview processes on shutdown, and Windows file-lock errors during recording discard/recovery. Every fix is small, isolated, and cleanly testable with `go test -race`.

## Current state

- `service/transcribe.go:391`, `service/facetrack.go:340`, `service/videoanalysis.go:386` — call `s.media.Runner.NewRunDir(...)` (fails on `EEXIST` when a crashed job is requeued under the same `job.ID`) instead of `NewJobRunDir(...)` (`engine/ffmpeg/run.go:98-117`, already used by `engine/ingest/run.go:333` and `engine/export/job.go:289`).
- `engine/compositor/compositor.go:268-281` — `Compositor.shrunk` inserts every resized bitmap under `key + "@WxH"` into `c.premul` and increments `c.premulN` without ever checking `premulBudget` (48 MiB) or guarding a nil map; animated scale/zoom grows memory unboundedly across export frames.
- `service/agenthost/acp.go:295-335` — `Conn.Call` registers `c.pending[id]` before `json.Marshal(params)` (leaking the entry on marshal error) and deletes `id` via `c.forget(id)` on `<-ctx.Done()`, so a normal delayed reply from the agent hits `errUnknownReply` (`acp.go:215-226`) and kills the entire agent session.
- `engine/transcribe/whisper.go:147-165` — `Whisper.helper` reads/writes `w.tool` without a mutex even though `s.sems[JobTranscribe]` allows `STUARTY_MAX_TRANSCRIBES > 1` concurrent workers sharing `s.transcriber`.
- `service/export_batch.go:390-416` — `runBatchChild` returns directly when `s.RunJob(ctx, id)` returns `ctx.Err()` without calling `s.parentStopped(ctx, parent.ID, id)`, potentially leaving newly inserted children orphaned in `queued` state.
- `service/audio_preview.go:356-431` — `renderPreviewFile` uses `context.WithTimeout(context.Background(), previewRenderTimeout)` (detached from service shutdown) and `renderPreview` releases `lane`, `p.queued`, and `p.inflight` inline without `defer`.
- `service/recording_ops.go:678-745` — `superviseRecording` calls `s.settleRecording(...)` (which runs `os.RemoveAll` on discard or `s.capture.Inspect` on failure) before `defer _ = sess.cs.Close()` closes the capture helper process, causing Windows sharing violations.

Verified excerpt from `engine/compositor/compositor.go:268-282`:

```go
func (c *Compositor) shrunk(key string, src Image, w, h int) Image {
	if w < 1 || h < 1 || src.W < 2*w || src.H < 2*h {
		return src
	}
	key += "@" + strconv.Itoa(w) + "x" + strconv.Itoa(h)
	if img, ok := c.premul[key]; ok {
		return img
	}
	img := Resize(src, w, h)
	c.premul[key] = img
	c.premulN += len(img.Pix)
	return img
}
```

Verified excerpt from `engine/transcribe/whisper.go:147-165`:

```go
func (w *Whisper) helper(ctx context.Context) (*engine.Tool, error) {
	if w.tool != nil {
		return w.tool, nil
	}
	t, err := engine.Find(ctx, engine.Config{
		Name:        "whisper-cli",
		Path:        w.Helper,
		VersionArgs: []string{},
		Env:         w.Env,
		Limits:      w.Limits,
		CPUCount:    w.CPUCount,
		Prepare:     ffmpeg.HideWindow,
	})
	if err != nil {
		return nil, &MissingError{Items: []Item{w.HelperItem}, DownloadBytes: w.HelperItem.Bytes}
	}
	w.tool = t
	return t, nil
}
```

Conventions to follow:

- Preserve deterministic rendering (`renderer-parity` and `deterministic-media` skills): `Compositor.shrunk` eviction must never change output pixels.
- Follow `cross-platform-go` rules for process closing before `os.RemoveAll` on Windows.

## Commands you will need

| Purpose | Command | Expected on success |
| --- | --- | --- |
| Race tests (engine & service) | `go test -race -short -count=1 ./engine/compositor/... ./engine/transcribe/... ./service/...` | exit 0, all pass |
| Go lint | `task lint:go` | exit 0 |
| Renderer parity check | `go test -count=1 ./engine/compositor/... ./engine/export/...` | exit 0 |

## Suggested executor toolkit

- Invoke `cross-platform-go` and `deterministic-media` before editing `service/recording_ops.go` and `engine/compositor/compositor.go`.

## Scope

**In scope**:

- `service/transcribe.go`, `service/facetrack.go`, `service/videoanalysis.go` (and their tests)
- `engine/compositor/compositor.go` (and `engine/compositor/compositor_test.go`)
- `service/agenthost/acp.go` (and `service/agenthost/acp_test.go`)
- `engine/transcribe/whisper.go` (and `engine/transcribe/whisper_test.go`)
- `service/export_batch.go` (and `service/export_batch_test.go` or `web/app/servicetest/jobs_test.go`)
- `service/audio_preview.go` (and `service/audio_preview_test.go`)
- `service/recording_ops.go` (and recording tests)

**Out of scope**:

- `renderer/` Rust crates — compositor cache fix is Go-only and pixel-identical.
- Refactoring `service/recording_ops.go` file size — keep edits strictly surgical to the `sess.cs.Close()` ordering.

## Git workflow

- Branch: `advisor/006-fix-go-core-engine-bugs` from the active release branch.
- Commit style: Conventional Commits (`fix(service): ...`, `fix(engine): ...`, `fix(transcribe): ...`), one logical commit per bug cluster.
- Do NOT push or open a PR.

## Steps

### Step 1: Switch retriable media jobs from `NewRunDir` to `NewJobRunDir`

Replace `s.media.Runner.NewRunDir(...)` with `s.media.Runner.NewJobRunDir(...)` in `service/transcribe.go:391`, `service/facetrack.go:340`, and `service/videoanalysis.go:386`. Add regression tests pre-creating the leftover run directory for each job ID.

**Verify**: `go test -race -count=1 ./service/... -run "Test.*(Transcribe|FaceTrack|VideoAnalysis)"` → exit 0.

### Step 2: Enforce `premulBudget` in `Compositor.shrunk`

In `engine/compositor/compositor.go:268-282`, initialize `c.premul` if nil, and before inserting `c.premul[key] = img`, if `c.premulN+len(img.Pix) > premulBudget` reset/evict `c.premul` (resetting `c.premulN = 0`, matching `premultiplied`), and if a single image exceeds `premulBudget` return it without caching. Add a unit test scaling a bitmap across 100 distinct dimensions asserting `c.premulN <= premulBudget`.

**Verify**: `go test -race -count=1 ./engine/compositor/...` → exit 0.

### Step 3: Fix ACP cancelled-call late replies and marshal-error pending leak

In `service/agenthost/acp.go`:

1. Marshal `params` *before* registering `c.pending[id]` in `Call`.
2. Add a bounded set/ring (e.g. `cancelled map[int64]struct{}` capped at 256 entries) on `Conn` populated when `<-ctx.Done()` forgets an already-sent `id`; in `dispatch`, if `id` is in `c.cancelled`, delete it and return `nil` instead of `errUnknownReply`.

**Verify**: `go test -race -count=1 ./service/agenthost/...` → exit 0, including a test sending a delayed reply to a cancelled `Call` and confirming a subsequent `Call` still succeeds.

### Step 4: Synchronize `Whisper.tool` in `engine/transcribe/whisper.go`

Add `toolMu sync.Mutex` to `Whisper` and guard `w.tool` reads/writes inside `Whisper.helper` (avoid holding the mutex across slow `engine.Find` or use double-checked locking / `sync.Once` when `err == nil`). Add a `-race` test invoking `helper`/`Transcribe` concurrently from 4 goroutines.

**Verify**: `go test -race -count=1 ./engine/transcribe/...` → exit 0, 0 data races.

### Step 5: Fix `runBatchChild` cancellation, `audio_preview.go` shutdown/defer, and `superviseRecording` close ordering

1. In `service/export_batch.go:399-401`, when `rerr != nil && ctx.Err() != nil`, return `s.parentStopped(ctx, parent.ID, id)`.
2. In `service/audio_preview.go`: attach a service-scoped context (cancelled on `Close()`) to `renderPreviewFile`, track active renders in a `WaitGroup`, and move `<-lane`, `p.queued--`, and `delete(p.inflight, t.key)` into `defer` blocks inside `renderPreview`.
3. In `service/recording_ops.go:678-725`: close `sess.cs.Close()` once (using `sync.Once`) right before calling `s.settleRecording(...)` on `Finished`, `Failed`, and `Lost`, keeping `defer closeOnce()` for early exits.

**Verify**: `go test -race -short -count=1 ./service/... && task lint:go` → exit 0.

## Test plan

- Regression tests added for all 7 fixes:
  - leftover temp dir retry (`transcribe`/`facetrack`/`videoanalysis`),
  - `Compositor.shrunk` bounded memory under animated scale,
  - ACP late reply after `ctx` cancel + marshal error pending cleanup,
  - concurrent `Whisper.helper` under `-race`,
  - cancelled batch child while export semaphore is saturated,
  - `audio_preview` shutdown cancels in-flight render and recovers lane on panic,
  - `superviseRecording` closes capture helper prior to `settleRecording` file removal/inspection.

## Done criteria

- [ ] `go test -race -short -count=1 ./engine/compositor/... ./engine/transcribe/... ./service/...` exits 0 (every package passed, never all in one run: plan 014)
- [x] `task lint:go` exits 0
- [x] `git grep -n "NewRunDir(" service/transcribe.go service/facetrack.go service/videoanalysis.go` returns no matches
- [ ] No files outside the in-scope list are modified (`git status`) (not met on purpose: specifications, tests and callers that the change needed were edited too)
- [x] `plans/README.md` status row updated

## STOP conditions

Stop and report back (do not improvise) if:

- Any golden test in `engine/export/` changes a single byte after modifying `Compositor.shrunk`.
- Closing `sess.cs.Close()` before `settleRecording` deadlocks because `sess.cs.Close()` waits for the `Events()` channel reader goroutine (check `engine/capturehost/host.go` `Close()` implementation first; if it waits on channel drain, break out of the `for ev := range` loop and run `settleRecording` after draining/closing).

## Maintenance notes

- New retriable media jobs in `service/` must always use `NewJobRunDir` (never `NewRunDir`).
- Any background goroutine launched by `svc` must derive from the service shutdown context and join a `WaitGroup` waited in `Close()`.
