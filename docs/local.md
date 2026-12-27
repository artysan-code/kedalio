# Kedalio on your own computer

No server needed: Claude Code or Claude Desktop starts `kedalio-core` itself and talks to it over stdin and stdout.
It is the same program, the same tools and the same encrypted database as on a server; the person who runs the process
is the owner, so there is no HTTP port, no token and no passkey.

## Install

The quickest way is the one-prompt install in the [README](../README.md#install-with-one-prompt): Claude downloads the
release, checks it and connects Claude Code for you. By hand, take the archive for your system from the
[releases](https://github.com/artysan-code/kedalio/releases) page (`kedalio-<os>-<arch>.tar.gz`, `.zip` on Windows,
checked against `SHA256SUMS`) and put `kedalio-core` on your `PATH`, or build it (Go, see `go.mod` for the version):

```sh
go build -o ~/.local/bin/kedalio-core ./core/cmd/kedalio-core
```

Check it: `kedalio-core -version` prints the version, and `kedalio-core stdio -h` the flags. Where the client config below
says `kedalio-core`, a full path (`/home/alice/.local/bin/kedalio-core`) works the same, and is safer for Claude
Desktop, which does not read your shell's `PATH`.

## Claude Code

With the plugin, which also brings the skills that teach Claude when to recall, save and close tasks:

```sh
claude plugin marketplace add artysan-code/kedalio
claude plugin install kedalio-local@kedalio --config core_path=/home/alice/.local/bin/kedalio-core --config language=English
```

`core_path` is the full path of the binary and `language` is `English`, `Italian`, `Spanish`, `French`, `German` or `Portuguese` (or `en`, `it`, `es`, `fr`, `de`, `pt`); it counts only when the database
is made. `claude mcp list` then shows `plugin:kedalio-local:kedalio` as `Connected`.

The plugin also installs a `SessionStart` hook (`plugin/hooks/`). At startup, resume, clear and compact it runs a
short shell script that prints one message into Claude's context: what the memory holds for the folder (how you want
things done, the project's page and card, its open tasks), asked of the core on this computer with `kedalio-core hook`.
Only what you and your own assistants wrote is in it, never a line that came from the web. With no memory yet, or a server
install, it is a reminder to call `session_start`. It uses no network and holds no secret. To turn it
off, set `"disableAllHooks": true` in your Claude Code settings (this stops every hook, not only this one) or run
`claude plugin disable kedalio-local@kedalio` (this also stops the skills and the connection).

The plugin asks for these options, all but `core_path` and `language` optional; change them later in `/config` or by
installing again with `--config`:

| Option                        | What it sets                                                                                                                                       | Left empty                             |
| ----------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------- |
| `core_path`                   | full path of the `kedalio-core` binary                                                                                                             | `kedalio-core` from your `PATH`        |
| `language`                    | `English`, `Italian`, `Spanish`, `French`, `German` or `Portuguese` (or `en`, `it`, `es`, `fr`, `de`, `pt`), counts only when the database is made | English                                |
| `data_dir`                    | folder of the database and its key file (`-data`)                                                                                                  | the platform's application data folder |
| `embed_url`, `embed_model`    | an OpenAI-compatible embeddings server and its model; both are needed                                                                              | search by words alone                  |
| `embed_api_key`               | key for a server that wants one; secret, kept in the system credential store                                                                       | no key sent                            |
| `backup_dir`                  | folder for encrypted copies of the database (`-backup-dir`), ideally another disk; `none`: no copies                                               | `daily-backups` in the data folder     |
| `backup_every`, `backup_keep` | how often (`24h`, `30m`) and how many copies are kept; in `daily-backups` five at most                                                             | `24h` and `14`                         |

The plugin gives these to the core as environment variables (`KEDALIO_CORE_DATA`, `KEDALIO_CORE_EMBED_URL`,
`KEDALIO_CORE_BACKUP_DIR`, ...), never as arguments, so the embeddings key (`KEDALIO_EMBED_API_KEY`) does not show in a
process list; the core treats an empty variable as not set. The offsite (S3) backup is not offered here: stdio mode has
no such flags (see below).

Without the plugin, add the connection alone:

```sh
claude mcp add kedalio -- kedalio-core stdio
```

Everything after `--` is the command. Options go after `stdio`, for example
`claude mcp add kedalio -- kedalio-core stdio -data /home/alice/notes/kedalio -language Italian`. `-s user` makes it
available in every folder (the default, `local`, is this folder only for you).

To share it with a project instead, put a `.mcp.json` in the project folder:

```json
{
  "mcpServers": {
    "kedalio": {
      "command": "kedalio-core",
      "args": ["stdio"]
    }
  }
}
```

Do not put the recovery code or any key in that file; there is nothing secret in the config.

## Claude Desktop

Edit `claude_desktop_config.json` (Settings, Developer, Edit Config opens it) and restart Claude Desktop:

| System  | File                                                                |
| ------- | ------------------------------------------------------------------- |
| macOS   | `~/Library/Application Support/Claude/claude_desktop_config.json`   |
| Windows | `%AppData%\Claude\claude_desktop_config.json`                       |
| Linux   | `~/.config/Claude/claude_desktop_config.json` (not an official app) |

```json
{
  "mcpServers": {
    "kedalio": {
      "command": "/Users/alice/.local/bin/kedalio-core",
      "args": ["stdio"]
    }
  }
}
```

On Windows use `"command": "C:\\Users\\alice\\bin\\kedalio-core.exe"`.

## Where the data is

`kedalio-core stdio -data <folder>`, or, without `-data` (or `KEDALIO_CORE_DATA`), the folder an application of your
system keeps its data in:

| System  | Default folder                                          |
| ------- | ------------------------------------------------------- |
| Linux   | `$XDG_DATA_HOME/kedalio`, else `~/.local/share/kedalio` |
| macOS   | `~/Library/Application Support/Kedalio`                 |
| Windows | `%AppData%\Kedalio`                                     |

The folder is made on the first start, readable by you only. It holds `core.db` (the encrypted database), `kek` (the
key that opens it) and, until you delete it, `first-run.txt`.

The first start writes a recovery code to `first-run.txt` and says so on stderr (the client's log). Copy the code
somewhere safe, away from this computer, and delete the file; if an agent installed Kedalio for you, open it yourself;
the agent should not read it. The code is what unlocks the database if the `kek` file is
lost, and what reads a backup after a lost disk. Without the key file and without the code the data cannot be read.

The language and time zone of a new database are settled as on a server (`-language`, `-timezone`, else English and the
computer's zone) and stay with the database.

## What runs in the background

Only what the process needs while a client is connected, and it all ends when the client closes stdin or the process
gets SIGINT or SIGTERM; the database is then closed cleanly.

- Search indexing of what you write is part of each write, not a job.
- Embeddings run in the background only with `-embed-url` and `-embed-model` (an OpenAI-compatible server, for
  example a local one); without them search is by words alone. A server that wants a key gets it from the environment
  variable `KEDALIO_EMBED_API_KEY` (no flag), sent as a Bearer token (at least 8 characters, and only to an `https` address or a loopback or compose-internal one).
- Kedalio keeps an encrypted copy a day in `daily-backups` in the data folder, the newest five (`-backup-dir none` for
  none). They cover a damaged file, not a lost disk: with `-backup-dir <folder>` on another disk they go there, one when
  the last is older than `-backup-every` (a day), the newest `-backup-keep` kept. There are no offsite (S3) flags in
  stdio mode; copy the folder yourself, or run a server for that.
- Nothing listens on a port and nothing leaves the computer unless you set an embeddings URL, a source URL is fetched
  by a tool call, you run `kedalio-core update`, or you turned on the `updates` switch (off by default).

Stdout carries the protocol only; every log line goes to stderr.

## Two clients at once

Claude Desktop and Claude Code (or two windows) each start their own process on the same folder. SQLite serializes
their writes (a write waits up to 5 seconds for the other) and the first start of a new folder is safe with several
processes. The one cost is duplicated optional work: with `-embed-url` set, each process checks on its own. When a copy is
due, one process makes it. There are no lock files. Do not point two _different computers_ at a
folder on a network drive: SQLite's locking does not hold there.

## Restoring a backup

If `core.db` is missing but copies of it, or its `core.db-wal` or `core.db-journal`, are still there, Kedalio does not
start an empty memory: it stops, and its message (in the client's log) says where the newest copy is. It looks in `-backup-dir`, `daily-backups` and
`before-migration` in the data folder, on this computer only. To start empty on purpose, use a new data
folder, and a `-backup-dir` that holds no copies.

The copies are files `core-<time>.db`, in `daily-backups` or in your `-backup-dir`. To go back to one, close every client,
make a new, empty folder (files left by an older database, `core.db-wal`, `-shm` or `-journal`, would spoil the copy), copy
the backup into it as `core.db` and the `kek` file of the old folder beside it, and start on that folder
(`-data <folder>`). The `/unlock` step is for a server only: a folder with `core.db` and no `kek` does not open in
stdio mode (see below). Copying a file by hand is not verified: only `kedalio-restore` checks a backup's tag, and
`kedalio-restore -from <the backup folder> -to <new folder>` does it without any store (it needs the recovery code in
`KEDALIO_RECOVERY_CODE`; the folder it makes starts locked and is opened with `/unlock`). Details and the restore from an S3 store: [README](../README.md#backups-and-restore).

## A plain-text copy

`kedalio-core export -data <folder> -out <new-folder>` writes every page as a Markdown file (tasks, diary and inbox
included), `projects.json` and `kedalio-export.json`, a manifest with a sha256 per file. It may run while a client is
open, reads one moment of the data, and refuses a folder that is not new or empty. The files are readable by you only
and are plain text, so keep the copy as you keep the data. It is not a backup to restore from: documents of source
collections and revisions are not in it.

`kedalio-core import -data <folder> <export-folder>` is the inverse. Stop the core on that data first (the command holds
the database exclusively and refuses while a core runs), and start it once before (a new instance needs its key file). The
export is checked against its manifest before anything is read: a changed, missing or extra file, or a format this version
does not know, refuses the whole import. The database takes the export's language. Every page then passes the rules a memory
write applies (the title and length rules, the diary's names); if any page is refused, nothing is written. A page or a project
entry that holds what looks like a secret is left out and listed, without showing the secret, and the rest goes in. A page
that exists with other text is left as it is and listed, and the command ends with an error: there is no overwrite. One that
exists with the same text is nothing to do. Places, settings and ignored folders of `projects.json` are added the same way.
An export (format 2) keeps each page's created and updated dates and its author in the manifest, and an import writes
them back; an export made by 1.1.0 (format 1) has none, and its pages are dated by the import. Not in an export, and so
not brought back: revisions (a page starts again at its first one) and the documents of source collections. The import
is not atomic: all checks run before the first write, but a failure after that (a full disk, a killed process) leaves the
pages already written in place. Run it again: pages that are there with the same text are nothing to do.

### Open the export in Obsidian

The export is a vault as it is: Markdown files, `[[links]]` as Obsidian writes them, nothing to convert.

1. Make the export (`kedalio-core export -data <folder> -out <new-folder>`).
2. In Obsidian, choose "Open folder as vault" and pick the new folder. It adds its own `.obsidian` folder there; the next
   export goes into another new folder, so open that one as a new vault (or copy the `.obsidian` folder over).
3. Open the graph view. Every page is a node: notes, people, projects, and the tasks and the diary days too, since they
   are pages. Every `[[link]]` is an edge, and so is each relation line (`- accountant [[people/bob-keller]]`), which
   Obsidian shows as a plain link. A link to a page that does not exist is a faint node (the graph's "Existing files
   only" switch hides them); `projects.json` and `kedalio-export.json` are not Markdown and do not show.

Links written as a full path (`[[notes/alpha]]`) or as a bare name (`[[alpha]]`) both open the right file, whatever
Obsidian's "New link format" setting says. Two things do not carry over, because the file keeps the page's name (an import
reads the name back from it): a page whose name has `#`, `^`, `[` or `]` is a file Obsidian shows, but no link can point at
it, and one whose name starts with a dot is hidden by Obsidian. The `export` command lists such pages after it
finishes. Obsidian only reads the export: edits made in the vault do not go back to the memory, except through
`kedalio-core import`, which never replaces a page.

## Moving to a server later

Close every client, then copy the whole folder (`core.db` and `kek`, plus a `core.db-wal` or `-shm` if one is left) to
the server's data folder and start `kedalio-core` there as in the [README](../README.md#install-by-hand). The key file travels
with it, so nothing needs unlocking. With `-public-url` set, you connect clients with a code from the server
or make a passkey at `/setup` ([install.md](install.md#36-connect-your-first-client)). The reverse works too: a server's data folder copied to the computer opens with `stdio`.

One command carries the whole memory, pages with their history, tasks, documents, passkeys and connected apps, and
counts it on both sides. The package holds the key of your memory, so a pipe over ssh, which leaves no file behind, is
best:

```sh
kedalio-core pack - | ssh you@server '~/.local/bin/kedalio-core unpack -'
```

Without ssh: `kedalio-core pack memory.kedalio`, carry the file yourself, `kedalio-core unpack memory.kedalio` there, and
delete that file on both sides. Without `-data` both take the folder Claude uses on that computer. `unpack` never writes
over a memory that is already there, nor beside what is left of one (`core.db-wal`, `core.db-shm`, `core.db-journal`,
`first-run.txt`, or copies in `daily-backups/`, `before-migration/` or `backups/`): it stops, and takes nothing away. The recovery code does not travel and is shown only once: if the old folder still holds
`first-run.txt`, copy the code from it.

A folder that has `core.db` but no `kek` does not open in stdio mode; put the key file back, or start a server on it and
unlock with the recovery code (`POST` it to `/unlock`, as in [troubleshooting.md](troubleshooting.md#the-core-is-locked)).
