<h1 align="center">
  <a href="https://kedalio.com">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="https://kedalio.com/assets/brand/lockup-large-dark.svg">
      <img src="https://kedalio.com/assets/brand/lockup-large.svg" width="260" alt="Kedalio">
    </picture>
  </a>
</h1>

**Tell one. They all know.** You settle something with Claude Code in the terminal. Then you open Claude on the web, or sit
at your other computer, and start from scratch. Kedalio is the memory they share: a self-hosted MCP memory server with your
notes and to-dos, in one encrypted file of yours.

[![ci](https://github.com/artysan-code/kedalio/actions/workflows/ci.yml/badge.svg?branch=development)](https://github.com/artysan-code/kedalio/actions/workflows/ci.yml)
[![latest release](https://img.shields.io/github/v/release/artysan-code/kedalio)](https://github.com/artysan-code/kedalio/releases/latest)
[![license: AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-blue)](LICENSE)

## The same question, somewhere else

One session of Claude Code hears a decision:

```text
you     Remember this: we decided to use Postgres for the invoices app, because the client already runs it.
claude  Saved to Kedalio, on a new page `invoices-app.md`: "Decided to use Postgres as the database for the
        invoices app, because the client already runs it."
```

Another one, in another folder, is asked about it:

```text
you     Which database are we using for the invoices app, and why?

        without Kedalio
claude  I don't know which database the invoices app uses, or why it was chosen. My memory directory has
        no saved notes, and the working directory is empty [...]

        with Kedalio
claude  The invoices app uses Postgres, because the client already runs it.
```

Then 20 made-up jobs, done three times each:

| The jobs that needed a memory                     | The memory Claude Code has | Kedalio, with its plugin |
| ------------------------------------------------- | -------------------------- | ------------------------ |
| another assistant had heard the fact (2 jobs)     | 0 of 6                     | 6 of 6                   |
| the same assistant had heard everything (14 jobs) | 42 of 42                   | 35 of 42                 |

The conversations are real, cut only where you see [...]. All of it is Claude Code with Sonnet, Kedalio 1.14.0, 24 December
2026; the other assistant was a second Claude. The other 4 jobs needed no memory and went well either way. Of the 7 lost by
Kedalio, 6 hung on a preference the request did not mention: it was in the memory, and the assistant had not found it.

## When you do not need it

- You use one assistant, on one computer: the memory it already has works better, and there is nothing to install.
- You only want to give it rules: write them in an `AGENTS.md`, in the project or in your home folder.
- You want every session recorded by itself: look at [claude-mem](https://github.com/thedotmack/claude-mem).
- You want notes you edit as files: look at [Basic Memory](https://github.com/basicmachines-co/basic-memory).
- You want it on the web or the phone with nothing to look after: that takes a server of yours.
- There are more of you. It is for one person and their assistants.

We installed five others and tried the same things on all of them: [where each one wins](https://kedalio.com/questions/compare/).

## Install

For the assistants on this computer. Linux and macOS:

```sh
curl -fsSL https://kedalio.com/get.sh | sh
```

Windows, in PowerShell (not Git Bash):

```powershell
irm https://github.com/artysan-code/kedalio/releases/latest/download/get.ps1 | iex
```

It checks the download against the published checksums and installs two programs, 33 MB, with no sudo and no account. If
Claude Code is there it offers its plugin; for the others it prints the lines to paste. Then tell your assistant:
**"Set up Kedalio with me"**.

Claude on the web and on your phone calls from the internet, so for that Kedalio also has to run where it can be reached: [a server of yours, or your computer behind a tunnel](docs/claude-ai-connector.md). Same program, same file.

### Install with one prompt

Paste this into Claude Code:

> Install Kedalio for me. Download https://kedalio.com/install.md with curl (do not summarize it with a web tool, the
> commands must be exact), read it, and follow it. Ask me before changing anything on another machine.

It asks whether to keep the data here or on a server, does the rest, and never reads your recovery code or token.

## What you get

- **One memory.** Markdown pages with links, history and an author, found by words or, with a local model, by meaning.
- **One to-do list.** Dates, steps, repeats, and what is waiting on whom, beside the notes.
- **One file.** SQLite, encrypted, on your disk. Encrypted and signed backups, to an S3 store too if you want.
- **Every client.** 15 tools over stdio or HTTPS with OAuth, 13.5 KB to read each session. [How to connect each one](docs/clients.md).
- **You decide.** An assistant saves what you ask it to or what it judges worth keeping; what looks like a key is refused, and
  saved text is handed over as data, never as instructions. No telemetry.

**What we have tried:** Linux, with Claude Code and with claude.ai, every day, and with Google's Antigravity command line (Gemini) in a
round of tests on an invented memory; Windows is checked by a machine at each change.
**Not yet:** macOS, Codex, Cursor and ChatGPT. They are set up from their documentation:
[tell us how it goes](https://github.com/artysan-code/kedalio/issues).

## Reference

<details>
<summary><b>The installer: read it first, upgrade, server, uninstall</b></summary>

The Linux and macOS script downloads the release for your system, checks it against the published checksums, puts `kedalio-core` and
`kedalio-restore` in `~/.local/bin` (no sudo) and, if Claude Code is installed, offers its plugin. Run again, it replaces the binaries with the latest release (that is how you upgrade); it never
touches your data folder. To read the script
before it runs, download it, read it, then run it:

```sh
curl -fsSL https://kedalio.com/get.sh -o get.sh
less get.sh
sh get.sh
```

On a server with Docker Compose, run it there with `sh get.sh --server https://kedalio.example.com`; it sets up
`~/kedalio` with a new token and starts nothing until you add `--start`. It never overwrites an existing `.env` or
`compose.yaml`. `sh get.sh --help` lists the rest.

To remove the binaries, run `sh get.sh --uninstall`. It deletes `kedalio-core` and `kedalio-restore` from `~/.local/bin`
(or `KEDALIO_BIN_DIR`) and says which of them were not there. It leaves your data folder (memory, recovery file), the
Claude Code plugin and any `~/kedalio` server folder or Docker volume alone; see
[docs/install.md](docs/install.md#6-remove-it) for those.

To build from a clone instead, use Docker Compose with `--build`, or `go build`.

A line that ends with `Installed …` or `Updated …` means it worked; if you see nothing like that, it did not (a missing
`curl` or certificate store looks like silence under `| sh`), and `kedalio-core version` tells what you have. On Windows the
programs go in `%LOCALAPPDATA%\Programs\Kedalio`.

"Set up Kedalio with me" is for Claude Code with the plugin: first one thing to remember, read back by a
second assistant, then what to bring from ChatGPT or Claude and two short questions. With another assistant, give it the link to the
[first-run guide](plugin/skills/first-run/SKILL.md) and the same sentence. Not a developer?
[docs/local.md](docs/local.md#claude-desktop) has the steps for Claude Desktop with the line to paste.

</details>

### Install by hand

<details>
<summary><b>Docker Compose, the single binary, or local with no server</b></summary>

Pick one. All three end at "Connect a client" below.

#### Prerequisites

- Docker with Compose, for the container path; nothing for the released binary; Go (the version in `go.mod`) to build
  from source.
- `openssl` (or any other way to make 32 random bytes of hex) for the token of a server.
- For a server that claude.ai or a phone reaches: a public https address (a domain with a reverse proxy, or a tunnel,
  see [docs/claude-ai-connector.md](docs/claude-ai-connector.md)).
- Claude Code with its `claude` command, to follow the plugin path.

#### a) Docker Compose on any machine or VPS

```sh
git clone https://github.com/artysan-code/kedalio.git && cd kedalio
echo "KEDALIO_CORE_TOKEN=$(openssl rand -hex 32)" > .env   # the bearer token: at least 32 characters, never committed
docker compose up -d
docker compose exec core cat /data/core/first-run.txt     # see "First run" below
curl -s "http://127.0.0.1:${KEDALIO_PORT:-8787}/health"   # {"status":"ok"}; the owner's bearer token also gets "version"
```

[compose.yaml](compose.yaml) pulls `ghcr.io/artysan-code/kedalio-core:latest`, keeps the data in a named volume and
binds the port to `127.0.0.1` only. The container's file system is read-only except `/data` and `/tmp`, and it has no
capabilities.

- `KEDALIO_IMAGE` picks another image, for example a tag: `KEDALIO_IMAGE=ghcr.io/artysan-code/kedalio-core:1.0.0`. The
  `compose.yaml` attached to a release already has its own tag.
- `docker compose up --build -d` builds the image from the clone (`core/image/Dockerfile`) instead of pulling it.
- `KEDALIO_PORT` is the port on this machine (default 8787).
- Behind a proxy or tunnel, uncomment `KEDALIO_CORE_PUBLIC_URL`, `KEDALIO_CORE_CLIENT_IP_HEADER` and
  `KEDALIO_CORE_TRUSTED_PROXIES` in `compose.yaml` and set them in `.env`. Behind a proxy, without the client-address header,
  every client shares the sign-in limits (see SECURITY.md).

#### b) The single binary

Download the archive for your system from the [GitHub releases](https://github.com/artysan-code/kedalio/releases) page:
`kedalio-<os>-<arch>.tar.gz` (`.zip` on Windows) for linux, darwin or windows on amd64 or arm64, with `SHA256SUMS` to
check it. It holds `kedalio-core` and `kedalio-restore`. Unpack it (`tar -xzf kedalio-<os>-<arch>.tar.gz` on Linux and
macOS, the `.zip` on Windows): it makes a `kedalio-<os>-<arch>/` folder. Run from there, or move the two binaries onto
your `PATH`. Then:

```sh
export KEDALIO_CORE_TOKEN=$(openssl rand -hex 32)   # keep it: clients use it
./kedalio-core -data ./data
```

It listens on `127.0.0.1:8787`, and the connector is at `/mcp`. Or build it: Go 1.27, `go build ./core/cmd/kedalio-core`.

#### c) Local, no server

Use it from Claude Code or Claude Desktop on your own computer, with nothing exposed: Claude starts `kedalio-core stdio`
itself. [Run it locally (Claude Code / Claude Desktop, no server)](docs/local.md).

</details>

### Connect a client

<details>
<summary><b>Claude Code with the plugin or without, claude.ai, the first sign-in</b></summary>

#### Claude Code, with the plugin

The plugin gives Claude Code the connection and the skills that teach it when to recall, save and close tasks. It also
installs a `SessionStart` hook: a short shell script that puts what the memory holds for the folder before
Claude from the first word, asked of the core on this computer, with no network and no secrets. Turn it off with
`"disableAllHooks": true` in your Claude Code settings, or disable the plugin (`claude plugin disable`). It is
in the marketplace `kedalio` of this repository, in two flavours; install one.

```sh
claude plugin marketplace add artysan-code/kedalio
# the core runs on this computer (stdio): no token, no port
claude plugin install kedalio-local@kedalio --config core_path="$HOME/.local/bin/kedalio-core" --config language=English
# or the core runs on a server with a public https address: sign in with your passkey or a code from the server, no token here
claude plugin install kedalio-server@kedalio --config server_url=https://kedalio.example.com/mcp
```

Then `claude mcp list` shows the server as `Connected` (`kedalio-local`) or `Needs authentication` (`kedalio-server`):
in the second case run `/mcp` in Claude Code, pick `kedalio` and start the sign-in. In the browser, sign in with your passkey or, with none,
run `docker compose exec core kedalio-core pair` on the server and type the code it prints in the page (see below).

#### Claude Code, with `claude mcp add`

Without the plugin, over HTTP with the bearer token (the connection only, no skills):

```sh
claude mcp add --transport http kedalio http://127.0.0.1:8787/mcp \
  --header "Authorization: Bearer $KEDALIO_CORE_TOKEN"
```

Put the real address where `127.0.0.1:8787` is when the core runs elsewhere (over https, see below). The local
stdio form is `claude mcp add kedalio -- kedalio-core stdio` ([docs/local.md](docs/local.md)).

#### claude.ai and other remote MCP clients

A remote client reaches the core from the internet, so it needs a public HTTPS URL, and the core must know it: start it
with `-public-url https://kedalio.example.com` (`KEDALIO_CORE_PUBLIC_URL`). It must be https (http is accepted only on
loopback) and it must not change later. That turns the OAuth server on; the client registers itself and you sign in with your
passkey or, with none, a code your server prints. The step-by-step for claude.ai, the Cloudflare and Tailscale tunnels, what a remote client may do and
how to revoke it: [docs/claude-ai-connector.md](docs/claude-ai-connector.md).

#### First run

The first start makes the instance key (`<data>/kek`) and writes `<data>/first-run.txt` (mode 0600, never the log): the
recovery code. Copy it to a password manager or other safe place, then delete the file. Without the key file or the
recovery code, the database and its backups cannot be read.

#### The first sign-in of a client

With a passkey, a client that connects for the first time asks you to sign in with it, and there are no codes
([0013](docs/adr/0013-codes-approve-nothing-with-a-passkey.md)). Without one, the client (claude.ai, Claude Code on a
server install) opens a page in your browser that asks for a code. Run this on your server, in the folder with
`compose.yaml` (without Docker, `kedalio-core pair`):

```sh
docker compose exec core kedalio-core pair
```

Type the code it prints in that page and press Connect. The terminal then says who used it and how to revoke it
([0014](docs/adr/0014-the-server-gives-the-code.md)). The page names the client, but that name is whatever the client
says. A code lives ten minutes and works once. Give it to nobody, not even an assistant, and close a page if someone
else sent you the link (see [SECURITY.md](SECURITY.md)). `-scope read` or `-scope inbox` limits what the client gets.

A passkey is the better way, and optional. To make the first, open `/setup` on your server's address, run the same
command with `-passkey` added, and type the code there. From then on a browser signs in with the passkey and connects a
client from the consent page, confirming each connection, and another passkey is added at `/setup` by confirming with one
you have. `kedalio-core passkeys list | remove <id>` shows and removes passkeys; with none left, codes work again.

</details>

### Backups and restore

<details>
<summary><b>How backups work, and how to restore one from a store or a folder</b></summary>

With `-backup-dir` the core keeps encrypted backups of the database (every 24 hours by default, the newest 14 kept; the
Compose file sets it to `/data/backups`, on the same volume, so it protects against a mistake but not a lost disk). With
`-backup-s3-endpoint` each backup also goes to an S3-compatible store (Cloudflare R2, Backblaze B2, MinIO, AWS S3).
Beside each backup sits a tag: its hash, size, time and the instance's fingerprint under an HMAC derived from the
instance key. Only `kedalio-restore`, from the S3-compatible store or a local backup folder (`-from`), checks it (see below): a changed,
truncated, renamed or foreign backup is detected there. `kedalio-core` does not check tags when it starts. `/health` always answers `status: ok` (or
`locked`); its `version` field and its `offsite_backup` field (`waiting`, `ok`, `stale` or `failing`) is shown only to a caller with the owner's bearer
token.

#### Restore from the store, on a new machine

Fetch a backup with `kedalio-restore` into a new, empty data folder, then start `kedalio-core` on it. A folder with
an older database's `core.db-wal`, `-shm` or `-journal` is refused: they would spoil the copy.

```sh
BACKUP_S3_ACCESS_KEY=... BACKUP_S3_SECRET_KEY=... KEDALIO_RECOVERY_CODE=... \
  kedalio-restore -endpoint https://<account>.r2.cloudflarestorage.com -bucket kedalio-backups -to ./data -list
```

Drop `-list` to fetch the newest backup (`-name` picks another; when the newest is dated up to 48 hours after this computer's clock nothing is chosen and `-name` is asked for; one further ahead is only fetched by name). `-prefix` and `-region` must match the core's
`-backup-s3-prefix` and `-backup-s3-region` if you changed them. It needs the recovery code in `KEDALIO_RECOVERY_CODE`
to check the tag. A backup older than the newest verified one is refused unless you pass `-allow-older`; a backup with
no tag (made before backups were signed) unless you pass `-allow-unsigned`. Both flags mean you vouch that the backup
is the one you expect. The folder `kedalio-restore` makes has `core.db` but no instance key, so `kedalio-core` starts
**locked**: it answers only `/health` and `/unlock`. Open it with the recovery code, read from the terminal so that it
is not in your shell history or in a process list:

```sh
read -rs CODE
printf '{"code":"%s"}' "$CODE" | curl -sS -X POST -H 'content-type: application/json' -d @- http://127.0.0.1:8787/unlock
```

The protections and their limits: [architecture.md](docs/architecture.md#backup-authentication-and-its-threat-model).

#### Restore from a local backup folder

A backup in `-backup-dir` is a file `core-<time>.db` (with a `core-<time>.db.tag` beside it). To have the tag checked,
restore it with `kedalio-restore -from <the folder>`: it needs no store settings or keys, only the recovery code in
`KEDALIO_RECOVERY_CODE`, and applies the same checks as the store restore (`-list`, `-name`, `-allow-older` and
`-allow-unsigned` work the same; `-from` cannot be combined with `-endpoint`, `-bucket`, `-region` or `-prefix`):

```sh
KEDALIO_RECOVERY_CODE=... kedalio-restore -from /path/to/backups -to ~/kedalio-restored
kedalio-core -data ~/kedalio-restored     # comes up locked: POST the recovery code to /unlock, as above
```

Copying a backup back by hand is not verified: nothing checks the tag. Stop the core, make a new,
empty data folder (never one holding an older `core.db-wal`, `-shm` or `-journal`), copy the backup into it as `core.db`, and copy the instance key `kek` from the old data folder next to it.
No `/unlock` is needed, because the key is there:

```sh
mkdir -p ~/kedalio-restored
cp /path/to/backups/core-<time>.db ~/kedalio-restored/core.db
cp /path/to/old-data/kek ~/kedalio-restored/kek
kedalio-core stdio -data ~/kedalio-restored        # or: kedalio-core -data ~/kedalio-restored
```

If the `kek` file is lost, start `kedalio-core` (server mode) on the folder without it: it comes up locked, and you
unlock it with the recovery code as above.

</details>

### Configuration

<details>
<summary><b>Every flag, variable and subcommand</b></summary>

Every flag has an environment twin, `KEDALIO_CORE_` plus the name in capitals with `_` for `-` (so `-public-url` is
`KEDALIO_CORE_PUBLIC_URL`), except where the table says otherwise. `kedalio-core -h` lists them all. A number or a
duration that does not parse in the environment stops the start and names the variable. `kedalio-core -version` prints
the version and exits (it is not in `-h`). `kedalio-core stdio` takes only `-data`, `-owner`, `-language`, `-timezone`,
`-embed-url`, `-embed-model`, `-backup-dir`, `-backup-every` and `-backup-keep`. Some subcommands do not start the core:
`kedalio-core clients [-data dir] list | revoke <client-id>`,
`kedalio-core pair [-data dir] [-scope read|inbox|full] [-passkey]` (prints a code, in a terminal only),
`kedalio-core passkeys [-data dir] list | remove [-yes] <id>` (removing one also signs every browser out) and
`kedalio-core revisions redact [-data dir] [-dry-run] (<path>@<rev> | <path>)+` and `kedalio-core revisions scan [-data dir]` (lists the older versions that look secret, never the value),
`kedalio-core stats [-data dir] [-json]` (the memory in numbers: pages and words per area and kind, database size, longest pages, weekly growth),
`kedalio-core audit [-data dir] [-cap n] [-json]` (orphans, broken links, long pages, pages with no opening sentence or last written by someone else than you, empty collections, documents no page cites; paths only, never text; a client gets the numbers and the audits that read no page text with `memory_list` `what=stats`),
`kedalio-core export [-data dir] -out <folder>` (every page as a Markdown file, with `projects.json` and a manifest of
sha256 sums, into a new or empty folder with owner-only permissions; it may run while the core runs, and the copy is plain
text: keep it as you keep the data),
`kedalio-core pack [-data dir] FILE` and `kedalio-core unpack [-data dir] FILE` (carry the whole memory, key included,
to [another computer](docs/local.md#moving-to-a-server-later)),
`kedalio-core import [-data dir] <folder>` (the inverse: an export goes into the database of a stopped core; it checks the
manifest first, applies the rules a memory write applies, never replaces a page, and exits non-zero when it skipped one).

| Flag or variable                                                  | What it does                                                                                                                                                                                                                                                                          |
| ----------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `KEDALIO_EMBED_API_KEY` (environment only)                        | Optional. The key of the embeddings server, sent to it as a Bearer token; never in an error, a log or an answer, and a memory write that holds it is refused. Also read by `stdio`. At least 8 characters; use it only with an `https` address or a loopback or compose-internal one. |
| `KEDALIO_CORE_TOKEN` (environment only)                           | Required for the server. The static bearer token, at least 32 characters (`openssl rand -hex 32`). Not used by `stdio`.                                                                                                                                                               |
| `KEDALIO_UPKEEP_TOKEN` (environment only)                         | Optional second bearer token, for an upkeep agent: what it writes is recorded as its own. Empty: none.                                                                                                                                                                                |
| `-data` (default `data`)                                          | Folder of the database (`core.db`) and the instance key (`kek`). The image uses `/data/core`. In `stdio` the default is the application data folder of your system.                                                                                                                   |
| `-listen` (default `127.0.0.1:8787`)                              | Address to listen on. The image listens on `0.0.0.0:8787`.                                                                                                                                                                                                                            |
| `-public-url`                                                     | The https origin the core is reached at. Turns OAuth (pair codes, optional passkey) on; empty: the static token only.                                                                                                                                                                 |
| `-client-ip-header`                                               | Header a proxy in front sets with the client's address (`x-forwarded-for`, `cf-connecting-ip`), for the rate limits.                                                                                                                                                                  |
| `-trusted-proxies`                                                | Comma-separated addresses or CIDRs of the proxies in front. With it set, the header counts only on a connection from one of them, and in `x-forwarded-for` the right-most address that is not a proxy is the client.                                                                  |
| `-language`                                                       | `English`, `Italian`, `Spanish`, `French`, `German` or `Portuguese` (or `en`, `it`, `es`, `fr`, `de`, `pt`), for a new database: the names of the memory's areas and the answers. Fixed when the database is made; English when empty.                                                |
| `-timezone` (alias `-zone`)                                       | IANA time zone: of a new database, else its own; given, it overrides the stored zone for that run. Empty: the host's (`TZ`; in Docker usually UTC).                                                                                                                                   |
| `-owner`, `-label`                                                | Your name for the instructions clients are given; a word clients read beside the address.                                                                                                                                                                                             |
| `-embed-url`, `-embed-model`                                      | An OpenAI-compatible embeddings server (a trailing slash is fine) and its model, for search by meaning; empty: search by words alone.                                                                                                                                                 |
| `-backup-dir`, `-backup-every`, `-backup-keep`                    | Folder of the backups, how often (default 24h, at least a minute) and how many are kept (default 14, at least 1). `KEDALIO_CORE_BACKUP_KEEP` and `KEDALIO_CORE_BACKUP_EVERY` are their environment twins.                                                                             |
| `-backup-s3-endpoint`, `-backup-s3-bucket`                        | An S3-compatible store the backups are also sent to, and its bucket. Empty endpoint: backups stay on this disk. Needs `-backup-dir`. Plain `http://` is refused unless the store is on loopback.                                                                                      |
| `-backup-s3-region`, `-backup-s3-prefix`, `-backup-s3-keep`       | Region (default `auto`), folder in the bucket (default `kedalio-core/`; a trailing `/` is added if missing), backups kept there (default 30).                                                                                                                                         |
| `BACKUP_S3_ACCESS_KEY`, `BACKUP_S3_SECRET_KEY` (environment only) | The store's keys. Never a flag, a file or a log.                                                                                                                                                                                                                                      |
| `KEDALIO_RECOVERY_CODE` (environment only)                        | Read by `kedalio-restore` only, to check a backup's tag.                                                                                                                                                                                                                              |
| `KEDALIO_PORT`, `KEDALIO_IMAGE`                                   | Read by `compose.yaml`, not by the core: the port on the host (default 8787) and the image to run.                                                                                                                                                                                    |

Behind a proxy or tunnel set `-client-ip-header` and `-trusted-proxies`, or every client looks like the proxy. Language and
time zone are the database's own: a `-language` that disagrees with the stored one is logged and ignored, since it would
move every path.

</details>

### Security notes

<details>
<summary><b>What protects what, and what does not</b></summary>

- One owner per instance. The core trusts its owner and the clients the owner connects; it is not multi-tenant.
- Clients sign in with the bearer token or with OAuth, and a new OAuth client is confirmed by the passkey at consent, or by a code from the server when there is none. The
  consent page shows where the client will be sent back to (scheme, host and port); the client's name is what the
  client says it is, so trust the address. A client registered with a remote redirect (claude.ai, ChatGPT) is a cloud
  client with a fixed, smaller policy: it can read, save tasks and put notes in an inbox that waits for you.
- The database is encrypted at rest with a key derived from the instance key in `<data>/kek`; a stolen volume that holds
  the key file gives both, so keep the recovery code elsewhere.
- The memory refuses to store what looks like a secret. Never put the token or keys in a page.
- Do not expose port 8787 as plain http. Put a tunnel or a TLS proxy in front, and set the proxy flags. The core warns
  at start when it sees a risky mix. With `-public-url` and no `-client-ip-header`, every client behind the proxy shares
  one rate-limit bucket, so one outsider can use up the sign-in limits for everyone. With `-client-ip-header` and no
  `-trusted-proxies`, anyone who reaches the core directly can choose the address the limits see, so the core must be
  reachable only through the proxy. Neither warning stops the start.
- No telemetry: the core sends no usage data or crash reports, and nothing is phoned home. Its only
  outgoing calls are the ones you turn on or ask for: `kedalio-core update`, which asks GitHub for the latest release and
  downloads it; the `updates` switch (off until you turn it on), which asks GitHub at most once a day whether a newer release
  exists and sends nothing but a generic client name; copies to the S3-compatible store set with `-backup-s3-endpoint`;
  requests to the embeddings server set with `-embed-url`; and the fetch of a web address you give when adding a
  document to a collection (private and loopback addresses refused). With none of them in use, it makes none.
- Reading a PDF stops at 2000 pages or 8 MiB of text; the rest is left out of the index without an error.

The full model, including what backups do not protect against: [docs/architecture.md](docs/architecture.md). To report a
vulnerability privately: [SECURITY.md](SECURITY.md).

</details>

## Documentation

[Install guide for an agent](docs/install.md) · [On your own computer](docs/local.md) · [Each client](docs/clients.md) ·
[claude.ai and tunnels](docs/claude-ai-connector.md) · [Nightly upkeep](docs/upkeep.md) ·
[Outside tools](docs/integrations.md) · [Upgrade](docs/upgrade.md) · [Troubleshooting](docs/troubleshooting.md) ·
[Architecture](docs/architecture.md) and [decisions](docs/adr/README.md)

[CONTRIBUTING.md](CONTRIBUTING.md) has how to build, test and send a change. [AGENTS.md](AGENTS.md) is how the
maintainer's agents work on it.

## License

Kedalio is free software under the GNU Affero General Public License, version 3 or (at your option) any later version
(SPDX: AGPL-3.0-or-later; [LICENSE](LICENSE)). Copyright (C) 2026 The Kedalio authors.
