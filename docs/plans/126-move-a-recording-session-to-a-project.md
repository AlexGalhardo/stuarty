# 126: Take an edited recording session to a project

## Goal

A creator who polished a recording in its own session can take that whole edit, with its layout, zoom, cuts and history, to a project they already have, with nothing to redo.

## Context and related decisions

- Author decision D-168, item 9: the whole timeline of the session goes to the project as one more timeline of it, with its edit and its history.
- ADR-0006 (the operation log), ADR-0039 (a project is a production and holds timelines), ADR-0051 item 7 (what agents can read after a confirm) and ADR-0053 (sealed documents).
- SDD-005 (timelines and everything that refers to them), SDD-025 section 21.6 (today only the take goes, and the edit stays in the session), SDD-007 and SDD-000.
- "Save as a project" already keeps the whole edit, as a new project.

## Scope

- SDD-000, SDD-003, SDD-005, SDD-007, SDD-012 and SDD-025. `core/` (who and what can move), `service/`, `web/app/store`, every surface of the operation, the dialog of the Record page, both languages and the user guide.

## Out of scope

- Moving a timeline between two ordinary projects, merging two timelines, and moving only a part of one.
- Moving a session to the trash by itself: SDD-025 section 21.6 keeps forbidding it.
- Changing "Attach to a project" for a take with no edit, or "Save as a project".
- A new MCP tool. Whether an existing one can carry this is decided in task 1, within its limits.

## Dependencies

- Epic 117, with its review integrated. Epic 125 comes first or after, never at the same time: both change the recording operations and the Record page.

## Technical design

1. **Everything that refers to a timeline.** Task 1 lists, from the schema and from the code, every table, file, path, cache, job, key, approval, event, lock and sealed field that holds the id of a timeline or of its project. For each one, it says whether it moves, stays, is refused or is rebuilt, and which test proves it. **No code starts before this table is reviewed by the orchestrator.**
2. **Move or copy.** Task 1 compares moving the timeline (the same id) with copying it (a new id), by what each does to the history, undo, sealed fields, links, API keys limited to a project, and running work. It recommends one. The result must keep the whole edit and its history, and never leave two halves.
3. **What can go.** Only the timeline of a standalone session, to a project of the same owner that is not a session and is not in the trash. The session is not in use: no recording, job, approval or pending decision depends on it. The check and the change are in the same transaction. Anything else is refused, with a reason that the screen can word.
4. **Whole or not at all.** Database changes are one transaction. Files are prepared before it and cleaned up after it, so a crash at any point leaves either the old state or the new one, and a restart finishes or undoes the rest.
5. **Who can do it.** A person, as for a confirm today. The dialog says which project will hold it, and that the agents with access to that project can read it. The target shown is the one that is sent.
6. **After it.** The timeline opens in the project with the same content, revision and undo. The specification says what the session becomes and what an old link does. No permission widens by itself: a key or an agent limited to either project gains nothing except what it can read in its own project.

## Tasks

- [ ] 1. Write the table of item 1 and the comparison of item 2, then amend the SDDs, with the new threats and their tests. **STOP for the review of the table by the orchestrator. STOP for the author if the choice changes an ADR, or if the history or a sealed field cannot be kept.** Verify: `task lint:md` and `go run ./internal/tools/threatcheck` exit 0.
- [ ] 2. Write the rule in `core/`. Verify: `go test ./core/...` passes.
- [ ] 3. Write the transaction, with the files and the recovery after a crash. Verify: `go test ./web/app/store/... ./service/... -run 'TimelineMove|Recording|Sealed'` passes, with a failure injected at each step.
- [ ] 4. Add the operation to every surface. Verify: `go test ./web/app/... ./web/contract/... -run 'Recording|Parity|TestSecurity_'` passes, and `task codegen` leaves no change.
- [ ] 5. Add the dialog, both languages and the guide. Verify: the typecheck, thin-client, i18n and Vitest checks pass.
- [ ] 6. Add the browser tests and run every check. Verify: every command of acceptance criterion 6 exits 0.

## Test strategy

- A session that uses every kind of clip, effect, mark, checkpoint and operation, compared before and after: the document, the revision, the history, undo and redo, the files by hash, and an exported frame.
- With and without the local account, locked and unlocked; a workspace of an earlier version; network mode with two owners.
- At the same time as: an edit, undo, a job, an export, an approval, a recording, a confirm, a deletion, "Save as a project", another move, and a restart at each step.

## Acceptance criteria

1. The timeline in the project has the same document, revision, history, undo and redo as in the session, and an exported frame is identical (tests for each kind of content).
2. Every row of the table of task 1 has a test. A check fails when a new table or column refers to a timeline and is not in the table.
3. A failure injected at each step, and a restart after each one, leave exactly the old state or the new one, with no lost and no orphan file (tests).
4. Every caller that is not allowed, every target that is not valid and every session in use is refused with nothing changed. No key or agent gains access to the other project. Sealed fields stay sealed and readable only by their owner. The `TestSecurity_` tests fail without the checks.
5. In the concurrent cases of the test strategy, there is one result and nothing is lost (tests with `-count=50`). The session never goes to the trash by itself.
6. `go test ./core/... ./service/... ./web/app/... ./web/contract/...`, `go test -run TestSecurity_ ./...`, `task lint`, `task test`, `task test:web`, `go run ./internal/tools/threatcheck`, `go run ./internal/tools/surfacebudget`, the web and site checks and the Playwright specs of the Record page and the video editor exit 0. The MCP limits do not grow. The export of criterion 1 uses the pinned FFmpeg.

## Risks and mitigation

- **A reference that is missed corrupts a project or shows it to someone else.** Mitigation: the reviewed table, the check of criterion 2 and the failure tests.
- **A sealed field is tied to its table, column and row id (ADR-0052).** Mitigation: task 1 decides this before any code. **STOP** if content would have to be stored in clear text, even for a moment.
- **A session in use is moved.** Mitigation: the check is in the transaction, with the concurrent tests.
- **STOP** if it needs a change of an ADR, of the operation log, of the job queue or of a scope, a dependency or a higher MCP limit.

## Size

XL

## Hand-off for review

The commits, the table of references with its tests, the comparison of move and copy, the failure and concurrency results, the comparison before and after, the screenshots, and what was not tested. If task 1 shows that this does not fit one senior, the epic is split before any code.
