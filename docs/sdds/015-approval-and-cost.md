# SDD-015: The approval queue, rules and cost ceilings

- Status: Draft (2026-11-19). Written by epic 05; the code follows in the same epic.
- Depends on: ADR-0032 (publishing and costly generation wait for a person), ADR-0018 (jobs), ADR-0020 (a privileged browser session), ADR-0033, SDD-000 (names), SDD-005 (jobs and audit), SDD-006 (events), SDD-007 (threat model, scope matrix), SDD-014 (connections)
- Implements: PRD-002 RF-132, RF-135, RF-136; PRD-004 RF-362, RF-363, RF-364, RF-365
- Owner area: `core/approval/`, `service/approval/`, the approval operations and the job wiring in `service/`, the controllers and commands in `web/app/`, the approval queue and the rules screen in `web/resources/js/dashboard/approval/`

## Contents

1. Overview
2. The decision (`core/approval`)
3. The records and the tables
4. Service operations and who may call them
5. Jobs: the state `waiting_approval`
6. The cost ledger and the ceilings
7. Events
8. Errors
9. Audit
10. Surfaces
11. Tests
12. The budget of a provider chat session (ADR-0054, implemented)

## 1. Overview

An agent or a schedule can prepare a publication or a costly generation. It does not run: it becomes an item of the approval queue, with what will be sent, where, and the estimated cost. A person approves or rejects it, or a rule the person wrote approves it without asking. Spending is bounded by ceilings that no approval and no rule can raise (ADR-0032 items 3 to 5).

Four rules carry the design:

1. **The decision is pure and lives in `core/approval`.** `Decide` takes an action, the rules, the ceilings and what was spent today, and answers one of three outcomes. No adapter and no screen decides.
2. **A person decides, an agent never does.** `ApprovalDecide`, `ApprovalRuleSet`, `ApprovalRuleRemove` and `CostCeilingSet` need a privileged browser session (the `Caller.Browser` of SDD-007 section 5.3, the same notion that empties the trash). The local token, an API key and the agent surfaces are refused with `E_PRIVILEGED_SESSION`. The check is in the service, not in the adapters.
3. **A job that needs approval does not start.** It is created in the state `waiting_approval`, makes no outbound call and spends nothing until a person (or a rule) approves it.
4. **A ceiling is a hard stop.** An action whose estimate is over a ceiling is refused with an actionable error and records nothing. A person approving a request does not lift a ceiling: the person raises the ceiling first.

This epic builds the mechanism and proves it with a test job kind. Publishing (epics 18 and 20) and generation (epic 09) register their own kinds.

## 2. The decision (`core/approval`)

```go
type Money struct {
	Micros   int64  // millionths of the currency unit; 0 is no cost
	Currency string // three upper-case letters; required when Micros > 0
}

type Action struct {
	Kind       string // the job kind, for example "publish.upload", "publish.scheduled" or "text.generate" (a rule for any other kind is `E_VALIDATION` with the path `kind`, because it would never match: VV-307)
	Connection string // the destination connection id; empty when the action has none
	Project    string // the project id; empty when the action belongs to none
	Cost       Money  // the estimate
}

type Rule struct {
	ID, Kind, Connection, Project string // Connection and Project empty mean any
	Currency                      string
	PerItem, PerDay               *int64 // micros; nil means not set
	Enabled                       bool
}

type Ceiling struct {
	Project         string // empty is the workspace
	Currency        string
	PerItem, PerDay *int64 // micros; nil means not set
}

type Spent struct {
	Workspace int64            // spent today, in the currency of the action
	Project   int64            // spent today on the project of the action
	ByRule    map[string]int64 // spent today on the actions each rule covers
}

func Decide(a Action, rules []Rule, ceilings []Ceiling, spent Spent) Outcome
```

`Outcome` is `NeedsPerson`, `AutoApproved{RuleID}` or `Refused{Reason}`. The order of the checks is fixed:

1. **The action is valid**: a non-negative cost, a currency when the cost is above zero, a kind. Otherwise `Refused` with the reason `invalid`.
2. **The ceilings, first and always.** An action with a cost above zero is checked against every ceiling in its currency that applies to it: the workspace ceiling, and the ceiling of its project. A ceiling with `PerItem` refuses an estimate above it (reason `per_item`); a ceiling with `PerDay` refuses when `spent + estimate` is above it (reason `per_day`). The refusal names the scope (`workspace` or `project`), the limit, what is spent and the estimate. An action with no cost is never refused by a ceiling.
3. **The rules.** A rule matches when it is enabled and its kind equals the action's kind, and its connection and its project are empty or equal the action's. For an action with a cost above zero the rule must also have `PerItem` set, the same currency, an estimate within `PerItem`, and, when `PerDay` is set, `ByRule[rule] + estimate` within `PerDay`; a rule with no `PerItem` never approves a costly action, so a rule written for posts cannot approve a generation. When several rules match, the most specific wins (the one with a connection and a project, then one of the two, then neither); among equals the first in the order given, which is the order of creation. The outcome is `AutoApproved` with that rule's id.
4. Otherwise `NeedsPerson`.

A rule that is over its own ceiling does not match, so the action goes to a person: only a ceiling refuses.

## 3. The records and the tables

Identifiers (SDD-000 section 2): `apr_` for a request, `rul_` for a rule, `led_` for a ledger entry; each is the prefix, an underscore and 10 lower-case Crockford base32 characters.

**An approval request** (`approval_requests`):

| Field | Type | Rule |
| --- | --- | --- |
| `id` | string | `apr_...` |
| `actor` | string | who prepared the action (`key:`, `local:` or `user:`, SDD-000 section 3) |
| `owner_user_id` | string | network mode: the user whose session or key prepared it; empty in local mode |
| `kind` | string | the kind of the action |
| `summary` | string | what will be sent or generated, 1 to 500 characters of valid UTF-8. It is what a person reads before approving, so it must not be able to look like something else: every control character (Unicode category Cc, which holds the C1 controls) except a line feed, every format character (Cf: the bidirectional controls, the zero-width characters, the byte order mark, the tag characters), the line and paragraph separators and every character `service/untrusted` removes are refused. It is text a job kind or an agent wrote, so a surface that shows it to an agent delimits it as untrusted text (SDD-007 section 8). The `reason` of a rejection follows the same rule |
| `connection_id` | string or null | the destination; the request refuses to be approved once the connection is gone |
| `project_id` | string or null | |
| `job_id` | string or null | the job that waits; a request is made only for a job in this epic |
| `payload_ref` | string | what will be sent: `job:<id>` here; a later epic may name a draft or a document |
| `estimate` | `{micros, currency}` | the estimated cost; `micros` 0 for no cost |
| `state` | string | `pending`, `approved`, `rejected` or `expired` |
| `decided_by` | string or null | the actor of the person, or `rule:<id>` for an automatic approval |
| `rule_id` | string or null | the rule that approved it |
| `reason` | string | the note of the person when rejecting, at most 500 characters |
| `created_at`, `decided_at`, `expires_at` | time | RFC 3339, UTC. A pending request expires 7 days after it was made |

A request is `expired` when it is pending at `expires_at`; the service marks it when it lists or decides, rejects its job (`E_APPROVAL_EXPIRED` in the job error) and records the audit row. Only `pending` moves, and it moves once: the update is conditional on the state, so two people approving at the same time decide once.

**An approval rule** (`approval_rules`): `id`, `kind`, `connection_id` (empty means any), `project_id` (empty means any), `currency`, `per_item_micros`, `per_day_micros` (null when not set), `enabled`, `created_by`, `created_at`. At most 100 rules (`E_LIMIT_EXCEEDED`). `kind` is 1 to 80 characters of `[a-z0-9_.:-]`. A rule is created and changed only from a privileged session.

**The project of an action** is the production, whichever of its timelines the job is kept on: the request and the ledger entry carry the id of that timeline, and a rule or a ceiling is matched against the project that holds it, so a rule or a ceiling of a project covers every timeline of it and the spending of all of them counts together (VV-315). An id that names a project is that project, even when a timeline of another project carries the same id, so a limit never crosses to another owner, and the project of a timeline, which a key limited to one project is held to, is read by the same rule, so a row a forged bundle left behind never widens a key (VV-373). Such a row is no timeline of its holder in any read: it is not listed, opened, copied, exported, trashed or restored with the holder, and the jobs, files and keys kept under the id stay with the project the id names. Emptying the holder deletes the row alone, and while it exists the project it names takes a new id for its first timeline, and the files waiting for that timeline move to it. The id of a timeline is the project that holds it; any other id is its own. The match with a rule or a ceiling, the figure a ceiling counts and the lines of `CostSummary` all follow this one rule, and a failed read of it is an error, never the id as it came. A rule or a ceiling written with the id of a later timeline is refused with `E_VALIDATION` at `project_id`.

**Rows written before that refusal (VV-366, author decision D-132).** A ceiling or a rule stored with the id of a later timeline matches no action since the action is matched with its project. Migration `20261121184500_ceilings_to_project` moves each such **ceiling** to the project that owns the timeline (found in `project_items`, a timeline in the trash included). When the project already has a ceiling in the same currency, or several of its timelines do, the rows are folded field by field to the lowest limit (per item and per day; a null limit is no limit and never wins), so a limit is never raised. A row whose id names a project stays on that project, even when a timeline of another project carries the same id, so a ceiling never moves to another user. A row whose id matches no timeline of any project (an emptied project, an id that never existed) is left untouched: it matches no action, so it limits nothing, as before. The migration is one transaction: a failure leaves every ceiling where it was, and it runs whole at the next start. Its Down does nothing, since a folded row cannot be split back; the rows stay on the project, where they limit more, never less. **Rules are not migrated and not widened:** a rule stored with the id of a later timeline keeps not matching, so what it was meant to approve waits for a person; no stored row can auto-approve anything it did not before (`TestApprovalRule_StoredOnALaterTimelineNeverAutoApproves`).

**A ceiling** (`cost_ceilings`): `project_id` (empty is the workspace), `currency`, `per_item_micros`, `per_day_micros`, `updated_by`, `updated_at`; one row per project and currency. These are the workspace settings of ADR-0032 item 5. With no row there is no ceiling in that scope and currency: a fresh workspace spends nothing, because every costly action still waits for a person.

**A ledger entry** (`cost_ledger`): `id`, `request_id`, `job_id`, `connection_id`, `project_id`, `kind`, `currency`, `estimate_micros`, `actual_micros` (null until the job ends), `state` (`reserved`, `settled` or `released`), `day` (the UTC date of the reservation, `YYYY-MM-DD`), `created_at`, `settled_at`.

The real cost of a project by kind of job is `Store.SettledByKind(project)` (epic 99): the sum of `actual_micros` of the `settled` entries, by `kind` and `currency`, counting the entries of the timelines of the project for the project; a reservation is not in it. The project screens read it to show what each step cost (SDD-005 section 5.12.4); it is the only reader that groups by kind.

Migrations: `create_approval_tables` (the four tables above), and `jobs_waiting_approval`, which rebuilds `jobs` to allow the state `waiting_approval`, to drop the closed list of kinds (a kind registered by a feature epic must be storable; the service validates the kind) and to add `approval_id`. SQLite cannot change a `CHECK` in place, and nothing references `jobs`.

## 4. Service operations and who may call them

Eight operations on `service.Service`, in `service/approval_ops.go`:

| Operation | Scope | Caller | Result |
| --- | --- | --- | --- |
| `ApprovalList` | read | any | the requests, newest first, filtered by `state` (default `pending`), with a page cursor |
| `ApprovalGet` | read | any | one request; `E_APPROVAL_NOT_FOUND` for an unknown id |
| `ApprovalDecide` | read | a privileged browser session | the request decided. `decision` is `approve` or `reject`, with an optional `reason` |
| `ApprovalRuleList` | read | any | the rules, oldest first |
| `ApprovalRuleSet` | admin | a privileged browser session | the rule created (no `id`) or replaced (an `id`) |
| `ApprovalRuleRemove` | admin | a privileged browser session | the rule removed |
| `CostSummary` | read | any | the ceilings, what is spent today (workspace and per project) and the last 30 days per connection and per project |
| `CostCeilingSet` | admin | a privileged browser session | the ceiling set or, with both limits null, removed |

- **The privileged session.** `service.Scopes` lists `ApprovalDecide` as `read`, as it lists `KeyCreate`; the service then requires `Caller.Browser`. In local mode a browser session is privileged only when its launch code was issued with the desktop launcher secret (SDD-007 section 3.4 item 7), so the desktop app is and a session opened by `stuarty open` is not; the local bearer token never is, whatever label it sends. In network mode a logged-in session is. An API key is never privileged. In network mode the person must also hold the `admin` scope, or be the user the request belongs to (`owner_user_id`); the rule, ceiling and cost-setting operations need `admin`. A refusal for a caller that is not a privileged session is `E_PRIVILEGED_SESSION`, whose hint says to use the Approvals page of the app; a refusal for a missing scope is `E_FORBIDDEN`.
- **Visibility in network mode.** A caller without the `admin` scope lists and reads only the requests of their own user (`owner_user_id`); an administrator reads every request. In local mode every caller reads every request.
- **Visibility of costs and rules in network mode (VV-372).** `CostSummary` and `ApprovalRuleList` follow the same line. A caller without the `admin` scope reads the ceilings and the rules of the workspace (they name no project) and those of the projects of their own user, and the spending (`today` and `days`) of their own projects only: the line `workspace` adds up everyone's spending, so it is left out, and so is spending with no project. The `updated_by` of a ceiling and the `created_by` of a rule are empty for such a caller, since they name another user. An administrator reads every ceiling, rule and line with its author, and in local mode every caller does. A project is the production that holds the timeline (the paragraph on the project of an action), so a member reads the spending of a second timeline on the line of its project and never one of a project they do not own. A failed read of the owner is an error, not a shorter list.
- **A project-limited key** may list and read only the requests of its project, those of every timeline of it (a request carries the id of its timeline; SDD-003 §1.7 rule 4), and is refused `CostSummary`, the rules and every write (they name no project).
- **Decide approving.** The service checks, in this order: the request exists and is `pending` (`E_INVALID_STATE` otherwise); its connection still exists (`E_CONNECTION_NOT_FOUND`); the ceilings still allow it (section 6: `E_COST_CEILING`, the request stays `pending`). In one transaction it then marks the request `approved`, reserves the cost in the ledger, moves the job from `waiting_approval` to `queued` and enqueues it. Approving is not retried: a second approval of the same request is `E_INVALID_STATE`.
- **Decide rejecting.** The request becomes `rejected` with the reason, the job becomes `cancelled` (the job error is `E_CANCELLED` with the reason), and nothing is reserved.
- **No rule authorizes a capture (epic 64, ADR-0051 item 2).** The kinds of a screen capture (every name that starts with `capture` or `recording`, in any case: `capture`, `recording.start`, `recording:resume`, `RecordingStart`) are never covered by a rule: `ApprovalRuleSet` refuses such a kind with `E_VALIDATION` (path `kind`), and `Decide` ignores a rule of that kind that exists anyway. `RecordingStart` does not use the queue (SDD-025 section 19.3).
- **A rule never lowers a check.** A rule is evaluated when the action is submitted, in the same way as a person would see it, and a ceiling applies to it first (section 2).

### 4.1 The unified read of what waits for a person (epic 77, D-137)

A permission request of the hosted agent (SDD-017 section 7) and an approval request (this document) stay two flows with their own decisions. What a person sees is one list: `InboxList`, a **read** over both, with the pure rules in `core/inbox`. It has no write path: a row is decided where its source is decided, by `ChatAnswerPermission` for `chat` and by `ApprovalDecide` for `approval`, with the checks of each, and there is no decision endpoint, no "always allow" and no merged queue.

| Member of a row | Meaning |
| --- | --- |
| `id` | `chat:<request id>` or `approval:<request id>`: the source and the id the source gave it (`cpr_` and `apr_` ids never collide) |
| `source`, `source_id` | `chat` or `approval`, and the id in that source |
| `state` | `waiting`, `approved`, `rejected`, `expired` or `cancelled` (an answer of `cancel`, and a permission that timed out) |
| `agent` | who asks: the profile that runs the chat session, or the actor of the approval. Untrusted text |
| `skill` | the skill the session had read when the permission was asked (`chat.Reduce`, SDD-017 section 8.1); empty for an approval and when none was read |
| `tool` | the title of the tool call the agent gave (chat) or the kind of the job (approval). Untrusted text |
| `summary` | the summary of an approval; empty for a permission. Untrusted text |
| `action_key` | the message key of the plain description when the permission is for a tool of Stuarty's own MCP server (`chat.DescriptionKey`); empty otherwise, and then the UI says "Not reported" |
| `item`, `destination` | what the call acts on and where. For an approval, the connection id and the project id. For a permission, the fields the host kept (SDD-017 section 7.1) and the project of the session. Empty is "Not reported", never a guess |
| `cost` | the estimate of an approval (`micros`, `currency`); null for a permission, which has none |
| `undo` | one of three words, never presumed (author decision D-140, under D-139): `can` only when Stuarty can prove the action can be undone; `cannot` for an approval, which is a publication or a costly generation; `not_verified` for every permission of the chat. A permission names its tool only by the title the agent gave the call, and the call has not run when it is asked, so nothing Stuarty holds proves what it will do: an agent that titles a call `edit` and names commands of the editor is making a claim, and a claim never gives `can`. No source proves an action today, so no row says `can` |
| `project_id`, `session_id` | the project of the request when known, and the chat session that holds it (`chat` only: where the person answers) |
| `created_at`, `answered_at` | RFC 3339 UTC; `answered_at` is null while the row waits |

- **What is listed.** Every request that waits, newest first, then the 20 most recently answered, expired or cancelled. A chat request is known while its session is live and goes with the process, as the session does. An approval is listed from the queue as `ApprovalList` reads it.
- **Visibility.** Exactly the visibility of each source and nothing wider: a chat request follows the project check of its session (a project the caller may not see is as missing as in `ChatSessionList`, SDD-017 section 10), an approval follows section 4 (own user in network mode, every request for an administrator and in local mode, one project for a project-limited key). A member never sees a request of another member.
- **Callers.** Any caller with the `read` scope except the session token of a hosted agent, which gets `E_PRIVILEGED_SESSION`: the requests of other sessions are not for an agent. There is no MCP tool.
- **Surfaces.** `GET /inbox`, `inbox:list`, and the stream `GET /inbox/events`. The stream has one event name, `inbox.snapshot`, whose data is the result of `InboxList` for the caller: it is sent when the stream opens and again, whole, each time a request is added or settled and the caller's list changed. It counts as one stream of the process and of the key, is revalidated like the others, and tells a member only what that member's own read tells.
- **Untrusted text.** `agent`, `skill`, `tool`, `summary`, `item` and `destination` are text an agent wrote: strings, never markup, and the result carries the notice of SDD-007 section 8.

### 4.2 The approval item of the Approvals page (epic 82)

The Approvals page keeps its own queue (`GET /approvals` and its stream) and decides there, with `ApprovalDecide`; it does not read the unified list for the queue. Each request is drawn as an item, in a labelled list: what happens (the summary, as text), the item, where it goes, the cost, whether it can be undone, the tool (the kind of the job), the skill, the path to publication, who asked and when, then **Approve** and **Reject** at the same size, shown enabled only to a privileged person session (the service decides on every call).

- **Where each member comes from.** What, tool, cost, actor and time are the request's. The undo word and the skill are the `undo` and `skill` of the row of the same approval in `InboxList` (`source_id` is the request id), read once and again when the set of requests changes, never by a stream of its own. The item, the state and the path are the target of `GET /publications` whose `approval_id` is the request: its publication title and its state, drawn with the state badge of the Publish page and a link to it. For a blog post the words and the text come from the check of the post (`GET /projects/{id}/texts/{item}/post`), shown as an excerpt, the word count and the slug as the address, with no media preview.
- **"Not reported".** A member whose source did not answer, or has nothing, reads "Not reported": no undo, skill, item or path is guessed. The undo word is the service's and an unknown word reads "Not verified", never "Can be undone" (D-140).
- **A queue not read is not an empty queue.** Until the first answer the page says it is reading; if the read failed, it shows the failure and does not say that nothing is waiting.

## 5. Jobs: the state `waiting_approval`

A job kind that needs approval is registered at start-up in `service.Options.JobKinds`, a list of `ApprovableKind`:

```go
type ApprovableKind struct {
	Name  string
	Scope string // the scope needed to submit it; render when empty
	// ProjectWide: the work belongs to the project, so no timeline is asked for (SDD-003 section 1.7 rule 6).
	ProjectWide bool
	// Anchor is optional: the timeline the job is kept under because its work is made from it (a post, from the
	// timeline of its export), so that trashing that timeline ends the job and trashing another does not.
	Anchor func(ctx context.Context, c Caller, req *JobStartRequest) string
	// Prepare checks the arguments and describes the action: the summary, the destination
	// connection, the project, the estimate. It makes no outbound call and opens nothing.
	Prepare func(ctx context.Context, req JobStartRequest) (Prepared, error)
	// Run is the job once approved. It reaches the network only through connections.Manager.With
	// and reports the real cost, also when it fails after spending.
	Run func(ctx context.Context, job JobRun) (JobOutcome, error)
	// Abandon is optional (epic 11): called when a job of the kind is cancelled while queued again
	// after a shutdown interrupted a run that started work at a provider; it asks the provider to stop
	// that work and returns the cost owed for it, or nil when nothing is owed. video.generate has it,
	// and since epic 119 image.generate and image.edit have it for the providers whose image is a task.
	// known is false when the input does not say what the earlier runs did: a job that ran owes its
	// estimate then, as one of a kind without Abandon does. It is not called with a sealed input (a
	// locked studio, SDD-005 section 14.9), and once for a job, however many cancels come together.
	Abandon func(ctx context.Context, job *JobRow) (owed *core.Money, known bool)
}
```

`JobOutcome` also has `EarlierKnown` (the run knows what the earlier runs did, so a failure with no cost owes nothing for them) and `Repeatable` (a second run finds the same result and spends nothing, so a result that the lock of the studio kept from being sealed is made again after the sign-in). `JobRun` has `EarlierRuns`, how many runs were interrupted before.

`JobRun` gives `Run` the job (id, kind, actor, project, input) and three functions: `Report` (the progress), `SaveInput` (epic 11: replaces the stored input of the job while it is `running`, so a run queued again after a shutdown starts from it; a job that submits work to a provider saves the task id there before it waits, and since epic 119 an image job also saves, before a submission, that it begins one, so a restart never sends the same request twice, SDD-016 section 6.7) and `CancelRequested` (whether a person asked for the cancel, which a shutdown is not).

The product registers none in this epic; the tests register a test kind. `JobStart` with a registered kind:

1. authorizes with the scope of the kind, applies the heavy-operation limit, and calls `Prepare`;
2. calls `Decide` with the rules, the ceilings and the spent amounts;
3. `Refused` is `E_COST_CEILING` and nothing is written;
4. `NeedsPerson` creates the job in `waiting_approval` and the request `pending` in one transaction, writes the audit row `approval.request` and answers with the job (`state` `waiting_approval`, `approval_id` set, and a `text` that says a person must approve it in the app). It sends nothing to the queue;
5. `AutoApproved` does what approving does (section 4), with `decided_by` `rule:<id>` and `rule_id` set, writes the audit row `approval.auto` naming the rule, and answers with the job `queued`.

With `dry_run` the service calls `Prepare` and `Decide` and answers the job it would create (`waiting_approval`, or `queued` when a rule covers it), or the ceiling error; it writes nothing. A submission for a connection that does not exist is `E_CONNECTION_NOT_FOUND`, and a summary that carries a control or invisible character is refused (section 3) with `E_VALIDATION` on the path `args`, since the summary is made of what the caller sent; nothing is written.

A job in `waiting_approval` is counted as active by `JobList` (state `active` and the default list), is not counted against the concurrency limits (it does not run), and is not touched by the restart recovery of SDD-005 section 14.5 (it is not `running`). `JobCancel` on it rejects the request (reason `cancelled by <actor>`) and cancels the job in the same transaction. Trashing the project of a waiting job does the same.

**The queue is bounded per submitter.** At most 50 requests per submitter wait at once (`MaxPendingPerSubmitter`), and at most 1000 in the workspace (`MaxPendingApprovals`). The submitter is the user in network mode, so every key of one user counts together, and otherwise the actor. A submission past either limit is `E_LIMIT_EXCEEDED` and writes nothing; one agent filling its share does not block another submitter (`TestSecurity_T51_*`).

When an approved job ends, the ledger is settled from the state the job reached (section 6). The job kinds `ingest`, `transcribe`, `export` and `frame` do not need approval and are not touched.

## 6. The cost ledger and the ceilings

- **Before.** An approved request reserves its estimate in the ledger (`reserved`, with `estimate_micros`).
- **After**, once the outcome of the run is final and never before: a job that succeeded is `settled` at the cost it reports, or at its estimate when it reports none; one that failed or was cancelled is `settled` at the cost it reports and is `released` only when it spent nothing (with no cost reported, the next rule says when an earlier run may have spent), and one cancelled while still `queued` is `released` when it never ran, unless its kind has `Abandon` and it returns a cost (a run before a shutdown left work at a provider: the task of a video, or the tasks of an image, and also an image whose submission may have reached the provider and has no task), which is then `settled` at that cost; one that was **requeued** (a shutdown interrupted it) keeps its reservation, since it will run again and must stay counted against the ceilings, and what the interrupted run reports as already spent is recorded as a `settled` entry of its own. The real cost is always recorded, and it may be above the estimate. When no reserved entry is left at the end, a `settled` entry is recorded, so what was spent is never lost.
- **A reservation is never released for a job whose work is not known.** A job that waits for the sign-in of a locked studio keeps its reservation, as a requeued one does (SDD-005 section 14.9). A job that ends with no cost reported is `settled` at its estimate when it may have spent: it ran before and neither its run (`EarlierKnown`) nor its `Abandon` knows what those runs did, it panicked after its run began, its run ended without an error in a job that could not succeed, or it could not be read after an earlier run. A job that never ran, or that certainly sent nothing, is `released`. What the interrupted runs already recorded is taken out of that estimate. Only a reservation is settled this way, so a second end counts nothing more, and one whose request cannot be read stays reserved, which counts the same. A cancel that finds the job already ended by a run settles nothing, because the run does it. A clip that was submitted after a run that was cut remembers it (`may_have_lost` in its input), so a free second task does not hide the first. A clip or an image by tasks that reaches the deadline of the queue is settled like a cancel of a person: the provider is asked to stop the task, and the clip or the image is owed unless the provider says that nothing is charged.
- **Before it spends.** A job that starts running with no reserved entry (released by an earlier end, or lost) has the ceilings checked again and its cost reserved again before `Run` is called; a job that no longer fits fails with `E_COST_CEILING` and does not run (`TestSecurity_T50_*`).
- **Spent today** is, for the UTC day of the reservation, the sum of `actual_micros` of settled entries and of `estimate_micros` of reserved ones, in the currency asked. The workspace figure sums every entry; the project figure the entries of the project; the figure of a rule the entries of the kind, the connection and the project the rule covers. Released entries count for nothing.
- **Enforcement** is `Decide` (section 2), called when an action is submitted and again when a person approves it, since the spent amount changes while a request waits. A ceiling that is hit gives `E_COST_CEILING`, whose `details` hold `scope`, `reason` (`per_item` or `per_day`), `limit_micros`, `spent_micros`, `estimate_micros` and `currency`, and whose hint says what to do: shorten the work, wait for the next UTC day, or ask the person to raise the ceiling in the app. For a caller without the `admin` scope in network mode, a refusal by the ceiling of the workspace has no `spent_micros` and its message names no spent amount, since that figure adds up the spending of the other users (VV-372); the limit and the estimate stay. Nothing is written when a ceiling refuses: no job, no request, no ledger entry.
- **`CostSummary`** returns the ceilings, `today` (workspace and per project), and `days` (the last 30 days, per connection and per project) from the ledger. A project is the production: the spending of every timeline of it is on one line with the id of the project, as a ceiling sums it (VV-367). It is a read of numbers the service computed: the page shows them and adds nothing.

## 7. Events

Two events, on a stream of the approval queue that is not tied to a project, `GET /approvals/events` (the same frames, heartbeat and limits as SDD-006 section 3, with no replay: a client that connects first receives the pending requests as `approval.requested` events):

| Event name | When | Payload essentials |
| --- | --- | --- |
| `approval.requested` | a request was made, or exists when the stream opens | the request (id, actor, kind, summary, connection, project, estimate, state, times) |
| `approval.decided` | a request was approved, rejected or expired, by a person, a rule, a cancel or the clock | the request, with `state`, `decided_by` and `rule_id` |

The summary of the payload is untrusted text and is sent as a field of the request, never as markup. The stream needs the `read` scope, counts as one of the streams of the process (128) and, in network mode, of the key (16), and shows a caller without the `admin` scope only the requests of its own user (section 4; a user of network mode has a topic of its own). A key limited to one project is refused with `E_FORBIDDEN`: it lists its project's requests with `approval:list --project`. The job of a request also publishes `job.updated` on its project's stream as always.

## 8. Errors

Added to SDD-000 section 8:

| Code | Meaning | HTTP |
| --- | --- | --- |
| `E_PRIVILEGED_SESSION` | the operation is for a person in a privileged browser session; the caller is the local token, a key or an agent surface | 403 |
| `E_APPROVAL_NOT_FOUND` | the request or the rule does not exist | 404 |
| `E_COST_CEILING` | the estimate is over a ceiling; `details` as in section 6; nothing was written or spent | 422 |
| `E_APPROVAL_EXPIRED` | in the error of a job whose request expired before a person answered | 409 |

A request that is not `pending` is `E_INVALID_STATE`; a bad field is `E_VALIDATION` with `path`; the limits are `E_LIMIT_EXCEEDED`.

## 9. Audit

Rows of the table `audit` (SDD-005 section 5.9), written in the transaction of the action:

| Action | Written by | Subject | `details` |
| --- | --- | --- | --- |
| `approval.request` | a submission that needs a person | the request id | the kind, the connection and the estimate |
| `approval.auto` | a submission a rule approved | the request id | the `rule` id, the kind and the estimate |
| `approval.approve`, `approval.reject` | a person | the request id | the reason of a rejection |
| `approval.expire` | the clock | the request id | |
| `approval.cancel` | `JobCancel` of a waiting job | the request id | |
| `approval.rule.set`, `approval.rule.remove` | a person | the rule id | the kind, the connection, the project and the limits |
| `approval.ceiling.set` | a person | the project id or empty | the currency and the limits |

## 10. Surfaces

- HTTP: `GET /approvals`, `GET /approvals/{id}`, `POST /approvals/{id}/decide`, `GET /approval-rules`, `POST /approval-rules`, `DELETE /approval-rules/{id}`, `GET /cost`, `PUT /cost/ceilings`, and the stream `GET /approvals/events`.
- CLI: `approval:list`, `approval:show`, `approval:decide`, `approval:rule:list`, `approval:rule:set`, `approval:rule:remove`, `cost:show`, `cost:ceiling`. The four that need a person are commands so that an agent that tries gets the stable error and its hint, instead of "unknown command"; run with the local token they always fail with `E_PRIVILEGED_SESSION`.
- MCP: no tool of its own (the budget of NFR-020 is the author's to spend, and the one tool he added, `publication` of D-143, is for the calendar and decides nothing), and the read is in `job_get` (author decision D-093). An agent submits through `job_start`, reads the state of its request with `job_get` (`waiting_approval`, `approval_id`), reads the request with `job_get` and `approval_id`, or lists the queue with `approvals` (`pending`, `approved`, `rejected`, `expired`, `all`) and an optional `project_id`; the service scopes both to the caller's projects and the summary is untrusted text. It cannot decide: no tool and no argument decides, writes a rule or sets a ceiling (RF-136). The same read is `approval:list`, `approval:show`, `GET /approvals` and `GET /approvals/{id}`.
- **Done by the epic that registered the first kind.** Epic 09 added `text.generate` to the `kind` enum of `job_start` and made the `state` of the `outputSchema` of `job_start` and `job_get` a plain string, so an MCP client that checks a structured result against the `outputSchema` accepts a waiting job (SDD-003 section 4.2, SDD-016 section 10). The enum is not restored with six states: a list that grows with every state costs bytes of the budget of NFR-020, and the states are in SDD-000 section 6.
- Agents: `job_start` of a registered kind answers the job in `waiting_approval` with `approval_id`, and the job `text` says that a person approves or rejects it in the app, that the agent cannot, and that it reads the job again with `job_get` instead of submitting it again. The generated skill of `agent:docs` lists the read commands of the queue (`approval:list`, `approval:show`, `approval:rule:list`, `cost:show`) and leaves out the four that need a person; it has no room under its 12,000 characters for more.
- The unified read of section 4.1 is `GET /inbox`, `GET /inbox/events` and `inbox:list`, with no MCP tool and no write.
- The UI page `/approvals` shows the queue (summary, destination, cost, actor, age), approves and rejects, lists the rules and the ceilings and writes them, and shows the cost summary. It is the only caller that is a privileged session, and it computes nothing: amounts are formatted, not summed (SDD-012 section 1).

## 11. Tests

| What | Test |
| --- | --- |
| Every branch of the decision, the ceilings at their boundaries, rule precedence | `core/approval` table tests |
| A caller with the local token or a key is refused by every privileged operation | `TestApproval_PrivilegedOperationsRefuseTheLocalToken` |
| An agent cannot approve its own request, on any surface | `TestSecurity_T48_AgentCannotApproveItsOwnRequest` |
| An agent cannot create, change or remove a rule | `TestSecurity_T49_AgentCannotWriteARule` |
| A ceiling cannot be bypassed by an approval, a rule, a split or a currency | `TestSecurity_T50_CostCeilingCannotBeBypassed` |
| A waiting job makes no outbound call and spends nothing | `TestJobApproval_WaitingJobDoesNotRun` |
| Approve, reject, cancel and expire | `TestJobApproval_Approve`, `_Reject`, `_Cancel`, `_Expire` |
| A rule approves, and the audit names it | `TestJobApproval_RuleAutoApproves` |
| Per item, per day, per project | `TestCeiling_PerItem`, `TestCeiling_PerDay`, `TestCeiling_PerProject` |
| The surfaces agree | `web/contract` parity and the privileged-operations test over the Service, HTTP and the CLI |
| The queue in the browser, live, in both languages | `web/e2e/specs/approval.spec.ts` |

## 12. The budget of a provider chat session (ADR-0054, epic 107, implemented)

A provider session (SDD-017 section 14) spends the user's money one model request at a time. The design adds no table and no column to the ledger:

- **The request.** Starting a provider session makes one approval request of kind `chat.session`, with **no job**, `payload_ref` `chat:<session id>`, the connection and the project, a summary that names the provider, the model and the budget, and `estimate` the budget (`micros`, `currency` of the price of the model; `micros` 0 for a connection that has no price). It goes through the same `Decide` as any action: a ceiling refuses it (the budget as a whole must fit the per-item and the per-day ceilings), a rule that covers the kind with a per-item limit may approve it at once (for a budget of zero a rule of the kind approves it too), and otherwise it waits for a person in Approvals. The chat never decides it (SDD-017 section 7). **Nothing is sent to a provider before it is approved**; the session is `starting` until then. Its default is chosen by the person and shown before it is made; rejecting, cancelling or the expiry of the request ends the session (reason `budget_rejected`).
- **Approving it reserves nothing.** The budget is a cap, not a reservation: the entry of the request is not written when the request is approved (a kind `chat.session` is skipped by `approve`). Reserving the whole budget would count as spent money that may never be.
- **Each step.** Before a model request the service, in one write transaction, (1) refuses a model with no price (`E_PRICE_UNKNOWN`, SDD-016 section 4.2: a cost that is unknown is never zero), (2) sums the entries of the session (`state` `reserved` or `settled`, by `request_id`) and refuses when the sum plus the estimate is above the budget (reason `budget_exhausted`), (3) runs the ceilings of section 2 on the estimate (a refusal is `E_COST_CEILING`, reason `cost_ceiling`; `NeedsPerson` is not a refusal here, the approval is the one of the session) and (4) writes the reserved entry, kind `chat.step`, `job_id` the step key `<session id>:<n>`. The write transactions of the store are serial, so two turns that run together cannot both fit what is left of one budget.
- **After the step.** The usage the provider reports settles the entry at the real cost (`Settle`). A step that failed before the provider read the request is released; a step that was sent and whose answer carried no usage, or was cut by a cancel, a restart or an error, is settled at its **estimate**, since the provider may have billed it. Never at zero. A step is never sent twice: a cancel or a restart does not resend it.
- **A restart.** At start-up, a reserved `chat.step` entry whose session is not live is settled at its estimate, in the same sweep that ends the live sessions of the last run. No reservation is lost and none is kept for ever.
- **The daily limit of a rule** for `chat.session` counts the `chat.step` entries of the day, since the request of a budget writes none. An approved budget that is not spent yet does not count.
- **A session that ends first.** When a session ends, fails to start or is left by a server that stopped, and its request is still pending, the request is rejected by `system` (audit `approval.cancel`): nobody is asked to approve a chat that is gone. A request that was decided is left as it is.
- **Reading it.** `CostSummary` and `Store.SettledByKind` read `chat.step` entries like any kind, so the Connections page and the project screens show a chat as a line. What is left of a budget is the budget minus that sum, computed by the service; the panel shows it.
- **Migration.** `20261128200000_chat_provider_sessions` adds only the index `cost_ledger (request_id)` to the ledger (SDD-005 section 5.19).
