# Plan 022: Fix `TestSecurity_T10_EgressScanner` Windows bash resolution and exit-127 false positives

> **FEITO (DONE).** Fixed in `release/v0.68.0` alongside Plans 004–021.

## Status

- **Priority**: P2
- **Effort**: S
- **Risk**: LOW
- **Depends on**: none
- **Category**: tests
- **Found while executing**: Plan 010 verification on Windows, 2026-12-26

## Why this matters

`TestSecurity_T10_EgressScanner` (`web/contract/egress_test.go`) ran `exec.LookPath("bash")`, which on Windows resolves `C:\Windows\System32\bash.exe` (WSL) before Git Bash and passed backslash paths (`C:\dev\stuarty\scripts\no-egress-scan.sh`). WSL stripped the backslashes and exited `127` (`No such file or directory`), failing both clean cases and silently false-passing all five negative cases (`!tc.clean`) because any non-zero exit was treated as a scanner rejection.

## Steps

1. Add `findPosixBash()` in `web/contract/egress_test.go` preferring Git Bash over `System32\bash.exe` on Windows, and pass forward-slash paths (`filepath.ToSlash`) for the script and trace log files.
2. Fail negative cases when exit status is `127` so a missing shell/script can never masquerade as a scanner rejection.

**Verify**: `go test -v -count=1 ./web/contract -run TestSecurity_T10_EgressScanner && golangci-lint run ./web/contract/...` → exit 0, all 7 subtests pass.

## Done criteria

- [x] `go test -v -count=1 ./web/contract -run TestSecurity_T10_EgressScanner` exits 0 on Windows
- [x] `golangci-lint run ./web/contract/...` exits 0
- [x] `plans/README.md` status row updated
