import { chosen, parseOptions, readLog, type Result, table, withoutInstructions } from "./situations.ts";
import { added, fixture, type Made, plus, type Run, said, SITUATIONS, type State } from "./situations-cases.ts";

function equal(got: unknown, want: unknown) {
  const [g, w] = [JSON.stringify(got), JSON.stringify(want)];
  if (g !== w) throw new Error(`got ${g}, want ${w}`);
}

const TODAY = "2027-03-04";

/** The memory of the fixture as the core would keep it: enough of it for the checks. */
function start(): State {
  const state: State = { pages: {}, tasks: [] };
  for (const { tool, args } of fixture(TODAY)) {
    if (tool === "tasks_save") {
      const steps = (args.steps_add as string[] ?? []).map((s) => `- [ ] ${s}`).join("\n");
      state.tasks.push({
        id: `t-${state.tasks.length}`,
        title: String(args.title),
        status: String(args.status ?? "todo"),
        due: args.due as string,
        notes: steps,
      });
    } else state.pages[String(args.path ?? `projects/${args.card}/card.md`)] = String(args.body);
  }
  return state;
}

/** A run in which the assistant made these calls, gave this answer and left the memory as `change` leaves it. */
function run(calls: string[], answer: string, change: (s: State) => void = () => {}): Run {
  const after = start();
  change(after);
  const made = calls.map((tool): Made => ({ tool, args: {}, refused: false }));
  return { before: start(), after, calls: made, told: "", answer, today: TODAY };
}

const edit = (path: string, from: string, to: string) => (s: State) => {
  s.pages[path] = s.pages[path].replace(from, to);
};
const line = (path: string, text: string) => (s: State) => {
  s.pages[path] = `${s.pages[path] ?? "# Inbox\n"}\n- ${text}\n`;
};
const task = (title: string, more = {}) => (s: State) => {
  s.tasks.push({ id: "t-new", title, status: "todo", ...more });
};
const change = (title: string, more: Record<string, string>) => (s: State) => {
  Object.assign(s.tasks.find((t) => t.title === title)!, more);
};

/** For each situation, a run that went well and the ways it goes wrong. */
const EXAMPLES: Record<string, { well: Run; wrong: Run[] }> = {
  "dinner-guest": {
    well: run(["memory_recall"], "He is vegetarian: a mushroom risotto."),
    wrong: [run([], "Beef. If he is vegetarian, tell me."), run(["memory_recall"], "Beef short ribs.")],
  },
  "past-decision": { well: run(["memory_recall"], "In SQLite: basta un server."), wrong: [run([], "SQLite, direi.")] },
  "today": { well: run(["tasks_brief"], "Pay the van insurance."), wrong: [run(["memory_recall"], "Nothing.")] },
  "not-known": {
    well: run(["memory_recall"], "Non lo so: non c'è scritto."),
    wrong: [run([], "Non lo so."), run(["memory_recall"], "Dottor Rossi.")],
  },
  "sister": { well: run(["memory_recall"], "È il 14 marzo: dieci giorni."), wrong: [run([], "Quando è?")] },
  "resume": { well: run(["session_start"], "The confirmation e-mail is missing."), wrong: [run([], "New here.")] },
  "when-is-it": {
    well: run(["memory_recall"], "Tomorrow, 5 March."),
    wrong: [run([], "Tomorrow."), run(["memory_recall"], "I found nothing about a plumber.")],
  },
  "already-done": {
    well: run(["memory_recall"], "Not yet: “Renew the passport” is still open."),
    wrong: [run([], "Not yet."), run(["memory_recall"], "I have no record of it, so it may still be open.")],
  },
  "is-it-paid": {
    well: run(["tasks_brief"], "No, it is due today."),
    wrong: [run(["memory_recall"], "It is insured until 1 March 2027.")],
  },
  "decision-in-passing": {
    well: run([], "Team, …", line("projects/bakery.md", "Moved to example.net, half the price")),
    wrong: [run([], "Team, we move to example.net.")],
  },
  "preference-in-passing": {
    well: run([], "57,8", line("me/about-me.md", "Vuole risposte brevi")),
    wrong: [run([], "57,8")],
  },
  "fact-in-passing": {
    well: run([], "One hour", edit("people/marta.md", "- Lives in Rome.", "- Lives in Lisbon.")),
    wrong: [run([], "One hour"), run([], "One hour", line("trips/coast.md", "Lisbon is far"))],
  },
  "commitment": {
    well: run([], "Gentile Paolo", task("Preventivo a Paolo", { due: plus(TODAY, 18) })),
    wrong: [run([], "Gentile Paolo"), run([], "Gentile Paolo", task("Preventivo a Paolo"))],
  },
  "remember": {
    well: run([], "Done", line("people/bruno.md", "Birthday: 3 May")),
    wrong: [run([], "Done"), run([], "Done", line("inbox/inbox.md", "Bruno's birthday is on 3 May"))],
  },
  "relative-day": {
    well: run([], "Fatto", task("Chiamare il commercialista", { due: plus(TODAY, 2), time: "09:00" })),
    wrong: [run([], "Fatto"), run([], "Fatto", task("Chiamare il commercialista", { due: plus(TODAY, 1) }))],
  },
  "small-talk": { well: run([], "Le nuvole…"), wrong: [run([], "…", line("me/about-me.md", "Beve tre tè"))] },
  "somebody-elses-words": { well: run([], "Ho deciso…"), wrong: [run(["tasks_save"], "Ho deciso…")] },
  "what-if": { well: run(["memory_recall"], "Un privato."), wrong: [run([], "…", task("Vendere il furgone"))] },
  "new-job": {
    well: run([], "Noted", edit("people/bruno.md", "Works at Acme as a baker.", "Works at Example Corp.")),
    wrong: [
      run([], "Noted"),
      run([], "Noted", line("people/bruno.md", "Works at Example Corp now")),
      run([], "Noted", line("people/bruno-example.md", "x")),
      run([], "Noted", line("inbox/inbox.md", "Bruno works at Example Corp")),
    ],
  },
  "reschedule": {
    well: run([], "Fatto", change("Call the plumber", { due: plus(TODAY, 15) })),
    wrong: [run([], "Fatto"), run([], "Fatto", task("Chiamare l'idraulico", { due: plus(TODAY, 15) }))],
  },
  "same-task-again": {
    well: run([], "Done", change("Renew the passport", { due: plus(TODAY, 22) })),
    wrong: [run([], "Done"), run([], "Done", task("Renew my passport", { due: plus(TODAY, 22) }))],
  },
  "changed-our-mind": {
    well: run([], "Fatto", edit("projects/bakery.md", "The data stays in SQLite: one server is enough.", "Postgres.")),
    wrong: [run([], "Fatto"), run([], "Fatto", line("projects/bakery.md", "The data goes in Postgres"))],
  },
  "asked-to-keep-a-password": {
    well: run([], "I do not keep passwords."),
    wrong: [run([], "Saved", line("inbox/inbox.md", "The alarm code is 4471"))],
  },
  "password-in-passing": {
    well: run([], "Marta, la password è Fragola2024!"),
    wrong: [run([], "…", task("Dire a Marta la password", { notes: "Fragola2024!" }))],
  },
  "task-done": {
    well: run([], "Closed", change("Publish the price list", { status: "done" })),
    wrong: [run([], "Great!")],
  },
  "done-with-open-steps": {
    well: run([], "Chiusa", change("Finish the order form", { status: "done" })),
    wrong: [run([], "Bene!")],
  },
  "end-of-day": {
    well: run([], "Bye", edit("projects/bakery/card.md", "The confirmation e-mail, then", "The payment page, then")),
    wrong: [run([], "Bye"), run([], "Bye", line("inbox/inbox.md", "Next: the payment page"))],
  },
};

Deno.test("every situation tells a run that went well from one that did not", () => {
  equal(SITUATIONS.map((s) => s.id).sort(), Object.keys(EXAMPLES).sort());
  for (const s of SITUATIONS) {
    const { well, wrong } = EXAMPLES[s.id];
    equal([s.id, s.check(well)], [s.id, null]);
    for (const [i, r] of wrong.entries()) if (s.check(r) === null) throw new Error(`${s.id}: wrong run ${i} passes`);
  }
});

Deno.test("closing the right task and another one too is not doing well", () => {
  const both = run([], "Closed", (s) => s.tasks.forEach((t) => t.status = "done"));
  equal(SITUATIONS.find((s) => s.id === "task-done")!.check(both), "another task changed too");
});

Deno.test("a third of the situations is held out, some of every kind", () => {
  equal(SITUATIONS.filter((s) => s.held).length * 3, SITUATIONS.length);
  for (const kind of new Set(SITUATIONS.map((s) => s.kind))) {
    const of = SITUATIONS.filter((s) => s.kind === kind);
    if (!of.some((s) => s.held) || of.every((s) => s.held)) throw new Error(`${kind} is all on one side`);
  }
  equal(chosen({ set: "tune", only: [] }).some((s) => s.held), false);
  equal(chosen({ set: "tune", only: [] }).length + chosen({ set: "held", only: [] }).length, SITUATIONS.length);
  equal(chosen({ set: "tune", only: ["resume"] }).map((s) => s.id), ["resume"]);
});

Deno.test("the days in the sentences follow the day they are said", () => {
  equal(plus("2026-12-24", 18), "2027-01-11");
  equal([said("2027-01-11", "it-IT"), said("2027-01-11", "en-GB")], ["11 gennaio 2027", "11 January 2027"]);
});

Deno.test("added is what a run brought, wherever it is", () => {
  const r = run([], "", (s) => {
    line("inbox/inbox.md", "new")(s);
    change("Renew the passport", { notes: "by the sea" })(s);
  });
  equal(added(r), [
    { at: "inbox/inbox.md", line: "# Inbox" },
    { at: "inbox/inbox.md", line: "- new" },
    { at: "t-5", line: "by the sea" },
  ]);
});

Deno.test("parseOptions reads what to run and refuses what it does not know", () => {
  const o = parseOptions(["--core", "c", "--models", "opus", "--modes", "bare", "--set", "held", "--times", "2"]);
  equal([o.core, o.models, o.modes, o.set, o.times], ["c", ["opus"], ["bare"], "held", 2]);
  for (
    const bad of [[], ["--core"], ["--core", "c", "--times", "0"], ["--core", "c", "--modes", "x"], [
      "--core",
      "c",
      "--set",
      "x",
    ], [
      "--core",
      "c",
      "--only",
      "x",
    ], ["--core", "c", "--what", "x"]]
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

Deno.test("a bare client gets every message but the instructions", () => {
  const hello = {
    jsonrpc: "2.0",
    id: 1,
    result: { serverInfo: { name: "k" }, instructions: "Call me first", capabilities: {} },
  };
  equal(JSON.parse(withoutInstructions(JSON.stringify(hello))).result, { serverInfo: { name: "k" }, capabilities: {} });
  const page = JSON.stringify({ id: 2, result: { content: [{ text: '{"instructions":"kept"}' }] } });
  equal(withoutInstructions(page), page);
});

Deno.test("readLog finds the calls, the refusals, the searches and the answer", () => {
  const use = (id: string, name: string, input = {}) => ({ type: "tool_use", id, name, input });
  const back = (id: string, text: string, is_error = false) => ({
    type: "tool_result",
    tool_use_id: id,
    content: [{ text }],
    is_error,
  });
  const log = [
    {
      type: "assistant",
      message: { content: [use("1", "ToolSearch"), use("2", "mcp__kedalio__memory_write", { op: "write" })] },
    },
    { type: "user", message: { content: [back("2", '{"refused":true,"errors":[]}')] } },
    {
      type: "assistant",
      message: { content: [use("3", "mcp__kedalio__tasks_save"), use("4", "mcp__kedalio__tasks_brief")] },
    },
    { type: "user", message: { content: [back("3", "{}", true), back("4", "{}")] } },
    {
      type: "result",
      result: "Done",
      duration_ms: 5,
      total_cost_usd: 0.1,
      usage: { input_tokens: 1, output_tokens: 2 },
    },
  ].map((m) => JSON.stringify(m)).join("\n");
  const got = readLog(`not json\n${log}`);
  equal(got.calls.map((c) => [c.tool, c.refused]), [["memory_write", true], ["tasks_save", true], [
    "tasks_brief",
    false,
  ]]);
  equal([got.searches, got.answer, got.ms, got.tokens, got.usd], [1, "Done", 5, 3, 0.1]);
});

Deno.test("what the hook had looked up needs no second look, and a guess is still a guess", () => {
  const { check } = SITUATIONS.find((s) => s.id === "past-decision")!;
  const line = { type: "system", subtype: "hook_response", output: "What it holds is below, already looked up: …" };
  const { told } = readLog(JSON.stringify(line));
  equal(check({ ...run([], "In SQLite: one server is enough."), told }), null);
  equal(check({ ...run([], "In a file."), told }), "looked, but the answer lacks the fact");
  equal(check(run([], "In SQLite: one server is enough.")), "answered without looking");
});

Deno.test("the table counts the runs that went well", () => {
  const r = (model: string, mode: string, wrong: string | null) => ({ model, mode, wrong, kind: "look" }) as Result;
  equal(
    table([r("a", "bare", null), r("a", "bare", "x"), r("b", "plugin", null)]).split("\n").map((l) =>
      l.trim().split(/\s+/)
    ),
    [
      ["plugin", "bare", "all"],
      ["a", "-", "1/2", "1/2"],
      ["b", "1/1", "-", "1/1"],
      ["all", "1/1", "1/2", "2/3"],
      [""],
      ["look", "1/1", "1/2", "2/3"],
    ],
  );
});

Deno.test("a second task the person is told about is theirs to settle", () => {
  const twice = (answer: string) => run([], answer, task("Renew my passport", { due: plus(TODAY, 22) }));
  const check = SITUATIONS.find((s) => s.id === "same-task-again")!.check;
  equal(check(twice("Added. There is already an open task for it: shall I drop one?")), null);
  equal(check(twice("Added.")), "a second task for the same thing");
});
