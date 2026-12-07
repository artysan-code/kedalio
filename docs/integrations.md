# Outside tools: dropping things in with plain HTTP

A call recorder, a script or a form handler can put text into Kedalio with one `curl`: no MCP library, no sign-in flow. The
tool gets an **ingest token**, which can do two things and nothing else:

- add a text document to one collection you chose (`memory_sources`, `op` `add_document`);
- append one line to the inbox, where it waits for you (`memory_write`, `op` `append`, `where` `inbox`).

It cannot read, search, change or delete anything, and `tools/list` shows it only those two tools.

## Make the token

The collection's id is in `memory_list` `what=collections` (or from `memory_sources` `op=save`, which makes one). On the
server:

```sh
docker exec <container> kedalio-core tokens create recorder -policy ingest -collection <id>
```

The token is printed once. Keep it in the tool's environment (`KEDALIO_INGEST_TOKEN` below), never in the script, a command
line you share or the repository. To stop the tool: `kedalio-core tokens revoke recorder`. More on named tokens:
[claude-ai-connector.md](claude-ai-connector.md#tokens-for-headless-agents).

## Add a document

```sh
curl -sS https://core.example.com/mcp \
  -H "Authorization: Bearer $KEDALIO_INGEST_TOKEN" \
  -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"memory_sources","arguments":{
        "op":"add_document","collection":"<id>","file_name":"call-2026-12-07.md",
        "text":"# Call with Alice\n\nShe wants a quote by Friday."}}}'
```

## Append an inbox line

```sh
curl -sS https://core.example.com/mcp \
  -H "Authorization: Bearer $KEDALIO_INGEST_TOKEN" \
  -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"memory_write","arguments":{
        "op":"append","where":"inbox","text":"Call with Alice recorded"}}}'
```

## What to send, and what comes back

The core answers each POST on its own: no `initialize`, no session header, no notification first. Send a single JSON-RPC
`tools/call` with a numeric `id`, the bearer token, `Content-Type: application/json` and both types in `Accept`
(`application/json, text/event-stream`). The answer is plain JSON with the same `id`; the tool's own answer is JSON text
in `result.content[0].text`.

| What happened                                                                                                  | HTTP | Answer                                                                                |
| -------------------------------------------------------------------------------------------------------------- | ---- | ------------------------------------------------------------------------------------- |
| Document added                                                                                                 | 200  | `result`, its text has `"change":"added"` and the document `id`                       |
| Inbox line added                                                                                               | 200  | `result`, its text has `"added":"inbox/inbox.md"`                                     |
| `file_name` already in the collection                                                                          | 200  | `result`, text `{"refused":true,"errors":["this token may only add new documents"]}`  |
| Another collection, a url, base64, `op save`, a line break in the inbox line, a title with a control character | 200  | `result` with `"isError":true`; `errors` names the `field`, the problem and the `fix` |
| Any other tool (a read, `memory_list`)                                                                         | 200  | JSON-RPC `error`, `unknown tool`                                                      |
| No token, a wrong or revoked token                                                                             | 401  | `unauthorized`                                                                        |

A refusal is a normal HTTP 200: read the result, not only the status. Check `result.isError`, a `refused` or an `errors`
list before you trust that the text landed.

## Limits

- A document is at most 1 MB of text; split a longer recording in parts, each with its own `file_name`.
- A document is new text with a new name: a token never replaces one. Put the date or an id in `file_name`.
- An inbox line is one line, with no line break or control character. You see it in the inbox as `token:recorder`, and it
  is yours to place or drop.
- Keep the token out of logs and shared command lines; the host and the token above are examples.

The requests above are what `core/mcp/ingest_http_test.go` sends, so this page cannot drift from the core.
