# Plan 014: Find the cause of the intermittent Go test failures on Windows

> **PENDENTE (TODO).** Not started; the next session can execute it.
>
> **Executor instructions**: A flaky test is a defect (`.agents/rules/ci.md` rule 4). Find the cause; never skip, retry or sleep. Update the status row of this plan in `plans/README.md` when done.

## Status

- **Priority**: P2
- **Effort**: S
- **Risk**: LOW
- **Depends on**: none
- **Category**: tests
- **Found while executing**: plans 003 and 006, 2026-12-25, with three test suites running at once on the machine

## Current state

- `go test -run TestSecurity_ ./service/workspace/...` fails now and then in `TempDir RemoveAll cleanup` ("directory not empty"), in a different test each time and never in an assertion: 1 of 8 runs before plan 003 and 4 of 6 after it, which adds parallel tests. Something still writes to, or holds a file of, the workspace when the test ends.
- The same cleanup failure happened once each in `TestImageExportHidesTheServerPathInNetworkMode` (`service/image_test.go:315`) and `TestErrorsNeverCarryTheKeyOrTheBody` (`service/providers/bfl`), so one `go test -race -short ./service/...` run rarely exits 0 on this machine. The first uses `t.TempDir()` for a workspace; `testfs.TempDir` of this repository was made for that case. Check that it waits for the cause and does not only hide a file the product still holds.
- `TestCLITrashNeverDeletes` (`web/app/cli/trash_test.go:94`) failed once (38 files before, 37 after) and then passed 3 of 3 with and without plan 003.

## Steps

1. Reproduce the first one with `-count=20` and list what is left in the folder and which goroutine or process owns it. Close it before the test returns, in the product when the product leaks it.
2. Reproduce the second one with the whole `web/app/cli` package under load and name the file that disappears.

**Verify**: `go test -race -short -count=1 ./service/...`, `go test -run TestSecurity_ -count=20 ./service/workspace/...` and `go test -count=5 ./web/app/cli/...` → exit 0.

## Done criteria

- [ ] The cause of each failure is written in the commit that fixes it
- [ ] `plans/README.md` status row updated

## STOP conditions

- A failure does not reproduce after an honest attempt: record the commands and the load used, and leave the plan open.
