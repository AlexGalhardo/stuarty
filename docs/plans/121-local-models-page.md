# 121: Local models page

## Goal

A creator can see in one place which local tools and models Stuarty can use, what each one is for, its size and its licence, and install one only when they choose to, with nothing downloaded before that.

## Context and related decisions

- Author decision D-166, item 10: the Local Models screen of the final design becomes an epic of its own.
- `docs/design/final/`, frame 31 (Local models), as the source of the screen.
- ADR-0050 (a model is never bundled, is downloaded only when a person asks, shows its size and licence first and is pinned by SHA-256; the licence gate) and ADR-0032 (no outbound connection by default).
- SDD-024 sections 3, 4 and 9 (the catalogue, the install, the licence evidence and the operations), SDD-000 (the `Tools*` operations), SDD-007 and SDD-012.
- What exists: the installation of helpers and models in the service and in the CLI (`tools:install`), `pages/Settings/Transcription.tsx`, and the install dialogs of the editor (`InstallDialog.tsx` and `FaceInstallDialog.tsx`).
- Epic 72 (optional models for background removal and depth) keeps its own scope and its own licence decisions. Its models appear on this page only after that epic adds them to the catalogue.

## Scope

- Modules: a page in `web/resources/js/pages/`, its route in `web/routes/` and its navigation entry, the shared install components, the languages, the user guide and SDD-012. Changes in `service/` and in its surfaces only for facts that the page needs and no operation returns yet.

## Out of scope

- New models, tools, versions, licences or download addresses.
- Local language models, training, and the choice of an execution device.
- Choosing a provider for transcription or for another feature: the page only links to that setting.
- Removing an installed tool or model, unless an operation for it already exists.
- Any new MCP tool.

## Dependencies

- None. Task 1 checks what is true in the code, the specifications and the frame before any other task starts.

## Technical design

1. **The server decides.** The page draws what the `Tools*` operations return: the entries, the purpose, the size, the licence, the state, the platforms and what is missing. It keeps no list of its own and decides nothing (SDD-012 section 1). Task 1 lists each fact of the frame and the operation that returns it. A missing fact is added to the specification first, then to every surface, with parity tests.
2. **Consent.** The person sees the name, the version, the size, the licence and the host before the download. The download starts only after they confirm, through the existing operation with its existing scope and its rules for people. Opening the page, reading the list or showing a state never opens an outbound connection.
3. **Progress and errors.** The install reports progress, can be cancelled if the existing job can, and shows a clear error for a wrong digest, no space, no network and an unsupported platform. A partial download is never shown as installed.
4. **One component.** The page and the two dialogs of the editor use the same parts, so the same text and the same consent appear everywhere. The dialogs keep their behaviour.
5. **Modes.** In network mode the page follows the scopes of the operations that exist. The service refuses a caller who may not install, and the page shows that caller no install action.
6. **States.** Not installed, installing, installed, needs an update (only if the service already says so), failed and not available on this platform. Each state has text and an icon, so colour is never the only signal.

## Tasks

- [ ] 1. Compare frame 31 with the `Tools*` operations and SDD-024: one row for each fact, with the operation that returns it, or marked as missing or out of scope. Amend SDD-012, and SDD-000 and SDD-024 for a fact that is missing. **STOP** if a fact needs a change of ADR-0050, a new download or a new licence decision. Verify: `task lint:md` and `go run ./internal/tools/threatcheck` exit 0, and SDD-012 has the table.
- [ ] 2. Add the missing facts, if there are any, to the service and to every surface, with their tests. With none missing, record that in the epic. Verify: `go test ./service/... ./web/app/... ./web/contract/...` and `go run ./internal/tools/surfacebudget` pass.
- [ ] 3. Move the shared parts of the two install dialogs to a component, with no change of behaviour. Verify: `cd web && bunx vitest run resources/js/editor/inspector/panels/` passes with the existing tests unchanged.
- [ ] 4. Build the page, its route, its navigation entry and the strings of both languages. Verify: `go test ./web/routes/...` and `cd web && bun run typecheck && bun run check:thin-client && bun run check:i18n && bunx vitest run` pass.
- [ ] 5. Add the browser tests, the user guide and the screenshots, and run every check. Verify: every command of acceptance criterion 5 exits 0.

## Test strategy

- Service: only if task 2 adds a fact; parity on HTTP, CLI and the remote client, and on MCP only where an action already carries it.
- Unit: every state, every error, a list that is loading, empty or refused, a long name and a long licence, both languages.
- Browser: a fake download server on the loopback address, never a real download. A request counter proves that nothing is fetched before the person confirms. Install, wrong digest, cancel, failure and retry, keyboard, phone width, both themes and axe.
- Security: a caller without the scope, an agent and a key cannot install; the page sends no address, digest or path to the service.

## Acceptance criteria

1. The page lists every tool and model the service returns and no other, with its purpose, size, licence and state. A test adds a fake entry on the server, and the page shows it with no change in the UI.
2. A Playwright test counts the requests of the server to the fake download host: zero until the person confirms, and one install after that.
3. A wrong digest, a full disk, no network and an unsupported platform each show their message, and none of them shows the item as installed (tests of each case).
4. A caller who may not install is refused by the service on every surface that can install (tests), and the page does not offer the action to that caller.
5. `go test ./service/... ./web/app/... ./web/contract/... ./web/routes/...`, `go test -run TestSecurity_ ./...`, `task lint`, `task test`, `task test:web`, `go run ./internal/tools/surfacebudget`, the typecheck, the thin-client check, the i18n check and the Playwright specs of the page and of the two dialogs exit 0. The MCP limits do not grow.
6. Screenshots of the page in both themes, at desktop and phone width, are compared with frame 31. Every difference is listed with its reason.

## Risks and mitigation

- **The frame shows models that do not exist or are not allowed.** Mitigation: the catalogue decides what appears, and the difference is listed. **STOP** before adding a model, a licence or an address.
- **A download before consent.** Mitigation: the request counter of criterion 2. **STOP** if showing a state needs a request to the network.
- **The page and the dialogs say different things.** Mitigation: the shared component and the existing tests of the dialogs.
- **A change of a scope, a migration or a new dependency.** **STOP** and ask.

## Size

M

## Hand-off for review

The table of task 1, the commits, the request counts, the screenshots beside frame 31 with the list of differences, how to run the page with the fake download server, the test output and what was not tested.
