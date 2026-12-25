# Plan 003: Enforce ADR-0032 and SDD-007 T-35 on desktop auto-updater, discovery and loopback client

> **FEITO (DONE), 2026-12-25.** Do not execute this plan again. Commits on `release/v0.67.0`: `846dce1df`, `1b47cf741`, `fa8b4911b`, `7026d0a82`. The Ed25519 decision (STOP condition) is open: it is plan 013.
>
> **Executor instructions**: Follow this plan step by step. Run every
> verification command and confirm the expected result before moving to the
> next step. If anything in the "STOP conditions" section occurs, stop and
> report — do not improvise. When done, update the status row for this plan
> in `plans/README.md` — unless a reviewer dispatched you and told you they
> maintain the index.
>
> **Drift check (run first)**: `git diff --stat beed4a7fd..HEAD -- desktop/app/src/app.rs desktop/app/src/updater.rs desktop/app/src/api/discovery.rs service/workspace/open.go`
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

Four concrete security and privacy regressions exist in desktop startup, auto-update, and local server discovery:

1. `Studio::new` calls `check_updates` unconditionally on every launch, opening an outbound HTTPS request to `api.github.com` even when zero connections are configured — violating ADR-0026, ADR-0032, and SDD-007 T-35.
2. `desktop/app/src/updater.rs` parses `checksums.txt` using `?` inside `for line in text.lines()` (aborting on the first blank or `#` comment line), copies `release.html_url` without scheme/host validation before passing it to `cx.open_url`, shells out to `curl -fsSL` without `--noproxy` / redirect pinning, passes unquoted relaunch arguments into PowerShell `Start-Process`, and skips Ed25519 signature verification (diverging from `desktop/update/` and SDD-007 T-35).
3. `desktop/app/src/api/discovery.rs` resolves `runtime.addr` via `to_socket_addrs()` (which can invoke DNS), skips permission/symlink/format validation on `token`, and falls back to bare `stuarty.exe` (CWD lookup on Windows).
4. `service/workspace/open.go` permits cleartext `http://` discovery for non-loopback `ModeNetwork` addresses and defaults `o.Client` to `&http.Client{}` (honoring proxies and following redirects).

## Current state

- `desktop/app/src/app.rs` — lines 145–147 unconditionally invoke `studio.check_updates(window, cx)` unless `STUARTY_NO_UPDATE_CHECK` is set; lines 178–181 pass `plan.html_url` to `cx.open_url(&url)`.
- `desktop/app/src/updater.rs` — lines 194–205 (`parse_checksums_txt`) abort on blank/comment lines; lines 267–271 and 292–296 trust `release.html_url` verbatim; lines 507–600 invoke `curl -fsSL` / PowerShell without proxy suppression; lines 820–866 concatenate unquoted args into `STUARTY_UPDATE_APP_ARGS`.
- `desktop/app/src/api/discovery.rs` — lines 50–63 use `runtime.addr.to_socket_addrs()` and read `home.join("token")` without regular-file / permission / `vvl_` validation; lines 92–110 return `PathBuf::from("stuarty.exe")` on fallback.
- `service/workspace/open.go` — lines 105–109 default `o.Client` to `&http.Client{Timeout: ProbeTimeout}`; lines 212–245 skip `isLoopback(rt.Addr)` when `rt.Mode == ModeNetwork`.

Verified excerpt from `desktop/app/src/app.rs:143-149`:

```rust
		studio.connect(window, cx);
		studio.poll(window, cx);
		if std::env::var_os("STUARTY_NO_UPDATE_CHECK").is_none() {
			studio.check_updates(window, cx);
		}
		studio
```

Verified excerpt from `desktop/app/src/updater.rs:193-205`:

```rust
pub fn parse_checksums_txt(text: &str, asset_name: &str) -> Option<String> {
	for line in text.lines() {
		let mut parts = line.split_whitespace();
		let hash = parts.next()?;
		let name = parts.next()?;
		let clean_name = name.strip_prefix('*').unwrap_or(name);
		if clean_name == asset_name && hash.len() == 64 && hash.bytes().all(|b| b.is_ascii_hexdigit()) {
			return Some(hash.to_ascii_lowercase());
		}
	}
	None
}
```

Verified excerpt from `desktop/app/src/api/discovery.rs:50-63`:

```rust
fn running(home: &Path) -> Result<Server, ApiError> {
	let runtime: Runtime = serde_json::from_slice(&fs::read(home.join("runtime.json"))?)?;
	let addr = runtime
		.addr
		.to_socket_addrs()?
		.find(|addr| addr.ip().is_loopback())
		.ok_or_else(|| ApiError::Offline(format!("{} is not a loopback address", runtime.addr)))?;
	let token = fs::read_to_string(home.join("token"))?.trim().to_owned();

	verify(addr, &token)?;

	Ok(Server { addr, token })
}
```

Documented constraints to honor:

- `docs/adrs/0032-controlled-outbound-and-human-approval.md`: "With no connection configured, the product still opens no outbound connection."
- `docs/sdds/007-security-model.md` §3.2 & T-35: `token` must be regular and owner-only (`0600` / protected DACL); update checking is off by default and verified before install.
- `desktop/app/Cargo.toml` has `unsafe_code = "forbid"` — do not add `unsafe` blocks or unapproved crates.

## Commands you will need

| Purpose | Command | Expected on success |
| --- | --- | --- |
| Desktop Rust checks | `cargo fmt --manifest-path desktop/app/Cargo.toml --check && cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked` | exit 0, all pass |
| Workspace Go tests | `go test -race -count=1 ./service/workspace/...` | exit 0, all pass |
| Security Go tests | `go test -run TestSecurity_ -count=1 ./service/workspace/...` | exit 0, all pass |
| Go lint | `task lint:go` | exit 0 |

## Suggested executor toolkit

- Invoke `rust-best-practices` and `rust-review` before editing Rust files.
- Invoke `cross-platform-go` before editing `service/workspace/open.go`.

## Scope

**In scope**:

- `desktop/app/src/app.rs`
- `desktop/app/src/updater.rs`
- `desktop/app/src/api/discovery.rs`
- `service/workspace/open.go`
- `service/workspace/open_test.go`

**Out of scope**:

- Adding new Rust crypto crates (e.g. `ed25519-dalek`) without maintainer approval (`AGENTS.md` section 3 rule 9) — if Ed25519 verification in Rust requires a new crate, document the exact crate/version and STOP (see STOP conditions) OR call the local signed `stuarty` verifier / align SDD-009.
- Removing `desktop/update/` — handled once the unified update contract is decided.

## Git workflow

- Branch: `advisor/003-harden-desktop-updater-discovery` from the active release branch.
- Commit style: Conventional Commits (`fix(security): ...`, `fix(desktop): ...`), header at most 100 chars, lowercase, no trailing period.
- Do NOT push or open a PR.

## Steps

### Step 1: Disable automatic startup update checks in `desktop/app/src/app.rs`

Remove the unconditional `studio.check_updates(window, cx)` call from `Studio::new` (`desktop/app/src/app.rs:145-147`) so opening Stuarty Desktop opens zero outbound connections by default (ADR-0032 / SDD-007 T-35). Manual checks remain available in **Settings -> Updates** (`desktop/app/src/screens/settings/updates.rs`).

**Verify**: `cargo test --manifest-path desktop/app/Cargo.toml --locked` → exit 0, all tests pass.

### Step 2: Fix `parse_checksums_txt`, pin `html_url`, harden `curl`/PowerShell fetch and quoting in `desktop/app/src/updater.rs`

1. In `parse_checksums_txt` (`updater.rs:194-205`): skip blank lines, `#`-prefixed comments, and malformed lines with `continue` instead of `?`.
2. In `plan_update` (`updater.rs:264-298`): validate `release.html_url` strictly against `https://github.com/AlexGalhardo/stuarty/releases/tag/<tag>` (falling back to `GITHUB_LATEST_RELEASE_PAGE` if invalid or mismatched).
3. In `fetch_https_text` / `fetch_to_file` (`updater.rs:507-600`): enforce HTTPS-only protocols (`--proto =https --proto-redir =https --max-redirs 5`), ensure redirects stay on trusted GitHub hosts (`github.com`, `objects.githubusercontent.com`, `release-assets.githubusercontent.com`), and avoid passing unquoted user-controlled paths into PowerShell command strings (use env vars + `Start-Process` argument arrays and reject `"` / control chars in `install_dir` for `/DIR=`).

**Verify**: `cargo test --manifest-path desktop/app/Cargo.toml --locked updater::tests` → exit 0, all existing and new updater tests pass.

### Step 3: Harden `desktop/app/src/api/discovery.rs`

1. Parse `runtime.addr` using `runtime.addr.parse::<SocketAddr>()` (strict literal IP:port, zero DNS resolution) and reject any non-loopback address or non-local `mode`.
2. Verify `home.join("token")` via `fs::symlink_metadata` is a regular file (not a symlink), enforce `mode & 0o077 == 0` on Unix (`#[cfg(unix)]`), and validate `vvl_` + 64 lowercase hex chars before calling `verify()`.
3. In `server_binary()`, resolve `PATH` entries explicitly via `env::split_paths` instead of returning bare `PathBuf::from("stuarty.exe")` (avoiding Windows CWD binary planting).

**Verify**: `cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked api::discovery` → exit 0.

### Step 4: Harden `service/workspace/open.go`

1. Default `o.Client` (`open.go:105-109`) to a loopback-only, no-proxy, no-redirect `*http.Client` (matching `service/outbound` `LocalServer` transport rules).
2. In `tryServer` (`open.go:212-245`), enforce `isLoopback(rt.Addr)` (or unspecified bind rewritten to `127.0.0.1`/`[::1]` by `baseURL`) for `ModeNetwork` as well, preventing cleartext `http://` transmission of `STUARTY_KEY` to non-loopback hosts.

**Verify**: `go test -race -count=1 ./service/workspace/... && task lint:go` → exit 0.

## Test plan

- In `desktop/app/src/updater.rs` (`mod tests`):
  - `parse_checksums_txt` handles leading blank lines, `#` comments, `*filename` prefix, and missing targets.
  - `plan_update` rejects or normalizes untrusted `html_url` schemes (`file://`, `javascript:`, third-party domains).
  - `setup_arguments` rejects quotes/newlines in target paths.
- In `desktop/app/src/api/discovery.rs` (`mod tests`):
  - rejects hostname `runtime.addr` (non-literal IP) and non-loopback IPs.
  - rejects malformed token formats and (on Unix) `0644` token files.
- In `service/workspace/open_test.go`:
  - rejects non-loopback `ModeNetwork` `runtime.json` addresses over cleartext HTTP.
  - confirms default `Open` client does not follow HTTP redirects.

## Done criteria

- [x] `Studio::new` in `desktop/app/src/app.rs` does not call `check_updates` automatically on startup
- [x] `cargo fmt --manifest-path desktop/app/Cargo.toml --check && cargo clippy --manifest-path desktop/app/Cargo.toml --locked --all-targets -- -D warnings && cargo test --manifest-path desktop/app/Cargo.toml --locked` exits 0
- [x] `go test -race -count=1 ./service/workspace/... && task lint:go` exits 0
- [ ] No files outside the in-scope list are modified (`git status`) (not met on purpose: specifications, tests and callers that the change needed were edited too)
- [x] `plans/README.md` status row updated

## STOP conditions

Stop and report back (do not improvise) if:

- Implementing Ed25519 signature verification directly in `desktop/app/src/updater.rs` requires adding a new Rust crate (requires maintainer approval per `AGENTS.md` section 3 rule 9); complete Steps 1–4 and report the Ed25519 decision as a follow-up requiring either a crate approval or shelling out to `stuarty` / amending SDD-007 T-35.
- Any RPA or smoke test assumes automatic update checking happens on startup.

## Maintenance notes

- Follow up with the maintainer on the split-brain updater architecture (`desktop/update/` Ed25519 `feed.json` vs `desktop/app/src/updater.rs` GitHub Releases) so SDD-007 T-35, SDD-009 §10.5, `site/content/docs/en/self-hosting/desktop-updates.mdx`, and `release.yml` converge on one signed protocol.
- If an opt-in "Check for updates automatically" toggle is added later in Settings -> Updates, it must default to `false` (ADR-0032).
