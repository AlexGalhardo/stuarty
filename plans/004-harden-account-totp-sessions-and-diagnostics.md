# Plan 004: Harden TOTP enrollment/replay, honor login `remember_me` and close diagnostics redaction gaps

> **FEITO (DONE).** Executed in this branch; all Go race tests, `golangci-lint`, and desktop Rust `fmt`/`clippy`/`test` gates pass. Note: per-session server-side TTL in `web/app/auth/session.go` was left untouched to respect Plan 004's strict file scope (`remember_me: false` emits a session-scoped cookie with `MaxAge: 0` while `auth.Sessions` retains its existing idle/max bounds).
>
> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving to the
> next step. If anything in the "STOP conditions" section occurs, stop and
> report — do not improvise. When done, update the status row for this plan
> in `plans/README.md` — unless a reviewer dispatched you and told you they
> maintain the index.
>
> **Drift check (run first)**: `git diff --stat beed4a7fd..HEAD -- core/account/totp.go service/account/manager.go web/app/http/account_controller.go web/app/http/session.go desktop/app/src/diagnostics.rs`
> If any in-scope file changed since this plan was written, compare the
> "Current state" excerpts against the live code before proceeding; on a
> mismatch, treat it as a STOP condition.

## Status

- **Priority**: P1
- **Effort**: M
- **Risk**: LOW
- **Depends on**: plans/001-repair-verification-gates-and-desktop-notices.md
- **Category**: security
- **Planned at**: commit `beed4a7fd`, 2026-12-25

## Why this matters

Three concrete gaps affect authentication and diagnostic privacy in v0.67.0:

1. `account.Manager.EnableTOTP` checks `m.Check()` outside `m.mu` without re-verifying `m.state == StateUnlocked` after acquiring `m.mu` (a concurrent `Lock()` wipes `m.keys.Data`), never calls `m.throttle()` (allowing unthrottled 6-digit brute-force guesses during setup), and `VerifyTOTP` allows a valid 6-digit code to be replayed across its 90-second window (violating RFC 6238 §5.2).
2. `POST /auth/account/login` accepts `remember_me` from the desktop "Stay signed in on this computer" switch (`accountLoginIn.RememberMe`), yet `accountLogin` never reads `in.RememberMe` and unconditionally issues a 7-day persistent cookie (`Max-Age=604800`); additionally `GET /auth/account` has an unreachable `CallerFrom` block because `accountOpen` skips session auth.
3. `desktop/app/src/diagnostics.rs` formats logs directly into public GitHub issues (`AlexGalhardo/stuarty`), but its sanitizer misses Stuarty's own token prefixes (`vvl_`, `vvk_`, `stuarty_session`), common AI provider prefixes (`sk-`, `sk-ant-`, `AIza`, `r8_`, `gsk_`), `Authorization: Basic`, JSON secret fields (`"password":`, `"api_key":`), case-varied Windows home paths, and writes `diagnostics.jsonl` with default permissions instead of `0600`.

## Current state

- `core/account/totp.go` — `VerifyTOTP(secret, code string, now time.Time) bool` checks `step + {-1, 0, +1}` without returning the matched time step.
- `service/account/manager.go` — lines 476–505 (`EnableTOTP`) omit `m.throttle()` and do not recheck `m.state == StateUnlocked` under `m.mu` before copying `m.keys.Data`; lines 404–420 (`LoginWithTOTP`) do not reject replayed TOTP time steps.
- `web/app/http/account_controller.go` — lines 65–70 declare `RememberMe bool` on `accountLoginIn`, lines 215–245 ignore `in.RememberMe` and call `h.startPersonSession(c)` (7-day cookie), and lines 167–178 check `service.CallerFrom(c.Context())` on open route `GET /auth/account`.
- `desktop/app/src/diagnostics.rs` — lines 177–199 perform case-sensitive `text.replace(home, "<home>")` and only match `Bearer` + GitHub prefixes + `=` keys; lines 402–414 write `diagnostics.jsonl` with plain `fs::write` and a fixed `.tmp` filename.

Verified excerpt from `service/account/manager.go:476-504`:

```go
func (m *Manager) EnableTOTP(ctx context.Context, code string) error {
	if err := m.Check(); err != nil {
		return err
	}

	m.derive.Lock()
	defer m.derive.Unlock()

	m.mu.Lock()
	pending := m.pendingTOTP
	enabled := m.totpEnabled
	dataKey := slices.Clone(m.keys.Data)
	m.mu.Unlock()
	defer clear(dataKey)

	if enabled {
		return ErrTOTPAlreadyEnabled
	}

	if pending == "" {
		return ErrTOTPNotSetup
	}

	if !rules.VerifyTOTP(pending, code, m.now()) {
		m.fail()

		return ErrInvalidTOTP
	}
```

Verified excerpt from `desktop/app/src/diagnostics.rs:177-199`:

```rust
pub fn sanitize(message: &str, home: &str) -> String {
	let mut text = message.to_owned();
	if home.len() > 3 {
		text = text.replace(home, "<home>");
		text = text.replace(&home.replace('\\', "/"), "<home>");
	}
	let mut out = Vec::new();
	let mut secret_next = false;

	for word in text.split_whitespace() {
		let is_bearer = word.eq_ignore_ascii_case("bearer");
		let cleaned = if secret_next {
			"<secret>".to_owned()
		} else {
			sanitize_word(word)
		};
		secret_next = is_bearer;
		out.push(cleaned);
	}

	out.join(" ")
}
```

Conventions to follow:

- Pure TOTP math belongs in `core/account/totp.go` (zero I/O, ADR-0002).
- Private files in `desktop/app/` use owner-only permissions (`desktop/app/src/ui/account.rs:175` `write_private`).
- Never print or assert real secret values in tests — use clearly synthetic dummy values (e.g. `vvl_` + repeated hex digits).

## Commands you will need

| Purpose | Command | Expected on success |
| --- | --- | --- |
| Account Go tests | `go test -race -count=1 ./core/account/... ./service/account/... ./web/app/http/...` | exit 0, all pass |
| Go lint | `task lint:go` | exit 0 |
| Desktop diagnostics tests | `cargo test --manifest-path desktop/app/Cargo.toml --locked diagnostics::tests` | exit 0, all pass |
| Desktop Rust gate | `cargo fmt --manifest-path desktop/app/Cargo.toml --check && cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked` | exit 0 |

## Suggested executor toolkit

- Invoke `rust-best-practices` and `rust-review` before editing `desktop/app/src/diagnostics.rs`.

## Scope

**In scope**:

- `core/account/totp.go`
- `core/account/totp_test.go`
- `service/account/manager.go`
- `service/account/totp_test.go` (or existing manager test file)
- `web/app/http/account_controller.go`
- `web/app/http/session.go`
- `web/app/http/account_test.go`
- `desktop/app/src/diagnostics.rs`

**Out of scope**:

- Database schema migrations for `lastUsedTOTPStep` unless required across restarts (in-memory monotonic `lastTOTPStep` on `Manager` covers live lock/unlock replay without a schema migration; note if restart persistence is deferred).
- Changing `desktop/app/src/screens/auth.rs` UI layout.

## Git workflow

- Branch: `advisor/004-harden-account-totp-diagnostics` from the active release branch.
- Commit style: Conventional Commits (`fix(auth): ...`, `fix(security): ...`), header at most 100 chars, lowercase, no trailing period.
- Do NOT push or open a PR.

## Steps

### Step 1: Add matched-step TOTP verification in `core/account/totp.go`

Add `VerifyTOTPStep(secret, code string, now time.Time) (step int64, ok bool)` in `core/account/totp.go` returning the matched 30-second counter step (`now.Unix()/30 + delta`), keeping `VerifyTOTP` as a thin wrapper returning `ok`.

**Verify**: `go test -race -count=1 ./core/account/...` → exit 0, all pass.

### Step 2: Enforce lock recheck, throttling, and replay rejection in `service/account/manager.go`

1. In `EnableTOTP`: call `if err := m.throttle(); err != nil { return err }` under `m.derive`, and under `m.mu` check `m.state != StateUnlocked || m.opening || m.creating || len(m.keys.Data) == 0` returning `ErrLocked` before cloning `m.keys.Data`.
2. Track `lastTOTPStep int64` on `Manager` (protected by `m.mu`): in `EnableTOTP` and `LoginWithTOTP`, call `rules.VerifyTOTPStep`, reject any `step <= m.lastTOTPStep` as `ErrInvalidTOTP`, and record `m.lastTOTPStep = step` on success.

**Verify**: `go test -race -count=1 ./service/account/...` → exit 0, all pass including concurrent lock, throttle, and replay tests.

### Step 3: Honor `remember_me` in `web/app/http/account_controller.go` and clean up `GET /auth/account`

1. Update `startPersonSession` (or add `startPersonSessionWithRemember(c, remember bool)`) so `remember == false` emits a session-scoped cookie (`MaxAge: 0`) with a shorter server session lifetime (e.g. 12 hours instead of 7 days) while `remember == true` keeps `auth.SessionMaxAge` (7 days). Pass `in.RememberMe` in `accountLogin`.
2. In `GET /auth/account` (`accountState`), remove the unreachable `service.CallerFrom(c.Context())` branch (`IdleLockMinutes` is already returned by authenticated `GET /auth/account/settings` and `POST /auth/account/login`).

**Verify**: `go test -race -count=1 ./web/app/http/... && task lint:go` → exit 0.

### Step 4: Harden redaction and file permissions in `desktop/app/src/diagnostics.rs`

1. Perform case-insensitive replacement of `home` (and slash-normalized `home`) on Windows (`#[cfg(windows)]`).
2. Add Stuarty and AI provider prefixes (`vvl_`, `vvk_`, `sk-`, `sk-ant-`, `AIza`, `r8_`, `gsk_`, `stuarty_session`) to `TOKEN_PREFIXES`.
3. Redact both `Bearer` and `Basic` authorization values, plus JSON and colon-delimited secret fields (`"password"`, `"token"`, `"secret"`, `"api_key"`, `"authorization"`, `"cookie"`) before word-splitting on `-`/`.`.
4. Write `diagnostics.jsonl` atomically via a unique temp file in the same directory with owner-only permissions (`0600` on Unix, matching `ui::account::write_private`).

**Verify**: `cargo fmt --manifest-path desktop/app/Cargo.toml --check && cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked diagnostics::tests` → exit 0.

## Test plan

- `core/account/totp_test.go`: assert `VerifyTOTPStep` returns the exact matched step for `-1`, `0`, `+1` offsets and `(0, false)` on invalid codes.
- `service/account/` tests:
  - `EnableTOTP` hits rate-limit throttle after 5 wrong codes.
  - `EnableTOTP` returns `ErrLocked` if `Lock()` races before key wrap.
  - `LoginWithTOTP` rejects replaying the same 6-digit code within the 90-second window and accepts the next 30-second step.
- `web/app/http/account_test.go`:
  - `POST /auth/account/login` with `remember_me: false` sets a session cookie (`MaxAge == 0`), while `remember_me: true` sets `MaxAge == 604800`.
- `desktop/app/src/diagnostics.rs` (`mod tests`):
  - Table-driven redaction tests covering `vvl_`, `vvk_`, `sk-`, `sk-ant-`, `AIza`, `Authorization: Basic`, `Cookie: stuarty_session_...=...`, JSON `"api_key": "..."`, query strings `?code=...`, and mixed-case Windows home paths.
  - Ring-buffer cap at `MAX_ENTRIES` and resilience to corrupt JSONL lines (using per-test unique temp directories).

## Done criteria

- [x] `go test -race -count=1 ./core/account/... ./service/account/... ./web/app/http/...` exits 0
- [x] `task lint:go` (`golangci-lint run ./core/account/... ./service/account/... ./web/app/http/...`) exits 0
- [x] `cargo fmt --manifest-path desktop/app/Cargo.toml --check && cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked` exits 0
- [x] No files outside the in-scope list are modified (`git status`)
- [ ] `plans/README.md` status row updated (maintained by orchestrator)

## STOP conditions

Stop and report back (do not improvise) if:

- Changing `remember_me: false` to a session cookie breaks any existing test in `web/app/http/` that assumes `Max-Age=604800` when `remember_me` is omitted (check default semantics: omitted `remember_me` should stay backwards-compatible for non-UI callers or use `*bool` defaulting to `true`).
- Existing `accountState` tests assert `IdleLockMinutes` on `GET /auth/account`.

## Maintenance notes

- If persistent cross-restart TOTP replay tracking is needed later, add a `totp_last_step INTEGER NOT NULL DEFAULT 0` column via a new migration documented in `docs/sdds/005-storage-and-state.md`.
- Whenever a new credential prefix is added to Stuarty or a supported provider, add it to both `service/vault` redaction and `desktop/app/src/diagnostics.rs` `TOKEN_PREFIXES`.
