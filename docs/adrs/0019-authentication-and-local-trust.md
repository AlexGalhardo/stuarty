# ADR-0019: Authentication: a local token on loopback, login and scoped keys on the network

- Status: Accepted (2026-11-14); item 3 (no social login) amended by [ADR-0034](0034-local-login-and-optional-google-account.md) (2026-11-18); item 1 (local mode has no login) amended by [ADR-0052](0052-local-account-and-encrypted-workspace.md) (2026-11-20); items 2 and 3 (keys in network mode only) amended by the amendment at the end of this ADR (2026-11-29, D-168), to be implemented by epic 120
- Deciders: author (D-012, D-168), architect
- Links: author decisions D-012, D-166 and D-168, agents and MCP §9, ADR-0008, ADR-0020, SDD-007

## Context

D-012: no login when the server runs on the local machine; login and API keys with scopes when it is exposed on the network. "No login on localhost" is not "no protection": any web page the user opens can send requests to `127.0.0.1`, and DNS rebinding lets a remote page reach a local server. The MCP security guidance requires local servers to use stdio or a token, and the Resolve MCP checks Host and Origin on loopback. vukem provides sessions, social login and opaque tokens with abilities.

## Decision

1. The server has two modes, chosen by its bind address. **Local mode**: bound to `127.0.0.1` or `::1`. **Network mode**: bound to anything else. Binding to a non-loopback address without network-mode configuration is a start-up error.
2. **Local mode.** At first start (D-012 says install time; there is no installer, so the first start is that moment) the server generates a random local token and stores it in the workspace, in its own `token` file readable only by the owner (`runtime.json` holds only the process id, address and start time and is not secret). The CLI and the stdio MCP server read the token from that file and send it only after the server proves it knows the token. The browser never receives the token: the server opens it through a one-time, short-lived launch URL that sets a same-site, HTTP-only session cookie. Every API request must carry the token (bearer header) or that cookie. Requests are also rejected unless the `Host` header is the loopback address and port, and state-changing requests unless `Origin` matches.
3. **Network mode.** Login is mandatory (vukem sessions). There is no open registration, social login or email in the MVP: the operator creates users from the command line, and each project belongs to the user who created it. Programmatic access uses API keys created by a logged-in user, with scopes and optionally limited to one project. TLS is required, directly or through a reverse proxy, with one exception for a container on the user's own machine: plain HTTP when the public address is exactly `localhost` or `127.0.0.1` (SDD-007 §4.3).
4. Scopes: `read`, `edit`, `media`, `render`, `admin`. Each command and endpoint declares the scope it needs in the command registry.
5. Every operation records an **actor**: `user:<id>`, `key:<id>` or `local` with a client label the caller supplies (for example `local:claude-code`). The actor is stored with the operation (ADR-0006).
6. A token or key is never accepted from a query string, never logged and never returned by a read endpoint.

## Alternatives

- **Login always.** One model, friction for local use and for an agent's first command.
- **No authentication until BETA.** Fast, leaves a self-hosted server open.
- **Trust loopback without a token.** Exposed to cross-site requests and DNS rebinding.

## Consequences

Positive: zero-configuration local use that is still closed to other origins.

Negative: two modes to test; the security tests must cover both.

Negative: on a shared machine, another local user who can read the workspace directory can read the token; the directory permissions are the boundary and this is documented.

## Amendment (2026-11-29, author decision D-168): API keys in local mode

Amends item 2 (local mode) and item 3 (keys exist only in network mode). Everything else in this ADR stays.

1. **Who manages keys.** Only a person in a privileged browser session creates, lists or revokes a key. Every other caller, the local token included, gets `E_PRIVILEGED_SESSION`. With the local account on, the studio must be unlocked to create a key.
2. **What a key is.** The format, storage (only the hash), one-time value, optional project and expiry (1 to 365 days, 90 by default) of network mode. Local mode has no users, so its keys belong to the installation. They never work in network mode, and network keys never work in local mode. The specification says how the store keeps the two apart, with a migration if it needs one.
3. **What a key can do.** At most `read`, `edit`, `media` and `render`, never `admin` or `posts:read`. A key is never a person, and the approval queue treats it as an agent. Its actor is `key:<id>`. It cannot manage keys, approve, start a capture, use the hosted agent or read the vault.
4. **Where it is accepted.** Only in the `Authorization: Bearer` header of the HTTP API and the MCP endpoint of the loopback server, after the same peer, `Host` and `Origin` checks. The bind address and CORS do not change. A wrong, expired or revoked key is 401, with no fall back to the cookie. Each key has its own rate limits, and the specification limits how many keys can exist.
5. **Locked studio.** A key gets what the local token gets while the studio is locked. It never unlocks it or opens a sealed field.
6. **Revoking and expiry.** The next request with a revoked or expired key is refused, and its open event streams close within 60 seconds. Jobs it already started go on, and a person can cancel them. Requests that still wait for approval go on waiting, and a person decides them.
7. **The local token.** Its power and its rotation do not change, and rotating it changes no key. Keys add a narrower credential: they do not protect from a program that can already read the `token` file.

Alternatives: no keys (the local token is the only credential, so one script cannot be limited or revoked alone); more than one local token (each could be revoked alone, but each would keep the broad access).

Consequences: SDD-000, SDD-003, SDD-005 (if a migration is needed), SDD-007 sections 3 and 4.2 and SDD-012 change before any code. New threats and their `TestSecurity_` tests cover key management by any other caller, the scopes, the project limit, a key outside its header, a locked studio, the wrong mode, the streams after a revoke and expiry. With no key created, local mode behaves as before.
