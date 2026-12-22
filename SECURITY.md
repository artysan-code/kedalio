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

A client is approved with a scope: `read` (it only reads), `inbox` (it reads and leaves facts in the inbox, which wait
for you) or `full` (as before; the default). `kedalio-core approve -scope read <code>` or the `clients_approve` tool's
`scope` sets it, and `kedalio-core clients scope <id> read|inbox|full` changes it later, for tokens already issued too.
A client whose scope the core cannot read, after one retry, is treated as `read`.

`/access`, a page for a signed-in owner (link on the sign-in page after signing in), lists the approved clients and can
revoke one or lower its scope. It asks for the session only, because both acts only narrow access; raising a scope is
never on the page (use `kedalio-core clients scope <id> <level>`, or the consent page with your passkey). A stolen
session cookie can therefore revoke or narrow your clients, but not connect or widen one.

The scope is a database column added by 1.3. A 1.2.x binary refuses to start on a database that has it (`database was
created by a newer Kedalio`), so it never runs with a narrowed client widened to full. To go back to 1.2.x, restore the
copy the core takes before it migrates (in `-backup-dir`, else the `before-migration` folder beside the data) with the 1.2.x binary;
what was written after the upgrade is lost, and the clients are as they were before it.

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

**With a passkey, codes are off** ([0013](docs/adr/0013-codes-approve-nothing-with-a-passkey.md)): a new client
connects only by signing in with the passkey in your browser and confirming the consent page.

**Without a passkey**, a new client is authorized when you approve a short code its sign-in page shows, and that is not
phishing-resistant. An attacker can start the sign-in against your instance (their own claude.ai account, or a program on
their machine), read the code from their screen and ask you to approve it. If you do, they are connected as you. A
relayed `/setup` code is worse: it gives them a passkey of their own, which stays after you revoke clients. The code
cannot tell who started the request, so you have to:

- approve only a code you started yourself, just now, and never one somebody sent you;
- read what `kedalio-core approve` shows before you answer: the client name and the host it claims (anyone can claim
  them), whether it is a cloud client or a local program, and the address that asked.

What a passkey leaves: someone can send you a link to an authorization request of their own. You would have to confirm it
with your passkey in your own browser; the consent page says where it goes. Connect only what you started yourself.

Behind a proxy or a tunnel (a cloud client always reaches you that way), set `KEDALIO_CORE_CLIENT_IP_HEADER` and
`KEDALIO_CORE_TRUSTED_PROXIES`. Without them every request appears to come from the proxy, and three things stop
meaning anything: the "Asked from" address that `kedalio-core approve` shows, the limit of three waiting requests per
address, and the `clients_approve` tool's check that a request came from the caller's own address.

Defences in the core: a code is eight symbols, lives ten minutes and works once; at most 20 are waiting at a time, 3 from one address and 2 for passkeys (nothing is evicted, so one address cannot push out the owner's request, and `kedalio-core approve -deny-all` clears them); it is
stored hashed and never logged; approving needs the server's shell or an owner-class client, so nobody can guess codes
from outside; the `clients_approve` tool answers only for the owner's token or a local client, shows the details first,
approves only a request that came from the address the call comes from (a program an attacker runs on their machine also
has a loopback redirect, so "local" alone is not enough), needs the redirect host repeated, and refuses cloud clients and
passkeys. A passkey is the phishing-resistant way to sign in, and it is optional.
A backup older than the first passkey turns the codes back on when restored.
The first passkey is approved with a code, only on the server; another one needs a confirmation by an existing passkey.
The core logs each passkey it adds. Look at `kedalio-core passkeys list` and `kedalio-core clients list` now and then, and
remove what you do not know (`passkeys remove <id>` also signs every browser out).
