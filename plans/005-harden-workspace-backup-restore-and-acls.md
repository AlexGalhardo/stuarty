# Plan 005: Harden workspace zip backup/restore atomicity, rollback, zip-bomb/UNC guards and file ACLs

> **FEITO (DONE), 2026-12-25.** Do not execute this plan again. Commits on `release/v0.67.0`: `e34fabbae`, `de42c37f3`, `56c281383`, `6f4f2efbe`, `0278b8371`, `c4bc70375`, `61952ecec`. The remaining backup gaps are plan 016.
>
> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving to the
> next step. If anything in the "STOP conditions" section occurs, stop and
> report — do not improvise. When done, update the status row for this plan
> in `plans/README.md` — unless a reviewer dispatched you and told you they
> maintain the index.
>
> **Drift check (run first)**: `git diff --stat beed4a7fd..HEAD -- service/workspace/backup.go service/workspace/backup_zip.go service/workspace/token.go service/workspace/token_windows.go web/app/http/account_controller.go web/cmd/app/open.go service/vault/vault.go web/app/store/open.go`
> If any in-scope file changed since this plan was written, compare the
> "Current state" excerpts against the live code before proceeding; on a
> mismatch, treat it as a STOP condition.

## Status

- **Priority**: P1
- **Effort**: M
- **Risk**: MED
- **Depends on**: plans/001-repair-verification-gates-and-desktop-notices.md
- **Category**: security
- **Planned at**: commit `beed4a7fd`, 2026-12-25

## Why this matters

Workspace backup and restore (`v0.67.0`) handle the user's entire SQLite database, encrypted vault, and media library. Five concrete safety gaps remain:

1. `accountBackupExport` and `accountBackupRestore` validate `in.Path` only with `filepath.IsAbs` and `.zip`, bypassing `service/pathguard.Clean` — on Windows, UNC paths (`\\host\share\x.zip`) pass `filepath.IsAbs` and trigger outbound SMB traffic (violating ADR-0032), and paths inside the workspace itself are not rejected.
2. `extractArchiveToStage` bounds total extracted size to 10 GiB with no compression-ratio guard (unlike `service/bundle_import.go:37` `bundleBombRatio = 1000`), and `StageRestoreZip` replaces `.pending-restore` without a mutex.
3. `Restore` moves live data into `replaced-<timestamp>/` (`o.clearWorkspace()`) with no rollback if a copy, context cancellation, or post-copy verification fails; on failure inside `ApplyPendingRestore`, `.pending-restore/` remains on disk and retries destructively on the next boot. Additionally, `VerifyBackup` opens and hashes manifest files before rejecting symlinks/FIFOs.
4. `ApplyPendingRestore` hardcodes `VerifyVault: func(string) error { return nil }` even for pre-account backups without an `accounts` row, and `LogBackupError` logs raw `err.Error()` (including absolute host paths) to `logs/backup-errors.log`.
5. `app.key`, `vault.json`, `db.sqlite`, pre-migration backups (`backups/db-*-before-*.sqlite`), and exported `.zip` backups do not uniformly enforce Windows protected DACLs or `0600` permissions (unlike `token` and `runtime.secret`).

## Current state

- `web/app/http/account_controller.go` — lines 425–431 and 472–478 validate backup export/restore paths only via `filepath.IsAbs` + `.zip` suffix.
- `service/workspace/backup_zip.go` — lines 31–58 (`LogBackupError`) write raw `err.Error()`; lines 290–410 (`extractArchiveToStage`, `StageRestoreZip`) lack ratio limit and mutex serialization; lines 412–435 (`ApplyPendingRestore`) hardcode no-op `VerifyVault` and leave `.pending-restore/` intact on failure.
- `service/workspace/backup.go` — lines 381–413 (`VerifyBackup`) call `verifyFiles` before rejecting non-regular files via `WalkDir`; lines 491–525 (`Restore`) move live data aside with no rollback on mid-copy failure.
- `web/cmd/app/open.go:383-398`, `service/vault/vault.go:508-531`, `web/app/store/open.go:93,188-203` — omit Windows protected DACL and/or `0600` on pre-migration backups and `app.key`.

Verified excerpt from `service/workspace/backup.go:499-525`:

```go
		if strings.HasPrefix(f.Path, "store/") && os.Link(src, dst) == nil {
			written = append(written, f)

			continue
		}

		if _, err := copyHashed(src, dst, f.Path); err != nil {
			return nil, fmt.Errorf("workspace: restore %s: %w", f.Path, err)
		}

		written = append(written, f)
	}

	if err := verifyFiles(string(o.Dir), &Manifest{Files: written}); err != nil {
		return nil, fmt.Errorf("workspace: the restored files do not match the manifest: %w", err)
	}

	return res, nil
```

Verified excerpt from `service/workspace/backup_zip.go:416-434`:

```go
	res, err := Restore(ctx, RestoreOptions{
		Dir:          dir,
		From:         pending,
		Replace:      true,
		WithoutVault: false,
		Now:          time.Now,
		// Local-account workspaces seal the vault key inside accounts.vault_key in db.sqlite,
		// so the vault is unlocked with the user's password right after the database is opened.
		VerifyVault: func(string) error { return nil },
	})
	if err != nil {
		return nil, err
	}

	_ = os.RemoveAll(pending)

	return res, nil
```

Conventions to follow:

- Use `service/pathguard.Clean` (`service/pathguard/pathguard.go`) for all user-supplied host filesystem paths.
- Match `service/bundle_import.go:37` (`bundleBombRatio = 1000`) for zip compression-ratio limits.
- Match `service/workspace/token.go:88` / `token_windows.go:42` (`setProtectedDACL`) for cross-platform owner-only file ACLs.

## Commands you will need

| Purpose | Command | Expected on success |
| --- | --- | --- |
| Workspace & vault tests | `go test -race -count=1 ./service/workspace/... ./service/vault/... ./web/app/store/... ./web/app/http/...` | exit 0, all pass |
| Cross-target lint | `GOOS=linux golangci-lint run ./service/workspace/... ./service/vault/... ./web/app/... && GOOS=windows golangci-lint run ./service/workspace/... ./service/vault/... ./web/app/...` | exit 0 |
| Full Go lint | `task lint:go` | exit 0 |

## Suggested executor toolkit

- Invoke `cross-platform-go` before editing file-permission, symlink, or rollback code.

## Scope

**In scope**:

- `service/workspace/backup.go`
- `service/workspace/backup_zip.go`
- `service/workspace/backup_test.go`
- `service/workspace/backup_zip_test.go`
- `service/workspace/token.go` / `service/workspace/token_windows.go` / `service/workspace/token_unix.go` (export shared `RestrictFile`)
- `web/app/http/account_controller.go`
- `web/app/http/account_test.go`
- `web/cmd/app/open.go`
- `service/vault/vault.go`
- `web/app/store/open.go`

**Out of scope**:

- Changing the `.zip` archive manifest schema (`manifest.json` / `SHA256SUMS`) — backups already exported by users must remain restorable.
- Changing GPUI backup UI copy in `desktop/app/src/screens/settings/system.rs`.

## Git workflow

- Branch: `advisor/005-harden-workspace-backup-restore` from the active release branch.
- Commit style: Conventional Commits (`fix(security): ...`, `fix(workspace): ...`), header at most 100 chars, lowercase, no trailing period.
- Do NOT push or open a PR.

## Steps

### Step 1: Reject UNC, symlink, and inside-workspace paths in `accountBackupExport` and `accountBackupRestore`

In `web/app/http/account_controller.go`, validate `in.Path` with `pathguard.Clean` (rejecting UNC `\\...`, Windows extended/device paths, symlinks, and any path located inside the workspace root directory) before passing to `BackupZip` or `StageRestoreZip`.

**Verify**: `go test -race -count=1 ./web/app/http/...` → exit 0.

### Step 2: Add rollback on `Restore` failure, pre-hash regular-file check in `VerifyBackup`, and zip-bomb / mutex guards in `backup_zip.go`

1. In `service/workspace/backup.go` `VerifyBackup`: run the `WalkDir` regular-file/no-symlink validation *before* calling `verifyFiles(from, m)` so symlinks and FIFOs are rejected before opening.
2. In `service/workspace/backup.go` `Restore`: if any step fails after `aside, err := o.clearWorkspace()`, roll back partially written workspace entries and move `aside` contents back into `o.Dir` before returning the error.
3. In `service/workspace/backup_zip.go`:
   - Enforce a compression-ratio ceiling (`maxRestoreBombRatio = 1000` for entries larger than 1 MiB uncompressed) inside `extractZipEntry`.
   - Serialize `StageRestoreZip` with a package-level or workspace mutex and swap `.pending-restore` safely via a temporary backup name so a failed rename does not destroy an existing staged restore.
   - In `ApplyPendingRestore`, on restore failure move `.pending-restore` to `.pending-restore-failed-<timestamp>` so the next boot does not repeatedly trigger destructive retries.
   - Sanitize messages in `LogBackupError` (strip user home/workspace prefixes and secret patterns before appending to `logs/backup-errors.log`).

**Verify**: `go test -race -count=1 ./service/workspace/...` → exit 0.

### Step 3: Export shared `workspace.RestrictFile` and apply across sensitive files

Export `RestrictFile(path string) error` in `service/workspace/` (calling `os.Chmod(path, 0o600)` on Unix and `setProtectedDACL(path)` on Windows). Apply it to:

- `web/cmd/app/open.go` (`ensureAppKey` — write via temp file + `RestrictFile` + atomic rename),
- `service/vault/vault.go` (`writeSynced`),
- `web/app/store/open.go` (`db.sqlite` and pre-migration `backups/db-*-before-*.sqlite`),
- `service/workspace/backup_zip.go` (exported `.zip` archive).

**Verify**: `go test -race -count=1 ./service/workspace/... ./service/vault/... ./web/app/store/... && task lint:go` → exit 0.

## Test plan

- Expand `service/workspace/backup_zip_test.go` with table-driven cases for:
  - symlink entries, disallowed paths, absolute paths, and high-ratio zip-bomb entries rejected cleanly with temp stage cleaned up,
  - failed `ApplyPendingRestore` rolling back original workspace data and disarming `.pending-restore` so a second startup does not retry destructively,
  - `LogBackupError` redacting host home/workspace paths.
- Expand `service/workspace/backup_test.go`:
  - `VerifyBackup` rejecting a symlinked file without following it,
  - `Restore` rolling back to `aside` when a copy or post-copy verification fails.
- Expand `web/app/http/account_test.go`:
  - rejecting UNC paths (`\\server\share\b.zip`) and inside-workspace paths on `/auth/account/backup/export` and `/restore`.

## Done criteria

- [x] `go test -race -count=1 ./service/workspace/... ./service/vault/... ./web/app/store/... ./web/app/http/...` exits 0
- [x] `task lint:go` exits 0
- [x] Cross-target lint (`GOOS=linux` and `GOOS=windows`) exits 0 on all modified packages
- [ ] No files outside the in-scope list are modified (`git status`) (not met on purpose: specifications, tests and callers that the change needed were edited too)
- [x] `plans/README.md` status row updated

## STOP conditions

Stop and report back (do not improvise) if:

- `ApplyPendingRestore` vault verification requires opening `db.sqlite` from `service/workspace` (which would create a Go import cycle `service/workspace` -> `web/app/store`). If so, inject an optional `VerifyVault` callback from `web/app/owner/owner.go` instead of importing `store` from `service/workspace`.
- Windows `os.Rename` rollback hits file-lock errors in tests (check handle closure order before retrying).

## Maintenance notes

- Any new persistent file storing keys, tokens, or user data under `STUARTY_HOME` should call `workspace.RestrictFile` immediately upon creation.
- Keep `maxRestoreBytes`, `maxRestoreFiles`, and `maxRestoreBombRatio` aligned with `service/bundle_import.go`.
