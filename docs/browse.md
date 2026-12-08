# Browse the memory in a terminal

`kedalio-core browse` reads your memory in a terminal: search, open a page, follow its links and backlinks, see the
numbers and the audits. It only reads. It writes no page, does not start the core, and may run while the core runs. It
opens the database like `kedalio-core stats` does, so the first run after an upgrade may migrate it.

```sh
kedalio-core browse [-data dir] [-width n] [-height n] [-no-color]
```

On a server, run it inside the container, as the core's user (the image's default), with a terminal:

```sh
docker exec -it <container> kedalio-core browse
```

`-data` defaults as in the other commands (`KEDALIO_CORE_DATA`, else `data`; the image uses `/data/core`).

## Commands

One command per line, after the `>` prompt. The first screen lists the recent pages.

| Input         | What it does                                                                                                                                                              |
| ------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `/query`      | Search by words. A hit that is a document of a collection is marked `[document]` and cannot be opened here (the browser shows wiki pages); read it through the connector. |
| `ls [prefix]` | List the pages under a folder prefix, newest first.                                                                                                                       |
| `N`           | Open item `N` of the screen: a page of a list, or the link `N` of the page shown (links print as `target[N]`).                                                            |
| `b`           | Backlinks: the pages that link to the page shown.                                                                                                                         |
| `o`           | Forward links and relations of the page shown.                                                                                                                            |
| `s`           | Stats: pages and words per area, the database size, the longest pages.                                                                                                    |
| `a`           | The audits, with the paths they name.                                                                                                                                     |
| `..`          | Back one screen.                                                                                                                                                          |
| Enter         | The next part of a long screen.                                                                                                                                           |
| `?`           | Help.                                                                                                                                                                     |
| `q`           | Quit. The end of input quits too.                                                                                                                                         |

Search uses the words only: the browser never calls an embeddings server.

## Size and colour

The screen is drawn for `COLUMNS` columns and `LINES` lines (80 by 24 when they are not set); `-width` and `-height`
override them. Headings and links are coloured only when the output is a terminal and `NO_COLOR` is unset; `-no-color`
turns it off. Piped into a file, the output has no escape codes, so a scripted session can be read back or tested:

```sh
printf '/garden\n1\nq\n' | kedalio-core browse -data ./data
```
