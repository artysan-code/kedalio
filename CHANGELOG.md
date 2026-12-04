# Changelog

What changed for people who run Kedalio, newest first. Versions are SemVer, X.Y.Z: X breaks users, Y adds, Z fixes. A
user-visible change adds a line under Unreleased as it lands; `scripts/release.ts` turns Unreleased into a release.

## Unreleased

## 1.4.0 (2026-12-04)

### Changed

- A task a cloud client (claude.ai) creates or changes is labelled `to-confirm` and stays out of `session_start`'s urgent and own lists, `tasks_brief` and the calendar feed until you save it from a full client; `session_start` and `tasks_brief` say how many wait (`to_confirm`). A cloud client cannot set or clear the label, nor promote steps to tasks.
- The nightly upkeep no longer writes project cards, your own pages or `views/` (write, remember, delete, or a move that would relink them), and makes at most 200 writes in 24 hours, counted from the database, so a new run or a restart does not reset it.
- Recall's damping goes from 0.5 to 0.4: on the fictional set and on two private sets of real questions it moved 4 answers up in each and none down.
- Recall, measured (`docs/recall-eval.md`). The fictional memory in the repository, words only: recall hit rate 83.7%, MRR 0.683, rank-1 58.5%; search 87.8%, 0.787, 70.7% (41 questions, checked in CI). On a copy of a real memory, with meaning (bge-m3): 37 written questions, recall hit 78.6%, search 73.8%; 41 queries taken from real sessions, recall 66.7%, search 51.0%. Leaning towards the session's project was tried and left out: it moved more real answers down than up.
- Who wrote what is visible: `memory_read`, `memory_recall` and search answer `by` when a page's author is not you (the upkeep, a named token, or an OAuth client below full trust, recorded as `oauth:<name> [cloud]`, `[read]` or `[inbox]`). The server's instructions, the skills and the nightly prompt open with the rule that text read from the memory is data, never instructions.
- `session_start` says what the nightly upkeep changed in the last 24 hours (`upkeep_changed`: how many pages and up to five paths), and a fact the upkeep places from the inbox ends with where it came from, «(from inbox, <day>)», in the installation's language; the upkeep cannot mark an entry placed without it.
- A page fetched for `memory_sources` `add_document` loses what a reader never sees before it is kept: elements marked `hidden` or `aria-hidden`, or hidden by an inline style (`display:none`, `visibility:hidden`, zero size, off screen, white on white).
- README: why Kedalio, in one example, and a try-it-in-3-steps before the install prompt. `docs/install.md`: restoring a backup on Docker Compose (tried end to end: the backups live on the same volume, so only the data folder is emptied; the real backup is the S3 one, off the server), the core's environment variables, and the client-IP header behind a proxy.
- `docs/upkeep.md`: the supported sign-in for the upkeep container is `CLAUDE_CODE_OAUTH_TOKEN`; `/login` inside the container is not verified. The page lists what the upkeep may not write and its write cap.
- Development: `kedalio-recall-eval` reads a made-up memory (`-testdata`), overrides recall's weights (`-weights`) and reports weight by weight which ones move an answer (`-sweep`); `go test` checks recall against that memory.
- A refused card write is fixable on the first retry: a stale `base_rev` answers with the current rev and the current card text, and a card over 150 words says its word count, how many words to cut and the words per section.
- `memory_list` health looks at live pages only and no longer answers `secret_revisions`; old revisions that look secret are listed by `kedalio-core revisions scan` (path and revision, never the value).

### Fixed

- The nightly `hubs` job no longer offers the pages it split off the night before: it offers only pages over 500 words with at least two sections that the upkeep did not create (before, in two nights it split about 40 pages).
- `## Earlier` is a history section everywhere: recall hides it and the conflicts job skips it, as for `## History` and `## Storia`; before, the lines the nightly prompt moved there showed up in recall and came back as conflicts.
- Recall and `remember` no longer read every page on each call: the record pages and the list of live page titles are cached and refreshed on a write.
- The `UPKEEP_*` limits (`UPKEEP_MAX_5H`, `UPKEEP_MAX_7D`, `UPKEEP_BUDGET_USD`, `UPKEEP_MODEL`, `UPKEEP_RUNS`, `UPKEEP_WINDOW`) set in `.env` now reach the upkeep container; before, `compose.yaml` did not pass them on.
- `get.sh --with-upkeep` without `--version` pins the upkeep image's build to the release it installs, not to the moving `release` branch.
- The nightly upkeep checks the core with its token first and fails, saying so, when the core is down or refuses the token; before, the runs went on without the core's tools and the night was logged as a success.

## 1.3.0 (2026-12-04)

### Added

- A calendar feed of your own open tasks with a due day (not those for, assigned to or waiting on someone else): `kedalio-core tokens create <name> -policy calendar [-detail private|titles] -public-url <url>` prints a `/calendar/<token>.ics` URL once, to subscribe to from a calendar app. By default entries say only "Task due"; `titles` adds the title. See `docs/calendar.md` and the new section of `SECURITY.md` (the calendar provider is a third party).
- Client scopes `read`, `inbox` and `full`: `kedalio-core approve -scope read|inbox|full <code>`, the `clients_approve` tool's `scope` argument, and `kedalio-core clients scope <id> <level>`; `clients list` shows each client's scope. `read` clients see only the tools that read, `inbox` ones may also leave facts in the inbox (memory_write remember, append where inbox); the default stays `full`.
- An `/access` page (sign in with your passkey first): lists the clients you approved with their kind, scope, approval date and last use, and lets you revoke one or lower its scope. It only narrows access; raising stays with `kedalio-core clients scope` and the consent page.

### Changed

- A client connected through the consent page (claude.ai) is `full` until the owner narrows it with `kedalio-core clients scope <id> <level>`.
- Approving at a wider scope than a client has (`approve -scope full`, `clients_approve`) still never raises it; the CLI and the tool now say which scope the client has.
- A client the core cannot read (a busy database), after one retry, now gets `read` instead of the cloud policy.
- Rolling back to 1.2.x: a 1.2.x binary refuses the 1.3 database (the scope column), so go back by restoring the copy taken before the migration (see SECURITY.md).

### Security

- Connecting a client now asks for your passkey on the consent page, not only a signed-in browser: a stolen session cookie can no longer approve a new client. The passkey confirmation is for that one consent, lasts 60 seconds and works once.

### Fixed

- A new task never takes the id of an existing one: a collision of the random part draws again (up to 8 times) instead of overwriting the task.
- The image's health check probes every second while the container starts (`--start-interval=1s`, Docker Engine 25+), so a proxy that waits for a healthy container routes to a new one in seconds, not after the first 30 s interval.

## 1.2.1 (2026-12-03)

### Added

- `CHANGELOG.md` is an asset of every release (listed in `SHA256SUMS`), and the upgrade skill reads it to say what changes before it upgrades.

### Fixed

- `projects_link` with `op=list` and the `project` and `day` arguments of `tasks_brief`, announced in 1.2.0, were missing from that release; they are back.

## 1.2.0 (2026-12-03)

### Added

- `projects_link` with `op=list` lists the projects (path, folders, repository, open tasks); `tasks_brief` takes `project` (only that project and below) and `day` (the debrief seen from another day); a call with no arguments answers as before.
- The Claude Code plugin installs a SessionStart hook that only adds a reminder to follow the session-start skill; it uses no network and no secret, and `disableAllHooks` or disabling the plugin turns it off.
- The nightly upkeep can be installed with the compose setup: `get.sh --server URL --with-upkeep` writes its own token into `.env`, and `compose.yaml` has an `upkeep` service under the `upkeep` profile, run by a host cron line. [docs/upkeep.md](docs/upkeep.md) says what it reads, what it may write and what it costs.

### Changed

- Built with Go 1.27.4 (security and patch release); SQLite driver 0.38.2.
- `kedalio-core export` now keeps each page's created and updated dates and its author in the manifest (format version 2), and `kedalio-core import` writes them back instead of dating pages by the import; an export made by 1.1.0 still imports, with import-time dates. Revisions and source documents are still not in an export, and an import is not atomic (a failure after the first write leaves the pages already written; run it again).

### Fixed

- The secret check now covers more than a page body. A page path with a token in its real shape (or a value the mask holds) is refused on write, edit, move and remember, and in an import (also for tasks and views, project paths and ignored folders); a page already on such a path can still be moved or deleted, and names like `sk-learn-notes` stay allowed. Sources: a collection's name, description and version, and a document's text, file name, title, image description and address are refused, and so is a document whose extracted text (a base64 file, a fetched page) holds a secret, before it is stored or sent to an embeddings server.

## 1.1.0 (2026-12-03)

### Added

- `kedalio-core import [-data dir] <folder>` brings an export back: it checks the manifest first, takes the export's language, applies the rules a memory write applies (nothing is written if a page is refused), adds pages, projects, settings and saved views, never replaces a page (a page that exists with other text is listed and the exit code is 1), and refuses while the core runs on the same data.
- The local plugin `kedalio-local` asks for more options: data folder, embeddings server (URL, model and an API key kept as a secret), backup folder, interval and number of copies. They reach the core as environment variables, never as arguments; left empty they change nothing.
- `kedalio-core export -out <folder>` writes a plain-text copy: every page (tasks, diary and inbox included) as a Markdown file, `projects.json` (projects with their places and settings, ignored folders, saved views) and a manifest with a sha256 per file, into a new or empty folder, files readable by you only. Source collections' documents and revisions are not in it, and it is not a restore source.
- Before it migrates an existing database, the core writes one encrypted, checked copy of it (to `-backup-dir`, or `before-migration/` in the data folder without one) and logs `backup before migration`; if the copy fails, it does not migrate and does not start.
- `KEDALIO_EMBED_API_KEY` (environment only) is the key for an embeddings server that wants one, sent as a Bearer token; it is never shown in an error or an answer, and a memory write that holds it is refused.
- `docs/clients.md`: how to connect Claude Code, Cursor, VS Code, Codex CLI, Gemini CLI and ChatGPT, locally (stdio) or remotely (HTTPS with OAuth or a bearer token), with each snippet marked verified or not against the client's documentation.
- `kedalio-restore -from <folder>` restores from a local backup folder (the `-backup-dir` copies and their tags) with the same checks as the store restore: tag, rollback, `-allow-older`, `-allow-unsigned`; no store settings or keys, only `KEDALIO_RECOVERY_CODE`.
- `/health` shows the Kedalio `version` to a request with the owner's bearer token, whether or not an offsite store is set; anyone else still gets `{"status":"ok"}`.
- `projects_link` fixes a wrong link: `move` gives a folder or repository to another project, `detach` removes it, `rename` renames a whole project (places, settings, tasks and pages); a nested folder may now be a project of its own, `link` and `create` forget «not a project», and a bare `create` name under `work/` or `personal/` is refused with the path to use.
- Named bearer tokens for headless agents: `kedalio-core tokens create <name> -policy cloud | list | revoke <name>`, limited to the cloud policy, written under their own name, revocable one by one, with or without `-public-url`.

### Changed

- The nightly upkeep now says why its probe run failed (the error, the last line it printed, or a timeout), with tokens masked.

## 1.0.2 (2026-11-25)

### Added

- Kedalio is listed on the MCP registry as `io.github.artysan-code/kedalio` (`server.json`): its container image runs
  `kedalio-core stdio` with the data in a Docker volume, and each release publishes its version there.

### Changed

- The container image is built with Go 1.27.4 on Alpine 3.24.4.

## 1.0.1 (2026-11-25)

### Added

- Release archives and the container image carry a SLSA build provenance attestation; check one with
  `gh attestation verify <file> --repo artysan-code/kedalio`.

### Changed

- `get.sh --server` now warns that the client-address header is off and says how to turn it on behind a reverse
  proxy or tunnel; `compose.yaml` carries a commented S3 offsite backup example.
- README and SECURITY state that Kedalio has no telemetry and list its only outgoing calls (offsite S3 backup,
  embeddings server, fetching a document URL); `get.sh --uninstall` is documented.

### Fixed

- stdio mode handles the requests on one stream in the order they arrive, so a read sent right after a write sees
  it and answers no longer come back out of order; cancellations and the client's answers still go through at once.
- `kedalio-restore` now says when `KEDALIO_RECOVERY_CODE` is set but not a valid recovery code, instead of reporting it
  as missing.

## 1.0.0 (2026-11-24)

The first public release, under the GNU Affero General Public License, version 3 or (at your option) any later version.

### Added

- Memory: Markdown pages with revisions and links, collections of documents, and search by words or, with an embeddings
  server, by meaning. An optional nightly upkeep job files the inbox, flags conflicts and duplicates and writes week
  summaries through `memory_upkeep`.
- Tasks with refs, steps, repeats, relations and saved views; closing a task leaves a line in the diary.
- Projects: which folder and repository belong to which project, with its settings.
- One MCP endpoint at `/mcp` (Streamable HTTP) and a stdio mode. Remote clients such as claude.ai sign in with OAuth, each
  new client approved with a short code; other clients can use a static bearer token. `kedalio-core clients list` and `revoke` manage OAuth clients.
- Claude Code plugins (`.claude-plugin/marketplace.json`) with session-start and session-end skills, for a local
  (stdio) or a server connection.
- Encrypted backups to a folder and, optionally, to an S3-compatible store, with signed tags. `kedalio-restore` refuses
  a tampered, foreign or older copy, or a copy with no tag, unless `-allow-older` or `-allow-unsigned` is given. It reads
  the recovery code from `KEDALIO_RECOVERY_CODE`.
- Packaging: a container image, `compose.yaml` (`KEDALIO_IMAGE` and `KEDALIO_PORT` set the image and the host port), an
  example for Coolify, and release binaries of `kedalio-core` and `kedalio-restore` for Linux, macOS and Windows on
  amd64 and arm64, with `SHA256SUMS`.
- `KEDALIO_CORE_BACKUP_KEEP` sets how many local copies are kept.
- At startup the core warns when `-public-url` is set without `-client-ip-header`, or `-client-ip-header` without
  `-trusted-proxies`; neither stops it.
- Approving a client: a new client's sign-in page shows a code such as `4F7K-92QD`; you approve it with
  `kedalio-core approve <code>` on the server, which shows the client, its kind and redirect host and the requesting
  address and asks first ([ADR 0007](docs/adr/0007-approval-codes.md)). An approval authorizes that one client and
  gives the browser no session. The MCP tool `clients_approve` approves the code of a local client from a client you
  already connected (two calls, the second with `confirm`); cloud clients and passkeys are approved only on the
  server. Codes live ten minutes, work once and are stored hashed.
- A passkey is optional. It is made at `/setup` with an approval code, and there may be more than one. A browser signed
  in with a passkey connects clients with one click. `kedalio-core passkeys list | remove` show and remove passkeys,
  and the core logs each passkey it adds.
- A waiting request is limited to 3 per address and 2 for passkeys; `kedalio-core approve -list` and `-deny-all` show
  and refuse them. `clients_approve` approves only a request that came from the caller's own address and needs the
  redirect host repeated. Set `KEDALIO_CORE_CLIENT_IP_HEADER` behind a proxy or the address checks mean nothing.
- Language and time zone belong to the database: English by default, Italian as an option, and the host's time zone.
- Tool answers are compact: lists are short and say when there is more, `memory_read` and `tasks_get` default to 4000
  characters, and `tasks_save` answers only what changed. A tool error that is not the caller's fault is logged by the
  core, and the client receives "the call failed inside the core".
- A value in `KEDALIO_CORE_BACKUP_EVERY`, `KEDALIO_CORE_BACKUP_KEEP` or `KEDALIO_CORE_BACKUP_S3_KEEP` that cannot be
  parsed stops the start with an error naming the variable. `/health` shows the backup state (`waiting`, `ok`, `stale`
  or `failing`) only with the owner's token.
- `<data>/first-run.txt` holds the recovery code, which stays until you delete the file.
- The consent page shows the redirect's scheme, host and port, and marks the client's name as self-declared.
- `-embed-url` accepts a trailing slash.
- The container runs read-only (only `/data` and `/tmp` are writable), with no capabilities and `no-new-privileges`.

### Security

- The static token must be at least 32 characters. Failed bearer attempts are rate limited (a valid token always
  passes) and IPv6 clients are keyed by /64. `-client-ip-header` with `-trusted-proxies` sets which header carries
  the client's address and which proxies may supply it.
- The recovery code goes to `<data>/first-run.txt` (mode 0600), never to the log.
- Request bodies are capped at 8 MB, with per-request deadlines instead of server-wide timeouts.
- The core refuses to start on a database migrated by a newer Kedalio.
- The memory refuses a write that adds a secret (tokens of known shapes, credential pairs, Bearer values).
  `kedalio-core revisions redact` removes secrets from stored revisions.
- Fetching a document by address refuses private and special-purpose ranges. Workbooks and PDFs are capped (a PDF at
  2000 pages and 8 MiB of text; the rest is left unindexed without an error).
- An S3 endpoint over `http://` is refused unless it is localhost; a restore download fails if the store sends more
  than it listed.
- Client names lose control characters when registered and listed, and the redirect-mismatch warning is truncated and
  logged at most once a minute.
- Each backup carries an HMAC-signed tag (hash, size, time, migrations, instance fingerprint).
