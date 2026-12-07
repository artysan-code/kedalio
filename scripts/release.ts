/**
 * release.ts — prepares a release: turns CHANGELOG.md's «## Unreleased» into «## X.Y.Z (today)», opens a fresh empty
 * Unreleased above it and sets the version of every plugin in .claude-plugin/marketplace.json (and of a plugin.json,
 * where one exists), and of server.json (its version and the image tag). It only edits files: committing, tagging and pushing are scripts/cut.ts's (docs/ci.md, Releases).
 *
 *   deno run --allow-read --allow-write scripts/release.ts X.Y.Z
 *
 * X.Y.Z is SemVer: X breaks users, Y is a scope decided beforehand, Z fixes only (docs/ci.md, Versions).
 * It must be greater than the last release in the changelog, and Unreleased needs an «In short:» line and an entry.
 * `release.ts --notes X.Y.Z` prints that version's release notes (release.yml).
 */

const VERSION = /^(\d+)\.(\d+)\.(\d+)$/;
const RELEASE_HEADING = /^## \[?(\d+\.\d+\.\d+)/m;

/** -1, 0 or 1 as `a` is lower than, equal to or greater than `b`; both are X.Y.Z. */
export function compareVersions(a: string, b: string): number {
  const x = a.split(".").map(Number);
  const y = b.split(".").map(Number);
  for (let i = 0; i < 3; i++) if (x[i] !== y[i]) return x[i] < y[i] ? -1 : 1;
  return 0;
}

/** The newest release heading's version (the first one, the changelog is newest first); undefined when none. */
export function lastRelease(changelog: string): string | undefined {
  return RELEASE_HEADING.exec(changelog)?.[1];
}

/** The changelog with Unreleased turned into the release `version` dated `date`, and a new empty Unreleased on top. */
export function prepareChangelog(changelog: string, version: string, date: string): string {
  if (!VERSION.test(version)) throw new Error(`${version} is not a version: write X.Y.Z, without a v`);
  const last = lastRelease(changelog);
  if (last !== undefined && compareVersions(version, last) <= 0) {
    throw new Error(`${version} is not greater than the last release, ${last}`);
  }
  const heading = /^## Unreleased[ \t]*\n/m.exec(changelog);
  if (!heading) throw new Error("CHANGELOG.md has no «## Unreleased» section");
  const rest = changelog.slice(heading.index + heading[0].length);
  const next = rest.search(/^## /m);
  const body = next === -1 ? rest : rest.slice(0, next);
  // a subheading or the In short line with no entry under it is not a change
  if (!body.split("\n").some((l) => /^\s*[-*] \S/.test(l))) {
    throw new Error("the Unreleased section is empty: nothing to release");
  }
  // the release notes and the site lead with it (docs/ci.md, Versions)
  if (!/^In short: \S/m.test(body)) {
    throw new Error("Unreleased has no «In short: …» line: write it above the subsections");
  }
  return changelog.slice(0, heading.index + heading[0].length) + `\n## ${version} (${date})\n` + rest;
}

/**
 * The release notes of `version`: its section of the changelog with «To update: re-run get.sh.» under the In short line
 * (the one way to update that every install has, docs/upgrade.md). Throws when the changelog has no such section.
 */
export function releaseNotes(changelog: string, version: string): string {
  const lines = changelog.split("\n");
  const start = lines.findIndex((l) => {
    const m = /^## \[?(\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?)/.exec(l);
    return m !== null && m[1] === version;
  });
  if (start === -1) throw new Error(`CHANGELOG.md has no «## ${version}» section`);
  let end = lines.findIndex((l, i) => i > start && l.startsWith("## "));
  if (end === -1) end = lines.length;
  const section = lines.slice(start + 1, end);
  while (section.length > 0 && section[0].trim() === "") section.shift();
  const short = section.findIndex((l) => l.startsWith("In short:"));
  if (short === 0) section.splice(1, 0, "", "To update: re-run get.sh.");
  return section.join("\n").replace(/\s+$/, "") + "\n";
}

/** The JSON text with every "version" value set to `version`, the formatting untouched. */
export function setPluginVersions(json: string, version: string): string {
  const field = /("version"\s*:\s*")[^"]*(")/g;
  if (!field.test(json)) throw new Error("the file has no version to set");
  field.lastIndex = 0;
  return json.replace(field, `$1${version}$2`);
}

/**
 * server.json with its top-level "version" and the tag of every package "identifier" (image:X.Y.Z) set to `version`,
 * the formatting untouched; the MCP registry refuses a release whose image tag does not exist.
 */
export function setServerVersions(json: string, version: string): string {
  const top = /^( {2}"version"\s*:\s*")[^"]*(")/m;
  if (!top.test(json)) throw new Error("server.json has no top-level version to set");
  const image = /("identifier"\s*:\s*"[^"]*:)[^":]*(")/g;
  if (!image.test(json)) throw new Error("server.json has no package identifier with an image tag to set");
  image.lastIndex = 0;
  return json.replace(top, `$1${version}$2`).replace(image, `$1${version}$2`);
}

/** The date as YYYY-MM-DD in the local calendar: the owner's day, not UTC's. */
export function localDate(d: Date): string {
  const two = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`;
}

async function exists(path: string): Promise<boolean> {
  try {
    await Deno.stat(path);
    return true;
  } catch (e) {
    if (e instanceof Deno.errors.NotFound) return false;
    throw e;
  }
}

/** Every file a release edits, as path -> new text, computed without writing. */
export async function prepareEdits(root: string, version: string, today: string): Promise<Map<string, string>> {
  const edits = new Map<string, string>();
  edits.set(`${root}CHANGELOG.md`, prepareChangelog(await Deno.readTextFile(`${root}CHANGELOG.md`), version, today));
  const plugins = [
    ".claude-plugin/marketplace.json",
    ".claude-plugin/plugin.json",
    "plugin/.claude-plugin/plugin.json",
  ];
  for (const file of plugins) {
    if (await exists(root + file)) {
      edits.set(root + file, setPluginVersions(await Deno.readTextFile(root + file), version));
    }
  }
  if (await exists(`${root}server.json`)) {
    edits.set(`${root}server.json`, setServerVersions(await Deno.readTextFile(`${root}server.json`), version));
  }
  return edits;
}

if (import.meta.main) {
  const notes = Deno.args[0] === "--notes";
  const version = Deno.args[notes ? 1 : 0] ?? "";
  try {
    const root = new URL("..", import.meta.url).pathname;
    if (notes) {
      // for release.yml: the tag's notes on stdout
      console.log(releaseNotes(await Deno.readTextFile(`${root}CHANGELOG.md`), version).trimEnd());
      Deno.exit(0);
    }
    const today = localDate(new Date());
    // all computed before the first write, so a refusal leaves every file as it was
    const edits = await prepareEdits(root, version, today);
    for (const [file, text] of edits) await Deno.writeTextFile(file, text);
    console.log(
      `Prepared ${version} (${today}): CHANGELOG.md, server.json and the plugin versions are edited, nothing is committed.
scripts/cut.ts does this and the rest in one command (docs/ci.md, Releases).`,
    );
  } catch (e) {
    console.error(`release: ${e instanceof Error ? e.message : e}`);
    Deno.exit(1);
  }
}
