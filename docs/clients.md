# Connecting MCP clients to Kedalio

Kedalio speaks MCP two ways, and every client below uses one or both:

- **Local (stdio).** The client starts `kedalio-core stdio` itself. No server, no port, no token; see
  [local.md](local.md) for the install.
- **Remote (HTTPS).** The client reaches a running instance at `https://core.example.com/mcp`. It signs in with OAuth
  (the instance must have `-public-url` set, and you confirm the new client with your passkey or, with none, type in its page a short code that `kedalio-core pair` prints on the server; see
  [claude-ai-connector.md](claude-ai-connector.md)) or sends the static bearer token (`KEDALIO_CORE_TOKEN`) as
  `Authorization: Bearer <token>`.

Check column: **verified** means the snippet's format was read against the client's official documentation on
2026-12-02; **not verified** means it could not be checked and is written from memory, so look at the client's own
documentation if it fails. **tried** means it was run against Kedalio: Antigravity CLI 1.6.4 on Linux with a Gemini model,
local, on 2026-12-28. No other client was run for this page.

| Client            | Local (stdio)                    | Remote (HTTPS)                    | Format check    |
| ----------------- | -------------------------------- | --------------------------------- | --------------- |
| Claude Code       | `claude mcp add`, `.mcp.json`    | `claude mcp add --transport http` | verified        |
| Claude Desktop    | `claude_desktop_config.json`     | custom connector (claude.ai)      | see linked docs |
| claude.ai         | no                               | custom connector, OAuth           | see linked docs |
| Cursor            | `.cursor/mcp.json`               | `url` in `mcp.json`               | not verified    |
| VS Code (Copilot) | `mcp.json`, `type: "stdio"`      | `mcp.json`, `type: "http"`        | verified        |
| Codex CLI         | `[mcp_servers.x]` in config.toml | `url` in config.toml              | verified        |
| Gemini CLI        | `mcpServers` in settings.json    | `httpUrl` in settings.json        | verified        |
| Antigravity       | `agy mcp add`, `mcp_config.json` | `serverUrl` in mcp_config.json    | local: tried    |
| ChatGPT           | desktop app only, see below      | custom app/plugin, OAuth          | verified        |

In every snippet put **the full path the installer printed** where it says `kedalio-core` or `/home/alice/.local/bin/kedalio-core`
(on Windows `C:\Users\alice\AppData\Local\Programs\Kedalio\kedalio-core.exe`; inside a JSON or TOML file each backslash is written twice): an app you open from a menu does not read your shell's
`PATH`, and a bare name then does not start. `https://core.example.com/mcp` is your instance's address. Keep the token in an environment variable, never in a file
you commit.

## When an assistant does not look or save by itself

Kedalio tells every client, on connecting, when to look in the memory and when to save (the server's instructions). Not
every client passes that text to its model. What each one does, read in its documentation or source on 2026-12-24 (none
was run):

| Client                    | The server's instructions                                                        | The tools' descriptions               |
| ------------------------- | -------------------------------------------------------------------------------- | ------------------------------------- |
| Claude Code               | read, up to 4,096 characters                                                     | on demand, but the reading tools      |
| Codex CLI                 | the first line, 250 characters of it, until a tool is looked for; then the whole | on demand, with the models that can   |
| VS Code (Copilot)         | read                                                                             | all, up to 128 tools                  |
| Gemini CLI                | read                                                                             | all                                   |
| Antigravity CLI (tried)   | put in a file the model opens by itself                                          | one file each, opened when needed     |
| ChatGPT                   | read                                                                             | not documented                        |
| Claude Desktop, claude.ai | not documented                                                                   | on demand or at the start, you choose |
| Cursor                    | not documented                                                                   | on demand                             |

If yours answers about your people and projects without looking, or lets what you say in passing go by, put these lines
where it keeps your own rules: Cursor's rules, `AGENTS.md` (Codex, and most coding agents), `GEMINI.md` (Gemini CLI, and
`~/.gemini/GEMINI.md` for Antigravity), the custom
instructions of ChatGPT, your preferences in Claude.

```text
Kedalio (the MCP server `kedalio`) is my memory and my tasks, shared by all my assistants. Before you answer about people, plans, projects or my day, look there: memory_recall, tasks_brief. When I state a fact, a preference, a decision or something to do, even in passing while I ask for something else, save it there in the same turn, unasked: memory_write (op remember, with about), tasks_save. When I say that something is done or has changed, update it there. Never save a password or a code.
```

They matter most with a small model. In `scripts/situations.ts`, with the instructions left out, Claude Haiku saved what
was said in passing, and closed the task that was done, 1 time in 20; with these lines, 20 in 20.

## Seeing and narrowing what is connected

Open `/access` on your Kedalio (sign in with your passkey first). It lists each client you connected: its name, whether it
is local or cloud, its scope, when it was connected and when it was last used. You can revoke a client (it has to be
connected again) or lower its scope from `full` to `inbox` or `read`. Raising a scope is not there: run
`kedalio-core clients scope <id> <level>` on the server.

## Claude Code

Local, and the plugin route, are in [local.md](local.md#claude-code). Without the plugin:

```sh
claude mcp add kedalio -- kedalio-core stdio
```

Remote, with OAuth (then run `/mcp` inside Claude Code to authenticate) or with the static token:

```sh
claude mcp add --transport http kedalio https://core.example.com/mcp
claude mcp add --transport http kedalio https://core.example.com/mcp \
  --header "Authorization: Bearer $KEDALIO_CORE_TOKEN"
```

## Claude Desktop and claude.ai

Claude Desktop starts `kedalio-core` locally through `claude_desktop_config.json`: see
[local.md](local.md#claude-desktop). claude.ai (and Claude's cloud sessions) add a running instance as a custom
connector: see [claude-ai-connector.md](claude-ai-connector.md). Their formats are described there, not re-checked here.

## Cursor (not verified)

The official documentation could not be reached for this page (the address answered with another product's site), so
the following is from memory of Cursor's `mcp.json` (`~/.cursor/mcp.json` for all projects, `.cursor/mcp.json` for one):

```json
{
  "mcpServers": {
    "kedalio": { "command": "/home/alice/.local/bin/kedalio-core", "args": ["stdio"] },
    "kedalio-remote": {
      "url": "https://core.example.com/mcp",
      "headers": { "Authorization": "Bearer ${env:KEDALIO_CORE_TOKEN}" }
    }
  }
}
```

Use one of the two entries, not both. The `${env:...}` interpolation is the least certain part.

## VS Code (GitHub Copilot)

`mcp.json` in `.vscode/` (one workspace) or in the user profile (run "MCP: Open User Configuration"). The top-level
key is `servers`, not `mcpServers`. Local:

```json
{
  "servers": {
    "kedalio": { "type": "stdio", "command": "/home/alice/.local/bin/kedalio-core", "args": ["stdio"] }
  }
}
```

Remote; VS Code opens the browser for OAuth on first use, or you pass the token through an input so it is asked for
once and not written in the file:

```json
{
  "inputs": [{ "type": "promptString", "id": "kedalio-token", "description": "Kedalio token", "password": true }],
  "servers": {
    "kedalio": {
      "type": "http",
      "url": "https://core.example.com/mcp",
      "headers": { "Authorization": "Bearer ${input:kedalio-token}" }
    }
  }
}
```

Drop `inputs` and `headers` to use OAuth. The `inputs` entry shape (`promptString`, `password`) is the one thing not
read in the reference this time; the `servers`, `type`, `url`, `headers` and `${input:...}` forms were.

## Codex CLI

`~/.codex/config.toml` (or `.codex/config.toml` in a trusted project). Local:

```toml
[mcp_servers.kedalio]
command = "/home/alice/.local/bin/kedalio-core"
args = ["stdio"]
```

Remote with the static token, read from an environment variable that Codex sends in `Authorization`:

```toml
[mcp_servers.kedalio]
url = "https://core.example.com/mcp"
bearer_token_env_var = "KEDALIO_CORE_TOKEN"
```

Or leave `bearer_token_env_var` out and sign in with OAuth: `codex mcp login kedalio` (add `--no-browser` on a machine
without one). `codex mcp add kedalio --url https://core.example.com/mcp` writes the same table.

## Gemini CLI

`mcpServers` in Gemini CLI's `settings.json`. Local:

```json
{
  "mcpServers": {
    "kedalio": { "command": "/home/alice/.local/bin/kedalio-core", "args": ["stdio"] }
  }
}
```

Remote: `httpUrl` is the streamable-HTTP endpoint (`url` is for SSE, which Kedalio does not serve), with the token in
`headers`; the documentation also describes an OAuth flow for remote servers that advertise it.

```json
{
  "mcpServers": {
    "kedalio": {
      "httpUrl": "https://core.example.com/mcp",
      "headers": { "Authorization": "Bearer <token>" }
    }
  }
}
```

A literal token in `settings.json` is a secret in a file: prefer OAuth, or keep that file out of version control.

## Antigravity

Google's Antigravity (the app, the IDE and the `agy` command line) reads one file, `~/.gemini/config/mcp_config.json`; a
project can have its own in `.agents/mcp_config.json`. With the command line:

```sh
agy mcp add kedalio -- /home/alice/.local/bin/kedalio-core stdio
```

or by hand:

```json
{
  "mcpServers": {
    "kedalio": { "command": "/home/alice/.local/bin/kedalio-core", "args": ["stdio"] }
  }
}
```

It asks before each tool of a server. To let it use Kedalio without asking, add the rule in
`~/.gemini/antigravity-cli/settings.json`; `agy -p` needs it: there it cannot ask, so it refuses the tool and may answer nothing:

```json
{ "permissions": { "allow": ["mcp(kedalio/*)"] } }
```

It opens Kedalio's instructions by itself, but with a trivial question it sometimes answers without looking, and what you
said in passing is lost: the lines [above](#when-an-assistant-does-not-look-or-save-by-itself) in `~/.gemini/GEMINI.md` help. Antigravity also offers
Claude models; only a Gemini one was tried. Remote (not tried): the address goes in `serverUrl`; `httpUrl` is not read.

## ChatGPT

On the web ChatGPT cannot start a program on your computer, so only a running instance with a public https address works.
OpenAI's documentation says that its desktop app can (Settings, MCP servers, Add server, STDIO: `kedalio-core` with the
argument `stdio`), with the same configuration as Codex; that was not tried. On the web, in ChatGPT's
developer settings, create a custom app (a "plugin") for an MCP server, give it `https://core.example.com/mcp`, choose
OAuth as the authentication, then install it and enable its tools in a conversation. ChatGPT supports streamable HTTP
and SSE servers; availability depends on your plan and workspace settings, and the menu names change, so follow
OpenAI's current "developer mode" guide. How ChatGPT registers itself with Kedalio's OAuth server was not exercised.
