# 132: Native desktop: Screen Recording, Agent Chat, Publishing, Connections and Settings

## Goal

Every remaining studio surface — Screen Recording + native Teleprompter, Hosted Agent & Provider Chat dock + Scene Bar, Approvals & Rules, Publishing Calendar + Day View, Skills/Prompts/Memory, Connections (AI/Social/Drive/Figma/MCPs), Webhooks, Local Models, API Keys and Settings — works natively inside the standalone Rust + Slint desktop app with zero browser.

## Context and related decisions

- Author decision D-175 (2026-12-02) and ADR-0055.
- ADR-0032 (approvals & no unintended egress), ADR-0033 (vault), ADR-0035, ADR-0036, ADR-0049 (`capture/` helper), ADR-0050 (`aihelper/` & local models), ADR-0051 (consent for capture), ADR-0054 (provider chat), SDD-014..SDD-025, SDD-027, epics 107, 109, 110, 117, 120–126.

## Scope

- `desktop/native/src/screens/record/`: native Record studio backed by `service.Recording*` and `capture/` (format selector from epic 125, standalone polish, Attach/Move to Project from epic 126) plus native always-on-top Slint Teleprompter window with `WDA_EXCLUDEFROMCAPTURE` on Windows.
- `desktop/native/src/screens/chat/`: Chat dock and bottom Scene Bar (hosted ACP agents + provider chat sessions, permission Allow/Deny, skill & tool slots, untrusted text framing).
- `desktop/native/src/screens/approvals/`: Unified inbox, Approvals queue, Auto-approval Rules (including epic 122 daily budget explanation) and Cost Ceilings.
- `desktop/native/src/screens/publish/`: Publishing Calendar (month/week/day view, double-click day, recurring slots, notes, quiet days, `.ics`), publication editor and AI disclosure.
- `desktop/native/src/screens/agent/`: Skills (curated + third-party provenance), Prompts and Memory screens.
- `desktop/native/src/screens/connect/`: Connections (AI providers with stored catalogue dates from epic 123 & host editing from epic 124, Social OAuth loopback callback only when the user clicks Connect, Google Drive, Figma, ArtCraft/OpenPencil/Custom MCP cards), Webhooks, Local Models (epic 121 consent/progress/error states) and API Keys (epic 120, one-time copy) + Settings.
- Updates to `docs/sdds/027-native-desktop-ui.md` and `docs/sdds/007-security-model.md`.

## Out of scope

- Adding new OAuth providers, new AI models, or changing vault/approval security rules.
- Final installers and Wails removal (epic 133).

## Dependencies

- Epics 128 and 129 (native shell/projects and native media/audio engine). Also consumes domain contracts from epics 110, 120–126.

## Technical design

1. **Zero-egress OAuth handling.** Normal desktop usage binds zero HTTP ports. Only during an explicit user-initiated OAuth flow (YouTube, Meta, X, TikTok, Drive, Figma, OpenRouter/ChatGPT), an ephemeral loopback callback listener opens on `127.0.0.1:0` for that flow only and closes immediately on callback, cancel or timeout, opening the user's system browser solely for the provider's consent URL (ADR-0032, ADR-0035).
2. **Native Teleprompter exclusion.** The teleprompter opens as a second Slint OS window with always-on-top and `SetWindowDisplayAffinity(WDA_EXCLUDEFROMCAPTURE)` on Windows so screen captures exclude it cleanly.
3. **Untrusted text everywhere.** External MCP tool descriptions, agent outputs, social comments and filenames render strictly as plain Slint text with explicit untrusted markers; credentials never appear in logs, state dumps or UI readbacks.

## Tasks

- [x] 1. Specify the recording, chat, approvals, publishing, connections, local models and settings native screens plus ephemeral OAuth callback security in `docs/sdds/027-native-desktop-ui.md` and `docs/sdds/007-security-model.md`. Verify: `task lint:md` and `go run ./internal/tools/threatcheck` exit 0.
- [x] 2. Implement the native Screen Recording studio (format picker, capture controls, polish, Attach/Move to Project) and native `WDA_EXCLUDEFROMCAPTURE` Teleprompter window. Verify: `cd desktop/native && cargo test screens::record` passes.
- [x] 3. Implement the Chat dock, Scene Bar, Skills, Prompts and Memory screens. Verify: `cd desktop/native && cargo test screens::chat && cargo test screens::agent` passes.
- [x] 4. Implement Approvals, Rules, Cost Ceilings and Publishing Calendar (month/week/day view, editor). Verify: `cd desktop/native && cargo test screens::approvals && cargo test screens::publish` passes.
- [x] 5. Implement Connections (AI/Social/Drive/Figma/MCPs with ephemeral OAuth listener), Webhooks, Local Models (consent-gated install), API Keys and Settings, then run all tests and security checks. Verify: every command of acceptance criterion 5 exits 0.

## Test strategy

- Slint headless tests against real `desktop/nativebridge/` with fake providers/connectors/capture helper/download server on loopback; zero real accounts or paid calls.
- Security tests proving zero downloads before Local Models consent, ephemeral OAuth callback listener closes immediately and accepts only matching state/PKCE, no credential returned, and approvals never bypassed.

## Acceptance criteria

1. Native Recording studio starts/stops fake capture, supports format selection, polish and Attach/Move to Project, and excludes the Windows teleprompter window from capture.
2. Native Chat dock & Scene Bar stream hosted/provider chat turns, enforce Allow/Deny confirmations and render untrusted text safely.
3. Approvals, Rules, Cost Ceilings and Publishing Calendar (including Day View) operate completely over `desktop/nativebridge/` with zero browser/HTTP.
4. Connections (AI/Social/Drive/Figma/MCPs), Local Models (0 requests before consent) and API Keys (secret shown once) pass all functional and security tests.
5. `cd desktop/native && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test && cargo deny check`, `go test ./desktop/nativebridge/...`, `go test -run TestSecurity_ ./...`, `task lint`, and `go run ./internal/tools/threatcheck` exit 0.

## Risks and mitigation

- **Large surface area in one epic.** Mitigation: if task 1 shows this exceeds one senior, split cleanly into 132a (Recording + Chat + Agent) and 132b (Approvals + Publishing + Connections + Settings) before writing code.
- **STOP** if any OAuth provider rejects dynamic loopback ports or requires weakening ADR-0032/ADR-0035.

## Size

L

## Hand-off for review

Commits, updated SDD-027/SDD-007, headless and security test outputs, ephemeral OAuth proof, Rust gate output, and what was not tested with real accounts.
