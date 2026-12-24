# The nightly memory upkeep

Optional, off by default. Once a night a small Claude Code run tidies the memory: it files inbox entries on the right
pages, makes room in pages near the length limit, summarizes long task logs and merges duplicates. The core already does the
upkeep that needs no model ([architecture.md](architecture.md#upkeep)); this is the part that needs one.

## What it reads and what leaves your machine

The run is `claude -p` on **your Claude subscription** ([deploy/upkeep/run.sh](../deploy/upkeep/run.sh)). Everything it
reads is sent to Anthropic as the prompt: do not turn it on if that is not acceptable for your memory.

- It reaches the core only through the MCP endpoint (`/mcp`) over the compose network, with its own token
  (`KEDALIO_UPKEEP_TOKEN`), and everything it writes is recorded under the author `upkeep`.
- It reads what the job in hand needs: the worklist (what is due), the inbox entries, the pages it is asked to place,
  merge or split (and `memory_recall` results for their subject), long task logs. Not the whole memory.
- Claude Code runs with no tools of its own (`--tools ""`, `--strict-mcp-config`): no shell, no files, no web. It can
  only call the core.
- The prompt it follows is [deploy/upkeep/nightly.md](../deploy/upkeep/nightly.md): read it, it is short.

## What it can and cannot write

Enforced in the core (`core/mcp/policy.go`), not only asked of the model:

- The upkeep token may call the reading tools, `memory_write`, `memory_delete` of pages and `memory_upkeep`.
- It may not restore anything, and may not write task pages (`tasks/t-….md`, which belong to the tasks tools), but it may
  edit a task's `log.md` to put a summary above its entries. It cannot edit or rewrite the inbox or diary days (they are
  only added to); the inbox is emptied only through `memory_upkeep`, once the entry stands on another page.
- It never writes project cards, the owner's own pages (the Self area) or `views/`: no write, remember or delete, and
  no move that would relink them.
- At most 200 writes in 24 hours, counted from the database, so a new run or a restart does not reset it. A move counts
  the pages it relinks.
- The hubs job offers only pages over 700 words (a page may hold 800) with at least two sections that the upkeep did not
  create. Until 2026-12-24 it offered them from 500: on a copy of a real memory, 291 of 726 pages were pieces the job had
  cut. With 214 of them put back where they came from and the same 42 questions asked, the right page came first 57 to
  64% of the times instead of 50 to 57% (`lab unsplit`, not in the repository).
- The duplicates job never offers a page of an archive folder (`archivio/`, `archive/`, … at any depth), and keeps the
  page more others link to.
- `## Earlier` is a history section, like `## History` and `## Storia`.
- No sentence is lost: every sentence a page loses must stand, word for word, on the page itself or on the pages named
  in `kept_in` (never the page being changed), or the write is refused.
- It cannot be used as a login: the token is not an OAuth token and opens no other door.

A bad run can still put a sentence on the wrong page. The backups ([README](../README.md)) are the safety net.

## Costs and limits

- Model `haiku`; one run costs about 0.01 USD of subscription usage. No per-token billing applies on a subscription,
  but the usage counts against your plan's windows.
- Core check: before anything else the script calls the core with the upkeep token, and the night fails, saying so,
  when the core is down or refuses the token (a run without the core's tools would otherwise look like a quiet night).
- Pace check: a one-turn probe reads the subscription's five-hour and weekly windows first, and the night is skipped
  when either is busy (defaults 50 % and 80 %: `UPKEEP_MAX_5H`, `UPKEEP_MAX_7D`). A window the probe does not report
  is not counted: the five-hour one is often missing, so `UPKEEP_MAX_7D` is the limit that always applies.
- Per run: `--max-budget-usd` (default 1, `UPKEEP_BUDGET_USD`) and a 700 s cap; at most 5 runs a night
  (`UPKEEP_RUNS`), each doing one job, and none starts if it could not finish inside 2400 s (`UPKEEP_WINDOW`). A failed
  run stops the night.
- Set these in `compose.yaml` under the `upkeep` service's `environment`, or in `.env` with a line added there.

## Install

On the server, with Docker Compose (the same machine as the core):

```sh
curl -fsSL https://kedalio.com/get.sh | sh -s -- --server https://kedalio.example.com --with-upkeep
```

`--with-upkeep` only prepares: it writes a second random token to `.env` (never printed) and builds and starts
nothing. For an installation you already have, add `KEDALIO_UPKEEP_TOKEN=<64 hex characters>` to `.env` yourself
(`openssl rand -hex 32`, at least 32 characters) and take `compose.yaml` from the current release; the core needs
`KEDALIO_UPKEEP_TOKEN` in its environment, which the new `compose.yaml` does.

Then, in the folder with `compose.yaml`:

```sh
docker compose up -d                                  # the core, now with the upkeep token
docker compose --profile upkeep build upkeep          # builds the image from deploy/upkeep
docker compose run --rm upkeep /upkeep/run.sh         # a first run by hand
```

`docker compose up` never starts the upkeep: it is in the profile `upkeep`. The image is built from the repository
(the release's `compose.yaml` has no `deploy/` folder beside it): from the `release` branch, or from the tag when
`--version` was given. From a clone, put `KEDALIO_UPKEEP_CONTEXT=deploy/upkeep` in `.env`.

### The one-time Claude Code login

The supported login is the token: on a computer where Claude Code is signed in, `claude setup-token`, and put the result
in `.env` as `CLAUDE_CODE_OAUTH_TOKEN=...` (a secret: a file only you can read, never in `compose.yaml`, a command line
or git).

Interactive `/login` inside the container (`docker compose run --rm -it upkeep claude`) is not verified: it may work,
but do not rely on it.

If the first run says the probe failed, the login is what is missing; if it says it cannot reach the core,
`KEDALIO_UPKEEP_TOKEN` is not the one the core was started with (restart the core after changing it), or the core is down.

### Schedule it

The container does not idle and has no scheduler of its own: a timer on the host starts it, once a night. A cron line
(`crontab -e`; adjust the folder; the time is the host's):

```
30 3 * * * cd "$HOME/kedalio" && /usr/bin/docker compose run --rm -T upkeep /upkeep/run.sh >>"$HOME/kedalio/upkeep.log" 2>&1
```

`-T` because cron has no terminal. The log holds one line per run (turns, cost) or the reason for a skipped or failed
night; it holds no token. Nothing rotates `upkeep.log`: add it to logrotate (or empty it now and then). A systemd timer works the same way.

## Turn it off

- Stop the schedule: remove the cron line.
- Remove what it uses: `docker compose rm -f upkeep`, the `upkeep-home` volume (the login; its full name
  starts with the compose project's name, find it with `docker volume ls`, and do not use `docker compose down -v`,
  which also removes the core's data), and the
  `KEDALIO_UPKEEP_TOKEN` and `CLAUDE_CODE_OAUTH_TOKEN` lines from `.env`; then `docker compose up -d` again, and the
  core stops accepting the upkeep token. Revoke the `setup-token` login from your Claude account if you made one.

What it already wrote stays: it is ordinary memory, recorded under the author `upkeep`.
