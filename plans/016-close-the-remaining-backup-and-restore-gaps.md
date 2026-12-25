# Plan 016: Close the remaining backup and restore gaps

> **FEITO (DONE).** Steps 1, 2, 3, and 5 are implemented with regression tests; Step 4 (`removeClearBackups` / `warnClearRestoreCopies`) preserves `replaced-<time>/` and `.pending-restore-failed-<time>/` without silent deletion and logs a clear warning naming them (author decision on any interactive prompt/cleanup policy remains open). (`plans/README.md` left to the coordinator.)
>
> **Executor instructions**: Follow this plan step by step, run every verification command, and update the status row of this plan in `plans/README.md` when done.

## Status

- **Priority**: P1
- **Effort**: M
- **Risk**: MED
- **Depends on**: plans/005-harden-workspace-backup-restore-and-acls.md
- **Category**: bug
- **Found while executing**: plan 005, 2026-12-25

## Why this matters

Plan 005 made a restore safe to fail. These five cases are left; the first and the third can still lock a person out of their data at the moment they need the backup.

## Steps

### Step 1: Never export an archive that the restore refuses

`BackupZip` (`service/workspace/backup_zip.go`) writes archives over 32 GiB or 50,000 files, and `StageRestoreZip` refuses them, so a person can hold a "verified" backup that cannot be restored. Refuse at the export with a message that points to `workspace:backup`, or lift the ceilings.

### Step 2: Check the staged database before the swap

`applyPendingRestore` (`web/app/owner/owner.go`) applies a backup of a newer version, or one with a corrupt database, and then the store refuses to open at every start. The old data is safe in `replaced-<time>/`, but the application does not start. Open the staged database read-only, check its integrity and its migration version, and refuse the restore before anything moves.

### Step 3: Verify the backup before opening its database

`runRestore` (`web/cmd/app/workspace_cmd.go`) opens the `db.sqlite` of the backup before `VerifyBackup`, so a link is followed and a pipe can block. Verify first.

### Step 4: Remove the clear-text copies when an account is created

`removeClearBackups` (`web/app/owner/accountcreate.go`) cleans `backups/` only. Folders `replaced-<time>/` and `.pending-restore-failed-<time>/` from before the account keep their clear-text data. They may hold the only copy of what a person had: tell the person and ask, do not delete them silently.

### Step 5: Use the real limit of deflate in the project bundles

`service/bundle_import.go:40` refuses a compression ratio over 1000. Deflate reaches 1032:1, and zeros were measured at 1012, so a legitimate entry can be refused. Use the constant of `service/workspace`.

**Verify** (each step has a test that fails without it): `go test -race -count=1 ./service/workspace/... ./web/app/owner/... ./web/cmd/app/... && go test -race -short -count=1 ./service/ && task lint:go` → exit 0.

## Done criteria

- [ ] Every archive that `BackupZip` reports as verified can be restored
- [ ] A staged backup that the store cannot open leaves the workspace untouched
- [ ] `plans/README.md` status row updated

## STOP conditions

- Step 4 needs a choice of the author about what happens to the old copies.
