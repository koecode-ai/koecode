/**
 * Writes the list of third-party software the desktop packages carry, with each license's full text, for the
 * app's «Licencias» view and for the packages' copyright file:
 *
 *     node scripts/licenses.ts           writes both files
 *     node scripts/licenses.ts --check   writes nothing; fails when they are not what the sources give now
 *
 * The files (both generated, both committed):
 *
 *   packages/distribution/licenses/third-party-licenses.json   the list the app shows (format koe-licenses/1)
 *   packages/distribution/linux/copyright                      the same list and texts, as plain text: the .deb's
 *                                                              /usr/share/doc/koecode/copyright and the AppImage's
 *
 * What goes in the list:
 *
 *   - the Rust crates compiled into the app: the normal dependencies of src-tauri, for x86_64 and aarch64 Linux
 *     (`cargo metadata --locked`, from Cargo.lock), without the workspace's own crates;
 *   - the npm packages of the built window: the production dependencies of app/ through the workspace packages
 *     (package-lock.json, read from node_modules: run it after `npm ci`), without the workspace's own packages;
 *   - the engine (../engine, its LICENSE), the Go modules compiled into it for linux/amd64 and linux/arm64 (`go list
 *     -deps ./cmd/koecode`) and Go's standard library (the toolchain of engine/go.mod). A Go module in a folder of
 *     this repository with no licence file of its own (such as ../assets/guide) is KoeCode's own code, covered by
 *     the repository's LICENSE like the engine, and gets no entry (the rule of the engine's engine/tools/thirdparty);
 *   - the components each package or crate of desktop/ declares in its attribution file, `third-party.json` at its
 *     root (format koe-third-party/1, as crates/koe-voice/third-party.json): models, voices, icons, data and the
 *     libraries no lockfile names. A component with `crate` adds its attribution to that crate's entry, and one
 *     with `npm` to that npm package's entry. Components with `target` other than `linux` are left out.
 *
 * Each entry has its name, version, license (the SPDX expression as the package declares it), copyright (read from
 * its license files, or its authors; a Go module's license files often have none, and then it is read from the
 * header of its source files), its origin and source, and its texts: the package's own license, notice and
 * copying files, plus the standard text (scripts/licenses/texts/) of each license of the expression none of them
 * holds; a dual license gets the texts of both. Equal texts are written once.
 *
 * It fails (exit code 1), naming the package, when a license is not one it knows (an SPDX identifier without a
 * text in scripts/licenses/texts/, or a Go module whose license file it cannot identify), and naming the file and
 * line when an attribution file is malformed. With --check it also fails when the files are not up to date. Wrong
 * arguments are exit code 2.
 */
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { basename, dirname, isAbsolute, join, relative, sep } from "node:path";
import { fileURLToPath } from "node:url";

export const LIST_FILE = "packages/distribution/licenses/third-party-licenses.json";
export const COPYRIGHT_FILE = "packages/distribution/linux/copyright";
/** The fixed name of a package's or crate's attribution file. */
export const ATTRIBUTION_FILE = "third-party.json";
export const ATTRIBUTION_FORMAT = "koe-third-party/1";
export const LIST_FORMAT = "koe-licenses/1";
/** The Linux targets the packages are built for. */
const RUST_TARGETS = ["x86_64-unknown-linux-gnu", "aarch64-unknown-linux-gnu"];
const GO_ARCHES = ["amd64", "arm64"];
const APP_CRATE = "koecode-desktop";

const scriptDir = dirname(fileURLToPath(import.meta.url));
export const DEFAULT_TEXTS_DIR = join(scriptDir, "licenses", "texts");

// --- the list --------------------------------------------------------------------------------------------------

export type Origin = "engine" | "rust" | "npm" | "go" | "attribution";

export interface LicenseEntry {
  readonly name: string;
  readonly version: string;
  /** The SPDX expression, as the package declares it. */
  readonly license: string;
  /** Copyright lines or authors; "" when unknown. */
  readonly copyright: string;
  /** The attribution an attribution file gives, if any. */
  readonly attribution?: string;
  readonly origin: Origin;
  /** Where the entry comes from: a lockfile, go.mod or an attribution file. */
  readonly source: string;
  readonly url?: string;
  /** For attribution entries: inside the app or downloaded by it. */
  readonly delivery?: "bundled" | "downloaded";
  /** Keys of `texts`. */
  readonly texts: readonly string[];
}

export interface LicenseText {
  readonly title: string;
  readonly text: string;
}

export interface LicenseList {
  readonly format: typeof LIST_FORMAT;
  readonly entries: readonly LicenseEntry[];
  readonly texts: Readonly<Record<string, LicenseText>>;
}

/** A problem with the sources, said to whoever runs the script (exit code 1). */
export class LicenseError extends Error {}

// --- licenses: expressions, standard texts, identification ----------------------------------------------------

/** The identifiers of an SPDX expression (old Cargo style `MIT/Apache-2.0` too), and its exceptions. */
export function expressionIds(expression: string): { ids: string[]; exceptions: string[] } {
  const tokens = expression
    .replace(/\//g, " OR ")
    .split(/[\s()]+/)
    .filter((t) => t !== "");
  const ids: string[] = [];
  const exceptions: string[] = [];
  let afterWith = false;
  for (const token of tokens) {
    if (token === "OR" || token === "AND") continue;
    if (token === "WITH") {
      afterWith = true;
      continue;
    }
    (afterWith ? exceptions : ids).push(token);
    afterWith = false;
  }
  return { ids, exceptions };
}

/** The standard text's name of an identifier: `GPL-3.0-or-later`, `GPL-3.0-only` and `GPL-3.0+` share `GPL-3.0`. */
export function family(id: string): string {
  return id.replace(/\+$/, "").replace(/-(only|or-later)$/, "");
}

/** The standard texts, by family (scripts/licenses/texts/<family>.txt). */
export function readStandardTexts(dir: string = DEFAULT_TEXTS_DIR): Map<string, string> {
  const texts = new Map<string, string>();
  for (const file of readdirSync(dir).sort()) {
    if (file.endsWith(".txt")) texts.set(file.slice(0, -4), normalizeText(readFileSync(join(dir, file), "utf8")));
  }
  return texts;
}

/**
 * Which licenses a license file holds in full, by family, from its words. A notice that only names a long license
 * («Licensed under the Apache License, Version 2.0…») holds none: the standard text goes with it.
 */
export function identify(text: string): string[] {
  const n = text.toLowerCase().replace(/[\s*#]+/g, " ");
  const has = (s: string) => n.includes(s);
  const terms = has("terms and conditions");
  // The Unicode licenses grant with MIT's words: they are not MIT too.
  const unicode = has("unicode license v3") ? "Unicode-3.0" : has("unicode data files and software") ? "Unicode-DFS-2016" : null;
  const found: string[] = [];
  if (has("apache license") && has("version 2.0") && has("terms and conditions for use, reproduction, and distribution")) found.push("Apache-2.0");
  if (has("llvm exceptions to the apache 2.0 license")) found.push("LLVM-exception");
  if (unicode === null && has("permission is hereby granted, free of charge")) {
    found.push(has("the above copyright notice and this permission notice shall be included") ? "MIT" : "MIT-0");
  }
  if (has("redistribution and use in source and binary forms")) {
    found.push(has("endorse or promote") ? "BSD-3-Clause" : "BSD-2-Clause");
  }
  if (/permission to use, copy, modify, (and\/or|and) distribute this software for any purpose/.test(n)) {
    found.push(has("notice and this permission notice appear in all copies") ? "ISC" : "0BSD");
  }
  if ((has("provided 'as-is'") || has('provided "as-is"')) && has("altered source versions must be plainly marked")) {
    found.push("Zlib");
  }
  if (has("this is free and unencumbered software released into the public domain")) found.push("Unlicense");
  if (has("mozilla public license") && has("version 2.0") && has("1. definitions")) found.push("MPL-2.0");
  if (has("cc0 1.0 universal") && has("statement of purpose")) found.push("CC0-1.0");
  if (has("attribution 4.0 international public license") && has("section 1")) found.push("CC-BY-4.0");
  if (unicode !== null) found.push(unicode);
  if (has("gnu general public license") && has("version 3, 29 june 2007") && terms) found.push("GPL-3.0");
  if (has("bzip2") && has("julian seward")) found.push("bzip2-1.0.6");
  if (has("boost software license")) found.push("BSL-1.0");
  return found;
}

/** The terms of an Apache License 2.0 text, without its appendix, spacing and punctuation; null if it has none. */
export function apacheTerms(text: string): string | null {
  const n = text.toLowerCase().replace(/\s+/g, " ");
  const start = n.indexOf("terms and conditions for use");
  const end = n.indexOf("end of terms and conditions");
  return start < 0 || end < start ? null : n.slice(start, end).replace(/[^a-z0-9]/g, "");
}

/** CRLF to LF, no trailing spaces at the ends of lines, one final newline. */
export function normalizeText(text: string): string {
  return `${text
    .replace(/\r\n?/g, "\n")
    .split("\n")
    .map((line) => line.trimEnd())
    .join("\n")
    .trim()}\n`;
}

const LICENSE_FILE = /^(licen[cs]e|copying|notice|unlicense|copyright|patents)([-._ ].*)?$/i;
// Code, and SPDX documents (package metadata, not license texts).
const CODE_FILE = /\.(rs|go|js|mjs|cjs|ts|json|py|c|h|html|toml|yml|yaml|sh|spdx)$/i;

/** A package's own license, notice and copying files (top level, and a LICENSES/ folder), sorted by name. */
export function licenseFiles(dir: string): { name: string; text: string }[] {
  const files: { name: string; text: string }[] = [];
  const add = (path: string, name: string) => {
    const text = normalizeText(readFileSync(path, "utf8"));
    if (text.trim() !== "") files.push({ name, text });
  };
  for (const name of readdirSync(dir).sort()) {
    const path = join(dir, name);
    const stat = statSync(path);
    if (stat.isDirectory() && /^licen[cs]es$/i.test(name)) {
      for (const inner of readdirSync(path).sort()) {
        if (statSync(join(path, inner)).isFile() && !CODE_FILE.test(inner)) add(join(path, inner), `${name}/${inner}`);
      }
    } else if (stat.isFile() && LICENSE_FILE.test(name) && !CODE_FILE.test(name)) {
      add(path, name);
    }
  }
  return files;
}

const PLACEHOLDER = /<year>|\[yyyy\]|\{yyyy\}|\[year\]|<copyright|\[name of|\{name of|free software foundation|copyright notice|copyright holders?\b|copyright owner\b/i;

/** The copyright lines of a package's license files, in order, each once. */
export function copyrightLines(texts: readonly string[]): string[] {
  const lines: string[] = [];
  for (const text of texts) {
    for (const raw of text.split("\n")) {
      const line = raw.trim().replace(/^[#*/\s-]+/, "").trim();
      if (line.length > 200 || !/^(copyright\b|\(c\)\s*\d|©)/i.test(line)) continue;
      if (!/\d{4}|\(c\)|©/i.test(line) || PLACEHOLDER.test(line)) continue;
      if (!lines.includes(line)) lines.push(line);
    }
  }
  return lines.slice(0, 10);
}

/** How many folders and Go files `goSourceCopyright` looks at, at most. */
const SOURCE_SEARCH_LIMIT = 200;

/**
 * The copyright of a Go module whose license files say none (wireguard-go, gVisor and others keep it only in the
 * header of each source file): the copyright lines of the leading comment of its first Go file that has one,
 * looking at the module's folders breadth first, by name, without tests, testdata, vendor or hidden folders.
 */
export function goSourceCopyright(dir: string): string[] {
  const queue = [dir];
  let looked = 0;
  while (queue.length > 0 && looked < SOURCE_SEARCH_LIMIT) {
    const current = queue.shift()!;
    const names = readdirSync(current).sort();
    for (const name of names) {
      if (!name.endsWith(".go") || name.endsWith("_test.go")) continue;
      if (++looked > SOURCE_SEARCH_LIMIT) break;
      const path = join(current, name);
      if (!statSync(path).isFile()) continue;
      // The leading comment: `//` lines and `/* … */` blocks before the first line of code.
      const header: string[] = [];
      let inBlock = false;
      for (const line of readFileSync(path, "utf8").split("\n")) {
        const trimmed = line.trim();
        if (!inBlock && trimmed !== "" && !trimmed.startsWith("//") && !trimmed.startsWith("/*")) break;
        if (!inBlock && trimmed.startsWith("/*")) inBlock = true;
        if (inBlock && trimmed.includes("*/")) inBlock = false;
        header.push(line);
      }
      const lines = copyrightLines([header.join("\n")]);
      if (lines.length > 0) return lines;
    }
    for (const name of names) {
      if (name.startsWith(".") || name.startsWith("_") || name === "testdata" || name === "vendor") continue;
      const path = join(current, name);
      if (statSync(path).isDirectory()) queue.push(path);
    }
  }
  return [];
}

/** `Name <mail> (url)` → `Name`. */
function personName(person: string): string {
  return person.replace(/<[^>]*>/g, "").replace(/\([^)]*\)/g, "").trim();
}

// --- building the list -----------------------------------------------------------------------------------------

/** One package found in a lockfile, before its texts are read. */
export interface FoundPackage {
  readonly name: string;
  readonly version: string;
  /** The declared SPDX expression; null when the package declares none (its files say). */
  readonly license: string | null;
  readonly dir: string;
  readonly authors: readonly string[];
  /** The copyright to say, instead of the one read from its files. */
  readonly copyright?: string;
  readonly origin: Origin;
  readonly source: string;
  readonly url?: string;
}

class ListBuilder {
  readonly entries: LicenseEntry[] = [];
  readonly texts = new Map<string, LicenseText>();
  private readonly standard: ReadonlyMap<string, string>;
  constructor(standard: ReadonlyMap<string, string>) {
    this.standard = standard;
  }

  addText(title: string, text: string): string {
    const key = createHash("sha256").update(text).digest("hex").slice(0, 16);
    if (!this.texts.has(key)) this.texts.set(key, { title, text });
    return key;
  }

  standardText(id: string, what: string, expression: string): string {
    const text = this.standard.get(family(id));
    if (text === undefined) throw new LicenseError(`${what}: license "${expression}" is not identified ("${id}" has no text in scripts/licenses/texts/)`);
    return this.addText(family(id), text);
  }

  /** The texts of an expression nobody's files hold. */
  standardTexts(expression: string, what: string, covered: ReadonlySet<string> = new Set()): string[] {
    const { ids, exceptions } = expressionIds(expression);
    if (ids.length === 0) throw new LicenseError(`${what}: license "${expression}" is not identified`);
    const keys: string[] = [];
    for (const id of [...ids, ...exceptions]) {
      // Checked even when covered: every identifier of the expression must be one this script knows.
      const key = this.standardText(id, what, expression);
      if (!covered.has(family(id)) && !keys.includes(key)) keys.push(key);
    }
    return keys;
  }

  addPackage(found: FoundPackage, attribution?: string): void {
    const what = `${found.origin === "go" ? "Go module" : found.origin === "npm" ? "npm package" : found.origin === "rust" ? "crate" : ""} ${found.name} ${found.version} (${found.source})`.trim();
    const files = existsSync(found.dir) ? licenseFiles(found.dir) : [];
    const covered = new Set<string>();
    const keys: string[] = [];
    const apache = apacheTerms(this.standard.get("Apache-2.0") ?? "");
    for (const file of files) {
      const ids = identify(file.text);
      for (const id of ids) covered.add(id);
      // The Apache License with the same terms as the standard one is written once, as the standard text (the
      // copyright lines of its appendix are in the entry's copyright).
      const standard = ids.length === 1 && ids[0] === "Apache-2.0" && apache !== null && apacheTerms(file.text) === apache;
      const key = standard ? this.addText("Apache-2.0", this.standard.get("Apache-2.0")!) : this.addText(ids.length > 0 ? ids.join(" AND ") : file.name.toUpperCase(), file.text);
      if (!keys.includes(key)) keys.push(key);
    }
    let license = found.license;
    if (license === null || license.trim() === "") {
      if (covered.size === 0) {
        throw new LicenseError(`${what}: license not identified (${files.length === 0 ? "no license file" : files.map((f) => f.name).join(", ")})`);
      }
      license = [...covered].filter((id) => id !== "LLVM-exception").join(" AND ");
    }
    for (const key of this.standardTexts(license, what, covered)) if (!keys.includes(key)) keys.push(key);
    let lines = copyrightLines(files.map((f) => f.text));
    if (lines.length === 0 && found.origin === "go" && existsSync(found.dir)) lines = goSourceCopyright(found.dir);
    const copyright = found.copyright ?? (lines.length > 0 ? lines.join("\n") : found.authors.map(personName).filter((a) => a !== "").join(", "));
    this.entries.push({
      name: found.name,
      version: found.version,
      license,
      copyright,
      ...(attribution === undefined ? {} : { attribution }),
      origin: found.origin,
      source: found.source,
      ...(found.url === undefined ? {} : { url: found.url }),
      texts: keys,
    });
  }

  list(): LicenseList {
    const order: Record<Origin, number> = { engine: 0, rust: 1, npm: 1, go: 1, attribution: 1 };
    const entries = [...this.entries].sort(
      (a, b) =>
        order[a.origin] - order[b.origin] ||
        compare(a.name.toLowerCase(), b.name.toLowerCase()) ||
        compare(a.version, b.version) ||
        compare(a.origin, b.origin),
    );
    // The texts in the order the entries first use them.
    const texts: Record<string, LicenseText> = {};
    for (const entry of entries) {
      for (const key of entry.texts) if (!(key in texts)) texts[key] = this.texts.get(key)!;
    }
    return { format: LIST_FORMAT, entries, texts };
  }
}

function compare(a: string, b: string): number {
  return a < b ? -1 : a > b ? 1 : 0;
}

// --- the sources -----------------------------------------------------------------------------------------------

interface CargoPackage {
  readonly id: string;
  readonly name: string;
  readonly version: string;
  readonly license: string | null;
  readonly license_file: string | null;
  readonly authors: readonly string[];
  readonly source: string | null;
  readonly manifest_path: string;
  readonly repository?: string | null;
  readonly homepage?: string | null;
}

export interface CargoMetadata {
  readonly packages: readonly CargoPackage[];
  readonly resolve: { readonly nodes: readonly { id: string; deps: readonly { pkg: string; dep_kinds: readonly { kind: string | null }[] }[] }[] };
}

/** The registry crates the app's crate compiles in: its normal dependencies, transitively. */
export function rustPackages(metadata: CargoMetadata, root: string = APP_CRATE): FoundPackage[] {
  const packages = new Map(metadata.packages.map((p) => [p.id, p]));
  const nodes = new Map(metadata.resolve.nodes.map((n) => [n.id, n]));
  const start = metadata.packages.find((p) => p.name === root && p.source === null);
  if (start === undefined) throw new LicenseError(`no crate ${root} in cargo metadata`);
  const seen = new Set<string>();
  const stack = [start.id];
  while (stack.length > 0) {
    const id = stack.pop()!;
    if (seen.has(id)) continue;
    seen.add(id);
    for (const dep of nodes.get(id)?.deps ?? []) {
      if (dep.dep_kinds.some((k) => k.kind === null)) stack.push(dep.pkg);
    }
  }
  return [...seen]
    .map((id) => packages.get(id)!)
    .filter((p) => p.source !== null)
    .map((p) => ({
      name: p.name,
      version: p.version,
      license: p.license,
      dir: dirname(p.manifest_path),
      authors: p.authors,
      origin: "rust" as const,
      source: "Cargo.lock",
      url: p.repository ?? p.homepage ?? `https://crates.io/crates/${p.name}`,
    }));
}

interface LockPackage {
  readonly version?: string;
  readonly license?: string;
  readonly link?: boolean;
  readonly resolved?: string;
  readonly dependencies?: Readonly<Record<string, string>>;
  readonly optionalDependencies?: Readonly<Record<string, string>>;
  readonly peerDependencies?: Readonly<Record<string, string>>;
  readonly peerDependenciesMeta?: Readonly<Record<string, { optional?: boolean }>>;
}

/** Node's resolution inside the lockfile: the nearest node_modules/<name> going up from `from`. */
function resolveLocked(packages: Readonly<Record<string, LockPackage>>, from: string, name: string): string | null {
  let base = from;
  for (;;) {
    const key = `${base === "" ? "" : `${base}/`}node_modules/${name}`;
    if (packages[key] !== undefined) return key;
    if (base === "") return null;
    const i = base.lastIndexOf("/node_modules/");
    base = i < 0 ? "" : base.slice(0, i);
  }
}

/**
 * The npm packages of the built window: the production dependencies (and required peers) of `app`, transitively,
 * through the workspace's own packages, which are not listed. `root` is where package-lock.json and node_modules are.
 */
export function npmPackages(lock: { packages: Readonly<Record<string, LockPackage>> }, root: string, app = "app"): FoundPackage[] {
  const packages = lock.packages;
  const seen = new Set<string>();
  const found: FoundPackage[] = [];
  const stack = [app];
  while (stack.length > 0) {
    let key = stack.pop()!;
    if (seen.has(key)) continue;
    seen.add(key);
    let entry = packages[key];
    if (entry === undefined) continue;
    if (entry.link === true && entry.resolved !== undefined) {
      key = entry.resolved;
      if (seen.has(key)) continue;
      seen.add(key);
      entry = packages[key];
      if (entry === undefined) continue;
    }
    const dir = join(root, key);
    // Workspace packages (and file: links outside node_modules) are this repository's own code.
    if (key.includes("node_modules/")) {
      const manifest = readJson(join(dir, "package.json")) as { author?: string | { name?: string }; repository?: string | { url?: string }; homepage?: string; license?: unknown } | null;
      const author = manifest?.author;
      const repository = typeof manifest?.repository === "string" ? manifest.repository : manifest?.repository?.url;
      const name = key.slice(key.lastIndexOf("node_modules/") + "node_modules/".length);
      found.push({
        name,
        version: entry.version ?? "",
        license: entry.license ?? (typeof manifest?.license === "string" ? manifest.license : null),
        dir,
        authors: author === undefined ? [] : [typeof author === "string" ? author : (author.name ?? "")],
        origin: "npm",
        source: "package-lock.json",
        url: repository !== undefined ? repository.replace(/^git\+/, "").replace(/\.git$/, "") : (manifest?.homepage ?? `https://www.npmjs.com/package/${name}`),
      });
    }
    // An npm package's optional dependencies are not followed: the package works without them, and the window's
    // are Node's (pdf.js's @napi-rs/canvas), never in the built window. The workspace's own are followed.
    const optional = key.includes("node_modules/") ? [] : Object.keys(entry.optionalDependencies ?? {});
    const deps = new Set([...Object.keys(entry.dependencies ?? {}), ...optional]);
    for (const peer of Object.keys(entry.peerDependencies ?? {})) {
      if (entry.peerDependenciesMeta?.[peer]?.optional !== true) deps.add(peer);
    }
    for (const dep of [...deps].sort()) {
      const resolved = resolveLocked(packages, key, dep);
      if (resolved !== null) stack.push(resolved);
      else if (entry.optionalDependencies?.[dep] === undefined) throw new LicenseError(`npm package ${dep} (needed by ${key || "the workspace"}) is not in package-lock.json`);
    }
  }
  return found;
}

export interface GoModule {
  readonly path: string;
  readonly version: string;
  readonly dir: string;
}

// A licence file of a Go module, as the engine's engine/tools/thirdparty reads it.
const GO_LICENCE_FILE = /^(licen[cs]e|copying)([.-].*)?$/i;

/**
 * Whether the Go module in `dir` is part of KoeCode itself: a folder of the repository at `repo` (a replace such as
 * ../assets/guide) with no licence file of its own, so the repository's LICENSE covers it, like the engine. A module
 * of the repository with a licence of its own (the MIT ../assets/signed) is still third-party for the list.
 */
export function ownGoCode(dir: string, repo: string): boolean {
  const rel = relative(repo, dir);
  if (rel === ".." || rel.startsWith(`..${sep}`) || isAbsolute(rel)) return false;
  return !readdirSync(dir).some((name) => GO_LICENCE_FILE.test(name) && statSync(join(dir, name)).isFile());
}

/** The Go modules' entries, without those that are the repository's own code (when `repo` is given). */
export function goPackages(modules: readonly GoModule[], repo?: string): FoundPackage[] {
  return modules.filter((m) => repo === undefined || !ownGoCode(m.dir, repo)).map((m) => ({
    name: m.path,
    version: m.version,
    license: null,
    dir: m.dir,
    authors: [],
    origin: "go" as const,
    source: "engine/go.sum",
    url: `https://pkg.go.dev/${m.path}`,
  }));
}

// --- attribution files -----------------------------------------------------------------------------------------

/** A JSON value with the line it starts on. */
type Located =
  | { kind: "object"; line: number; fields: Map<string, Located> }
  | { kind: "array"; line: number; items: Located[] }
  | { kind: "string"; line: number; value: string }
  | { kind: "other"; line: number; value: unknown };

class JsonSyntaxError extends Error {
  readonly line: number;
  constructor(message: string, line: number) {
    super(message);
    this.line = line;
  }
}

/** JSON.parse's language, keeping the line each value starts on (for the attribution files' errors). */
export function parseLocated(text: string): Located {
  let i = 0;
  let line = 1;
  const fail = (what: string): never => {
    throw new JsonSyntaxError(what, line);
  };
  const space = () => {
    while (i < text.length && " \t\r\n".includes(text[i]!)) {
      if (text[i] === "\n") line++;
      i++;
    }
  };
  const literal = (): string => {
    const start = i;
    i++;
    while (i < text.length && text[i] !== '"') {
      if (text[i] === "\n") fail("a line break inside a string");
      i += text[i] === "\\" ? 2 : 1;
    }
    if (i >= text.length) fail("a string without its closing quote");
    i++;
    try {
      return JSON.parse(text.slice(start, i)) as string;
    } catch {
      return fail("a malformed string");
    }
  };
  const value = (): Located => {
    space();
    const at = line;
    const c = text[i];
    if (c === "{") {
      i++;
      const fields = new Map<string, Located>();
      space();
      if (text[i] === "}") {
        i++;
        return { kind: "object", line: at, fields };
      }
      for (;;) {
        space();
        if (text[i] !== '"') fail("a field name was expected");
        const key = literal();
        space();
        if (text[i] !== ":") fail(`":" was expected after "${key}"`);
        i++;
        if (fields.has(key)) fail(`the field "${key}" is repeated`);
        fields.set(key, value());
        space();
        if (text[i] === ",") {
          i++;
          continue;
        }
        if (text[i] === "}") {
          i++;
          return { kind: "object", line: at, fields };
        }
        fail('"," or "}" was expected');
      }
    }
    if (c === "[") {
      i++;
      const items: Located[] = [];
      space();
      if (text[i] === "]") {
        i++;
        return { kind: "array", line: at, items };
      }
      for (;;) {
        items.push(value());
        space();
        if (text[i] === ",") {
          i++;
          continue;
        }
        if (text[i] === "]") {
          i++;
          return { kind: "array", line: at, items };
        }
        fail('"," or "]" was expected');
      }
    }
    if (c === '"') return { kind: "string", line: at, value: literal() };
    const match = /^(-?\d+(\.\d+)?([eE][+-]?\d+)?|true|false|null)/.exec(text.slice(i));
    if (match === null) return fail(i >= text.length ? "the file ends too soon" : `unexpected "${c}"`);
    i += match[0].length;
    return { kind: "other", line: at, value: JSON.parse(match[0]) };
  };
  const result = value();
  space();
  if (i < text.length) fail("text after the end of the JSON value");
  return result;
}

const KINDS = ["library", "model", "voice", "icon", "data", "font"];
const DELIVERIES = ["bundled", "downloaded"];
const TARGETS = ["linux", "macos", "windows"];
const REQUIRED = ["name", "version", "kind", "license", "attribution", "source", "url", "delivery"];
const OPTIONAL = ["crate", "npm", "model", "voice", "target"];

export interface Attribution {
  readonly file: string;
  readonly line: number;
  readonly name: string;
  readonly version: string;
  readonly kind: string;
  readonly license: string;
  readonly attribution: string;
  readonly source: string;
  readonly url: string;
  readonly delivery: "bundled" | "downloaded";
  readonly crate?: string;
  readonly npm?: string;
  readonly target?: string;
}

/**
 * The components of one attribution file (`file` is the name said in errors). Fails naming the file and line of
 * what is malformed, and of a license that is not identified.
 */
export function readAttributions(file: string, text: string, standard: ReadonlyMap<string, string>): Attribution[] {
  let root: Located;
  try {
    root = parseLocated(text);
  } catch (error) {
    if (error instanceof JsonSyntaxError) throw new LicenseError(`${file}:${error.line}: not valid JSON: ${error.message}`);
    throw error;
  }
  const at = (node: Located, message: string) => new LicenseError(`${file}:${node.line}: ${message}`);
  if (root.kind !== "object") throw at(root, "the file must be a JSON object");
  const format = root.fields.get("format");
  if (format?.kind !== "string" || format.value !== ATTRIBUTION_FORMAT) throw at(format ?? root, `"format" must be "${ATTRIBUTION_FORMAT}"`);
  const components = root.fields.get("components");
  if (components?.kind !== "array") throw at(components ?? root, '"components" must be a list');
  return components.items.map((node) => {
    if (node.kind !== "object") throw at(node, "each component must be an object");
    const fields: Record<string, string> = {};
    for (const [key, value] of node.fields) {
      if (!REQUIRED.includes(key) && !OPTIONAL.includes(key)) throw at(value, `unknown field "${key}" (fields: ${[...REQUIRED, ...OPTIONAL].join(", ")})`);
      if (value.kind !== "string" || value.value.trim() === "") throw at(value, `"${key}" must be a text, not empty`);
      fields[key] = value.value;
    }
    for (const key of REQUIRED) if (fields[key] === undefined) throw at(node, `the component ${fields.name === undefined ? "" : `"${fields.name}" `}has no "${key}"`);
    const field = (key: string) => node.fields.get(key)!;
    if (!KINDS.includes(fields.kind!)) throw at(field("kind"), `"kind" must be one of ${KINDS.join(", ")}`);
    if (!DELIVERIES.includes(fields.delivery!)) throw at(field("delivery"), `"delivery" must be one of ${DELIVERIES.join(", ")}`);
    if (fields.target !== undefined && !TARGETS.includes(fields.target)) throw at(field("target"), `"target" must be one of ${TARGETS.join(", ")}`);
    const { ids, exceptions } = expressionIds(fields.license!);
    if (ids.length === 0) throw at(field("license"), `license "${fields.license}" is not identified`);
    for (const id of [...ids, ...exceptions]) {
      if (!standard.has(family(id))) throw at(field("license"), `license "${fields.license}" of "${fields.name}" is not identified ("${id}" has no text in scripts/licenses/texts/)`);
    }
    return {
      file,
      line: node.line,
      name: fields.name!,
      version: fields.version!,
      kind: fields.kind!,
      license: fields.license!,
      attribution: fields.attribution!,
      source: fields.source!,
      url: fields.url!,
      delivery: fields.delivery as "bundled" | "downloaded",
      ...(fields.crate === undefined ? {} : { crate: fields.crate }),
      ...(fields.npm === undefined ? {} : { npm: fields.npm }),
      ...(fields.target === undefined ? {} : { target: fields.target }),
    };
  });
}

/** The attribution files of desktop/: app/, src-tauri/, packages/* and crates/*, by path. */
export function attributionFiles(desktop: string): string[] {
  const files: string[] = [];
  for (const dir of ["app", "src-tauri"]) files.push(join(dir, ATTRIBUTION_FILE));
  for (const parent of ["packages", "crates"]) {
    if (!existsSync(join(desktop, parent))) continue;
    for (const name of readdirSync(join(desktop, parent)).sort()) files.push(join(parent, name, ATTRIBUTION_FILE));
  }
  return files.filter((file) => existsSync(join(desktop, file)));
}

// --- generate --------------------------------------------------------------------------------------------------

export interface Sources {
  readonly rust: readonly FoundPackage[];
  readonly npm: readonly FoundPackage[];
  readonly go: readonly FoundPackage[];
  /** The engine: its LICENSE's folder. */
  readonly engineDir: string;
  /** Go's standard library: its toolchain and GOROOT. */
  readonly goStd: { readonly version: string; readonly dir: string };
  /** Attribution files: path (as said in errors and in `source`) → text. */
  readonly attributions: ReadonlyMap<string, string>;
  readonly standard: ReadonlyMap<string, string>;
}

export function generate(sources: Sources): LicenseList {
  const builder = new ListBuilder(sources.standard);
  builder.addPackage({
    name: "KoeCode engine (koecode)",
    version: "",
    license: "GPL-3.0-or-later",
    dir: sources.engineDir,
    authors: [],
    copyright: "© 2026 Think Big Labs",
    origin: "engine",
    source: "engine/LICENSE",
  });
  const attributions = [...sources.attributions].flatMap(([file, text]) => readAttributions(file, text, sources.standard));
  const linux = attributions.filter((a) => a.target === undefined || a.target === "linux");
  const byCrate = new Map<string, string[]>();
  const rustNames = new Set(sources.rust.map((p) => p.name));
  const byNpm = new Map<string, string[]>();
  const npmNames = new Set(sources.npm.map((p) => p.name));
  // An attribution that names a package the lockfiles give goes into that package's entry, not into one of its own.
  const merged = (a: Attribution) => (a.crate !== undefined && rustNames.has(a.crate)) || (a.npm !== undefined && npmNames.has(a.npm));
  for (const a of linux) {
    if (a.crate !== undefined && rustNames.has(a.crate)) byCrate.set(a.crate, [...(byCrate.get(a.crate) ?? []), a.attribution]);
    if (a.npm !== undefined && npmNames.has(a.npm)) byNpm.set(a.npm, [...(byNpm.get(a.npm) ?? []), a.attribution]);
  }
  for (const p of sources.rust) builder.addPackage(p, byCrate.get(p.name)?.join("\n"));
  for (const p of sources.npm) builder.addPackage(p, byNpm.get(p.name)?.join("\n"));
  for (const p of sources.go) builder.addPackage(p);
  builder.addPackage({
    name: "Go standard library",
    version: sources.goStd.version,
    license: "BSD-3-Clause",
    dir: sources.goStd.dir,
    authors: [],
    origin: "go",
    source: "engine/go.mod",
    url: "https://go.dev",
  });
  for (const a of linux) {
    if (merged(a)) continue;
    const what = `${a.name} (${a.file}:${a.line})`;
    builder.entries.push({
      name: a.name,
      version: a.version,
      license: a.license,
      copyright: "",
      attribution: a.attribution,
      origin: "attribution",
      source: a.file,
      url: a.url,
      delivery: a.delivery,
      texts: builder.standardTexts(a.license, what),
    });
  }
  return builder.list();
}

// --- the files -------------------------------------------------------------------------------------------------

export function listJson(list: LicenseList): string {
  return `${JSON.stringify(list, null, 2)}\n`;
}

const ORIGINS: Record<Origin, string> = {
  engine: "the engine",
  rust: "Rust crate",
  npm: "npm package",
  go: "Go module",
  attribution: "attribution",
};

/** The packages' copyright file: the same entries and texts as the list, as plain text. */
export function copyrightText(list: LicenseList): string {
  const rule = "-".repeat(78);
  const out: string[] = [
    "KoeCode",
    "© 2026 Think Big Labs",
    "License: GPL-3.0-or-later. The text is the one the engine's entry names.",
    "",
    "The software of others this package carries, with its licenses. The app shows the same list in Help ›",
    "Licenses. Each entry names its license texts, which follow the list.",
    "",
  ];
  for (const entry of list.entries) {
    out.push(rule, `${entry.name}${entry.version === "" ? "" : ` ${entry.version}`}`);
    out.push(`License: ${entry.license}`);
    if (entry.copyright !== "") out.push(...entry.copyright.split("\n").map((line, i) => `${i === 0 ? "Copyright: " : "           "}${line}`));
    if (entry.attribution !== undefined) out.push(`Attribution: ${entry.attribution.replace(/\n/g, "\n             ")}`);
    out.push(`Origin: ${ORIGINS[entry.origin]} (${entry.source})${entry.delivery === "downloaded" ? ", downloaded by the app when used" : ""}`);
    if (entry.url !== undefined) out.push(`URL: ${entry.url}`);
    out.push(`Texts: ${entry.texts.map((key) => `[${key}] ${list.texts[key]!.title}`).join(", ")}`);
  }
  out.push(rule, "", "LICENSE TEXTS", "");
  for (const [key, text] of Object.entries(list.texts)) {
    out.push("=".repeat(78), `[${key}] ${text.title}`, "=".repeat(78), "", text.text);
  }
  return `${out.join("\n").trimEnd()}\n`;
}

/** What differs between two lists, for the message of a stale list. */
export function differences(current: LicenseList | null, fresh: LicenseList): string[] {
  if (current === null) return ["there is no list"];
  const id = (e: LicenseEntry) => `${e.name} ${e.version}`.trim();
  const before = new Map(current.entries.map((e) => [`${e.origin} ${id(e)}`, e]));
  const after = new Map(fresh.entries.map((e) => [`${e.origin} ${id(e)}`, e]));
  const out: string[] = [];
  for (const [key, e] of after) if (!before.has(key)) out.push(`new: ${ORIGINS[e.origin]} ${id(e)}`);
  for (const [key, e] of before) if (!after.has(key)) out.push(`gone: ${ORIGINS[e.origin]} ${id(e)}`);
  for (const [key, e] of after) {
    const old = before.get(key);
    if (old !== undefined && JSON.stringify(old) !== JSON.stringify(e)) out.push(`changed: ${ORIGINS[e.origin]} ${id(e)}`);
  }
  if (out.length === 0) out.push("the texts or their order changed");
  return out;
}

/**
 * Compares the files with a freshly generated list: null when they are up to date, otherwise the message that
 * says what is not.
 */
export function staleness(fresh: LicenseList, listText: string | null, copyright: string | null): string | null {
  const freshJson = listJson(fresh);
  if (listText === freshJson && copyright === copyrightText(fresh)) return null;
  let current: LicenseList | null = null;
  try {
    current = listText === null ? null : (JSON.parse(listText) as LicenseList);
  } catch {
    current = null;
  }
  const diff = listText === freshJson ? [`${COPYRIGHT_FILE} is not the list's`] : differences(current, fresh);
  const shown = diff.slice(0, 20);
  if (diff.length > shown.length) shown.push(`… and ${diff.length - shown.length} more`);
  return [
    "the third-party license list is not up to date with the lockfiles and attribution files:",
    ...shown.map((line) => `  ${line}`),
    "run `node scripts/licenses.ts` and commit both files",
  ].join("\n");
}

// --- reading the sources of this tree ---------------------------------------------------------------------------

function readJson(path: string): unknown {
  return existsSync(path) ? JSON.parse(readFileSync(path, "utf8")) : null;
}

function run(command: string, args: readonly string[], cwd: string, env: Record<string, string> = {}): string {
  try {
    return execFileSync(command, args, { cwd, env: { ...process.env, ...env }, encoding: "utf8", maxBuffer: 256 * 1024 * 1024, stdio: ["ignore", "pipe", "pipe"] });
  } catch (error) {
    const e = error as { stderr?: string; message: string };
    throw new LicenseError(`${command} ${args.join(" ")} failed: ${(e.stderr ?? e.message).trim()}`);
  }
}

/** The sources of the desktop tree at `desktop` (with ../engine next to it). */
export function readSources(desktop: string, textsDir: string = DEFAULT_TEXTS_DIR): Sources {
  const daemon = join(desktop, "..", "engine");
  const metadata = JSON.parse(
    run("cargo", ["metadata", "--locked", "--format-version", "1", ...RUST_TARGETS.flatMap((t) => ["--filter-platform", t])], desktop),
  ) as CargoMetadata;
  const lock = JSON.parse(readFileSync(join(desktop, "package-lock.json"), "utf8")) as { packages: Record<string, LockPackage> };
  if (!existsSync(join(desktop, "node_modules"))) throw new LicenseError("no node_modules: run `npm ci` first");
  const modules = new Map<string, GoModule>();
  for (const arch of GO_ARCHES) {
    const out = run("go", ["list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}", "./cmd/koecode"], daemon, {
      GOOS: "linux",
      GOARCH: arch,
      CGO_ENABLED: "0",
      GOFLAGS: "-mod=readonly",
    });
    for (const line of out.split("\n")) {
      const [path, version, dir] = line.split("\t");
      if (path === undefined || path === "" || version === undefined || dir === undefined) continue;
      if (dir === "") throw new LicenseError(`Go module ${path} ${version} is not downloaded (go mod download)`);
      modules.set(`${path}@${version}`, { path, version, dir });
    }
  }
  const goMod = readFileSync(join(daemon, "go.mod"), "utf8");
  const goVersion = /^toolchain\s+(\S+)/m.exec(goMod)?.[1] ?? `go${/^go\s+(\S+)/m.exec(goMod)?.[1] ?? ""}`;
  const goroot = run("go", ["env", "GOROOT"], daemon).trim();
  const attributions = new Map<string, string>();
  for (const file of attributionFiles(desktop)) attributions.set(file, readFileSync(join(desktop, file), "utf8"));
  const sortById = (a: FoundPackage, b: FoundPackage) => compare(`${a.name}@${a.version}`, `${b.name}@${b.version}`);
  return {
    rust: rustPackages(metadata).sort(sortById),
    npm: npmPackages(lock, desktop).sort(sortById),
    go: goPackages([...modules.values()], join(desktop, "..")).sort(sortById),
    engineDir: daemon,
    goStd: { version: goVersion, dir: goroot },
    attributions,
    standard: readStandardTexts(textsDir),
  };
}

function readIfExists(path: string): string | null {
  return existsSync(path) ? readFileSync(path, "utf8") : null;
}

const USAGE = "usage: node scripts/licenses.ts [--check]";

/** The script: exit code 0, 1 (the sources, or a stale list with --check) or 2 (the arguments). */
export function main(argv: readonly string[], desktop: string = join(scriptDir, ".."), sources?: () => Sources): number {
  if (argv.length > 1 || (argv.length === 1 && argv[0] !== "--check")) {
    console.error(`licenses: unknown arguments ${argv.join(" ")}\n${USAGE}`);
    return 2;
  }
  const check = argv[0] === "--check";
  let list: LicenseList;
  try {
    list = generate(sources === undefined ? readSources(desktop) : sources());
  } catch (error) {
    if (!(error instanceof LicenseError)) throw error;
    console.error(`licenses: ${error.message}`);
    return 1;
  }
  const listPath = join(desktop, LIST_FILE);
  const copyrightPath = join(desktop, COPYRIGHT_FILE);
  const summary = `${list.entries.length} entries, ${Object.keys(list.texts).length} license texts`;
  if (check) {
    const stale = staleness(list, readIfExists(listPath), readIfExists(copyrightPath));
    if (stale !== null) {
      console.error(`licenses: ${stale}`);
      return 1;
    }
    console.log(`licenses: up to date (${summary})`);
    return 0;
  }
  mkdirSync(dirname(listPath), { recursive: true });
  mkdirSync(dirname(copyrightPath), { recursive: true });
  writeFileSync(listPath, listJson(list));
  writeFileSync(copyrightPath, copyrightText(list));
  console.log(`licenses: ${relative(desktop, listPath)} and ${relative(desktop, copyrightPath)} (${summary})`);
  return 0;
}

if (process.argv[1] !== undefined && basename(process.argv[1]) === "licenses.ts") {
  process.exitCode = main(process.argv.slice(2));
}
