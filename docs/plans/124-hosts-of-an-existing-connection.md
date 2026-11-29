# 124: Change the file hosts of a connection that exists

## Goal

When a paid generation stops because its file is on a host that the connection does not list, a creator can check that host, add it to the connection without pasting the key again, and fetch the video they already paid for.

## Context and related decisions

- Author decision D-166, item 2: only exact hosts, with no wildcard and none learned from an answer. A person adds the host.
- Author decision D-168, item 7: an operation for a person only, with an audit entry and no MCP, that changes the hosts of an AI provider connection and touches neither the key nor the endpoint. It also lets a paid video be fetched again by its task id.
- ADR-0032 (outbound only to connected destinations), ADR-0033 (the vault) and ADR-0036. SDD-014 (connections and the gate), SDD-015, SDD-016 sections 2.5 and 6.4, and SDD-007.
- Today, the only way is to create another connection, and the first file is lost.

## Scope

- SDD-000, SDD-003, SDD-007, SDD-014 and SDD-016. `core/connection`, `service/`, the store, HTTP, the CLI and the remote client, the card in `web/resources/js/pages/Connections/`, both languages and the user guide.

## Out of scope

- Any change of the key, endpoint, kind, label or owner of a connection, and connections that are not AI media providers.
- Wildcards, suffixes, addresses, ports, and adding a host from an answer with no action of a person.
- MCP, the hosted agent, rules, and any automatic retry.
- Fetching again what a provider has already deleted, and images (epic 119 has its own resume).

## Dependencies

- Epics 109 and 119, with their reviews integrated.

## Technical design

1. **The operation.** It replaces the whole list of media hosts of one connection, and it carries the version it was read at: a change made meanwhile is a conflict, never lost. Names go to SDD-000 first. Only a person in a privileged browser session can call it. Every other caller gets `E_PRIVILEGED_SESSION`, with nothing changed; the CLI command and the remote client exist for parity and get that answer.
2. **What is accepted.** The same validation as a new connection: exact public host names, normalised, within a limit, with none of the forms ADR-0032 refuses. Removing a host is allowed, and the screen says what stops working. The hosts that the provider documents cannot be removed.
3. **What it reaches.** Adding a host lets the product **download** from it. It never sends the credential there. Task 1 traces every request that a media host allows, and a test proves that none carries the key. A change counts from the next request, and the specification says what happens to a request that is running.
4. **Audit.** The actor, the connection and the hosts added and removed, with no secret.
5. **Fetch a paid video again.** A person asks for it on the failed job, within the project and owner checks of that job. It uses the saved task: it **never submits**, records no second cost, and checks the saved task and its result as if they were new. Two requests at the same time deliver one file. A job is offered this only when its saved task is still usable, and a job that cannot be fetched says why.
6. **The screen.** The error shows the host as plain text, never as a link, and leads to the card. The person sees the exact change and confirms it. Nothing is filled in and saved by itself.

## Tasks

- [ ] 1. Amend the five SDDs, with the trace of item 3, the threats and their tests, and the state of a job that is fetched again. Verify: `task lint:md` and `go run ./internal/tools/threatcheck` exit 0.
- [ ] 2. Write the rules of the list in `core/connection`. Verify: `go test ./core/connection/...` passes.
- [ ] 3. Add the operation, with its version, its audit entry and its parity. Verify: `go test ./service/... ./web/app/... ./web/contract/... -run 'Connection|Parity|TestSecurity_'` passes.
- [ ] 4. Add the fetch of a paid video. Verify: `go test ./service/... ./web/app/servicetest/... -run 'VideoGenerate|VideoFetch'` passes, with the submission counts.
- [ ] 5. Add the card, the error, both languages and the guide. Verify: the typecheck, thin-client, i18n and Vitest checks pass.
- [ ] 6. Add the browser tests and run every check. Verify: every command of acceptance criterion 6 exits 0.

## Test strategy

- Every caller against the operation, in local and network mode, and with the studio locked; another user's connection and project; every form of host that is refused, with redirects and name resolution to a private address; changes at the same time; a removed connection; and a running download.
- Fake servers that record the headers of every request, count the submissions, and answer a late, expired, changed or failed task. No real provider.

## Acceptance criteria

1. A person adds a host to a connection, and the next download from it works. The stored credential and the endpoint are the same before and after, byte for byte (a test).
2. Every other caller is refused on every surface, and the list does not change (a test for each caller). MCP has no such operation, and its limits do not grow.
3. No request to a media host carries the key, before or after a redirect. Every form of host that ADR-0032 refuses is refused here too. The `TestSecurity_` tests fail when the checks are removed.
4. Two changes made from the same version give one success and one conflict, and the audit has one entry, with no secret (tests).
5. After the host is added, the paid video arrives with **zero** new submissions and the ledger unchanged. Two requests at the same time deliver one file. A changed, expired or lost task makes no submission and says why (tests).
6. `go test ./core/... ./service/... ./web/app/... ./web/contract/...`, `go test -run TestSecurity_ ./...`, `task lint`, `task test`, `task test:web`, `go run ./internal/tools/threatcheck`, `go run ./internal/tools/surfacebudget`, the web and site checks and the Playwright specs of the connections and the video exit 0.

## Risks and mitigation

- **A person adds a host that an attacker put in an answer.** Mitigation: a plain-text host, a confirmation that shows it, exact hosts, the checks of the gate, and no key sent there. What remains is in SDD-007.
- **A second charge.** Mitigation: the fetch has no path to the submission, and the tests count it. **STOP** if it needs one.
- **STOP** if it needs to read or write the credential, a change of an ADR or of the job queue, a new scope, or a rule weaker than that of a new connection.

## Size

L

## Hand-off for review

The commits, the amended SDDs, the trace of the requests to a media host, the table of callers, the submission counts, the screenshots, and what was not checked with a real provider.
