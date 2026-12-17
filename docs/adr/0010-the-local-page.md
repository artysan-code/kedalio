# 0010 — The local page: how `kedalio-core ui` speaks MCP, holds a token and defends loopback

- Status: withdrawn on 2026-12-17: the owner removed `kedalio-core ui` from the product after 1.9.0 (not mature enough
  to keep an app yet). Kept as history; before it, accepted after an independent reviewer's critique.
- Date: 2026-12-16
- Builds on [0009](0009-a-memory-that-learns.md) (Sight) and [0008](0008-access-scopes-and-step-up.md) (scopes). It
  changes nothing in them and adds no route, port or table to the server.

## Decision

`kedalio-core ui` opens a page in the owner's browser to read the memory. It never changes the memory's content. It is
a client like any other: the page's server is a small Go program on the owner's computer that talks MCP to a core, and
the browser talks only to that program.

```
browser ── http://127.0.0.1:<random> ──> kedalio-core ui ──┬─ stdio ─> kedalio-core stdio   (local data)
                                                           └─ HTTPS ─> <server>/mcp          (the owner's server)
```

### 1. One way to read: MCP

- **Local** (`kedalio-core ui [-data dir]`): the page's server starts `kedalio-core stdio` as a child and speaks MCP to
  it over its pipes. Whoever runs it is the owner, as in [local.md](../local.md): no token. The child is the program's
  own executable (`os.Executable`), started without a shell, with `-data=<dir>` and an environment cut to an allow-list (`PATH`, `HOME`, `XDG_*`, `LC_*`, the
  `KEDALIO_CORE_*` settings except the token, and little else), never `KEDALIO_CORE_TOKEN`, `KEDALIO_UPKEEP_TOKEN` or
  `KEDALIO_RECOVERY_CODE`. It opens the database as any
  second `stdio` client does today (the key file lies in the data folder), and ends when its input ends, so a page
  killed by force takes it along. It has the full power of a local client: the limit is in the page's code (below), not
  in the child.
- **Server** (`kedalio-core ui -server https://host`): MCP over Streamable HTTP to the server's existing `/mcp`, after
  the normal sign-in (section 2). The server gets no new route, port or setting: for it, the page is one more OAuth
  client.
- The page never opens the database itself. `browse` (the terminal reader) keeps reading the store directly.
- The browser **never chooses what is asked**. The page's server has a fixed list of read calls, one per screen
  (`memory_recall` search, `memory_read`, `memory_list`), and builds their arguments with the `protocol/` types from
  checked inputs (a path, a query of limited length, a limit). No browser input names a tool or passes arguments
  through, and a write tool is not in the list. Editing (a later step) adds its own calls, each one with `base_rev`.
- Reading is not silent: every call is a line of the core's activity log ([0009](0009-a-memory-that-learns.md)), under
  the client's author, and a search that finds nothing is an unanswered question like any other. That is the log doing
  its job. The live activity screen would fill the log with its own polling, so it asks every 10 s while the tab is
  visible, every 60 s once nothing has changed for a minute, and leaves its own lines out of the list.

### 2. Signing in to a server

- The page's server is an OAuth public client with PKCE S256, using the Go MCP SDK's authorization-code handler
  (already a dependency). It finds the server's metadata at `/.well-known/oauth-protected-resource`, registers itself
  (RFC 7591) with the redirect `http://127.0.0.1:<port>/oauth/callback`, and sends the owner to `/oauth/authorize` in
  the **system browser**, never in a window of its own.
- **The access is chosen by the owner on the server's consent page**, not asked by the page (the server's OAuth scope is
  one, `kedalio`; `read`, `inbox` or `full` is the owner's choice there, ADR 0008). For search, pages, neighbours and what
  is due `read` is enough. Activity and unanswered questions are the owner's own reading and need `full` (step-up with the
  passkey, then `kedalio-core clients scope` if raised later); with less, those two screens say "needs full access" and ask
  for nothing more. A `full` token in the page's memory is more than the page needs and can do more than the page's code
  does; the owner picks `read` unless they want those two screens.
- **The name that proves it is this launch.** Any local program may register as "Kedalio page" and send the owner to a
  consent page. So the name carries a code made at every start ("Kedalio page 7K3F"); the page shows it in the terminal
  and on its own sign-in screen, and the owner compares it with the consent page before approving.
- The callback is the page's own listener, on a path of its own, **not behind the launch secret and not behind the
  same-origin check**: it is a cross-site navigation by nature. It is guarded by the `state` alone (128 bits,
  single use, compared in constant time, made for the sign-in that waits). A wrong state changes nothing: it does not
  end the sign-in that waits, so a forged call cannot cancel or complete it. The answer is a fixed page that says the
  tab can be closed, with no redirect and no echo of the code or the state.
- **Where it may talk.** `-server` is `https://host`, or `http://` only for `localhost`, `127.0.0.1` or `[::1]`; no
  user name, password, query or fragment. Every request the page's server makes for the sign-in (metadata, registration,
  token) and for MCP goes to that host only: a transport refuses another host and every redirect, and reads at most 16
  MiB of an answer. The sign-in address the metadata names must be `https` (or loopback `http`) on the same host before
  it goes to the system browser, which is started without a shell. The transport also refuses any other scheme than the server's
  own, so an address in the metadata cannot move a code or a token to cleartext on the same host.
- A headless trial (a test server, a script): `-bearer-env NAME` reads a bearer token from that environment variable
  (never a flag); it may be the owner's full token, and the page's server then does no OAuth. The variable is removed
  from the page's own environment once read, so the browser it starts does not inherit it.

### 3. Where the token lives

**In the memory of the page's server process and nowhere else.** No file, no keychain, no browser storage. The access
token (one hour) is renewed with its rotating refresh token for as long as the process lives. On Linux the process
asks not to be dumped (`PR_SET_DUMPABLE=0`, no core file) so another process of the same user cannot read it from
`/proc`. Mode `-bearer-env` does the same.

**What "gone" means.** When the process ends the page has no token; the server does not know that: the refresh token is
valid until it expires, as for any client that is closed without signing out, and the core has no revoke endpoint to
call. A page killed by force is the same. The owner can end it at once with `kedalio-core clients revoke`.

Why not a file: a stored refresh token is a standing way into the whole memory for any program of the same user, kept
for a convenience the page does not need yet. Why not the system keychain: it needs a library per platform. The choice
is reopened here when the owner finds the daily sign-in tiresome: keychain first, a `0600` file in the user's
configuration folder as the fallback.

**The cost, in numbers.** Each start that signs in registers a client; the server prunes one with no live token 90 days
after its creation, and caps all clients at 1,000. A daily start leaves about as many entries as the token lifetime plus
90 days allow, and can crowd out other clients (503) in the end. Remembering the client id (a public value, not a
secret) between starts is therefore the first follow-up and is not left for later.

The token is never sent to the browser, never written to a log or an address, and masked in any error the page shows.

### 4. Defending loopback

The page's server is a web server on a computer where other programs, other users and every web page the owner opens
can reach `127.0.0.1`. Layers, each tested:

1. **Loopback only, any port.** It listens on `127.0.0.1` with port 0 (the system picks), never `0.0.0.0`. `-listen`
   only picks another loopback address (`127.0.0.1:n`, `[::1]:n`, `localhost:n`) and refuses the rest.
2. **A secret that changes at every start, that is never in a process list.** 256 bits from `crypto/rand`. The command
   does not pass it as an argument of another program (a command line is readable by every user of the computer) and does
   not print it in an address. It writes a small launch file, mode `0600`, in `$XDG_RUNTIME_DIR` (else the user's cache
   folder, mode `0700`): a form with the key that posts itself to `POST /enter` on the page's own address. The system
   browser opens that file; `-no-open` prints its path instead. `/enter` takes the key from the body, **once** and within two
   minutes, deletes the file, and answers a redirect to **`/s/<session secret>/`**, a second 256-bit value. The
   key is spent by its first right use (a wrong one spends nothing, so no one can burn it), so a copy of the file read
   later finds a dead key.
3. **The session secret is in the path, not in a cookie.** A cookie belongs to a host, not to a port: any other local
   program on `127.0.0.1` that the owner visits would receive it and could replay it. A secret in the path goes only to
   the address the browser was sent to. Every screen lives under it, with absolute links built from it; any other path is
   `404` with no content; the secret is compared in constant time and appears in no log. `Referrer-Policy: no-referrer`
   keeps it from other sites. It has no expiry, because the process has none; ending the process ends it.
4. **Host check** (against DNS rebinding): `Host` must be exactly the address the page listens on. Anything else, a name that
   resolves to loopback included, is `403`.
5. **Same-origin check**: a request must say it comes from this page (`Sec-Fetch-Site: same-origin`, or `Origin` equal to
   the page's own); a cross-site one is `403`. A request that says nothing is not enough for the one `POST` that is not
   the launch: it is refused. `GET` and `HEAD` that say nothing meet the secret path. Only two routes are outside this
   check: `POST /enter` (the key in its body) and `GET /oauth/callback` (the state).
6. **Methods.** `GET`, `HEAD`, the sign-in button's `POST`, `POST /enter`: all else, `OPTIONS` and CORS preflights
   included, is `405` with no `Access-Control-*`.
7. **Strict CSP and friends** on every answer: `default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self';
   font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'`, plus `X-Content-Type-Options:
   nosniff`, `Referrer-Policy: no-referrer`, `Cache-Control: no-store`, `Cross-Origin-Resource-Policy: same-origin`,
   `Cross-Origin-Opener-Policy: same-origin`, `X-Frame-Options: DENY`, `Permissions-Policy` with everything off. No
   inline script or style, no eval, no third-party request: every file is embedded in the program and served from itself.
8. **Page text is data, never markup.** A page of the memory is shown as escaped text, line by line; its `[[links]]`
   become links to the page's own screens by code (`url.QueryEscape`), not by passing HTML on. The same for titles,
   paths, authors and questions: Go's `html/template`, no `template.HTML`, no markdown library.
9. **Little to steal and little to do.** The page's server holds the sign-in's token only, has no write call, and makes
   no request but to its one upstream.

What this does not defend: a hostile program of the same user who can read the owner's files and process memory (the
launch file and the process itself are as safe as that user's other files), and a hostile process that wins the race
for the launch file in the two minutes between its writing and the browser's reading (the owner then sees the "already
used" page, and starts again).

## What follows

- The live activity asks the page's own server for a fragment of HTML (drawn there from escaped text) and puts it in
  place by parsing it as an inert document; no script from it ever runs, and the answer is no more trusted than the
  page it replaces. The page speaks the memory's language, read from the core's own instructions («Answer in
  Italian»): no setting, no change to the core.

- A new package, `core/ui`, and a command, `kedalio-core ui`; no table, no migration, no change to `protocol/`, to the
  tools or to `core/mcp`. Weight of the tool list: unchanged.
- The look of the page is not decided here: it is a table of states per screen ([ui-states.md](../ui-states.md)) and
  plain HTML that a designer replaces; the security above holds for any look (no inline style or script).
- The page can only be as old as the server it reads: a core without `what=due`, `activity`, `unanswered` or `authors`
  (before 1.8.0) gets a "core too old" state on those screens, found from the tool list.

## Not decided here

Editing (the same `base_rev` as any client), remembering the sign-in between starts, serving the page from the server
itself (excluded: a new public route), a desktop shell around the page.
