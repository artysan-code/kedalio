# The page's screens and their states

The screens and their states, and how each is drawn in the Kedalio look (the Manifesto style, work room: no grain, no tilt,
no cards, no shadows). Yellow only behind a word that was found; one filled blue thing per view; the octopus only on an
empty or failed screen. The rules that hold for any look are in [0010](adr/0010-the-local-page.md): no inline script or
style, no request to any other address, page text only ever as text.

Every screen's `<body>` carries `data-screen` (which screen) and `data-state` (which state, from the table below), and
the connection is in `#connection[data-connection]`, so a style or a test can address each state without reading the
text. The same words are the `st…` constants of `core/ui/screens.go`.

## Screens

| Screen                | Address (under the page's secret path)      | What it shows                                                                                     | Asks the core                                        |
| --------------------- | ------------------------------------------- | ------------------------------------------------------------------------------------------------- | ---------------------------------------------------- |
| Recent pages / search | `/`, `/search?q=`                           | a search box, the newest pages or the hits                                                        | `memory_list`, `memory_recall` (search)              |
| Pages                 | `/pages`                                    | up to 200 pages in a list the owner reorders (Most recent, Most linked, By area, To check again)  | `memory_list`, `what=due`, `what=graph` (degree)     |
| Page                  | `/page?path=`                               | the text, `[[links]]` that resolve become links, and **who wrote each run of lines** (`#authors`) | `memory_read` (twice: page with links, then authors) |
| Neighbours            | `/neighbors?path=`, `/neighbors.json?path=` | pages it links to, pages that link to it, related ones; the JSON is for a graph                   | `memory_read` links                                  |
| To check again        | `/due`                                      | pages past their `until`, pages not checked for long                                              | `memory_list` `what=due`                             |
| Unanswered            | `/unanswered`                               | questions the memory could not answer, with how often                                             | `memory_list` `what=unanswered`                      |
| Activity              | `/activity`, `/activity.json`               | what clients read and wrote, live (the one script of the page polls every 10 s)                   | `memory_list` `what=activity`                        |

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

## Mappa

`/map` draws the whole memory as one picture: a point per page, bigger when it has more links, grouped by area (the first
folder of the path) with a barely-there tint, hairline links. Everything the owner sees on it is also in the page as text
and real links: the same pages as a list, per area, under the picture.

**Data.** The page's server reads `memory_list what=graph` (the owner's own reading, like the activity: a client with less
than full access is refused with the same «…is the owner's reading» words, which become `needs-full`). One read gives
`{nodes: [[path, title, day, degree]], links: [[from, to]], total, more}`; no page text. `Reader.Graph` throws away what
does not fit (a link to a node that is not there, to itself, repeated) and refuses an answer of the wrong shape. The core
is checked for the tool by the `what` choices of its schema (`Caps.Graph`), so an older server is the state `too-old`.
The whole graph is kept 20 s per page server: the screen and its data are one reading of the log, and a reload is not a
new one. Three JSON answers, all with the screens' `status` words, all built from fixed reads:

| Address                 | Answer                                                                                        |
| ----------------------- | --------------------------------------------------------------------------------------------- |
| `/map/data`             | the graph as above; `?folder=` (a short path) limits it                                       |
| `/map/data?q=words`     | `{hits: [path]}`, the pages the ordinary search finds (1 to 300 characters); never the graph  |
| `/map/events?since=<n>` | `{cursor, events: [{path, kind, by, at, text}]}`, `kind` is `read` or `write`, since second n |

The first events answer (no cursor) only says where things stand, so the past never pulses. The cursor is the newest second
seen, so what happened in that very second comes again and the script drops what it has shown. The page's own lines,
refused and failed ones are not events. A parameter is a number or a short text and never names a tool or an operation.

**States.**

| State                                          | What is drawn                                                                                                |
| ---------------------------------------------- | ------------------------------------------------------------------------------------------------------------ |
| `ready`                                        | the picture, the search field, zoom, the areas as buttons, and under them the list                           |
| `ready`, no links (`data-nolinks="true"`)      | points spread by area, with the sentence «No page links to another yet…»                                     |
| `ready`, cut (`data-more="true"`)              | a notice «Showing the 5000 most linked of 5230 pages»: the core keeps the best linked                        |
| `empty`                                        | the asleep octopus and «Nothing here yet», no canvas                                                         |
| `needs-full`, `too-old`, `slow`, `error`, etc. | the same states and words as every screen; no canvas                                                         |
| while the layout is made                       | «Preparing the map…»; after 2.5 s «Still working…» (about a second for 5000 pages the first time, then kept) |
| the script cannot read the data                | the words and a «Try again» button over the stage; the list under it is still there                          |

**How it moves.** The layout is made once, in a Web Worker (`map-worker.js`, same origin), from a seed that is a hash of each
path: the same memory gives the same map on every opening, nothing wanders when the page opens. It is kept in
`sessionStorage` (per tab: the port changes at every start; key = fingerprint of the pages and links, the last three) as 16-bit numbers. The picture is a canvas: links
and points are drawn into an off-screen picture a little larger than the view; while the camera moves the picture is only
moved and scaled, so a frame costs the same with 600 pages as with 5000, and at rest it is drawn again, crisp. A pointer
finds its point through a grid of cells, not by looking at all of them. Names appear as you come closer (the best linked
first, none on another), areas are named while the whole is in view. `prefers-reduced-motion`: no easing of the camera, no
inertia, no pulse (a still ring for 12 s on the page that was touched), only states.

**Keyboard and screen reader.** The canvas takes focus: arrows go to the linked point that lies in that direction (Shift
with arrows pans), Enter opens the preview and moves to «Open the page», Esc closes the preview, then the selection; `+`
`-` zoom, `0` or Home shows everything; `/` anywhere on the screen goes to the search field (Enter there fits the found
points, Esc clears it). What is selected, found or touched by an assistant is said in a polite live region. The area
buttons are toggle buttons (`aria-pressed`). The picture has a text description (`#map-desc`), and the list is the same
content with real links: every page of an area opens from «All the pages of this area».

**Safety (ADR 0010).** The content security policy is the one of every screen: the worker falls under `script-src 'self'`
(`worker-src` falls back to it). No inline script or style; titles reach the page only through `textContent` and the
canvas's `fillText`, never as markup; no request leaves the page's own address; each of the three endpoints makes one
read of the core (a line of its log), the script asks for events every 10 s while the tab is visible and slows to 60 s after
about six answers with nothing new (30 s when the answer is not ready; it stops for `needs-full` and `too-old`). Typing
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
m.filterArea(key|null); m.step('next'|'prev'|'neighbour'); m.areas()   // [{ key, name, color, count, shape, glyph }]
m.project(path)    // { x, y, visible } in css px of the canvas, for a preview that follows a point; m.resetView()
m.setTheme(t); m.setReducedMotion(b); m.resize(); m.destroy(); m.stats()
```

**Without WebGL2** `ready` rejects (`code: 'no-webgl2'`), `areas()` still answers from the data and every other call does
nothing: the page shows its list. **0 points**: one transparent frame, no loop. **1 to 30 points**: bigger points, the cloud
fills less of the view; area names never sit on points that are selected.

**Look.** One colour per area (ten per theme, picked for contrast against the grounds and for distance under protanopia,
deuteranopia and tritanopia), and never the colour alone: each area has also a shape (circle, diamond, square, triangle,
plus) and a name in a pill over the picture (HTML, `textContent`, collision-free, the larger area keeps its place). Depth: near
points are large and crisp, far ones small, soft and faded; the camera drifts slowly so near and far parallax. `p` moves
blur, distance and camera together. The canvas is transparent: the page's ground shows through.

**Layout.** A quick deterministic layout (areas on a sphere, points scattered by the hash of their path) is drawn at once
(first frame in tens of ms); the worker refines it (springs along links, local repulsion, a pull to the area's place; no
random number) and the points slide to the refined place, never jumping. The refined positions are kept, as numbers only,
in `sessionStorage` per `cacheKey` and fingerprint of pages and links (the last three); an entry of the wrong length or with
non-finite numbers is ignored. The worker is created only from the engine's own origin.

**Keyboard.** The canvas is not focusable by itself: the page calls `step`. `neighbour` walks to the best-linked page, `next`
and `prev` cycle the linked pages of where the walk started; with no selection the best-linked page is chosen.
Pointer (only when `p` > 0.6): drag turns, wheel or pinch zooms, a tap selects, hovering lights a point and its links.
`reducedMotion`: no drift, no ring pulses (a still halo), focus changes in 160 ms, no slide.

**Safety (ADR 0010).** No `innerHTML`, `eval`, `Function`, `importScripts`; page titles reach the page only as `textContent`; the
overlay's styles are set through the CSSOM (allowed by `style-src 'self'`); messages between page and worker carry typed arrays
only and are checked on both sides.

**Colours.** Light grounds `#fbfbfd`, dark `#0d0d0f`. Light: `#353fc1 #e64a1b #823b4f #198ce2 #648e50 #a45f83 #5e4784 #b23f09 #8459b3 #4163e4`
(contrast 3.45 to 7.72). Dark: `#9d6df9 #ef5326 #26e9ec #ffc336 #c1758d #7ab0f9 #b0dd9c #ee8d9f #6193cb #c0af4d` (5.49 to 12.9).
Smallest distance between two colours (Oklab x100, Machado simulation): light 7.6 (deuteranopia), dark 8.5; under normal
sight 10.1. Ten colours cannot be farther apart than this: the shape and the name carry the rest.

**Measured** (invented memories, 1280 by 800, chat and Map state, drag, wheel and focus change; real GPU = AMD Radeon via
ANGLE): Chromium and Firefox with the GPU hold 60 fps at 5, 30, 600, 2000 and 5000 points (uncapped Chromium: over 1800 fps
even at 5000 during a focus change); first frame 10 to 42 ms, the worker refines 5000 points in 0.5 to 0.8 s. Chromium on
SwiftShader (software): 60 fps up to 30 points, 35 to 60 at 600, 8 to 23 at 2000, 2 to 10 at 5000 (first frame 287 ms).
