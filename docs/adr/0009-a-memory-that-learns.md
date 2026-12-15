# 0009 — A memory that learns, and that its owner can see

- Status: accepted
- Date: 2026-12-16
- Amends [0005](0005-memory-and-tasks.md): "there is no app for the web or the phone" no longer excludes a page the
  owner opens on their own computer. The rest of 0005 stands.

## Decision

Kedalio stays a memory and a task list that every assistant of one person uses. It never acts: it sends nothing, decides
nothing and runs no model. Within that line it grows in four directions, each shipped alone and useful alone.

1. **Trust.** A page may say where it comes from (`origin`), when it was last checked (`checked`) and until when it holds
   (`until`), in its front matter; a line may be marked `(inferred)` when the owner did not say it. All are optional: a
   page without them is as valid as before. The core keeps a log of what was read and written, without the content; the
   text of a question is kept only when the memory had no answer, masked, for a limited time, and the owner can turn it
   off.
2. **Sight.** `kedalio-core ui` serves a page on the loopback of the owner's computer. It is a client like any other: it
   speaks MCP to a local core over stdio or to a server's `/mcp` after the normal sign-in. A server gets no new public
   route for it. It reads first; editing comes later, with the same `base_rev` check as any client.
3. **Know-how.** What an assistant learns while working may become a page of its own area, outside the project where it
   was learned. The assistant proposes, the owner confirms. The core refuses a know-how page that names a client or
   another name the owner listed. A confirmed procedure can be exported as an Agent Skill folder; the core neither writes
   skills by itself nor runs them.
4. **The right moment.** Reminders tied to a project or a subject come back when that project is opened or that subject
   is recalled. The owner's short profile and their rules on what not to keep are ordinary pages.

## What follows

- The server compares words, dates and numbers. Anything that needs meaning is the assistant's to judge: the core hands
  it the owner's rules and blocks only the exact words they list.
- The network stays off unless the owner turns it on. The check of a source is opt-in, reads only addresses the owner
  confirmed, uses the guarded fetcher that refuses private addresses, and flags a page without rewriting it.
- New tables get migration names of their own, never a step appended to an existing package: the previous release then
  still starts on a database the new code has opened. It does not know the new front matter, and its nightly upkeep may
  drop it; [upgrade.md](../upgrade.md) says so from the release that adds the keys.
- A change to recall stays only when it improves an answer of the kind it is for and no answer gets worse on any question
  set. Otherwise it is taken out.

## Not decided here

Access limited to some folders (another person, one client), publishing know-how to others, serving skills over MCP, and
the memory as it was on a given day.
