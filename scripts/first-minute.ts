/**
 * first-minute.ts — the first minute of a new memory, with a real `claude`: what a person tells one assistant, a second
 * one must find with a plain memory_recall. Run by hand before a release, never in CI (it spends model calls and needs
 * a signed-in Claude Code).
 *
 *   deno run --allow-read --allow-write --allow-run --allow-env scripts/first-minute.ts --core <path of kedalio-core> \
 *     [--models haiku,sonnet] [--times 3]
 *
 * Every run has its own data, work and auto-memory folders inside one temp folder, which is kept for reading. Only
 * Claude Code's own state (its sign-in folder) lives outside it. Exit 1 when a fact is not found.
 */

/** What is told, what the second assistant asks, and a word the answer must hold. */
export const SENTENCES = [
  { say: "Remember that I prefer short answers.", ask: "short answers", word: "short" },
  { say: "Giulia è allergica alle noci, ricordatelo.", ask: "noci", word: "noci" },
];

export interface Options {
  core: string;
  models: string[];
  times: number;
}

export function parseOptions(args: string[]): Options {
  const out: Options = { core: "", models: ["haiku", "sonnet"], times: 1 };
  for (let i = 0; i < args.length; i += 2) {
    const [name, value] = [args[i], args[i + 1]];
    if (value === undefined) throw new Error(`${name} needs a value`);
    if (name === "--core") out.core = value;
    else if (name === "--models") out.models = value.split(",").filter(Boolean);
    else if (name === "--times") out.times = Number(value);
    else throw new Error(`unknown option ${name}`);
  }
  if (!out.core) throw new Error("--core <path of kedalio-core> is needed");
  if (!out.models.length || !Number.isInteger(out.times) || out.times < 1) {
    throw new Error("--models takes names, --times a count of 1 or more");
  }
  return out;
}

/** Whether a memory_recall answer holds the word, on a page or in what waits. */
export function heard(answer: { pages?: { body: string }[]; waiting?: { text: string }[] }, word: string): boolean {
  const texts = [...(answer.pages ?? []).map((p) => p.body), ...(answer.waiting ?? []).map((w) => w.text)];
  return texts.some((t) => t.toLowerCase().includes(word.toLowerCase()));
}

async function copyTree(from: string, to: string) {
  await Deno.mkdir(to, { recursive: true });
  for await (const e of Deno.readDir(from)) {
    if (e.isDirectory) await copyTree(`${from}/${e.name}`, `${to}/${e.name}`);
    else await Deno.copyFile(`${from}/${e.name}`, `${to}/${e.name}`);
  }
}

async function tell(o: Options, dir: string, plugin: string, model: string, say: string) {
  for (const d of ["data", "work", "auto"]) await Deno.mkdir(`${dir}/${d}`, { recursive: true });
  const server = { command: o.core, args: ["stdio", "-data", `${dir}/data`], env: { HOME: dir } };
  await Deno.writeTextFile(`${dir}/mcp.json`, JSON.stringify({ mcpServers: { kedalio: server } }));
  const settings = { enabledPlugins: {}, autoMemoryDirectory: `${dir}/auto` };
  await Deno.writeTextFile(`${dir}/settings.json`, JSON.stringify(settings));
  const out = await new Deno.Command("claude", {
    // deno-fmt-ignore
    args: ["-p", say, "--model", model, "--strict-mcp-config", "--mcp-config", `${dir}/mcp.json`,
      "--setting-sources", "", "--settings", `${dir}/settings.json`, "--plugin-dir", plugin,
      "--no-session-persistence", "--allowedTools", "mcp__kedalio", "Skill", `Read(/${dir}/**)`, `Write(/${dir}/**)`, `Edit(/${dir}/**)`,
      "--output-format", "stream-json", "--verbose"],
    cwd: `${dir}/work`,
    stdin: "null",
    signal: AbortSignal.timeout(180_000),
  }).output();
  await Deno.writeFile(`${dir}/claude.log`, out.stdout);
  await Deno.writeFile(`${dir}/claude.err`, out.stderr);
  if (!out.success) console.error(`claude failed (${out.code}), see ${dir}/claude.err`);
}

/** A second process asks the memory, as another assistant would. */
async function recall(core: string, dir: string, query: string) {
  const child = new Deno.Command(core, {
    args: ["stdio", "-data", `${dir}/data`],
    clearEnv: true,
    env: { HOME: dir },
    stdin: "piped",
    stdout: "piped",
    stderr: "null",
    signal: AbortSignal.timeout(60_000),
  }).spawn();
  const client = { protocolVersion: "2025-11-25", capabilities: {}, clientInfo: { name: "second", version: "1" } };
  const messages = [
    { id: 1, method: "initialize", params: client },
    { method: "notifications/initialized" },
    { id: 2, method: "tools/call", params: { name: "memory_recall", arguments: { query } } },
  ];
  const stdin = child.stdin.getWriter();
  for (const m of messages) {
    await stdin.write(new TextEncoder().encode(JSON.stringify({ jsonrpc: "2.0", ...m }) + "\n"));
  }
  let buffer = "";
  for await (const chunk of child.stdout.pipeThrough(new TextDecoderStream())) {
    buffer += chunk;
    const lines = buffer.split("\n");
    buffer = lines.pop()!;
    const reply = lines.filter(Boolean).map((l) => JSON.parse(l)).find((m) => m.id === 2);
    if (reply) {
      await stdin.close();
      await child.status;
      return JSON.parse(reply.result.content[0].text);
    }
  }
  throw new Error(`${core} gave no answer to memory_recall`);
}

if (import.meta.main) {
  const o = parseOptions(Deno.args);
  o.core = await Deno.realPath(o.core);
  const root = await Deno.makeTempDir({ prefix: "kedalio-first-minute-" });
  const plugin = `${root}/plugin`;
  await copyTree(new URL("../plugin", import.meta.url).pathname, plugin);
  await Deno.mkdir(`${plugin}/.claude-plugin`);
  await Deno.writeTextFile(`${plugin}/.claude-plugin/plugin.json`, '{"name":"kedalio","version":"0.0.0"}');
  let found = 0;
  let runs = 0;
  for (const model of o.models) {
    for (const [s, sentence] of SENTENCES.entries()) {
      for (let i = 1; i <= o.times; i++) {
        const dir = `${root}/${model}-${s + 1}-${i}`;
        await tell(o, dir, plugin, model, sentence.say);
        const ok = heard(await recall(o.core, dir, sentence.ask), sentence.word);
        runs++;
        if (ok) found++;
        console.log(`${ok ? "found    " : "NOT found"} ${model} «${sentence.say}» run ${i}`);
      }
    }
  }
  console.log(`\n${found} of ${runs} found. Logs: ${root}`);
  Deno.exit(found === runs ? 0 : 1);
}
