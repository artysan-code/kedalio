# See the memory in a browser

`kedalio-core ui` opens a page in your browser, on your own computer, to read your memory: search, a page with who wrote
each line and when, the pages it links to and from, what is past its date or not checked for long, the questions the
memory could not answer, and what your assistants are reading and writing, live. It only reads: it changes nothing in
the memory. The page has the Kedalio look (the Manifesto style: two fonts and the octopus's faces are inside the program, so nothing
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

## Safe on a shared computer?

The page listens on `127.0.0.1` only, answers nothing without a secret that changes at every start and is never in a
command line, checks the `Host` and where each request comes from, and sends a strict content security policy. What
it does not defend against, and the rest, is in [0010](adr/0010-the-local-page.md) section 4.

On Linux the page's process asks not to be dumped, so another process of your user cannot read the token from memory.
