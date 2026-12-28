# Upgrading Kedalio

Kedalio versions are `X.Y.Z`. A release tag is `vX.Y.Z`, and the image and the archives carry the same number.
`kedalio-core -version` prints the one you run. The [CHANGELOG](../CHANGELOG.md) says what changed in each release,
and anything that breaks something is marked there.

The database moves forward by itself: the first start of a newer core migrates it. A migration never drops, renames or
retypes anything, so a newer core always opens an older database. The reverse does not hold (see "Database is newer"
below), which is why a copy is taken first.

When a start, or a command such as `tokens` or `clients`, has a migration to apply to an existing database, it first
writes one encrypted, checked copy of it (the same kind as the daily ones) and logs `backup before migration` with the
file name. It goes to `-backup-dir` (`KEDALIO_CORE_BACKUP_DIR` for a command); with none set, to `before-migration/` in
the data folder, which keeps the newest 3. If the copy cannot be made nothing is migrated and the core does not start,
so the older version still opens the untouched database; the error names the folder: fix it, or unset the backup
folder so the copy goes to `before-migration/`. A new database gets no copy, and neither does a start with nothing to
migrate. In `-backup-dir` the copy is the newest file and rotates like a periodic one: it is uploaded offsite at the
first start, and with `-backup-keep 1` the next periodic copy replaces it.

## Before you upgrade

1. The core copies the database itself before it migrates it, but make sure a backup is recent anyway. With `-backup-dir` the core makes one every day; to be sure, copy the data folder with
   the core stopped (`core.db` and `kek`, plus a `core.db-wal` or `core.db-shm` if one is left), or copy the newest
   `core-<time>.db` from the backup folder together with `kek`. How to restore one: [README](../README.md#backups-and-restore).
2. Read the CHANGELOG from your version to the new one.
3. Check that you still have the recovery code. If you do not, you cannot read a backup after a lost `kek` file.

## Docker Compose

If you use the image from a release, `compose.yaml` names a tag. Download the new release's `compose.yaml` over it, or
change the tag in `KEDALIO_IMAGE`, then:

```sh
docker compose pull
docker compose up -d
curl -s "http://127.0.0.1:${KEDALIO_PORT:-8787}/health"
```

If you follow `latest` (the default of a clone's `compose.yaml`), the same two commands pull the newest release. To
build from a clone instead, update it and run `docker compose up --build -d`.

If you run the nightly upkeep ([upkeep.md](upkeep.md)), rebuild its image too, so it matches the new release (it is not
pulled, it is built). `get.sh` pins its build to the release it installed: first change the tag in the
`KEDALIO_UPKEEP_CONTEXT` line of `.env` (`...kedalio.git#v1.3.0:deploy/upkeep`) to the new release, then:

```sh
docker compose --profile upkeep build --pull upkeep
```

The data lives in the `core-data` volume, so it survives the new container. Never run `docker compose down -v`: it
deletes the volume.

## Binary

`kedalio-core update` does this for you. It says the version you run and the latest release, with the link to its notes,
and asks before it changes anything (`-yes` skips the question, `-check` only prints the two versions). It downloads
the archive for your computer from the project's GitHub release, checks it against `SHA256SUMS`, runs the new
`kedalio-core -version`, and only then replaces `kedalio-core` and `kedalio-restore` next to the running program, both or
neither: if a step fails, what it did is undone. Only one update runs in a folder at a time (a second says so and changes
nothing). A power cut or a kill between the two replacements is the one thing that cannot be undone by the program: it
can leave the new `kedalio-core` beside the old `kedalio-restore` (each replacement is atomic, the pair is not; on Windows
a program may be missing for an instant). Run `kedalio-core update` again: it notices the unfinished update, or a missing
`kedalio-restore`, even when `kedalio-core` is already the latest release, and completes the pair. It never goes back to an older version, never opens the database (the new core migrates it on its first
start, as above), and refuses, printing the commands to run instead, when the program lives in a container, belongs to a
package manager or sits in a folder you cannot write. A development build (`dev`) is not compared. If `claude` is on
your PATH and the `kedalio-local` or `kedalio-server` plugin is installed, it then runs `claude plugin update` for it;
a failure there is reported apart, with the command to run by hand. Close and reopen your clients afterwards.

To be told that a release exists, turn on the `updates` switch (`settings_set` key `features`, value
`{"updates": true}`): a session start then carries one line about it, and the core asks GitHub for the latest release at
most once a day, in the background, sending only a generic client name (no version, no address, nothing about you). It
is off until you turn it on, and while off no request is made. It never installs anything.

By hand: download the new archive and `SHA256SUMS` from the [releases](https://github.com/artysan-code/kedalio/releases) page,
check the sum, and put `kedalio-core` and `kedalio-restore` over the old ones. Restart whatever runs the core. On a
computer that uses `kedalio-core stdio`, the client starts the new binary the next time it connects, so close the client
first and reopen it. If Claude Desktop and Claude Code both use it, close both: an old process left running keeps the
old code.

## The plugin

The plugin (`kedalio-local` or `kedalio-server`) holds the skills and the connection settings, not the core.
`kedalio-core update` updates it too when it finds it; otherwise update it
with `claude plugin update kedalio-local@kedalio` (or `kedalio-server@kedalio`), then run `/reload-plugins --force` or
start a new session.

## Database is newer

If you start an older core on a database that a newer one has migrated, it stops with:

```
memory: database was created by a newer Kedalio; upgrade the binary (schema 7, this binary knows 6)
```

(the numbers are the database's schema and the one this binary knows). It changed nothing. Run a core at least as new
as the one that last opened the database. To go back to an older core for real, restore a backup made before the
upgrade; do not copy files by hand into a database the newer core has migrated.

## Going back to 1.7.0

The release that adds `origin`, `checked`, `until` and the `(inferred)` mark changes no table, so 1.7.0 still starts on a
database the newer core has opened. It does not know those keys: it reads and recalls the pages as before, ignoring
them, and its nightly upkeep may drop the lines when it rewrites a page. Take a backup before going back if the pages
carry them.

## Coming from 1.15.0: the web pages

A client on the web with scope `full` now does what one on your computer does. To keep it to notes, lower it to `inbox` at
`/access`. Old tasks need nothing: their `⟨web⟩` marks are not shown and go at each task's next save. A task whose title had no
mark but that was already waiting for your yes (a web chat changed it) still waits until you save it. Lines written under
1.15.0 by a web client narrowed to `inbox` are signed like a full one's, so they now read as yours.

What was said on the web is still on pages under `web/` (`web/people/bob.web` beside `people/bob`). Nothing moves them by
itself. To put them on your own pages, ask an assistant to do this for each one:

1. Read it, and read its main page.
2. Add every line to the main page. With no main page, write one.
3. Read the main page back and check that every line is there.
4. Only then delete the `web/` page. A deleted page can be brought back.

Going back to 1.15.0 opens the database, but it treats lines the web added to your own pages as another's: they are not
brought at the start of a conversation.

## When something fails

The startup errors, with what to do about each, are in [troubleshooting.md](troubleshooting.md).
