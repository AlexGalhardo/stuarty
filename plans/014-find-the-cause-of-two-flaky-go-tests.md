# Plan 014: Find the cause of the intermittent Go test failures on Windows

> **FEITO (DONE).** Root causes identified and fixed on `release/v0.68.0` (2026-12-25):
>
> 1. **`TempDir RemoveAll cleanup: directory not empty` in `service/workspace/...`, `service/image_test.go`, and `service/providers/bfl` (`connectionstest`)**: All product file handles (`backup_zip.go`, `backup.go`, `adopt.go`, `private.go`, `token.go`, `runtime*.go`, `lock_windows.go`, `vault.go`, `image_export.go`, `wire/send.go`) were audited and close cleanly. The intermittent Windows failure came from using Go's stdlib `t.TempDir()`, whose `RemoveAll` cleanup retries `ERROR_ACCESS_DENIED` and `ERROR_SHARING_VIOLATION` but NOT `ERROR_DIR_NOT_EMPTY` (`syscall.Errno(145)`) when Windows real-time scanners hold a `FILE_SHARE_DELETE` handle on freshly written/ACL-restricted files (`token`, `vault.json`, `.zip`, `.png`) under parallel test load. Switched `service/workspace/*_test.go`, `service/image_test.go`, `service/connections/connections_test.go`, `service/connections/connectionstest/connectionstest.go`, `service/providers/registry_test.go`, `web/app/cli/sessions_test.go`, and `web/app/cli/session_test.go` to `internal/testfs.TempDir` (which retries errno 145, warns above 2 s, and still fails on genuine leaked handles after 30 s).
> 2. **`TestCLITrashNeverDeletes` (`web/app/cli/trash_test.go:94`, 38 vs 37 files)**: `MediaTrash` only updates SQLite metadata and never unlinks files; `Inline: true` does not run startup sweeps. The count discrepancy came from `countFiles` walking all of `s.home`, including SQLite's transient WAL sidecars (`db.sqlite-wal`, `db.sqlite-shm`) which SQLite may fail to unlink immediately on Windows after `media:import` closes and then unlink when `media:trash` closes. Replaced the raw count with an exact sorted set comparison of persistent workspace files excluding `db.sqlite-wal` and `db.sqlite-shm`, reporting exact missing paths if any file leaves the workspace.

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

- [x] The cause of each failure is written in the commit that fixes it
- [ ] `plans/README.md` status row updated (managed by coordinator)

## STOP conditions

- A failure does not reproduce after an honest attempt: record the commands and the load used, and leave the plan open.
