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
