# 0016 — A second person has a Kedalio of their own

- Status: postponed (one memory for two is not built)
- Date: 2026-12-24
- Keeps «one owner per instance» ([0006](0006-public-release.md)). Takes away the case [0011](0011-who-is-speaking.md) was
  made for: two people on one assistant account.

## Context

0011 starts from two people who share one assistant account. Claude's consumer terms (section 2, in effect since
2025-10-08, read on 2026-12-24) forbid it: «You may not share your Account login information, Anthropic API key, or Account
credentials with anyone else or make your Account available to anyone else.» No exception for a family. Connecting
one's own account to a server somebody else runs is not forbidden.

So a second person comes with an account, and an app, of their own. Tried with two web clients on one instance:

- the server knew two clients, the memory did not: both wrote as «Claude [cloud]»;
- each read everything of the other, tasks included;
- «remember that I am allergic to nuts», said by the second person, never reached her page in 8 chats: 3 times it landed
  beside the owner's own page, 5 times the assistant asked who was speaking.

## Decision

1. **A second person gets an instance of their own**, on the same machine if the owner likes: 34 to 43 MB of memory each.
   Nothing to build: they are its owner, «me» is them, neither reads the other, and with
   [0017](0017-the-web-is-the-owner.md) the web alone is enough. They need no terminal: an address and a code.
2. **One memory for two stays possible, and says whose words are whose.** `kedalio-core pair -for Marta` makes a code to give
   away. The app it connects is named «Claude · Marta»: the author of every line,
   and «me» in her chats is Marta (8 chats of 8). The command says that she will read everything before the owner gives the code away.
3. **The name gives no right.** It opens no page and hides none. An app cannot bring one: what it called itself after the
   mark is cut when a code connects it.

Since [0017](0017-the-web-is-the-owner.md) a client on the web at `full` is the owner, this one too: her lines are told
apart by their author, and are not held back from what a session reads at its start.

## Not chosen

- **What each person may read, inside one memory.** It would have to hold in recall, search, links, lists, statistics and
  tasks, and one miss tells a secret. The owner turned it down twice; an instance each gives it whole.
- **An invitation by link.** Better than a code told by voice, but a page to build, and with a passkey on the instance it
  reopens what [0013](0013-codes-approve-nothing-with-a-passkey.md) closed.

## What is left

- With a passkey on the instance `pair` makes no codes, so a second person cannot join a shared memory by herself. The
  owner's passkey used in her browser would do it, and leave her signed in as the owner: not a way to suggest.
- The `people` feature still tells every assistant that two people use «this account», and asks who is speaking. For an app
  that has a name the answer is known.
