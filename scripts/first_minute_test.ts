import { heard, parseOptions } from "./first-minute.ts";

function equal(got: unknown, want: unknown) {
  const [g, w] = [JSON.stringify(got), JSON.stringify(want)];
  if (g !== w) throw new Error(`got ${g}, want ${w}`);
}

Deno.test("parseOptions reads the core, the models and the times", () => {
  equal(parseOptions(["--core", "c"]), { core: "c", models: ["haiku", "sonnet"], times: 1 });
  equal(parseOptions(["--core", "c", "--models", "opus", "--times", "3"]), { core: "c", models: ["opus"], times: 3 });
  for (const bad of [[], ["--core"], ["--core", "c", "--times", "0"], ["--core", "c", "--what", "x"]]) {
    let failed = false;
    try {
      parseOptions(bad);
    } catch {
      failed = true;
    }
    equal([bad, failed], [bad, true]);
  }
});

Deno.test("heard looks at the pages and at what waits", () => {
  equal(heard({ pages: [{ body: "# About me\n\nPrefers Short answers." }] }, "short"), true);
  equal(heard({ pages: [], waiting: [{ text: "allergica alle noci" }] }, "noci"), true);
  equal(heard({ pages: [{ body: "something else" }] }, "noci"), false);
  equal(heard({}, "noci"), false);
});
