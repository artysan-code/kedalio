import { assert, assertEquals } from "@std/assert";

// The upgrade path, for real: the core of the latest release makes a database and writes through /mcp, then the core of
// this working tree opens the same folder and must read the same data back. Needs `git` and `go`; it skips (loudly)
// where there is no earlier tag, as in a clone without tags.
const root = new URL("..", import.meta.url).pathname;
const decoder = new TextDecoder();

async function run(cmd: string, args: string[], cwd: string, stdin?: Uint8Array): Promise<Uint8Array> {
  const p = new Deno.Command(cmd, { args, cwd, stdin: stdin ? "piped" : "null", stdout: "piped", stderr: "piped" })
    .spawn();
  if (stdin) {
    const w = p.stdin.getWriter();
    await w.write(stdin);
    await w.close();
  }
  const out = await p.output();
  if (!out.success) throw new Error(`${cmd} ${args.join(" ")}: ${decoder.decode(out.stderr)}`);
  return out.stdout;
}

/** The nearest v* tag before HEAD, or "" when there is none: from the parent, or a release commit would be compared with itself. */
async function previousTag(): Promise<string> {
  try {
    return decoder.decode(await run("git", ["describe", "--tags", "--abbrev=0", "--match", "v*", "HEAD^"], root))
      .trim();
  } catch {
    return "";
  }
}

function freePort(): number {
  const l = Deno.listen({ hostname: "127.0.0.1", port: 0 });
  const port = (l.addr as Deno.NetAddr).port;
  l.close();
  return port;
}

class Core {
  #proc: Deno.ChildProcess;
  constructor(bin: string, data: string, readonly port: number, readonly token: string) {
    // through sh (exec keeps the pid, so the signal reaches the core): test.sh allows programs by name, and the
    // binaries live under a random temp folder
    this.#proc = new Deno.Command("sh", {
      args: ["-c", 'exec "$@"', "sh", bin, "-data", data, "-listen", `127.0.0.1:${port}`],
      env: { KEDALIO_CORE_TOKEN: token },
      stdin: "null",
      stdout: "null",
      stderr: "piped",
    }).spawn();
  }

  async ready(): Promise<void> {
    for (let i = 0; i < 100; i++) {
      try {
        const r = await fetch(`http://127.0.0.1:${this.port}/health`);
        await r.body?.cancel();
        if (r.ok) return;
      } catch { /* not listening yet */ }
      await new Promise((ok) => setTimeout(ok, 100));
    }
    throw new Error("the core did not answer /health in 10 s");
  }

  /** One tools/call over POST /mcp; the text of the first content item. */
  async call(name: string, args: Record<string, unknown>): Promise<string> {
    const r = await fetch(`http://127.0.0.1:${this.port}/mcp`, {
      method: "POST",
      headers: {
        "Authorization": `Bearer ${this.token}`,
        "Content-Type": "application/json",
        "Accept": "application/json, text/event-stream",
      },
      body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/call", params: { name, arguments: args } }),
    });
    const body = await r.json();
    assert(r.ok && !body.error && !body.result?.isError, `${name}: ${JSON.stringify(body)}`);
    return body.result.content[0].text;
  }

  /** SIGTERM is the clean stop: the core closes the database before it exits. */
  async stop(): Promise<void> {
    this.#proc.kill("SIGTERM");
    const out = await this.#proc.output();
    assert(out.code === 0, `exit ${out.code}: ${decoder.decode(out.stderr)}`);
  }
}

Deno.test("the working tree's core opens and serves a database the latest release made", async (t) => {
  const tag = await previousTag();
  if (!tag) {
    console.warn("SKIP upgrade test: no v* tag reachable (a shallow clone? fetch the tags)");
    return;
  }
  const tmp = await Deno.makeTempDir({ prefix: "kedalio-upgrade-" });
  try {
    const src = `${tmp}/old-src`;
    await Deno.mkdir(src);
    await run("tar", ["-x", "-C", src], root, await run("git", ["archive", tag], root));
    await run("go", ["build", "-o", `${tmp}/old`, "./cmd/kedalio-core"], `${src}/core`);
    await run("go", ["build", "-o", `${tmp}/new`, "./cmd/kedalio-core"], `${root}core`);

    const data = `${tmp}/data`;
    // composed at run time and random: no token-looking literal in the repository
    const token = [...crypto.getRandomValues(new Uint8Array(24))].map((b) => b.toString(16).padStart(2, "0")).join("");
    const page = { path: "io/upgrade-check.md", body: "# Upgrade check\n\nwritten by the old core" };
    let readPage = "", readTasks = "";

    await t.step(`${tag} writes a page and a task`, async () => {
      const old = new Core(`${tmp}/old`, data, freePort(), token);
      try {
        await old.ready();
        await old.call("memory_write", { op: "write", ...page });
        await old.call("tasks_save", { title: "Upgrade task", notes: "written by the old core" });
        readPage = await old.call("memory_read", { path: page.path });
        readTasks = await old.call("tasks_list", {});
      } finally {
        await old.stop();
      }
      assert(readPage.includes("written by the old core"));
    });

    await t.step("the working tree's core reads them back identical", async () => {
      const cur = new Core(`${tmp}/new`, data, freePort(), token);
      try {
        await cur.ready();
        assertEquals(await cur.call("memory_read", { path: page.path }), readPage);
        assertEquals(await cur.call("tasks_list", {}), readTasks);
        // still writable after the migration
        await cur.call("tasks_save", { title: "Task after the upgrade" });
      } finally {
        await cur.stop();
      }
      // a copy made before a migration is only guaranteed when one was pending: if the folder exists, it holds a copy
      try {
        const copies = [...Deno.readDirSync(`${data}/before-migration`)];
        assert(copies.length >= 1, "before-migration exists but is empty");
      } catch (e) {
        if (!(e instanceof Deno.errors.NotFound)) throw e;
      }
    });
  } finally {
    await Deno.remove(tmp, { recursive: true });
  }
});
