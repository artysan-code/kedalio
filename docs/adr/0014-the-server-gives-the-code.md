# 0014 — The server gives the code

- Status: accepted
- Date: 2026-12-22
- Replaces how an owner with no passkey connects a client and makes the first passkey:
  [0007](0007-approval-codes.md) (the code a page shows and the server approves) and the codes
  [0013](0013-codes-approve-nothing-with-a-passkey.md) left to owners with no passkey. With a passkey, 0013 holds as it is.

## Context

Up to 1.13 the sign-in page showed a code and the owner approved it on the server. Whoever opened the page held the
code, so anyone who could reach the address could start a request and ask the owner to approve it. The command could not
tell who had started it. 0013 closed this for owners with a passkey and left the others as they were.

## Decision

The direction is reversed. `kedalio-core pair` on the server prints a code, and the owner types it in the consent page
their own app opened. Only that browser gets the redirect. Nothing is approved from elsewhere and no request waits in a
public queue.

- A code is eight symbols out of 31, lives ten minutes, works once, is stored hashed and is never logged. Each purpose
  (connect an app, or make the first passkey with `pair -passkey`) has one live code: a new one replaces the earlier one.
- `pair` prints only to a terminal, so that a code does not end up in a pipe, a log or an assistant's tool result. It
  refuses as root and once there is a passkey. It then waits and says who used the code, with the command that revokes.
- The page offers a narrower scope; `pair -scope` sets a ceiling. The client gets the narrowest of those two and what it
  already had, so a code never raises a client.
- `kedalio-core approve` exits with an explanation in every form. The `clients_approve` tool is gone from the list: there
  is nothing left to approve, and a live code handed to a model could be sent out by an injected instruction. Called by
  name, it refuses and says what to do, for this minor version.
- Codes are rows of the `approvals` table with purposes of their own. Rows an older version made, pending or approved,
  are read by nothing. No migration.

## Plain code or bound code

A code could be bound to one request: the page would show something, and the server would print a code good for that
request alone. A plain code is what is built. It needs less typing, and there is no queue that strangers can fill.

The price: **a pair code is a bearer key while it lives.** Whoever has it can use it for their own request. The code a
page showed before 1.14 opened nothing by itself; this one does.

## Guessing

31^8 is about 850,000,000,000 codes. At 10,000 guesses a second for the whole ten minutes, the chance of hitting the
live code is about 7 in a million. So the entropy alone stands against guessing: typing a code has no rate limit, which
behind an unconfigured proxy, where everyone looks alike, would refuse the owner's right code. A wrong guess only reads
the database, so guessing cannot stall writes.

## Consequences

- Scripts that used `approve` or `clients_approve` fail. A program with no browser uses the static token or
  `kedalio-core tokens create <name> -policy cloud`.
- Connecting needs a terminal on the server each time. A passkey removes that.
- Going back to 1.13.x brings the shown codes back.
- What is left with no passkey ([SECURITY.md](../../SECURITY.md)): the owner reads or sends the code to someone; a
  lookalike site asks for it and uses it on the real one; the owner opens a stranger's link and completes it with a code
  of their own. A passkey cannot be handed over this way.
