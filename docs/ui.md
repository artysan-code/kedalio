# See the memory in a browser

`kedalio-core ui` opens a page in your browser, on your own computer, to read your memory: search, a page with who wrote
each line and when, the pages it links to and from, the list of all pages (which you can reorder), the map of the whole memory, what is past its date or not checked for long, the questions the
memory could not answer, and what your assistants are reading and writing, live. It only reads: it changes nothing in
the memory. The page has a quiet look of its own, described in «How it looks» below (the font and the octopus's faces are inside the program, so nothing
is fetched from outside); the screens and their states are in [ui-states.md](ui-states.md), the decisions and the defences in [0010](adr/0010-the-local-page.md).

```sh
kedalio-core ui                                  # the data of this computer (as `kedalio-core stdio`)
kedalio-core ui -data /path/to/data              # another data folder
kedalio-core ui -server https://kedalio.example.com   # your Kedalio on a server
```

| Flag               | What it does                                                                                                                                                           |
| ------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `-data dir`        | The local data folder; empty: the platform's application data folder, as for `stdio`.                                                                                  |
| `-server url`      | Read a server's memory instead: `https://host`. `http://` only for `localhost`, `127.0.0.1` or `[::1]`.                                                                |
| `-bearer-env NAME` | With `-server`: the name of an environment variable that holds a bearer token, instead of signing in (a trial server, a script). The token is never a flag.            |
| `-lang it\|en`     | The page's language. By default it follows the memory's: a database in Italian gets an Italian page. English and Italian are complete; another language shows English. |
| `-listen addr`     | A loopback address to listen on; the default is `127.0.0.1` with a free port. Anything else is refused.                                                                |
| `-no-open`         | Do not start the browser: print the file to open.                                                                                                                      |

## Local

`kedalio-core ui` starts `kedalio-core stdio` on the same data as a child, and speaks to it as any local client does.
Nothing is signed in and nothing leaves the computer. The page ends when you press Ctrl-C, and takes the child along.

## On a server

The page signs in like any other client: in your system browser, on your server's own consent page. The server gets no
new address or setting; for it the page is one more connected client, listed in `/access` as «Kedalio page 7K3F». The
code (four characters, new at each start) is printed in the terminal and shown on the page: check that the consent page
says the same before you approve, because any program on your computer could ask under the name «Kedalio page».

- **Choose the access on the consent page.** `read` is enough for search, pages, neighbours and what to check again.
  The questions without an answer and the live activity are your own reading of the log and need `full`; with less,
  those two screens say so. `full` asks for your passkey.
- **The token lives in the memory of the running page and nowhere else:** no file, no keychain, no browser storage.
  Closing the page forgets it; the next start signs in again. The server keeps the client, with its refresh token valid
  until it expires, so after a few starts `kedalio-core clients` on the server lists several «Kedalio page» entries:
  `kedalio-core clients revoke <id>` removes one. (Remembering the sign-in between starts is planned.)
- A sign-in that ends while the page is open (you revoked it) shows a «Sign in» button; nothing opens by itself.
- A server older than 1.8.0 serves the search, the pages and the neighbours; the other screens say it is too old.

## Answers from a model

Off until you turn it on, in the chip under the question ("Answers from a model"). You give the API key of a provider
(Anthropic, OpenAI, OpenRouter, Google AI Studio, or a "compatible" server whose address you type, a local model
without a key included), pick a model from the list the key allows, and agree to the sentence that names the provider,
its host and this memory. Then the chat shows, above the pages the memory finds, an answer the model writes from them,
marked "written by <model> from these pages".

- What leaves the computer: the question and, for up to 8 found pages, path, author and up to 1,500 characters of text
  (6,000 in all). No page found, no call. The model has no tools. The answer is shown as text; `[[links]]` in it open
  only pages that were sent.
- The key: in the system keychain (macOS Keychain, Windows Credential Manager, Secret Service), else in the process
  memory for this run, never in a file. `KEDALIO_AI_KEY` with `KEDALIO_AI_PROVIDER` (and `KEDALIO_AI_BASE_URL`) wins and
  is never stored. Changing provider or host forgets the key. A "compatible" provider set this way cannot use "local
  network" (that tick is in the form only): an `http://` address on this computer works, one on your network does not.
- Limits: 4,096 output tokens, one answer at a time, 30 an hour. Errors are one of a few fixed sentences; the provider's
  own words are never shown. The rule is [0012](adr/0012-answers-from-a-model.md).

## Safe on a shared computer?

The page listens on `127.0.0.1` only, answers nothing without a secret that changes at every start and is never in a
command line, checks the `Host` and where each request comes from, and sends a strict content security policy. What
it does not defend against, and the rest, is in [0010](adr/0010-the-local-page.md) section 4.

On Linux the page's process asks not to be dumped, so another process of your user cannot read the token from memory.

## How it looks

The guide of the app's look. [MANIFESTO.md](../MANIFESTO.md) stays the style of the site, the videos and the social
posts; the app takes from it only the symbol and the accent.

- **One quiet column.** No sidebar: the symbol small on the left (it leads home), the screens in the middle (Pages, Map,
  To check, Unanswered, Activity; the list is in one place of `web/pages.html`), the hint of the search key on the right.
  Text sits in a narrow reading column; lists and the home use a wider one. On a phone the menu is a row that scrolls
  under the symbol.
- **Search first.** A large field the whole width of the column, on the home and on the search screen. `/` or Ctrl K
  (⌘K on a Mac, written by the page's script from what the browser says of itself) opens it from any screen: the field
  where there is one, else the search screen. Results and lists are airy rows in aligned columns: title, area, when,
  with tabular numbers; the whole row is the link.
- **Hierarchy by size, weight and space**, not by lines and boxes: no rules between rows, no cards. A title is 44 px
  bold, a section label 15 px semibold, the text 16-17 px; the smallest text is 13 px.
- **Colour.** Near-white and near-black surfaces with neutral greys; one accent, the brand blue (`#1B3CC4` on light,
  `#AFBEFF` on dark), only for what is pressed or selected (the current screen with a soft tint, the primary button,
  the open row, the live dot). Yellow only behind a word the search found. Danger is a soft red chip, never a filled
  block. The roles are CSS variables at the top of `web/ui.css` (`--ground --surface --text --muted --line --accent
  --accent-soft` ...), light and dark with the same care; `prefers-color-scheme` decides. Text is at least 4.5:1.
- **Type.** One font: Inter, variable weight, in the program as `web/inter.woff2` (the Latin range; SIL Open Font
  License 1.1, `web/OFL-inter.txt`). Nothing is fetched. A code span uses the system's monospace.
- **Who wrote what** is a dot in the margin of each block; pressing it (a real button, `<summary>`, reachable by Tab,
  closed by Esc or a press elsewhere) opens a small sheet with the author and the day. Below 1100 px the sheet opens
  under the dot. The full list is still under «Who wrote what» at the end of the page.
- **Activity** lines are sentences; a line opens when pressed to show its details, and stays open while the list
  refreshes.
- **Neighbours.** The drawing has the page in the middle, on a solid ground: the threads pass under it, never over its
  name. At 640 px and below the drawing yields to the three lists.
- **The octopus** appears only on an empty or failed screen, small and still. Waiting is a dimmed layout of grey bars.
- **Movement** is short and physical (at most 240 ms): a screen rises by a few pixels, a sheet fades in, the rows of
  the list slide to their new place when reordered (a FLIP with `transform` only), the live dot breathes.
  With `prefers-reduced-motion` nothing moves.
- **The order of the pages** (`/pages`): up to 200 pages, in a segmented control: Most recent, Most linked, By area,
  To check again. The server sends the list most recent first and each row carries `data-updated`, `data-degree`,
  `data-area`, `data-due` and `data-rank`; `web/pages.js` reorders the same rows in place, with groups for area and for
  «Past their date» / «Not checked for long». The choice is kept in `localStorage` (no cookie). Without the script the
  list stays in the server's order and the control is hidden. «Most linked» needs the graph of the memory
  (`memory_list what=graph`, the owner's full reading); when the core cannot give it the option is off and the page says
  why, and «To check again» likewise.
- **The first screen.** `/` is the question «Ask your memory» in the middle, the Map of the memory blurred behind it; pressing outside brings the Map to focus, typing or Esc brings the question back (see «The first screen» in ui-states.md). Ctrl K (⌘K) opens a command palette on every screen. The old 2D map is gone.
- **Scripts.** `web/app.js` and `web/shell.js` are on every screen (key hint, shortcuts, sheets, the live activity, the palette); `web/map3d.js` (the engine) only on the first screen and the Map; `web/pages.js` only on
  the Pages screen. All are the page's own files: the content security policy is unchanged, no
  inline style or script, no request to anywhere else, and the text of a page is always text.
- **Checks of the look.** `TestGallery` (see [ui-states.md](ui-states.md)) writes every screen and state with invented
  Italian data; pictures are taken at 1280 and 390 px, light and dark, and checked for horizontal overflow, text under
  12 px and contrast under 4.5:1.
