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

The log leaves out the page's own readings: `memory_list` with `op` `activity` or `graph`, and with no `op` at all (the
recent list the page itself polls). That last one is a declared compromise: an assistant's own `memory_list` with no `op`
is hidden from this screen too.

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
a preview with area, date, up to six linked pages, «Open the page» and «Neighbours». Pressing outside the card, or Ctrl K
«Map», brings the Map to focus (`setFocus(1)`); typing, Esc or `/` brings the question back (`setFocus(0)`),
both reversible mid-way. Under the field: «To check again · N» and «Unanswered · N» with the numbers the core gave (the
second only for a sign-in with full access), Pages, Activity: quiet text on one line, no buttons. The Map is reached by the
click outside and by Ctrl K; «See as a list» is in Ctrl K and in the small guide text at the foot of the Map. Ctrl K (⌘K) opens
the palette on every screen: the destinations are filtered in the page while typing, with no request; the pages are searched
only by Enter or by the entry «Search the pages for …» (one `/ask`, one line of the log), and the result count is announced.

| Address              | Answer                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| -------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `/ask?q=`            | `{status, q, count, hits: [{path, href, title, title_marks?, area, when?, snippet?: [{t, m?}]}]}`: the search, 1 to 300 characters, at most 20 pages; text only, `m` marks a found word; one `memory_recall` in its default mode with a budget of 1200 tokens (the pages with their passages; a page with none shows about 160 characters of its body around the first word asked for, or its start), nothing else; the question is counted in characters and refuses control characters; the core's own pages (`views/…`, see `isSystemPage`) are left out here, on the Pages screen, the Map and the list; a word is marked where it starts a word of the text (so «invoice» marks «invoices» but «ai» is not marked in «said»); a question equal to the one in flight is not sent again, a different one cancels it |
| `/map/data`          | the graph `{nodes: [[path, title, day, degree]], links: [[i, j]], total, more}`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `/map/events`        | `{cursor, events: [{path, kind, by, at, text}]}`: the engine pulses the pages an assistant read or wrote; polled every 10 s, 60 s after six answers with nothing new (not by the owner's idleness), not at all while the tab is hidden; it stops for `needs-full` and `too-old` and after three failures in a row                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `/map/preview?path=` | `{status, path, excerpt}`: the start of one page as plain text for the card of a chosen point, at most 280 characters (markup marks, links and the page's own title line are taken out as in `/ask`); one `memory_read` of that page, which is a line of the log like any reading, nothing written; the path is checked as everywhere else; set as text only                                                                                                                                                                                                                                                                                                                                                                                                                                                           |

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
`neighbour`), `n` the neighbour, Enter opens the selected page, one Esc closes the preview and goes back to the question,
any letter goes back to the question with that letter typed. The list and the palette close with Esc. `prefers-reduced-motion`:
the question fades instead of sliding, the preview and bars fade in 160 ms, the engine is told. On a phone (up to 640 px) the
question is a sheet from the bottom, «Question» and «See as a list» are buttons under the Map, targets are 44 px.

**Keyboard and screen reader.** The page (`shell.js`) gives the canvas focus in the Map state (`tabindex="-1"`, programmatic)
and is the only one that reads keys: the engine has no key handler, so each arrow makes exactly one `m.step()`. Right and
down go to the next linked page, left and up to the previous one (Shift: the best-linked neighbour; `n` too), Enter opens
the selected page, one Esc closes the preview and brings the question back (not two steps); typing a character goes to the question. What
an assistant touched is said in a polite live region. The picture has a text description (the canvas's `aria-label`), and
the list («See as a list») is the same content with real links.

**Safety (ADR 0010).** The content security policy is the one of every screen: the worker falls under `script-src 'self'`
(`worker-src` falls back to it). No inline script or style; titles reach the page only through `textContent` and the
canvas's `fillText`, never as markup; no request leaves the page's own address; each of the three endpoints makes one
read of the core (a line of its log), the script asks for events every 10 s while the tab is visible and slows to 60 s after
about six answers with nothing new (it stops for `needs-full` and `too-old`). Typing
filters titles and paths at once, locally; the text search (a recall, a line in the log and in «Unanswered») runs only on Enter.

**Measured** (Chromium headless, software canvas, 1280 by 800, invented memories; the method and the numbers are in the
notes of the change): the camera holds 60 frames a second while zooming and dragging with 600, 2000 and 5000 pages, and the
first opening of 5000 pages is ready in about 1.4 s.

## Mappa 3D

`window.KedalioMap` (`web/map3d.js`, with `web/gl.js` and the worker `web/map3d-worker.js`, all loaded with `<script src>`
from the page's own address) draws the memory as a 3D map behind the chat. It makes no request: the page hands it the data
in the shape of `/map/data` (`nodes: [path, title, updatedDay, degree]`, `links: [[i, j]]`).

```
const m = KedalioMap.create(canvas, { data, theme: 'light'|'dark', reducedMotion, cacheKey, strings: { root, label } });
m.ready            // resolved at the first drawn frame; rejected with an error whose `code` is 'no-webgl2' when WebGL2 is missing
m.setFocus(p, { animate, duration })   // 0 = blurred (chat), 1 = sharp (Map); continuous, reversible from where it is
m.getFocus(); m.highlight(paths); m.clearHighlight(); m.pulse(paths, 'read'|'write')
m.select(path|null); m.onSelect(cb)    // cb(path|null, { x, y, path, title, area, areaKey, updated, degree, neighbours: [{ path, title }] })
m.onHover(cb)      // cb(path|null, { x, y, title, area })
m.filterArea(key|null); m.step('next'|'prev'|'neighbour'); m.areas()   // [{ key, name, color, count }]
m.project(path)    // { x, y, visible } in css px of the canvas, for a preview that follows a point; m.resetView()
m.setTheme(t); m.setReducedMotion(b); m.resize(); m.destroy(); m.stats()
```

**Without WebGL2** `ready` rejects (`code: 'no-webgl2'`), `areas()` still answers from the data and every other call does
nothing: the page shows its list. **0 points**: one transparent frame, no loop. **1 to 30 points**: bigger points, the cloud
fills less of the view; area names never sit on points that are selected.

**Look.** One colour per area (ten per theme, picked for contrast against the grounds and for distance under protanopia,
deuteranopia and tritanopia), and never the colour alone: every point is a round dot (a shape does not survive the blur: crosses and triangles turn into stars), so the area is told by
colour and by its name in a pill (shown only when the Map is in focus, not behind the question) over the picture (HTML, `textContent`, collision-free, the larger area keeps its place). Depth: near
points are large and crisp, far ones small, soft and faded (at the sharp state the 98th percentile dot is 7 times the 2nd, 17 px against 2.5 px on 1920x950); the camera drifts slowly so near and far parallax. `p` moves
blur, distance and camera together. The canvas is transparent: the page's ground shows through.

**Layout.** A quick deterministic layout (areas on a sphere, points scattered by the hash of their path) is drawn at once
(first frame in tens of ms); the worker refines it (springs along links, local repulsion, a pull to the area's place; no
random number) and the points slide to the refined place, never jumping. The refined positions are kept, as numbers only,
in `sessionStorage` per `cacheKey` and fingerprint of pages and links (the last three); an entry of the wrong length or with
non-finite numbers is ignored. The worker is created only from the engine's own origin.

**Keyboard.** The canvas is a tab stop only while the Map is the screen (arrows work from it; its thin frame shows for the keyboard only). `neighbour` walks to the best-linked page, `next`
and `prev` cycle the linked pages of where the walk started; with no selection the best-linked page is chosen.
Pointer (only when `p` > 0.6): drag turns, wheel or pinch zooms, a tap selects, hovering lights a point and its links.
`reducedMotion`: no drift, no ring pulses (a still halo), focus changes in 160 ms, no slide.

**Safety (ADR 0010).** No `innerHTML`, `eval`, `Function`, `importScripts`; page titles reach the page only as `textContent`; the
overlay's styles are set through the CSSOM (allowed by `style-src 'self'`); messages between page and worker carry typed arrays
only and are checked on both sides.

**Colours.** Light grounds `#fbfbfd`, dark `#0d0d0f`. Light: `#353fc1 #e64a1b #823b4f #198ce2 #648e50 #a45f83 #5e4784 #b23f09 #8459b3 #4163e4`
(contrast 3.45 to 7.72). Dark: `#9d6df9 #ef5326 #26e9ec #ffc336 #c1758d #7ab0f9 #b0dd9c #ee8d9f #6193cb #c0af4d` (5.49 to 12.9).
Smallest distance between two colours (Oklab x100, Machado simulation): light 7.6 (deuteranopia), dark 8.5; under normal
sight 10.1. Ten colours cannot be farther apart than this: the colour alone tells two areas apart at 7.6 (deuteranopia) at the least, which is declared here as the floor; the area's name in the label carries the rest.

**Measured** (invented memories, 1280 by 800, chat and Map state, drag, wheel and focus change; real GPU = AMD Radeon via
ANGLE): Chromium and Firefox with the GPU hold 60 fps at 5, 30, 600, 2000 and 5000 points (uncapped Chromium: over 1800 fps
even at 5000 during a focus change); first frame 10 to 42 ms, the worker refines 5000 points in 0.5 to 0.8 s. Chromium on
SwiftShader (software): 60 fps up to 30 points, 35 to 60 at 600, 8 to 23 at 2000, 2 to 10 at 5000 (first frame 287 ms).
**Safety (ADR 0010).** Same policy as every screen: `map3d.js` and `shell.js` are files of the page, no inline script or style;
every text from the memory enters with `textContent`; no request leaves the address; `/ask` is a GET that names no tool and
takes no operation from the browser (a test sends hostile input and reads the arguments of the call).
