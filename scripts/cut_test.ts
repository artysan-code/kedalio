import { assertEquals, assertRejects, assertStringIncludes } from "@std/assert";
import { cut, type Deps, nextPatch, plan, repoFromUrl, runIdFor } from "./cut.ts";

Deno.test("nextPatch: X.Y.(Z+1)", () => {
  assertEquals(nextPatch("1.5.0"), "1.5.1");
  assertEquals(nextPatch("1.5.9"), "1.5.10");
});
import { prepareChangelog } from "./release.ts";

const sha = "0123456789abcdef0123456789abcdef01234567";
const changelog = `# Changelog

## Unreleased

In short: a thing is fixed.

### Fixed

- A thing.

## 1.0.0 (2026-11-24)

In short: the first release.
`;

interface Stub {
  branch?: string;
  dirty?: boolean;
  remote?: string;
  tagExists?: boolean;
  ciGreen?: boolean;
  runs?: Record<string, string>; // workflow -> json of `gh run list`
  watchCode?: number;
  changelog?: string;
}

/** A cut() whose git and gh are stubbed; `calls` records every command the script ran, `lines` what it printed. */
function setup(s: Stub = {}) {
  const calls: string[] = [];
  const lines: string[] = [];
  const written: string[] = [];
  const deps: Deps = {
    sh: (cmd, args) => {
      const line = [cmd, ...args].join(" ");
      calls.push(line);
      const ok = (out = "") => Promise.resolve({ code: 0, out });
      if (line === "git rev-parse --abbrev-ref HEAD") return ok(s.branch ?? "development");
      if (line === "git status --porcelain") return ok(s.dirty ? " M x" : "");
      if (line === "git rev-parse HEAD") return ok(sha);
      if (line === "git rev-parse origin/development") return ok(s.remote ?? sha);
      if (line === "git remote get-url origin") return ok("git@github.com:example/kedalio.git"); // personal-ok: the ssh form of a remote
      if (line.startsWith("git rev-parse -q --verify")) return Promise.resolve({ code: s.tagExists ? 0 : 1, out: "" });
      if (line.includes("ci-green.sh")) return Promise.resolve({ code: s.ciGreen === false ? 1 : 0, out: "" });
      if (line.startsWith("git rev-parse v")) return ok("fedcba9876543210fedcba9876543210fedcba98");
      if (line.startsWith("gh run list")) {
        const wf = args[args.indexOf("--workflow") + 1];
        return ok(
          s.runs?.[wf] ??
            `[{"databaseId":${wf === "release.yml" ? 11 : 22},"headSha":"fedcba9876543210fedcba9876543210fedcba98"}]`,
        );
      }
      if (line.startsWith("gh run watch")) return Promise.resolve({ code: s.watchCode ?? 0, out: "" });
      return ok();
    },
    log: (l) => lines.push(l),
    sleep: () => Promise.resolve(),
    prepare: (v) =>
      Promise.resolve(new Map([["/r/CHANGELOG.md", prepareChangelog(s.changelog ?? changelog, v, "2026-12-01")]])),
    write: (p) => {
      written.push(p);
      return Promise.resolve();
    },
    findPauseMs: 0,
  };
  return { deps, calls, lines, written };
}

const mutating = /^git (commit|tag|push)|^gh run watch/;

Deno.test("repoFromUrl: ssh and https remotes", () => {
  assertEquals(repoFromUrl("git@github.com:example/kedalio.git\n"), "example/kedalio"); // personal-ok
  assertEquals(repoFromUrl("https://github.com/example/kedalio"), "example/kedalio");
  assertEquals(repoFromUrl("https://github.com/example/kedalio.git"), "example/kedalio");
});

Deno.test("runIdFor: the run of that commit, not another tag's", () => {
  const json = `[{"databaseId":5,"headSha":"aaa"},{"databaseId":4,"headSha":"bbb"}]`;
  assertEquals(runIdFor(json, "bbb"), 4);
  assertEquals(runIdFor(json, "ccc"), undefined);
  assertEquals(runIdFor("", "ccc"), undefined);
});

Deno.test("plan: the order ends with release moving after both runs", () => {
  const p = plan("1.5.0");
  assertStringIncludes(p[3], "git push --atomic origin development v1.5.0");
  assertEquals(p.at(-1), "git push origin v1.5.0^{commit}:refs/heads/release");
  assertStringIncludes(p[4], "release.yml");
  assertStringIncludes(p[5], "image.yml");
});

Deno.test("dry run: every check, the notes and the plan; nothing written, committed or pushed", async () => {
  const t = setup();
  await cut("1.1.0", true, t.deps);
  assertEquals(t.calls.filter((c) => mutating.test(c)), []);
  assertEquals(t.written, []);
  const text = t.lines.join("\n");
  assertStringIncludes(text, "In short: a thing is fixed.\n\nTo update: re-run get.sh.");
  assertStringIncludes(text, "git push --atomic origin development v1.1.0");
  assertEquals(t.calls.some((c) => c.includes("ci-green.sh") && c.includes(`${sha} whole`)), true);
});

Deno.test("refuses: another branch, a dirty tree, a HEAD that is not origin's, a tag that exists, a red ci", async () => {
  await assertRejects(() => cut("1.1.0", true, setup({ branch: "feat/x" }).deps), Error, "development");
  await assertRejects(() => cut("1.1.0", true, setup({ dirty: true }).deps), Error, "not clean");
  await assertRejects(() => cut("1.1.0", true, setup({ remote: "f".repeat(40) }).deps), Error, "origin/development");
  await assertRejects(() => cut("1.1.0", true, setup({ tagExists: true }).deps), Error, "already exists");
  await assertRejects(() => cut("1.1.0", true, setup({ ciGreen: false }).deps), Error, "not green");
});

Deno.test("refuses a version that is not greater, not X.Y.Z, or an Unreleased without In short", async () => {
  await assertRejects(() => cut("1.0.0", true, setup().deps), Error, "not greater");
  await assertRejects(() => cut("v1.1.0", true, setup().deps), Error, "X.Y.Z");
  const bare = changelog.replace("In short: a thing is fixed.\n\n", "");
  await assertRejects(() => cut("1.1.0", true, setup({ changelog: bare }).deps), Error, "In short");
});

Deno.test("a release: commit, tag, one atomic push, both runs watched, and only then release", async () => {
  const t = setup();
  await cut("1.1.0", false, t.deps);
  assertEquals(t.written, ["/r/CHANGELOG.md"]);
  assertEquals(t.calls.filter((c) => mutating.test(c)).map((c) => c.replace(/ --repo \S+/, "")), [
    "git commit -am chore(release): 1.1.0",
    "git tag v1.1.0",
    "git push --atomic origin development v1.1.0",
    "gh run watch 11 --exit-status --interval 30",
    "gh run watch 22 --exit-status --interval 30",
    "git push origin v1.1.0^{commit}:refs/heads/release",
  ]);
});

Deno.test("a red run on the tag leaves release where it is", async () => {
  const t = setup({ watchCode: 1 });
  await assertRejects(() => cut("1.1.0", false, t.deps), Error, "ARE pushed");
  assertEquals(t.calls.some((c) => c.endsWith("refs/heads/release")), false);
});

Deno.test("no run to be found after the retries stops before moving release", async () => {
  const t = setup({ runs: { "release.yml": "[]" } });
  await assertRejects(() => cut("1.1.0", false, t.deps), Error, "no release.yml run");
  assertEquals(t.calls.filter((c) => c.startsWith("gh run list")).length, 8);
  assertEquals(t.calls.some((c) => c.endsWith("refs/heads/release")), false);
});
