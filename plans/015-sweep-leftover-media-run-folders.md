# Plan 015: Sweep the leftover run folders of media jobs that never run again

> **FEITO (DONE).** Implemented in `service/sweep_exports.go` with unit tests in `service/sweep_exports_test.go`. (`plans/README.md` left to the coordinator.)
>
> **Executor instructions**: Follow this plan step by step, run the verification command, and update the status row of this plan in `plans/README.md` when done.

## Status

- **Priority**: P2
- **Effort**: S
- **Risk**: LOW
- **Depends on**: plans/006-fix-go-core-engine-concurrency-and-leaks.md
- **Category**: bug
- **Found while executing**: plan 006, 2026-12-25

## Why this matters

`sweepRunDirs` in `service/sweep_exports.go` sweeps `tmp/job_*` only. The transcription, face tracking and video analysis jobs name their folders `transcribe-<job>`, `facetrack-<job>` and `videoanalysis-<job>`. After plan 006 a job that runs again reuses its folder, but the folder of a job that a crash cut short and that never runs again stays on the disk forever, with decoded audio or frames in it.

## Steps

1. Sweep those three prefixes too, by job id and under the rules that already protect the folder of a job that is queued or running.
2. Test: a leftover folder of a finished or unknown job goes away, the folder of a running job stays, and a folder with another name is never touched.

**Verify**: `go test -race -short -count=1 ./service/ ./web/app/servicetest/ -run Sweep && task lint:go` → exit 0.

## Done criteria

- [ ] The leftover folders of the three job kinds are swept, and no other folder is
- [ ] `plans/README.md` status row updated

## STOP conditions

- The sweep cannot tell a running job from a finished one by the folder name.
