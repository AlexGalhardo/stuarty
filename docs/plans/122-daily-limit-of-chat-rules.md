# 122: A daily limit of a chat rule that holds

## Goal

A creator who writes a rule that approves the budgets of provider chats by itself, with a limit per day, knows that what the rule approves for a day can never spend more than that limit, however many chats are opened.

## Context and related decisions

- Author decision D-168, item 4: the limit also counts what is left of the budget of each open chat, until the chat ends.
- ADR-0032 (a rule is written by a person) and ADR-0054 (one approval for each session).
- SDD-015 section 2 (rules and ceilings) and section 12 (the budget of a provider chat session). Today, approving a budget reserves nothing, and the daily limit of a rule counts only the `chat.step` entries of the day.
- SDD-017 section 14 (the provider session, its end and its restart).

## Scope

- SDD-015 sections 2 and 12. `core/approval` (the rule), `service/` and `web/app/store` (what is open, read in the transaction that decides), the sentence that explains a rule on its screen, both languages and the user guide.

## Out of scope

- The ceilings of the workspace and of the project, the rules of every other kind, and the budget of one session.
- Reserving the budget in the ledger: an approved budget is not an entry, and the costs shown do not change.
- A new operation, MCP tool, scope or kind of rule.

## Dependencies

- Epic 107, with its review integrated.

## Technical design

1. **What counts.** For a rule of `chat.session` with a daily limit: the entries it counts today, plus, for each open session whose budget **a rule approved**, the budget minus its entries. A step is never counted twice. Task 1 says which rule and which day a session belongs to, what happens to a session open across midnight and to a rule that was edited, replaced or removed, how currencies are kept apart, and whether a budget that a person approved counts.
2. **One decision at a time.** The sum and the approval are in one write transaction, so two requests made together cannot both fit what is left.
3. **Over the limit.** The request waits for a person, as when no rule covers it. It is not refused.
4. **When it stops counting.** When the session ends, for any reason: its last step, a cancel, a failed start, a timeout or a restart. From then on only its entries count. A restart never loses or keeps what a session holds.
5. **Derived, not stored.** What is left is computed from the sessions, the approval requests and the ledger that exist.

## Tasks

- [ ] 1. Check the facts above against the code, then amend SDD-015 (the sum, the day, the currency, the changes of a rule, the end of a session, an example with numbers). Verify: `task lint:md` and `go run ./internal/tools/threatcheck` exit 0.
- [ ] 2. Write the rule in `core/approval`, with a table of cases. Verify: `go test ./core/approval/...` passes, and the case of four budgets of 4 under a limit of 5 fails without the change.
- [ ] 3. Read what is open in the transaction that decides. Verify: `go test ./service/... ./web/app/store/... ./web/app/servicetest/... -run 'Chat|Approval|Rule'` passes, with the tests of criterion 2.
- [ ] 4. Explain the limit on the screen of the rules, in both languages and in the guide. Verify: `cd web && bun run typecheck && bun run check:thin-client && bun run check:i18n && bunx vitest run` passes.
- [ ] 5. Run every check. Verify: every command of acceptance criterion 5 exits 0.

## Test strategy

- Core: no session, one and several, partly spent, over its estimate, a limit that is exactly reached, another currency, a budget of zero, midnight, and an edited rule. The clock is injected.
- Store and service: two requests decided at the same time, each way a session ends, a restart with open sessions, and a workspace of an earlier version that has open sessions and approved requests.

## Acceptance criteria

1. With a daily limit of 5 and budgets of 4, the rule approves the first chat, and the next one waits for a person until the first one ends (a service test). What the rule approved never spends more than its limit in the day that SDD-015 defines (a test that generates sequences of openings, steps, ends and restarts).
2. Two requests decided at the same time never pass the limit together (a test that runs them at once, with `-count=50`), and after a restart the sum is the same as before it.
3. Rules of other kinds, ceilings, reservations, settlements and the costs shown do not change (the existing tests pass unchanged, unless SDD-015 changes the expected result of one, which the hand-off names).
4. HTTP, the CLI and the remote client show the same decision, and the screen explains it. It computes nothing.
5. `go test ./core/... ./service/... ./web/app/... ./web/contract/...`, `go test -run TestSecurity_ ./...`, `task lint`, `task test`, `task test:web`, `go run ./internal/tools/threatcheck`, `go run ./internal/tools/surfacebudget`, the typecheck, the thin-client check, the i18n check and the Playwright specs of approvals and of the provider chat exit 0. The MCP limits do not grow.

## Risks and mitigation

- **A chat waits because of a budget that is never spent.** This is the accepted cost of the decision. Mitigation: the screen says it, and ending a chat frees what is left of its budget.
- **A session that never ends holds the limit.** Mitigation: every way a session ends is tested, with the restart.
- **STOP** if this needs a change of ADR-0032 or ADR-0054, a reservation in the ledger, a new table, or a different rule for the other kinds.

## Size

M

## Hand-off for review

The commits, the amended SDD-015 with its example, the table of the ways a session ends, the output of the concurrency and restart tests, and what was not tested.
