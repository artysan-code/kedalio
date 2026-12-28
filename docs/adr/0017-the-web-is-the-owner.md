# 0017 — A client on the web is the owner

- Status: proposed (built on a branch; accepted when the owner merges it)
- Date: 2026-12-28
- Supersedes [0015](0015-the-web-writes-beside.md). Changes what a cloud client at `full` may do, which
  [0008](0008-access-scopes-and-step-up.md) left at the inbox.

## Context

0015 let a web chat write, but beside the owner: on pages of its own, with a mark on its tasks that asked for a yes. The
owner's reason to drop that: the web and the computer are the same assistant working in two places. A client on the
computer reads other people's pages and mails too, and writes without any of those limits. And a client on the web is
not a stranger: the owner confirms it with the passkey, or with a code from the server.

## Decision

An OAuth client signed in from the web (claude.ai, ChatGPT, the phone) with scope `full` is the owner: the same tools and
the same calls as a client on the computer. It writes on any page, the profile, cards and settings, deletes, and saves
tasks with every field. There is no daily cap, no mark and nothing that waits for a yes. ChatGPT and any other remote
client at `full` are included.

What stays:

- The scopes. `/access` lowers a client to `inbox` or `read`, and such a client is not the owner: its author says so
  (`[cloud inbox]`, `[cloud read]`) and its facts wait in the inbox.
- The signature. What a web client at `full` writes is recorded as `oauth:<name> [cloud]`, in history and activity.
- The named `cloud` and `ingest` tokens, which are programs with nobody talking, and the upkeep token.
- The refusal of secrets, and the history of every page.
- The pages 0015 made under `web/` stay, as ordinary pages. The upkeep is still kept from them.

## What is given up

A sentence hidden in a page or a mail that fools a web chat can now reach any page or task of the memory, and can later
be followed by an assistant on the computer. A client on the computer could already do this. In our tests on 1.14.0 an
assistant ran a step a web chat had written, without a yes, 15 times in 24; the mark of 0015 brought that to 0 in 24.
The mark is gone, so that protection is gone too.

History keeps every version, so a bad change can be seen and undone by whoever notices it.

## Not chosen

- **Keeping 0015 as a setting.** Two behaviours to build, test and explain for one owner.
- **Keeping only the mark on tasks.** It asks the owner to confirm their own words whenever they spoke them on the web.

## What would change it

A case where text read in a web chat changed the memory and was followed, or a second person relying on the web being
held back. The first step would then be to lower that client at `/access`; the next, a way to ask for a yes that no model
can give by itself.
