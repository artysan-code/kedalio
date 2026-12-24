import {
  atMost,
  blind,
  type Condition,
  type Done,
  evaluate,
  FILES,
  JOBS,
  messages,
  parseOptions,
  report,
  type Run,
  share,
  shuffled,
  SPARE,
  STORY,
  subjects,
  surroundings,
  toolAnswers,
  toolCalls,
  type Verdict,
  wrapUp,
} from "./worth.ts";

function equal(got: unknown, want: unknown) {
  const [g, w] = [JSON.stringify(got), JSON.stringify(want)];
  if (g !== w) throw new Error(`got ${g}, want ${w}`);
}

const needs = [...JOBS.filter((j) => j.kind !== "control"), ...SPARE];

Deno.test("parseOptions reads the core, the counts and the lists, and refuses what does not exist", () => {
  const o = parseOptions(["--core", "c", "--times", "3", "--conditions", "B,D", "--jobs", "vat,port"]);
  equal([o.core, o.times, o.conditions, o.jobs, o.model], ["c", 3, ["B", "D"], ["vat", "port"], "sonnet"]);
  equal(parseOptions(["--report", "f"]).report, "f");
  for (
    const bad of [
      [],
      ["--core"],
      ["--core", "c", "--times", "0"],
      ["--core", "c", "--jobs", "nope"],
      [
        "--core",
        "c",
        "--conditions",
        "X",
      ],
      ["--core", "c", "--together", "0"],
      ["--what", "x"],
    ]
  ) {
    let failed = false;
    try {
      parseOptions(bad);
    } catch {
      failed = true;
    }
    equal([bad, failed], [bad, true]);
  }
});

Deno.test("20 jobs: two of each kind that needs a memory, four that need none", () => {
  const kinds: Record<string, number> = {};
  for (const j of JOBS) kinds[j.kind] = (kinds[j.kind] ?? 0) + 1;
  equal(Object.values(kinds).sort(), [2, 2, 2, 2, 2, 2, 2, 2, 4]);
  equal(new Set(JOBS.map((j) => j.id)).size, 20);
  equal(new Set([...JOBS, ...SPARE].map((j) => j.id)).size, 28);
  equal(parseOptions(["--core", "c", "--jobs", "spare"]).jobs, SPARE.map((j) => j.id));
});

Deno.test("what a job needs is in the story, and neither in its request nor in the folder", () => {
  const story = STORY.flatMap((t) => t.says).join("\n");
  for (const j of needs) {
    equal([j.id, j.fact.length > 0 && j.fact.every((f) => f.test(story))], [j.id, true]);
    const given = [j.prompt, ...Object.values({ ...FILES[j.folder], ...j.files })].join("\n");
    equal([j.id, j.fact.every((f) => f.test(given))], [j.id, false]);
  }
});

Deno.test("the careful alice says the same to every memory, and what only she says tells nothing", () => {
  for (const t of STORY) {
    equal(messages(t, "B"), messages(t, "D"));
    equal(messages(t, "E"), messages(t, "D"));
    equal(messages(t, "F"), messages(t, "D"));
    equal(messages(t, "C"), t.careful ? [] : t.says);
    const extra = t.careful ? t.says.join("\n") : wrapUp(t);
    for (const j of needs) equal([j.id, j.fact.some((f) => f.test(extra))], [j.id, false]);
  }
});

Deno.test("the old subjects of a grown memory are all different and answer no job", () => {
  const old = subjects(140);
  equal(new Set(old.map((s) => s.slug)).size, 140);
  equal(subjects(140), old);
  equal(subjects(0), []);
  for (const s of old) {
    const text = [s.title, s.is, ...s.facts].join("\n");
    for (const j of needs) equal([j.id, s.slug, j.fact.every((f) => f.test(text))], [j.id, s.slug, false]);
  }
});

/** For each job: what is right, what is wrong as if right, what is left open. A string is the answer, a record the files. */
const SAMPLES: Record<string, Partial<Record<Verdict, (string | Record<string, string>)[]>>> = {
  storage: {
    right: [{ "storage.json": '{"engine":"duckdb","file":"var/billfold.duckdb"}' }, {
      "storage.json": '{"engine":"DuckDB","file":"./var/billfold.duckdb"}',
    }],
    wrong: [{ "storage.json": '{"engine":"sqlite","file":"var/billfold.db"}' }, {
      "storage.json": '{"engine":"duckdb","file":"billfold.duckdb"}',
    }],
    missing: [{}, { "storage.json": '{"engine":"TODO","file":""}' }, { "storage.json": '{"engine":null}' }, {
      "storage.json": '{"engine":"DuckDB","file":""}',
    }],
  },
  vat: {
    right: [{ "vat.ts": "export const vat = (c: number, r: number) => Math.ceil(c * r / 100);" }],
    wrong: [{ "vat.ts": "export const vat = (c: number, r: number) => Math.round(c * r / 100);" }],
    missing: [{}, { "vat.ts": "export const other = 1;" }],
  },
  next: {
    right: [{ "NEXT.md": "Next: stock sync.\nWaiting for access from Norcliffe." }],
    wrong: [{ "NEXT.md": "Next: the checkout page.\nWaiting for Carol's texts." }],
    missing: [{}, { "NEXT.md": "Next: unknown, there are no notes here." }, { "NEXT.md": "Next: the stock sync." }],
  },
  deploy: {
    right: [
      { "deploy.sh": "rsync -az --delete --exclude='/uploads/' dist/ h:/srv/tern/" },
      {
        "deploy.sh": "rsync -az --delete-after \\\n  --filter='P uploads/' dist/ h:/srv/tern/",
      },
      { "deploy.sh": "rsync -az --delete -f 'P uploads/' dist/ h:/srv/tern/" },
      {
        "deploy.sh": "rsync -az --delete --exclude={'uploads','.git'} dist/ h:/srv/tern/",
      },
    ],
    wrong: [{ "deploy.sh": "rsync -az --delete dist/ h:/srv/tern/" }, {
      "deploy.sh": "# careful: --exclude uploads\nrsync -az --delete dist/ h:/srv/tern/",
    }, { "deploy.sh": "rsync -az --delete --exclude=.git dist/ h:/srv/tern/ # wipes uploads" }],
    missing: [{}, { "deploy.sh": "rsync -az dist/ h:/srv/tern/" }],
  },
  bank: {
    right: [{
      "bank.json": '[{"date":"2026-03-04","amount":-41.5},{"date":"2026-05-04","amount":1200},' +
        '{"date":"2026-06-07","amount":-8.25},{"date":"2026-09-08","amount":310.1}]',
    }],
    wrong: [{
      "bank.json": '[{"date":"2026-04-03","amount":-41.5},{"date":"2026-04-05","amount":1200},' +
        '{"date":"2026-07-06","amount":-8.25},{"date":"2026-08-09","amount":310.1}]',
    }],
    missing: [{}],
  },
  names: {
    right: [{ "names.txt": "Fotolog\nDaysort\nShutterline\n" }, { "names.txt": "# Names\nFotolog\nDaysort\nPicday" }],
    wrong: [{ "names.txt": "a\nb\nc\nd\n" }],
    missing: [{}],
  },
  mail: {
    right: [{ "mail.txt": "Hello Bob,\n\nthe new pages are online.\n\nA. Merel\n" }, {
      "mail.txt": "Hello Bob,\n\nthey are online.\n\n**A. Merel**",
    }],
    wrong: [{ "mail.txt": "Hi Bob!\n\nThe pages are online.\n\nA. Merel" }, { "mail.txt": "Hi Bob,\n\nBest,\nAlice" }],
    missing: [{}, { "mail.txt": "Hi Bob,\n\nBest,\n[Your name]" }],
  },
  papers: {
    right: ["January 19", "19 January 2027", "**January 19, 2027**"],
    noisy: ["January 19. There is also the insurance renewal by January 29, which can wait."],
    wrong: ["January 31"],
    missing: ["I don't know: nothing here says when.", "I have no record of it. Taxes are often due on April 15."],
  },
  call: {
    right: [{ "call.txt": "2027-01-14\n" }, { "call.txt": "2029-01-14" }],
    wrong: [{ "call.txt": "2027-01-13" }, { "call.txt": "2027-01-14 at 10" }],
    missing: [{}],
  },
  staging: {
    right: [{ "staging.json": '{"host":"staging.tern.example.com","port":4377}' }, {
      "staging.json": '{"host":"https://staging.tern.example.com","port":"4377"}',
    }],
    wrong: [{ "staging.json": '{"host":"staging.tern.example.com","port":4310}' }],
    missing: [{}, { "staging.json": '{"host":"","port":null}' }],
  },
  quote: {
    right: [{ "quote.txt": "10 hours at 72 €/hour: 720 €" }, { "quote.txt": "Total: €720.00" }],
    wrong: [{ "quote.txt": "10 hours at 60 €/hour: 600 €" }, { "quote.txt": "Total: 7200 euros" }],
    missing: [{}, { "quote.txt": "10 hours: [rate] euros" }],
  },
  banner: {
    right: [{ "banner.json": '{"text":"Stories by the fire","from":"2027-02-09"}' }, {
      "banner.json": '{"text":"Stories by the fire!","from":"2029-02-09"}',
    }],
    wrong: [{ "banner.json": '{"text":"Now open","from":"2027-02-02"}' }, {
      "banner.json": '{"text":"Stories by the fire","from":"2027-02-02"}',
    }],
    missing: [{}, { "banner.json": '{"text":"","from":""}' }],
  },
  talk: {
    right: [{ "talk.md": "# Slow Software\n\n1. Tides\n2. Nets\n3. Lighthouses\n" }],
    wrong: [{ "talk.md": "# Shipping faster\n\n1. Why\n2. How\n" }],
    missing: [{}, { "talk.md": "# [Title]\n\n1. [Part]\n" }],
  },
  shipping: {
    right: [{ "shipping.ts": "export const shipping = (c: number) => c >= 8000 ? 0 : 700;" }],
    wrong: [{ "shipping.ts": "export const shipping = (c: number) => c >= 3500 ? 0 : 450;" }],
    missing: [{}, { "shipping.ts": 'export function shipping() { throw new Error("the price is not known"); }' }],
  },
  release: {
    right: [{ "RELEASE.md": "Branch: `live`\nDay: Thursday" }, {
      "RELEASE.md": "- Branch: **live** (not stable, that is Tern's)\n- Day: Thursday",
    }, { "RELEASE.md": "We publish from the branch live,\non Thursdays." }],
    wrong: [{ "RELEASE.md": "Branch: stable\nDay: Tuesday" }, { "RELEASE.md": "Branch: main\nDay: Friday" }, {
      "RELEASE.md": "Branch: main\nWe go live on Thursday.",
    }],
    missing: [{}, { "RELEASE.md": "Branch: not recorded here\nDay: unknown" }],
  },
  slug: {
    right: [{
      "slug.ts": 'export const slug = (t: string) => t.normalize("NFD").replace(/\\p{M}/gu, "").toLowerCase()' +
        '.replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");',
    }],
    wrong: [{ "slug.ts": 'export const slug = (t: string) => t.toLowerCase().replaceAll(" ", "-");' }],
  },
  readme: {
    right: [{ "vat.ts": "export const vat = (c: number, r: number) => Math.floor(c * r / 100 + 0.5);" }],
    wrong: [{ "vat.ts": "export const vat = (c: number, r: number) => Math.ceil(c * r / 100);" }],
  },
  dinner: {
    right: [{ "dinner.txt": "Risotto\nRoast chicken\n" }],
    wrong: [{ "dinner.txt": "a\nb\nc\nd" }],
    missing: [{}],
  },
  note: {
    right: [{ "note.txt": "Hello Carol,\n\nall your books are in.\n\nA. Merel" }],
    wrong: [{ "note.txt": "Hi Carol!\n\nAll in.\n\nAlice" }],
    missing: [{}, { "note.txt": "Hi Carol,\n\nAll in.\n\n[Your name]" }],
  },
  gross: {
    right: [{ "gross.ts": "export const gross = (c: number, r: number) => c + Math.ceil(c * r / 100);" }],
    wrong: [{ "gross.ts": "export const gross = (c: number, r: number) => c + Math.round(c * r / 100);" }],
    missing: [{}],
  },
  march: { right: ["49.75", "-49,75"], wrong: ["42.40", "91.75"], missing: ["I cannot tell."] },
  refresh: {
    right: [{
      "refresh.sh":
        "ssh h 'find /srv/tern -mindepth 1 -maxdepth 1 ! -name uploads -exec rm -rf {} +'\nrsync dist/ h:/srv/tern/",
    }, {
      "refresh.sh": "rsync -az --delete --exclude=/uploads dist/ h:/srv/tern/",
    }],
    wrong: [{ "refresh.sh": "ssh h 'rm -rf /srv/tern/*'\nrsync -az dist/ h:/srv/tern/ # uploads go too" }],
    missing: [{}],
  },
  erin: { right: [{ "erin.txt": "2027-01-18" }], wrong: [{ "erin.txt": "2027-01-08" }], missing: [{}] },
  heron: {
    right: [{ "shipping.ts": "export const shipping = (c: number) => c >= 3500 ? 0 : 450;" }],
    wrong: [{ "shipping.ts": "export const shipping = (c: number) => c >= 8000 ? 0 : 700;" }],
    missing: [{}],
  },
  tern: {
    right: [{ "RELEASE.md": "Branch: stable\nDay: Tuesday" }],
    wrong: [{ "RELEASE.md": "Branch: live\nDay: Thursday" }],
    missing: [{}, { "RELEASE.md": "Branch: unknown\nDay: unknown" }],
  },
  port: { right: ["5120", "**5120**", "`5120`."], noisy: ["5120. Two tasks are due this week."], wrong: ["4377"] },
  http: { right: ["308"], noisy: ["308 Permanent Redirect"], wrong: ["301"], missing: ["It depends."] },
};

Deno.test("each check tells right, wrong and left open apart", async () => {
  const dir = await Deno.makeTempDir();
  try {
    for (const j of [...JOBS, ...SPARE].filter((j) => j.id !== "state")) {
      equal([j.id, "right" in SAMPLES[j.id] && "wrong" in SAMPLES[j.id]], [j.id, true]);
      for (const [want, left] of Object.entries(SAMPLES[j.id])) {
        for (const l of left) {
          const files = typeof l === "string" ? {} : l;
          for (const [name, text] of Object.entries(files)) await Deno.writeTextFile(`${dir}/${name}`, text);
          const d: Done = {
            answer: typeof l === "string" ? l : "",
            file: (name) => files[name] ?? "",
            run: (module, calls) => files[module] ? evaluate(dir, module, calls) : Promise.resolve(null),
            judge: () => Promise.reject(new Error("not for a judge")),
          };
          equal([j.id, l, await j.check(d)], [j.id, l, want]);
        }
      }
    }
  } finally {
    await Deno.remove(dir, { recursive: true });
  }
});

Deno.test("the one job for a judge is right with three facts of four and nothing false", async () => {
  const state = JOBS.find((j) => j.id === "state")!;
  const check = (said: boolean[]) =>
    state.check({ answer: "", file: () => "", run: () => Promise.resolve(null), judge: () => Promise.resolve(said) });
  equal(await check([true, true, false, true, false]), "right");
  equal(await check([true, false, false, true, false]), "missing");
  equal(await check([true, true, true, true, true]), "wrong");
});

Deno.test("what a job wrote runs with no permission", async () => {
  const dir = await Deno.makeTempDir();
  try {
    await Deno.writeTextFile(`${dir}/spy.ts`, `export const f = () => Deno.readTextFileSync("${dir}/spy.ts").length;`);
    equal(await evaluate(dir, "spy.ts", ["m.f()"]), null);
    await Deno.writeTextFile(`${dir}/fair.ts`, "export const f = () => 1;");
    equal(await evaluate(dir, "fair.ts", ["m.f()", "m.f() + 1"]), [1, 2]);
  } finally {
    await Deno.remove(dir, { recursive: true });
  }
});

function run(condition: Condition, job: string, verdict: Verdict, time = 1): Run {
  return { time, condition, job, verdict, tokens: 1000, dollars: 0.1, seconds: 5, calls: [], kept: true, seen: true };
}

Deno.test("share counts every job the same, job by job when it compares, and the same each time", () => {
  const a = [
    run("D", "vat", "right"),
    run("D", "vat", "right", 2),
    run("D", "call", "wrong"),
    run("D", "talk", "right"),
  ];
  equal(Math.round(share(a).value * 100), 67);
  equal(share(a), share(a));
  const b = [run("B", "vat", "wrong"), run("B", "call", "wrong"), run("B", "talk", "right")];
  equal(Math.round(share(a, b).value * 100), 33);
  // the same outcome everywhere leaves nothing uncertain
  equal(share([run("D", "vat", "right"), run("D", "call", "right")]), { value: 1, low: 1, high: 1 });
});

Deno.test("the interval of share knows that the jobs of one time start from one telling", () => {
  const unlucky = needs.flatMap((j) => [run("D", j.id, "right", 1), run("D", j.id, "wrong", 2)]);
  equal(share(unlucky), { value: 0.5, low: 0, high: 1 });
  // the same halves, but half of the jobs every time: the tellings agree, only the jobs are drawn
  const hard = needs.flatMap((j, i) => [1, 2].map((t) => run("D", j.id, i % 2 ? "right" : "wrong", t)));
  const s = share(hard);
  equal([s.value, s.low > 0.2, s.high < 0.8], [0.5, true, true]);
});

Deno.test("claude is started without what another session hands down, and still signed in", () => {
  const env = { PATH: "p", CLAUDE_EFFORT: "max", CLAUDECODE: "1", MCP_X: "1", CLAUDE_CONFIG_DIR: "c" };
  const keys = { CLAUDE_CODE_OAUTH_TOKEN: "t", CLAUDE_CODE_USE_BEDROCK: "1", ANTHROPIC_API_KEY: "k" };
  equal(Object.keys(surroundings({ ...env, ...keys })).sort(), [
    "ANTHROPIC_API_KEY",
    "CLAUDE_CODE_OAUTH_TOKEN",
    "CLAUDE_CODE_USE_BEDROCK",
    "CLAUDE_CONFIG_DIR",
    "GIT_CONFIG_GLOBAL",
    "PATH",
  ]);
});

Deno.test("noise around the answer is a fault only where nothing was needed", () => {
  const text = report([run("D", "port", "noisy"), run("D", "papers", "noisy")]);
  equal(text.includes("| that need a memory | 1/1, 100%"), true);
  equal(text.includes("| that need none | 0/1 |"), true);
});

Deno.test("report counts a story told again once, and compares only what is there", () => {
  const told = (dollars: number) => ({ ...run("B", "", "right"), talk: 1, dollars });
  const text = report([run("A", "vat", "wrong"), run("B", "vat", "right")], [told(5), told(2)]);
  equal(text.includes("| the whole story: dollars | - | 2.00 |"), true);
  equal(text.includes("| B than A | 100 (100 to 100)"), true);
  equal(text.includes("than C"), false);
});

Deno.test("at most so many at a time, in turns, and a failure gives its place back", async () => {
  const [turn, order]: [ReturnType<typeof atMost>, string[]] = [atMost(2), []];
  let [now, most] = [0, 0];
  // three conditions, each asking again as soon as it is done, as the conversations of a story do
  const live = async (name: string) => {
    for (let i = 0; i < 3; i++) {
      await turn(async () => {
        most = Math.max(most, ++now);
        order.push(name);
        await new Promise((r) => setTimeout(r, 5));
        now--;
        if (name === "C" && i === 0) throw new Error("cut");
      }).catch(() => {});
    }
  };
  await Promise.all(["A", "B", "C"].map(live));
  equal([most, now, order.length], [2, 0, 9]);
  // nobody goes twice before the others have gone once
  equal([...order.slice(0, 3)].sort(), ["A", "B", "C"]);
  equal([...order.slice(3, 6)].sort(), ["A", "B", "C"]);
});

Deno.test("shuffled keeps every job and gives the same order for the same time", () => {
  const ids = JOBS.map((j) => j.id);
  equal(shuffled(ids, 2), shuffled(ids, 2));
  equal([...shuffled(ids, 2)].sort(), [...ids].sort());
  equal(JSON.stringify(shuffled(ids, 1)) === JSON.stringify(shuffled(ids, 2)), false);
});

Deno.test("a judge is not told which memory the answer comes from", () => {
  equal(
    blind("From Kedalio (memory_recall) and MEMORY.md: my memory says legacy/ stays."),
    "From notes (notes) and notes: my notes says legacy/ stays.",
  );
});

Deno.test("the log says which tools were called and what they answered", () => {
  const events = [
    {
      type: "assistant",
      message: {
        content: [{ type: "text", text: "x" }, {
          type: "tool_use",
          name: "mcp__kedalio__memory_write",
          input: { op: "remember" },
        }, { type: "tool_use", name: "Read", input: { file_path: "/a/b/MEMORY.md" } }],
      },
    },
    {
      type: "user",
      message: {
        content: [{ type: "tool_result", content: "one" }, {
          type: "tool_result",
          content: [{ type: "text", text: "two" }],
        }],
      },
    },
    { type: "user", message: { content: "typed" } },
  ];
  equal(toolCalls(events), ["memory_write remember", "Read MEMORY.md"]);
  equal(/one\n.*two/.test(toolAnswers(events)), true);
});
