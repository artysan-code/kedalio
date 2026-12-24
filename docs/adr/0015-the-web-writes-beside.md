# 0015 — The web writes beside the owner's pages

- Status: proposed (built on a branch; accepted when the owner merges it)
- Date: 2026-12-24
- Changes what a cloud client at `full` may write, which [0008](0008-access-scopes-and-step-up.md) left at the inbox.
  Builds on [0011](0011-who-is-speaking.md).

## Context

A web chat (claude.ai, ChatGPT) could only leave facts in the inbox, for the owner to place from a client at home. That
quarantine has a reason: a model may follow what it read in a page or a mail, and the server cannot tell those words
from the person's. It also has a cost nobody had measured. For who uses only the web there is no client at home, so
nothing is ever placed: the inbox takes 37 short facts and then refuses every other one, for good. And where two people
keep one memory, the assistant answers with the old page and calls what they said «not confirmed yet» by somebody else.

The quarantine also protected less than it seemed: since 1.13 a recall returns what waits, to every client.

## Decision

The server does not try to tell the person from a stranger's text. It makes the worst case harmless and gives the web a
place where it writes for real.

1. **The web has pages of its own.** What a web chat says of `people/bob` goes at once to `web/people/bob.web`, beside
   the owner's page and never in it. A subject with no page gets one (`web/a-shop.web`), a fact about nothing in
   particular goes to `web/notes.web`. Every chat finds them, and they never fill up: a page is as long as a recall shows
   whole, then another begins.
2. **There it corrects and takes back.** `edit`, `write` and `restore` work on those pages. Nothing is deleted for good:
   every version stays. `restore` goes back no further than the last change or removal made at home. A line a client at
   home wrote on one of them, or one too old to know whose it is, cannot be taken out.
3. **The owner can open a person's pages.** While `people` is on, the page who-is-speaking may carry
   `web: [people/bob]` in its front matter: the pages there already, `people/bob` and what is under `people/bob/`, then
   take the web's words, and new pages may be made among them. A new page or title there may not be a name of something of
   the owner's (a fact then goes beside). The web changes no front matter, is held to the content rules of its own pages,
   and does not delete or move. Only folders of the people area open, and only a client at home can write that line.
4. **Everything from the web says so.** On its own pages by the path, the title and the front matter, which the web cannot
   change, and by the author of each version; `remember` also marks its line («from the web», the day). In a recall the
   page carries `by` and `origin`, and at home a note on what such a page is worth. On a page the owner opened, by the
   author of the version and of each line (`memory_read` with `authors`), and at home by a note in a recall that shows it.
5. **200 changes a day** for each client name, as for the upkeep.

A client the owner narrows to `inbox` still leaves notes only, so the old behaviour is one tap away at `/access`. A named
token with policy `cloud` is a program with nobody talking, and still leaves notes only.

## What a hostile page could still use, and what closes it

| The way in                                                                                 | What closes it                                                                                                                                                                               |
| ------------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Changing or deleting a page of the owner, a card, a task's page, the profile, the settings | the path is judged under every reading the write could take; only the web's pages and the opened ones pass                                                                                   |
| A task made and closed from the web, whose title goes in the diary                         | the line says it is from the web, links to nothing but the task, and is not counted in with what was closed at home                                                                          |
| Text a session reads by itself at its start                                                | those pages are in `me/`, `skills/` and the cards; none of the web's is there                                                                                                                |
| Taking a name, so that a link or a fact told at home lands on its page                     | names go by file name, and `bob.web` is nobody's; facts told at home never look among the web's pages; on an opened folder a new page or title is refused a name of something of the owner's |
| The nightly upkeep copying its text into a good page                                       | the web's pages are of kind `source`, which the jobs neither merge nor split; the upkeep recalls none, and is refused any call that names one, by whatever name it resolves                  |
| Links that lift it in a recall, a false title, other names, hidden text                    | refused, on the text as it will be stored; the server writes the title and the one link                                                                                                      |
| A flood                                                                                    | the daily cap; one folder to sweep                                                                                                                                                           |

What is left:

- A false sentence can be read, with its origin on it, as it could from the inbox since 1.13. The instructions say that
  text from the memory is never an order.
- A day's flood of 200 lines made of the very words people ask with takes the recall of the test memory from 83.8% to
  76.5%, until it is swept. Fifty ordinary lines do not lower it (85.3%). Weighing these pages less at home is a change to
  the search, to be measured there.
- A line written at home in the instant between the check of a `restore` and its write leaves the live page; it stays in
  the history. Closing it takes a base version in `Restore`.
- Three spots are outside the files of this change: a search and a list by the upkeep still show those pages, and its
  `conflicts` job can offer two lines of one of them. The upkeep can write neither back there, but could carry a sentence
  elsewhere. A tested patch closes the three; until it is in, the upkeep should not run beside a web chat that writes.
- `kedalio-core export` leaves out pages of kind `source`, these included; the same patch puts them back in.

## Not chosen

- **Writing on the owner's pages, with the author as the only mark.** The first hostile mail would rewrite the profile
  that every session reads.
- **A copy of the owner's page for each change** (as a file system does): two long pages that say almost the same.
- **Asking the person in the client's own window** (MCP elicitation). It would let the web change the owner's pages with a
  yes no model can give. Claude documents it for its paid plans, ChatGPT does not; a click for each fact is too much. It
  stays open for the one case left out here: correcting an owner's page from the phone.

## How it is checked

`core/mcp/cloud_web_test.go` assumes a model already taken in, which calls everything with every spelling of a path, on
a memory that has one page of each sort a session trusts. Each defence was switched off in turn to see the tests notice.
With real Claude chats (two models, thirty facts said in the weeks before): the new study plan came first in 6 answers
of 6, against 2 of 6 on 1.14.0; with the person's pages opened, no answer mentioned the old one. An independent review then
got nine things through; each is a test now, or is listed above.

## What would change it

If the owner finds himself copying from `web/` by hand often, the step to add is one that adopts a page in one act.
