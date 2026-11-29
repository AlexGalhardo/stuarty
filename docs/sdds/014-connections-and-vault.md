# SDD-014: Connections and the secret vault

- Status: Draft (2026-11-19). Written by epic 04; the code follows in the same epic.
- Depends on: ADR-0032 (outbound only to connected destinations), ADR-0033 (the vault), ADR-0019, ADR-0020, SDD-000 (names), SDD-007 (threat model, scope matrix, secrets, outbound paths)
- Implements: PRD-003 RF-206, RF-216, RF-220, NFR-046; PRD-002 RF-130, RF-137
- Owner area: `service/vault/`, `service/connections/`, `internal/outbound/`, the connection controllers, commands and tool in `web/app/`, the Connections page; `core/connection/`, `service/connectors/` and `service/mcpclient/` (section 14, epic 110)

## Contents

1. Overview
2. The connection record
3. The vault
4. The master key
5. Service operations and scopes
6. The outbound gate
7. Errors
8. Files, table and variables
9. Logs and the diagnostic bundle
10. Surfaces
11. Tests
12. Google sign-in on a server (epic 24)
13. Sign-in credentials and their refresh (epic 12)
14. Google Drive, Figma and external MCP servers (epic 110)

## 1. Overview

A connection is a destination the user connected on purpose: a social account, an AI provider, a WordPress site, a webhook URL. This document specifies the record of a connection, the encrypted file that holds its credential, the key that opens that file, and the one place in the product that opens a connection to a destination (`internal/outbound`).

Three rules carry the design:

1. **With no connection, nothing leaves the machine.** The vault is created on the first credential, never at start-up, and the gate has no destination to reach.
2. **A request names its connection.** The gate refuses a host that is not in the destination list of that connection, and refuses every request when the connection is missing or removed, at the moment of the request.
3. **A credential never leaves `service/`.** It is read inside a closure that makes the outbound call. No result, tool, command, endpoint, log line or bundle carries one.

No third-party connector is built here. The registry of connector kinds has one kind, `test`, used by the tests and by the Connections page to show the whole path. Epics 09, 18 and 23 add real kinds.

## 2. The connection record

| Field | Type | Rule |
| --- | --- | --- |
| `id` | string | `con_` and 10 lower-case Crockford base32 characters (SDD-000 section 2) |
| `kind` | string | a kind of the connector registry; `test` is the only one in this epic |
| `label` | string | 1 to 60 characters, no control character; shown to the person, never used as an identifier. It is text a person typed, so a surface that shows it to an agent delimits it as untrusted text (SDD-007 section 8) |
| `endpoint` | string | the URL the connector calls first: `https`, or `http` for a loopback host (the tests), with no user, query or fragment; at most 2048 characters. Its host is always one of `hosts` |
| `hosts` | list of strings | 1 to 16 destination hosts: a lower-case DNS name or an IP literal, no scheme, no port, no path, no wildcard. A request may reach exactly these hosts, on any port. The host of `endpoint` is added when the request leaves it out |
| `accepts` | list of strings | what the destination may receive: any of `text`, `image`, `video`, `audio`, `metadata`, `document`; at least one. A connector refuses to send anything else |
| `created_at` | time | RFC 3339, UTC |
| `last_used_at` | time or null | set by the gate when a request goes through the connection |
| `secret_set` | boolean | whether the vault holds the credential of this connection. This is all a result says about the secret |

At most 50 connections per workspace (`E_LIMIT_EXCEEDED`). The reference to the secret in the vault is the id of the connection; it is stored in the database row (`secret_ref`) and never returned.

A connection is owned by the workspace, not by a user: in network mode only an `admin` creates or removes one, and every caller that may read can list them.

## 3. The vault

One file, `<workspace>/vault.json`, created with mode 0600 on the first `Put`. It is JSON so that a person can see it is not plaintext and a test can read its shape:

```json
{
  "format": "stuarty-vault",
  "version": 1,
  "salt": "<16 random bytes, base64>",
  "check": { "nonce": "<12 bytes, base64>", "data": "<base64>" },
  "entries": { "<entry id>": { "nonce": "<12 bytes, base64>", "data": "<base64>" } }
}
```

- **Cipher.** AES-256-GCM from the standard library. The key of the entries is derived from the master key with HKDF-SHA256 (`crypto/hkdf`), the salt of the file and the info string `stuarty-vault-entry-v1`. Each entry has its own random 12-byte nonce, and its additional data is `stuarty-vault/v1` followed by a zero byte and the entry id, so an entry cannot be moved to another id.
- **The check.** `check` is the encryption of a fixed text under the same key with the additional data `stuarty-vault/check`. It lets a wrong key be told apart from a corrupted file even when the vault has no entry.
- **What is in clear.** The format name, the version, the salt, the nonces and the entry ids. An entry id is a connection id (`con_...`), not a secret. A secret is at most 16 KiB.
- **Writes.** Each `Put`, `Delete` and `Rotate` rewrites the whole file through a temporary file in the same folder, a flush and a rename, so a crash leaves the old or the new file. One mutex serialises the operations of a process; the workspace lock (SDD-005 section 6.2) makes the process the only writer.
- **Interface.**

```go
type Vault struct{ /* path, key provider, mutex */ }

func Open(path string, keys KeyProvider) *Vault        // reads nothing until the first call
func (v *Vault) Put(id string, secret []byte) error    // creates the file and the key when the vault is new
func (v *Vault) Get(id string) ([]byte, error)         // ErrNotFound when the id is absent
func (v *Vault) Has(id string) (bool, error)           // reads the clear ids only; needs no key
func (v *Vault) Delete(id string) error                // absent is not an error
func (v *Vault) Rotate(newKey []byte) error            // re-encrypts every entry; the caller then saves newKey
```

- **Who may call `Get`.** `Get` is not part of `service.Service`. Only `service/connections`, the owner wiring (`web/app/owner`) and the two test environments (`web/contract/testenv`, `web/app/testpublish`) import `service/vault` (tests may too); `internal/tools/importcheck` fails the build when another package does. The same tool fails the build when a package other than `internal/outbound` opens a connection to a host (`CheckOutbound`): a loopback client says so with `//nolint:forbidigo // loopback only: <why>`.
- **Entry ids** match `^[a-z0-9_.:-]{1,80}$`.

## 4. The master key

A master key is 32 random bytes. A provider finds it and, for a new vault, may store a generated one:

```go
type KeyProvider interface {
	Name() string
	Load() ([]byte, error)   // ErrKeyNotFound when the provider holds none
	Save(key []byte) error   // ErrReadOnly when the provider cannot store one
}
```

The providers, in the order the owner tries them (the first that is configured is the only one used):

| # | Provider | Configured by | Stores a new key |
| --- | --- | --- | --- |
| 1 | the environment | `STUARTY_MASTER_KEY` | no (read only) |
| 2 | a file (a Docker secret) | `STUARTY_MASTER_KEY_FILE`, the path of a file | yes, when the file does not exist and its folder is writable; an existing file is never overwritten |
| 3 | the operating system keychain | nothing; used on a desktop when the platform has a store | yes |
| 4 | none | - | no |

A key in the environment or a file is 32 bytes written as base64 or as 64 hex digits, with surrounding white space ignored. Setting both variables is a start-up error (SDD-007 section 4.5). A value that is not such a key is not: the start goes on so `doctor` can say what is wrong, the check `vault` is `ok: false` with the hint of `bad_key` (also before the vault file exists), and every use of a credential answers `E_VAULT_LOCKED` with `details.reason` `bad_key`; the bytes of the value are in no message. The keychain item is named `stuarty`, with the account `vault:` and 16 hex digits of the SHA-256 of the absolute workspace path, so two workspaces do not share a key. This build reads the Windows Credential Manager; the other platforms have no keychain client yet and use provider 1 or 2 (the macOS Keychain and the Linux Secret Service need a client that is not chosen yet; that choice is the author's).

Opening rules:

- **The vault file does not exist.** The provider is asked for a key; if it has none, a key is generated with `crypto/rand` and saved. If the provider cannot save one (read only, or provider 4), `Put` fails with `ErrNoKeyProvider`, whose message names `STUARTY_MASTER_KEY_FILE`.
- **The vault file exists.** The provider must return a key, else `ErrKeyMissing`; the key must open `check`, else `ErrWrongKey`. A file that does not parse or whose version is unknown is `ErrCorrupt`.
- The key is never written into the workspace, never logged and never returned. It is held in memory for the life of the process.
- **Recovery.** `ErrKeyMissing` and `ErrWrongKey` say: restore the key from where it was (the variable, the secret file or the keychain item), or start again by removing `vault.json` from the workspace and connecting the accounts again. Projects, media and documents are not encrypted by the vault and are not lost (ADR-0033 item 4).

## 5. Service operations and scopes

Five operations on `service.Service`, in `service/connection_ops.go`:

| Operation | Scope | Result |
| --- | --- | --- |
| `ConnectionList` | read | `connections`: the records of section 2, oldest first |
| `ConnectionGet` | read | one record; `E_CONNECTION_NOT_FOUND` for an unknown id |
| `ConnectionCreate` | admin | the record created. The request carries `kind`, `label`, `endpoint`, `hosts` (optional; left out for an AI provider, it is the hosts the provider documents for its files, SDD-016 section 2.5), `accepts` and `secret` (1 to 16384 bytes); the secret goes into the vault and is not in the result |
| `ConnectionRemove` | admin | the record removed. Deletes the vault entry first, then the row; the next request through the connection fails |
| `ConnectionTest` | admin | `ok`, `status` (0 with `ok` true when a provider has no check that costs nothing and no request was made: the credential was not checked, SDD-016 section 2.5) and a `message` made of the response body as untrusted text (SDD-007 section 8); the request goes through the gate. A session of the UI (a person at the browser, or the local session opened without the launcher secret, actor `local:ui`) gets the cleaned text with no `untrusted_media_text` envelope, because the page draws it as text; every other caller (the CLI token, a key) gets the block (VV-322) |

`ConnectionCreate` and `ConnectionRemove` are audited (SDD-005 table `audit`) with the actor, the id, the kind and the label; the secret is never an audit field. `ConnectionTest` records `last_used_at`.

A project-limited key is refused for all five (they name no project and change the workspace).

## 6. The outbound gate

`internal/outbound` gains one constructor for a destination the user connected:

```go
type Destination struct{ ID string; Hosts []string }

type Registry interface {
	Destination(ctx context.Context, id string) (Destination, error) // ErrNoConnection when it does not exist
	Used(ctx context.Context, id string, at time.Time)
}

func Connection(reg Registry, id string, timeout time.Duration, test *TestOptions) *http.Client
```

`test` is nil in the product; a test with a local TLS server passes the CA to trust, as for the other constructors of `internal/outbound`.

For every request, and for every redirect hop (none is followed; a redirect is returned to the caller):

1. the registry is asked for the connection at that moment: a missing or removed connection is `ErrNoConnection` and no socket is opened;
2. the scheme is `https`, or `http` for a loopback host;
3. the host of the URL is in the connection's list (case-insensitive, exact), else `ErrDestination`; a URL with userinfo is refused;
4. at dial time the resolved address is checked: a link-local, unspecified or multicast address is refused (`ErrNotPublic`), and so are the two cloud metadata addresses that sit outside those ranges, `100.100.100.200` (Alibaba Cloud) and `fd00:ec2::254` (AWS over IPv6), by an explicit list in `internal/outbound`, so a name that resolves to a metadata address cannot be reached (the IPv4 metadata services of the other clouds, at `169.254.169.254`, and `fe80::/10` are link-local). Loopback and private addresses are allowed because a self-hosted server (a WordPress on the same network) is a legitimate destination the user typed. The shared CGNAT block `100.64.0.0/10` and the unique-local block `fc00::/7` stay allowed as a whole for the same reason: a tailnet and a home or office network live there, and refusing the blocks would refuse the user's own server. Only the named addresses are refused; a new metadata address is added to the list. The address is judged without its zone (`fd00:ec2::254%eth0` is the metadata address), an IPv4-mapped address (`::ffff:a.b.c.d`) as its IPv4 address, and an address that carries an IPv4 address as that IPv4 address, with the same rules as a plain one (link-local, unspecified, multicast, the named list): the NAT64 prefix `64:ff9b::/96` (a gateway turns it into the embedded address), 6to4 `2002::/16` (the IPv4 address is in bits 16 to 47) and the deprecated IPv4-compatible form `::/96`. The local-use NAT64 prefix `64:ff9b:1::/48` (RFC 8215) embeds the IPv4 address at a position that depends on the deployment, so the whole prefix is refused at dial, the simplest correct choice (nobody connects a destination to it). Teredo `2001::/32` and an ISATAP interface identifier (`::5efe:a.b.c.d` in any prefix) are not decoded: they are tunnels, so the IPv4 address they carry receives an IPv6 packet wrapped in UDP or IPv4, never the TCP connection, and a metadata service there is not reached (6to4 and the IPv4-compatible form are tunnels too, and are decoded anyway because no destination lives in them);
5. the dial is shown to the `DialRecorder` with the purpose `connection`; `Used` is called once the request is allowed.

No proxy is used, TLS is verified, keep-alive is off. The paths of SDD-007 section 10.1 stay as they are: the transcription provider (path 1), the helper download (2), the OpenTelemetry exporter (3) and the desktop update (6) are chosen by the operator or by a person's explicit action, each through its own constructor of `internal/outbound`, so `internal/outbound` is still the only package that builds a client. They become connections when their epics need a credential (epics 09 and 12). The loopback clients of the CLI and the stdio MCP server (path 4) are unchanged.

`ConnectionTest` and every connector reach the network only through `connections.Manager.With`, which hands a closure the credential and the gated client of one connection.

## 7. Errors

Added to SDD-000 section 8:

| Code | Meaning | HTTP |
| --- | --- | --- |
| `E_CONNECTION_NOT_FOUND` | the connection does not exist or was removed | 404 |
| `E_CONNECTION_DESTINATION` | the request is for a host the connection does not list, or the scheme is not allowed | 403 |
| `E_VAULT_LOCKED` | the vault cannot be opened: the master key is missing, wrong or cannot be stored; `details.reason` is `key_missing`, `wrong_key`, `no_key_provider`, `corrupt`, `bad_key` (the key the provider holds is not 32 bytes) or `secret_missing` (the connection has no entry in the vault: connect it again), and the hint says how to recover | 503 |

`E_VALIDATION` covers a bad kind, label, host or `accepts`, with `path` naming the field.

## 8. Files, table and variables

- The file `vault.json` is added to the workspace layout of SDD-000 section 9.
- The table `connections` (migration `20261119100000_create_connections_table`): `id` (primary key), `kind`, `label`, `endpoint`, `hosts` (JSON text), `accepts` (JSON text), `secret_ref`, `created_ms`, `created_by`, `last_used_ms` (null). It holds no secret.
- The variables `STUARTY_MASTER_KEY` and `STUARTY_MASTER_KEY_FILE` (SDD-000 section 10). The owner reads them once at start-up and removes them from its environment, so no child process inherits them and the `environment` check of `doctor` no longer lists them. `doctor --full` reports the key source in its own check, `vault`, for the same callers as `environment`: `detail` is `master key from <provider>; vault.json present` (or `no vault file yet`), where the provider is `environment (STUARTY_MASTER_KEY)`, `file (STUARTY_MASTER_KEY_FILE)`, `operating system keychain` or `none`, never a value or a path; `ok` is false when the vault exists and the key does not open it, with the recovery text of section 4 in `hint`. The service sees the vault only through `Manager.VaultStatus` (the provider, whether the file exists, whether the key opens it), never the vault itself.

## 9. Logs and the diagnostic bundle

A secret is never an argument of a log call, never a field of an error and never in a bundle. The master key and the vault file are not part of `doctor --bundle`; the bundle lists the connections by id, kind, label and hosts only (`connections.txt`). As a second line of defence, `Vault.Redact` replaces every credential of the vault and the master key, as is, as base64 and as hex, in every file of the bundle and, as a last pass, in the answer of `ConnectionTest`, so a destination that echoes the credential it was sent does not hand it to the caller. The answer of `ConnectionTest` is also checked earlier and harder, because it is cut to a budget and escaped before it is shown, and a secret split by the cut or changed by the escape would no longer match: `connections.SafeMessage` looks at the raw body, before the cut and the escape (and again after the text is cleaned), for the secret of that connection as is, HTML and URL escaped, JSON escaped (with the less-than, greater-than and ampersand signs as six-character Unicode escapes, as Go writes them, or as is, and the slash as is or escaped with a backslash), as base64 (standard and URL, padded or not, taken from each of the three byte alignments of the secret, so the base64 of a part of it that starts anywhere is found) and as hex (lower and upper case), and for every window of 8 consecutive bytes of each of those forms, so an echo of only the middle of a long secret is found too. The windows of the body go into a set once and every window of the forms is looked up in it, so the cost is linear in the body (at most 4 KiB) plus the forms, even for a secret of the largest size. A window that happens to be common text (a secret that holds `https://`) drops a harmless body too: that is the safe side, and the status is still shown. If any is found, the whole body is dropped and the caller reads a fixed sentence with the status only. A secret shorter than 8 bytes is neither redacted nor looked for, since it would shred the text around it. `STUARTY_MASTER_KEY` is a secret variable of `doctor` (name ending in `_KEY`). The service writes no log line for a connection operation, so the log test is about what a later connector might write. `TestSecurity_T42_SecretNeverInLogsOrBundle` seeds canaries as secrets and as the master key, runs the operations, a failing test connector and the bundle, and searches the logs, the answers and the bundle for them.

## 10. Surfaces

- HTTP: `GET /connections`, `GET /connections/{id}`, `POST /connections`, `DELETE /connections/{id}`, `POST /connections/{id}/test`.
- CLI: `connection:list`, `connection:show`, `connection:add`, `connection:remove`, `connection:test`. `connection:add` reads the secret from standard input or from a file named by `--secret-file`; it has no flag that takes the secret itself, so it never reaches a process list.
- MCP: one read-only tool, `connection`, that lists the connections or reads one. Creating, removing and testing a connection have no tool: they take a credential or reach the network, so they are for a person (the CLI and the Connections page).
- The UI page lists the connections with their hosts, what they accept and the last use, and adds, tests and removes them. The page computes nothing: it shows what `ConnectionList` says (SDD-012 section 1).

## 11. Tests

| What | Test |
| --- | --- |
| The vault file holds no known plaintext | `TestSecurity_T38_VaultFileHoldsNoPlaintext` |
| The master key is not in the workspace | `TestSecurity_T39_MasterKeyNeverInWorkspace` |
| A copy of the workspace without the key reveals no credential | `TestSecurity_T40_WorkspaceCopyRevealsNoCredential` |
| A connection is refused for another host, and stops when removed | `TestSecurity_T41_ConnectionRefusesOtherHostAndRemoved` |
| A secret is not in a log or a bundle | `TestSecurity_T42_SecretNeverInLogsOrBundle` |
| No surface returns a secret | `TestSecurity_T43_NoSurfaceReturnsASecret` (in `web/contract`, over the Service, HTTP, MCP and the CLI) |

Unit tests cover the vault round trip, a wrong key, a corrupted file, rotation, concurrent use and each provider; the gate has a fake destination server that records what it receives.

## 12. Google sign-in on a server (removed)

The optional Google sign-in of epic 24 was removed by ADR-0052. A connection to Google (the YouTube connection of SDD-020, the Google AI provider of SDD-016) is a connection like any other and stays.

## 13. Sign-in credentials and their refresh (epic 12)

A connection to an AI provider can be made by a sign-in in the browser (SDD-016 section 12) instead of a key. The flow is the generic authorization code flow with PKCE of `service/connections/oauth`, which the sign-in to a social network (SDD-020 section 6) uses too.

- **The flow.** `ProviderSignInBegin` makes the `state` (256 random bits) and the PKCE verifier, keeps them in memory for 10 minutes (at most 20 flows, the oldest is dropped first) and answers the address of the consent screen. `ProviderSignInComplete` takes the flow by its `state`, once, whatever happens next; the caller must be a privileged browser session and, when the flow was begun in a browser, the same actor. It exchanges the code through the gated client of the connection, so the token host must be a host of the connection; a refusal of the token endpoint is turned into a fixed sentence and a short code, never its body.
- **The stored form.** A sign-in credential is one vault entry, a JSON document with `format` `stuarty-signin`: the provider, the issued client id (when the provider issues one), the identifier of the host, the access token, the refresh token, the expiry, the scope, the account (for the card) and a `needs_sign_in` flag. It is in the vault only: no connection record, result, log, audit row, job input or file of the workspace has any of it. `ConnectionCreate` refuses a secret in that form, so only the sign-in makes one.
- **What an adapter gets.** `Manager.With` reads the entry under the lock of the connection and, when it is a sign-in, asks the refresher (below) to renew it. The closure then receives `Credential.Secret` equal to the **access token** (or the OpenRouter key) alone, and `Credential.SignedIn` true: an adapter needs no knowledge of the stored form, and the check for an echo of the credential (section 9) compares with the token, not with the field names around it.
- **Refresh.** An access token is renewed before it expires (60 seconds of margin) by one `refresh_token` grant through the gated client of the connection. The lock is **per connection** and is taken before the entry is read, so two concurrent uses make one refresh and the second sees the new tokens (a rotating refresh token would otherwise be spent twice). The new access token, refresh token (kept when the answer has none), expiry and scope are written together before the closure runs. A key that does not expire (OpenRouter) is never refreshed.
- **A failed refresh.** A refusal that says the grant is no longer good (`invalid_grant` and any 4xx other than 429) sets `needs_sign_in` in the stored entry, keeps every other member, and returns `ErrNeedsSignIn`, which the service shows as `E_PROVIDER` with the code `needs_sign_in` and the hint to sign in again. Nothing is deleted: the connection, its label and the project data that used it stay, and a new sign-in of the same connection replaces the tokens. A failure that says nothing about the grant (no network, a 5xx, a 429) leaves the entry as it is and is reported as the provider being unavailable.
- **Who may.** Beginning, completing and removing a sign-in are for a privileged browser session (`Caller.Browser`); an agent, the CLI and the local token read that the connection exists (`ConnectionList`, `ProviderSignInList`) and cannot start, complete or remove one (T-75).

The rows of SDD-007 are T-75 (a stolen or replayed state), T-76 (interception of the code), T-77 (a token in a log, a result or a file) and T-78 (a refresh race).

## 14. Google Drive, Figma and external MCP servers (epic 110)

Three kinds of connection join the registry of section 2: `google_drive`, `figma` and `mcp_server`. They are the destinations of D-160: files from the user's Drive, frames from the user's Figma files, and the tools of creative MCP servers the user runs. The user brings their own access (ADR-0035): their own Google Cloud project, their own Figma app or personal access token, their own MCP server. No central Stuarty service is involved, and nothing is bundled or installed (ADR-0032, ADR-0033).

Status of this section: the rules, the pure validation (`core/connection`), the three connectors (`service/connectors/gdrive`, `service/connectors/figma`, `service/mcpclient`) and the internal service code are written by epic 110 tasks 1 to 4. The operations of section 14.6 are named here and wired to the surfaces by task 5; until then no surface offers them and `Manager.Kinds` does not list the three kinds. The attachment of external servers to hosted agent sessions (section 14.5) is specified and not implemented.

### 14.1 The three kinds

| Kind | `endpoint` | Default `hosts` | `accepts` | Credential document (the vault entry, section 14.7) |
| --- | --- | --- | --- | --- |
| `google_drive` | `https://www.googleapis.com` | `www.googleapis.com`, `oauth2.googleapis.com` | `image`, `video`, `audio`: what Drive may receive, an export | `stuarty-gdrive` |
| `figma` | `https://api.figma.com` | `api.figma.com`; the host of the rendered images is **not** a default (section 14.3) | `image`, `document` | `stuarty-figma` |
| `mcp_server` | the URL of the server for the transport `http`; the placeholder `http://localhost/` for `stdio` (a stdio server never receives the gated client, so the host is never dialled) | the host of the URL; `localhost` for `stdio` | `text`, `image`, `metadata`, `document`: what a tool call may be given | `stuarty-mcp-server` |

- The hosts of a `google_drive` connection are exactly the two above (plus a loopback host, for the fake server of a test). A host that Google does not document is refused when the connection is created: no wildcard, no other host (D-166). The browser of the person opens `accounts.google.com`; the server never does, so it is not a host of the connection.
- The hosts of a `figma` connection are `api.figma.com` plus the render host the person adds, a DNS name whose last label starts with a letter, so that no resolver reads it as an address (plus a loopback host, for the fake server of a test; section 14.3). The only host of an `mcp_server` connection over HTTP is the host of its URL.
- Every request of the three goes through `connections.Manager.With` and so through the gate of section 6, with the exact host, at every request and every redirect (none is followed). A host learned from a response is never added to a list, and is never dialled unless a person already listed it. `With` gives a request 15 seconds, so a transfer and a call of an MCP server use `Manager.WithTimeout`: at least 60 seconds for a call, and enough for a whole file or chunk.
- These kinds count in the 50 connections of section 2, and at most 16 of them are `mcp_server`.

### 14.2 Google Drive

Read on 2026-11-28 from the pages of Google under `developers.google.com/workspace/drive/api/`: `reference/rest/v3/files/list`, `reference/rest/v3/files/get`, `reference/rest/v3/files` (the resource), `guides/search-files`, `guides/fields-parameter` and `guides/manage-uploads`. The OAuth endpoints are those the YouTube connector already uses (SDD-020 section 6): authorize `https://accounts.google.com/o/oauth2/v2/auth` (opened by the browser of the person), token `https://oauth2.googleapis.com/token`.

- **Sign-in.** The authorization code flow with PKCE of section 13, with the person's own client id and secret, for the access the person chose:

  | Choice | Scopes asked | Used for |
  | --- | --- | --- |
  | browse and import (default) | `https://www.googleapis.com/auth/drive.readonly` | list and download any file the account can read |
  | also export | `https://www.googleapis.com/auth/drive.readonly` and `https://www.googleapis.com/auth/drive.file` | the upload of a finished export; `drive.file` reaches only the files the app created |

  The choice is the member `allow_export` of the credential document and nothing in a request can raise it. With `allow_export` false the upload is refused before any request (`ErrExportDisabled`). Both scopes are among those the pages of `files.list` and `files.get` accept; the page that explains the scopes (`guides/choose-scopes`) answered 404 on the day it was read, so which scopes are restricted and need Google's security review is not confirmed here.
- **List.** `GET https://www.googleapis.com/drive/v3/files` with `q`, `pageSize`, `pageToken`, `fields=nextPageToken,files(id,name,mimeType,size,modifiedTime,md5Checksum)`, `supportsAllDrives=true` and `includeItemsFromAllDrives=true`. The query is built by `core/connection` (`DriveQuery`): `'<folder id>' in parents` when a folder is named, `trashed = false`, and `name contains '<text>'` when the person searched; a backslash and a single quote in a value are escaped with a backslash, as the guide shows. The page size is 1 to 100 (default 50; the documented maximum is 1000). The answer is read to at most 4 MiB. The product keeps the folders (`application/vnd.google-apps.folder`) and the files whose whole `mimeType` is a media type of `video`, `image` or `audio`. A name is cleaned and cut to 255 characters, an invalid date or MD5 is left out, and a page cursor that is not visible ASCII of at most 2048 bytes is an error, because dropping it would cut the list short in silence. It filters on the client because the pages read do not show which operators the `mimeType` term accepts. A Google Docs, Sheets or Slides file (`application/vnd.google-apps.*`) is never importable: the page of `files.get` says it cannot be downloaded with `alt=media`. The documentation read does not name an alias for the top folder of a Drive, so with no folder the list is a search across the whole Drive.
- **Download.** `GET /drive/v3/files/{id}?fields=id,name,mimeType,size,md5Checksum,trashed,capabilities/canDownload&supportsAllDrives=true`, then `GET /drive/v3/files/{id}?alt=media&supportsAllDrives=true`. The file is refused when it is a folder, not video, image or audio, trashed, not downloadable, or when its `size` is above the import ceiling (`STUARTY_MAX_IMPORT_BYTES`, section 10 of SDD-000). The stream is read through a limit of one byte more than the ceiling, so a server that lies about the size is still cut. A file of another id, or of another size than the one stated, is refused, and after any error the caller discards what was written. The bytes go to the caller's writer and from there through the normal ingest (SDD-011) with the origin `imported` and the source `google_drive:<file id>`.
- **Upload (export).** `POST https://www.googleapis.com/upload/drive/v3/files?uploadType=resumable&supportsAllDrives=true` with the metadata `{"name": "...", "parents": ["<folder id>"]}` and the headers `X-Upload-Content-Type` and `X-Upload-Content-Length`; the `Location` header of the `200` answer is the session address, which must be on the host of the upload address (any other host ends the upload); then `PUT` to the session address with `Content-Length` and `Content-Range: bytes first-last/total` in chunks of 8 MiB (a multiple of 256 KiB, as the page requires); `308` asks for the next chunk and `200` or `201` ends it. A chunk that fails is not resent blindly: the upload asks for the state with an empty `PUT` and `Content-Range: bytes */total` and resumes from the `Range` of the `308`, up to 5 times, with a wait of 1 second that doubles. Every chunk starts where the last `Range` ended, which may be before the end of what was sent. A `308` that holds less than 256 KiB more, unless that finishes the file, counts as one of the 5; a `Range` beyond what was sent, or an end before everything was sent, is an error. The address of the session is all it takes to write to it, so it is in no error, log or job input. The pages read do not say that `parents` is accepted in the metadata of an upload (the resource page lists it as a field of the file): the connector sends it, and a refusal by Drive is reported as it is.
- **The approval gate (ADR-0032).** An upload writes outside the machine, so it waits for a person: `DriveExport` is a job of the approvable kind `drive.export` (SDD-015 section 5) that is `waiting_approval` until a person, or a rule a person wrote, approves it, whoever asked, an agent included. The connector refuses to upload without proof of that approval: `gdrive.Upload` takes an `Approval` that only `gdrive.Approved(id, operation)` makes, called by the runner of the approved job. The operation is the connection, name, type, folder, size and SHA-256 of the one file that was approved. `Prepare` computes it and stores it in the input of the job, and the runner reads it from there and never computes it again from the file. The connector compares it with the upload, the content included, and uses the approval once: no approval, another operation or a second use is `ErrNotApproved` before any request is built (T-223). The summary that the person approves names all of it but the digest. A job that was interrupted after its upload began fails and needs a new approval, because Drive may already hold the file. A library asset has no project and a job of the queue belongs to one today: task 5 decides whether the job of an asset takes the project of the export or a project-independent form, and records it here.
- **Test of the connection.** A list of one file (`pageSize=1`, `fields=files(id)`): it proves the sign-in works and reads no name.
- **Errors.** A Drive answer becomes a kind (`auth` for 401 and for 403 with no quota reason, `quota` for 403 with a rate, daily, sharing or storage limit and for 429, `not_found` for 404, `invalid` for another 4xx, `unavailable` for 5xx and for a network failure) and a short reason. A reason that comes from an answer is kept only when it is one the page `guides/handle-errors` lists (read 2026-11-29), or a code of RFC 6749 for the token endpoint; the body of the answer and the address of the request are never in an error, a log or a result.

### 14.3 Figma

Read on 2026-11-28 from the pages of Figma under `developers.figma.com/docs/rest-api/`: `file-endpoints`, `oauth-apps`, `personal-access-tokens`, `scopes`, `users-endpoints` and `file-node-types`.

- **Sign-in, token.** A personal access token goes in the header `X-Figma-Token`. The token is made on Figma's site with its own scopes; the product needs `file_content:read` and, for the test of the connection, `current_user:read`.
- **Sign-in, OAuth.** The person's own Figma app. Authorize `https://www.figma.com/oauth` with `client_id`, `redirect_uri`, `scope`, `state`, `response_type=code` and a PKCE `code_challenge` (only `S256`; "highly recommended" there, required here). Token: `POST https://api.figma.com/v1/oauth/token`; refresh: `POST https://api.figma.com/v1/oauth/refresh`; both with `Authorization: Basic <base64(client_id:client_secret)>` and a form body, which is why the Figma connector has its own exchange instead of the generic one of section 13 (that one puts the client in the body). An authorization code lasts 30 seconds and an access token 90 days by default; a refresh answers an access token and no new refresh token, and it replaces the access token of that user and app. The renewal therefore runs under the lock of the connection, over the document the vault holds at that moment: concurrent calls make one renewal, and a sign-in made in the meantime is kept. The answer is stored only when all of it can be read and its tokens can be sent back; a life that is not positive or is above 366 days counts as one hour. The scopes asked are `file_content:read` and `current_user:read`. The access token is sent as `Authorization: Bearer <token>`. The tokens live in the vault entry, never in the record. The pages read do not give the sign-in of Figma for Government; its hosts are not supported.
- **Frames.** `GET https://api.figma.com/v1/files/{key}?depth=2` returns the file: a page is a node of type `CANVAS`, and the frames are the children of a page of type `FRAME`, `SECTION`, `COMPONENT` or `COMPONENT_SET`; the id, name, type and the size of `absoluteBoundingBox` are kept. A name is cleaned and cut to 255 characters, a node whose id is not valid is left out, and at most 5000 pages and frames together are kept (`truncated` says when there are more). The answer is read to at most 16 MiB.
- **Render.** `GET https://api.figma.com/v1/images/{key}?ids=<comma list>&format=png|jpg&scale=<0.01 to 4>` answers `{"err": null or text, "images": {"<node id>": "<url>" or null}}`; a null is a node that failed to render. The product imports `png` and `jpg` only; `svg` and `pdf` are not images of the library. At most 50 ids per request (a limit of this product). Figma renders up to 32 megapixels and scales larger images down.
- **The image host is not documented.** The pages read name no host for the URLs in `images`, and say only that the assets expire after 30 days. The epic names `figma-alpha-api.s3.us-west-2.amazonaws.com`; no page read confirms it, so it is not a default. The connector downloads an image only when the URL is `https`, has no userinfo, and its host is **exactly** one of the `hosts` of the connection (D-166): a host in a response never widens the list. When the host is not listed, the import fails with the reason `image_host_not_listed` and the host name, cleaned and shown as untrusted text, so that the person can check it against Figma's own documentation and add it to the connection on purpose. Until Figma documents the host this is a question for the author (recorded in `development/QUESTIONS.md`).
- **No credential to the image host.** The token or the Bearer header is sent to `api.figma.com` only; the request to the image URL carries no `Authorization` and no `X-Figma-Token`. A redirect from the image host is returned to the caller, not followed (section 6).
- **The download** is read through a limit of 64 MiB (a limit of this product: a render is at most 32 megapixels), its first bytes must be those of a PNG or a JPEG whatever the headers say, and the library takes it through the normal ingest with the origin `imported` and the source `figma:<file key>:<node id>`. Adding it to an open image document as a layer is the existing import of a library asset (SDD-021), done by the caller after the asset exists: the connector never edits an image.
- **Test of the connection.** `GET /v1/me` (scope `current_user:read`); only the status is read, because the fields of the answer are on a page that was not read. A 403 says the token is invalid, expired, or without that scope.
- **Errors.** As Drive: `auth` for 401 and 403, `not_found` for 404, `invalid` for 400 (the `err` text is not shown), `quota` for 429, `unavailable` for 5xx and for a network failure.

### 14.4 External MCP servers

Read on 2026-11-28: the Model Context Protocol specification of 2025-11-25 (`modelcontextprotocol.io/specification/2025-11-25/` pages `basic/transports`, `basic/lifecycle` and `server/tools`; `basic/utilities/ping` and `basic/utilities/cancellation` on 2026-11-29).

**The client.** JSON-RPC 2.0 over two transports:

- **stdio.** The client starts the server as a child process; one JSON message per line on its standard input and output, with no embedded newline; the standard error is for logs only and is never parsed (a tail of 4 KiB is kept for the person); a line on the standard output that is not a JSON message is a protocol failure. Shutdown: the standard input is closed, the client waits 2 seconds, then the whole process tree is killed (a process group on Unix, a job object on Windows). On Unix the group exists before the program starts; on Windows the process is created suspended and runs only once it is in the job. When a server exits or crashes, what it started is killed at once.
- **Streamable HTTP.** Every message is a `POST` to the one endpoint of the connection with `Accept: application/json, text/event-stream` and `Content-Type: application/json`; a request is answered with `application/json` or with a `text/event-stream` that carries the response (both are read); a notification is answered `202`; the header `MCP-Session-Id` that the answer to `initialize` may carry is sent on every later request, with `MCP-Protocol-Version` set to the negotiated version; on `404` for a request that carried a session the client starts a new session once and runs the whole operation again, reading the tools again before a call; a stream carries at most 4 MiB for one request, and one that ends early is an error and is not resumed; at the end it sends `DELETE` with the session id and accepts `405`. The legacy HTTP+SSE transport of 2024-11-05 is not supported. Every request goes through `Manager.With`: the host must be in the list of the connection, over `https`, or `http` for loopback (OpenPencil documents `127.0.0.1:<port>/mcp` for its running app). The optional bearer token is the `token` of the credential document.

**The calls.** `initialize` with `protocolVersion` `2025-11-25`, empty capabilities (no `roots`, `sampling` or `elicitation`: a `ping` of the server is answered with an empty result, and any other request with the JSON-RPC error `-32601`) and `clientInfo` `{"name": "stuarty", "version": "<version>"}`; the version in the answer must be one the client supports (`2025-11-25`, `2025-06-18`, `2025-03-26`, `2024-11-05`), else the client disconnects; then the notification `notifications/initialized`; `tools/list`, followed through `nextCursor` up to 10 pages and 200 tools; `tools/call` with `name` and `arguments`. Timeouts: 30 seconds to start and to `initialize`, 60 seconds for the whole list of the tools and 60 for a call (a request that is not answered, or that the caller gives up on, is cancelled with `notifications/cancelled`, except `initialize`, and the session is closed; only an error answered by the server and a refusal of the client leave it open). A message is read in one way only: exact member names, no name twice, nothing after it, an id that is the same text, and exactly one of a result, which is an object, and an error. The arguments of a call are a JSON object that is checked the same way and sent as it is, so no number changes. A line, a message or an event is at most 1 MiB; a tool result kept for the caller is at most 256 KiB (the rest is cut and says so); a message with another id than the request is ignored, at most 1000 of them.

**Everything an external server says is untrusted text** (SDD-007 section 8, source `network_text`): its name and version, instructions, tool names, titles, descriptions, schemas, annotations and every part of a result. The client returns them as plain strings, cleaned of control, bidirectional and invisible characters and cut to a budget (name 128, title 200, description 1000 characters, 200 tools; a schema is not returned, only its property names); the surfaces delimit them as untrusted text and the Connections page draws them as text nodes (T-222). Tool annotations are the claim of the server (the specification says clients must treat them as untrusted) and are never used to widen what a tool may do. A result part of a type other than `text` (`image`, `audio`, `resource_link`, `resource`) is reported as its type (`other` for an unknown one) and size, at most 100 of them, and never fetched: a `resource_link` is never dereferenced. The bearer token is looked for in all of this with the rules of section 9, in the decoded text and before anything is cut: what the server says about itself is emptied, a tool that holds it is left out, and the text of a result is replaced whole. Only the token is looked for, never the whole credential document, which also holds the names of the allowed tools. `Test` returns a short message; the card reads the whole list with `Inspect`.

**What may be called.** A connection has `allowed_tools` (at most 100 names of `[A-Za-z0-9_.-]{1,128}`): only those names can be called through Stuarty, and an empty list means none (the person turns tools on after reading their descriptions in the test). `read_only` true refuses, besides, every tool whose annotation `readOnlyHint` is not true, which can only narrow. The rule is `core/connection.CanCall`, and the client applies it to the list it reads from the server before every call, so a name the server did not list is not called. Calls are made by a person in a browser session only (section 14.6), so the CLI, MCP and a key get `E_PRIVILEGED_SESSION`; an agent reaches an external tool only through the attachment of section 14.5.

**Local servers (stdio).** Arbitrary code execution by design, so, as for the agent profile of SDD-017 section 3:

1. Written only by a person in a browser session with the `admin` scope: every other caller gets `E_PRIVILEGED_SESSION` (T-220). A definition is never read from a project, a bundle, a template, a skill or an import.
2. `command` is one executable: an absolute path of a regular file, resolved when the definition is written (a bare name is looked up once with `exec.LookPath` and the absolute result is stored and shown); a relative path with a separator is refused, and so is a network or device path, because opening it connects to another machine; at most 1024 bytes, no control, format or other invisible character (the person approves what they read); on Windows the whole name is given and ends in `.exe`, because Windows adds an extension to a name without one (`server` would start `server.bat`). The name of a shell (`sh`, `bash`, `zsh`, `dash`, `fish`, `csh`, `tcsh`, `ksh`, `ash`, `cmd`, `powershell`, `powershell_ise`, `pwsh`, `wsl`), a launcher (`env`, `busybox`, `sudo`, `doas`, `nohup`, `setsid`, `xargs`, `wscript`, `cscript`, `mshta`, `rundll32`) or a script of Windows is refused, since it would turn the arguments into a script or another program. The file it resolves to, through links and short names, must pass the same rules, when the definition is written and again before each start. `args` are at most 32 strings of at most 1024 bytes with the same rule for characters, passed as an array and never joined into a line (SDD-007 section 6.1).
3. The environment of the child is built, not inherited: the allowlist of the platform (`PATH`, `SystemRoot`, `TEMP`, `TMP`, `HOME`, `USERPROFILE`, `APPDATA`, `LOCALAPPDATA`, `LANG`, `LC_ALL`) copied from the process, plus the `env` of the definition: at most 16 entries, names of `[A-Z_][A-Z0-9_]{0,63}`, values of at most 1024 bytes with no control or invisible character (an entry replaces the variable of the allowlist whatever its case), and no name that starts with `STUARTY_` or `VUKEM_`, is `APP_KEY`, or contains `KEY`, `TOKEN`, `SECRET`, `PASSWORD`, `PASSWD`, `CREDENTIAL` or `AUTH`. A credential an MCP server needs is not given through the environment.
4. The working directory is an empty temporary folder made for the process and removed when it ends; the server is given no path of the workspace.
5. One process tree per server, killed when the session ends, when the server exits, when the caller cancels, at the timeouts, when the connection is removed or changed and at shutdown, also during the handshake or a call; an orphan is a defect (T-221). The service removes or changes the connection first and then calls `Stop` with its id, and it calls `Close` at shutdown; both return when the processes are gone. A process that leaves its group on Unix on purpose (`setsid`) is out of reach: the server is not sandboxed.
6. The full command (path and arguments) is shown before it is saved and wherever it is listed. On Windows the process has no console window (`CREATE_NO_WINDOW`).
7. Stuarty never downloads, installs or starts a server on its own, and looks nothing up on the search path to offer a preset: `op` is also the name of another well-known program, and a name match proves nothing.

**Presets.** `core/connection` lists the presets as data: `openpencil`, `artcraft` and `custom`. A preset names the product, its home page and the transports the documentation confirms, and sets no command and no secret.

| Preset | What the documentation says (read 2026-11-28) | What the preset sets |
| --- | --- | --- |
| `openpencil` (`github.com/ZSeven-W/openpencil`, MIT) | the README says the app has a built-in MCP server: stdio through the desktop binary (`--mcp <path>`), and a live HTTP endpoint at `127.0.0.1:<port>/mcp` from the running app; the meaning of `<path>` and the name of the binary are not given | transport `http`, with the address shape `http://127.0.0.1:<port>/mcp` and the port left to the person; for stdio nothing: the person gives the binary and the arguments |
| `artcraft` (`github.com/storytold/artcraft`, MIT or Apache-2.0, read 2026-11-29; home page `getartcraft.com`) | no page read says that ArtCraft serves MCP: its README does not mention it, and a rule of its `AGENTS.md` speaks of an `<app>-cli mcp` entry point without naming a command | no transport, no command, no address: an entry the person fills in, marked `confirmed: false`; the products PhotoCraft and VectorCraft of the epic are not named in the README read |
| `custom` | any server that follows the specification | nothing |

**The health check (`Test`)** runs `initialize`, `notifications/initialized` and `tools/list`, answers the server name and version, the protocol version and the tool names with their descriptions, all as untrusted text, and closes the connection and the process.

### 14.5 Attachment to hosted agent sessions (specified, not implemented)

A connection of kind `mcp_server` has the setting `share_with_agents`, **off by default** and set only by a person. When it is on, a hosted agent session (SDD-017) may be given the server as an additional MCP server of the session, next to Stuarty's own. Rules for the code that does not exist yet, because it belongs to `service/agenthost/`, which is under review: every external tool call of a session is outside the read-only list of SDD-017 section 14.4, so it waits for the person unless a rule the person wrote covers that exact tool; the server is run by Stuarty (a stdio server under the policy above), never by the agent; the session sees tool names as untrusted text; the panel shows the setting, the server name and the list of enabled tools. `share_with_agents` is carried by the credential document now so that no later migration is needed.

### 14.6 Service operations (reserved names)

The names below are the contract for task 5. They are not yet in the `service.Service` interface and not in the table of SDD-000 section 1 (section 23 of SDD-000 lists them). The pure parts are in `core/connection` and the connectors, so the surfaces add no rule.

| Operation | Scope | What it does |
| --- | --- | --- |
| `DriveList` | read | one page of folders and media files of a `google_drive` connection (`connection_id`, `folder_id`, `query`, `cursor`) |
| `DriveImport` | media | downloads one file into the asset library through the normal ingest |
| `DriveExport` | render | starts the approval-gated job `drive.export` |
| `FigmaFrameList` | read | the pages and frames of a file (`connection_id`, `file_key`) |
| `FigmaFrameImport` | media | renders frames and imports each into the library (`node_ids`, `format`, `scale`) |
| `McpExtList`, `McpExtToolList` | read | the definitions without any token and without the values of `env`, and the tools found by the last test since the product started (kept in memory only), as untrusted text |
| `McpExtSet`, `McpExtRemove` | admin, and the rule for writes below | writes or removes a definition |
| `McpExtTest` | admin | the health check |
| `McpExtToolCall` | admin, a person in a browser session | calls one allowed tool with a JSON object as arguments; the result is untrusted text |

**Writes for a person only.** `core/connection.WriteNeedsPerson` compares the new document with the one it replaces: a person in a browser session is needed to add, change or remove a stdio server, to allow a tool, to share a server with agents, to set `allow_export`, and to add a host to a Figma connection; every other caller gets `E_PRIVILEGED_SESSION`. The service applies it (`externalConnectionWriter`) in every operation that writes or removes one of the three kinds. `ConnectionCreate` and `ConnectionRemove` are two of them, so neither is a way around `McpExtSet`.

A project-limited key is refused for all of them, as in section 5. The error code for a remote failure is added to SDD-000 section 8 together with its strings by task 5 (the catalogue of the page is checked against those strings, so the name is not written there before they exist); until then the internal code reports a kind (`auth`, `quota`, `not_found`, `invalid`, `too_large`, `unavailable`, `not_approved`, `refused`, and for an MCP server also `protocol`, `timeout`, `start_failed` and `server_error`) and a short reason, never a body.

### 14.7 The credential documents

The vault entry of each kind is a JSON document of at most 16 KiB with a `format` member. `core/connection` validates it when the connection is created and again when it is read; one that does not validate is not used. It is one object in valid UTF-8 with nothing after it, with only the members below, each spelled exactly like that and present at most once, so no parser reads another value than the one that was checked. Its tokens, client ids and client secrets are visible ASCII. None of it is in a record, a result, a log, an audit row, a job input or the bundle.

| `format` | Members |
| --- | --- |
| `stuarty-gdrive` | `client_id`, `client_secret`, `refresh_token` (empty until the sign-in is finished), `allow_export`, `account` (shown on the card) |
| `stuarty-figma` | `auth` (`token` or `oauth`), then `token`, or `client_id`, `client_secret`, `access_token`, `refresh_token`, `expires_at` (RFC 3339) |
| `stuarty-mcp-server` | `transport` (`stdio` or `http`), `preset`, `command`, `args`, `env`, `token`, `read_only`, `allowed_tools`, `share_with_agents` |

The definition of a stdio server is kept in the vault with the rest, so that no table changes and it is read through the one place that reads credentials; the view a surface gets is built by the service without `token`.

### 14.8 Tests

| What | Test |
| --- | --- |
| Validation of the three kinds and of the definitions | `go test ./core/connection/...` |
| Drive and Figma against fake servers, with the size caps, the host checks and the approval gate | `go test ./service/connectors/...` |
| The MCP client over stdio and HTTP with a fake helper built in the repository, and the process policy | `go test ./service/mcpclient/...` |
| A non-person cannot register a stdio server | `TestSecurity_T220_*` |
| The threats of SDD-007 section 2 from T-220 | their `TestSecurity_` tests |
