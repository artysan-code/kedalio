import { assertEquals, assertStringIncludes } from "@std/assert";

const script = new URL("./image-needed.sh", import.meta.url).pathname;
const decoder = new TextDecoder();
const clean = { GIT_CONFIG_GLOBAL: "/dev/null", GIT_CONFIG_SYSTEM: "/dev/null" };

async function git(cwd: string, ...args: string[]): Promise<string> {
  const out = await new Deno.Command("git", {
    args: ["-c", "user.name=a", "-c", "user.email=a@example.com", ...args],
    cwd,
    env: clean,
    stdout: "piped",
    stderr: "piped",
  }).output();
  if (!out.success) throw new Error(`git ${args.join(" ")}: ${decoder.decode(out.stderr)}`);
  return decoder.decode(out.stdout).trim();
}

async function commit(cwd: string, files: string[]): Promise<string> {
  for (const f of files) {
    await Deno.mkdir(`${cwd}/${f}`.replace(/\/[^/]*$/, ""), { recursive: true });
    await Deno.writeTextFile(`${cwd}/${f}`, crypto.randomUUID());
  }
  await git(cwd, "add", "-A");
  await git(cwd, "commit", "-q", "--allow-empty", "-m", "x");
  return await git(cwd, "rev-parse", "HEAD");
}

/** What the script says in a repository with a green base and one commit after it that touches `files`. */
async function mode(
  files: string[],
  o: { base?: string; fail?: boolean; ref?: string; tag?: boolean; before?: (dir: string) => Promise<unknown> } = {},
): Promise<{ mode: string; why: string }> {
  const dir = await Deno.makeTempDir();
  const bin = await Deno.makeTempDir();
  try {
    await git(dir, "init", "-q", "-b", "development");
    const green = await commit(dir, ["core/a.go", "docs/a.md", "README.md"]);
    await o.before?.(dir);
    await commit(dir, files);
    if (o.tag) await git(dir, "tag", "v1.2.3");
    // a `gh` that answers what GitHub's --jq would print
    await Deno.writeTextFile(
      `${bin}/gh`,
      `#!/usr/bin/env bash\n[[ -n "$STUB_FAIL" ]] && exit 1\nprintf '%s\\n' "$STUB_BASE"\n`,
      { mode: 0o755 },
    );
    const out = await new Deno.Command("bash", {
      args: [script],
      cwd: dir,
      env: {
        ...clean,
        PATH: `${bin}:${Deno.env.get("PATH")}`,
        GH_REPO: "example/repo",
        GITHUB_REF: o.ref ?? "refs/heads/development",
        STUB_BASE: o.base ?? green,
        STUB_FAIL: o.fail ? "1" : "",
      },
      stdout: "piped",
      stderr: "piped",
    }).output();
    assertEquals(out.code, 0, decoder.decode(out.stderr));
    return { mode: decoder.decode(out.stdout).trim(), why: decoder.decode(out.stderr) };
  } finally {
    await Deno.remove(dir, { recursive: true });
    await Deno.remove(bin, { recursive: true });
  }
}

Deno.test("image-needed: documents and tooling alone skip", async () => {
  const files = ["docs/ci.md", "CHANGELOG.md", "scripts/x.ts", "plugin/skills/a/SKILL.md", ".github/dependabot.yml"];
  assertEquals((await mode(files)).mode, "mode=skip");
});

Deno.test("image-needed: anything else builds, unknown paths and the deployment's own files included", async () => {
  for (
    const f of [
      "core/a.go",
      "core/notes.md",
      "protocol/tools.go",
      "go.mod",
      "server.json",
      ".dockerignore",
      "compose.yaml",
      "deploy/coolify/core.yaml",
      ".github/workflows/deploy.yml",
      "new-folder/x",
    ]
  ) {
    const r = await mode(["docs/a.md", f]);
    assertEquals(r.mode, "mode=build", f);
    assertStringIncludes(r.why, f);
  }
});

Deno.test("image-needed: a file moved out of core builds", async () => {
  const move = async (dir: string) => {
    await git(dir, "mv", "core/a.go", "docs/a.go");
    await git(dir, "commit", "-q", "-m", "move");
  };
  assertEquals((await mode(["docs/b.md"], { before: move })).mode, "mode=build");
});

Deno.test("image-needed: code pushed after the green commit is built by the documents pushed after it", async () => {
  const code = (dir: string) => commit(dir, ["core/b.go"]);
  assertEquals((await mode(["docs/b.md"], { before: code })).mode, "mode=build");
});

Deno.test("image-needed: any doubt builds", async () => {
  const docs = ["docs/b.md"];
  assertEquals((await mode(docs, { fail: true })).mode, "mode=build");
  assertEquals((await mode(docs, { base: "" })).mode, "mode=build");
  assertEquals((await mode(docs, { base: "0".repeat(40) })).mode, "mode=build");
  assertEquals((await mode(docs, { ref: "refs/heads/feat/x" })).mode, "mode=build");
  assertEquals((await mode([])).mode, "mode=build");
});

Deno.test("image-needed: a release commit builds, whatever it changes", async () => {
  assertEquals((await mode(["CHANGELOG.md"], { tag: true })).mode, "mode=build");
});
