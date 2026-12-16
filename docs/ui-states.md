# The page's screens and their states

The screens and their states, and how each is drawn in the Kedalio look (the Manifesto style, work room: no grain, no tilt,
no cards, no shadows). Yellow only behind a word that was found; one filled blue thing per view; the octopus only on an
empty or failed screen. The rules that hold for any look are in [0010](adr/0010-the-local-page.md): no inline script or
style, no request to any other address, page text only ever as text.

Every screen's `<body>` carries `data-screen` (which screen) and `data-state` (which state, from the table below), and
the connection is in `#connection[data-connection]`, so a style or a test can address each state without reading the
text. The same words are the `st…` constants of `core/ui/screens.go`.

## Screens

| Screen         | Address (under the page's secret path)      | What it shows                                                                                     | Asks the core                                                                        |
| -------------- | ------------------------------------------- | ------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------ |
| The question   | `/`, `/ask?q=`                              | «Ask your memory» with the Map behind it, the pages found, the way to every screen (see below)    | `memory_list`, `what=graph`, `what=due`, `what=unanswered`, `memory_recall` (search) |
| The Map        | `/map`, `/map/data`, `/map/events`          | the same screen on the sharp Map, the pages as a list when it cannot be drawn                     | `what=graph`, `what=activity`                                                        |
| Search         | `/search?q=`                                | a search box and the hits (the form of the question without the script)                           | `memory_recall` (search)                                                             |
| Pages          | `/pages`                                    | up to 200 pages in a list the owner reorders (Most recent, Most linked, By area, To check again)  | `memory_list`, `what=due`, `what=graph` (degree)                                     |
| Page           | `/page?path=`                               | the text, `[[links]]` that resolve become links, and **who wrote each run of lines** (`#authors`) | `memory_read` (twice: page with links, then authors)                                 |
| Neighbours     | `/neighbors?path=`, `/neighbors.json?path=` | pages it links to, pages that link to it, related ones; the JSON is for a graph                   | `memory_read` links                                                                  |
| To check again | `/due`                                      | pages past their `until`, pages not checked for long                                              | `memory_list` `what=due`                                                             |
| Unanswered     | `/unanswered`                               | questions the memory could not answer, with how often                                             | `memory_list` `what=unanswered`                                                      |
| Activity       | `/activity`, `/activity.json`               | what clients read and wrote, live (the one script of the page polls every 10 s)                   | `memory_list` `what=activity`                                                        |

## The states of a screen

A screen is in exactly one state. The frame (navigation, connection line) is the same in all of them.

| State (`data-state`) | When                                                                                                                                 | What the screen says                                                                                                                                                  | What the owner can do                   |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------- |
| `ready`              | the call answered with something                                                                                                     | the screen's content                                                                                                                                                  | follow links                            |
| `empty`              | the call answered with nothing: no pages, no hits, nothing due, no question, no log line, a page with no links, no query typed       | a sentence that says why it is empty (a search with no hit also says the question is now in the unanswered list)                                                      | search, go to another screen            |
| `connecting`         | the local core is starting, or the server is being reached                                                                           | "Connecting…" (the page reloads itself every 3 s)                                                                                                                     | wait                                    |
| `signing-in`         | a server's sign-in is open in the system browser                                                                                     | "Waiting for you to sign in", the code of this start (`Kedalio page 7K3F`) that the server's page must show, and a link to open the sign-in page if no window came up | sign in there                           |
| `needs-sign-in`      | the sign-in ended (the access was revoked or its refresh ran out)                                                                    | "The sign-in ended" and a **Sign in** button (`form[action$="/signin"]`)                                                                                              | press the button                        |
| `failed`             | the local core did not start (locked, wrong folder) or the server cannot be reached                                                  | what went wrong in one line, a **Sign in** button to try again                                                                                                        | try again; the terminal has the rest    |
| `slow`               | the core did not answer in 30 s                                                                                                      | "The core did not answer in time. Reload to try again."                                                                                                               | reload                                  |
| `too-old`            | the core predates the call (before 1.8.0: due, unanswered, activity, authors)                                                        | "This core is too old for this screen"; on a page, only its authors section says it, the page itself shows                                                            | upgrade the core                        |
| `needs-full`         | the server signed this client in with less than full access, and the screen is the owner's reading of the log (unanswered, activity) | "needs a sign-in with full access"                                                                                                                                    | raise the client's access on the server |
| `not-found`          | a page path that does not exist (HTTP 404)                                                                                           | "There is no such page."                                                                                                                                              | go back, search                         |
| `error`              | any other refusal or failure of the core                                                                                             | its words, as text, in one line, with no credential                                                                                                                   | reload                                  |

Per screen, what can happen:

|                 |   ready    |                 empty                  | connecting / signing-in / needs-sign-in / failed | slow |   too-old    | needs-full | not-found | error |
| --------------- | :--------: | :------------------------------------: | :----------------------------------------------: | :--: | :----------: | :--------: | :-------: | :---: |
| Recent / search |    yes     |          yes (also: no query)          |                       yes                        | yes  |      no      |     no     |    no     |  yes  |
| Pages           |    yes     |                  yes                   |                       yes                        | yes  | part (below) |     no     |    no     |  yes  |
| Page            |    yes     | no (a page may be empty text: `ready`) |                       yes                        | yes  | authors only |     no     |    yes    |  yes  |
| Neighbours      |    yes     |             yes (no links)             |                       yes                        | yes  |      no      |     no     |    yes    |  yes  |
| To check again  |    yes     |                  yes                   |                       yes                        | yes  |     yes      |     no     |    no     |  yes  |
| Unanswered      |    yes     |                  yes                   |                       yes                        | yes  |     yes      |    yes     |    no     |  yes  |
| Activity        | yes (live) |                  yes                   |                       yes                        | yes  |     yes      |    yes     |    no     |  yes  |

The page's authors section (`#authors`) has its own `data-state`: `ready`, `empty` (no line has a recorded author),
`too-old`, or one of the error states, so a page still shows when only the authors cannot be read.

## How a state looks

| State                      | Face       | What is drawn                                                                                          |
| -------------------------- | ---------- | ------------------------------------------------------------------------------------------------------ |
| `ready`                    | none       | the content; the current screen has a soft tint in the menu                                            |
| `empty`                    | asleep     | one sentence; no action (the search field is already there). A search with no query has no face        |
| `connecting`, `signing-in` | none       | the layout dimmed (grey bars), a chip, one sentence; while signing in, the code of this start in words |
| `needs-sign-in`, `failed`  | none, sigh | one sentence and the one **primary** button (Sign in, Try again)                                       |
| `slow`                     | none       | a danger chip with its icon, one sentence, Reload                                                      |
| `too-old`, `needs-full`    | none       | a neutral chip with its icon («Needs a newer Kedalio», «Needs full access»), one sentence              |
| `not-found`, `error`       | sigh       | one sentence and one action (Back to the pages, Reload)                                                |

On a page, the authors section can be in its own state without hiding the page: a chip «Not available» and the words.
Everything is checked at 390 and 1280 px, in the light and the dark scheme (the page follows the system), with the
keyboard (a skip link first, then the navigation, a 2 px focus ring everywhere) and with no horizontal overflow.

**Pages.** The list is the one thing the screen needs: when it cannot be had the whole screen is the state (`slow`, `error`,
`needs-sign-in`...), and a memory with no pages is `empty`. «Most linked» (the degree from the graph of the memory) and
«To check again» each read on their own and, when the core cannot answer (`too-old`, `needs-full`, a slow or failed
read), their option is switched off with the reason under the control, the list still showing. The control is hidden
without the script. See [ui.md](ui.md#how-it-looks) for the order and how it is kept.

To see every screen in every state with invented data, run
`KEDALIO_UI_GALLERY=<an empty folder> go test ./core/ui -run TestGallery`: it writes one HTML file per state that a
browser opens straight from disk.

## Live activity

`/activity.json` answers `{status, message?, activity[]}` with the same `status` words. The script keeps the table
fresh while the tab is visible, sets `document.body.dataset.state` to the answer's status, writes `#live-status`
("live", or the message), slows to every 30 s while the state is not `ready` or `empty`, and writes text only
(`textContent`).

## What the look must keep

- Every address in a link or a form starts with the page's secret path (`data-base` on `<body>`): relative links
  would lose it. The templates in `core/ui/web/pages.html` build them from `{{.Base}}`.
- Stylesheets, fonts, images and the scripts are the page's own files under `/static/` (`ui.css`, `app.js`, `pages.js` on the Pages screen, `inter.woff2`, SVGs; the font's licence is `OFL-inter.txt` beside it); no font, image or script
  from another address, and no inline `style` or `script`: the content security policy forbids them.
- Nothing in a page of the memory is markup: titles, paths, authors, excerpts and questions are escaped text.

## The first screen: the question, with the Map behind it

`/` is a field «Ask your memory» in the middle of the screen with the Map of the memory behind it, blurred; `/map` is the
same screen on the Map (the sharp state: the question has gone up and out of the way). Both are one template (`web/shell.html`)
drawn by `shellFill` (`core/ui/shell.go`); the frame of the other screens (menu on top) stays for them. The engine is
`window.KedalioMap` (`web/map3d.js`, described in «Mappa 3D» below); the shell only moves things (`web/shell.js`, `web/shell.css`)
and has no words of its own: the page carries them in `#shell-words`.

**What the question does.** Enter asks `/ask?q=` (below): the answer is the pages found, each with its passage and the
searched word in yellow, and their points light on the Map (`highlight`). Pressing a page selects it on the Map (`select`):
a preview with area, date, up to six linked pages, «Open the page» and «Neighbours». Pressing outside the card, or the
«Map» chip, brings the Map to focus (`setFocus(1)`); typing, Esc or «Question» brings the question back (`setFocus(0)`),
both reversible mid-way. Under the field: «To check again · N» and «Unanswered · N» with the numbers the core gave (the
second only for a sign-in with full access), Pages, Activity, Map, «See as a list». Ctrl K (⌘K) opens the palette on
every screen: the destinations and a page by its words (`/ask`), arrows and Enter.

| Address       | Answer                                                                                                                                                                                                                                   |
| ------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `/ask?q=`     | `{status, q, count, hits: [{path, href, title, title_marks?, area, when?, snippet?: [{t, m?}]}]}`: the search, 1 to 300 characters, at most 20 pages; text only, `m` marks a found word; one `memory_recall` (mode search), nothing else |
| `/map/data`   | the graph `{nodes: [[path, title, day, degree]], links: [[i, j]], total, more}`                                                                                                                                                          |
| `/map/events` | `{cursor, events: [{path, kind, by, at, text}]}`: the engine pulses the pages an assistant read or wrote; polled every 10 s, 60 s when idle or hidden                                                                                    |

**States of the part behind the question** (`body[data-map]`; the question and the other screens work in all of them):

| `data-map`                                   | When                                           | What the owner sees                                                                                                       |
| -------------------------------------------- | ---------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| `ready`                                      | the graph has pages                            | the Map; with 30 pages or fewer (`data-few`) the line «Only a few pages so far…»; with no links (`data-nolinks`) its line |
| `empty`                                      | the memory has no page                         | the small asleep octopus, «Nothing in the memory yet», the field active; no canvas                                        |
| `too-old`                                    | the server predates `what=graph`               | no canvas; a line that says the Map needs a newer server; the recent pages as a list                                      |
| `needs-full`                                 | the sign-in has less than full access          | no canvas; a line that says it needs full access; the recent pages as a list                                              |
| `slow`, `error`                              | the graph could not be read in time, or at all | no canvas; the line; the recent pages as a list                                                                           |
| engine absent or `ready` rejects (no WebGL2) | the script cannot draw                         | the canvas goes away, the page becomes `nomap`: the question, a line, the list of pages by area                           |
| the server is slow                           | the page is up, the graph is on its way        | the question works at once; «The Map is on its way…» after 1.2 s; the Map fades in when `ready` resolves                  |

The list (`#maplist`) is always the real pages as links, by area, the best linked first (40 per area, with a pointer to the
Pages screen); it is shown in place of the Map when there is none and on top of everything on «See as a list» (filter field,
Esc closes). An expired sign-in, a failed or slow core, and the connecting states are the ordinary state screens.

**Keyboard.** Question: Enter asks; `/` and Ctrl K as everywhere. Map: arrows step between linked points (`step`; with Shift
`neighbour`), `n` the neighbour, Enter opens the selected page, Esc closes the preview and then goes back to the question,
any letter goes back to the question with that letter typed. The list and the palette close with Esc. `prefers-reduced-motion`:
the question fades instead of sliding, the preview and bars fade in 160 ms, the engine is told. On a phone (up to 640 px) the
question is a sheet from the bottom, «Question» and «See as a list» are buttons under the Map, targets are 44 px.

**Safety (ADR 0010).** Same policy as every screen: `map3d.js` and `shell.js` are files of the page, no inline script or style;
every text from the memory enters with `textContent`; no request leaves the address; `/ask` is a GET that names no tool and
takes no operation from the browser (a test sends hostile input and reads the arguments of the call).
