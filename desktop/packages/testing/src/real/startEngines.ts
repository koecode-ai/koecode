import { execFile } from "node:child_process";
import { resolve } from "node:path";

/** `desktop/scripts/real-engines.sh`, from `packages/testing/src/real`. */
export const REAL_ENGINES_SCRIPT = resolve(import.meta.dirname, "..", "..", "..", "..", "scripts", "real-engines.sh");

/** What `koecode pair --json` prints: an open pairing window of one engine. */
export interface PairWindow {
  /** The pairing link (`koecode://pair?h=…&p=…&fp=…&t=…`), its hosts replaced by 127.0.0.1, where the engine listens. */
  readonly link: string;
  /** The link as the engine gave it (the machine's own addresses). */
  readonly originalLink: string;
  /** The SHA-256 of the engine's SPKI, in hex: the pin. */
  readonly spki: string;
  readonly pin: string;
  readonly port: number;
  /** When the window closes, in milliseconds since 1970 UTC. */
  readonly expiresAt: number;
}

/** One engine of the harness. */
export interface RealEngine {
  /** From 1. */
  readonly index: number;
  /** Its `--name` (`koe-e1-<index>`). */
  readonly name: string;
  /** Its Unix socket (short, in the root under /tmp). */
  readonly socket: string;
  /** Its TCP port on 127.0.0.1 (never 8765 nor 8865). */
  readonly port: number;
  /** Its `--data-dir`. */
  readonly dataDir: string;
  /** Its temporary HOME. */
  readonly home: string;
  /** Its log (`serve --debug`'s output). */
  readonly log: string;
  /**
   * Opens its pairing window (`koecode pair --json`): its link carries a token that pairs one device
   * (`pairing.claim {token}`), and the engine's SPKI.
   */
  pair(): Promise<PairWindow>;
  /** `koecode client <args…>` on its local socket, as «another client»: its standard output; rejects with its error. */
  client(...args: string[]): Promise<string>;
  /** {@link client} with `--json`, parsed (snake_case, as the engine writes it). */
  clientJson<T = unknown>(...args: string[]): Promise<T>;
  /** One KoeWire call by «another client» (`koecode client rpc`): its result, parsed. */
  rpc<T = unknown>(method: string, params?: Record<string, unknown>): Promise<T>;
  /** Stops it (SIGTERM, as a service stop); resolves once its process is gone. */
  stop(): Promise<void>;
  /** Starts it again with the same `--data-dir`, socket and port; resolves once both listen. */
  start(): Promise<void>;
}

/** The engines of one run of the harness. */
export interface RealEngines {
  /** The temporary root (/tmp/koe-e1-XXXX) with every engine's data, socket and log. */
  readonly root: string;
  /** Where `koecode` and the fake `claude` were built. */
  readonly bin: string;
  readonly engines: readonly RealEngine[];
  /** Stops every engine and deletes the root. Idempotent. */
  cleanup(): Promise<void>;
}

interface Described {
  readonly root: string;
  readonly bin: string;
  readonly engines: readonly {
    readonly index: number;
    readonly name: string;
    readonly dataDir: string;
    readonly socket: string;
    readonly port: number;
    readonly home: string;
    readonly log: string;
  }[];
}

export interface StartEnginesOptions {
  /** The script ({@link REAL_ENGINES_SCRIPT} otherwise). */
  readonly script?: string;
  /** The environment of the script (this process' otherwise): `KOECODE_BUILD_DIR`, `KOE_REAL_PORTS`… */
  readonly env?: NodeJS.ProcessEnv;
}

/**
 * The harness of real engines, for the tests in Node: builds `koecode` and the fake
 * `claude` from ../engine and starts `n` engines with `scripts/real-engines.sh`, each with its own
 * `--data-dir`, a short socket, a free port and the fake `claude` as every session's agent. `cleanup()`
 * leaves no process and no folder behind; call it in `afterAll` even when a test failed.
 *
 * Nothing here touches the engine of the user's machine: the script refuses its socket, its data and
 * the ports 8765 and 8865.
 */
export async function startEngines(n: number, options: StartEnginesOptions = {}): Promise<RealEngines> {
  const script = options.script ?? REAL_ENGINES_SCRIPT;
  const env = options.env ?? process.env;
  const run = (...args: string[]): Promise<string> => runScript(script, args, env);
  const described = JSON.parse(await run("up", String(n))) as Described;
  const root = described.root;
  let cleaned: Promise<void> | null = null;
  const engines = described.engines.map((e): RealEngine => {
    const i = String(e.index);
    const client = (...args: string[]): Promise<string> => run("client", root, i, ...args);
    const clientJson = async <T>(...args: string[]): Promise<T> => JSON.parse(await client(...args, "--json")) as T;
    return {
      index: e.index,
      name: e.name,
      socket: e.socket,
      port: e.port,
      dataDir: e.dataDir,
      home: e.home,
      log: e.log,
      async pair() {
        const window = JSON.parse(await run("pair", root, i)) as { link: string; fp: string; pin: string; port: number; expires_at: number };
        return {
          link: withHosts(window.link, ["127.0.0.1"]),
          originalLink: window.link,
          spki: window.fp,
          pin: window.pin,
          port: window.port,
          expiresAt: window.expires_at,
        };
      },
      client,
      clientJson,
      async rpc<T>(method: string, params: Record<string, unknown> = {}) {
        return JSON.parse(await client("rpc", method, JSON.stringify(params))) as T;
      },
      async stop() {
        await run("stop", root, i);
      },
      async start() {
        await run("start", root, i);
      },
    };
  });
  return {
    root,
    bin: described.bin,
    engines,
    cleanup() {
      cleaned ??= run("down", root).then(() => {});
      return cleaned;
    },
  };
}

/** `link` with its hosts (`h`) replaced by `hosts`; the rest as it is. */
export function withHosts(link: string, hosts: readonly string[]): string {
  const at = link.indexOf("?");
  if (at < 0) return link;
  const query = link
    .slice(at + 1)
    .split("&")
    .filter((part) => !part.startsWith("h="));
  return `${link.slice(0, at)}?${[`h=${hosts.map(encodeURIComponent).join(",")}`, ...query].join("&")}`;
}

function runScript(script: string, args: readonly string[], env: NodeJS.ProcessEnv): Promise<string> {
  return new Promise((resolvePromise, reject) => {
    // Asynchronous: the test's connections keep reading while the script runs.
    execFile(script, args, { env, maxBuffer: 64 << 20, timeout: 15 * 60_000 }, (error, stdout, stderr) => {
      if (error !== null) {
        reject(new Error(`real-engines.sh ${args.join(" ")} failed (${error.code ?? error.signal}): ${stderr.trim() || error.message}`));
      } else {
        resolvePromise(stdout);
      }
    });
  });
}
