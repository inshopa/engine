#!/usr/bin/env node
import { mkdir, readFile, writeFile } from "node:fs/promises";
import { randomBytes } from "node:crypto";
import { join, resolve } from "node:path";
import { upgrade } from "./upgrade.mjs";

if (!process.argv[2] || process.argv.length !== 3) {
  console.error("Usage: create-inshopa <new-backend-directory> | upgrade");
  process.exit(1);
}
if (process.argv[2] === "upgrade") {
  try {
    await upgrade();
  } catch (error) {
    console.error(error.message);
    process.exitCode = 1;
  }
} else {
  await createProject();
}

async function createProject() {
  const dir = resolve(process.argv[2]);
  const key = () => randomBytes(32).toString("hex");
  const template = (name) => readFile(new URL(name, import.meta.url), "utf8");
  const config = JSON.parse(await template("engine.example.json"));
  config.shops.default.key = key();
  config.shops.default.storefrontKey = key();
  config.storage.accessKey = key().slice(0, 20);
  config.storage.secretKey = key();
  const compose = (await template("compose.yaml"))
    .replace("${ENGINE_UID:-10001}", String(process.getuid?.() || 10001))
    .replace("${ENGINE_GID:-10001}", String(process.getgid?.() || 10001));
  await mkdir(dir, { mode: 0o700 });
  const save = (file, data) => writeFile(join(dir, file), data, { flag: "wx", mode: 0o600 });
  await save(".gitignore", "/engine.json\n/pg_password\n");
  await save("pg_password", key() + "\n");
  await save("engine.json", JSON.stringify(config, null, 2) + "\n");
  await save("compose.yaml", compose);
  await save("filer.toml", await template("filer.toml"));
  console.log("Created backend in", dir);
  console.log("In the new directory, run docker compose pull, review engine.json, then run docker compose up -d.");
}
