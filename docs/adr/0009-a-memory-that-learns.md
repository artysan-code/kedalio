# 0009 — A memory that learns, and that its owner can see

- Status: accepted
- Date: 2026-12-16 (know-how corrected the same day: it forbade names; a skill may cite them, only its title may not be one)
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
2. **Sight** (withdrawn on 2026-12-17 with [0010](0010-the-local-page.md): the page shipped in 1.8.0 and 1.9.0 and was
   then removed). `kedalio-core ui` serves a page on the loopback of the owner's computer. It is a client like any other: it
   speaks MCP to a local core over stdio or to a server's `/mcp` after the normal sign-in. A server gets no new public
   route for it. It reads first; editing comes later, with the same `base_rev` check as any client.
3. **Know-how.** What an assistant learns while working may become a page of its own area (`skills`), outside the
   project where it was learned. The assistant proposes, the owner confirms. A skill is about a subject («project
   design», «WhatsApp and Meta»), never about a person, a client or a project: the core refuses a title that is the name
   or another name of a page of kind entity or of a project. The text may name them, who taught a method and the results
   that prove it («+20% on 10,000 leads»); an address, a phone number, a chat, an account or a credential stays out. A
   confirmed skill can be exported as an Agent Skill folder, after the names it cites are shown to the owner; the core
   neither writes skills by itself nor runs them.
4. **The right moment.** Reminders tied to a project or a subject come back when that project is opened or that subject
   is recalled. The owner's short profile and their rules on what not to keep are ordinary pages.

## What follows

- The server compares words, dates and numbers, and recognises a few shapes (an address, a phone number, a line of a chat).
  It has no model. Anything that needs meaning is the assistant's to judge: whether a page is about a subject or a
  person, whether a text is private in some other way, whether a rule of the owner's applies. The core hands the
  assistant the owner's rules and blocks only the exact words they list; a thing that falls under them is not saved, and
  the assistant tells the owner in a line.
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
