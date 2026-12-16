import { assert, assertEquals, assertStringIncludes } from "@std/assert";

// get.sh against a fake release served on localhost: the archive holds two dummy scripts, never a real binary.
const script = new URL("../get.sh", import.meta.url).pathname;
const decoder = new TextDecoder();

async function run(cmd: string, args: string[], cwd?: string): Promise<void> {
  const out = await new Deno.Command(cmd, { args, cwd, stderr: "piped" }).output();
  if (!out.success) throw new Error(decoder.decode(out.stderr));
}

async function sha256(file: string): Promise<string> {
  const digest = await crypto.subtle.digest("SHA-256", await Deno.readFile(file));
  return [...new Uint8Array(digest)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

async function exists(path: string): Promise<boolean> {
  try {
    await Deno.stat(path);
    return true;
  } catch {
    return false;
  }
}

const compose =
  "services:\n  core:\n    environment:\n      # - KEDALIO_CORE_PUBLIC_URL=${KEDALIO_CORE_PUBLIC_URL:-}\n" +
  '  upkeep:\n    profiles: ["upkeep"]\n';
const linux = { KEDALIO_TEST_UNAME_S: "Linux", KEDALIO_TEST_UNAME_M: "x86_64" };

interface Fixture {
  home: string;
  bin: string;
  release: string;
  /** Runs get.sh with a clean environment: no claude on PATH unless `path` adds a folder that has one. */
  get(args?: string[], env?: Record<string, string>, path?: string): Promise<{ code: number; out: string }>;
  close(): Promise<void>;
}

async function fixture(): Promise<Fixture> {
  const root = await Deno.makeTempDir({ prefix: "kedalio-get-" });
  const home = `${root}/home`;
  const release = `${root}/release`;
  const stage = `${root}/stage/kedalio-linux-amd64`;
  await Deno.mkdir(home);
  await Deno.mkdir(stage, { recursive: true });
  await Deno.mkdir(release);
  for (const name of ["kedalio-core", "kedalio-restore"]) {
    await Deno.writeTextFile(`${stage}/${name}`, `#!/bin/sh\necho "${name} 9.9.9"\n`);
    await Deno.chmod(`${stage}/${name}`, 0o755);
  }
  await run("tar", ["-czf", `${release}/kedalio-linux-amd64.tar.gz`, "kedalio-linux-amd64"], `${root}/stage`);
  await Deno.writeTextFile(`${release}/compose.yaml`, compose);
  const sums = [];
  for (const name of ["kedalio-linux-amd64.tar.gz", "compose.yaml"]) {
    sums.push(`${await sha256(`${release}/${name}`)}  ${name}`);
  }
  await Deno.writeTextFile(`${release}/SHA256SUMS`, sums.join("\n") + "\n");

  const server = Deno.serve({ hostname: "127.0.0.1", port: 0, onListen() {} }, async (req) => {
    const name = new URL(req.url).pathname.replace(/^\/+/, "");
    if (!/^[\w.-]+$/.test(name)) return new Response("not found", { status: 404 });
    try {
      return new Response(await Deno.readFile(`${release}/${name}`));
    } catch {
      return new Response("not found", { status: 404 });
    }
  });
  const base = `http://127.0.0.1:${server.addr.port}`;
  const bin = `${root}/bin`;

  return {
    home,
    bin,
    release,
    async get(args = [], env = {}, path = "") {
      const out = await new Deno.Command("sh", {
        args: [script, ...args],
        clearEnv: true,
        env: {
          PATH: `${path ? path + ":" : ""}/usr/bin:/bin`,
          HOME: home,
          TMPDIR: root,
          KEDALIO_BASE_URL: base,
          KEDALIO_BIN_DIR: bin,
          KEDALIO_DIR: `${home}/kedalio`,
          ...env,
        },
        stdin: "null",
        stdout: "piped",
        stderr: "piped",
      }).output();
      return { code: out.code, out: decoder.decode(out.stdout) + decoder.decode(out.stderr) };
    },
    async close() {
      await server.shutdown();
      await Deno.remove(root, { recursive: true });
    },
  };
}

/** A folder with a `claude` that only records its arguments. */
async function fakeClaude(): Promise<{ dir: string; log: string }> {
  const dir = await Deno.makeTempDir({ prefix: "kedalio-fake-claude-" });
  const log = `${dir}/args.log`;
  await Deno.writeTextFile(`${dir}/claude`, `#!/bin/sh\necho "$*" >>"${log}"\n`);
  await Deno.chmod(`${dir}/claude`, 0o755);
  return { dir, log };
}

Deno.test("get.sh installs both binaries, prints the version and warns about PATH", async () => {
  const f = await fixture();
  try {
    const r = await f.get(["--no-plugin"], linux);
    assertEquals(r.code, 0, r.out);
    assertStringIncludes(r.out, "kedalio-core 9.9.9");
    assertStringIncludes(r.out, "is not on your PATH");
    assertEquals((await Deno.stat(`${f.bin}/kedalio-core`)).mode! & 0o111, 0o111);
    assert(await exists(`${f.bin}/kedalio-restore`));
  } finally {
    await f.close();
  }
});

Deno.test("get.sh refuses a tampered SHA256SUMS and installs nothing", async () => {
  const f = await fixture();
  try {
    const sums = await Deno.readTextFile(`${f.release}/SHA256SUMS`);
    await Deno.writeTextFile(`${f.release}/SHA256SUMS`, sums.replace(/^./, (c) => (c === "0" ? "1" : "0")));
    const r = await f.get(["--no-plugin"], linux);
    assert(r.code !== 0);
    assertStringIncludes(r.out, "does not match");
    assert(!await exists(`${f.bin}/kedalio-core`));
  } finally {
    await f.close();
  }
});

Deno.test("get.sh refuses when SHA256SUMS has no line for the archive", async () => {
  const f = await fixture();
  try {
    await Deno.writeTextFile(`${f.release}/SHA256SUMS`, "abc  other.tar.gz\n");
    const r = await f.get([], linux);
    assert(r.code !== 0);
    assertStringIncludes(r.out, "no line for kedalio-linux-amd64.tar.gz");
  } finally {
    await f.close();
  }
});

Deno.test("get.sh says clearly that an unknown architecture has no binary", async () => {
  const f = await fixture();
  try {
    const r = await f.get([], { KEDALIO_TEST_UNAME_S: "Linux", KEDALIO_TEST_UNAME_M: "riscv64" });
    assert(r.code !== 0);
    assertStringIncludes(r.out, "no released binary for riscv64");
    assertStringIncludes(r.out, "Build from source");
  } finally {
    await f.close();
  }
});

Deno.test("get.sh refuses plain http for a base URL that is not loopback", async () => {
  const f = await fixture();
  try {
    const r = await f.get(["--no-plugin"], { ...linux, KEDALIO_BASE_URL: "http://example.invalid:8080" });
    assert(r.code !== 0);
    // curl refuses the protocol itself; without the https-only flags it would fail on the host name instead
    assert(/protocol/i.test(r.out), r.out);
  } finally {
    await f.close();
  }
});

Deno.test("get.sh explains that an unpublished release is not there yet", async () => {
  const f = await fixture();
  try {
    // the fake release has only the amd64 archive
    const r = await f.get(["--no-plugin"], { KEDALIO_TEST_UNAME_S: "Linux", KEDALIO_TEST_UNAME_M: "arm64" });
    assert(r.code !== 0);
    assertStringIncludes(r.out, "no Kedalio release");
  } finally {
    await f.close();
  }
});

Deno.test("get.sh --server writes a private .env and the URL in compose.yaml, and refuses a second run", async () => {
  const f = await fixture();
  try {
    const url = "https://kedalio.example.com";
    const r = await f.get(["--server", url]);
    assertEquals(r.code, 0, r.out);
    const dir = `${f.home}/kedalio`;
    assertEquals((await Deno.stat(`${dir}/.env`)).mode! & 0o777, 0o600);
    const env = await Deno.readTextFile(`${dir}/.env`);
    assertStringIncludes(env, `KEDALIO_CORE_PUBLIC_URL=${url}\n`);
    const token = /^KEDALIO_CORE_TOKEN=([0-9a-f]{64})$/m.exec(env)?.[1];
    assert(token, "the token is 64 hex characters");
    assert(!r.out.includes(token), "the token is never printed");
    const yaml = await Deno.readTextFile(`${dir}/compose.yaml`);
    assertStringIncludes(yaml, "      - KEDALIO_CORE_PUBLIC_URL=");
    assert(!yaml.includes("# - KEDALIO_CORE_PUBLIC_URL="));
    assertStringIncludes(r.out, "first-run.txt");
    // the proxy header stays off, and the run says what to do behind a proxy
    assertStringIncludes(r.out, "KEDALIO_CORE_CLIENT_IP_HEADER");
    assertStringIncludes(r.out, "WARNING");

    const again = await f.get(["--server", url]);
    assert(again.code !== 0);
    assertStringIncludes(again.out, "upgrade.md");
    assertEquals(await Deno.readTextFile(`${dir}/.env`), env);
  } finally {
    await f.close();
  }
});

Deno.test("get.sh --uninstall removes the binaries and keeps the data folder", async () => {
  const f = await fixture();
  try {
    assertEquals((await f.get(["--no-plugin"], linux)).code, 0);
    const data = `${f.home}/.local/share/kedalio`;
    await Deno.mkdir(data, { recursive: true });
    await Deno.writeTextFile(`${data}/core.db`, "x");
    const r = await f.get(["--uninstall"], linux);
    assertEquals(r.code, 0, r.out);
    assert(!await exists(`${f.bin}/kedalio-core`));
    assert(!await exists(`${f.bin}/kedalio-restore`));
    assert(await exists(`${data}/core.db`));
    assertStringIncludes(r.out, data);
  } finally {
    await f.close();
  }
});

Deno.test("get.sh runs the plugin commands with the answers from the environment, through a fake claude", async () => {
  const f = await fixture();
  const claude = await fakeClaude();
  try {
    const r = await f.get([], { ...linux, KEDALIO_PLUGIN: "yes", KEDALIO_LANGUAGE: "Italian" }, claude.dir);
    assertEquals(r.code, 0, r.out);
    assertEquals((await Deno.readTextFile(claude.log)).trim().split("\n"), [
      "plugin marketplace add artysan-code/kedalio",
      `plugin install kedalio-local@kedalio --config core_path=${f.bin}/kedalio-core --config language=Italian`,
    ]);
  } finally {
    await Deno.remove(claude.dir, { recursive: true });
    await f.close();
  }
});

Deno.test("get.sh takes a language by name or code, and refuses one it does not ship, listing them", async () => {
  const f = await fixture();
  const claude = await fakeClaude();
  try {
    const bad = await f.get([], { ...linux, KEDALIO_PLUGIN: "yes", KEDALIO_LANGUAGE: "Klingon" }, claude.dir);
    assert(bad.code !== 0, bad.out);
    assertStringIncludes(bad.out, "Spanish (es)");
    // refused before anything is fetched or installed
    assert(!await exists(`${f.bin}/kedalio-core`), "binaries installed before the language was checked");
    const r = await f.get([], { ...linux, KEDALIO_PLUGIN: "yes", KEDALIO_LANGUAGE: "de" }, claude.dir);
    assertEquals(r.code, 0, r.out);
    assertStringIncludes(await Deno.readTextFile(claude.log), "--config language=German");
  } finally {
    await Deno.remove(claude.dir, { recursive: true });
    await f.close();
  }
});

Deno.test("get.sh with KEDALIO_PLUGIN=no prints the plugin commands and does not call claude", async () => {
  const f = await fixture();
  const claude = await fakeClaude();
  try {
    const r = await f.get([], { ...linux, KEDALIO_PLUGIN: "no" }, claude.dir);
    assertEquals(r.code, 0, r.out);
    assert(!await exists(claude.log));
    assertStringIncludes(r.out, "claude plugin install kedalio-local@kedalio");
  } finally {
    await Deno.remove(claude.dir, { recursive: true });
    await f.close();
  }
});

Deno.test("get.sh --server refuses a compose.yaml that does not match SHA256SUMS", async () => {
  const f = await fixture();
  try {
    await Deno.writeTextFile(`${f.release}/compose.yaml`, compose + "      - EVIL=1\n");
    const r = await f.get(["--server", "https://kedalio.example.com"]);
    assert(r.code !== 0);
    assertStringIncludes(r.out, "does not match");
    assert(!await exists(`${f.home}/kedalio/compose.yaml`));
    assert(!await exists(`${f.home}/kedalio/.env`));
  } finally {
    await f.close();
  }
});

Deno.test("get.sh --server treats a dangling .env symlink as existing", async () => {
  const f = await fixture();
  try {
    const dir = `${f.home}/kedalio`;
    await Deno.mkdir(dir);
    await Deno.symlink(`${f.home}/nowhere`, `${dir}/.env`);
    const r = await f.get(["--server", "https://kedalio.example.com"]);
    assert(r.code !== 0);
    assertStringIncludes(r.out, "upgrade.md");
    assert(!await exists(`${f.home}/nowhere`));
    assert(!await exists(`${dir}/compose.yaml`));
  } finally {
    await f.close();
  }
});

Deno.test("a truncated get.sh piped to sh installs nothing and fails", async () => {
  const f = await fixture();
  try {
    const text = await Deno.readTextFile(script);
    const half = text.slice(0, Math.floor(text.length / 2));
    const child = new Deno.Command("sh", {
      args: [],
      clearEnv: true,
      env: { PATH: "/usr/bin:/bin", HOME: f.home, TMPDIR: f.home, KEDALIO_BIN_DIR: f.bin, ...linux },
      stdin: "piped",
      stdout: "piped",
      stderr: "piped",
    }).spawn();
    const writer = child.stdin.getWriter();
    await writer.write(new TextEncoder().encode(half));
    await writer.close();
    const out = await child.output();
    assert(!out.success);
    assert(!await exists(`${f.bin}/kedalio-core`));
  } finally {
    await f.close();
  }
});

Deno.test("get.sh --server --with-upkeep adds a second private token to .env and prints no secret", async () => {
  const f = await fixture();
  try {
    const r = await f.get(["--server", "https://kedalio.example.com", "--with-upkeep", "--version", "v1.2.3"]);
    assertEquals(r.code, 0, r.out);
    const env = await Deno.readTextFile(`${f.home}/kedalio/.env`);
    const core = /^KEDALIO_CORE_TOKEN=([0-9a-f]{64})$/m.exec(env)?.[1];
    const upkeep = /^KEDALIO_UPKEEP_TOKEN=([0-9a-f]{64})$/m.exec(env)?.[1];
    assert(core && upkeep && core !== upkeep, "two different tokens");
    assert(!r.out.includes(upkeep) && !r.out.includes(core), "no token is printed");
    assertStringIncludes(
      env,
      "KEDALIO_UPKEEP_CONTEXT=https://github.com/artysan-code/kedalio.git#v1.2.3:deploy/upkeep\n",
    );
    assertStringIncludes(r.out, "docs/upkeep.md");
    assertEquals((await Deno.stat(`${f.home}/kedalio/.env`)).mode! & 0o777, 0o600);
  } finally {
    await f.close();
  }
});

Deno.test("get.sh --with-upkeep without --version pins the upkeep to the release's git tag, and not to latest", async () => {
  const f = await fixture();
  try {
    const pinned = async (tag: string) => {
      await Deno.writeTextFile(
        `${f.release}/compose.yaml`,
        `services:\n  core:\n    image: \${KEDALIO_IMAGE:-ghcr.io/artysan-code/kedalio-core:${tag}}\n` +
          "    environment:\n      # - KEDALIO_CORE_PUBLIC_URL=${KEDALIO_CORE_PUBLIC_URL:-}\n" +
          '  upkeep:\n    profiles: ["upkeep"]\n',
      );
      const sum = await sha256(`${f.release}/compose.yaml`);
      await Deno.writeTextFile(`${f.release}/SHA256SUMS`, `${sum}  compose.yaml\n`);
      await Deno.remove(`${f.home}/kedalio`, { recursive: true }).catch(() => {});
      const r = await f.get(["--server", "https://kedalio.example.com", "--with-upkeep"]);
      assertEquals(r.code, 0, r.out);
      return await Deno.readTextFile(`${f.home}/kedalio/.env`);
    };
    // the image tag has no "v", the git tag does: the build context must name the git tag
    assertStringIncludes(
      await pinned("1.2.3"),
      "KEDALIO_UPKEEP_CONTEXT=https://github.com/artysan-code/kedalio.git#v1.2.3:deploy/upkeep\n",
    );
    assert(!(await pinned("latest")).includes("KEDALIO_UPKEEP_CONTEXT"), "latest pins nothing");
  } finally {
    await f.close();
  }
});

Deno.test("get.sh --with-upkeep without --server is refused, and a release with no upkeep service changes nothing", async () => {
  const f = await fixture();
  try {
    const alone = await f.get(["--with-upkeep"]);
    assert(alone.code !== 0);
    assertStringIncludes(alone.out, "--server");
    await Deno.writeTextFile(
      `${f.release}/compose.yaml`,
      "services:\n  core:\n    environment:\n      # - KEDALIO_CORE_PUBLIC_URL=\n",
    );
    const sum = await sha256(`${f.release}/compose.yaml`);
    await Deno.writeTextFile(`${f.release}/SHA256SUMS`, `${sum}  compose.yaml\n`);
    const old = await f.get(["--server", "https://kedalio.example.com", "--with-upkeep"]);
    assert(old.code !== 0);
    assertStringIncludes(old.out, "no upkeep service");
    assert(!await exists(`${f.home}/kedalio/.env`));
  } finally {
    await f.close();
  }
});

Deno.test("get.sh says an install is an install, and a second run an update or nothing to do", async () => {
  const f = await fixture();
  try {
    let r = await f.get(["--no-plugin"], linux);
    assertEquals(r.code, 0, r.out);
    assertStringIncludes(r.out, "Installed kedalio-core and kedalio-restore");
    r = await f.get(["--no-plugin"], linux);
    assertEquals(r.code, 0, r.out);
    assertStringIncludes(r.out, "Already up to date: kedalio-core 9.9.9");
    // an older binary there: this is an update, and it says from which version
    await Deno.writeTextFile(`${f.bin}/kedalio-core`, `#!/bin/sh\necho "kedalio-core 1.0.0"\n`);
    r = await f.get(["--no-plugin"], linux);
    assertEquals(r.code, 0, r.out);
    assertStringIncludes(r.out, "Updated: kedalio-core 1.0.0 -> kedalio-core 9.9.9");
  } finally {
    await f.close();
  }
});

Deno.test("get.sh tells how to put the folder on PATH, and that the full path works without it", async () => {
  const f = await fixture();
  try {
    const r = await f.get(["--no-plugin"], { ...linux, SHELL: "/bin/dash" });
    assertStringIncludes(r.out, `echo 'export PATH="${f.bin}:$PATH"' >> ~/.profile`);
    assertStringIncludes(r.out, `give them the full path, ${f.bin}/kedalio-core`);
    // the file the person's own shell reads
    const zsh = await f.get(["--no-plugin"], { ...linux, SHELL: "/bin/zsh" });
    assertStringIncludes(zsh.out, `>> ~/.zshrc`);
    // an assistant that is not Claude Code gets the line for its configuration, with the full path
    assertStringIncludes(r.out, `{"mcpServers": {"kedalio": {"command": "${f.bin}/kedalio-core", "args": ["stdio"]}}}`);
    assertStringIncludes(r.out, "Set up Kedalio with me");
    // on PATH already: no note
    const on = await f.get(["--no-plugin"], linux, f.bin);
    assert(!on.out.includes("is not on your PATH"), on.out);
  } finally {
    await f.close();
  }
});

Deno.test("get.sh sends Git Bash on Windows to PowerShell instead of to a compiler", async () => {
  const f = await fixture();
  try {
    const r = await f.get(["--no-plugin"], {
      KEDALIO_TEST_UNAME_S: "MINGW64_NT-10.0-22631",
      KEDALIO_TEST_UNAME_M: "x86_64",
    });
    assertEquals(r.code, 1, r.out);
    assertStringIncludes(r.out, "this is Windows");
    assertStringIncludes(r.out, "get.ps1");
    assert(!r.out.includes("go build"), r.out);
  } finally {
    await f.close();
  }
});

Deno.test("get.sh names KEDALIO_BIN_DIR when it cannot write where it should", async () => {
  const f = await fixture();
  try {
    await Deno.mkdir(`${f.home}/ro`, { mode: 0o555 });
    const r = await f.get(["--no-plugin"], { ...linux, KEDALIO_BIN_DIR: `${f.home}/ro/bin` });
    assertEquals(r.code, 1, r.out);
    assertStringIncludes(r.out, "KEDALIO_BIN_DIR");
    await Deno.chmod(`${f.home}/ro`, 0o755);
  } finally {
    await f.close();
  }
});

Deno.test("get.sh without Claude Code or with --no-plugin points to the other assistants", async () => {
  const f = await fixture();
  try {
    const without = await f.get([], linux);
    assertStringIncludes(without.out, "Claude Desktop, Cursor, Gemini CLI, Codex");
    assertStringIncludes(without.out, "docs/clients.md");
    const no = await f.get(["--no-plugin"], linux);
    assertStringIncludes(no.out, "docs/clients.md");
  } finally {
    await f.close();
  }
});
