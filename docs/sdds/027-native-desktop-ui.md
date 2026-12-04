# SDD-027: Native desktop UI

Status: specified for epic 127. Domain screens are delivered by epics
128 to 132 and the distribution cutover by epic 133.

## Workspace and transport

The desktop window opens a local workspace through an application-owned
Go helper. The helper starts through an absolute installed path and
receives only local workspace configuration from the process environment.
It uses the same release guard and exclusive workspace lock as the CLI.
The presence of a lock or an incompatible workspace produces a localized
startup error. A second process must not override the owner.

Requests and responses are length-prefixed binary frames. The prefix is a
four-byte unsigned big-endian payload length. The payload is a sequence of
UTF-8 fields, each with a four-byte length prefix. The first request is
`hello` with protocol version `1`. Each request names an operation and
carries a fixed number of positional values. A response starts with `ok`
or `error`. Failures return a stable public code and optionally field
identifiers or existing localization keys. Frames are capped at 1 MiB
and contain at most 64 fields. Malformed or truncated frames end the
session. The UI sends one request at a time on its bridge worker. No
credentials appear in stderr, terminal output, process arguments or
arbitrary errors. EOF or closing the UI closes the owner and its lock.

The initial operations cover account status, setup, sign-in, recovery,
lock, workspace switch and same-service shell reads. The Go adapter
validates the shape of each request and builds any service caller locally.
Operations that require an unlocked account pass through the existing
service gate. The UI refreshes account state while open. A lock, switch
or lost connection clears the protected views and history. Results for a
previous workspace are discarded.

| Operation | Input fields after the operation | Fields after `ok` |
| --- | --- | --- |
| `hello` | Protocol version | Protocol version |
| `open` | Absolute workspace path, or empty for the configured workspace | Account state, username, resolved workspace path, project event sequence |
| `status`, `activity`, `lock` | None | Account state, username, resolved workspace path, project event sequence |
| `create` | Username, email, password, confirmation | One-time recovery key, former copy path if present, username |
| `login` | Username or email, password | Account state, username, resolved workspace path, project event sequence |
| `recover` | Recovery key, new password, confirmation | Account state, username, resolved workspace path, project event sequence |
| `home` | None | Recent project names returned by `ProjectList` |

Account state is `none`, `locked` or `unlocked`. The status poll cannot
extend an active account session. The `activity` call records a user
action. A refused workspace switch keeps the current owner open. Once
the target is successfully opened, the helper closes the previous owner.
Committed project events advance a workspace-local sequence. An unlocked
Home view reloads its project names when the sequence advances. The
sequence is zero while locked and the pipe carries no event payloads.

## Shell and account

One window has a sidebar, top bar and content region. Its visual
hierarchy, semantic light and dark colours, spacing, type and focus
borders use [Stuarty's design system](../design-system.md). The shell
supplies a breadcrumb, back navigation, preferences, keyboard traversal,
status and error messages and a top-level About screen. Feature navigation
lands on implemented views. Project and creative screens land through the
later epics rather than placeholder actions that suggest data was changed.

First run shows the local account form and identifies the workspace.
Creation shows the recovery key once and then returns to sign-in. Login
shows the account identity and uses the same password and validation
rules as the web client. A locked workspace shows the unlock and recovery
actions. Recovery replaces the password through the account manager.
Switching accounts selects another workspace, since ADR-0052 defines one
local account per workspace. The previous workspace is locked and closed
and the next one opens in its own initial account state. Password and key
fields are masked, cleared when submitted or left, and excluded from
copyable diagnostic messages.

Build the UI catalogue from `web/resources/lang/en.json` and
`web/resources/lang/pt-BR.json`. Add missing shared strings there.
Use the existing English fallback and named placeholders. Domain errors
use their public codes or translation keys with safe arguments and never
show a raw helper error. Theme and language preferences can be set from
the account screen without unlocking the workspace.

## Component interaction

Use Slint's editable widgets for selection, keyboard input and IME.
Pair every field with a persistent label and localized help. Tooltip help
appears on hover or focus and dismisses with Escape. Dialogs move focus
inside and restore it to the opener on close. Buttons have accessible
names, keyboard activation, an obvious disabled state and a visible focus
ring under both themes. Status uses text in addition to colour. Use the
Slint Kit examples for reference behaviour across dialogs, sidebar,
breadcrumbs, help and notifications.

Exercise the real window on Windows for Tab and Shift+Tab, Enter, Escape,
a Portuguese dead-key sequence, keyboard-only account recovery and a screen
reader. Re-run on macOS and Linux before cutover. Headless tests exercise
state, focus order and the bridge without a monitor. An OS-level process
check confirms the default launch opens no TCP listener and makes no
outbound connections.
