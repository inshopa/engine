import { spawnSync } from "node:child_process";
import { lstat, readFile, rename, unlink, writeFile } from "node:fs/promises";
import { randomUUID } from "node:crypto";
import { setTimeout as sleep } from "node:timers/promises";

const pin = "INSHOPA_ENGINE_IMAGE";
const imagePattern = /^git\.inshopa\.ir\/inshopa\/engine:(\d+)\.(\d+)\.(\d+)$/;

function version(image) {
  const match = imagePattern.exec(image);
  if (!match) throw new Error("فقط ایمیج رسمی Engine با نسخهٔ عددی پشتیبانی می‌شود.");
  return match.slice(1).map(Number);
}

function compose(args, { capture = false, image } = {}) {
  const result = spawnSync("docker", ["compose", ...args], {
    env: image ? { ...process.env, [pin]: image } : process.env,
    stdio: ["ignore", capture ? "pipe" : "inherit", "inherit"],
    encoding: "utf8",
  });
  if (result.error) throw result.error;
  if (result.status !== 0) throw new Error(`اجرای docker compose ${args[0]} ناموفق بود.`);
  return result.stdout;
}

async function envUpdate(target) {
  let text = "";
  try {
    if (!(await lstat(".env")).isFile()) throw new Error("فایل .env باید یک فایل معمولی باشد.");
    text = await readFile(".env", "utf8");
  } catch (error) {
    if (error.code !== "ENOENT") throw error;
  }
  const lines = text.split("\n");
  const pins = lines.filter((line) => /^\s*(?:export\s+)?INSHOPA_ENGINE_IMAGE\s*=/.test(line));
  if (pins.length > 1) throw new Error("در .env فقط یک INSHOPA_ENGINE_IMAGE تعریف کن.");
  const newline = text.includes("\r\n") ? "\r\n" : "\n";
  if (!pins.length)
    return text + (text && !text.endsWith("\n") ? newline : "") + pin + "=" + target + newline;
  const match = pins[0].match(
    /^(\s*(?:export\s+)?INSHOPA_ENGINE_IMAGE\s*=\s*)(["']?)([^"'\s#]+)\2(\s*(?:#.*)?\r?)$/,
  );
  if (!match) throw new Error("مقدار INSHOPA_ENGINE_IMAGE را به‌صورت مستقیم در .env بنویس.");
  version(match[3]);
  const [, prefix, quote, , suffix] = match;
  lines[lines.indexOf(pins[0])] = prefix + quote + target + quote + suffix;
  return lines.join("\n");
}

function config(envFile) {
  const args = envFile ? ["--env-file", envFile] : [];
  const { services } = JSON.parse(compose([...args, "config", "--format", "json"], { capture: true }));
  const { engine, migrate, postgres, storage } = services;
  if (
    !postgres ||
    !storage ||
    engine?.command?.join(" ") !== "serve" ||
    migrate?.command?.join(" ") !== "migrate" ||
    engine.image !== migrate.image
  ) {
    throw new Error("تنظیمات پروژه با قالب رسمی Engine سازگار نیست.");
  }
  const port = engine.ports?.find((p) => p.target === 8080 && p.host_ip === "127.0.0.1")?.published;
  if (!/^\d+$/.test(port)) throw new Error("پورت محلی Engine در Compose پیدا نشد.");
  return { image: engine.image, port };
}

async function ready(port) {
  for (let attempt = 0; attempt < 60; attempt++) {
    try {
      const response = await fetch(`http://127.0.0.1:${port}/health`, {
        redirect: "error",
        signal: AbortSignal.timeout(1500),
      });
      if (response.status === 204) return true;
    } catch {
      /* The API may still be starting. */
    }
    await sleep(1000);
  }
  return false;
}

export async function upgrade() {
  for (const file of ["compose.yaml", "engine.json", "pg_password", "filer.toml"]) {
    if (!(await lstat(file).catch(() => null))?.isFile()) {
      throw new Error(`فایل ${file} پیدا نشد. دستور را در پوشهٔ نصب فعلی Engine اجرا کن.`);
    }
  }
  if (process.env[pin] !== undefined || process.env.COMPOSE_ENV_FILES) {
    throw new Error(
      "ابتدا INSHOPA_ENGINE_IMAGE و COMPOSE_ENV_FILES را از محیط شل خارج کن تا .env پروژه اعمال شود.",
    );
  }
  // The installer can receive fixes independently of the bundled Engine.
  const template = await readFile(new URL("compose.yaml", import.meta.url), "utf8");
  const target = template.match(/\$\{INSHOPA_ENGINE_IMAGE:-([^}]+)\}/)?.[1];
  const next = version(target);
  const current = config();
  const running = compose(["ps", "--format", "{{.Service}} {{.Image}}", "engine", "postgres", "storage"], {
    capture: true,
  });
  const services = new Map(
    running
      .trim()
      .split("\n")
      .map((line) => line.split(" ")),
  );
  if (!services.has("postgres") || !services.has("storage")) {
    throw new Error("پایگاه داده و فضای ذخیره‌سازی همین پروژه باید در حال اجرا باشند.");
  }
  for (const image of [current.image, services.get("engine")].filter(Boolean)) {
    const difference = version(image)
      .map((part, i) => part - next[i])
      .find((n) => n !== 0);
    if (difference > 0) throw new Error("نسخهٔ فعلی جدیدتر است. ارتقای معکوس مجاز نیست.");
  }
  if (current.image === target && services.get("engine") === target && (await ready(current.port))) {
    console.log(`Engine از قبل به‌روز است. ${target}`);
    return;
  }
  const content = await envUpdate(target);
  const tmp = ".env." + randomUUID();
  await writeFile(tmp, content, { flag: "wx", mode: 0o600 });
  let selected;
  try {
    selected = config(tmp);
    if (selected.image !== target)
      throw new Error("فایل Compose باید نسخهٔ هر دو سرویس را از INSHOPA_ENGINE_IMAGE بخواند.");
    console.log(`دریافت ${target}`);
    compose(["pull", "engine", "migrate"], { image: target });
    // Check the actual running binary and the pulled image while the
    // old service and its .env are still intact. Old binaries fail closed.
    try {
      const probe = (image, running) => {
        const args = running
          ? ["exec", "-T", "engine", "/engine", "release"]
          : ["run", "--rm", "--no-deps", "-T", "migrate", "release"];
        const info = JSON.parse(compose(args, { image, capture: true }));
        if (info.version !== image.split(":").at(-1) || !/^[a-f0-9]{64}$/.test(info.compatibility))
          throw new Error();
        return info.compatibility;
      };
      const previous = services.get("engine") || current.image;
      if (probe(previous, services.has("engine")) !== probe(target, false)) throw new Error();
      compose(["run", "--rm", "--no-deps", "-T", "migrate", "migrate", "status"], { image: target });
    } catch {
      throw new Error(
        "سازگاری نسخه و پایگاه داده تأیید نشد. سرویس متوقف نشده و فایل .env تغییر نکرده است. راهنمای ارتقای دستی را بررسی کنید.",
      );
    }
    if ((await envUpdate(target)) !== content)
      throw new Error("فایل .env هنگام دریافت ایمیج تغییر کرد. دوباره اجرا کن.");
    await rename(tmp, ".env");
  } catch (error) {
    await unlink(tmp);
    throw error;
  }
  if (config().image !== target)
    throw new Error("نسخهٔ انتخاب‌شده در .env اعمال نشد. تنظیمات Compose را بررسی کن.");
  console.log("توقف موقت Engine و اجرای تغییرات پایگاه داده…");
  compose(["stop", "engine"]);
  try {
    compose(["up", "--no-deps", "--force-recreate", "--exit-code-from", "migrate", "migrate"]);
  } catch (error) {
    throw new Error(
      "اجرای migration ناموفق بود. Engine متوقف است. خطا را بررسی کن و دوباره upgrade را اجرا کن.",
      {
        cause: error,
      },
    );
  }
  compose(["up", "-d", "--no-deps", "engine"]);
  if (!(await ready(selected.port))) {
    throw new Error("سلامت Engine تأیید نشد. خروجی docker compose logs engine را بررسی کن.");
  }
  console.log(`ارتقای Engine و بررسی سلامت موفق بود. ${target}`);
}
