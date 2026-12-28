# Security policy

## Reporting a vulnerability

Please report a vulnerability privately, not in a public issue. Use GitHub's private vulnerability reporting on
[artysan-code/kedalio](https://github.com/artysan-code/kedalio): open the Security tab and choose "Report a
vulnerability", or go straight to <https://github.com/artysan-code/kedalio/security/advisories/new>. Say what you
found, how to reproduce it and which version or commit you ran. Do not include real tokens, recovery codes or personal
data; a made-up example is enough.

If that form is not available to you, open a public issue that says only that you have a security report and no
details; the maintainer will then arrange a private channel.

Kedalio is maintained by one person without a service-level promise. A report is read as soon as possible, and a fix is
published with a note in the changelog. Please keep the details private until a fixed release is out.

## Supported versions

Only the latest 1.x release is supported. Older releases get no fixes: upgrade to the newest one.

## Scope

Kedalio serves one owner and the clients that owner connects. The threat model, and what the backups protect and do not,
are in [docs/architecture.md](docs/architecture.md). A client that already holds the owner's bearer token, or the data folder
with its instance key, is outside what the core defends against.

## Client scopes and rolling back

A client is connected with a scope: `read` (it only reads), `inbox` (it reads and leaves facts in the inbox, which wait
for you) or `full` (as before; the default). With a code, `kedalio-core pair -scope` or the choice on the code page sets it. A client
you accept with your passkey is `full`: that page offers no choice. `kedalio-core clients scope <id> read|inbox|full` changes it later, for tokens already issued too.
A client whose scope the core cannot read, after one retry, is treated as `read`.

`/access`, a page for a signed-in owner (link on the sign-in page after signing in), lists the connected clients and can
revoke one or lower its scope. It asks for the session only, because both acts only narrow access; raising a scope is
never on the page (use `kedalio-core clients scope <id> <level>`). A stolen
session cookie can therefore revoke or narrow your clients, but not connect or widen one.

The scope is a database column added by 1.3. A 1.2.x binary refuses to start on a database that has it (`database was
created by a newer Kedalio`), so it never runs with a narrowed client widened to full. To go back to 1.2.x, restore the
copy the core takes before it migrates (in `-backup-dir`, else the `before-migration` folder beside the data) with the 1.2.x binary;
what was written after the upgrade is lost, and the clients are as they were before it.

## Clients on the web

A client connected from the web (claude.ai, ChatGPT, a phone) with scope `full` is you: it reads, writes and deletes what
a client on your computer can ([0017](docs/adr/0017-the-web-is-the-owner.md)). A model may follow what it reads in a page
or a mail. So a sentence hidden there that fools a web chat can change any page or task, and an assistant on your computer
may later follow what was written, without asking you. A client on your computer carries the same risk.

To narrow it, lower the client to `inbox` or `read` at `/access`. What a web client writes is signed `[cloud]` in history
and activity, and old versions are kept, so a change you did not want can be found and undone.

## What is removed stays

A page or a line taken out stays in the old versions of the page and in the copies of the database, and a document
deleted stays in the copies made before: whoever has the memory or a copy can bring it back. Kedalio has no command yet
that removes a text for good. `kedalio-core revisions redact` covers only the values the secret scan finds.

## Telemetry and outgoing calls

Kedalio has no telemetry: no usage data or crash reports leave the core. Its only outgoing calls are
`kedalio-core update`, when you run it (it asks GitHub's release API for the latest release and downloads it from
GitHub's release hosts: `api.github.com` and `github.com`, with the files served from GitHub's own download hosts);
the `updates` switch, only while you have turned it on (off by default: it asks the same API at most once a day, in the
background, and sends only a generic client name, nothing about you or the installed version); the S3-compatible store of the offsite backup (`-backup-s3-endpoint`, off unless set), the embeddings server
(`-embed-url`, off unless set), and the fetch of a web address the owner or a connected client gives when adding a
document to a collection (private and loopback addresses are refused). `get.sh` and `kedalio-restore` reach the
release host and the backup store when you run them.

## Calendar feeds

A calendar token (`kedalio-core tokens create <name> -policy calendar`, [docs/calendar.md](docs/calendar.md)) puts the
owner's due tasks behind a URL that holds the secret, because a calendar app cannot send a header. Know what that means:

- The calendar provider (Google, Apple, whoever the app uses) is a third party. It fetches the URL from its servers,
  stores the URL and keeps a copy of the content, under its own terms and retention; revoking the token stops new fetches
  but does not erase what it already holds.
- The reverse proxy or CDN in front of the core may log the request path, and so the secret. The core itself keeps no
  access log and never logs the path, nor prints the URL again after `create`.
- By default (`-detail private`) the feed says only "Task due" and a day; `-detail titles` also sends titles to the
  provider. Notes, people, projects and links are never in it.
- A token only opens its feed: `/mcp` refuses it. Anyone who holds the URL can read the feed until you revoke the token.

## Approval codes and phishing

**Use a passkey.** It is the phishing-resistant way to sign in, and it is optional. With one, there are no codes: a new
client connects only by signing in with it in your browser and confirming the consent page
([0013](docs/adr/0013-codes-approve-nothing-with-a-passkey.md)).

**With no passkey**, you run `kedalio-core pair` on the server and type the code it prints in the page your app opened
([0014](docs/adr/0014-the-server-gives-the-code.md)). Only that browser is connected. The code is a key while it lives:
whoever has it can connect their own client, or with `pair -passkey` make a passkey of their own. What is left to you:

- never read or send a code to anyone, an assistant included;
- type it only on your own Kedalio's address, in a page you opened yourself just now. A lookalike site can ask for the
  code and use it on the real one;
- close a page somebody sent you the link to: completing it with your code connects what they started;
- read what `pair` says once the code is used, and revoke a client you do not know.

A code is eight symbols, lives ten minutes, works once, is stored hashed and is never logged. A new one replaces the
earlier one of its kind. Guessing one in its ten minutes, at 10,000 tries a second, is about 7 chances in a million.
`pair` needs the server's shell and a terminal.

With a passkey, someone can still send you a link to an authorization request of their own. You would have to confirm it
with your passkey; the page says where it goes. Connect only what you started yourself.

A backup older than the first passkey turns the codes back on when restored. Adding another passkey needs a confirmation
by one you have. The core logs each passkey it adds. Look at `kedalio-core passkeys list` and `kedalio-core clients list`
now and then, and remove what you do not know (`passkeys remove <id>` also signs every browser out).

Behind a proxy or a tunnel (a cloud client always reaches you that way), set `KEDALIO_CORE_CLIENT_IP_HEADER` and
`KEDALIO_CORE_TRUSTED_PROXIES`. Without them every request appears to come from the proxy: the address `pair` reports
means nothing, and everyone shares the sign-in rate limits.
