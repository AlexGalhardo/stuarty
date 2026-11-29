# 123: A model catalogue that survives a restart

## Goal

After Stuarty restarts, a creator can open a chat or generate a text with a model whose price was already read, with the date of that price in view, without reading the models again and without Stuarty contacting the provider before the approval.

## Context and related decisions

- Author decision D-168, item 5: the catalogue is stored on disk with the date it was read. This epic decides how long a stored price is valid.
- SDD-016 section 3 (the catalogue, in memory for each connection) and section 4 (prices: a model with no price is refused, never estimated as zero, and an estimate never calls the provider). SDD-015 sections 5 and 12.
- ADR-0032 (no outbound connection without a connection and a reason), ADR-0033 (credentials only in the vault), ADR-0052 and ADR-0053 (what is sealed).
- Today, the price, the mark that a model takes no tools and the size of its context are all lost at a restart. Without the size, a chat uses 128,000 tokens.

## Scope

- SDD-005, SDD-007, SDD-015 and SDD-016. `core/provider` (the validity rule), `service/`, `web/app/store` (with one migration), every surface that returns a price, the screens that show one, both languages and the user guide.

## Out of scope

- Reading a catalogue by itself: at start-up, on a timer, or before an approval.
- The prices a person set, which stay first, and the reservation and settlement of a cost.
- A new operation, MCP tool, host or dependency.

## Dependencies

- Epic 107 and the rest of epic 109, with their reviews integrated.

## Technical design

1. **What is stored.** Only what the estimates and checks need from the last **complete** catalogue of a connection (the model, its published price, its limits and marks) and the date it was read. It never holds a credential, a raw answer or an account detail. Every field is checked when it is read from the provider, and again when it is read from the store: stored data is not trusted.
2. **Whose catalogue it is.** It belongs to one connection and to the identity of its credential. Removing the connection removes it. A new credential or endpoint, or another account, never uses the old one. Task 1 says how that identity is known without storing anything derived from the secret that could reveal it.
3. **How long it is valid.** Task 1 proposes a limit and its reason. After it, the model has no price (`E_PRICE_UNKNOWN`) until a person reads the models again. A clock that moves back never makes a price valid for longer. The prices of a person do not expire.
4. **What the person sees.** Wherever a stored price is used in an estimate or an approval, the source and the date it was read are shown, on every surface. The date that was approved is the one kept with the request.
5. **Failure.** A read that fails or is incomplete never replaces a good stored copy. A stored copy that is corrupt is ignored and reported, and never stops the start.
6. **Size.** The number of models and their fields are limited when they are stored, and the specification gives the limits.

## Tasks

- [ ] 1. Amend the four SDDs: the content, the identity of the credential, the validity, sealing, limits, deletion, migration and dates. **STOP for the author's answer on the validity if the official pages or the rules of the product do not settle it**, and keep the rest of the work going. Verify: `task lint:md` and `go run ./internal/tools/threatcheck` exit 0.
- [ ] 2. Write the validity rule in `core/provider`, with an injected clock. Verify: `go test ./core/provider/...` passes.
- [ ] 3. Add the migration and the store, with the upgrade test. Verify: `go test ./web/app/store/... -run 'Catalogue|Migrat|Upgrade'` passes.
- [ ] 4. Use the stored catalogue in the estimates and the chat checks, and delete it with its connection. Verify: `go test ./service/... ./web/app/servicetest/... -run 'Catalogue|Price|Chat|Estimate'` passes, with a server that counts requests.
- [ ] 5. Show the source and the date on every surface, with both languages and the guide. Verify: `go test ./web/app/... ./web/contract/...` passes, and so do the typecheck, thin-client, i18n and Vitest checks.
- [ ] 6. Run every check. Verify: every command of acceptance criterion 6 exits 0.

## Test strategy

- A fake provider on the loopback address counts every request. A restart is a new service over the same workspace.
- Cases: valid, expired, clock moved back or forward, a failed or incomplete read, a corrupt or changed row, too many models, a price set by a person, a removed connection, a new credential, two connections of one provider, a locked studio, and a workspace of an earlier version.

## Acceptance criteria

1. After a restart, a chat and a text estimate with a model read before use the stored price, limits and marks, and the fake provider counts **zero** requests before the approval (a test).
2. A price past its validity is `E_PRICE_UNKNOWN`, never zero and never an old value. A clock moved back does not extend it (tests).
3. No stored row holds a credential or anything that reveals one. A changed row cannot give a price, limit or mark that the validation would refuse from the provider (`TestSecurity_` tests that fail without the check). What a person can change in their own workspace beyond that is stated in SDD-007.
4. Removing a connection, or changing its credential or endpoint, makes its old catalogue unusable at once (tests).
5. HTTP, the CLI, the remote client and the screens show the same source and date, with parity tests. MCP shows them only where its answer already has the price, within its limits.
6. `go test ./core/... ./service/... ./web/app/... ./web/contract/...`, `go test -run TestSecurity_ ./...`, `task lint`, `task test`, `task test:web`, `go run ./internal/tools/threatcheck`, `go run ./internal/tools/surfacebudget`, the web and site checks and the Playwright specs of the provider chat and the connections exit 0. The MCP limits do not grow.

## Risks and mitigation

- **An old price approves a higher real cost.** Mitigation: the validity, the date in view, the approval and the ceilings. The cost that is recorded follows the rules of today.
- **A catalogue of another account.** Mitigation: criterion 4. **STOP** if the identity of a credential cannot be known safely.
- **STOP** if it needs an outbound request before an approval, a change of an ADR, a dependency or a higher MCP limit.

## Size

L

## Hand-off for review

The commits, the amended SDDs, the table of what is stored and its limits, the reason for the validity, the request counts, the upgrade test, the screenshots, and what was not checked with a real provider.
