/**
 * cut.ts — the release, in one command run by the owner from a clean checkout of `development` (docs/ci.md, Releases):
 *
 *   deno run -A scripts/cut.ts X.Y.Z [--dry-run]
 *
 * It checks that this is `development`, clean and equal to origin/development, that the commit's `ci` run is green and
 * that the tag is free; runs scripts/release.ts (the changelog, the versions), commits `chore(release): X.Y.Z` (the hooks
 * run), tags it (lightweight, as every tag here is), pushes the commit and the tag atomically, waits for release.yml and
 * image.yml on the tag, and only then fast-forwards `release`. --dry-run does every check and the release.ts edits in
 * memory, prints the notes and the commands, and changes and pushes nothing. Only the owner's go starts it.
 */
import { localDate, prepareEdits, releaseNotes } from "./release.ts";

export interface Result {
  code: number;
  out: string;
}
/** Runs a program and returns its exit code and stdout; stderr goes to the terminal. */
export type Sh = (cmd: string, args: string[]) => Promise<Result>;

export interface Deps {
  sh: Sh;
  log: (line: string) => void;
  sleep: (ms: number) => Promise<void>;
  /** The files a release edits, computed and not written (release.ts). */
  prepare: (version: string) => Promise<Map<string, string>>;
  write: (path: string, text: string) => Promise<void>;
  /** Pause between looks for a workflow run that has not appeared yet. */
  findPauseMs?: number;
}

/** `owner/name` of a GitHub remote URL (ssh or https), for ci-green.sh's GH_REPO. */
export function repoFromUrl(url: string): string {
  const m = /github\.com[:/]([^/\s]+\/[^/\s]+?)(?:\.git)?\/?$/.exec(url.trim());
  if (!m) throw new Error(`origin (${url.trim()}) is not a GitHub remote`);
  return m[1];
}

/** The id of the run of `gh run list --json databaseId,headSha` whose commit is `sha`, newest first; undefined if none. */
export function runIdFor(json: string, sha: string): number | undefined {
  const runs = JSON.parse(json || "[]") as { databaseId: number; headSha: string }[];
  return runs.find((r) => r.headSha === sha)?.databaseId;
}

/** X.Y.(Z+1) of an X.Y.Z version. */
export function nextPatch(version: string): string {
  const [x, y, z] = version.split(".");
  return `${x}.${y}.${Number(z) + 1}`;
}

/** The commands a release runs after the checks, in order; the strings are what a human would type. */
export function plan(version: string): string[] {
  return [
    `deno run --allow-read --allow-write scripts/release.ts ${version}`,
    `git commit -am "chore(release): ${version}"`,
    `git tag v${version}`,
    `git push --atomic origin development v${version}`,
    `gh run watch <release.yml run of v${version}> --exit-status --interval 30`,
    `gh run watch <image.yml run of v${version}> --exit-status --interval 30`,
    `git push origin v${version}^{commit}:refs/heads/release`,
  ];
}

export async function cut(version: string, dryRun: boolean, d: Deps): Promise<void> {
  const out = async (cmd: string, args: string[], what: string): Promise<string> => {
    const r = await d.sh(cmd, args);
    if (r.code !== 0) throw new Error(`${what} failed: ${cmd} ${args.join(" ")} exited ${r.code}`);
    return r.out.trim();
  };
  const tag = `v${version}`;
  if (!/^\d+\.\d+\.\d+$/.test(version)) throw new Error(`${version} is not a version: write X.Y.Z, without a v`);

  const branch = await out("git", ["rev-parse", "--abbrev-ref", "HEAD"], "reading the branch");
  if (branch !== "development") throw new Error(`on ${branch}: a release is cut from development`);
  if ((await out("git", ["status", "--porcelain"], "reading the tree")) !== "") {
    throw new Error("the working tree is not clean: commit or stash first");
  }
  await out("git", ["fetch", "origin", "development", "--tags"], "fetching origin");
  const head = await out("git", ["rev-parse", "HEAD"], "reading HEAD");
  const remote = await out("git", ["rev-parse", "origin/development"], "reading origin/development");
  if (head !== remote) {
    throw new Error(`HEAD ${head.slice(0, 7)} is not origin/development ${remote.slice(0, 7)}: push or pull first`);
  }
  const repo = repoFromUrl(await out("git", ["remote", "get-url", "origin"], "reading origin"));
  // the tag must be free, here and on origin (the fetch above brought the remote tags)
  if ((await d.sh("git", ["rev-parse", "-q", "--verify", `refs/tags/${tag}`])).code === 0) {
    throw new Error(`the tag ${tag} already exists`);
  }
  // the green run of the commit being released: ci-green.sh reads the run, the tag's own gate is release.yml's check
  const green = await d.sh("env", [`GH_REPO=${repo}`, "bash", "scripts/ci-green.sh", head, "whole"]);
  if (green.code !== 0) {
    throw new Error(`the ci run of ${head.slice(0, 7)} is not green (see above): wait for it or fix it`);
  }
  d.log(`checks passed: development at ${head.slice(0, 7)}, clean, its ci run green, ${tag} free`);

  const edits = await d.prepare(version); // throws on a version not greater, an empty Unreleased, no «In short:» line
  const changelog = edits.get([...edits.keys()].find((k) => k.endsWith("CHANGELOG.md"))!)!;
  const notes = releaseNotes(changelog, version);
  d.log(`\nrelease notes of ${tag}:\n${notes}`);

  if (dryRun) {
    d.log(`dry run: ${[...edits.keys()].length} files would be edited; nothing is changed or pushed. It would run:`);
    for (const line of plan(version)) d.log(`  ${line}`);
    return;
  }

  for (const [file, text] of edits) await d.write(file, text);
  await out(
    "git",
    ["commit", "-am", `chore(release): ${version}`],
    "the release commit (the hooks refused it? the edits stay in the tree)",
  );
  await out("git", ["tag", tag], "tagging");
  const sha = await out("git", ["rev-parse", `${tag}^{commit}`], "reading the tag");
  try {
    await out("git", ["push", "--atomic", "origin", "development", tag], "the push");
  } catch (e) {
    throw new Error(
      `${
        e instanceof Error ? e.message : e
      }\nnothing reached origin (the push is atomic); the commit and ${tag} are local. ` +
        `To start over: git tag -d ${tag} && git reset --hard origin/development`,
    );
  }
  d.log(`pushed ${sha.slice(0, 7)} and ${tag}; waiting for release.yml and image.yml`);

  for (const workflow of ["release.yml", "image.yml"]) {
    let id: number | undefined;
    // one list call per try, with a pause: the run takes a few seconds to appear
    for (let i = 0; i < 8 && id === undefined; i++) {
      if (i > 0) await d.sleep(d.findPauseMs ?? 15000);
      const list = await d.sh("gh", [
        "run",
        "list",
        "--repo",
        repo,
        "--workflow",
        workflow,
        "--branch",
        tag,
        "--limit",
        "5",
        "--json",
        "databaseId,headSha",
      ]);
      if (list.code === 0) id = runIdFor(list.out, sha);
    }
    if (id === undefined) {
      throw new Error(`no ${workflow} run of ${tag} found: look at GitHub, then fast-forward release by hand`);
    }
    const watch = await d.sh("gh", ["run", "watch", String(id), "--repo", repo, "--exit-status", "--interval", "30"]);
    if (watch.code !== 0) {
      throw new Error(
        `${workflow} run ${id} of ${tag} did not end green. The commit and ${tag} ARE pushed; release was not moved. ` +
          `Check the run on GitHub: a watch failure can be a network error (then re-run: gh run watch ${id} --exit-status). ` +
          `If the run is red: fix forward on development and cut the next version (${
            nextPatch(version)
          }), or delete the GitHub release ` +
          `and the tag ${tag} by hand (the owner's call).`,
      );
    }
    d.log(`${workflow} run ${id} green`);
  }
  await out("git", ["push", "origin", `${tag}^{commit}:refs/heads/release`], "moving release");
  d.log(`released ${version}: ${tag} and release are at ${sha.slice(0, 7)}`);
}

if (import.meta.main) {
  const dryRun = Deno.args.includes("--dry-run");
  const version = Deno.args.find((a) => !a.startsWith("--")) ?? "";
  const root = new URL("..", import.meta.url).pathname;
  const sh: Sh = async (cmd, args) => {
    const r = await new Deno.Command(cmd, { args, cwd: root, stdout: "piped", stderr: "inherit" }).output();
    return { code: r.code, out: new TextDecoder().decode(r.stdout) };
  };
  try {
    await cut(version, dryRun, {
      sh,
      log: (l) => console.log(l),
      sleep: (ms) => new Promise((r) => setTimeout(r, ms)),
      prepare: (v) => prepareEdits(root, v, localDate(new Date())),
      write: (p, t) => Deno.writeTextFile(p, t),
    });
  } catch (e) {
    console.error(`cut: ${e instanceof Error ? e.message : e}`);
    Deno.exit(1);
  }
}
