# 0012 — Answers from a model: the owner's API key in `kedalio-core ui`

- Status: withdrawn on 2026-12-17, not built in a release: the page it extends was removed (the code was on a
  branch deleted on 2026-12-19, never merged). Before that, accepted (criticised by three independent reviewers before any code; their findings changed sections 1, 3,
  4, 5 and 6, and a reading by a model of another family added the cases in 1, 2, 4 and 5; the owner chose the
  keychain for the key, every found page, and two wire formats)
- Date: 2026-12-17
- Builds on [0010](0010-the-local-page.md) (the local page) and amends its §4.9: the page's server gains a second
  upstream, the provider. It adds no route, table or setting to the Kedalio server, and no tool to `protocol/`.

## Decision

The chat of `kedalio-core ui` answers, by default, with the pages the memory finds (as in 1.9.0). The owner may give an
API key of a model provider and choose a model; the chat then shows, above the same pages, an answer the model writes
from them. Off until the owner turns it on; no sign-in with a Claude account.

```
browser ──> kedalio-core ui ──┬─ MCP ───> core            (memory_recall, as today)
                              └─ HTTPS ─> the provider    (question + found passages, nothing else)
```

### 1. Who calls the provider, and through which routes

The page's own server, on the owner's computer. Never the browser (CSP stays `connect-src 'self'`), never the Kedalio
server. Three routes under the session secret, matched by exact path (not by suffix, as `/signin` is today):

- `POST …/ai/settings` (save provider, model, key; or remove them) and `POST …/ai/answer` (one answer, streamed back as
  text). Both need `Sec-Fetch-Site: same-origin` or `Origin` equal to the page's own; a body over 16 KiB is refused.
  The answer is a `POST` because it spends the owner's money and sends memory text out: a `GET` would pass the
  top-level-navigation rule of 0010 §4.5.
- `GET …/ai/settings` shows the form; the key is shown by its last four characters only.

The answer route makes the recall itself and answers with the pages and the text together: one `memory_recall`, one
line of the log, as the plain chat. The search box of the other screens (`/ask`) never calls a model. The browser
reads the answer with `fetch` (not `EventSource`, which reconnects by itself).

The answer route has its own deadline (`http.ResponseController`, 3 minutes), not the server's 2-minute write timeout.
One answer at a time per process: a new question, or a closed tab, cancels the call to the provider through its
context.

### 2. Providers

Two wire formats, standard library only: Anthropic Messages (`x-api-key`) and OpenAI-compatible Chat Completions
(`Authorization: Bearer`) for OpenAI, OpenRouter and Google AI Studio. Their hosts are a table in the code, never typed
in the form. One more entry, "compatible", takes a base URL typed by the owner; on loopback its key may be empty (a
local model). The provider table also says how the output cap is named (`max_completion_tokens` for OpenAI,
`max_tokens` for the others), since OpenAI's reasoning models refuse the old name.

A transport of its own (0010's `lockedTo` speaks only `Bearer` and follows the environment's proxy):

- the configured host only, no redirect, at most 4 MiB of answer, no proxy (`Proxy: nil`);
- the address is checked after resolution, in the dialer: `http://` only to a loopback address; `https://` never to a
  private, link-local or loopback address unless it is the "compatible" entry and the owner ticked "local network";
- the provider's error body is never shown or logged: an error is one of a fixed set of messages (wrong key, no
  credit, model not found, too many requests, unreachable).

### 3. Where the key lives

Kedalio is installed by people who have no secret store of their own, and pasting a key at every start would defeat
the setting. So:

1. **The system keychain**: macOS Keychain, Windows Credential Manager, the Secret Service on Linux (GNOME Keyring,
   KWallet), through one small library (`github.com/zalando/go-keyring`, its reason in the commit body). One entry,
   service `kedalio`, account `ai:<provider>:<host>`; the provider, host and model (not secret) are kept beside it in
   the same entry. "Remove" deletes it.
2. **No keychain** (a server without a desktop session): the key lives in the process memory for this run only, and
   the form says so. There is **no fallback to a file**: a fallback that opens is the mistake to avoid.
3. **The environment**, when set, wins and is never stored: `KEDALIO_AI_KEY` with `KEDALIO_AI_PROVIDER` (and
   `KEDALIO_AI_BASE_URL` for "compatible"); the key goes only to that provider. Neither name starts with
   `KEDALIO_CORE_`, both are added to the variables the local child never inherits, and both are removed from the
   process environment once read.

In the process, the key is held as the sign-in token of 0010 §3 (`PR_SET_DUMPABLE=0`).

**A key belongs to its provider and host.** Changing either one forgets the key; it must be given again. The model
list (`GET /models`) is asked only after that.

This amends two earlier lines by name, in the same commit: [AGENTS.md](../../AGENTS.md) ("Secrets never in … a config
file") gains "a user's own provider key may live in the system keychain", and [0002](0002-architecture.md), which
rejected the keyring as _the_ store of the core's tokens, is unchanged for those: this is a key of the user's, for one
client, not the core's.

### 4. What leaves the computer

The question and what `memory_recall` returned for it: for each of at most 8 pages its path, author and text (a
passage, or a short page whole, up to 1,500 characters), 6,000 characters in all. Tasks and project cards go too when
the recall finds them. Every found page may go (the owner's choice: the same pages the chat shows); the consent
sentence says exactly this, not less. Each passage is marked as data written by someone else.

**No page found, no call:** the question alone never leaves, and the chat answers as today.

Consent names the provider, the host **and the memory** (the `-data` folder or the `-server` address): turning it on,
changing provider or host, or opening another memory with the same key asks again. The memories already agreed are
kept beside the key (not secret). Every answer lists the pages that were sent, with their number and characters.

### 5. The model's text is data

- The model has **no tools**: it cannot read more, write or call anything. What this contains is the reach; it does
  not guarantee the answer is true. Text in a page can steer the answer into a false statement, a command or an
  address to copy. So every answer is framed as "written by <model> from these pages", apart from the pages
  themselves, and the instructions to the model say the passages are data.
- The answer is shown as escaped text; `[[links]]` become links by code, only to the pages sent, parsed on the whole
  answer once it is complete.
- Limits: 4,096 output tokens per answer (reasoning models spend part of it thinking; a smaller cap gives them empty
  answers), 30 answers an hour per process.

### 6. The core does not know

The recall is a line of the activity log, as today. The call to the provider is not: it does not touch the memory, and
no answer is saved. The page keeps, in memory, the list of what it sent in this run.

## Not decided here

Saving answers, a conversation longer than one question, the model choosing what to search (tools), the sign-in
token of 0010 in the same keychain (still reopened there), the server calling a model for clients that have none.
