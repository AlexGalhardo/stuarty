# 125: Choose the format of a standalone recording

## Goal

A creator who records for a short vertical video chooses the format on the Record page, and the new timeline has that format from the start.

## Context and related decisions

- Author decision D-168, item 8: an optional format, used only to create a timeline.
- `docs/design/final/`, frame 24a, as the source of the field. SDD-025 sections 18 and 21 (section 21.5 lists this difference from the frame) and SDD-000.
- ADR-0051 (a person starts a capture) and D-134 (a project can have no media).
- Today, the timeline of a standalone recording is always 16:9, and no operation changes the format of a timeline that exists.

## Scope

- SDD-000, SDD-003, SDD-012 and SDD-025. `core/` (the list of formats and the rule), `service/` (`RecordingStart`, `RecordingUploadBegin` and the creation of the timeline), every surface of these operations, the Record page, both languages, the generated reference and the user guide.

## Out of scope

- Changing the format of a timeline that exists, and reframing or cropping the capture.
- The format of the captured file, and the layouts and presets of the polish panel, unless one assumes 16:9. Task 1 lists them.
- A new operation, MCP tool, scope or dependency.

## Dependencies

- Epic 117, with its review integrated.

## Technical design

1. **The member.** An optional format on the two operations, with the formats the core already knows for a timeline. Absent, it means 16:9, so older clients behave as today. Task 1 names it in SDD-000.
2. **When it is used.** Only when the recording creates a timeline: the one of a standalone session, or the first one of a project that has none. With a timeline that exists, a format that differs from it is refused with a clear error and is never ignored. Task 1 defines the case of the same format, of a prepared recording, and of a timeline created by someone else meanwhile.
3. **Kept until it is used.** The choice is kept with the recording, so a confirm after a restart uses it. Task 1 says where, with a migration only if the row has no place for it. A take that goes to another project (section 21.6) follows a rule that task 1 writes.
4. **The page.** The field shows the formats the service gives and is hidden or explained when it has no effect. It is not changed during a recording. The preview does not suggest that the capture is cropped.

## Tasks

- [ ] 1. Check the code, then amend the four SDDs: the member, each case of item 2, where the choice is kept, and what else assumes 16:9. Verify: `task lint:md` and `go run ./internal/tools/threatcheck` exit 0.
- [ ] 2. Write the rule in `core/` and use it in the service, for native and browser capture. Verify: `go test ./core/... ./service/... ./web/app/servicetest/... -run 'Recording'` passes.
- [ ] 3. Add the member to every surface and regenerate the reference. Verify: `go test ./web/app/... ./web/contract/... -run 'Recording|Parity'` passes, and `task codegen` leaves no change.
- [ ] 4. Add the field to the page, with both languages and the guide. Verify: the typecheck, thin-client, i18n and Vitest checks pass.
- [ ] 5. Add the browser tests and the screenshots, and run every check. Verify: every command of acceptance criterion 5 exits 0.

## Test strategy

- Every format, no format, an unknown one, a project with no timeline, with one and with several, a take confirmed after a restart, two confirms at the same time, a take sent to another project, and a recording made by an earlier version.
- No real screen, camera or microphone: the fake helper and the uploads of the browser tests.

## Acceptance criteria

1. For each format, a standalone recording made with the native capture and one uploaded by the browser create a timeline of exactly that format, and the clip is on it after the confirm (tests that read the timeline).
2. With no format, every result is the same as before (the existing tests pass unchanged). An unknown format, or one that conflicts with the existing timeline, is refused before a capture starts, and nothing is created (tests).
3. The choice survives a restart, and two confirms at the same time create one timeline (tests).
4. The same request gives the same result on HTTP, the CLI and the remote client, and only a person can still start a capture (parity and `TestSecurity_` tests). The page offers exactly the formats of the service, and works by keyboard, at phone width, in both themes and both languages, with axe.
5. `go test ./core/... ./service/... ./web/app/... ./web/contract/...`, `go test -run TestSecurity_ ./...`, `task lint`, `task test`, `task test:web`, `go run ./internal/tools/threatcheck`, `go run ./internal/tools/surfacebudget`, the web and site checks and the Playwright specs of the Record page exit 0. The MCP limits do not grow. Screenshots are compared with frame 24a, and every difference has its reason.

## Risks and mitigation

- **A layout that assumes 16:9 looks wrong on a vertical timeline.** Mitigation: task 1 lists them, and criterion 1 covers each format. **STOP** if one needs a change of the renderer.
- **STOP** if it needs a change of the format of an existing timeline, of an ADR, of a scope or of the capture helper.

## Size

M

## Hand-off for review

The commits, the amended SDDs, the table of cases with their tests, the screenshots beside frame 24a, and what was not tested with a real capture.
