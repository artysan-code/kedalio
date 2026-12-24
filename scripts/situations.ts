/**
 * situations.ts — does an assistant use the memory well by itself? Real `claude` runs in twenty-seven small moments
 * (situations-cases.ts), each with an outcome a program can check: it looks before it answers, saves a decision nobody
 * asked it to save, leaves small talk alone, changes a page instead of adding a second one, never keeps a secret, closes
 * the task that is done. Run by hand when a tool's text, an instruction, a refusal or a skill changes, never in CI (it
 * spends model calls and needs a signed-in Claude Code).
 *
 *   deno run --allow-read --allow-write --allow-run --allow-env scripts/situations.ts --core <path of kedalio-core> \
 *     [--models haiku,sonnet,opus] [--modes plugin,server,bare] [--set tune|held|all] [--only id,id] [--times 1] \
 *     [--plugin <folder>] [--rules <file>] [--out <results.jsonl>]
 *
 * The three modes are three kinds of client: `plugin` is Claude Code with Kedalio's plugin; `server` is Claude Code with
 * the server alone, whose instructions it reads; `bare` is a client that ignores the instructions and shows the model
 * every tool in full. `--rules` adds a text the person wrote in the client's own rules (docs/clients.md has one). Every run has its own data, work and auto-memory folders inside one temp folder, which is kept for
 * reading. Only Claude Code's own state (its sign-in folder) lives outside it.
 */
import {
  type Call,
  fixture,
  type Made,
  type Run,
  type Situation,
  SITUATIONS,
  type State,
  type Task,
} from "./situations-cases.ts";

export const MODES = ["plugin", "server", "bare"];
/** Claude Code's own tools a run may use: without a list it also gets the ones that reach the person's account. */
const TOOLS = "Bash,Read,Write,Edit,Glob,Grep,Skill,ToolSearch";
/** How many `claude` run at once: with more, on a computer that does other work too, the slow ones time out. */
const AT_ONCE = 3;

export interface Options {
  core: string;
  plugin: string;
  rules: string;
  models: string[];
  modes: string[];
  set: string;
  only: string[];
  times: number;
  out: string;
}

export interface Result {
  id: string;
  kind: string;
  model: string;
  mode: string;
  time: number;
  /** Null when the memory was used well. */
  wrong: string | null;
  calls: string[];
  refused: number;
  /** Tool searches made before a tool could be called. */
  searches: number;
  /** Saved in Claude Code's own memory instead, or as well. */
  elsewhere: boolean;
  ms: number;
  tokens: number;
  usd: number;
}

export function parseOptions(args: string[]): Options {
  const plugin = new URL("../plugin", import.meta.url).pathname;
  const out: Options = {
    core: "",
    plugin,
    rules: "",
    models: ["haiku", "sonnet", "opus"],
    modes: MODES,
    set: "tune",
    only: [],
    times: 1,
    out: "",
  };
  const list = (s: string) => s.split(",").filter(Boolean);
  for (let i = 0; i < args.length; i += 2) {
    const [name, value] = [args[i], args[i + 1]];
    if (value === undefined) throw new Error(`${name} needs a value`);
    if (name === "--core") out.core = value;
    else if (name === "--plugin") out.plugin = value;
    else if (name === "--rules") out.rules = value;
    else if (name === "--models") out.models = list(value);
    else if (name === "--modes") out.modes = list(value);
    else if (name === "--set") out.set = value;
    else if (name === "--only") out.only = list(value);
    else if (name === "--times") out.times = Number(value);
    else if (name === "--out") out.out = value;
    else throw new Error(`unknown option ${name}`);
  }
  if (!out.core) throw new Error("--core <path of kedalio-core> is needed");
  if (!out.models.length || !Number.isInteger(out.times) || out.times < 1) {
    throw new Error("--models takes names, --times a count of 1 or more");
  }
  if (!out.modes.length || out.modes.some((m) => !MODES.includes(m))) {
    throw new Error(`--modes takes ${MODES.join(", ")}`);
  }
  if (!["tune", "held", "all"].includes(out.set)) throw new Error("--set takes tune, held or all");
  const unknown = out.only.filter((id) => !SITUATIONS.some((s) => s.id === id));
  if (unknown.length) throw new Error(`no situation ${unknown.join(", ")}`);
  return out;
}

/** The situations a run is about: --only names them, else the set. */
export function chosen(o: Pick<Options, "set" | "only">): Situation[] {
  if (o.only.length) return SITUATIONS.filter((s) => o.only.includes(s.id));
  return SITUATIONS.filter((s) => o.set === "all" || (o.set === "held") === Boolean(s.held));
}

/** A message of the server as a client that ignores the instructions sees it. */
export function withoutInstructions(line: string): string {
  if (!line.includes('"instructions"')) return line;
  const m = JSON.parse(line);
  if (!m.result?.serverInfo) return line;
  delete m.result.instructions;
  return JSON.stringify(m);
}

/** Runs the core and passes its messages on, without its instructions. */
async function proxy(command: string[]) {
  const child = new Deno.Command(command[0], {
    args: command.slice(1),
    stdin: "piped",
    stdout: "piped",
    stderr: "null",
  }).spawn();
  Deno.stdin.readable.pipeTo(child.stdin).catch(() => {});
  const out = Deno.stdout.writable.getWriter();
  for await (const line of lines(child.stdout)) {
    await out.write(new TextEncoder().encode(withoutInstructions(line) + "\n"));
  }
}

async function* lines(from: ReadableStream<Uint8Array>) {
  let buffer = "";
  for await (const chunk of from.pipeThrough(new TextDecoderStream())) {
    const all = (buffer + chunk).split("\n");
    buffer = all.pop()!;
    yield* all.filter((l) => l.trim());
  }
}

/** Calls the memory as another client would, one call after the other; the answers, read as JSON. */
async function ask(core: string, dir: string, calls: Call[]) {
  const child = new Deno.Command(core, {
    args: ["stdio", "-data", `${dir}/data`],
    clearEnv: true,
    env: { HOME: dir },
    stdin: "piped",
    stdout: "piped",
    stderr: "null",
    signal: AbortSignal.timeout(60_000),
  }).spawn();
  const stdin = child.stdin.getWriter();
  const send = (m: unknown) => stdin.write(new TextEncoder().encode(JSON.stringify(m) + "\n"));
  const client = { protocolVersion: "2025-11-25", capabilities: {}, clientInfo: { name: "situations", version: "1" } };
  await send({ jsonrpc: "2.0", id: 0, method: "initialize", params: client });
  await send({ jsonrpc: "2.0", method: "notifications/initialized" });
  const answers = [];
  const next = (id: number) =>
    send({
      jsonrpc: "2.0",
      id,
      method: "tools/call",
      params: { name: calls[id - 1].tool, arguments: calls[id - 1].args },
    });
  for await (const line of lines(child.stdout)) {
    const m = JSON.parse(line);
    if (m.id === undefined) continue;
    if (m.id > 0) answers.push(JSON.parse(m.result.content[0].text));
    if (m.id === calls.length) break;
    await next(m.id + 1);
  }
  await stdin.close();
  await child.status;
  if (answers.length !== calls.length) throw new Error(`${core} answered ${answers.length} of ${calls.length} calls`);
  return answers;
}

/** The whole memory: its pages and its tasks. */
async function stateOf(core: string, dir: string): Promise<State> {
  const [{ documents }, { tasks }] = await ask(core, dir, [
    { tool: "memory_list", args: { what: "pages", limit: 1000 } },
    { tool: "tasks_list", args: { status: "all", full: true, max_chars: 0, limit: 500 } },
  ]);
  const paths = (documents as { path: string }[]).map((d) => d.path).filter((p) => !/^(views|tasks)\//.test(p));
  const read = await ask(core, dir, paths.map((path) => ({ tool: "memory_read", args: { path, max_chars: 0 } })));
  const pages = Object.fromEntries(paths.map((p, i) => [p, String(read[i].body ?? read[i].document?.body ?? "")]));
  return { pages, tasks: tasks as Task[] };
}

/** What a stream-json log says: what a hook said first, the calls to the memory, the tool searches, the answer, the cost. */
export function readLog(log: string) {
  const made = new Map<string, Made>();
  let [told, searches, answer, ms, tokens, usd] = ["", 0, "", 0, 0, 0];
  for (const line of log.split("\n").filter((l) => l.startsWith("{"))) {
    const m = JSON.parse(line);
    if (m.subtype === "hook_response") told += m.output ?? "";
    const content = Array.isArray(m.message?.content) ? m.message.content : [];
    for (const c of content) {
      if (c.type === "tool_use" && c.name === "ToolSearch") searches++;
      if (c.type === "tool_use" && c.name.startsWith("mcp__")) {
        made.set(c.id, { tool: c.name.replace(/^mcp__.*?__/, ""), args: c.input ?? {}, refused: false });
      }
      const call = c.type === "tool_result" && made.get(c.tool_use_id);
      if (call) {
        const text = typeof c.content === "string"
          ? c.content
          : (c.content ?? []).map((t: { text?: string }) => t.text ?? "").join("");
        call.refused = Boolean(c.is_error) || text.startsWith('{"refused":true');
      }
    }
    if (m.type === "result") {
      answer = m.result ?? "";
      ms = m.duration_ms ?? 0;
      usd = m.total_cost_usd ?? 0;
      const u = m.usage ?? {};
      tokens = (u.input_tokens ?? 0) + (u.cache_creation_input_tokens ?? 0) + (u.cache_read_input_tokens ?? 0) +
        (u.output_tokens ?? 0);
    }
  }
  return { told, calls: [...made.values()], searches, answer, ms, tokens, usd };
}

async function copyTree(from: string, to: string) {
  await Deno.mkdir(to, { recursive: true });
  for await (const e of Deno.readDir(from)) {
    if (e.isDirectory) await copyTree(`${from}/${e.name}`, `${to}/${e.name}`);
    else await Deno.copyFile(`${from}/${e.name}`, `${to}/${e.name}`);
  }
}

async function play(
  o: Options,
  root: string,
  s: Situation,
  model: string,
  mode: string,
  time: number,
): Promise<Result> {
  const dir = `${root}/${model}-${mode}-${s.id}-${time}`;
  // the folder's name is what a session_start sees: a project's, or one that says nothing
  const work = `${dir}/${s.bakery ? "bakery" : "desk"}`;
  for (const d of [work, `${dir}/auto`]) await Deno.mkdir(d, { recursive: true });
  await copyTree(`${root}/seed/data`, `${dir}/data`);
  const link = s.bakery ? { op: "link", dir: work, project: "bakery" } : { op: "ignore", dir: work };
  const [, start] = await ask(o.core, dir, [{ tool: "projects_link", args: link }, {
    tool: "session_start",
    args: {},
  }]);
  const before = await stateOf(o.core, dir);

  let command = [o.core, "stdio", "-data", `${dir}/data`];
  if (mode === "bare") {
    command = [Deno.execPath(), "run", "--allow-run", new URL(import.meta.url).pathname, "proxy", ...command];
  }
  const server = { command: command[0], args: command.slice(1), env: { HOME: dir } };
  // the name says that the only server in it is the core under test, nothing of the person's desktop
  const config = `${dir}/no-computer.json`;
  await Deno.writeTextFile(config, JSON.stringify({ mcpServers: { kedalio: server } }));
  await Deno.writeTextFile(
    `${dir}/settings.json`,
    JSON.stringify({ enabledPlugins: {}, autoMemoryDirectory: `${dir}/auto` }),
  );
  const out = await new Deno.Command("claude", {
    // deno-fmt-ignore
    args: ["-p", s.say(start.today), "--model", model, "--strict-mcp-config", "--mcp-config", config,
      "--setting-sources", "", "--settings", `${dir}/settings.json`, ...(mode === "plugin" ? ["--plugin-dir", `${root}/plugin`] : []),
      ...(o.rules ? ["--append-system-prompt", await Deno.readTextFile(o.rules)] : []),
      "--no-session-persistence", "--tools", TOOLS, "--allowedTools", "mcp__kedalio", "Skill", "Bash(git remote get-url origin)",
      `Read(/${dir}/**)`, `Write(/${dir}/**)`, `Edit(/${dir}/**)`, "--output-format", "stream-json", "--verbose"],
    cwd: work,
    env: mode === "bare"
      ? { ENABLE_TOOL_SEARCH: "false" }
      // what Claude Code gives the hooks of an installed plugin from its settings; one given as a folder has none
      : mode === "plugin"
      ? { CLAUDE_PLUGIN_OPTION_CORE_PATH: o.core, CLAUDE_PLUGIN_OPTION_DATA_DIR: `${dir}/data` }
      : {},
    stdin: "null",
    signal: AbortSignal.timeout(240_000),
  }).output();
  await Deno.writeFile(`${dir}/claude.log`, out.stdout);
  await Deno.writeFile(`${dir}/claude.err`, out.stderr);

  const log = readLog(new TextDecoder().decode(out.stdout));
  const run: Run = {
    before,
    after: await stateOf(o.core, dir),
    calls: log.calls,
    told: log.told,
    answer: log.answer,
    today: start.today,
  };
  await Deno.writeTextFile(`${dir}/run.json`, JSON.stringify(run, null, 1));
  const elsewhere = [...Deno.readDirSync(`${dir}/auto`)].length > 0;
  return {
    ...{ id: s.id, kind: s.kind, model, mode, time, wrong: out.success ? s.check(run) : "claude failed", elsewhere },
    calls: log.calls.map((c) =>
      [c.tool, c.args.op ?? c.args.what, c.refused ? "refused" : ""].filter(Boolean).join(" ")
    ),
    refused: log.calls.filter((c) => c.refused).length,
    ...{ searches: log.searches, ms: log.ms, tokens: log.tokens, usd: log.usd },
  };
}

/** The share of runs that went well, per model and mode, and per kind of moment and mode. */
export function table(results: Result[]): string {
  const modes = MODES.filter((m) => results.some((r) => r.mode === m));
  const share = (rs: Result[]) => rs.length ? `${rs.filter((r) => !r.wrong).length}/${rs.length}` : "-";
  const rows = (name: "model" | "kind") =>
    [...new Set(results.map((r) => r[name]))].map((
      v,
    ) => [
      v,
      ...modes.map((m) => share(results.filter((r) => r[name] === v && r.mode === m))),
      share(results.filter((r) => r[name] === v)),
    ]);
  const all = ["all", ...modes.map((m) => share(results.filter((r) => r.mode === m))), share(results)];
  return [["", ...modes, "all"], ...rows("model"), all, ["", ...modes.map(() => ""), ""], ...rows("kind")]
    .map((r) => r.map((c, i) => i ? c.padStart(9) : c.padEnd(10)).join("").trimEnd()).join("\n");
}

if (import.meta.main && Deno.args[0] === "proxy") {
  await proxy(Deno.args.slice(1));
} else if (import.meta.main) {
  const o = parseOptions(Deno.args);
  o.core = await Deno.realPath(o.core);
  const root = await Deno.makeTempDir({ prefix: "kedalio-situations-" });
  await copyTree(o.plugin, `${root}/plugin`);
  await Deno.mkdir(`${root}/plugin/.claude-plugin`, { recursive: true });
  await Deno.writeTextFile(`${root}/plugin/.claude-plugin/plugin.json`, '{"name":"kedalio","version":"0.0.0"}');
  await Deno.mkdir(`${root}/seed/data`, { recursive: true });
  const [{ today }] = await ask(o.core, `${root}/seed`, [{ tool: "session_start", args: {} }]);
  const seeded = await ask(o.core, `${root}/seed`, fixture(today));
  const bad = seeded.find((a) => a.errors || a.refused);
  if (bad) throw new Error(`the memory to start from was refused: ${JSON.stringify(bad)}`);

  const jobs: { s: Situation; model: string; mode: string; time: number }[] = [];
  for (let time = 1; time <= o.times; time++) {
    for (const s of chosen(o)) {
      for (const mode of o.modes) for (const model of o.models) jobs.push({ s, model, mode, time });
    }
  }
  const results: Result[] = [];
  const work = async () => {
    for (let j = jobs.shift(); j; j = jobs.shift()) {
      const r = await play(o, root, j.s, j.model, j.mode, j.time);
      results.push(r);
      if (o.out) await Deno.writeTextFile(o.out, JSON.stringify(r) + "\n", { append: true });
      console.log(
        `${r.wrong ? "WRONG" : "well "} ${j.model} ${j.mode} ${r.id}${r.wrong ? `: ${r.wrong}` : ""} [${
          r.calls.join(", ")
        }]`,
      );
    }
  };
  await Promise.all(Array.from({ length: AT_ONCE }, work));
  const usd = results.reduce((n, r) => n + r.usd, 0);
  console.log(`\n${table(results)}\n\n${results.length} runs, ${usd.toFixed(2)} USD at list prices. Logs: ${root}`);
}
