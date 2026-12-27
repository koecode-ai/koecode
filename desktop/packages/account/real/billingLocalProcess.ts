/*
 * One loopback simulator per test suite or screenshot.
 * Node only, with no import of the app's sources, so that the screenshot runner (plain Node) takes it too.
 */
import { type ChildProcess, execFileSync, spawn } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";

const DESKTOP = resolve(import.meta.dirname, "../../..");
const DAEMON = resolve(DESKTOP, "../engine");

function buildDir(): string {
  return process.env["KOECODE_BUILD_DIR"] ?? join(DESKTOP, "build");
}

let built: string | null = null;

/** The binary, built once per run. */
function binary(): string {
  if (built !== null) return built;
  const out = join(buildDir(), "appsim", "appsim");
  execFileSync("go", ["build", "-o", out, "./tools/appsim"], { cwd: DAEMON, stdio: "inherit" });
  built = out;
  return out;
}

export interface BillingLocal {
  readonly baseUrl: string;
  readonly audience: string;
  readonly keys: readonly string[];
  /** A call to one of its /_local/ endpoints; throws unless it answers 2xx. */
  control<T = Record<string, unknown>>(path: string, body: Record<string, unknown>): Promise<T>;
  /** The code of the last e-mail to `email`. */
  lastCode(email: string): Promise<string>;
  /** An account with a subscription bought on the web: its id. */
  buy(email: string, plan?: "monthly" | "yearly"): Promise<string>;
  stop(): Promise<void>;
}

export async function startBillingLocal(): Promise<BillingLocal> {
  const dir = mkdtempSync(join(tmpdir(), "koe-billing-"));
  const ready = join(dir, "billing.json");
  const child: ChildProcess = spawn(binary(), ["-ready", ready], { cwd: DAEMON, stdio: ["ignore", "ignore", "pipe"] });
  // Its log stays out of the run's output; its last lines say why when it does not start.
  let log = "";
  child.stderr?.on("data", (chunk: Buffer) => {
    log = (log + chunk.toString()).slice(-4000);
  });
  for (let i = 0; i < 300 && !existsSync(ready) && child.exitCode === null; i++) await sleep(50);
  if (!existsSync(ready)) throw new Error(`appsim did not start:\n${log}`);
  const facts = JSON.parse(readFileSync(ready, "utf8")) as { base_url: string; audience: string; keys: { public_key: string }[] };
  const control = async <T>(path: string, body: Record<string, unknown>): Promise<T> => {
    const response = await fetch(`${facts.base_url}${path}`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
    const text = await response.text();
    if (!response.ok) throw new Error(`${path}: ${response.status} ${text}`);
    return (text === "" ? {} : JSON.parse(text)) as T;
  };
  return {
    baseUrl: facts.base_url,
    audience: facts.audience,
    keys: facts.keys.map((k) => k.public_key),
    control,
    lastCode: async (email) => (await control<{ code: string }>("/_local/email/last", { email })).code,
    buy: async (email, plan = "monthly") => (await control<{ account_id: string }>("/_local/checkout", { plan, email })).account_id,
    stop: async () => {
      child.kill("SIGTERM");
      await new Promise((done) => (child.exitCode !== null ? done(null) : child.once("exit", done)));
      rmSync(dir, { recursive: true, force: true });
    },
  };
}
