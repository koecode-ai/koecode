/**
 * Checks that every feature crate the app composes can actually be called from the window.
 * In Tauri 2 a plugin without its permission line in capabilities/default.json, or a command left out of its
 * default permission, only fails when the window calls it, so this step reads the sources and fails (exit code 1)
 * naming every problem:
 *   - a crate in src-tauri/Cargo.toml's dependencies (path ../crates/…) without its `.plugin(…)` line in lib.rs;
 *   - a `.plugin(<crate>::…)` in lib.rs without a `<plugin name>:…` permission in capabilities/default.json;
 *   - a permission of a plugin that lib.rs does not add (a line left behind);
 *   - a command of a crate's `generate_handler![…]` that is not in its build.rs COMMANDS, or the other way round (a
 *     command the crate answers by hand, outside the macro, is in its `COMMANDS_BY_HAND` list instead);
 *   - a command of COMMANDS that is not `allow-<command>` in the crate's permissions/default.toml.
 *
 *     node scripts/check-plugins.ts [--root DIR]
 *
 * The plugin name is the crate's `PLUGIN_NAME` constant or the string given to `Builder::new("…")`, and the
 * crate's own name when it has neither.
 */
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { basename, dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

export const DESKTOP_ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");

/** Plugins of Tauri itself and of third-party crates: no crate of ours to look into. */
const NOT_OURS = new Set(["core"]);

interface CrateInfo {
  /** The Rust identifier used in lib.rs (`koe_connections`). */
  ident: string;
  /** The crate's directory, relative to the desktop root (`crates/koe-connections`). */
  dir: string;
}

function read(path: string): string {
  return readFileSync(path, "utf8");
}

function rustFiles(dir: string): string[] {
  if (!existsSync(dir)) return [];
  const out: string[] = [];
  for (const name of readdirSync(dir).sort()) {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) out.push(...rustFiles(path));
    else if (name.endsWith(".rs")) out.push(path);
  }
  return out;
}

/** Strips `//` comments, so a commented-out line does not count. */
function code(source: string): string {
  return source
    .split("\n")
    .map((line) => line.replace(/\/\/.*$/, ""))
    .join("\n");
}

/** The crates src-tauri depends on by path inside crates/: the features' crates. */
export function featureCrates(root: string): CrateInfo[] {
  const manifest = read(join(root, "src-tauri", "Cargo.toml"));
  const crates: CrateInfo[] = [];
  const line = /^\s*([A-Za-z0-9_-]+)\s*=\s*\{[^}]*path\s*=\s*"\.\.\/(crates\/[^"]+)"/gm;
  for (const match of manifest.replace(/#.*$/gm, "").matchAll(line)) {
    crates.push({ ident: match[1]!.replaceAll("-", "_"), dir: match[2]! });
  }
  return crates;
}

/** The crate identifiers of lib.rs's `.plugin(<crate>::…)` lines, in order, without repeats. */
export function composedPlugins(root: string): string[] {
  const lib = code(read(join(root, "src-tauri", "src", "lib.rs")));
  const idents: string[] = [];
  for (const match of lib.matchAll(/\.plugin\(\s*([A-Za-z_][A-Za-z0-9_]*)::/g)) {
    if (!idents.includes(match[1]!)) idents.push(match[1]!);
  }
  return idents;
}

/** The plugin names that have at least one permission in capabilities/default.json. */
export function permittedPlugins(root: string): Set<string> {
  const capability = JSON.parse(read(join(root, "src-tauri", "capabilities", "default.json"))) as {
    permissions?: (string | { identifier: string })[];
  };
  const names = new Set<string>();
  for (const permission of capability.permissions ?? []) {
    const id = typeof permission === "string" ? permission : permission.identifier;
    const colon = id.indexOf(":");
    if (colon > 0) names.add(id.slice(0, colon));
  }
  return names;
}

export function pluginName(root: string, crate: CrateInfo): string {
  for (const file of rustFiles(join(root, crate.dir, "src"))) {
    const source = code(read(file));
    const constant = /PLUGIN_NAME\s*:\s*&str\s*=\s*"([^"]+)"/.exec(source);
    if (constant) return constant[1]!;
    const literal = /Builder::new\(\s*"([^"]+)"\s*\)/.exec(source);
    if (literal) return literal[1]!;
  }
  return basename(crate.dir);
}

function listOf(source: string, pattern: RegExp): string[] | undefined {
  const match = pattern.exec(code(source));
  if (!match) return undefined;
  return [...match[1]!.matchAll(/"?([A-Za-z_][A-Za-z0-9_:]*)"?/g)].map((m) => m[1]!.split("::").at(-1)!);
}

/** The problems of one crate's commands: handler, build.rs COMMANDS and default permission must agree. */
export function commandProblems(root: string, crate: CrateInfo): string[] {
  const problems: string[] = [];
  const buildRs = join(root, crate.dir, "build.rs");
  const commands = existsSync(buildRs) ? listOf(read(buildRs), /COMMANDS\s*:\s*&\[&str\]\s*=\s*&\[([^\]]*)\]/) : undefined;
  const handlers: string[] = [];
  for (const file of rustFiles(join(root, crate.dir, "src"))) {
    for (const match of code(read(file)).matchAll(/generate_handler!\[([^\]]*)\]/g)) {
      handlers.push(...(listOf(`[${match[1]!}]`, /\[([^\]]*)\]/) ?? []));
    }
    handlers.push(...(listOf(read(file), /COMMANDS_BY_HAND\s*:\s*&\[&str\]\s*=\s*&\[([^\]]*)\]/) ?? []));
  }
  if (commands === undefined) {
    if (handlers.length > 0) problems.push(`${crate.dir}/build.rs: no COMMANDS list, but the plugin has commands`);
    return problems;
  }
  for (const handler of handlers) {
    if (!commands.includes(handler)) {
      problems.push(`${crate.dir}/build.rs: command "${handler}" of generate_handler! is not in COMMANDS`);
    }
  }
  for (const command of commands) {
    if (handlers.length > 0 && !handlers.includes(command)) {
      problems.push(`${crate.dir}/build.rs: COMMANDS lists "${command}", which no generate_handler! has`);
    }
  }
  const defaults = join(root, crate.dir, "permissions", "default.toml");
  const allowed = existsSync(defaults) ? read(defaults).replace(/#.*$/gm, "") : "";
  for (const command of commands) {
    const permission = `allow-${command.replaceAll("_", "-")}`;
    if (!allowed.includes(`"${permission}"`)) {
      problems.push(`${crate.dir}/permissions/default.toml: "${permission}" is not in the default permission`);
    }
  }
  return problems;
}

export function checkPlugins(root: string): string[] {
  const problems: string[] = [];
  const crates = featureCrates(root);
  const composed = composedPlugins(root);
  const permitted = permittedPlugins(root);
  const names = new Map<string, string>();

  for (const crate of crates) {
    if (!composed.includes(crate.ident)) {
      problems.push(`src-tauri/src/lib.rs: crate ${crate.dir} is a dependency of src-tauri but has no .plugin(${crate.ident}::…) line`);
    }
  }
  for (const ident of composed) {
    const crate = crates.find((c) => c.ident === ident);
    if (crate === undefined) {
      problems.push(`src-tauri/src/lib.rs: .plugin(${ident}::…) is not a crate of crates/ in src-tauri/Cargo.toml`);
      continue;
    }
    const name = pluginName(root, crate);
    names.set(name, ident);
    if (!permitted.has(name)) {
      problems.push(`src-tauri/capabilities/default.json: plugin "${name}" (${crate.dir}) has no permission line ("${name}:default")`);
    }
    problems.push(...commandProblems(root, crate));
  }
  for (const name of permitted) {
    if (!NOT_OURS.has(name) && !names.has(name)) {
      problems.push(`src-tauri/capabilities/default.json: permissions of "${name}", a plugin that lib.rs does not add`);
    }
  }
  return problems;
}

export function main(argv: readonly string[]): number {
  const index = argv.indexOf("--root");
  const root = index >= 0 ? (argv[index + 1] ?? DESKTOP_ROOT) : DESKTOP_ROOT;
  const problems = checkPlugins(root);
  if (problems.length === 0) {
    console.log(`check-plugins: ok (${composedPlugins(root).join(", ")})`);
    return 0;
  }
  for (const problem of problems) console.error(problem);
  console.error(`check-plugins: ${problems.length} problem(s)`);
  return 1;
}

if (import.meta.main) process.exitCode = main(process.argv.slice(2));
