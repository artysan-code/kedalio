import { assert, assertEquals, assertStringIncludes } from "@std/assert";

// deploy/upkeep/run.sh with a fake `claude` first on PATH: only the probe's failure message is under test.
const script = new URL("../deploy/upkeep/run.sh", import.meta.url).pathname;
const decoder = new TextDecoder();
const fakeToken = "sk-ant-oat01-AbCdEf_0123456789-xyz";

/** Runs the script with a fake claude whose body is `body` (shell); returns the exit code and stderr. */
async function probeFails(body: string): Promise<{ code: number; err: string }> {
  const dir = await Deno.makeTempDir({ prefix: "kedalio-upkeep-" });
  try {
    await Deno.writeTextFile(`${dir}/claude`, `#!/bin/sh\n${body}\n`, { mode: 0o755 });
    const out = await new Deno.Command("bash", {
      args: [script],
      clearEnv: true,
      env: {
        PATH: `${dir}:${Deno.env.get("PATH") ?? ""}`,
        KEDALIO_URL: "http://127.0.0.1:1",
        KEDALIO_UPKEEP_TOKEN: "kdl_testtoken",
      },
      stdout: "null",
      stderr: "piped",
    }).output();
    return { code: out.code, err: decoder.decode(out.stderr) };
  } finally {
    await Deno.remove(dir, { recursive: true });
  }
}

Deno.test("upkeep probe: the error result's text shows, the token does not", async () => {
  const event = JSON.stringify({ type: "result", is_error: true, result: `Invalid API key ${fakeToken}` });
  const { code, err } = await probeFails(`echo '${event}'`);
  assertEquals(code, 1);
  assertStringIncludes(err, "Invalid API key ***");
  assert(!err.includes("sk-ant"), err);
});

Deno.test("upkeep probe: stderr text is the reason when there is no result event", async () => {
  const { code, err } = await probeFails(`echo 'OAuth token has expired kdl_secret_value1' >&2; exit 1`);
  assertEquals(code, 1);
  assertStringIncludes(err, "OAuth token has expired ***");
  assert(!err.includes("kdl_"), err);
});

Deno.test("upkeep probe: a long hex run is masked and the reason stays on one line", async () => {
  const hex = "0123456789abcdef".repeat(4);
  const { err } = await probeFails(`echo "bad ${hex} ${"x ".repeat(200)}" >&2`);
  assert(!err.includes(hex), err);
  assertEquals(err.trimEnd().split("\n").length, 1);
  assert(err.length < 450, err);
});

Deno.test("upkeep probe: empty output says so", async () => {
  const { code, err } = await probeFails("exit 3");
  assertEquals(code, 1);
  assertStringIncludes(err, "no output (exit 3)");
});
