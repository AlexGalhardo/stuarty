# 120: API keys in local mode

## Goal

A creator who uses Stuarty on their own computer can give a script or an agent its own key, with only the scopes, the project and the time it needs, and revoke that key alone, without sharing or rotating the local token that does everything.

## Context and related decisions

- Author decision D-166, item 10: the API Keys screen of the final design becomes an epic of its own.
- ADR-0019 and SDD-007 section 3: local mode has **no users and no API keys** today; its credentials are the local token and the browser session. **This epic changes that decision: the author approved the amendment at the end of ADR-0019 on 2026-11-29 (D-168), before any code. Where this plan and the amendment differ, the amendment wins.**
- ADR-0052 and SDD-007 section 3.9: the optional local account, its lock and the privileged session.
- ADR-0053: the sealed fields of the library. ADR-0032 and ADR-0033: approvals and the vault.
- What exists: `KeyCreate`, `KeyList` and `KeyRevoke` (network mode only, a logged-in browser session only; `service/keys_ops.go`), the page `pages/Settings/Keys.tsx` at `/settings/keys` (404 in local mode) and the navigation entry that only network mode shows.
- `docs/design/final/`: the API Keys frames, as the source of the screen.

## Scope

- An amendment of ADR-0019, and of SDD-000, SDD-003, SDD-007 and SDD-012.
- Modules: `service/` (`keys_ops.go` and the authorization of a key in local mode), the authentication of `web/app/http`, the key store in `web/app/store` (with a migration only if the amendment needs one), `web/resources/js/pages/Settings/`, the navigation, the languages, the user guide.

## Out of scope

- Users, roles or a login for local mode beyond the local account that exists.
- Accepting connections from other machines in local mode: the bind address, the `Host` and `Origin` checks and the CORS rules do not change.
- A key with the `admin` scope, or one that can manage keys, approve, start a capture, use the hosted agent or read the vault.
- Any new MCP tool, or a change of the local token and its rotation.

## Dependencies

- The author's approval of the amendment of ADR-0019 (task 1), given on 2026-11-29 (D-168). Any change of a rule of the amendment needs a new approval.

## Technical design

The rules are those of the amendment. Items 1 to 6 are the proposal it came from, and it settles what they leave open: the owner of a key, its limits, its event streams, jobs and waiting requests after a revoke, and the local token.

1. **Who manages keys.** Only a person in a privileged browser session (`E_PRIVILEGED_SESSION` for any other caller, the local token included). With the local account on, the studio must be unlocked to create a key.
2. **What a key is.** The same format, hash, scopes, expiry and optional project as in network mode. Only the hash is stored, and the value is shown once. Every key has an expiry.
3. **What a key can do.** At most `read`, `edit`, `media` and `render`. A key is never a person: every operation that needs a person refuses it, and the approval queue treats it as an agent. Its actor is `key:<id>`, so it is in the history and the audit.
4. **Where a key is accepted.** On the HTTP API and on the MCP endpoint of the loopback server, after the same checks of `Host`, `Origin` and the request order of SDD-007 section 3. Never from a query string, never in a cookie and never on `/auth/launch`.
5. **With the studio locked.** A key answers what the local token answers while the studio is locked, and it never unlocks it or opens a sealed field.
6. **Revoking.** A revoked or expired key stops working at the next request. The amendment says what happens to its open event streams and to its jobs. The rotation of the local token does not change the keys unless the amendment says so.
7. **The screen.** One page for both modes: the same list, form and one-time value, with the text of each mode. The navigation shows the entry in both modes.

## Tasks

- [x] 1. (Done on 2026-11-29, approved by the author in D-168.) Write the amendment of ADR-0019 with the alternatives (no keys, scoped keys, more than one local token) and the effect on SDD-007 section 3 and on the threat model. **STOP: the author approves it before task 2.** Verify: `task lint:md` exits 0, and the amendment records the author decision that approves it.
- [x] 2. Amend SDD-000, SDD-003, SDD-005, SDD-007 (with its new threats T-300 to T-309 and their tests) and SDD-012 as approved. Verify: `task lint:md` and `go run ./internal/tools/threatcheck` exit 0. (`task lint:md` exits 0 at this commit; `threatcheck` lists only the 24 tests of T-300 to T-309 that task 3 writes, and exits 0 at the commit of task 3.)
- [ ] 3. Accept and manage keys in local mode in the service and in the authentication, with their security tests. Verify: `go test ./service/... ./web/app/http/... ./web/app/store/... -run 'Key|TestSecurity_'` passes.
- [ ] 4. Open the page and the navigation entry in local mode, with both languages and the user guide. Verify: `cd web && bun run typecheck && bun run check:thin-client && bun run check:i18n && bunx vitest run resources/js/pages/Settings/` passes.
- [ ] 5. Add the browser tests, take the screenshots and run every check. Verify: every command of acceptance criterion 6 exits 0.

## Test strategy

- Security tests for each rule of the design: creating, listing and revoking a key as every other caller (the local token, a key, an agent, the hosted agent, a page of another origin, a wrong `Host`); each scope and the project limit; operations that need a person; a key in a query string, a cookie or a log; an expired or revoked key; a locked studio and its sealed fields; the events stream after a revoke.
- The tests of the keys of network mode and of the local token stay as they are and pass.
- Upgrade tests: a workspace from an earlier version opens with no key and behaves as before.
- Playwright in local and in network mode: create, copy once, use, revoke; both themes, both languages, phone width, keyboard and axe.

## Acceptance criteria

1. The amendment of ADR-0019 is approved by the author before the first commit of code, and the history shows that order.
2. In local mode, a person creates a key with chosen scopes, project and expiry, sees its value once, uses it on the HTTP API and on MCP, and revokes it. The next request with it is refused (Go tests and a Playwright test).
3. Every other caller is refused when it creates, lists or revokes a key. A key with every allowed scope is refused in every operation that needs a person, and it never reaches another project than its own (a test for each operation, generated from the registry).
4. With no key created, local mode behaves as before: the security tests of SDD-007 section 3 are not changed and pass.
5. No value of a key is stored, logged, returned by a read operation or put in a URL (`TestSecurity_` tests).
6. `go test ./service/... ./web/app/... ./web/contract/...`, `go test -run TestSecurity_ ./...`, `task lint`, `task test`, `task test:web`, `go run ./internal/tools/threatcheck`, `go run ./internal/tools/surfacebudget`, the typecheck, the thin-client check, the i18n check and the Playwright specs of the keys exit 0. The MCP limits do not grow.
7. The screen is compared with the API Keys frames, in both themes, and every difference is listed with its reason.

## Risks and mitigation

- **A wider local attack surface.** A key is one more credential that other programs of the user could read. Mitigation: narrow scopes, a required expiry, an actor of its own and the same checks as the local token. **STOP** if a rule of SDD-007 section 3 would have to be weakened.
- **Contradiction with ADR-0019.** **STOP** at task 1 until the author answers. If the answer is no, the epic is closed with the decision, the frames keep a note that the page belongs to network mode, and no code changes.
- **A key used as a person.** **STOP** if any operation that needs a person cannot tell the two apart.
- **A migration or a new dependency.** **STOP** if a dependency is needed, or if a migration would change existing data.

## Size

L

## Hand-off for review

The approved amendment, the commits, the security tests and what each one proves, the list of operations a key can and cannot call, the upgrade test, the screenshots beside the frames, how to run local and network mode, and what was not tested.
