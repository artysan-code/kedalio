# From this computer to the web and the phone

`kedalio-core online` lets Claude on claude.ai and in the phone app use the memory that is on your computer. Nothing is
copied: the web and Claude Code read and write the same memory. No server, no domain, no port opened on your router.

```sh
kedalio-core online
```

It checks what is there, tells you what is missing and goes on by itself when you have done it. You do four things, once:

1. **Install Tailscale and sign in**, if you have not. It gives your computer an https address of its own. It is free for
   personal, non-commercial use ([prices](https://tailscale.com/pricing)).
2. **Say yes in Tailscale's page**, which the command names, to publish an address.
3. **Make a passkey** in your browser (fingerprint, face or PIN), with the code the command prints.
4. **Paste one address in Claude**, at <https://claude.ai/customize/connectors>: «+ Add», «Add custom connector»,
   «Continue», «Add». In a chat, the «+» beside the message, «Connectors», turns it on. Your phone has it from then on, with the
   same account and nothing to install.

At the end it says what it opened and how to close it.

## What you should know before

- **It works while this computer is on and awake.** Asleep or off, Claude on the web says it cannot reach the connector;
  nothing is lost, and it works again when the computer wakes. For a memory that is always there, see
  [Move to a machine that is always on](#move-to-a-machine-that-is-always-on).
- **The address is for good.** Passkeys and connected apps belong to it. Choose the name before the first passkey: the
  command asks. After that, do not rename the computer or the tailnet in Tailscale.
- **The address is public knowledge.** Certificates are listed in public registers, so anybody can read the computer's
  name in it, and strangers' programs will knock. They find a sign-in and nothing else.
- **After 180 days Tailscale asks the computer to sign in again** and the address stops until you do. The command shows the
  date and where to turn that off.
- **Claude's free plan has room for one custom connector.**

## What it checks, every time

The command asks public DNS servers for the name, connects as a stranger would and goes on only if all of this is true.
`kedalio-core online status` does the same whenever you like; nothing checks by itself in between.

- The address answers over https with a valid certificate, and it is your Kedalio and no other.
- Each visitor is counted by their own address, and cannot write a false one, so the limits against guessing work.
- Without your sign-in the memory answers nobody.
- Nothing answers without https.

If one of the last three is false, the command closes the address and says why. Behind a proxy of your own (`-url`) it
cannot always tell your router from a proxy that hides everybody: then it warns instead. The request starts from your
own computer, goes out to the public address and comes back in: it is not a test from another network.

## Close it

```sh
kedalio-core online off
```

The address stops leading to your computer, the program in the background is removed, and Claude Code goes on as before.
Your passkey and the connected apps are kept: `kedalio-core online` opens it again at the same address, and Claude on the
web works without being connected again.

To take access away from one app, see `kedalio-core clients -data <folder> list` and `revoke`.

## What runs

- A small server on `127.0.0.1`, over the same data folder Claude Code uses (two processes on one folder are fine:
  [local.md](local.md#two-clients-at-once)). It answers only for its own address. Linux keeps it running as the systemd
  user service `kedalio-online`, macOS as the launch agent `com.kedalio.online`. On Windows, and with `-here`, it stays in
  the terminal: closing the window closes the address (after a
  power cut, run `kedalio-core online off`).
- Tailscale Funnel, which carries the connections from the public address to it. They are encrypted up to your computer:
  the certificate's key is there and not at Tailscale's relays.
- `online.json` in the data folder: the address, the port and a key this computer uses to recognise itself. It does not
  open the memory.

One memory per computer and user: there is one address, and one background program. A second memory needs another
computer, or `-here` with an address of its own (`-url`).

Do not run it as root. The background program reads no setting of the Claude Code plugin: an embeddings server or a backup
folder set there is not used by it (search from the web is then by words). It keeps the same daily copies in
`daily-backups` that the local memory has.

## With an address you already have

With your own domain and a reverse proxy or a Cloudflare tunnel on this computer, no Tailscale is needed:

```sh
kedalio-core online -url https://kedalio.example.com                                      # Caddy, nginx, Traefik
kedalio-core online -url https://kedalio.example.com -client-ip-header cf-connecting-ip   # Cloudflare
```

It prints the port to point the proxy to and waits for the address to answer. The proxy must use port 443, the only one
Claude connects to, keep the `Host` header and redirect plain http. On Cloudflare, bot protection can stop Claude's
servers: leave it off for this name. Do not use a quick `trycloudflare.com` tunnel: its address changes at every start.

## Move to a machine that is always on

The same command works on a small Linux server or an old computer at home, so moving is carrying the memory and running it
there. The whole memory goes: pages with their history, tasks, documents, passkeys and connected apps, counted on both sides.

You need Kedalio and Tailscale on the new machine, and a normal user there (not root).

1. On the old computer, close every Claude that uses the memory, then close the address:

   ```sh
   kedalio-core online off
   ```

2. Carry it. The package holds the key of your memory, so a pipe over ssh, which leaves no file behind, is best:

   ```sh
   kedalio-core online pack - | ssh you@server '~/.local/bin/kedalio-core online unpack -'
   ```

   Without ssh: `kedalio-core online pack memory.kedalio`, carry the file yourself, `kedalio-core online unpack
   memory.kedalio` there, and delete that file on both sides. `unpack` never writes over a memory that is already there, nor
   beside what is left of one (`core.db-wal`, `core.db-shm`, `core.db-journal`): it stops, and takes nothing away.

3. Keep the address: the name has to move too. If the old computer was `kedalio`, free the name first, then take it:

   ```sh
   tailscale set --hostname=kedalio-old        # on the old computer
   sudo tailscale up --hostname=kedalio --operator=$USER     # on the new one
   ```

4. On the new machine, `kedalio-core online`. If the name is not the old one it says so and opens nothing, because your
   passkey would not work there.

5. Point Claude Code on the old computer to the address, with the `kedalio-server` plugin
   ([install.md](install.md#37-connect-claude-code-on-this-computer)). Do not go on using the old local copy: the two would
   drift apart. Keep its folder all the same: it is your way back until you have used the new one, from the web and from
   Claude Code. If it still holds `first-run.txt`, copy the recovery code from it: the code does not travel and is shown only once.

## When something is wrong

| It says                                             | What to do                                                                                                         |
| --------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| The internet does not know the name yet             | A new address can take ten minutes; it goes on trying.                                                             |
| Something else is already published at this address | You publish another program with Tailscale on port 443. Kedalio leaves it alone: free it, or use another computer. |
| Tailscale takes orders only from the administrator  | Linux: `sudo tailscale set --operator=$USER`, once.                                                                |
| Your address was … and would now be …               | The computer or the tailnet was renamed. Give it the old name back, as it says.                                    |
| It opened in a way that is not safe                 | It is closed already. With `-url`, the reason names what the proxy must do.                                        |

What the background program says: `journalctl --user -u kedalio-online -n 30`, on macOS `online.log` in the data folder.
