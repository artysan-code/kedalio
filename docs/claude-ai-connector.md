# Adding Kedalio to claude.ai

A Kedalio instance can be added as a custom connector in claude.ai, which makes it available in chats, Projects and
cloud Claude Code sessions. What a client like that may do is fixed by the server: see "Cloud clients" in
[architecture.md](architecture.md).

## Before

The instance must be reachable over https and started with `-public-url` (or `KEDALIO_CORE_PUBLIC_URL`) set to its
origin, for example `https://core.example.com`; that turns the OAuth server on. Without it only the static token works,
and claude.ai cannot sign in. The owner connects it with a passkey, or, with none, by typing a code the server prints
(see step 3).

## A public address with a tunnel

A tunnel gives the https address without opening a port on your router. Whatever you use, the address is the passkey's
OAuth issuer (and the relying-party ID of a passkey, if one is made), so it must never change once a client exists.

- Cloudflare Tunnel, for a trial only: a quick tunnel's `https://....trycloudflare.com` hostname changes on every run.
  Start `cloudflared` first to learn the URL, then the core with it as `-public-url`:

  ```sh
  cloudflared tunnel --url http://localhost:8787
  ```

  For real use take a named tunnel or another stable hostname.

- Cloudflare Tunnel, permanent (a domain on Cloudflare): `cloudflared tunnel login`,
  `cloudflared tunnel create kedalio`, `cloudflared tunnel route dns kedalio kedalio.example.com`, then
  `cloudflared tunnel run --url http://localhost:8787 kedalio` (or a service running the same). Set
  `-client-ip-header cf-connecting-ip` and `-trusted-proxies` to the tunnel's address (see the configuration table in
  the [README](../README.md#configuration)). With Docker Compose these are the commented lines in `compose.yaml`.
- Tailscale Funnel is an alternative: `tailscale funnel 8787` publishes the port on your tailnet's `https://....ts.net`
  address. `tailscale serve` keeps it inside your tailnet, which claude.ai cannot reach.
- A reverse proxy with TLS you already run works as well, for example Caddy:
  `kedalio.example.com { reverse_proxy 127.0.0.1:8787 }`.

Do not expose port 8787 as plain http. Without `-client-ip-header` every client behind the proxy shares one rate limit,
and the core says so in its log at start ([troubleshooting.md](troubleshooting.md#warnings-at-start)).

## Claude Code and the connector

Claude Code does not need the claude.ai connector. With the `kedalio-server` plugin it signs in to the same address, with its
own sign-in (passkey or, with none, a code from the server), and gets the owner's full tools, not the cloud policy below:

```sh
claude plugin marketplace add artysan-code/kedalio
claude plugin install kedalio-server@kedalio --config server_url=https://core.example.com/mcp
```

Then run `/mcp`, pick `kedalio` and sign in. The claude.ai connector is for chats, Projects and cloud sessions.

## Add it

1. In claude.ai: Plugins, Add, a custom connector (connectors live among the plugins; it is then listed under
   Connectors as "Custom connector").
2. URL: the instance's origin plus `/mcp`, for example `https://core.example.com/mcp`. No client id or secret is
   needed: claude.ai registers itself (`/oauth/register`).
3. claude.ai opens the instance's sign-in page, which names the client. Two ways to connect it:
   - **With a passkey** (the usual way): sign in with it, then agree on the consent page, which names the client and
     the access (`read`, `inbox` or `full`, [0008](adr/0008-access-scopes-and-step-up.md)); the passkey signs that very
     consent, and claude.ai is connected.
   - **With no passkey**: the page asks for a code. On the server run `docker compose exec core kedalio-core pair`
     and type the code it prints in that page, then press Connect. Continue only if you started this just now. The code
     lives ten minutes and works once: for a new one, run the command again. The terminal then says who used it, which
     should be an app calling itself Claude, cloud.

   Only a client registered with a claude.ai, claude.com or chatgpt.com callback is treated as a cloud client.
4. Enable it in the chat or Project that should use it. The same connector then works in claude.ai on the web, the
   phone app and the Claude desktop app, where it shows as an MCP server of type Web.

## What it can do

It sees 10 tools: the reading ones (`memory_list`, `memory_read`, `memory_recall`, `session_start`, `settings_get`,
`tasks_brief`, `tasks_get`, `tasks_list`), `tasks_save` (not `repeat` or `worked_by`) and `memory_write`. It keeps what
the person says at once, on the web's own pages, and corrects it there. It cannot change, move or delete a page written
at home, nor the settings. The server enforces this and refuses every other tool even when a client calls it by name.

Why not everywhere: a model may follow what it read in a page or a mail, and the server cannot tell those words from
yours ([0015](adr/0015-the-web-writes-beside.md)).

## Where what it writes shows up

What is said of `people/bob` goes to `web/people/bob.web`, beside your page. A subject with no page gets one, for example
`web/a-shop.web`. Every new chat finds them, on the web and at home. Each line ends with «from the web» and the day, and
a `memory_recall` says who wrote the page and where it comes from.

- To keep something for good, tell an assistant at home to move it to your page.
- To take something back, say so in the chat: `edit` corrects a line, `restore` brings an earlier version back.
- To throw it all away, ask an assistant at home to remove the pages under `web/`. They can be brought back.
- On a page you opened to the web (below), ask for the version before: every version is kept, with who wrote it.

A client makes at most 200 changes a day.

If you want the web to leave notes only, as before, lower the client to `inbox` at `/access` on your instance: its facts
then wait in the inbox for you, and `session_start` counts them as `inbox.from_cloud`. The inbox holds 1000 words.

## A second person

An account is one person's: Claude's [consumer terms](https://www.anthropic.com/legal/consumer-terms) say not to share the
login or make the account available to anyone else, with no exception for a family. A second person uses their own, a
free one is enough, and has two ways.

**A Kedalio of their own** is the one to choose. The same server can run it, in another folder and at another address,
for about 40 MB of memory:

1. You start it: `KEDALIO_DIR=~/kedalio-marta` with `get.sh --server https://marta.example.com`, with a `KEDALIO_PORT` of
   its own beside the other settings, or a copy of the service in your panel with a new volume and a new address.
2. They add `https://marta.example.com/mcp` to their Claude and press Connect.
3. You run `kedalio-core pair` in that instance and tell them the code; they type it. No terminal on their side.

They are its owner: what they say is about them, and neither of you sees anything of the other's.

**One memory for two**, when you want it so. They add your address to their Claude, and you run
`kedalio-core pair -for Marta` and give them the code. What they say is signed («from the web, Marta»), and «me» in their
chats is Marta. But whoever is connected reads the whole memory, your tasks and clients included: `-scope` limits
what they may write, not what they read. Once your instance
has a passkey there are no codes, so this way is for one without.

There, one line in the front matter of `me/who-is-speaking`, with the `people` feature on, opens a person's pages to the
web, so that they are changed and not only written beside:

```md
---
web: [people/marta]
---

# Who is speaking

- Alice: the owner.
- Marta: chemistry; her pages are people/marta and people/marta/.
```

Only pages of the people area can be opened, never yours, and only from home.

## Cost

The cloud `tools/list` is about 9.5 KB for 10 tools (budget 9990 bytes, pinned by `TestCloudToolsListStaysLight` in
`core/mcp/weight_test.go`), against about 12.4 KB for the 14 tools of a local client (15 and 13.5 KB on a server with the nightly upkeep). Every session pays it.

## Removing access

Run the core's own subcommand on the machine that holds the data folder, with the same environment as the core
(`KEDALIO_CORE_DATA` or `-data`), as the core's user (the image's default with `docker exec`). In a container:

```sh
docker exec <container> kedalio-core clients list
docker exec <container> kedalio-core clients revoke <client-id>
```

`list` shows each client's id, name, redirect host, kind (`cloud` or `local`), creation time, last use and how many
tokens are still live; never a token value. `revoke` deletes all the client's access and refresh tokens and the client
itself: its next call is refused, and to come back it has to register again and be connected again. Also
remove the connector in claude.ai, or it will keep asking to sign in. The core need not stop; a core still locked
(no key file in the data folder) cannot be reached this way.

The static `KEDALIO_CORE_TOKEN` is not a client and `revoke` does not touch it: rotate it by redeploying with a new value.

Left alone, access tokens last one hour and refresh tokens 30 days, and a client with no live token for 90 days is
forgotten.

## Tokens for headless agents

An agent that calls `/mcp` with `Authorization: Bearer <token>` and cannot sign in gets a named token with the cloud
policy (the reading tools, `tasks_save`, and `memory_write` into the inbox only: nobody is talking there). It works with or without
`-public-url`:

```sh
docker exec <container> kedalio-core tokens create alice -policy cloud
docker exec <container> kedalio-core tokens list
docker exec <container> kedalio-core tokens revoke alice
```

`create` prints the token once; only its hash is kept, so a lost token is revoked and replaced by one with a new name.
Its writes are recorded as `token:alice`. `list` shows name, policy, creation, last use and revocation, never a token.
A revoked token's next call is refused, and its name is never reused. The names `owner`, `upkeep` and `client` are
reserved.

For a tool that only drops things in (a call recorder), make an ingest token for one collection (its id is in
`memory_list what=collections`):

```sh
docker exec <container> kedalio-core tokens create recorder -policy ingest -collection <id>
```

It may call `memory_sources` `add_document` with `file_name` and `text` into that collection, and `memory_write` `append`
to the inbox (one line, waiting for the owner). Everything else is refused, reads included, and `tools/list` shows only
those two tools. A url, base64, another collection or `op save` is refused, and so is a `file_name` already in the collection (an ingest token never replaces a document). `-collection` is for this policy only.
The exact requests are in [integrations.md](integrations.md).

## Limits

- Revoking is a command on the server, not a button in a page.
- Cloud clients cannot read or write anything the policy does not list; the one setting per client is its scope.
- Anyone may register a client (RFC 7591), but nothing is issued until the owner confirms it with the passkey or, with none, types a code from the server in its page. Never give that code to anyone (see [SECURITY.md](../SECURITY.md)).
- ChatGPT uses the same path with its own callback; it is not covered by this page.
