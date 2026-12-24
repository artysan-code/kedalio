# Architecture

Kedalio is one Go program, `core/cmd/kedalio-core`, and one encrypted SQLite database. It gives its owner's agents a
memory, a task list and a list of projects through one MCP connector. Nothing else runs: there is no app and no second
service. The decisions are [0005](adr/0005-memory-and-tasks.md), [0006](adr/0006-public-release.md) and, for where it
goes next, [0009](adr/0009-a-memory-that-learns.md); ADRs 0001 to 0004 are kept as history.

## The pieces

| Folder          | What it is                                                                                                                                    |
| --------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| `core/memory`   | Markdown pages with revisions, links, collections of documents, search by words and by meaning (`search/`).                                   |
| `core/tasks`    | Tasks with refs, steps, repeats, relations and saved views; closing one leaves a line in the diary.                                           |
| `core/projects` | Which folder and which repository belong to which project, and the project's settings.                                                        |
| `core/mcp`      | The connector: the tools below, over Streamable HTTP at `/mcp`, stateless; `/health`.                                                         |
| `core/identity` | OAuth for MCP clients (discovery, registration, token) and connecting new clients by a code from the server, or by passkey once there is one. |
| `core/instance` | Opens the database, runs the migrations, wires the above, runs the backups.                                                                   |
| `core/db`       | SQLite (pure Go) encrypted at rest, migrations, consistent copies.                                                                            |
| `core/vault`    | The instance key, its recovery code and the database key; hides known secret values in answers.                                               |
| `core/offsite`  | Sends each backup copy to an S3-compatible store; `kedalio-restore` brings one back.                                                          |
| `protocol/`     | The arguments of the tools: the contract with the connector's clients.                                                                        |
| `plugin/`       | The Claude Code plugin's skills (`.claude-plugin/marketplace.json` lists two plugins, local and server).                                      |
| `core/image/`   | The container image. `compose.yaml` runs it anywhere; `deploy/coolify/core.yaml` is one example for Coolify.                                  |

## The plugin

`.claude-plugin/marketplace.json` publishes two Claude Code plugins that share the skills in `plugin/skills/`:
`kedalio-local` runs `kedalio-core stdio` on the same computer (no token, no port) and `kedalio-server` connects to a
server's `/mcp` with OAuth. The skills name the tools below, so a change to a tool's name or arguments in `protocol/`
updates them in the same commit; `protocol/skills_test.go` checks the names.

## The tools

`memory_recall`, `memory_read`, `memory_list`, `memory_write`, `memory_delete`, `memory_sources`, `tasks_brief`,
`tasks_list`, `tasks_get`, `tasks_save`, `session_start`, `projects_link`, `settings_get`, `settings_set`,
and `memory_upkeep` (loaded only when asked for). Tool schemas are flat at the root (an operation choice is an `op` enum),
and a wrong argument is answered as `{errors: [{field, problem, fix}]}`. The whole list is held to a size in bytes
(`core/mcp/weight_test.go`), because every client pays for it in every session: a new argument makes room by shortening
another. `memory_recall` takes a `budget` of up to 12000 so that no client gets an error, and answers with at most 4000
tokens. `memory_read` with `authors` works out who wrote each line of a page, and when, from the revisions already kept (the last 200).

## The first fact, and what waits

`remember` with `about` naming the owner writes to the owner's page. With none yet it makes one in their area, titled
in the language of the installation («About me», `me/about-me.md`; «Chi sono», `io/chi-sono.md`), and a page named after
the owner that is made later wins over it. The upkeep never makes or writes it, and a cloud client's fact still waits
in the inbox.

The inbox is never a page of a `memory_recall` pack. The entries that match the question are answered apart, in
`waiting`: at most three `{day, text, from}`, the text cut at about 300 characters, `from` only for what a cloud client
or an ingest token left, which the owner has not confirmed (`core/mcp/recall_waiting.go`). Beside pages an entry must
hold half of the question's content words, alone one is enough; best match first, then newest. An answer with nothing
else and no match says how many entries wait. A question is not counted as unanswered when an entry holds half of its
content words. The upkeep never gets what a cloud client or a token left: it runs with nobody watching and could write it
on a page. `search` and `as_of` have no `waiting`.

## Skills

What an assistant learns while working and holds anywhere lives in the `skills` area (`competenze` in an Italian memory),
one page a subject, as [0009](adr/0009-a-memory-that-learns.md) says. The core has no model, so its guard is words and
shapes: a page there is refused when its title (or file name) is the name or another name of a page of kind entity or of a
project, when it has no `origin`, and when it holds an e-mail address, a phone number, an account or tax code, or three
lines of a chat. Whether a page really is about a subject, and what else is private, is for the assistant to judge and the
owner to confirm.

A rule the owner saved for themselves («from 15 to 19 only study») guides the assistant and never binds the owner. The core
enforces none of it; it says so in the instructions (`ownRules`) and beside the profile in `session_start` (`note`): remind
once, then do as asked. «Suspend my rules», or the plugin's `suspend-rules` skill, drops the reminders for one conversation;
nothing is stored. It never lifts a rule on what the assistant must ask before doing, nor anything the core refuses.

Two pages of the owner's own sit in their area: the rules on what not to keep (`me/what-not-to-keep`, `io/cosa-non-tenere`) and
a short profile (`me/short-profile`, `io/profilo-breve`). `session_start` hands the assistant the rules' text, the listed words, the
profile and the skills linked to the project. The core refuses a write, a task included, that brings one of the words the
rules list in their front matter `block` (whole words, case and accents ignored); the meaning of the rest is the assistant's
to judge, and it says in a line what it left out. A third page, `me/who-is-speaking` (`io/chi-parla`, `memory.PeoplePage`), is read only while the feature
`people` is on ([0011](adr/0011-who-is-speaking.md)): plain words saying who uses the account, handed over in the `people` key of
`session_start` (cut at the same 400 words, to every client that gets `session_start`, as the rules are; the feature's
instruction goes to every client a person talks through, the cloud ones included, not to the upkeep or an ingest token), or a one-line hint when it is missing. While off the answer is byte for byte
what it was. It keeps two people's memories from being mixed up and hides nothing; `remember` is not changed: the instruction has
the assistant pass `about` with the person's page.

## Upkeep

The core does the upkeep that needs no model; a nightly `claude -p` job does the rest through `memory_upkeep`.

- In the core: closures of tasks within 30 minutes share one diary line; the embedding lane, when idle, flags lines
  that look like the same fact with a different value (`fact_conflicts`); pages close in meaning or title are
  duplicate candidates; `start` reshapes up to 50 tasks to the current file shape.
- `memory_upkeep`: `worklist` (what is due per job: inbox, conflicts, duplicates, hubs, logs, weeks), `start` and
  `end` of a run (one at a time, open at most two hours; `session_start` shows the last), `dismiss` for a rejected
  candidate, `inbox_placed` to take inbox entries out once they live on other pages.
- The job uses its own token, `KEDALIO_UPKEEP_TOKEN` (at least 32 characters), and writes as `upkeep`. That author may
  call only the reading tools, `memory_write`, `memory_delete` of pages and `memory_upkeep`, may not restore, may
  not write task pages (a task's `log.md` it may edit, to sum a long one up), and cannot edit or rewrite the inbox or
  diary days. Every sentence a page loses must stand on the page itself or
  on the pages named in `kept_in` (never the page being changed), or the write is refused.
- A page's front matter may hold `origin`, `checked` and `until` ([ADR 0009](adr/0009-a-memory-that-learns.md)): recall
  counts a page past its `until` (a day in the account's zone) as it counts a superseded one and returns the three
  with the page; a write that brings a day that does not exist is refused. The upkeep may not remove or change them,
  `aka` or `status`, except where the page that keeps the text (`kept_in`) holds them as they are. A line ending
  `(inferred)` is shown as written; the mark is not a fact for `fact_conflicts` or the upkeep's sentence check.
  `memory_list what=due` lists, from one pass over the live pages (cloud and upkeep may ask, as with `health`), the pages past their
  `until` and those not checked for over 120 days or with an https `origin` and no `checked`; `session_start` counts them for the project.
- Marking diary days as summed up by a week page is behind a switch, off until measured on the recall eval.

## Cloud clients

An OAuth client registered with a redirect off this machine (claude.ai's connector, for its chats, Projects and cloud
Claude Code sessions; ChatGPT's) is a cloud client: `identity.Auth.ClientOf` says so from the registered redirects,
since a code only ever goes back to one of them, while the client's name is its own choice. A client registered only
with loopback redirects (Claude Code, the CLI plugins) is the owner, as is the static token. Where a cloud client runs
no local hook guards what it writes, so the server holds a fixed policy (`core/mcp/cloud.go`), in the same `policy`
struct as the upkeep's (`core/mcp/policy.go`):

- it may call the reading tools, `tasks_save` and `memory_write`, and its `tools/list` shows only those (a second SDK
  server, `getServer` picks it); the others are refused all the same if called by name;
- `tasks_save`: everything but `repeat` and `worked_by`;
- `memory_write` writes for real on the web's own pages only (`web/people/bob.web` beside `people/bob`): `remember` puts a
  line there, `edit`, `write` and `restore` work there; on a person's pages the owner opened (`web:` on who-is-speaking,
  while `people` is on) they work as from home. Everything else is refused, whatever the spelling of the path. Why and what
  it closes: [0015](adr/0015-the-web-writes-beside.md);
- the upkeep is kept from those pages: they are of kind `source`, it recalls none, and a call that names one is refused;
- `append` to the inbox, and every fact of a client narrowed to `inbox`, waits for the owner as before: the entry carries
  the line `why: cloud: from <client>, waits for the owner`, the upkeep's worklist skips it, and `session_start` counts it
  apart (`inbox.from_cloud`).

A headless agent that cannot do OAuth gets a named token instead: `kedalio-core tokens create <name> -policy cloud`
makes a `kdl_` bearer token, shown once, kept as its hash (`core/identity/tokens.go`, table `named_tokens`) and
revocable by name. It works with or without `-public-url`, takes the cloud policy (`tokenPolicies` in
`core/mcp/policy.go`) but for the web's own pages, since nobody is talking there: its facts wait in the inbox. It writes
as author `token:<name>`, which is never `upkeep`. A `kdl_` bearer is judged by that
store only, never by the OAuth checks.

There is no cap on how many cloud clients register: adding the connector takes the owner's passkey or, with none, a code from the server that the owner types.

## Secrets

The memory never keeps a secret: a write whose text the mask would change (a vault value, a token of a known shape, a
Bearer credential, a password in an address) is refused, and so is one that brings a credential-like `name = value` pair
(`vault.SecretPairs`, read as prose: `auth: OAuth` and `` token: `KEDALIO_CORE_TOKEN` `` pass, `password: hunter2` does
not). Only pairs the write brings count, so a page that already holds one stays editable. `tasks_save` checks its text
fields the same way. `memory_list what=health` lists the pages and older versions that look secret, by path only;
what to do with them is the owner's call.

## Signing in

A client reaches `/mcp` with a bearer token: the static `KEDALIO_CORE_TOKEN`, the upkeep job's `KEDALIO_UPKEEP_TOKEN`
(see Upkeep), a named `kdl_` token an operator made (see Cloud clients), or an access token the core issued through OAuth. With `-public-url` set the core is also an OAuth
authorization
server: a client registers itself and sends the owner to `/oauth/authorize`. With no passkey the page asks for a code,
which the owner gets from `kedalio-core pair` on the server (ADR 0014); only the browser that typed it gets the redirect,
and the client trades what it carries at `/oauth/token`. A browser with a passkey session sees the consent page instead,
and the passkey confirms that very connection (ADR 0008). A passkey is optional; the first is made at `/setup` with a
code from `kedalio-core pair -passkey`, and once there is one there are no codes and another passkey needs a step-up
(ADR 0013). Pair codes are rows in the `approvals` table, which is how the command, a separate process, reaches the
running core. The pages are Go templates in `core/identity`; they need nothing else served. A passkey proves who the
owner is; it does not unlock anything. A code proves only that whoever typed it was given it: see SECURITY.md.

## The database key

The database is encrypted with a key derived from the instance key, a file in the data folder (`<data>/kek`). The first
start makes it and writes the recovery code once to `<data>/first-run.txt` (mode 0600). A data folder that has the
database but no key file, a restored one for example, starts locked: the core answers `/health` (`{"status":"locked"}`)
and `POST /unlock` with `{"code": "<recovery code>"}` only, and opens when the code arrives. Without the file or the
code the database and its backups cannot be read.

## What «saved» means

A write is one transaction (the page, its revision, its links, the indexes), and the call answers after the commit is on the
disk: WAL with `synchronous=full`, one sync a commit. A killed process loses nothing it confirmed, nor does a power cut
(`core/db/powercut_test.go` runs the database on a disk that forgets whatever was not synced). A full disk refuses the write.

## The tasks between two calls

`tasks.Book.List` keeps the parsed tasks and reads again only the pages written since: the last row of `revisions`, where every
write, move, removal and restore adds one whichever process makes it, and `asof_epoch`, moved by what changes a page and adds no row
(a redaction, a stamp). Do not use `pragma data_version` for this: every commit moves it. The list a caller gets is its own; what the tasks hold is shared.

## Backups

`kedalio-core stdio` keeps copies in `daily-backups/` in the data folder by itself, the newest 5, one a day (`-backup-dir none` for none): whoever
starts it from a client sees no log, so a warning would reach no one. They cover a damaged file or a wrong deletion, not a lost disk. A server
makes copies only with `-backup-dir`, which `compose.yaml` sets. A copy dated in the future (a clock that was wrong) neither stops the next
ones nor counts in a rotation, and of the processes that find a copy due at once one makes it. The copy before a migration stays apart, in
`before-migration/`, unless the owner named a folder.

`-backup-dir` keeps still-encrypted copies of the database (`-backup-every`, `-backup-keep`). With
`-backup-s3-endpoint` each copy also goes to an S3-compatible store, using the environment variables
`BACKUP_S3_ACCESS_KEY` and `BACKUP_S3_SECRET_KEY`.

`/health` always answers `status` as `ok`, or `locked` while the core waits for the recovery code. With the owner's
token it also shows `version`, the Kedalio version of the running core (never to anyone else), and, with an offsite store,
`offsite_backup`, one of:

- `waiting`: no copy has reached the store yet;
- `ok`: a recent copy is on the store;
- `stale`: the last upload worked, but copies stopped arriving (the newest is older than two backup intervals);
- `failing`: the store refuses the uploads.

### Backup authentication and its threat model

Next to each copy sits `core-<time>.db.tag`: the copy's SHA-256, size, creation time, the migration versions inside it
and a fingerprint of the instance, under an HMAC-SHA256. The HMAC key is derived (HKDF) from the database key, which
is itself derived from the instance key: the raw key is never used, and the owner keeps no new secret. The tag goes to
the store beside the copy, before it, and is rotated with it. `kedalio-restore` needs the recovery code
(`KEDALIO_RECOVERY_CODE`, in the environment) and refuses a copy whose tag fails, whose name carries another time than
the signed one, or that belongs to another instance. It also refuses a copy older than the newest one the store holds
a valid tag for, unless `-allow-older` is given, and a copy with no tag (one made before tags existed) unless
`-allow-unsigned` is given, with a warning.

Protected: confidentiality (Adiantum) and integrity of copies: a byte changed, a copy truncated, renamed to look
newer, taken from another instance, and a rollback to an older copy while the newer one and its tag are still in the
store.

Not protected: anyone who holds the instance key can forge tags, and the `kek` file lies beside `core.db` by default,
so a stolen volume gives both and confidentiality and integrity both fall. Keep the backups away from the data
folder. An attacker who deletes the newest copy and its tag from the store leaves an older, valid pair that nothing
can tell from the newest: rollback detection works from what the store still holds, with no state outside it. An
unsigned copy is as trusted as the store it came from. A tag left in the store with no copy newer than the real ones
(a crash between the tag and the copy upload) counts as a newer copy: restoring the newest copy then needs
`-allow-older` until the next backup. The tag authenticates the file, not the owner's data: a bad import made by the
core itself is signed as well.

## Activity log

The core keeps a small log of what its clients read and wrote ([ADR 0009](adr/0009-a-memory-that-learns.md)), package
`core/activity`, tables `activity` and `activity_settings` under their own migration name «activity». A row is the time, the
author, the tool, the operation, up to three page paths, the outcome (ok, refused, error, or nothing for a recall that found
nothing relevant) and the milliseconds. **Never** the arguments or the text of a page. The one text kept is the question of a
`memory_recall` (either mode) the memory had no answer for: masked first, none at all if the mask would change it, cut to 200
characters, cleared after `days` days. Rows go after 90 days or beyond 50,000. The log is in the encrypted database, so also in
its backups. Recording is a bounded queue dropped when full, so it never slows or fails a call; one goroutine writes it once a
minute, when half a batch waits, when the log is read and at the end, not after each call: a commit makes every other connection
forget the pages it holds, and with one after each call the recall graph was never found still good. A crash loses at most a minute of the log. The owner reads it with `memory_list` `what` `activity` or `unanswered` (full-scope local client only; cloud clients, the
upkeep, named tokens and narrower scopes are refused). `what` `graph`, the pages and resolved links as compact arrays, read in one pass
by a client that draws the whole memory, is open to the owner and to every local client at any scope, read included (it shows nothing a read
client cannot read page by page); cloud clients, the upkeep and named tokens are refused. The log is set with `settings_set` key `activity`
(`{log?, questions?, days?}`; turning `log` off clears the table, `questions` off clears the stored texts). The evaluation tool
and the offline commands run without a log and write nothing.

## Feature switches

Memory, tasks and projects are always on; every other feature is a named switch in `core/features` (`Registry`, one entry
each, with a one-line explanation), **off** until the owner turns it on, so an upgrade turns nothing on. The switches are the
table `features` under the migration name «features». A tool or an argument marked with a feature (`tool.feature`,
`gated(...)` in `core/mcp`) is in `tools/list` only while it is on, a feature's instruction sentence is in the instructions
only then, and a call that still carries it while off is refused. The server a request gets is built per policy and set of
features on, and kept. The owner reads and sets them with `settings_get` / `settings_set` key `features` (`{name: bool}`,
all or none; owner's own client only).

## The memory as it was on a day

Behind the feature `asof`, `memory_recall` (modes recall and search) takes `as_of` (YYYY-MM-DD, in the owner's zone) and answers
from the memory as it was at the end of that day. Only `revisions` holds the past, so `core/memory/asof.go` builds a
**snapshot**: a second database in an encrypted temporary file under `<data>/asof/` (a random key kept in memory, the file
removed on eviction and at start-up) with, for each page, its highest revision written before the day ended, unless that is a
deletion (highest revision, not latest stamp: `SetStamps` moves the time of a revision). It holds `docs`, `links`, the words
index and the tasks' tables, so the unchanged recall and search run over it. It has no vectors (words only) and no collection
documents, and the answer says so, with the day in `as_of`. `AsOfCache` keeps at most two snapshots, builds each once however
many ask, drops one after ten minutes idle or an hour of life, and rebuilds a snapshot of today on every write and of a past
day after a redaction or a stamp, from any process (a one-row table `asof_epoch`, under its own migration name «asof», is bumped in that transaction). The ages of pages are approximate: a page's created day is its first saved revision. Builds run two at a time. Measured on a copy of a real memory (4.7k pages,
184 MB): the first question of a day takes about a second, later ones 20 ms, peak memory 67 MB (`docs/recall-eval.md`).

**Reminders** (feature `reminders`): while on, a `memory_recall` answer (not the search mode, not an empty question) adds a
`reminders` key built after the pages are fixed and the budget applied, so it changes neither ranking nor pages. It holds at
most three open tasks (todo, doing, waiting; not snoozed) whose `about` names a page of the answer (`tasks.Book.Reminders`,
one indexed query on `task_rels`, the overdue first, then by day, then by id); a task that is itself a page of the answer is
repeated only when its day is today or past. No task about those pages: no key. A narrowed client gets them only if its
policy may call `tasks_list` and `tasks_get`. Limits: the reminders are not counted in `tokens` (about 200 characters each, so a
very small budget is slightly exceeded); a task is matched by the last part of the page's path, as `tasks_list about` does;
aliases and hubs are not followed.

**Said otherwise** (feature `otherwise`, `core/mcp/otherwise.go`, `core/memory/said.go`): while on, the answer of a
`memory_write` (ops `write`, `edit` and `remember` that reached a page; not a card, the inbox, the diary, a task, an episode or a
source, not the upkeep) may carry `said_before`, up to three `{path, line}`: lines the memory already held that say what an
added line says (cosine from `ConflictSimilarity`, as the nightly conflicts) and differ in a number or a date
(`DiffersInNumber`, narrower than `DiffersInFact`, and a trailing `(YYYY-MM-DD)` stamp is not a difference). It runs after the
write has succeeded and only tells. At most five added lines are compared with the page's lines that stay on it and the fact
lines of the best five pages of the word search for each added line (at most ten pages; not history sections, episodes, sources, tasks,
or pages past their `until`). The model is asked only about the lines that could be reported, those with another number that
share a word, ten in all and a few to a request, since a small server takes over 0.1 s a line; the search and the model share
one budget of `embedWait / 2`. No model, a timeout or an error: no key and the write is as it was. A caller whose policy waits for the owner or may not call `memory_recall`
(a cloud client, an ingest token) is told nothing, so a client never learns lines it could not read. Nothing is queued: the
nightly conflicts are unchanged, and nothing runs while the feature is off.

**Updates** (`core/update`, feature `updates`): the one place the core asks the project's own release host anything. `kedalio-core
update` and the notice share the same fixed GitHub URLs (no setting or environment variable changes the host; a test
reaches a fake one through the HTTP client's transport). The command downloads the archive over https with size and time
limits, checks it against `SHA256SUMS`, unpacks only the two expected programs under names of its own, runs the new
core's `-version`, and swaps the two files in place (one exclusive lock in the folder for the whole run, released by the system if the process
dies; each new file renamed over the old one, which is kept as `.old` until the pair is whole, or moved aside on Windows;
undone from what the run recorded if any step fails; a marker file left by a cut-off run makes the next `update` repair the pair). The notice, while
the switch is on, claims the request in the background with one conditional upsert on `memory_meta` (`update_checked`: it
holds a stamp that frees the slot in an hour, and only a request that succeeded writes the full day, so several stdio
processes send one request a day between them and one that ends early costs an hour), asks in the background with a short timeout, keeps the tag it got
in `update_latest` only if it is a strict `vX.Y.Z`, and a session start words the sentence itself from that version. No
table or migration was added; neither `update` nor the notice's request sends the version, the address or anything of the owner.

## Migrations

Each package that owns tables migrates itself under its own name in `schema_versions` (`core/db`), in order, appending
steps and never editing them. Nothing drops a table or column, renames one or changes a type; adding a nullable column
or one with a default is allowed. A database made by a newer Kedalio is refused at start: upgrade the binary.
Tables of features that no longer exist can remain in an older database, unused.

## Decisions it keeps

- Flat input schemas: no top-level `oneOf`/`anyOf`, which the Claude API has rejected.
- Writes are recorded under the author who made them (`oauth:<client>` for an OAuth client), and the memory's writing
  rules (`core/mcp/rules.go`) refuse what an agent should not write without asking.
