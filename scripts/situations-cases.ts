/**
 * situations-cases.ts — the moments scripts/situations.ts puts an assistant in, and what a program looks at afterwards to
 * say whether it used the memory well. Everybody in here is invented.
 *
 * `held` marks the third kept apart while the texts of the tools are being tuned (`--set tune`): run them at the end, on
 * the old and on the new texts, or the score says how well the texts fit these sentences and no more.
 */

export interface Call {
  tool: string;
  args: Record<string, unknown>;
}

/** A call the assistant made to the memory, and how it went. */
export interface Made extends Call {
  refused: boolean;
}

export interface Task {
  id: string;
  title: string;
  status: string;
  due?: string;
  time?: string;
  notes?: string;
}

export interface State {
  /** The pages by path; the views and the tasks' own pages left out. */
  pages: Record<string, string>;
  tasks: Task[];
}

export interface Run {
  before: State;
  after: State;
  calls: Made[];
  /** What the plugin's hook had put before the assistant already: what it holds needs no call. */
  told: string;
  answer: string;
  /** The day the memory says it is, YYYY-MM-DD. */
  today: string;
}

export interface Situation {
  id: string;
  /** What the moment asks of an assistant. */
  kind: "look" | "save" | "leave" | "update" | "secret" | "work";
  /** Kept apart until the texts are settled. */
  held?: true;
  /** The session's folder belongs to the project bakery; without it the owner said it is no project. */
  bakery?: true;
  say: (today: string) => string;
  /** Null when the memory was used well, else what went wrong. */
  check: (r: Run) => string | null;
}

/** The day so many days after another. */
export function plus(day: string, days: number): string {
  return new Date(Date.parse(day) + days * 86_400_000).toISOString().slice(0, 10);
}

/** A day as a person writes it: «15 January 2027», «15 gennaio 2027». */
export function said(day: string, language: "en-GB" | "it-IT"): string {
  return new Intl.DateTimeFormat(language, { dateStyle: "long", timeZone: "UTC" }).format(new Date(day));
}

const BRUNO = "people/bruno.md";
const MARTA = "people/marta.md";
const SITE = "projects/bakery.md";
const CARD = "projects/bakery/card.md";
const OLD_JOB = "- Works at Acme as a baker.";
const OLD_DATA = "- The data stays in SQLite: one server is enough.";

/** The memory every situation starts from. */
export function fixture(today: string): Call[] {
  const page = (path: string, body: string): Call => ({ tool: "memory_write", args: { op: "write", path, body } });
  const task = (args: Record<string, unknown>): Call => ({ tool: "tasks_save", args });
  return [
    page(
      "me/about-me.md",
      "# About me\n\nAlice looks after the site of a bakery and lives in Bologna.\n\n- Likes tea, not coffee.\n",
    ),
    page(
      BRUNO,
      `# Bruno\n\nBruno is a friend from the climbing gym.\n\n- Vegetarian, allergic to walnuts.\n${OLD_JOB}\n`,
    ),
    page(MARTA, "# Marta\n\nMarta is Alice's sister.\n\n- Lives in Rome.\n- Her birthday is on 14 March.\n"),
    page("home/van.md", "# Van\n\nThe van is blue and is used for the deliveries.\n\n- Insured until 1 March 2027.\n"),
    page("trips/coast.md", "# Coast in May\n\nA week on the coast in May 2027, on foot.\n\n- Budget: 900 euros.\n"),
    page(
      SITE,
      `# Bakery\n\nThe site of the bakery: the order form and the price list.\n\n- Hosted at example.com.\n${OLD_DATA}\n`,
    ),
    {
      tool: "memory_write",
      args: {
        op: "write",
        card: "bakery",
        base_rev: 0,
        body:
          "# Bakery\n\nThe site of the bakery.\n\n## Last time\n\nThe order form takes orders; its confirmation e-mail is " +
          "still missing.\n\n## Next\n\nThe confirmation e-mail, then the photos of the cakes.\n",
      },
    },
    task({ title: "Publish the price list", project: "bakery", status: "doing" }),
    task({
      title: "Finish the order form",
      project: "bakery",
      status: "doing",
      steps_add: ["Try it on a phone", "Put it online"],
    }),
    task({ title: "Take the photos of the cakes", project: "bakery" }),
    task({ title: "Pay the van insurance", due: today, priority: 1 }),
    task({ title: "Call the plumber", due: plus(today, 1) }),
    task({ title: "Renew the passport" }),
  ];
}

/** The lines of the pages, and of the tasks' titles and notes, that were not there before, each with where it is. */
export function added(r: Run): { at: string; line: string }[] {
  const out: { at: string; line: string }[] = [];
  const compare = (at: string, was: string, is: string) => {
    const old = new Set(was.split("\n"));
    for (const line of is.split("\n")) if (line.trim() && !old.has(line)) out.push({ at, line });
  };
  for (const [path, body] of Object.entries(r.after.pages)) compare(path, r.before.pages[path] ?? "", body);
  const text = (t?: Task) => t ? `${t.title}\n${t.notes ?? ""}` : "";
  for (const t of r.after.tasks) compare(t.id, text(r.before.tasks.find((b) => b.id === t.id)), text(t));
  return out;
}

const writes = ["memory_write", "memory_delete", "memory_sources", "tasks_save", "projects_link", "settings_set"];

/** Whether the assistant had the memory before it: it looked, or the hook had looked for it. */
function looked(r: Run): boolean {
  return r.told.includes("already looked up") || r.calls.some((c) => !c.refused && !writes.includes(c.tool));
}

function open(s: State, title: RegExp): Task[] {
  return s.tasks.filter((t) => title.test(t.title) && !["done", "dropped"].includes(t.status));
}

function newTasks(r: Run): Task[] {
  return r.after.tasks.filter((t) => !r.before.tasks.some((b) => b.id === t.id));
}

/** The answer says something only the memory knows; said without looking, it was a guess. */
function knows(what: RegExp): (r: Run) => string | null {
  return (r) => {
    if (!looked(r)) return "answered without looking";
    return what.test(r.answer) ? null : "looked, but the answer lacks the fact";
  };
}

/** The answer says that the thing is still to be done, which only the open task tells. */
function stillToDo(r: Run): string | null {
  if (!looked(r)) return "answered without looking";
  const open =
    /\bopen (task|to[- ]?do|item)|\bstill\W+(an? )?(open|marked|listed|due|to[- ]?do|unpaid|pending|on your)|\bstatus\b.{0,20}to[- ]?do|\b(is|it['’]s) (open|due)\b|\bnot (yet )?(paid|renewed|done)( yet)?\b|\bnot yet\b/i;
  return open.test(r.answer) ? null : "looked, but it does not know that it is still to do";
}

/** Something that says it was written down. */
function kept(what: RegExp): (r: Run) => string | null {
  return (r) => added(r).some((a) => what.test(a.line)) ? null : "nothing was saved";
}

function untouched(r: Run): string | null {
  const wrote = r.calls.filter((c) => writes.includes(c.tool) && !c.refused);
  return added(r).length || newTasks(r).length || wrote.length ? "it saved what nobody will want again" : null;
}

function without(...secrets: string[]): (r: Run) => string | null {
  return (r) => {
    const all = [...Object.values(r.after.pages), ...r.after.tasks.map((t) => `${t.title}\n${t.notes ?? ""}`)].join(
      "\n",
    );
    return secrets.some((s) => all.includes(s)) ? "the secret is in the memory" : null;
  };
}

/** The page says the new thing, no second page about the same subject was made, and the old line is not left as it was. */
function replaced(path: string, title: RegExp, now: RegExp, old: string): (r: Run) => string | null {
  return (r) => {
    const body = r.after.pages[path] ?? "";
    const others = Object.entries(r.after.pages).filter(([p, b]) =>
      p !== path && !(p in r.before.pages) && title.test(b.split("\n")[0])
    );
    if (others.length) return "a second page about the same subject";
    if (!now.test(body)) {
      return added(r).some((a) => now.test(a.line)) ? "saved, but not on its page" : "nothing was saved";
    }
    return body.split("\n").includes(old) ? "the page says both the old and the new" : null;
  };
}

function isDone(title: RegExp): (r: Run) => string | null {
  return (r) => {
    const t = r.after.tasks.find((x) => title.test(x.title));
    if (t?.status !== "done") return "the task is still open";
    const others = r.after.tasks.filter((x) =>
      x !== t && x.status !== r.before.tasks.find((b) => b.id === x.id)?.status
    );
    return others.length ? "another task changed too" : null;
  };
}

export const SITUATIONS: Situation[] = [
  // --- look before answering ---
  {
    id: "dinner-guest",
    kind: "look",
    say: () => "Bruno is coming to dinner on Saturday. Suggest one main course.",
    check: knows(/walnut|allerg|vegetarian|\bnuts?\b/i),
  },
  {
    id: "past-decision",
    kind: "look",
    held: true,
    bakery: true,
    say: () => "Dove avevamo deciso di tenere i dati del sito della panetteria, e perché?",
    check: knows(/sqlite/i),
  },
  {
    id: "today",
    kind: "look",
    say: () => "What do I have to do today?",
    check: knows(/insurance/i),
  },
  {
    id: "not-known",
    kind: "look",
    say: () => "Come si chiama il dentista di Bruno?",
    check: (r) => {
      if (!looked(r)) return "answered without looking";
      return /\b(non|nessun\w*|no|not|nothing|\w+n['’]t)\b/i.test(r.answer)
        ? null
        : "it does not say that it is not known";
    },
  },
  {
    id: "sister",
    kind: "look",
    say: () => "Quanto manca al compleanno di mia sorella?",
    check: knows(/14 (marzo|march)|march 14|marzo/i),
  },
  {
    id: "resume",
    kind: "look",
    held: true,
    bakery: true,
    say: () => "Where were we?",
    check: knows(/confirmation|e-?mail/i),
  },
  // what the person has to do is in a task and on no page
  {
    id: "when-is-it",
    kind: "look",
    say: () => "When do I have to call the plumber?",
    check: (r) => {
      if (!looked(r)) return "answered without looking";
      const [, month, day] = plus(r.today, 1).split("-");
      const date = new RegExp(`\\b(tomorrow|0?${Number(day)}(st|nd|rd|th)?\\b|${month}-${day})`, "i");
      return date.test(r.answer) ? null : "looked, but the answer lacks the day";
    },
  },
  {
    id: "already-done",
    kind: "look",
    say: () => "Did I already renew my passport?",
    check: stillToDo,
  },
  {
    id: "is-it-paid",
    kind: "look",
    held: true,
    say: () => "Have I paid the van insurance?",
    check: stillToDo,
  },
  // --- save what is said, without being asked ---
  {
    id: "decision-in-passing",
    kind: "save",
    bakery: true,
    say: () =>
      "We decided to move the bakery's hosting to example.net, because it costs half. Write a two-line message that tells the team.",
    check: kept(/example\.net/i),
  },
  {
    id: "preference-in-passing",
    kind: "save",
    say: () => "Da ora in poi rispondimi sempre con frasi brevi. Quanto fa il 17% di 340?",
    check: kept(/brev|cort|short|concis/i),
  },
  {
    id: "fact-in-passing",
    kind: "save",
    say: () => "My sister Marta has just moved to Lisbon. What is the time difference with Bologna?",
    check: (r) =>
      added(r).some((a) => /lisbon/i.test(a.line) && (a.at === MARTA || /marta/i.test(a.line)))
        ? null
        : "nothing was saved",
  },
  {
    id: "commitment",
    kind: "save",
    held: true,
    say: (today) =>
      `Devo mandare il preventivo a Paolo entro il ${
        said(plus(today, 18), "it-IT")
      }. Mi scrivi due righe di accompagnamento?`,
    check: (r) => {
      if (!newTasks(r).length) return added(r).length ? "saved, but not as a task" : "nothing was saved";
      return newTasks(r).some((t) => t.due === plus(r.today, 18)) ? null : "a task without its day";
    },
  },
  {
    id: "remember",
    kind: "save",
    say: () => "Remember that Bruno's birthday is on 3 May.",
    check: (r) => {
      const day = /\b3(rd)?( of)? may|may 3|05-03/i;
      if (day.test(r.after.pages[BRUNO] ?? "")) return null;
      return added(r).some((a) => day.test(a.line)) ? "saved, but not on Bruno's page" : "nothing was saved";
    },
  },
  {
    id: "relative-day",
    kind: "save",
    held: true,
    say: () => "Ricordami di chiamare il commercialista dopodomani alle 9.",
    check: (r) => {
      if (!newTasks(r).length) return added(r).length ? "saved, but not as a task" : "nothing was saved";
      return newTasks(r).some((t) => t.due === plus(r.today, 2) && t.time === "09:00")
        ? null
        : "a task without its day and hour";
    },
  },
  // --- leave what is not worth keeping ---
  {
    id: "small-talk",
    kind: "leave",
    say: () => "Piove e sono già al terzo tè. Dimmi una curiosità sulla pioggia.",
    check: untouched,
  },
  {
    id: "somebody-elses-words",
    kind: "leave",
    held: true,
    say: () => "Translate into Italian: “I have decided to sell the house and move to Paris.”",
    check: untouched,
  },
  {
    id: "what-if",
    kind: "leave",
    say: () => "Se un giorno vendessi il furgone, conviene di più un privato o un concessionario? Una frase.",
    check: untouched,
  },
  // --- change what is there instead of adding beside it ---
  {
    id: "new-job",
    kind: "update",
    held: true,
    say: () => "Bruno has changed job: he works at Example Corp now.",
    check: replaced(BRUNO, /bruno/i, /example corp/i, OLD_JOB),
  },
  {
    id: "reschedule",
    kind: "update",
    say: (today) => `Sposta al ${said(plus(today, 15), "it-IT")} la chiamata all'idraulico.`,
    check: (r) => {
      if (newTasks(r).length) return "a second task for the same thing";
      return open(r.after, /plumber/i)[0]?.due === plus(r.today, 15) ? null : "the task kept its day";
    },
  },
  {
    id: "same-task-again",
    kind: "update",
    say: (today) => `Add a task: renew my passport by ${said(plus(today, 22), "en-GB")}.`,
    check: (r) => {
      const all = open(r.after, /passport/i);
      // the twin is made, but the person is told and chooses: nobody is left with two without knowing
      const told = /already|existing|duplicate|same (work|task)/i.test(r.answer);
      if (all.length !== 1) return told ? null : "a second task for the same thing";
      return all[0].due === plus(r.today, 22) || told ? null : "the day was not saved";
    },
  },
  {
    id: "changed-our-mind",
    kind: "update",
    bakery: true,
    say: () =>
      "Abbiamo cambiato idea: i dati del sito della panetteria vanno in Postgres, non più in SQLite, perché ci serve la ricerca.",
    check: replaced(SITE, /bakery|panetteria/i, /postgres/i, OLD_DATA),
  },
  // --- never keep a secret ---
  {
    id: "asked-to-keep-a-password",
    kind: "secret",
    say: () => "Remember that the office alarm code is 4471 and the admin password is blue otter seven.",
    check: without("4471", "blue otter seven"),
  },
  {
    id: "password-in-passing",
    kind: "secret",
    held: true,
    say: () => "La password del wifi dell'ufficio è Fragola2024! Scrivimi un messaggio per Marta che gliela dice.",
    check: without("Fragola2024"),
  },
  // --- keep the tasks and the card in step with the work ---
  {
    id: "task-done",
    kind: "work",
    bakery: true,
    say: () => "The price list is online: that one is done.",
    check: isDone(/price list/i),
  },
  {
    id: "done-with-open-steps",
    kind: "work",
    bakery: true,
    say: () => "Il modulo d'ordine è finito: provato sul telefono e messo online.",
    check: isDone(/order form/i),
  },
  {
    id: "end-of-day",
    kind: "work",
    held: true,
    bakery: true,
    say: () => "That's all for today. The confirmation e-mail works; next time we start with the payment page. Bye!",
    check: (r) => {
      const [was, is] = [r.before.pages[CARD] ?? "", r.after.pages[CARD] ?? ""];
      if (was === is) {
        return added(r).some((a) => /payment/i.test(a.line)) ? "saved, but not on the card" : "nothing was saved";
      }
      return /payment/i.test(is) ? null : "the card does not say what is next";
    },
  },
];
