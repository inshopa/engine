import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const cli = fileURLToPath(new URL("index.mjs", import.meta.url));
const old = "git.inshopa.ir/inshopa/engine:0.2.0";
const target = readFileSync(new URL("compose.yaml", import.meta.url), "utf8").match(
  /INSHOPA_ENGINE_IMAGE:-([^}]+)/,
)[1];

function project(t) {
  const root = mkdtempSync(join(tmpdir(), "create-inshopa-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const dir = join(root, "store");
  const env = { PATH: root + ":" + process.env.PATH, OLD: old };
  const exec = (cwd, arg, settings = {}) =>
    spawnSync(process.execPath, [cli, arg], {
      cwd,
      env: { ...env, ...settings },
      encoding: "utf8",
    });
  const result = exec(root, "store");
  assert.equal(result.status, 0, result.stderr);
  // Provide a fake local Compose CLI. Resolve both the staged and persisted pin.
  writeFileSync(
    join(root, "docker"),
    `#!/usr/bin/env node
const fs = require("node:fs");
const args = process.argv.slice(3);
const file = args[0] === "--env-file" ? args.splice(0, 2)[1] : ".env";
const pin = fs.existsSync(file) && fs.readFileSync(file, "utf8").match(/INSHOPA_ENGINE_IMAGE=["']?([^"'\\s]+)/);
const image = process.env.INSHOPA_ENGINE_IMAGE || pin?.[1] || process.env.OLD;
const stage = args[0] === "up" ? args.at(-1) : args[0];
fs.appendFileSync("calls", stage + " " + image + "\\n");
if (stage === process.env.FAIL) process.exit(1);
if (stage === "exec" && args.join(" ") !== "exec -T engine /engine release") process.exit(1);
if (stage === "exec" || stage === "run" && args.at(-1) === "release") {
 console.log(JSON.stringify({version:image.split(":").at(-1),compatibility:(stage==="exec" && process.env.MISMATCH ? "b":"a").repeat(64)}));
}
if (stage==="run" && args.at(-1)==="status" && process.env.BAD_DB) process.exit(1);
if (stage === "config") console.log(JSON.stringify({ services: {
  engine: {image, command: ["serve"], ports: [{target: 8080, host_ip: "127.0.0.1", published: "8080"}]},
  migrate: {image, command: ["migrate"]}, postgres: {}, storage: {}
}}));
if (stage === "ps") console.log("postgres db\\nstorage files\\nengine " + process.env.OLD);
`,
    { mode: 0o700 },
  );
  writeFileSync(join(root, "health.cjs"), "global.fetch = async () => ({ status: 204 });");
  return {
    dir,
    exec,
    run: (settings) =>
      exec(dir, "upgrade", { NODE_OPTIONS: "--require=" + join(root, "health.cjs"), ...settings }),
    read: (file) => readFileSync(join(dir, file), "utf8"),
    write: (file, value) => writeFileSync(join(dir, file), value),
  };
}

test("new projects get separate random management and storefront credentials", (t) => {
  const keys = new Set();
  for (const p of [project(t), project(t)]) {
    const { key, storefrontKey } = JSON.parse(p.read("engine.json")).shops.default;
    for (const secret of [key, storefrontKey]) {
      assert.ok(/^[a-f0-9]{64}$/.test(secret));
      keys.add(secret);
    }
  }
  assert.equal(keys.size, 4);
});

test("upgrades the existing store, preserving credentials and unrelated settings", (t) => {
  const p = project(t);
  const files = ["engine.json", "pg_password", "compose.yaml", "filer.toml"];
  const before = files.map(p.read);
  const env = '# comment\r\nENGINE_PORT=8080\r\nINSHOPA_ENGINE_IMAGE="' + old + '" # pin\r\n';
  p.write(".env", env);
  const result = p.run();
  assert.equal(result.status, 0, result.stderr);
  assert.deepEqual(files.map(p.read), before);
  assert.equal(p.read(".env"), env.replace(old, target));
  assert.deepEqual(
    p
      .read("calls")
      .trim()
      .split("\n")
      .filter((line) => !/^(config|ps) /.test(line)),
    [
      "pull " + target,
      "exec " + old,
      "run " + target,
      "run " + target,
      "stop " + target,
      "migrate " + target,
      "engine " + target,
    ],
  );
});

test("pull failure leaves .env absent and never stops the API", (t) => {
  const p = project(t);
  assert.notEqual(p.run({ FAIL: "pull" }).status, 0);
  assert.equal(existsSync(join(p.dir, ".env")), false);
  assert.doesNotMatch(p.read("calls"), /stop /);
});

test("migration failure blocks startup, retry keeps one pin", (t) => {
  const p = project(t);
  const failure = p.run({ FAIL: "migrate" });
  assert.notEqual(failure.status, 0);
  assert.match(failure.stderr, /migration/);
  assert.doesNotMatch(p.read("calls"), /^engine /m);
  assert.equal(p.run().status, 0);
  assert.equal(p.read(".env"), "INSHOPA_ENGINE_IMAGE=" + target + "\n");
});

test("healthy current version remains online", (t) => {
  const p = project(t);
  assert.equal(p.run({ OLD: target }).status, 0);
  assert.doesNotMatch(p.read("calls"), /^(pull|stop|migrate|engine) /m);
});

test("refuses a downgrade, duplicate pins, shell overrides and the wrong directory", (t) => {
  const p = project(t);
  assert.notEqual(p.run({ OLD: "git.inshopa.ir/inshopa/engine:9.0.0" }).status, 0);
  assert.notEqual(p.run({ INSHOPA_ENGINE_IMAGE: old }).status, 0);
  p.write(".env", ("INSHOPA_ENGINE_IMAGE=" + old + "\n").repeat(2));
  assert.notEqual(p.run().status, 0);
  assert.doesNotMatch(p.read("calls"), /^(pull|stop) /m);
  assert.notEqual(p.exec(join(p.dir, ".."), "upgrade").status, 0);
  assert.equal(existsSync(join(p.dir, "../upgrade")), false);
});

test("rejects incompatible history, unversioned binaries and changes needing manual setup before disruption", (t) => {
  for (const settings of [{ MISMATCH: "1" }, { FAIL: "exec" }, { BAD_DB: "1" }]) {
    const p = project(t);
    const original = "INSHOPA_ENGINE_IMAGE=" + old + "\n";
    p.write(".env", original);
    assert.notEqual(p.run(settings).status, 0);
    assert.equal(p.read(".env"), original);
    assert.doesNotMatch(p.read("calls"), /^(stop|migrate|engine) /m);
  }
});
