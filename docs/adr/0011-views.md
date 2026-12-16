# 0011 — Views: areas of the memory divided by person

- Status: proposed
- Date: 2026-12-16
- Builds on [0008](0008-access-scopes-and-step-up.md) (scopes, step-up), [0009](0009-a-memory-that-learns.md) (it names this
  as "not decided here") and [0010](0010-the-local-page.md) (the local page). It changes none of them.

## Decision

The owner can set up optional **views**: a named group of areas of the memory for one person (a guest, a client, a
partner), plus a **common area** that every view sees. The feature is a switch in `core/features/registry.go`, off by
default. Prose says "view". In code, protocol and tables the word is already taken by saved task views
(`core/tasks/views.go`, `tasks_list view`) and by the read handle of the as-of snapshot (`core/mcp/asof.go`), so the
feature is called `circle` there.

1. **What a view is.** A set of folder prefixes, each ending at a folder boundary (`clients/example-com/`,
   `people/alice/`). A page belongs to a view when its path starts with one of them. Membership follows the path only:
   no front-matter key or link decides it, and a move into or out of a prefix changes it. The common area is one more
   set of prefixes. It starts **empty**: when the switch goes on, an undeclared caller sees nothing until the owner
   fills it. The definitions live in a table and are created or widened only by the CLI or a step-up page, never by an MCP tool:
   an owner's client (policy nil) can be steered by a poisoned page and cannot do a passkey step-up. Narrowing needs
   none. Adding a prefix to a view, or to the common area, is a widening and widens every access bound to it at once.
2. **Two ways to be in a view.**
   - _Declared in words._ The server is stateless (`Stateless: true` in `core/mcp/server.go`: no `Mcp-Session-Id`, one
     temporary session per request), and the local page speaks through one client session for all its tabs. So no
     conversation can be told apart from another one on the same access, and nothing is held: `speaking_with: <view>` is
     an argument of every read tool and of `session_start`, given per call. The assistant asks "who am I talking to?"
     and repeats the answer on each call. A call with no `speaking_with` sees only the common area. The core never
     infers the view from how someone writes. `owner` is a valid answer, but only for an access that is the owner's.
   - _Bound to an access._ A named token is created with policy `circle:<view>`, carried in `named_tokens.policy` like
     `ingest:<id>`. An OAuth client gets a row in a new binding table. A bound access is always in its view. A
     `speaking_with` that names another view is refused and logged. A passkey sign-in is the owner and cannot be bound:
     there is one person behind the sign-in ([0005](0005-memory-and-tasks.md)). Stdio and the owner's token are the
     owner. The upkeep token is the owner's agent and is not bound (see "What follows"). A calendar token is not
     bindable in this version.
3. **Who sees everything.** The owner's own client sees everything, as today: stdio, the owner token, and unbound
   OAuth clients at their scope. For these accesses the default with no `speaking_with` is `owner`, so turning the
   switch on changes nothing for the person who uses Kedalio alone and for their hooks. The default is the common area
   only for an access that is not the owner's. A declared narrower view on an owner's access is honoured: it is how
   the owner looks through a view (open question 5).
4. **What a declared view guarantees.** Focus and courtesy only, not security, but held to the same exit table below
   (a leak there is a bug, not a feature of a weaker promise). Answers are filtered so the assistant
   does not bring one client's pages into another's conversation by accident. A client that lies, or an instruction
   planted in a page ("declare view owner"), gets the wider view. The core records every declaration and every change
   as a row (day, access, view, count, first time) in the new table; the access, not a session, is the unit, because
   nothing tells conversations apart. A declaration wider than the access's usual one, or `owner` declared by an
   access that is not the owner's (which is refused), is marked as a **widening**, and the owner's next `session_start`
   on their own client says in one line how many widenings happened since the last one. Every answer under a view carries `"circle": "<name>"`, so the
   assistant cannot lose track.
5. **What a bound view guarantees.** It is enforced in the core by the same mechanism as scopes. The view
   lives in the request context, set by `authorized` from the binding row; it is not a field of the policy pointer
   (`core/mcp/policy.go`), because `serverFor` builds a server per policy pointer and treats an unknown one as the
   owner's (`core/mcp/features.go`). `policyOf` returns it whatever the client says. Each tool declares, next to
   its `ops` (`core/mcp/scope.go`), how it treats a view: `filtered`, `owner-only` (refused under any view), or
   undeclared, which is refused (as `scope.go` refuses an unclassified operation). A bound access has at most scope
   `inbox`: what it writes waits for the owner (`policy.waits`), and it can never move, delete, restore or save tasks.
   Binding an OAuth client, widening a binding, or widening a view or the common area, is a step-up act
   (`core/identity/stepup.go`); the hashed purpose holds the view's name, its complete prefix set after the change and
   the common area's prefix set, so an old step-up cannot ride on a later widening. Narrowing needs none, as in
   `/access`.
6. **Nothing outside leaves.** No answer, refusal, count, error or log line built for a caller in a view holds a byte
   of a page outside it: not its text, title, path, aka, author, revision or the fact that it exists. A path outside
   the view is answered **byte for byte** like a missing path. The path's prefix is checked **before** any lookup, so
   the check cannot depend on whether the page exists. A title, an aka or a card name is not a path: membership is
   tested on the resolved, cleaned path (after `CleanPath`), and the resolver (`MakeAkaResolver`) is built from in-view
   pages only, so an outside page can neither answer for a guest's name nor make it ambiguous. Prefix matching is a
   case-sensitive range or `substr` comparison, never SQL `LIKE`, which is ASCII case-insensitive here. The refusal for
   an outside path, a missing path and a project without a card has one text.
7. **Enforced in one place.** Tools read through `Store.In(circle)`, a read handle whose every query carries the
   prefix condition in SQL, before ranking and before any limit. The prefix set is an argument of `search.Options` (the
   full-text and vector index is a separate package) and of every raw query in `core/memory`, such as the graph's reads
   of `links` and `similar`. A test forbids a query on `s.db` or the index's `db` outside the handle. Notes and counts
   that cover the whole index (such as the "meaning partial: N of M chunks wait" note) are dropped or recomputed inside
   the view. Filtering each tool's output was rejected: a new tool or field would leak by default, and ranking would
   still see outside pages. The graph cache holds one graph per view (least recently used, a small bound), so a guest's
   calls neither evict the owner's graph nor force a rebuild of the whole memory.

### Areas, links, tasks and the diary

- **Links.** A page in the view keeps its own text, including a link it wrote to an outside page; that text is its
  own content. The core adds nothing about the target: `links` lists, `links.more` counts, resolved titles and graph
  neighbours come from in-view pages only.
- **Tasks and projects.** A project is in a view when its card's path is. A task is in a view when its project is, or
  when it has no project and its `about` page is. References to things outside the view (`about`, `related`, `parent`,
  `blocked_by`, `blocks`) are dropped from the answer, not masked. Saved task views (`views/`) are owner-only. `for`,
  `assigned_to` and `waiting_on` are free text, written by the owner, and are shown as written.
- **Owner-only areas.** The diary and its week pages, the inbox, the owner's own area (`Areas.Self`, profile and keep
  pages, `core/memory/keep.go`) and `views/` belong to no view and are not common unless the owner adds them.
  Collections (`memory_sources`) are owner-only unless a view lists them by id.

### Every exit point

| Point                                                                        | Where                                                                                                                            | What filters it                                                                                                                                                                                                                                                                                                                                                                               | Test that proves it                                                                            |
| ---------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| `memory_recall` recall                                                       | `mcp/memory.go`; `memory/recall.go` (graph, hubs, children, aka, FolderAka, episodes, records)                                   | candidates and graph built on `Store.In`; graph cache key gets the view                                                                                                                                                                                                                                                                                                                       | leak test; an outside hub that every seed links to does not change the order                   |
| `nearest` fallback, `unanswered`                                             | `mcp/memory.go`                                                                                                                  | nearest from the view; the question is still logged (owner reading)                                                                                                                                                                                                                                                                                                                           | outside near-match never appears                                                               |
| `memory_recall` search, `include_tasks`                                      | `mcp/memory.go`                                                                                                                  | SQL filter before `limit`                                                                                                                                                                                                                                                                                                                                                                     | `limit=N` returns N when the view holds N or more                                              |
| `memory_read` path/card/section/offset                                       | `mcp/memory.go`                                                                                                                  | prefix first; outside = missing                                                                                                                                                                                                                                                                                                                                                               | outside and missing answers compared byte for byte                                             |
| `memory_read` history/rev                                                    | same; moves store                                                                                                                | revisions only from the last move into the view; old outside paths hidden                                                                                                                                                                                                                                                                                                                     | page moved in: earlier revisions and paths absent                                              |
| `memory_read` authors                                                        | `mcp/authors.go`                                                                                                                 | authors other than owner and this access become "another author"                                                                                                                                                                                                                                                                                                                              | another bound token's name never appears                                                       |
| `memory_read` links                                                          | `mcp/memory.go` (links, `links.more`)                                                                                            | in-view targets only, counted after the filter                                                                                                                                                                                                                                                                                                                                                | count equals in-view links                                                                     |
| `memory_list` pages/folder/kind                                              | `mcp/memory.go`                                                                                                                  | `Store.In`; totals after the filter                                                                                                                                                                                                                                                                                                                                                           | leak test                                                                                      |
| `memory_list` collections/documents                                          | `mcp/sources.go`                                                                                                                 | by collection id in the view                                                                                                                                                                                                                                                                                                                                                                  | leak test                                                                                      |
| `memory_list` health/stats/due                                               | `mcp/memory.go`                                                                                                                  | bound: refused; declared: computed on the view                                                                                                                                                                                                                                                                                                                                                | leak test                                                                                      |
| `memory_list` activity/unanswered                                            | `mcp/activity.go`                                                                                                                | owner-only (policy nil); a declared view sees none (activity rows have no view and the `activity` tables get no step)                                                                                                                                                                                                                                                                         | leak test                                                                                      |
| Keep-rule, secret and similar-title refusals (`mcp/keep.go`, `mcp/rules.go`) | any write or `remember` of a guest                                                                                               | under any view the answer is "refused by the owner's rules": no blocked word, no keep-page path, no outside title                                                                                                                                                                                                                                                                             | a blocked word never comes back to a guest                                                     |
| `memory_write` all ops, replies and refusals                                 | `mcp/memory.go`; similar titles `mcp/rules.go` (returns path and title); `survives`/`kept_in` `mcp/upkeep.go`; `mcp/remember.go` | prefix before lookup; similar-title, `kept_in` and link checks against in-view pages; bound: only append/remember to the inbox, with no target computed or echoed                                                                                                                                                                                                                             | write with an outside title gets no similar-title hint                                         |
| `memory_delete`                                                              | `mcp/memory.go`, `mcp/sources.go`                                                                                                | needs full: refused when bound; declared: prefix rule                                                                                                                                                                                                                                                                                                                                         | leak test                                                                                      |
| `memory_sources`                                                             | `mcp/sources.go`                                                                                                                 | collection rule                                                                                                                                                                                                                                                                                                                                                                               | leak test                                                                                      |
| `tasks_brief/list/get/save`                                                  | `mcp/tasks.go`, `core/tasks`                                                                                                     | task rule above; `view`/`views` (saved) owner-only                                                                                                                                                                                                                                                                                                                                            | outside task refs absent                                                                       |
| `projects_link`                                                              | `mcp/link.go`                                                                                                                    | list: in-view projects; link/move/rename: owner-only                                                                                                                                                                                                                                                                                                                                          | leak test                                                                                      |
| `settings_get/set`                                                           | `mcp/settings.go`                                                                                                                | owner-only under a bound view; view definitions owner-only                                                                                                                                                                                                                                                                                                                                    | leak test                                                                                      |
| The shared inbox page                                                        | `mcp/append.go` (`appendWith`)                                                                                                   | a bound write is judged on its own entry, never on the whole page, and a refusal never quotes page-wide numbers (word limits, fullness); a per-access quota stops one guest filling the inbox for another                                                                                                                                                                                     | guest B cannot make guest A's append fail                                                      |
| `session_start`                                                              | `mcp/session.go` (card, inbox count, due, folder state)                                                                          | card only in the view; inbox count omitted; due filtered                                                                                                                                                                                                                                                                                                                                      | leak test                                                                                      |
| `memory_upkeep` and the upkeep agent                                         | `mcp/upkeep.go`, `mcp/upkeep_scope.go`                                                                                           | owner-only. `upkeepWrite` refuses a call whose path, `from`, `to`, `about` or `kept_in` span two views, or a view and the common area; the duplicate, conflict and hub worklists leave out cross-view pairs; a new hub takes the view of its source; a guest's inbox entry is stamped `circle:<name>` by the server (as `cloud:` is today, `mcp/cloud.go`) and is never offered to the upkeep | duplicate pair across views is not offered; inbox entry from view A cannot be placed in common |
| `clients_approve`, `/access`                                                 | `core/identity`                                                                                                                  | unchanged; binding is shown there                                                                                                                                                                                                                                                                                                                                                             | —                                                                                              |
| Activity log                                                                 | `core/activity/activity.go`                                                                                                      | rows hold paths: owner reading only                                                                                                                                                                                                                                                                                                                                                           | leak test                                                                                      |
| As of a day                                                                  | `core/memory/asof.go` (step 3 of this work)                                                                                      | the snapshot is keyed by path as of D, so visibility is the path on D only, tested against the view; it does not follow a page's identity across moves                                                                                                                                                                                                                                        | page moved in after D is absent on D                                                           |
| Reminders                                                                    | tasks about pages (step 4 of this work)                                                                                          | only tasks in the view, triggered only by in-view recalls                                                                                                                                                                                                                                                                                                                                     | outside task never in `reminders`                                                              |
| Import, ingest, inbox                                                        | `core/mirror/import.go`, `mcp/ingest.go`, `mcp/append.go`                                                                        | import: owner-only, pages land by path; ingest: its collection; inbox never readable under a view                                                                                                                                                                                                                                                                                             | leak test                                                                                      |
| Backups, export                                                              | `core/offsite`, `core/mirror/export.go`                                                                                          | owner-only and whole; no export per view                                                                                                                                                                                                                                                                                                                                                      | —                                                                                              |
| Calendar feed                                                                | `core/feed`                                                                                                                      | owner's, unchanged                                                                                                                                                                                                                                                                                                                                                                            | —                                                                                              |
| Local page                                                                   | `core/ui` (screens, server routes)                                                                                               | see below                                                                                                                                                                                                                                                                                                                                                                                     | UI under a view shows no canary                                                                |
| Tool list, instructions                                                      | `mcp/features.go`                                                                                                                | argument gated; sentence for the owner's client only                                                                                                                                                                                                                                                                                                                                          | golden lists unchanged when off                                                                |
| Errors, logs                                                                 | `slog` in `mcp/server.go`, `core/ui`                                                                                             | no path or title in a log line; masked errors                                                                                                                                                                                                                                                                                                                                                 | canary absent from captured logs                                                               |

**Accepted residual side channels.** Term statistics (document frequencies) and the `similar` neighbour sets are
computed on the whole memory, so they can change the order inside a view: a guest can learn how common an in-view word
is across the memory, not recover a word that appears only outside. `Score` and `Cosine` are never put in an answer
under a view (not even by `remember`). Response time grows with the whole
memory. Rate limits are shared. Sequential identifiers (task refs, if numbered) show how much is written elsewhere. All
are accepted. Counts, "N more" notes and cut-offs are always computed after the filter, never before.

### The local page

The page gains a view picker: a `speaking_with` on its fixed calls, chosen from the list the core returns, and checked
like any other input ([0010](0010-the-local-page.md) §1). Every screen shows a band "Looking through: alice". A declared
view only narrows what the page's own access allows. If the page's OAuth client is bound, the picker is locked to that
view. The neighbours and activity JSON routes take the same view.

## What follows

- **Off means invisible.** While the switch is off there is no `speaking_with` argument, no instructions sentence and
  no answer field. The golden tool lists (`core/mcp/testdata/tools_list_*.golden.json`) do not change, and one person
  using Kedalio alone sees no difference.
- **Off, or unreadable, never widens.** Bindings are checked whatever the switch says. A bound access is refused while
  the switch is off, and refused when the switches cannot be read (`core/features` then reads "none on"). A policy
  unknown to `serverFor` (`core/mcp/features.go`) must never fall back to the owner's tool list for a bound access.
- **Switch off or unreadable.** The binding table is read whatever the switch says, and an error reading it, or reading
  the switches, answers 503 for an access that has a binding or a stored declaration: never a fall-through to the
  scope's policy, which for a bound OAuth client would be a plain read of everything. A non-nil policy unknown to
  `serverFor` gets an empty tool list. A declared narrow view is never widened by the switch going off.
- **Migrations.** New tables (views, prefixes, bindings, declarations) go under their own migration name (`circles`).
  No step is appended to `identity` or `activity`, and nothing is dropped, renamed or retyped. The previous release must
  still start on a database this one opened; a test starts it. That release does not know `circle:` and refuses such a
  named token with 401, so named tokens fail closed. It ignores the binding table, so a **bound OAuth client sees
  everything at its scope** after a rollback. `SECURITY.md` and the release notes say so, as for 0008 §7 (open
  question 3).
- **The invariant test.** A fixture memory holds outside pages whose path, title, aka, body, author and collection
  contain unique canary strings. For every tool in `declaredTools()` (`core/mcp/scope.go`), every discriminator value
  and each of {bound, declared, undeclared}, the test calls the tool with arguments built from the canaries and in-view
  values. It fails if any canary byte is in a response, refusal, error, captured log line or `circle` log row, or if a
  tool is not classified. It also checks: outside path and missing path answer byte for byte the same; counts after the
  filter; a bound access with the switch off is refused; the upkeep's cross-view placement is refused.
- A `feat(protocol)` commit adds `speaking_with` and updates `plugin/skills/` (session-start asks "who am I talking
  to?").

## Not decided here

Views over sign-in identities other than the owner's, a guest writing at `full`, a per-view export or backup, binding
calendar tokens, per-view rules or profile pages, and hiding side channels beyond the ones listed above.

## Risks and open questions for the owner

1. **The name.** "View" is already used for saved task views. Should code and protocol use `circle`, or another word?
2. **The common area.** It starts empty (recommended). Or should the know-how area or the notes area be common from the
   start? Anything put there is read by every guest.
3. **Rollback.** Going back to the previous release opens bound OAuth clients to the whole memory. Accept it and
   document it, or let only named tokens be bound in the first version?
4. **Declared widening.** Is a log line and a count at the next `session_start` enough, or should declaring `owner`
   after a narrower view in the same session need an approval code ([0007](0007-approval-codes.md))?
5. **The owner's own text.** The core cannot see that a common page mentions a client. Also: the owner's own client
   keeps seeing everything by default, and a view is something it chooses to look through. Do you confirm both?
6. **Declared views per call.** Because the server keeps no conversation, the assistant must repeat who is speaking on
   every call, and a forgetful one falls back to the common area. Is that acceptable for a courtesy feature?
