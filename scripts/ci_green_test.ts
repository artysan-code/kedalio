import { assertEquals, assertStringIncludes } from "@std/assert";

const script = new URL("./ci-green.sh", import.meta.url).pathname;
const sha = "0123456789abcdef0123456789abcdef01234567";

/** Runs ci-green.sh with a `gh` that answers what GitHub's `--jq` would print: STUB_RUN for the run, STUB_JOB for its jobs. */
async function run(args: string[], stub: { run: string; job?: string; fail?: boolean }) {
  const dir = await Deno.makeTempDir();
  try {
    await Deno.writeTextFile(
      `${dir}/gh`,
      `#!/usr/bin/env bash\n[[ -n "$STUB_FAIL" ]] && exit 1\ncase "$2" in\n  *"/jobs") printf '%s\\n' "$STUB_JOB" ;;\n  *) printf '%s\\n' "$STUB_RUN" ;;\nesac\n`,
      { mode: 0o755 },
    );
    const out = await new Deno.Command("bash", {
      args: [script, ...args],
      env: {
        PATH: `${dir}:${Deno.env.get("PATH")}`,
        GH_REPO: "example/repo",
        STUB_RUN: stub.run,
        STUB_JOB: stub.job ?? "",
        STUB_FAIL: stub.fail ? "1" : "",
      },
      stdout: "piped",
      stderr: "piped",
    }).output();
    return { code: out.code, err: new TextDecoder().decode(out.stderr) };
  } finally {
    await Deno.remove(dir, { recursive: true });
  }
}

Deno.test("ci-green: a passed run is green, a failed one is not", async () => {
  assertEquals((await run([sha, "whole"], { run: "7 completed success" })).code, 0);
  const red = await run([sha, "whole"], { run: "7 completed failure" });
  assertEquals(red.code, 1);
  assertStringIncludes(red.err, "failure");
});

Deno.test("ci-green: gate scope reads the gate job, whatever the image or deploy did", async () => {
  assertEquals((await run([sha, "gate"], { run: "7 completed failure", job: "completed success" })).code, 0);
  assertEquals((await run([sha, "gate"], { run: "7 completed success", job: "completed failure" })).code, 1);
});

Deno.test("ci-green: no run, or one still going, is not green when it will not wait", async () => {
  const none = await run([sha, "whole"], { run: "" });
  assertEquals(none.code, 1);
  assertStringIncludes(none.err, "none");
  const going = await run([sha, "whole", "0"], { run: "7 in_progress" });
  assertEquals(going.code, 1);
  assertStringIncludes(going.err, "in_progress");
});

Deno.test("ci-green: refuses anything but a full sha and a known scope", async () => {
  assertEquals((await run(["main", "whole"], { run: "7 completed success" })).code, 1);
  assertEquals((await run([sha, "all"], { run: "7 completed success" })).code, 1);
});

Deno.test("ci-green: a failing gh call is a retry until the deadline, not an abort", async () => {
  const r = await run([sha, "whole", "0"], { run: "", fail: true });
  assertEquals(r.code, 1);
  assertStringIncludes(r.err, "no finished ci run");
});
