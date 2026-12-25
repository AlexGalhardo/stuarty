# SDD-017: The hosted agent chat

- Status: Draft (2026-11-19). Written by epic 14; the code follows in the same epic.
- Depends on: ADR-0037 (Stuarty hosts the user's agent over the Agent Client Protocol), ADR-0036 (the user's own access), ADR-0032 (approval), ADR-0020 (untrusted text), ADR-0033 (no credential leaves the vault), SDD-000 (names), SDD-003 (surfaces and the MCP server), SDD-005 (persistence), SDD-007 (threats T-70 to T-74, scopes, process policy, untrusted text), SDD-015 (the approval queue)
- Implements: PRD-004 RF-313, RF-380, RF-381, RF-382, RF-383 (the context part is the briefing and Memory the agent reads through its tools, section 6.3), RF-360 (the local agent as a way to connect)
- Implemented by epic 107: section 14 (provider sessions) under ADR-0054 (accepted 2026-11-28, D-164); sections 1 to 13 describe the local agent.
- Owner area: `core/chat/`, `service/agenthost/`, the chat operations in `service/`, the controllers, the stream and the read commands in `web/app/`, the panel in `web/resources/js/dashboard/chat/`

## Contents

1. Overview
2. The protocol and the version
3. Agent profiles
4. The process
5. Sessions and their states
6. What the agent receives
7. Permission requests
8. Streaming
9. Transcripts and storage
10. Service operations, scopes and surfaces
11. Errors and limits
12. Network deployments
13. Tests
14. Provider sessions (ADR-0054, implemented)

## 1. Overview

A creator talks to the agent they already use (Claude Code, Codex, OpenCode or another that speaks the Agent Client Protocol) in a panel of the right dock that is always one click away, and watches the agent work on the open project. The agent is a **separate program the user installed**, with the login the user gave it. Stuarty starts it as a child process, speaks to it over its standard streams, and gives it the address of Stuarty's own MCP server with a token for the open project. Four rules carry the design:

1. **Stuarty has no agent loop.** It sends the person's text to the agent and shows what comes back. It chooses no tool, runs no tool on a model's behalf and calls no model (ADR-0037 item 3).
2. **The agent acts through the public surfaces.** Every edit goes through the MCP server, so it is an operation with the agent as its actor, undoable, and bound by the approval queue (ADR-0037 item 2, ADR-0032). The chat has no private channel to the command core.
3. **A person drives the chat.** Starting a session, sending, answering a permission request, cancelling, deleting and writing a profile need a person in a browser session (`Caller.Browser`). The local token, a key and an agent surface are refused, so a hosted agent cannot start another agent, answer its own permission request or write the command of its own profile (section 10).
4. **What the agent writes is untrusted text.** It is stored and sent as strings, shown as text nodes, never as HTML, with links shown in full (SDD-007 section 8).

Stuarty never bundles, downloads, installs, updates, renames or signs in to an agent. It never reads the agent's credentials and never offers an Anthropic subscription login (D-059): the user signs in inside the agent, as always. The names of vendors and agents appear only as plain text.

The rules of a session, of a permission request and of a transcript are in `core/chat/` as pure functions. `service/agenthost/` holds the process, the protocol client and the sessions behind small interfaces (a store, a token issuer, an event sink). The operations are methods of `service.Service`, in the domain `workspace` (SDD-000 section 1.1).

## 2. The protocol and the version

The client speaks **Agent Client Protocol, protocol version 1** (JSON-RPC 2.0, one message per line over the standard streams of the child, UTF-8, no embedded newline). The version is the constant `agenthost.ProtocolVersion`; the client is one package so that a change of the protocol is a change of one place. The client is written against the published specification, with no library.

Messages the client sends:

| Method | When | Fields used |
| --- | --- | --- |
| `initialize` | right after the start | `protocolVersion`, `clientCapabilities` (**empty**: no `fs`, no `terminal`; the agent uses its own tools and Stuarty's MCP tools), `clientInfo` (`name` `stuarty`, `version`) |
| `session/new` | after `initialize` | `cwd` (section 4), `mcpServers` (section 6) |
| `session/prompt` | one per turn | `sessionId`, `prompt` (one `text` block) |
| `session/cancel` | the person cancels, or a limit ends the turn | `sessionId`; the client answers every pending permission request with the outcome `cancelled` |

Messages the client receives and uses:

| Method | Handling |
| --- | --- |
| `session/update` | `agent_message_chunk`, `agent_thought_chunk`, `tool_call`, `tool_call_update` and `plan` are turned into transcript events (section 8). Any other `sessionUpdate` is ignored, not an error: the protocol grows |
| `session/request_permission` | becomes a permission request (section 7); the reply is sent when a person answers, or `cancelled` |
| any other request from the agent (`fs/*`, `terminal/*`) | answered at once with the JSON-RPC error `-32601` (method not found): Stuarty offered no such capability |

The response of `initialize` is checked: `protocolVersion` must be 1 (otherwise the start fails with `E_AGENT_UNAVAILABLE`, `details.reason` `protocol_version`), and `agentCapabilities.mcpCapabilities.http` must be true, because the MCP server is reached over HTTP with a header (section 6; otherwise `details.reason` `no_http_mcp`). An agent that answers `session/new` with an authentication error (`-32000`, or a non-empty `authMethods` it insists on) makes the start fail with `details.reason` `sign_in_required`, and the panel says to sign in inside the agent first. A line longer than 1 MiB, a message that is not JSON-RPC, or a response to a request that was never made ends the session (reason `protocol`). The first response to a request that Stuarty stopped waiting for is late, not wrong: it is dropped and the session goes on (the last 256 such requests are remembered).

## 3. Agent profiles

A **profile** is what makes a program a chat agent: a name, an executable and its arguments. It is arbitrary code execution by design (ADR-0037 item 6, SDD-007 T-70), so:

- It is written only by a person in a browser session with the `admin` scope: `AgentProfileSet` and `AgentProfileRemove` answer `E_PRIVILEGED_SESSION` to everyone else (the local token, every key, MCP, the CLI). A profile is never read from a project file, a bundle, a template, a skill or an import.
- `name` is `[a-z0-9][a-z0-9-]{0,31}`. `command` is one executable: an absolute path, or a bare name that is resolved **when the profile is written** with the operating system's search (`exec.LookPath`), and the absolute path found is what is stored and shown. A relative path with a separator is refused. The file must exist and be a regular file. At most 1024 characters, no control character. `args` is at most 32 strings of at most 512 characters, no control character, no NUL. There is no shell: the program and its arguments are passed as an array, never joined (SDD-007 section 6.1).
- A profile has no environment and no working directory of its own: the environment is section 4's, the working directory is the session's.
- The UI shows the **full command** (path and arguments) of a profile before it is saved and wherever it is listed.
- A workspace holds at most 16 profiles.

Stuarty ships **suggestions**, not profiles: a fixed list in `core/chat` of known agents with the executable names a person would look for and the arguments that put the agent in ACP mode, plus a sentence on how the user installs it. `AgentProfileList` marks which suggestion's executable was found on this machine's search path, so the panel can offer to create the profile with the full command shown. A suggestion is text; nothing is downloaded or run to build it.

```text
agent_profiles(name PRIMARY KEY, command, args_json, created_by, created_ms, updated_ms)
```

## 4. The process

`service/agenthost` starts the profile's program with `os/exec` as one child per session, under the process policy of SDD-007 section 6.1 (no shell, an argument array, no user text in it):

- **Working directory**: `<workspace>/chat/<project id>/`, created with mode 0700. It is inside the workspace and holds nothing of the user's; the agent's own file permissions are its own (ADR-0037, negative consequences).
- **Environment**: built from an allowlist of what a program needs to find its own configuration and sign-in: `PATH`, `HOME`, `USERPROFILE`, `APPDATA`, `LOCALAPPDATA`, `SYSTEMROOT`, `COMSPEC`, `PATHEXT`, `TEMP`, `TMP`, `TMPDIR`, `LANG`, `LC_*`, `XDG_*`, `USER`, `USERNAME`, `LOGNAME`, `SHELL`, `TERM`, `HOMEDRIVE`, `HOMEPATH`, `PROGRAMDATA`, `PROGRAMFILES`, `PROGRAMFILES(X86)`, `ALLUSERSPROFILE`, `SYSTEMDRIVE`, `WINDIR`. Nothing else is passed: no `STUARTY_*` variable, no `APP_KEY`, no master key, no local token, no cloud or provider key of the server's environment. The MCP token goes to the agent in the protocol message of section 6, never in the environment. An agent that needs an API key in its environment is outside this version (the user signs in inside the agent).
- **Streams**: standard input and output are the protocol; standard error is drained into a ring of 8 KiB that is used only for the diagnostic of a failed start (never shown as chat text, never logged above debug).
- **One process tree per session**: on Unix the child leads its own process group and the whole group is killed; on Windows the child is placed in a job object that kills every member when closed. The child is created suspended, put in the job and only then let run, so a program that starts a child of its own as its first act leaves nothing outside the job (test: `TestSecurity_T73_ChildOfTheFirstInstantEndsWithTheSession`). When a step fails, or another program suspends, resumes or ends the child before Stuarty lets it run, Stuarty kills the child, closes its handles and pipes, and the session gets the error of a failed start (test: `TestProcessStartFailureOfTheJobEndsTheChild`). Two cases are residual risks of SDD-007 section 14: a program that resumes the child before it is in the job, and Stuarty itself ending at that moment. Ending a session closes the child's standard input, waits 3 seconds, then kills the tree.
- **Time limits**: the start (the child launched, `initialize` and `session/new` answered) 30 seconds; a turn 15 minutes (the client sends `session/cancel`, waits 5 seconds for the turn to end, then kills the tree and ends the session, reason `timeout`); a permission request that no person answers for 10 minutes is answered `cancelled`; a session with no turn for 30 minutes ends (reason `idle`); a session lives at most 8 hours.
- **Flood limits**: a line of at most 1 MiB; at most 5000 transcript events per session and at most 50000 characters per event (the rest is cut and marked); more than 200 events per second for 5 seconds ends the session (reason `flood`); at most 100 permission requests wait for a person at once (one more is answered `cancelled` at once; the answered ones do not count); at most 128 requests of the agent wait for their answer at once (one more ends the session, reason `protocol`), so an agent that floods requests and stops reading cannot grow the server without end.
- **A session ended while it starts** (a second start in its project, a delete, the shutdown) never launches its child, or has it killed by the end: the child is started under the lock the end takes first, and a token issued for it is revoked before it is handed out.
- **Shutdown**: closing the server ends every session, kills every tree, and returns only when no child of Stuarty is left (test: `TestProcessShutdownLeavesNoChild`). A crashed server does not leave the child behind on Windows once the child is in its job object, which ends it with the last handle; on Unix the child reads the end of its input and exits by itself (a program that ignores it stays, which is a residual risk of SDD-007 section 14), and the next start marks the session `ended` with reason `shutdown`.
- **Concurrency**: at most 4 live sessions per workspace and one per project. Starting a session in a project that has one ends the old one first.

## 5. Sessions and their states

A session is one conversation of one project with one profile; its id is `cht_` and 10 characters (SDD-000 section 2). States (`core/chat`):

| State | Meaning | Leaves by |
| --- | --- | --- |
| `starting` | the child is launched and the protocol is being opened | the start succeeds (`idle`), or fails (`ended`) |
| `idle` | the agent waits for a message | a message (`running`), an end (`ended`) |
| `running` | a turn is in progress | the turn ends (`idle`), a permission request arrives (`awaiting_permission`), a cancel (`idle` after the agent confirms, or `ended` when it does not), an end |
| `awaiting_permission` | the agent asked before a tool call and waits | an answer (`running`), a cancel, an end |
| `ended` | the process is gone; the transcript stays; `end_reason` is one of `user`, `exited`, `protocol`, `timeout`, `idle`, `flood`, `shutdown`, `start_failed`, `locked` | nothing |

**The lock ends the sessions** (ADR-0052, SDD-007 section 3.9 item 4). When the studio locks (Logout or the idle lock) every live session ends with the reason `locked`: the account runs the end of the sessions before it wipes the keys (`Manager.BeforeLock`), so the transcript, which is sealed, is written while the key is still in memory, the process tree is stopped and the token revoked. A session is never left alive with every tool answering `E_LOCKED`; the person starts a new one after signing in.

A message sent while the state is not `idle` is `E_INVALID_STATE` with `details.reason` `busy` (or `ended`). The transitions are one pure function, `chat.Next`, with a table test.

## 6. What the agent receives

### 6.1 The MCP server

`session/new` carries one MCP server entry of type `http`: the `url` of Stuarty's own MCP endpoint (`<origin>/mcp`, SDD-003 section 4.5) and one header `Authorization: Bearer <token>`. The token is the **session token**:

- Issued when the session starts by an in-memory registry (`auth.AgentTokens`); it is never stored, never logged and never returned by any operation. The secret has the form `stc_` and 43 characters of base64url (256 bits), compared by its SHA-256.
- It is **bound to the project** of the session: the caller it yields has `ProjectID` set, so every operation that resolves a project other than that one answers `E_FORBIDDEN`, and the project list shows only that project (SDD-007 section 5.2, T-06 and T-72).
- Its scopes are `read`, `edit`, `media` and `render`: never `admin`. It cannot create a key, a connection, a rule or a profile, and cannot empty the trash.
- Its actor is `local:chat-<10 characters of the session id>` in local mode and `key:<session id>` in network mode, so an edit shows in the operation log with the agent as the actor (RF-381), and undo and redo are scoped to it.
- Its owner is the person who started the session (network mode: `OwnerUserID`), so the visibility rules of users hold.
- It dies when the session ends, when the server stops, or after 8 hours.
- If the agent writes the token in a message, a tool call or a permission request, the transcript and the stream show `[token]` in its place: the recorder replaces the secret of the session in everything the agent wrote (message chunks, tool calls, permission requests and their options, the error or stop reason that ends a turn, the diagnostic of a failed start), so a transcript never holds one. A secret split across chunks is caught too: the growing text is scrubbed whole, and the stream holds back a tail that could be the start of a secret until the next chunk or the end of the message shows it is not one.
- It is accepted by `POST /mcp` and by the other HTTP routes for the project it is bound to, behind the same guard (peer, Host, Origin) as any credential. It is **refused for the operations of a person** (section 10) whatever its scopes.

The approval queue applies as to any agent: a publication or a costly generation the agent starts waits for a person in the Approvals page, never in the chat (section 7). The session token is not a way around ADR-0032.

### 6.2 The first message

The first `session/prompt` of a session carries two text blocks: a fixed sentence, then the person's message. The sentence names the project (its id, and its name as a quoted string) and tells the agent to read the project's briefing and the relevant Memory with its tools (`project_get`, `library`). Nothing is sent before the person writes: opening the panel starts no turn and costs the user no usage. Stuarty does not paste the briefing or the notes into the prompt: the agent reads them as data through the MCP server, which delimits them as untrusted text (SDD-007 section 8). That is how RF-383 is met without the user pasting anything.

## 7. Permission requests

The agent asks before a tool call that the protocol marks as needing consent (`session/request_permission`). It is the agent's own consent model, shown to the person; it is **not** Stuarty's approval queue:

- The request becomes the transcript event `permission_request` with a request id (`cpr_` and 10 characters), the tool call's title and kind as text, and the options the agent offered (`optionId`, `name`, `kind`).
- A person may answer `allow` or `reject`, or cancel. `allow` selects the option of kind `allow_once`; `reject` the one of kind `reject_once`. **A standing choice (`allow_always`, `reject_always`) is never selected for the person**: a permission that outlives the call is a rule, and rules are written in the Approvals page (SDD-015). If the agent offered no `allow_once`, `allow` is refused (`E_VALIDATION`, `details.reason` `no_one_time_option`); if it offered no `reject_once`, `reject` is sent as the outcome `cancelled`. The function is `chat.PickOption`.
- A request is answered once: a second answer is `E_INVALID_STATE`. A request of a session that ended is dead.
- **Approving a publication or a costly generation never happens here.** Every permission prompt of the panel carries the fixed sentence "Publications and costly generations are decided in Approvals, not here" with a link to the page; the chat answers only the agent's consent to run the call, and a call that needs approval then waits in the queue. The chat has no operation that decides an approval request.

## 8. Streaming

Everything the agent does reaches the panel as **events** over Server-Sent Events, `GET /chat/sessions/{id}/events` (read scope, the same guard and the same revalidation of authorization as the project stream, SDD-006). An event is a JSON object:

| Field | Meaning |
| --- | --- |
| `seq` | the number of the event in the session, from 1, increasing |
| `kind` | `user_message`, `agent_message`, `agent_thought`, `tool_call`, `permission_request`, `permission_answer`, `plan`, `notice`, `state`, `skill_loaded` (section 8.1) |
| `at` | the time, RFC 3339 UTC |
| `text` | the text, at most 50000 characters; never markup (the client shows text nodes) |
| `append` | true when `text` continues the event with the same `seq` (a chunk of a message the stream is still writing) |
| `tool` | for `tool_call`: `tool_call_id`, `title`, `tool_kind`, `action` (the `action` member of the arguments the agent sent, at most 32 characters, when it sent one), `status` (`pending`, `in_progress`, `completed`, `failed`) and `output` (the text blocks of its content, joined and clipped) |
| `skill` | for `skill_loaded`: `name` and `hash` (the content hash of the skill as it was read, SDD-018 section 7) |
| `permission` | for `permission_request` and `permission_answer`: `request_id`, `options`, `answer` |
| `state` | for `state`: the session state and `end_reason` |

The SSE frame's `id` is `seq`, so a client that reconnects with `Last-Event-ID` is sent what it missed: the stream first replays the stored events from that number (the event the id names is sent again, whole, because a message that was still growing when the connection dropped is one event), then follows the live ones; the snapshot and the subscription are taken together so no event falls between. Chunks of one message are one event whose text grows: the live stream sends each chunk with `append` true, the store keeps the whole text. A heartbeat keeps the connection alive; an unauthorized caller is ended at the next revalidation. At most 8 chat streams per credential.

**The project of the panel (VV-427).** The panel talks about one project: the one in the address, else the one the person picked last, else the first of the list. The layout outlives a page, so the id it holds can be of a project that was deleted (the trash was emptied) after it was read. A read of the sessions of a project that answers `E_NOT_FOUND` therefore reads the list of projects again and moves the panel to one that exists (the picked one, else the first), with no error on the screen; a project the list does not hold yet (the agent made it) makes the panel read the list again, and the select always names the project the panel talks about. The panel is also drawn over the video editor, from the Open chat button of its scene bar (SDD-012 section 23.4).

Agent text is never interpreted by Stuarty: no HTML, no Markdown rendering, no link made clickable from it. The panel shows a URL as text in full, with the host visible (T-71).

### 7.1 What a permission says about the call (epic 77)

The protocol gives the host the title and the kind of the tool call and, in `toolCall.rawInput`, the input the agent is about to send. The notification center shows a permission beside the approvals (SDD-015 section 4.1), so the host keeps a little more than the title, under a rule that a hostile input cannot bend:

- **Only for a tool of Stuarty's own MCP server**, recognised as in section 8.1 (`chat.StuartyToolName`). Any other tool keeps its title and kind, and its item and destination read "Not reported".
- **Only an allowlist of members of the input**, read as strings: `project_id`, `timeline_id` and `image_id` (the project or image), `item_id`, `asset_id` and `name` (the item), and the operation names, which are `action` and, for `edit`, the `op` of each of the first 8 operations. Every other member, nested object, number and array is dropped without being read. Each kept value is cleaned like all agent text (`chat.CleanText`), clipped to 128 characters, scrubbed of the session secrets by the recorder, and stored as `permission.detail` (`project`, `item`, `operations`). A value that is not a plain string is dropped; the arguments of an operation (`args`) are never kept.
- The detail is text from the agent: it is shown as text, it grants nothing, and no decision reads it. `ChatAnswerPermission` is unchanged. Whether a tool is Stuarty's is read from the title the agent gave the call, as in section 8.1, so an agent can give any call the title of an edit: the item and the destination then say what the agent claims, and the screen marks them as reported by the agent.
- **Undo is never taken from the agent** (author decision D-140, under D-139). A permission is asked before the call runs, and the tool is known only by the title the agent gave it, so Stuarty cannot prove what the call will do; every permission row says `undo: not_verified` ("Not verified"), never "Can be undone", whatever tool and operations the agent names. The session token's MCP connection to Stuarty does not change this: it shows a call only after the person answered, so it proves nothing about the request that waits.
- The host also keeps, per request, the skill the session had read when it was asked (`chat.Reduce`), the time it was asked and, once answered, the answer and its time. They live in memory with the session and are what `InboxList` reads through `Host.Permissions`; a request leaves the list when its session ends.

### 8.1 Activity: the skill and the tool (epic 76)

The scene bar and the panel tell what the agent is doing from one read model, `chat.Reduce` in `core/chat`, which reads the events of a session and nothing else. `ChatActivityGet` returns it.

The card of a permission request that waits (epic 83) shows the same fields as the scene bar: the agent, the skill and its state, and the tool with its plain description, all from the same session state, so answering in the card, in the bar or in the notification center answers the one request. It offers Allow once, Reject and Cancel, never a standing choice. When a session is empty, the panel offers starter sentences that only fill the composer, chosen by the kind of the project the service reports: a text-only project gets sentences about text (D-134).

**A skill is observed, never presumed.** When a request authenticated by the session token of a session reads a skill with `SkillGet` (the tool `library`, action `get`, kind `skill`, or the same read over HTTP), the service asks the host to record an event `skill_loaded` in that session, with the name and the content hash of the skill as it was read. The caller carries the session id the token is bound to (`Caller.ChatSessionID`, set only by the authentication of a session token). A read by a person in the browser, by the local token or by a key records nothing, and so does a read that fails; a session that is not live records nothing. Two reads in a row of the same name and hash are one event. The event grants no permission and says only that the text was read: Stuarty cannot prove that the agent still follows it, and skills inside the user's own agent are invisible to it.

**The result.**

| Member | Meaning |
| --- | --- |
| `session_id` | the session |
| `state` | the state of the session (section 5) |
| `skill` | `{name, state}`. `state` is `loaded` when the session read at least one skill (the name is the last one read), `available` when none was read and a reviewed skill exists in the library, `none` otherwise (the name is empty). The wording of the UI is "loaded in this session", never "in use" |
| `skills_loaded` | `[{name, hash, at}]`, one per skill, in the order of the last read, the last being the current one |
| `tool` | `null` before the first tool call, else `{title, technical_name, action, description_key, status, from_agent}` of the last `tool_call` event |
| `updated_at` | the time of the last event that changed one of the members above |
| `untrusted_notice` | the notice of SDD-007 section 8: `title` and the skill names are text from the agent or from the library |

**The tool.** `technical_name` is the name of a tool of Stuarty's own MCP server read from the title the agent gave the call (`mcp__stuarty__library`, `stuarty/library`, `stuarty:library`, `stuarty.library`, `stuarty - library` or `stuarty library`, each only for a name in the catalogue of `core/chat`; a bare `library` may be the tool of another server and is not believed). When it is one, `description_key` is the message key of a plain description: the key of the tool and its `action` when the catalogue has one for the pair, else the key of the tool; `from_agent` is false. For any other call `technical_name` and `description_key` are empty and `from_agent` is true: the UI shows the title, marked as text from the agent. The recognition reads only the agent's title, so an agent can give the call of any tool the title of a tool of Stuarty: the description then explains what the agent claims, and it decides nothing. No permission, approval or answer of a person reads the activity (the permission request shows its own title, T-71), and the UI shows the title beside the description, as untrusted text, in both cases. The catalogue is `chat.ToolDescriptions`; a test fails when a tool of `web/app/mcp/definitions/`, or one of its actions, has no entry, and the messages are in both language files under `ui.agent_activity`.

**The stream.** `skill_loaded` travels over the event stream like any event, so the bar refreshes when one arrives. The activity is read on events, with no polling.

## 9. Transcripts and storage

Transcripts are stored **per project** in the database file of the workspace:

```text
chat_sessions(id PRIMARY KEY, project_id REFERENCES projects ON DELETE CASCADE, profile, actor_user,
              state, end_reason, title, created_ms, updated_ms, ended_ms, event_count)
chat_events(session_id REFERENCES chat_sessions ON DELETE CASCADE, seq, kind, at_ms, body_json,
            PRIMARY KEY (session_id, seq))
```

`body_json` is the event of section 8 without `seq`, `kind` and `at`. No credential is stored: the session token is never written, and no table holds an environment, a header or a command line other than the profile's command. A session left `starting`, `idle`, `running` or `awaiting_permission` by a server that died is marked `ended` with reason `shutdown` at the next start.

- `ChatTranscriptGet` returns the events (paged by `after`, at most 500) as JSON, or **the whole transcript as Markdown** (`format` `markdown`): a heading per session, then one block per event with the speaker and the time, every agent text inside a fenced code block whose fence is longer than any run of backticks in the text, so exported text cannot become headings, links or HTML when someone opens the file. The Markdown is built by `chat.RenderMarkdown`. A message the agent is still writing is read from the live session and added to the result; a read stores nothing, so it never cuts that message in two.
- `ChatSessionDelete` ends the session if it is live and deletes its rows. Trashing and emptying a project follows the project: the rows go with it (`ON DELETE CASCADE`).
- At most 200 sessions per project are kept; the oldest ended one is deleted when a new one starts.

## 10. Service operations, scopes and surfaces

All are in the domain `workspace`. A "person" is `Caller.Browser` (a browser session; in network mode a logged-in user). Names are in SDD-000 section 1.

| Operation | HTTP | Scope and caller |
| --- | --- | --- |
| `AgentProfileList` | `GET /agents/profiles` | `read`. The profiles with their full command, and the suggestions with whether each was found |
| `AgentProfileSet` | `PUT /agents/profiles/{name}` | `admin` and a person |
| `AgentProfileRemove` | `DELETE /agents/profiles/{name}` | `admin` and a person |
| `ChatSessionStart` | `POST /projects/{id}/chat/sessions` | `edit` and a person; the project check of SDD-007 section 5.2 |
| `ChatSend` | `POST /chat/sessions/{id}/messages` | `edit` and a person |
| `ChatCancel` | `POST /chat/sessions/{id}/cancel` | `edit` and a person; `end` true also ends the session |
| `ChatAnswerPermission` | `POST /chat/sessions/{id}/permissions/{request_id}` | `edit` and a person |
| `ChatSessionList` | `GET /projects/{id}/chat/sessions` | `read`; project check |
| `ChatSessionGet` | `GET /chat/sessions/{id}` | `read`; the project check of the session's project |
| `ChatTranscriptGet` | `GET /chat/sessions/{id}/transcript` | `read`; the project check of the session's project |
| `ChatActivityGet` | `GET /chat/sessions/{id}/activity` | `read`; the project check of the session's project (section 8.1) |
| `ChatSessionDelete` | `DELETE /chat/sessions/{id}` | `edit` and a person |
| `InboxList` | `GET /inbox` | `read`, not the session token of a hosted agent; the open permission requests of every live session the caller may see, with the approvals (SDD-015 section 4.1, section 7.1). It is a read: a request is answered by `ChatAnswerPermission` |
| the event stream | `GET /chat/sessions/{id}/events` | `read`; the project check |

- A caller that is not a person gets `E_PRIVILEGED_SESSION` before the scope is checked, so an agent learns one thing (as in SDD-015 section 4). The session token of section 6 is such a caller: a hosted agent cannot start, steer, cancel, answer or delete a chat, nor write a profile.
- A project-limited caller sees only the sessions of its project; a session of another project is `E_CHAT_NOT_FOUND`, the same answer as for an id that does not exist. In network mode a user sees only the sessions of projects they may see.
- **CLI**: the reads only, `agent:profiles`, `chat:sessions`, `chat:session`, `chat:transcript` (with `--format markdown`) and `chat:activity`. **MCP**: no tool. A hosted agent has no use for the chat of another agent, and a tool that reads a transcript would hand one agent's text to another as instructions (SDD-007 T-44's reasoning); the person reads transcripts in the panel and through the CLI. The writes have no CLI command: they are for a person.
- With the audit: starting, ending and deleting a session and writing or removing a profile are recorded in `audit` with the actor, the profile name and, for a profile, the full command. A transcript text is never copied into the audit.

## 11. Errors and limits

| Code | When | HTTP |
| --- | --- | --- |
| `E_AGENT_NOT_FOUND` | the profile does not exist (`ChatSessionStart`, `AgentProfileRemove`) | 404 |
| `E_CHAT_NOT_FOUND` | the session does not exist, or the caller may not see its project | 404 |
| `E_AGENT_UNAVAILABLE` | the agent could not be started or opened; `details.reason`: `not_found` (the executable is gone), `start_failed`, `exited`, `timeout`, `protocol`, `protocol_version`, `no_http_mcp`, `sign_in_required`, `limit` (the live-session limit) | 503 |
| `E_VALIDATION` | a name, a command, an argument or a text outside the rules (`details.reason` `profile_name`, `command`, `args`, `text_empty`, `text_too_long`, `answer`, `no_one_time_option`, `profile_limit`) | 400 |
| `E_INVALID_STATE` | a message while a turn runs or the session ended; a second answer; `details.reason` `busy`, `ended`, `answered` | 409 |
| `E_PRIVILEGED_SESSION`, `E_FORBIDDEN`, `E_UNAUTHORIZED` | SDD-000 section 8 | 403, 403, 401 |

The limits, all constants of the code (none is a variable): a message of the person at most 20000 characters; 16 profiles; 4 live sessions; one per project; 200 sessions kept per project; 5000 events per session; the times and floods of section 4.

## 12. Network deployments

The agent runs **where the server runs**: it is a child of the server process, with the server machine's executables and the server user's sign-in. Consequences:

- The panel is available only when a profile exists on that machine. With none, the panel says so, lists the suggestions with what was found on the server's search path, and, for an administrator in a browser session, offers to create a profile with the full command shown. A member who is not an administrator sees "ask the administrator to connect an agent".
- Writing a profile needs the `admin` scope and a logged-in browser session. In network mode that is an administrator; a member cannot write a command that will run on the server (T-70).
- The session token carries the starter's `OwnerUserID` and is bound to the project; a member's agent cannot reach another member's project (T-72).
- The MCP address given to the agent is the server's own address (`APP_URL`, section 6.1) so that the host and origin rules of network mode (SDD-007 section 4.3) accept it. When the agent runs on the same machine this is a loopback request through the proxy or the listener.
- Local mode: the address is `http://127.0.0.1:<port>/mcp`, the port the server listens on.

## 13. Tests

- `core/chat`: table tests of the state machine, the profile rules, the option picker, the clipping of text, the Markdown renderer (a text full of backticks, headings and HTML stays inside its fence).
- `service/agenthost`: the protocol client against a **fake agent** (`internal/tools/fakeagent`, a test-only command): `TestProtocol*`; the process supervisor: `TestProcess*` (start, cancel, time limits, a hanging agent, a flooding agent, an exiting agent, shutdown that leaves no child); the token: `TestScopedToken*` (a call for another project is refused; the token dies with the session).
- `service`: `TestChat_*` over a real store: the operations, the person rule, the project rule, the transcript, the Markdown export, the operation log with the agent as the actor and its undo.
- Activity (section 8.1): `core/chat` tables of event sequences for `chat.Reduce` and the tool catalogue; `service/agenthost` and `web/app/mcp` tests that a skill read by the token of a session records `skill_loaded` and a read by a person records nothing; `TestChatActivity*` over a real store with two members; the parity of HTTP and CLI.
- Security, one test per row of SDD-007 that this SDD adds: `TestSecurity_T70_*` to `TestSecurity_T74_*`.
- End to end: `web/e2e/specs/agent-chat.spec.ts` with the fake agent as the profile: open the panel from any section, start a session, see the messages arrive, answer a permission request, see the edit on the timeline, cancel, export the transcript.
- A run with a real agent installed is a manual check recorded in the hand-off, never a CI test, and never a paid call made by a test.

## 14. Provider sessions (ADR-0054, implemented)

**Status of this section.** Accepted with ADR-0054 (2026-11-28, D-164) and implemented by epic 107 (the notes of section 14.6 say where the code differs from the first proposal). Sections 1 to 13 describe the local agent and stay true for it; a provider session is the exception to section 1 rule 1 that ADR-0054 allows. Decisions of D-164 that bind this section: a provider session exists only in local mode, a server in network mode refuses it with `E_AGENT_UNAVAILABLE` (`details.reason` `local_only`); a connection made by Sign in with ChatGPT is refused (`details.reason` `sign_in_not_supported`); the limits are constants and the person may only lower the steps; and the server alone decides which calls need a confirmation (section 14.4).

### 14.1 Session modes

A session has a `mode`, fixed when it starts:

| `mode` | What runs | Credential |
| --- | --- | --- |
| `local_acp` | the child process of a profile, over ACP (sections 2 to 8) | the user's own, inside the agent |
| `oauth` | the runner of section 14.2, over a connection whose credential is a sign-in that a chat accepts: OpenRouter only (Sign in with ChatGPT is refused, D-164) | the vault, kind `oauth` |
| `api_key` | the same runner, over a connection whose credential is an API key | the vault, kind `api_key` |

The mode of a provider session is read from the credential kind of the connection at the start and does not change if the connection is signed in again or replaced; a connection that is removed, or that needs a sign-in, ends the turn (section 14.5). A provider profile names a `connection_id` and a `model` and has no `command` and no `args`; it is written under the rule of section 3 (a person, the `admin` scope), is validated against the connection (it exists, its kind is a provider with the capability `chat`, SDD-016 section 13) and counts toward the 16 profiles.

`ProviderList` tells the Connections page which connections may be used (`chat_connections`) and which may not, with the reason (`chat_refused`: `local_only`, `sign_in_not_supported`, `needs_sign_in` or `connection_missing`, the same `details.reason` a profile or a session over it gets), so the page shows the sentence of section 14.5 and decides nothing. In the card "Use in chat" of that page each connection that may be used has its own button, which opens the setup of the panel with that connection in the form, even when an agent is already connected. Opening it starts no session, approves no budget, saves nothing and calls no provider: the models, which are read from the provider, are read when the person asks for them. Once the agent is saved the panel shows the conversation, where the budget is set. Only a person may save an agent, so in any other session the buttons are disabled, with the reason.

### 14.2 The runner

The runner (`service/agenthost/provider.go`) drives one conversation:

1. It reads the tools with `tools/list` of Stuarty's own MCP endpoint, `<origin>/mcp`, with the session token of section 6.1 (never a constructed caller, never a call to the service in process), and offers the model exactly those tools in the provider's own format.
2. For each turn it sends the history and the person's message to the model of the connection through `connections.Manager.With` (SDD-016 section 13), reads the whole answer when the step ends, turns the text into `agent_message` events and each tool call into a `tool_call` event.
3. It runs a tool call only through `tools/call` of the same endpoint with the same token, so the guard, the scopes, the project binding, the operation log and the approval queue are those of any caller. A result is passed back to the model as a tool result; the text of a result is untrusted (SDD-007 section 8) and is never promoted to an instruction.
4. A call that the person must confirm (section 14.4) waits as a `permission_request` before it is run.
5. It stops when the model answers with no tool call, when a limit of section 14.3 is hit, or when the person cancels.

The runner has no tool of its own: no file, no shell, no browser, no web fetch, no URL taken from model output, and it reaches no host but the hosts of the one connection. The fixed first message of section 6.2 is sent as the first block of the first turn, so the model reads the briefing and the relevant Memory with its tools, as an ACP agent does.

The token, the credential of the connection and the session secrets are scrubbed from everything the model wrote and from every error, by the recorder of section 6.1. The provider key is never part of a prompt, a tool result or an event.

### 14.3 Limits

Constants of the code, like those of section 4; none is a variable (D-164 question 7: the person may only lower the steps of one session):

| Limit | Value | When it is hit |
| --- | --- | --- |
| tool steps per turn | 25 (a step is one model request that returns tool calls; the person may lower it for a session, never raise it) | the turn ends, reason `step_limit` |
| wall time of a turn | 15 minutes, as section 4 | the request in flight is cancelled and the turn ends, reason `time_limit` |
| a tool result sent to the model | 32 KiB, the rest cut and marked | the cut is marked in the result |
| history sent to the model | within the context of the model (the catalogue says, SDD-016 section 3; 128,000 tokens when it does not); the oldest tool results are replaced by a mark first, only in what is sent, and never those of the last step | when the history cannot fit even with no old result, the turn ends, reason `context_full` |
| model requests in flight | one per session | a message while a turn runs is `E_INVALID_STATE` `busy`, as section 5 |
| the cost of a request | estimated before, checked against the ceilings (SDD-015 section 6) and against what remains of the session budget | the turn ends, reason `cost_ceiling` or `budget_exhausted` |

The limits of section 4 about flood, idle time, the life of a session, 4 live sessions and one per project apply as they are. A provider session starts no process, so the limits of the process and of the start (30 seconds) are replaced by the time limit of the first request.

A cancel (`ChatCancel`) cancels the request in flight. A `tools/call` already in flight is left to finish or fail on the server, since an operation cannot be interrupted half way; no further call is made, and the turn ends when that call returns. Every call of the step that did not run still gets a result that says so, since a provider refuses a history with a call that has none. The session token is issued when the budget is approved and the session opens, so its 8 hours do not run while the person decides.

### 14.4 Events and consent

The events are those of section 8; the stream, the activity (section 8.1), the transcript and the Markdown export read a provider session as they read an ACP one. A provider session adds:

- `usage` (a new kind): after each model request, `step`, `input_tokens`, `output_tokens`, `cost` (`micros`, `currency`, with `micros` 0 for a plan) and `estimate`. It is text the product wrote, never from the body of a provider.
- `tool_call_id`, in a `tool_call`, its updates and its confirmation, is made by the runner from the step of the session and the place of the call in it (`step-3-call-2`), and holds nothing of the provider. The id of the provider goes only into the history, as it came, and two calls of a step with the same one make the answer unreadable (`model_unreadable`). So each call has its own event, confirmation and result whatever its id looks like, and a call, or a confirmation, whose event the transcript cannot hold does not run: the session ends (`flood`, section 4).
- The arguments have one form (`chat.CanonicalArguments`): the call is classified by it, the card reads it and the server receives it, so a member written twice is one value for all of them. A call does not run when its arguments are not a JSON object, or when a member of them, or of an operation of an edit, has a name that is not of `a` to `z`, `0` to `9` and `_`, since a decoder with no regard to case could read it as another member. The names inside a value are the creator's.
- `tool_call`: the `title` is the name the runner knows, not one the model chose, so `from_agent` of section 8.1 is false for a tool of Stuarty's server and the recognition of that section is exact.
- `permission_request` and `permission_answer`: for a call that is not a read. The options are fixed by Stuarty (`allow_once`, `reject_once`) and the card is the one of section 7, with the same sentence about Approvals. `undo` stays `not_verified` (section 7.1, D-140). A person may switch the session to "run edits without asking"; the switch is for one session, is recorded as a `notice`, never applies to a costly generation or a publication (they wait in Approvals regardless), and only a person's browser session can set it: the session token, a key and the model cannot.
- `notice`: every end of a turn by a limit, with its `reason` and the sentence of section 14.5.

Which calls are reads is decided **by the server**, in `core/chat`, by a catalogue keyed on the tool and its `action` (the table `chat.ToolDescriptions` keeps for section 8.1 is the model), checked against the operation catalogue and its scopes, with a test that fails for a tool or an action of `web/app/mcp/definitions/` that has no entry. A tool or an action with no entry is not a read, and so needs the confirmation. A title, a text or an argument from the model never decides it. A costly generation or a publication always goes through the approval queue, whatever the switch says.

### 14.5 Failure reasons, in plain language

Every end of a turn and every failed start carries a `reason`, and the panel shows the sentence, never a status code, the body of a provider or "it could not start". Start failures are `details.reason` of `E_AGENT_UNAVAILABLE` (section 11); the end of a turn is the `reason` of a `notice`.

| `reason` | Sentence the panel shows (the wording is the product's, in both languages) | What to do |
| --- | --- | --- |
| `connection_missing` | "This connection was removed, or its credential cannot be read. Connect it again." | connect it again, or choose another, on the Connections page |
| `needs_sign_in` | "Sign in to this account again." (`E_PROVIDER` `needs_sign_in`) | sign in again on the Connections page |
| `provider_auth` | "The provider refused the key." | replace the key |
| `rate_limited` | "The provider asked to wait." | wait and send again |
| `plan_limit` | "Your plan has no usage left for now." (the usage-limit codes of SDD-016 section 12.1) | wait, or use a key |
| `provider_unavailable` | "The provider did not answer." | try again |
| `model_no_tools` | "This model cannot use Stuarty's tools." | choose another model |
| `model_unreadable` | "The model answered in a way Stuarty could not read." | send again, or choose another model |
| `price_unknown` | "No price is known for this model." (`E_PRICE_UNKNOWN`) | set a price, or choose another model |
| `budget_pending` | "Waiting for you to approve this chat in Approvals." | open Approvals |
| `budget_exhausted` | "This chat used its approved budget." | approve a new budget |
| `cost_ceiling` | "A spending ceiling stopped this chat." (`E_COST_CEILING`) | the hint of that error |
| `provider_refused` | "The provider refused the request. Check the model and the credit of your account." (any refusal that is not about the tools, the key or the size; it does not end the session) | check the account, send again |
| `answer_cut` | "The answer reached its largest size and was cut." (an answer cut with tool calls runs none of them and the model is told) | send "continue" |
| `cancelled` | "The message was cancelled." (the cancel and the time limit come before the failure they cause in the request in flight) | send again |
| `step_limit` | "The agent used all its steps for this message." (25, or fewer when the person lowered them) | send "continue", or a new message |
| `time_limit` | "This message took longer than 15 minutes." | send again |
| `context_full` | "This conversation is too long for the model." | start a new chat |
| `locked` | as section 5 | sign in |

For a local agent the start reasons of section 11 get sentences in the same table, so that the panel never shows an opaque failure: `not_found` ("the agent is not installed or was moved"), `sign_in_required` ("sign in inside the agent first"), `protocol_version` and `no_http_mcp` ("this agent does not speak a version Stuarty can use"). The detection of the executables on Windows is part of epic 107 and changes section 3 only for the search (a `.cmd` or `.exe` shim is resolved as `exec.LookPath` does with `PATHEXT`), not the rule that the person sees the full command.

### 14.6 Operations

As built: no new operation, only members of the requests. `AgentProfileSet` takes `connection_id` and `model` in place of `command` and `args` for a provider profile (HTTP `PUT /agents/profiles/{name}`). `ChatSessionStart` takes `budget_micros` (0 is one unit of the currency of the price of the model) and `max_steps` (a lowering only), makes the approval request of the budget (SDD-015 section 12) and leaves the session `starting`, with the notice `budget_pending`, until it is decided; a rule that covers the kind opens it at once. `ChatSend` takes `edits_without_asking` (a person only). The `usage` event is a line of text the product wrote (step, tokens, cost, reserved), and a notice of a failure is the message key `ui.agent_failure.<reason>`, translated by the panel. The session view carries `mode`, `connection_id`, `model` and the budget with what is left of it. `ChatSend` and `ChatCancel` are as in section 10. The same rules hold: a person only, the session token is refused (section 10), and a hosted provider session cannot start, steer, cancel, answer or delete a chat, nor write a profile.

### 14.7 Tests

Contract tests with a fake provider server per wire format and no network (SDD-016 section 13.4); the runner against a fake MCP endpoint (`service/agenthost/provider_test.go`) and against the real one, with a model that names another project (`web/app/http/chat_provider*_test.go`); the limits of steps, time, cost, context and the transcript; a cancel before, during and between the calls; the permission flow with a call that is a read and one that is not; the reason of each status of a provider; and the security tests T-200 to T-207 of SDD-007. No test makes a paid call. The Playwright spec `web/e2e/specs/provider-chat.spec.ts` runs the real server and service against a fake provider on loopback that speaks the Chat Completions wire of OpenRouter (built from the documented format): opening the chat of one connection from the card of the Connections page (with and without an agent already connected, and with no read of its models until the person asks), the setup with its budget and its approval in Approvals, a call that reads, a call that changes the project and waits for the person (allowed once and refused), a budget that cannot pay for a step, a cancel in flight, a refused key in plain words, a server on a network, and the card and the setup in both languages and both themes, by keyboard and with axe, with a check that the browser sends the key only in the request that saves it, and that no answer, transcript or page holds it. A ChatGPT sign-in is covered in `provider-sign-in.spec.ts`. No real provider was called.
