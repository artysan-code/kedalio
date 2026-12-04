import { assert, assertEquals, assertStringIncludes } from "@std/assert";

// deploy/upkeep/run.sh with a fake `claude` first on PATH and a stand-in core (real node, as in the image, calls it):
// the core check and the probe's failure message are under test.
const script = new URL("../deploy/upkeep/run.sh", import.meta.url).pathname;
const decoder = new TextDecoder();
const fakeToken = "sk-ant-oat01-AbCdEf_0123456789-xyz";
const upkeepToken = "kdl_testtoken";

/**
 * Runs the script with a fake claude whose body is `body` (shell) against a core that answers `core` (an HTTP status,
 * or "down" for nothing listening); returns the exit code, stderr, whether claude ran and the Authorization the core saw.
 */
async function probeFails(
  body: string,
  core: number | "down" = 200,
): Promise<{ code: number; err: string; claudeRan: boolean; auth: string | null }> {
  const dir = await Deno.makeTempDir({ prefix: "kedalio-upkeep-" });
  let auth: string | null = null;
  let server: Deno.HttpServer<Deno.NetAddr> | null = Deno.serve(
    { hostname: "127.0.0.1", port: 0, onListen() {} },
    (req) => {
      auth = req.headers.get("authorization");
      return new Response("{}", { status: core === "down" ? 500 : core });
    },
  );
  const port = server.addr.port;
  if (core === "down") {
    // a port that was just free: nothing listens there now
    await server.shutdown();
    server = null;
  }
  try {
    await Deno.writeTextFile(`${dir}/claude`, `#!/bin/sh\ntouch "${dir}/ran"\n${body}\n`, { mode: 0o755 });
    const out = await new Deno.Command("bash", {
      args: [script],
      clearEnv: true,
      env: {
        PATH: `${dir}:${Deno.env.get("PATH") ?? ""}`,
        KEDALIO_URL: `http://127.0.0.1:${port}/`,
        KEDALIO_UPKEEP_TOKEN: upkeepToken,
      },
      stdout: "null",
      stderr: "piped",
    }).output();
    const claudeRan = await Deno.stat(`${dir}/ran`).then(() => true, () => false);
    return { code: out.code, err: decoder.decode(out.stderr), claudeRan, auth };
  } finally {
    await server?.shutdown();
    await Deno.remove(dir, { recursive: true });
  }
}

// A wrong token left the runs without the core's tools; the model said the worklist was empty and the night read as a
// success. The check stops before any run, and before the probe spends any of the subscription.
Deno.test("upkeep: a core that refuses the token stops the night before claude runs", async () => {
  const { code, err, claudeRan, auth } = await probeFails("exit 0", 401);
  assertEquals(code, 1);
  assertStringIncludes(err, "cannot reach the core");
  assertStringIncludes(err, "HTTP 401");
  assert(!claudeRan, "claude ran");
  assertEquals(auth, `Bearer ${upkeepToken}`);
  assert(!err.includes(upkeepToken), err);
});

Deno.test("upkeep: a core that is down stops the night before claude runs", async () => {
  const { code, err, claudeRan } = await probeFails("exit 0", "down");
  assertEquals(code, 1);
  assertStringIncludes(err, "ECONNREFUSED");
  assert(!claudeRan, "claude ran");
});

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

// A limit documented as an .env setting only reaches run.sh when the service passes it on: every UPKEEP_* the script
// reads must be in the `upkeep` service's environment, in compose.yaml and in the Coolify file.
Deno.test("upkeep: every UPKEEP_* variable run.sh reads is passed by the compose files", async () => {
  const read = (await Deno.readTextFile(script)).match(/\$\{(UPKEEP_[A-Z0-9_]+)[:}-]/g) ?? [];
  const names = [...new Set(read.map((m) => m.slice(2).replace(/[:}-]$/, "")))];
  assert(names.length >= 6, `found only ${names.join(", ")}`);
  for (const file of ["../compose.yaml", "../deploy/coolify/core.yaml"]) {
    const yaml = await Deno.readTextFile(new URL(file, import.meta.url).pathname);
    const service = yaml.split(/^ {2}upkeep:\n/m)[1]?.split(/^\S/m)[0] ?? "";
    for (const name of names) {
      assert(new RegExp(`^\\s*- ${name}=`, "m").test(service), `${file}: service upkeep does not pass ${name}`);
    }
  }
});
