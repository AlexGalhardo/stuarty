# 107: Agent chat on a connected provider, and a connection screen that starts with sign-in

## Goal

Connecting an AI agent in Stuarty no longer fails or forces the user to hunt for CLI executable paths on disk. A person who connected a provider (OpenAI or Claude or Gemini by API key, OpenRouter by API key or by its sign-in) chats with Stuarty about the open project through a bounded runner, with no program to install; the connection screen offers sign-in first (OpenRouter, and ChatGPT for one-shot text), the API key as the secondary way, and the local CLI/ACP agents as an optional advanced mode, auto-detected, without a binary path to type.

## Context and related decisions

- Author decision D-160 (2026-11-27 product feedback on v0.60.0): **feedback 6**, agent connection is unreliable (observed: `gemini · long video Failed · it could not start`); it should happen through web authentication rather than a pasted binary path, with the API key as a secondary option.
- Author decision D-163 (the direction) and **D-164** (2026-11-28): the author accepted ADR-0054 with all eight recommendations, listed in the ADR under "Answers of the author". In short: one approval per session with a visible budget (or a rule), the server decides which calls need a confirmation, ChatGPT sign-in is not offered for provider sessions, no Google OAuth (Gemini by API key through a new text adapter), constants for the bounds, local mode only.
- Today `SDD-017` requires a local CLI path over ACP, which breaks on Windows shims, missing ACP flags and expired CLI sign-in. `SDD-016` section 12 has the sign-in of OpenAI (Sign in with ChatGPT) and OpenRouter; the API-key adapters are OpenAI, Anthropic and OpenRouter for text. The Google adapter declared the capability `video` only. No adapter could call a tool: `GenerateText` is one request with no `tools` member.
- **ADR-0054 (accepted, amending ADR-0037 item 3)** allows a thin, bounded tool-calling runner in `service/agenthost/` for a provider session. It has no private channel: it calls Stuarty's own MCP endpoint over HTTP with the project-bound session token, and every costly generation or publication still waits in the approval queue (ADR-0032).
- **ADR-0036 item 3 stays intact**: no forbidden subscription login, no cookie or page automation. Claude is reached by an official API key, or by the user's local agent signed in inside the agent.

## Scope

- Modules owned:
  - `docs/adrs/0054-oauth-and-api-agent-chat-sessions.md`, `docs/sdds/017-hosted-agent.md`, `docs/sdds/016-ai-providers.md`, `docs/sdds/007-security-model.md`, and, for the names and the ledger, `docs/sdds/000-shared-definitions.md`, `docs/sdds/005-data-model-and-persistence.md`, `docs/sdds/015-approval-and-cost.md`.
  - `core/chat/` (the mode, the connection and model binding, the step and time budgets, the read classification of tools, the plain failure reasons) and, for the cost of a step, `core/provider/`.
  - `service/providers/` text adapters: `openai`, `openrouter`, `anthropic` and a new text capability of `google`, each with a tool-calling step (SDD-016 section 13.1).
  - `service/agenthost/` (`provider_runner.go`; the Windows `.cmd`/`.exe` shim resolution of the local agents).
  - `service/chat_ops.go`, the approval and ledger code for the session budget, and the migration of the ledger.
  - `web/resources/js/dashboard/chat/ProfileSetup.tsx`, `ChatDock.tsx`, and `web/resources/js/pages/Connections/` except `ProviderCards.tsx` (epic 109 owns it; a needed change there is listed for integration).
  - `web/resources/lang/en.json`, `web/resources/lang/pt-BR.json`.
- Must not touch: `renderer/`, `engine/`, `desktop/`, `core/timeline/`, `core/image/`.

## Out of scope

- Any forbidden or unofficial subscription login or cookie scraping (ADR-0036 item 3).
- Google OAuth (removed by D-164: the official page calls the flow appropriate for a test environment and needs the user's own Cloud project, consent screen and client; Gemini works by API key).
- Sign in with ChatGPT in a provider session (D-164); it stays for the one-shot text generation of SDD-016.
- Image and video providers like Higgsfield or fal.ai (epic 109); third-party creative MCP servers (epic 110).
- Provider sessions on a server in network mode (D-164 question 8).
- The frames of `docs/design/final/stuarty-redesign-final-trilha.figcraft`: the file is changed on another line; the frames for this UI are not done by this epic and are reported.

## Dependencies

- Epics 12, 14, 83, 84 and 116 (sign-ins, hosted agent chat, chat and connections screens, the design).

## Technical design

1. **The runner** (ADR-0054, SDD-017 section 14, SDD-016 section 13): a client of `<origin>/mcp` with the session token; the model is offered exactly the tools of `tools/list`; a call that the server does not classify as a read waits for the person; costly generations and publications use the queue. Bounds: 25 steps and 15 minutes per turn, 32 KiB per tool result, constants.
2. **Spending**: one approval request per session with a visible budget, or a rule; nothing is sent to a provider before it is decided; each model request is estimated, reserved, checked against the ceilings and what is left of the budget, and settled with the real usage; an unknown cost is refused as SDD-016 section 4.2 says, never zero.
3. **Wire formats**: one tool-calling step per provider, each written only after the official page was read, with its address and date in SDD-016 section 13.5 and fixtures labelled as built from the documented format. A provider whose documentation does not confirm the format is left out of provider sessions.
4. **The screen**: sign-in cards first (OpenRouter; ChatGPT only for one-shot text, marked as not for chat), the API key second (OpenAI, Anthropic, Google, OpenRouter), the local CLI agents collapsed under "Local CLI agent (advanced)" with one-click detection and plain health reasons.

## Tasks

- [x] 1. Write `docs/adrs/0054-oauth-and-api-agent-chat-sessions.md` (amending ADR-0037 while preserving ADR-0036 item 3) and amend SDD-017, SDD-016 and SDD-007. Accepted by the author on 2026-11-28 (D-164). Verify: `task lint:md` and `go run ./internal/tools/threatcheck` exit 0.
- [x] 2. Specify before coding: the names in SDD-000 (the capability `chat`, the job and approval kinds `chat.session` and `chat.step`, the session mode and reasons, the errors), and the ledger design in SDD-015 and SDD-005 (an entry without a job, additive, with the migration). Verify: `task lint:md` and `go run ./internal/tools/threatcheck` exit 0 and `go test ./internal/tools/surfacebudget/`.
- [x] 3. Extend `core/chat/` (the mode, the connection and model binding, the step and time budgets, the read classification of tools, the plain failure reasons) with table tests. Verify: `go test ./core/chat/...`.
- [x] 4. The ledger and the session budget: the additive migration (from 20261128200000) with a test over existing rows, the approval kind of the session, the reservation and settlement of a step, two turns that cannot overspend one budget. Verify: `go test ./core/approval/... ./service/... -run "Ledger|Budget|Migration"`.
- [ ] 5. (done for OpenRouter, Anthropic and OpenAI; the Google text capability is not: the pages read, again on 2026-11-29, do not confirm the whole exchange (the JSON Schema keywords it accepts in a tool, the count and billing of the tool-use tokens, the limits of the tools together) and name `generateContent` as the legacy track, so no adapter code was written, SDD-016 section 13.5) The text adapters with a tool-calling step: OpenAI by API key, OpenRouter, Anthropic and the new Google text capability by API key, each after reading the official page, with fixtures labelled as built from the documented format. Verify: `go test ./service/providers/...` with no network.
- [x] 6. `service/agenthost/provider.go` (the runner),, the chat operations (the profile, the start, the confirmation, the switch), local mode only, the refusal of a ChatGPT connection, the Windows shim fix for the local agents. Verify: `go test ./service/agenthost/... ./service/... -run "Chat|Agent"`.
- [ ] 7. (done: the provider chat first, the local agents collapsed, the budget, the plain reasons, and the card "Use in chat" of the Connections page, which lists what the service offers (`chat_connections`), says why it refuses the rest (`chat_refused`), and opens the setup with the connection the person picked, without starting, saving or reading anything; not done: the FigCraft frames, which a designer draws) The screen: `ProfileSetup.tsx`, `ChatDock.tsx`, the agent section of `Connections/Index.tsx`, strings in both languages. Verify: `cd web && bun run typecheck && bun run check:thin-client && bun run check:i18n && bunx vitest run resources/js/dashboard/chat/ resources/js/pages/Connections/`.
- [ ] 8. (done: T-200 to T-207 with their tests, and the Playwright specs `provider-chat.spec.ts` (the card, the setup with its budget and approval, a read call, a call that waits for the person allowed once and refused, the budget, the cancel, a plain reason, a network server, both themes and languages, a phone, the keyboard, axe, and no key in the page or the traffic of the browser) and a case of `provider-sign-in.spec.ts` for the ChatGPT sign-in, all against fake providers; not done: the full acceptance run of `task test` and of `go test -run TestSecurity_ ./...` over the whole repository, which the orchestrator runs on the final line) The security tests (every `P54` threat as a `T-` row from T-200 with its test), the Playwright specs against fake providers, and the acceptance run. Verify: `task lint`, `task test`, `task test:web`, `go test -run TestSecurity_ ./...`, and the Playwright chat specs.

## Test strategy

- Unit tests: `core/chat` modes, limits, the read classification, the reasons.
- Contract tests with no network: a fake server per wire format built from the documented format, multi-step tool execution, ledger entries, cancellation, restart in mid-turn.
- Security tests: the runner cannot call `admin` operations, cannot approve its own request, cannot cross a project (`E_FORBIDDEN`), never leaks a token into an event, transcript, export, error or log, and a refused, forged or mismatched tool call never runs.
- End to end (Playwright, Chromium, fake providers): connect with a key, send a prompt, the agent calls a tool, the person confirms, the panel streams the progress and the final answer.

## Acceptance criteria

1. The setup shows the sign-in first and the API key second; no binary path input is shown unless the person expands "Local CLI agent (advanced)".
2. A connected provider makes the agent ready to chat; its tools run under the project-bound token, calls that are not reads wait for the person, costly generations and publications wait in Approvals, ceilings and the session budget are enforced, and the person can cancel.
3. No forbidden subscription login is offered; Sign in with ChatGPT is refused for a provider session by the service and not offered by the UI; every credential stays in the vault; a network server refuses a provider session.
4. Local ACP agents on Windows resolve `.exe` and `.cmd` shims, and report plain-language reasons when not installed or not signed in.
5. `task lint`, `task test`, `task test:web`, `go test -run TestSecurity_ ./...`, `cd web && bun run typecheck && bun run check:thin-client && bun run check:i18n`, and the Playwright chat specs pass.

## Risks and mitigation

- **A loop owned by Stuarty** (ADR-0037 item 3, amended): the runner has no tool of its own, no private channel, and the bounds are constants.
- **Runaway spend**: the step cap, the time cap, the pre-request estimate against the ceilings and the budget.
- **A provider changes its tool format**: one adapter per provider, contract tests on the documented format, and a provider can be left out alone.
- **Nothing here was tried against a real provider**: no account, key or call was made; the hand-off says so.

## Size

L

## Hand-off for review

The commits of `epic/107-oauth-first-agent-connections` against `fix/integrate-118`, each criterion done or not, the commands run, the frames of the FigCraft file reported as not done, what was never tested against a real provider, and screenshots of the screen.
