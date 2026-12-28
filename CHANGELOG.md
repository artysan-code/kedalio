# Changelog

What changed for people who run Kedalio, newest first. Versions are SemVer, X.Y.Z: X breaks users, Y is a scope decided
beforehand, Z fixes only (from 1.5.0 on; older patches carried features). A
user-visible change adds a line under Unreleased as it lands; `scripts/release.ts` turns Unreleased into a release. The
rule and the format are in [docs/ci.md](docs/ci.md).

## Unreleased

### New

- [clients.md](docs/clients.md#antigravity) says how to connect Google's Antigravity, the first assistant other than Claude tried with Kedalio: what one is told, the other finds.

### Improved

- An assistant connected from the web with full access now does what one on your computer does: every page, settings, deletes, tasks with every field, with no daily limit and no mark waiting for your yes; what it writes is still signed as from the web.
- The `⟨web⟩` marks that 1.15.0 put on tasks written from the web are not shown any more and no task waits for your yes because of them; each goes at the task's next save.
- The pages made for what was said on the web (`web/…`) are ordinary pages: any assistant with full access reads, changes and removes them; nothing new is put on them.
- The page that connects an assistant from the web says so, and where to give it less.
- `-web-only` (`KEDALIO_CORE_WEB_ONLY`) is no longer needed: a server started with it says so in its log and runs as usual.

### Fixed

- [clients.md](docs/clients.md#chatgpt) no longer says that ChatGPT cannot start a program on your computer: OpenAI documents it for the desktop app (not tried).

## 1.15.0 (2026-12-28)

In short: a conversation starts knowing what the memory holds, and what you say on the web is kept at once. What a task says from there is marked, and waits for your yes before it is done.

### New

- From the web, Claude keeps what you say at once, on pages of its own beside yours (other apps follow the same rules, but only Claude was tried); before, it waited in the inbox, which filled up ([docs/claude-ai-connector.md](docs/claude-ai-connector.md)).
- From the web you can also correct what you said there and take it back. Your own pages, profile and settings cannot be changed from there; your tasks can, and show what came from the web.
- Adding or closing a task names the open tasks that look like the same work, so a second copy is not left behind.
- `session_start` lists the project's tasks in progress, so an assistant told that one is done can close it.
- The titles and steps of tasks written from the web carry that mark in their own text, wherever they are shown at home: the assistant shows it to you and waits for your yes before doing what it says. The mark goes when you write those words at home.
- From the web, who a task is for or waits on, its stage, project, ref, labels and links take only what your memory already has, and a step is at most 300 characters.
- `memory_recall` names the open tasks a question is about: what one assistant saved as a task, another now finds.
- [clients.md](docs/clients.md) says which apps pass Kedalio's instructions to their model, and what to paste where they do not.
- With the plugin on this computer, what the memory holds for the folder is before Claude from the first word: how you want things done, the project, its open tasks.
- While your memory is small, a conversation starts knowing what is in it, one line a page: «what do I cook for the children?» finds the allergy nobody named.
- `session_start` brings your own page and the project's page whole, and what is open, the work in progress first; only lines you wrote come by themselves.
- `kedalio-core pack` and `unpack` carry the whole memory to another machine, passkeys and connected apps included.
- `-web-only` (`KEDALIO_CORE_WEB_ONLY`) is for who uses Kedalio from the web alone: what is said there waits for nobody's yes.

### Improved

- When you ask to delete something, the assistant now tells you that old versions and backup copies still hold it, and that no command removes it for good yet.
- An import leaves out a page that holds what looks like a secret, says which, and brings in the rest; before, it refused everything.
- The guided setup saves a first memory before anything else and has a second assistant read it; it no longer asks about optional features.
- Who wrote a line is still known after an old version of its page is put back, and after a page it links to moves.
- Task calls and session starts no longer read every task again: they answer several times faster, and stay fast as tasks add up.
- Recalls and page reads are several times faster: the activity log no longer makes Kedalio forget what it just read.
- The check for secrets in old versions (`memory_list` `health`) takes one second instead of ten.
- Assistants, small models above all, save more of what you say in passing: the instructions now say when, and with what.
- Saving a fact shows what the page already said about it, so the line that no longer holds can be taken out.
- A search that finds no page says in which language the memory is written, so an assistant asks again before giving up.
- A page, a card or a task call that is nearly right is taken: a tenth over the limit, a missing title, `status: open`.
- What a call carries and the tool does not have is named in the answer; before, it was dropped in silence.
- `memory_upkeep` is listed only on a server that has the nightly upkeep.
- The diary names the tasks closed together, and the activity log the project a session opened and the task a call changed.
- A new project no longer makes the assistant ask you about its environments; they stay a setting for who wants them.
- `memory_recall` shows the words that match the question, a short page whole and a longer one by its passage: the answer is there far more often.
- `memory_recall` shows, of a page it has to cut, also a later line that says as much of the question: what replaced a fact is often there.
- `memory_recall` shows a long page whole, up to about 500 words, when no other page needs the room: what changed at its end is no longer cut away.
- `memory_recall` puts the live page of the project you name before its archived copy and the general know-how; what only an archive holds is still found.
- `memory_recall` also shows a page that matches the question only in meaning, when no link ties it to a stronger one.
- `memory_recall` says "nothing relevant" when the memory holds nothing about a question, also when a page's title shares a common word with it.

### Fixed

- Security: a document that expands beyond a limit is refused instead of tiring the server.
- Security: more keys, private keys and passwords in addresses are refused, and many passwords and codes said in words («the alarm code is 4471»). Not every one is recognized.
- A command run on a folder where Kedalio never started says so, instead of asking for a recovery code.
- A wrong date in a task, like 30 February, is refused, and one already on a page no longer gets in the way of the day's brief.
- The help for a task that is not there named a call that cannot be made.
- `memory_recall` ignored `include_tasks` without saying so, and a search missed a task that lacked one word of the question.
- A search showed the start of the page it found and not the line that matched.
- Two assistants that add to the diary or the inbox at the same moment are no longer told to read the page again.
- A task closed from the web says so in the diary.
- A plan, a list or a message you ask the assistant to write is no longer added to your tasks.
- A backup dated in the future (made while the clock was wrong) no longer passes for the newest in the external store; `kedalio-restore` without `-name` asks you to choose when it is up to 48 hours ahead of the computer's clock, and skips it, saying so, when it is further.
- Several assistants started at the same moment on a new install now all start, instead of some failing with `kek: file exists`.
- A long text pasted as the question no longer keeps `memory_recall` busy for minutes.
- The nightly upkeep no longer folds a live page into its archived copy: archived pages are left alone, and of two doubles the more linked one stays.
- The nightly upkeep no longer splits a page just because it passed 500 words: it makes room only near the 800 a page may hold.
- `memory_recall` says "nothing relevant" far less often about something it holds: with no embedding model this hid nearly half of the answers to long questions.

### Upgrading

- `kedalio-core browse` is gone: read your memory through your assistant, or as Markdown files with `kedalio-core export -out <folder>`.
- `kedalio-core skills export` is gone: `kedalio-core export` writes every page, skills included, as Markdown.
- The saved views of the tasks are gone: `tasks_list` no longer takes `view` or `views`. The pages under `views/` stay in your memory as ordinary pages.
- `memory_recall` no longer answers as of a past day (`as_of`) nor carries reminders, and `memory_list` no longer gives the map of the pages (`graph`).
- A connected claude.ai or ChatGPT starts writing on its own pages, under `web/`. To keep notes only, lower it to `inbox` at `/access`.
- Tokens with policy `cloud` still leave notes in the inbox only.

## 1.14.1 (2026-12-27)

In short: what you save survives a power cut, a missing memory no longer starts empty, and Kedalio on your computer keeps daily copies.

### Fixed

- Kedalio on your computer no longer runs without backups: it keeps five daily encrypted copies in `daily-backups` in its data folder; `-backup-dir none` turns them off.
- What an assistant says it saved is on the disk: a power cut no longer takes away the last writes.
- A page with an empty heading that ends in a space no longer stops the whole core, and a call that fails badly fails alone.
- Backups no longer stop without a word when the folder holds a copy dated in the future.
- With Claude Code, the first answer of a session no longer comes several seconds late.
- A memory whose database is missing no longer starts empty: Kedalio stops and says where the copies are.
- `kedalio-restore` refuses a folder with files left by an older database, which would spoil the restored copy.

## 1.14.0 (2026-12-22)

In short: with no passkey, you now connect an app by typing a code from your server. Nobody can ask you to approve theirs.

### New

- `kedalio-core pair` prints a one-time code that you type in your app's sign-in page, then says who used it.
- `kedalio-core pair -passkey` gives the code that makes your first passkey at `/setup`.

### Fixed

- Security: with no passkey, a stranger can no longer get in by asking you to approve their code.

### Upgrading

- `kedalio-core approve` and the `clients_approve` tool are gone, so scripts that use them fail; use `kedalio-core tokens create` instead.
- Sign-ins that are waiting during the update start again: reload the page.
- Connected clients keep working.
- Going back to 1.13.x brings back the weaker codes that the sign-in page shows.

## 1.13.1 (2026-12-22)

In short: if your server has a passkey, nobody gets in any more by having you approve a code.

### Fixed

- Security: once you have a passkey, approval codes no longer connect clients or add passkeys; a new client connects only with the passkey.

### Upgrading

- If you have a passkey, `kedalio-core approve` and `clients_approve` no longer connect clients, and scripts using them get an error.
- Connected clients keep working. Check `kedalio-core clients list` and `kedalio-core passkeys list` for anything you do not know.
- No passkey on your server? Make one at `/setup`: without it, a code approved by mistake still lets a stranger in.

## 1.13.0 (2026-12-22)

In short: on a new memory, the first thing you tell one assistant is now found by the others.

### New

- What was just said and is on no page yet now comes back from `memory_recall` as `waiting`, so a second assistant finds it.

### Improved

- Assistants are told to save lasting facts in Kedalio, shared by all of them, rather than in their own built-in memory.
- Assistants are told when to look: before answering about a person, a plan or a project.

### Fixed

- On a new memory, the first fact about you makes your own page («About me») instead of waiting in the inbox.

### Upgrading

- The Claude Code plugin changed too: `kedalio-core update` takes care of it, else run `claude plugin update kedalio-local@kedalio` (or `kedalio-server@kedalio`).

## 1.12.0 (2026-12-21)

In short: you can ask which assistant used your memory on a given day.

### New

- `memory_list` with `what: activity` takes `by` (part of the client's name; `cloud` for claude.ai) and `day`, to see one assistant's calls on one day.

## 1.11.1 (2026-12-21)

In short: a rule you set yourself no longer locks you out of your assistant, and a fact about «me» lands on your own page.

### Fixed

- A rule you saved for yourself, such as study hours, no longer locks you out: the assistant reminds you once, then does what you ask.
- «Suspend my rules» (in Claude Code also the plugin's `suspend-rules` skill) now works: your own limits are off for that conversation and back in the next one.
- Thanks to [Cromocon](https://github.com/Cromocon), who kindly tested this lockout from the inside: not on purpose, but very thoroughly.
- The nightly upkeep no longer gets the same items every night when it cannot or need not do them: your own long pages are not offered to split, and a week page that already stands or an inbox entry with nothing to place can be set aside (the entry stays in the inbox for you).
- `remember` about «me», «myself» or «io» writes on your own page; before, it made a page called «me», as the example on kedalio.com did.

## 1.11.0 (2026-12-19)

In short: when you save something the memory already says with another number or date, your assistant can tell you, if you turn it on.

### New

- A switch, `otherwise`, off until you turn it on: when you save a fact the memory already holds with another number or date, the assistant tells you what it said and where, and changes nothing.

## 1.10.0 (2026-12-19)

In short: tasks move between projects and projects merge, a fact about you or a project lands on its own page, and the browser page of 1.9.0 is gone.

### Fixed

- A task moves to another project when you give its id and the project, alone or with a log line; before, the project was ignored.
- Renaming a sub-project to its parent merges it into the parent, once the two cards are one.
- Renaming a project takes its own page along, and stops before anything moves when two tasks would end up with the same ref.
- `settings_set` takes the text "null" too, so every client can put a project's environments or session back to inheriting.
- A task whose project has no page yet links it inside the projects area, so following the link no longer makes a stray page outside it.
- A fact to remember about you goes to your own page, and one about a project to the project's page, not to a new page by that name.

### Upgrading

- `kedalio-core ui` is gone: the page in the browser was not ready to keep; read your memory with `kedalio-core browse` or your assistant.

## 1.9.0 (2026-12-17)

In short: a new page to look at your memory, a question in front and a 3D map behind it; updating with one command; and a switch for two people who share one assistant account.

### New

- `kedalio-core ui` is now a question with your memory behind it as a living 3D map: ask, then click outside to explore it, read only.
- Ask for the whole memory as a map of pages and the links between them (`memory_list` with `graph`, no page text), for your own client, read-only access is enough.
- `kedalio-core update` replaces the program with the latest release after asking (`-check` only compares, `-yes` skips the question), checking the download against `SHA256SUMS`, and updates the Claude Code plugin if it finds one.
- An `updates` switch, off until you turn it on: a session start says when a newer release exists, asking GitHub once a day at most and sending nothing about you.
- A `people` switch, off until you turn it on, for two people who share one assistant account: a page of your words (`me/who-is-speaking`) says who they are, and the assistant works out who is speaking, asks once when it cannot, and keeps each one's facts on their own pages. It keeps memories apart and hides nothing.

### Improved

- Every dependency is at its latest stable version (SQLite 3.55.0, Go 1.27.5, the MCP SDK 1.9.1, Alpine 3.25.0); a database made by 1.8.0 opens, and 1.8.0 opens it again afterwards.

### Upgrading

- Nothing to do by hand; the README's «no update checks» now reads «only the ones you turn on or ask for».

## 1.8.0 (2026-12-16)

In short: a memory you can check (where a page comes from, who wrote each line, what is past its date), skills and a short profile for your assistants, your memories brought in from ChatGPT and Claude, and a first page to look at it all in the browser.

### New

- `kedalio-core import-chat` brings what ChatGPT and Claude know about you (their export zips, the memories you copy from their settings) into the inbox, after a preview that writes nothing; secrets are left out and counted, and a second run adds nothing twice ([docs/import-chat.md](docs/import-chat.md)).
- A `first-run` skill for the plugin: after the install it asks a few short questions (alone or with others, language, what to bring from ChatGPT or Claude, which features to turn on) and saves a first memory a second assistant can read. `kedalio-core import-chat -clear` empties the inbox of what was brought once it stands on pages.
- `get.ps1`, the installer for Windows (PowerShell, no administrator rights; experimental: tested on CI's Windows machine only), and `kedalio-core version` as well as `-version`. The installers say whether they installed or updated, how to put the folder on `PATH`, and where the guides for other assistants are.
- Ask the memory as it was on a past day (`memory_recall` with `as_of`, a date): the pages and tasks as they stood at the end of that day, by words only and without collection documents. Off until you turn on `asof` in `settings_set` key `features`.
- A page may say where it comes from (`origin`), when it was checked (`checked`) and until when it holds (`until`); past that day it weighs less in recall.
- Ask which pages are past their date or not checked for months; a session start counts them for its project.
- A log of what clients read and wrote, never the content, and of questions the memory could not answer; you can turn it off.
- Ask who wrote each line of a page and on what day (`memory_read` with `authors`), worked out from the versions already kept.
- A `skills` area (`competenze` in an Italian memory) for what was learned and holds anywhere: a page about a subject, never titled as a person, a client or a project, citing names and results freely, keeping no e-mail address, phone number, chat or account. It says where it comes from (`origin`). The core only compares words and recognises these shapes; the assistant judges the meaning.
- `kedalio-core skills export` turns skills into Agent Skill folders (`SKILL.md`) for any client that reads them. It first lists the people, clients and projects they cite and writes only when run again with `-yes`.
- A page of rules on what not to keep (`me/what-not-to-keep`, `io/cosa-non-tenere`): its text reaches the assistant at a session start, and the exact words listed in its front matter `block` stop any write, task included. A refused write says why, and the assistant tells you in a line.
- A short profile (`me/short-profile`, `io/profilo-breve`, at most 250 words) comes with a session start, and so do the skills linked to the project and how many skills there are.
- `kedalio-core ui` opens a read-only page in your browser, on this computer or on your server, to search, read pages with who wrote each line, follow links, see what to check again, the questions without an answer and live activity; a first version in plain HTML, the look comes later.
- Reminders (a switch, off until you turn it on with `settings_set` key `features`): a recall that talks about a subject brings back, in a `reminders` key, up to three open tasks about it, the overdue first; a question about something else brings none, and the pages and their order do not change.

### Improved

- `kedalio-core stats` and `audit` now use the areas of any shipped language, not only Italian and English.
- Recall puts the page the search found first, or whose title holds the question's words, higher than a hub that many found pages link to: on a real memory two more answers moved up and none down.
- Recall puts a page of the skills area of any language (`skills`, `competenze`, ...) the search found ahead of the pages of a project that link to one another, so a general question asked from a new project finds the know-how first.

### Fixed

- The core (on this computer with `kedalio-core stdio`, and on a server) told assistants it was version 0.0.0; it now tells its real version.

## 1.7.0 (2026-12-09)

In short: a [[link]] now reaches a page by its other names too, not only by its path or file name.

### Improved

- A `[[link]]` now reaches the page that lists its text as another name (`aka`); a name two pages share stays unresolved.

## 1.6.0 (2026-12-08)

In short: browse your memory from a terminal, pages found through their hub's other names, and an Obsidian export that knows those names too.

### New

- `kedalio-core browse` reads your memory in a terminal, read only: search, open pages, follow links and backlinks, stats and audits.

### Improved

- Recall: a hub page's other names (`aka`) also lift its folder's subpages that hold the question's remaining words.
- `kedalio-core export` also writes a page's `aka:` names as `aliases:` for Obsidian; an import removes that line again.

## 1.5.0 (2026-12-07)

In short: databases in Spanish, French, German and Portuguese, numbers and checks on the state of your memory, pages found by other names, readable paths for titles in any script, tokens for outside tools that can only drop things in, and an export that opens as a graph in Obsidian.

### New

- A new database can be created in Spanish, French, German or Portuguese besides English and Italian (`-language es|fr|de|pt`); an existing database keeps its language, and a setting the core does not know only warns.
- In the new languages the sign-in pages are in English, and recall understands time words (yesterday, last week) only in English and Italian.
- `kedalio-core stats` prints pages and words per area and kind, the database size, the longest pages and weekly growth; `memory_list` `what=stats` gives a client the same, with the audits that need no page text.
- `kedalio-core audit` lists orphans, broken links, long pages, pages with no opening sentence, pages not last written by you, empty collections and uncited documents, paths only.
- A page can list other names in its front matter (`aka: [Qualificatore]`, up to 8); recall, search and `remember` find the page by them.
- A named token with policy `ingest` (`kedalio-core tokens create <name> -policy ingest -collection <id>`) only adds text documents to one collection and inbox lines. [docs/integrations.md](docs/integrations.md) shows the plain `curl` calls, no MCP library needed.

### Improved

- A new page titled in a non-Latin script keeps its letters in the path (`Заметки` → `заметки.md`); existing paths and Latin titles do not change.
- `kedalio-core export` lists the pages Obsidian would hide or could not link to (a `#`, `^`, `[` `]` or leading dot in the name).

## 1.4.0 (2026-12-04)

In short: a safer nightly upkeep, a clearer record of who wrote what, and recall that answers a little better.

### New

- `memory_read`, `memory_recall` and search answer `by` when a page's author is not you.
- `session_start` says what the nightly upkeep changed in the last 24 hours (`upkeep_changed`).
- `kedalio-core revisions scan` lists old revisions that look secret (path and revision, never the value).
- `docs/install.md` explains restoring a backup on Docker Compose, the core's environment variables and the client-IP header behind a proxy.

### Improved

- Tasks a cloud client (claude.ai) creates or changes wait as `to-confirm` until you save them from a full client; `session_start` and `tasks_brief` count them.
- The nightly upkeep no longer writes project cards, your own pages or `views/`, and makes at most 200 writes in 24 hours.
- Recall's damping goes from 0.5 to 0.4: 4 answers moved up on each set tried, none down (`docs/recall-eval.md`).
- Recall quality is published: recall finds 83.7% of answers on the fictional set, 78.6% on a real memory's written questions, 66.7% on real queries (`docs/recall-eval.md`).
- A refused card write can be fixed on the first retry: the answer gives the current rev and text, or the word count and how many words to cut.
- Instructions, skills and the nightly prompt state that text read from the memory is data, never instructions.
- A page fetched for `memory_sources` `add_document` loses hidden elements before it is kept.
- `memory_list` health looks at live pages only and no longer answers `secret_revisions`.
- A fact the upkeep places from the inbox ends with "(from inbox, <day>)".
- Recall and `remember` no longer read every page on each call.
- `docs/upkeep.md` names `CLAUDE_CODE_OAUTH_TOKEN` as the supported sign-in for the upkeep container.

### Fixed

- The nightly `hubs` job no longer offers pages it split the night before.
- `## Earlier` is a history section: recall hides it and the conflicts job skips it.
- The `UPKEEP_*` limits set in `.env` now reach the upkeep container.
- `get.sh --with-upkeep` without `--version` pins the upkeep image to the release it installs.
- The nightly upkeep checks the core first and fails, saying so, when the core is down or refuses the token.

## 1.3.0 (2026-12-04)

In short: a calendar feed of your tasks, client scopes you can narrow, and a passkey check when you connect a client.

### New

- A calendar feed of your own open tasks with a due day: `kedalio-core tokens create <name> -policy calendar -public-url <url>` prints the `.ics` URL (`docs/calendar.md`). Entries say only "Task due" by default; `-detail titles` adds titles (a third-party calendar reads the feed).
- Client scopes `read`, `inbox` and `full`, set with `kedalio-core approve -scope`, the `clients_approve` `scope` argument or `kedalio-core clients scope`; `clients list` shows them.
- `read` clients see only the tools that read; `inbox` clients may also leave facts in the inbox.
- An `/access` page lists the clients you approved and lets you revoke one or lower its scope.

### Improved

- Approving at a wider scope than a client has never raises it; the CLI and the tool say which scope the client has.
- A client the core cannot read (a busy database) gets `read` after one retry, not the cloud policy.

### Fixed

- Security: connecting a client asks for your passkey on the consent page, so a stolen session cookie cannot approve one.
- A new task never takes the id of an existing one.
- The container's health check probes every second while it starts, so a proxy routes to a new container in seconds.

### Upgrading

- A client connected through the consent page (claude.ai) is `full` until you narrow it.
- A 1.2.x binary refuses the 1.3 database: to go back, restore the copy taken before the migration (see SECURITY.md).

## 1.2.1 (2026-12-03)

In short: two fixes to 1.2.0.

### New

- `CHANGELOG.md` is an asset of every release, and the upgrade skill reads it to say what changes.

### Fixed

- `projects_link` `op=list` and the `project` and `day` arguments of `tasks_brief`, missing from 1.2.0, are back.

## 1.2.0 (2026-12-03)

In short: project listing, the nightly upkeep in the compose setup, richer exports and a wider secret check.

### New

- `projects_link` `op=list` lists projects; `tasks_brief` takes `project` and `day`.
- The Claude Code plugin adds a SessionStart hook that only reminds the session-start skill; it uses no network, and `disableAllHooks` turns it off.
- `get.sh --server URL --with-upkeep` installs the nightly upkeep with the compose setup (`docs/upkeep.md`).

### Improved

- `kedalio-core export` keeps each page's dates and author (format version 2), and `import` writes them back.
- An import is not atomic: after a failure, run it again.
- Built with Go 1.27.4 and SQLite driver 0.38.2.

### Fixed

- Security: the secret check now covers page paths and source collection and document fields, before anything is stored or sent to an embeddings server; a page already on such a path can still be moved or deleted.

### Upgrading

- An export made by 1.1.0 still imports, with import-time dates.

## 1.1.0 (2026-12-03)

In short: export and import, a copy before every migration, named tokens and more ways to connect clients.

### New

- `kedalio-core export -out <folder>` writes a plain-text copy of pages, projects and views, with a checksum per file; source documents and revisions are not in it, so it is not a restore source (backups are).
- `kedalio-core import <folder>` brings an export back, adds pages without replacing any, and refuses while the core runs.
- Before migrating an existing database the core writes one encrypted, checked copy; if that fails, it does not start.
- `kedalio-restore -from <folder>` restores from a local backup folder with the same checks as the store restore.
- `kedalio-core tokens create <name> -policy cloud` makes named, revocable bearer tokens for headless agents.
- `projects_link` fixes a wrong link with `move`, `detach` and `rename`; a nested folder may be a project of its own.
- `KEDALIO_EMBED_API_KEY` sets the key for an embeddings server; it is never shown and a write holding it is refused.
- `/health` shows the Kedalio `version` to a request with the owner's token.
- `docs/clients.md` explains connecting Claude Code, Cursor, VS Code, Codex CLI, Gemini CLI and ChatGPT.
- The local plugin asks for the data folder, embeddings server, backup folder, interval and number of copies.

### Improved

- The nightly upkeep says why its probe run failed.

## 1.0.2 (2026-11-25)

In short: Kedalio is on the MCP registry.

### New

- Kedalio is listed on the MCP registry as `io.github.artysan-code/kedalio`, run from its container image.

### Improved

- The container image is built with Go 1.27.4 on Alpine 3.24.4.

## 1.0.1 (2026-11-25)

In short: verifiable builds, clearer proxy setup and two stdio and restore fixes.

### New

- Release archives and the container image carry a SLSA build provenance attestation (`gh attestation verify`).

### Improved

- `get.sh --server` warns that the client-address header is off and how to turn it on behind a proxy; `compose.yaml` has an S3 backup example.
- README and SECURITY state there is no telemetry and list the only outgoing calls; `get.sh --uninstall` is documented.

### Fixed

- stdio mode handles requests in the order they arrive, so a read right after a write sees it.
- `kedalio-restore` says when `KEDALIO_RECOVERY_CODE` is set but not a valid recovery code.

## 1.0.0 (2026-11-24)

The first public release, under the GNU Affero General Public License, version 3 or (at your option) any later version.

In short: a memory, tasks and projects behind one MCP connector, with sign-in and encrypted backups.

### New

- Memory: Markdown pages with revisions and links, collections of documents, and search by words or, with an embeddings server, by meaning.
- An optional nightly upkeep files the inbox, flags conflicts and duplicates and writes week summaries.
- Tasks with refs, steps, repeats, relations and saved views; closing a task leaves a line in the diary.
- Projects: which folder and repository belong to which project, with its settings.
- One MCP endpoint at `/mcp` and a stdio mode; remote clients such as claude.ai sign in with OAuth, other clients can use a bearer token.
- Claude Code plugins with session-start and session-end skills, for a local or a server connection.
- Encrypted backups to a folder and optionally an S3-compatible store; `kedalio-restore` refuses a tampered, foreign or older copy.
- A container image, `compose.yaml`, a Coolify example and release binaries for Linux, macOS and Windows.
- A new client's sign-in page shows a code you approve with `kedalio-core approve <code>` on the server.
- A passkey is optional, made at `/setup`; a browser signed in with one connects clients with one click.
- Language (English or Italian) and time zone belong to the database.
- Tool answers are compact, and an internal tool error reaches the client as "the call failed inside the core".
- `KEDALIO_CORE_BACKUP_KEEP` sets how many local copies are kept.
- `/health` shows the backup state only with the owner's token.
- The container runs read-only, with no capabilities and `no-new-privileges`.

### Fixed

- Security: the static token must be at least 32 characters, and failed bearer attempts are rate limited.
- Security: the recovery code goes to `<data>/first-run.txt` (mode 0600), never to the log.
- Security: request bodies are capped at 8 MB.
- Security: the core refuses to start on a database migrated by a newer Kedalio.
- Security: the memory refuses a write that adds a secret; `kedalio-core revisions redact` cleans stored revisions.
- Security: fetching a document by address refuses private ranges, and workbooks and PDFs are capped (a PDF over 2000 pages or 8 MiB of text is kept unindexed, without an error).
- Security: an S3 endpoint over `http://` is refused unless it is localhost.
- Security: each backup carries an HMAC-signed tag.
- Security: a waiting approval request is limited per address, and `clients_approve` only approves a request from the caller's own address.

### Upgrading

- Behind a proxy, set `KEDALIO_CORE_CLIENT_IP_HEADER`, or the address checks mean nothing.
- A value in `KEDALIO_CORE_BACKUP_EVERY`, `KEDALIO_CORE_BACKUP_KEEP` or `KEDALIO_CORE_BACKUP_S3_KEEP` that cannot be parsed stops the start.
