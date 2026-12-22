# 0013 — With a passkey, codes approve nothing

- Status: accepted; its "Next" is built and owners with no passkey changed by [0014](0014-the-server-gives-the-code.md)
- Date: 2026-12-22
- Reverses one choice of [0007](0007-approval-codes.md) ("approval codes stay on when a passkey exists") and amends its
  rule for `/setup`. [0007](0007-approval-codes.md) and [0008](0008-access-scopes-and-step-up.md) are not rewritten.

## Context

Registration is open, and what a code approves goes to whoever asked for the code. A code sent to the owner by someone
else therefore lets that person in, and the command that approves it cannot tell. A code for `/setup` was worse: it gave
the asker a passkey of their own, which outlives revoking clients. While codes worked next to a passkey, the passkey
protected nobody from this.

## Decision

Once the `passkeys` table has a row, codes approve nothing.

- No code is made for a client or for `/setup`, and `kedalio-core approve` and `clients_approve` refuse to approve. The
  check inside the deciding transaction is the authority, so a request made before the first passkey is refused too.
  Deny, `-list` and `-deny-all` still work.
- What was approved by code and not yet collected when the first passkey is made is void: the poll issues no code, and
  an approved `/setup` request makes nothing, also after the passkeys are removed again.
- A new client without a session gets only the passkey sign-in, then the consent page and its step-up (0008).
- Another passkey is added at `/setup` after signing in, confirming with a passkey that exists. A request approved by
  code makes only the first passkey.
- Connected clients, their tokens and refresh are untouched. An owner with no passkey keeps the codes.
- A lost passkey, or a changed public address: remove the passkeys on the server (`kedalio-core passkeys remove`); with
  none left, codes work again. Removing the last one asks first. There is deliberately no flag of `approve` that skips the
  rule: whoever sends a code could dictate it too.
- A machine with no browser loses nothing: the code page needed one already. It uses the static token or
  `kedalio-core tokens create -policy cloud`.

No migration.

## Consequences

- Scripts that approve codes on an instance with a passkey get an error.
- Without a passkey, a relayed code still gives access ([SECURITY.md](../../SECURITY.md)).
- Someone can still send the owner a link to their own authorization request; the owner would have to confirm it with
  their passkey in their own browser, on a page that says where it goes.

## Next

For owners with no passkey, reverse the pairing: the server gives a one-time code that the owner types in their own
browser, so there is nothing for a stranger to send. Not built.
