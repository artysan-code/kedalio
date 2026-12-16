# 0011 — Who is speaking: one memory, two people on one account

- Status: accepted (agreed with the owner on 2026-12-16; built as the feature `people`, page `memory.PeoplePage`)
- Date: 2026-12-16
- Builds on [0009](0009-a-memory-that-learns.md). It replaces an earlier draft of this number, which divided the memory
  into enforced areas for guests and clients: too much machinery for what is needed. That draft is in the git history.

## Context

Some people share one assistant account. The memory then mixes them: a question about one's exam brings back the other's
projects, and a fact about one is saved as if it were about the other. Most owners use Kedalio alone and never meet this.

## Decision

An optional feature, `people`, in `core/features/registry.go`, off by default.

1. **One page says who they are.** `me/who-is-speaking` (`io/chi-parla` in an Italian memory) lists the people who use
   the account, what each usually talks about and where their pages are. The owner writes it with the assistant, in words:
   "Alice: chemistry, the university; her pages are under `people/alice/`". While the feature is on, its text comes with
   `session_start`, as the rules on what not to keep do.
2. **The assistant recognises, the core does not guess.** From what is being talked about the assistant works out who is
   speaking. When it is nobody on the page, or it could be either, it asks "who are you?" once and remembers the answer
   for that conversation. Someone who says who they are is believed.
3. **Until it knows, it saves nothing personal.** A fact about a person goes to that person's pages.
4. **Skills are for everyone.** The `skills` area (`competenze`) is the assistant's know-how and is used with whoever is
   speaking. What belongs to one person is brought up only with that person, unless they ask for it.

## What it is not

It is not privacy. It keeps two memories from being mixed up, and hides nothing: whoever uses the account can reach every
page, and can say they are someone else. The line shown where the feature is turned on says so. No bound accesses, locked
areas, approvals or new tables. Two people who need secrets from each other need two Kedalios.

## First step, and what would change it

The first version is the page, the switch and the instruction: no new tool argument, no filter in recall, no migration.
The assistant sees the path of every page it gets and leaves out the other person's. If trials with a real assistant show
it still mixes people up, the next step is an optional `person` on `memory_recall` that ranks that person's pages and the
common ones first; not before, because every tool argument is paid by every session.

## How it is checked

With a real assistant and an invented memory of two people: a question on one's subject, one on the other's, an unclear one
(it must ask), a fact to save before and after it knows who speaks, and a subject that belongs to a skill. With the feature
off, `session_start` and the tool list are byte for byte what they were.

Done on 2026-12-16 with Claude (two models, a fresh conversation each time) over the local server: fifteen conversations,
fourteen as wanted. It answered about the right person, asked before an unclear question or an unclear fact, saved the fact
on that person's page once told the name, and used a skill without asking. In one, asked what was planned for January, it
first said that no task was due and only then asked who was speaking. With the feature off the same sentence was saved as the
owner's. A cloud client gets the same instruction, but was not tried with a real one; a client that reads only the first
512 characters of the instructions (ChatGPT, Codex) may miss it.
