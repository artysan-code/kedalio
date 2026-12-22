# 0008 — Consent needs the passkey; clients get scopes; the calendar is a feed

- Status: accepted; [0013](0013-codes-approve-nothing-with-a-passkey.md) adds a second step-up, for adding a passkey
- Date: 2026-12-04
- Amends [0007](0007-approval-codes.md): "passkey sessions keep today's one-click consent" no longer holds. Builds on
  [0005](0005-memory-and-tasks.md); neither is rewritten.

## Decision

Three features ship together in 1.3.0, in four branches. The owner's decisions (2026-12-04):

1. **Consent step-up.** The OAuth consent POST (`decision=allow`) used to issue a code on a session cookie alone: a
   stolen cookie could register a loopback client (local, so full power) and approve it. It now requires a passkey
   step-up for any grant above `read` and for any raise of an existing client's scope. Until scopes exist every grant is
   full, so every consent needs the step-up. The code exchange never raises a stored scope (`min(stored, code.scope)`);
   raising happens only through a step-up act.
2. **`/access` v1** lists clients, revokes them and lowers a client's scope. Session only; names are escaped by
   `html/template` and the CSP stays strict. Approving and raising stay on the consent page (with step-up), the CLI and
   `clients_approve`. Sessions and named tokens stay on the CLI. As built (the identity pages' own helpers, no
   template package): every client-chosen string goes through `html.EscapeString`, the two acts are POSTs under `/api/`
   (so the same-origin guard and the rate limit apply), and lowering goes through `LowerClientScope`, which refuses a
   scope that is not narrower. The page reads and changes only OAuth clients, never memory, tasks or projects, so it
   stays inside [0005](0005-memory-and-tasks.md) (sign-in).
3. **Client scopes**, ordered `read < inbox < full`. Each tool declares its discriminator argument and an
   `ops map[string]level` next to its schema; `cloudMay`, `upkeepMay` and the composed policies (level x local/cloud,
   named tokens, upkeep) are derived from it and built once at init. `inbox` is `memory_write` append with
   `where=inbox`, and `remember`; the diary and `tasks_save` need `full`.
4. **Calendar feed** reuses named tokens (`kdl_`) with a new policy `calendar` and a nullable `detail` column.
   `/mcp` refuses a calendar token. Route: `GET /calendar/<token>.ics`.
5. **Feed content** is private by default ("Task due"); titles only with `-detail titles`. Window: the owner's open
   tasks from 14 days ago to 365 days ahead; no notes, people or projects.
6. **A client the core cannot read** is retried once, then gets `read` (today it becomes cloud).
7. **Rollback to 1.2.x** widens narrowed clients to full. It is documented in `SECURITY.md` and in the 1.3.0 notes, and
   a test starts the 1.2.1 code on a 1.3 database.
8. The release is 1.3.0.

The branches: A `fix/consent-step-up` (this ADR's section 1), B `feat/client-scopes` (3, 6, 7, and the `scope`
argument of `clients_approve`, a `feat(protocol)` change with the skills updated in the same commit), C
`feat/calendar-feed` (4, 5; CLI only: `kedalio-core tokens create <name> -policy calendar -detail ...`), D
`feat/access-page` (2, cut from `development` after A and B merge).

### 1. Step-up (branch A)

**The primitive** (`core/identity/stepup.go`). A step-up is a passkey assertion bound to one act. Its challenge has
purpose `"step-up:" + sha256(action, client id, scope, nonce, session id, redirect uri, code challenge, resource,
state)`, each field length-prefixed with 32 bits. The hash is computed by the server from the
request it is about to execute, never taken from the client: the client sends the nonce and the assertion, and the
server recomputes. The challenge endpoint (`POST /api/auth/step-up/options`) needs the session, is rate-limited with the
other passkey endpoints, and takes the action from a fixed list, so the client cannot name a purpose of its own.

- The challenge lives 60 s (the sign-in challenge keeps its 5 min). The purpose is compared exactly, so a sign-in or
  registration challenge never satisfies a step-up and the reverse.
- The challenge is consumed and the act applied in one transaction (`Passkeys.ApplyStepUp`): a replayed assertion finds
  no challenge, and a failed act leaves the challenge to expire. The act runs on the transaction it is given, not on
  the pool. Transactions open with an immediate lock, so two simultaneous consents with the same assertion queue on
  the busy timeout; the second finds the challenge spent and gets 403, never a 500.
- The session id is in the hash: an assertion made in one session does nothing in another.

**The consent page.** The page's script asks for the challenge, has the passkey sign it, and posts the form with
`step_up_nonce` and `step_up_assertion`. Deny needs nothing. A consent without a valid step-up is answered 403 and
issues no code. The approval path (a code approved on the server) is unchanged: that approval is the second factor.

**Scope of this branch.** Scopes do not exist yet, so the act is "connect this client with full access". Branch B
adds the scope to the act (and the radio on the consent page); a grant of `read` alone then skips the step-up.

### 2. Consequences

- A stolen session cookie can no longer connect a client, but it still reads the pages it can reach today and can
  revoke clients; `/access` adds nothing to that.
- Every connection of a client costs one touch of the passkey. An owner with no passkey connects through an approval
  code, as in 0007.
- A signed-in session with no passkey cannot consent: there is nothing to sign the step-up, so the consent POST is
  refused with 403. This is intended: such a session can only come from an approval code or a stolen cookie, and the
  server cannot tell them apart, so the consent must not rest on it. The owner connects with an approval code.
- 1.3.0 adds a migration (the `detail` column, nullable) and narrows stored scopes: rolling back to 1.2.x widens them to
  full again, so a rollback is announced in `SECURITY.md` and the release notes.

### 3. Checks

Branch A: a stolen cookie alone cannot reach `IssueCode`; replay of an assertion; an assertion made for another act
(another client, another nonce); an assertion from a sign-in challenge; an expired challenge. Later branches: the
golden test of the cloud tool list, the discriminator tests, the hostile-title calendar tests, the 1.2.1-on-1.3
database test.
