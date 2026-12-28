/**
 * Writes the app's update manifest, the `latest.json` Tauri's updater reads, from the signed packages that
 * scripts/package.sh leaves (docs/updates.md):
 *
 *     node scripts/write-manifest.ts --base-url URL [--version V] [--pub-date DATE] [--notes TEXT] [--out FILE] DIR…
 *
 *   DIR         folders with the packages of one version: koecode_<version>_<amd64|arm64>.deb and
 *               koecode_<version>_<amd64|aarch64>.AppImage, each with its .sig next to it (the folders of
 *               scripts/package.sh: $KOECODE_BUILD_DIR/packages/<arch>/)
 *   --base-url  where the packages are published: each entry's URL is this base and the file's name. https; http
 *               only for this machine (localhost, 127.0.0.1, ::1), the local server of the package tests
 *   --version   the version to write; without it, the one version the folders have
 *   --pub-date  RFC 3339; now without it
 *   --notes     the release notes
 *   --out       the file to write; stdout without it
 *
 * The manifest has `version`, `pub_date` (and `notes`) and one entry per package and architecture,
 * `linux-<x86_64|aarch64>-<deb|appimage>`, with its URL and the text of its .sig file (the signature of Tauri's
 * updater, minisign). It fails (exit code 1), writing nothing and naming the file, when a package has no .sig, when
 * a .sig is not a signature or was made for another file or version, when two packages give the same entry, or when
 * there is no package of the version. Wrong arguments are exit code 2.
 */
import { existsSync, readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { basename, join } from "node:path";

/** Debian's architecture names and the AppImage's, to the updater's (`linux-<arch>-…`). */
const ARCHES: Readonly<Record<string, string>> = {
  amd64: "x86_64",
  arm64: "aarch64",
  x86_64: "x86_64",
  aarch64: "aarch64",
};

const SEMVER = /^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$/;
const PACKAGE = /^koecode_([^_]+)_([a-z0-9_]+)\.(deb|AppImage)$/;
const LOOPBACK = new Set(["localhost", "127.0.0.1", "[::1]"]);

export interface ManifestEntry {
  readonly url: string;
  readonly signature: string;
}

export interface Manifest {
  readonly version: string;
  readonly notes?: string;
  readonly pub_date: string;
  readonly platforms: Readonly<Record<string, ManifestEntry>>;
}

export interface ManifestOptions {
  readonly dirs: readonly string[];
  readonly baseUrl: string;
  readonly version?: string;
  readonly pubDate?: string;
  readonly notes?: string;
}

/** A problem with the packages or the arguments, said to whoever runs the script. */
export class ManifestError extends Error {}

interface Found {
  readonly file: string;
  readonly name: string;
  readonly version: string;
  readonly key: string;
}

function packagesIn(dir: string): Found[] {
  if (!existsSync(dir) || !statSync(dir).isDirectory()) throw new ManifestError(`${dir}: not a folder`);
  const found: Found[] = [];
  for (const name of readdirSync(dir).sort()) {
    const windows = /^KoeCode_([^_]+)_x64-setup\.exe$/.exec(name);
    if (windows?.[1]) {
      found.push({ file: join(dir, name), name, version: windows[1], key: "windows-x86_64" });
      continue;
    }
    const match = PACKAGE.exec(name);
    if (match === null) continue;
    const [, version, arch, kind] = match as unknown as [string, string, string, "deb" | "AppImage"];
    const updaterArch = ARCHES[arch];
    if (updaterArch === undefined) throw new ManifestError(`${join(dir, name)}: unknown architecture ${arch}`);
    found.push({ file: join(dir, name), name, version, key: `linux-${updaterArch}-${kind === "deb" ? "deb" : "appimage"}` });
  }
  return found;
}

/** The base URL, checked: https, or http on this machine. It always ends in `/`. */
function base(url: string): URL {
  let parsed: URL;
  try {
    parsed = new URL(url.endsWith("/") ? url : `${url}/`);
  } catch {
    throw new ManifestError(`--base-url is not a URL: ${url}`);
  }
  if (parsed.protocol === "https:") return parsed;
  if (parsed.protocol === "http:" && LOOPBACK.has(parsed.hostname)) return parsed;
  throw new ManifestError(`--base-url must be https (http only for this machine's test server): ${url}`);
}

/** The .sig's text, checked: a minisign signature made for `name` (and `version`, when it says one). */
function signature(sigFile: string, name: string, version: string): string {
  if (!existsSync(sigFile)) throw new ManifestError(`${sigFile}: missing (the package is not signed)`);
  const text = readFileSync(sigFile, "utf8").trim();
  const decoded = /^[A-Za-z0-9+/]+=*$/.test(text) ? Buffer.from(text, "base64").toString("utf8") : "";
  const lines = decoded.split("\n");
  const trusted = lines.find((line) => line.startsWith("trusted comment: "));
  if (!lines[0]?.startsWith("untrusted comment:") || trusted === undefined || lines.length < 4) {
    throw new ManifestError(`${sigFile}: not a signature of Tauri's updater (the base64 of a minisign signature)`);
  }
  const fields = new Map(
    trusted
      .slice("trusted comment: ".length)
      .split("\t")
      .map((field) => [field.slice(0, field.indexOf(":")), field.slice(field.indexOf(":") + 1)] as const),
  );
  const signedFile = fields.get("file");
  if (signedFile !== undefined && signedFile !== name) throw new ManifestError(`${sigFile}: signs ${signedFile}, not ${name}`);
  const signedVersion = fields.get("version");
  if ((signedVersion !== undefined || version.includes("+")) && signedVersion !== version) {
    throw new ManifestError(`${sigFile}: signs version ${signedVersion}, not ${version}`);
  }
  return text;
}

function rfc3339(date: Date): string {
  return date.toISOString().replace(/\.\d{3}Z$/, "Z");
}

/** The manifest of the packages in `dirs`. Throws {@link ManifestError} naming what is wrong. */
export function writeManifest(options: ManifestOptions, now: Date = new Date()): Manifest {
  if (options.dirs.length === 0) throw new ManifestError("no folder of packages given");
  const root = base(options.baseUrl);
  const all = options.dirs.flatMap(packagesIn);
  let version = options.version;
  if (version === undefined) {
    const versions = [...new Set(all.map((found) => found.version))].sort();
    if (versions.length !== 1) {
      throw new ManifestError(
        versions.length === 0 ? `no package (koecode_<version>_<arch>.deb or .AppImage) in ${options.dirs.join(", ")}` : `packages of several versions (${versions.join(", ")}): say which with --version`,
      );
    }
    version = versions[0] as string;
  }
  if (!SEMVER.test(version)) throw new ManifestError(`the version must be semver (1.2.3, 1.2.3-beta.1): ${version}`);
  // Published names use VERSION-BUILD. The feed and trusted comment use SemVer metadata.
  const label = version.replace(/\+(\d+)$/, "-$1");
  const packages = all.filter((found) => found.version === label || found.version === version);
  if (packages.length === 0) throw new ManifestError(`no package of version ${version} in ${options.dirs.join(", ")}`);
  let pubDate = rfc3339(now);
  if (options.pubDate !== undefined) {
    const parsed = new Date(options.pubDate);
    if (!/^\d{4}-\d{2}-\d{2}T/.test(options.pubDate) || Number.isNaN(parsed.getTime())) {
      throw new ManifestError(`--pub-date must be RFC 3339 (2026-11-17T10:00:00Z): ${options.pubDate}`);
    }
    pubDate = rfc3339(parsed);
  }

  const platforms: Record<string, ManifestEntry> = {};
  const from = new Map<string, string>();
  for (const found of [...packages].sort((a, b) => a.key.localeCompare(b.key))) {
    const other = from.get(found.key);
    if (other !== undefined) throw new ManifestError(`${found.file} and ${other} are both ${found.key}`);
    from.set(found.key, found.file);
    platforms[found.key] = {
      url: new URL(encodeURIComponent(found.name), root).href,
      signature: signature(`${found.file}.sig`, found.name, version),
    };
  }
  return {
    version,
    ...(options.notes === undefined ? {} : { notes: options.notes }),
    pub_date: pubDate,
    platforms,
  };
}

/** The arguments, as {@link writeManifest}'s options and the output file. */
export function parseArgs(argv: readonly string[]): ManifestOptions & { out?: string } {
  const dirs: string[] = [];
  const values: Record<string, string> = {};
  const flags = new Set(["--base-url", "--version", "--pub-date", "--notes", "--out"]);
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i] as string;
    if (flags.has(arg)) {
      const value = argv[i + 1];
      if (value === undefined) throw new ManifestError(`${arg} needs a value`);
      values[arg] = value;
      i++;
    } else if (arg.startsWith("-")) {
      throw new ManifestError(`unknown argument ${arg}`);
    } else {
      dirs.push(arg);
    }
  }
  const baseUrl = values["--base-url"];
  if (baseUrl === undefined) throw new ManifestError("--base-url is needed");
  if (dirs.length === 0) throw new ManifestError("no folder of packages given");
  const optional = (flag: string, key: string) => (values[flag] === undefined ? {} : { [key]: values[flag] });
  return {
    dirs,
    baseUrl,
    ...optional("--version", "version"),
    ...optional("--pub-date", "pubDate"),
    ...optional("--notes", "notes"),
    ...optional("--out", "out"),
  };
}

const USAGE = "usage: node scripts/write-manifest.ts --base-url URL [--version V] [--pub-date DATE] [--notes TEXT] [--out FILE] DIR…";

/** The script: exit code 0, 1 (the packages) or 2 (the arguments). */
export function main(argv: readonly string[], write: (text: string) => void = (text) => process.stdout.write(text)): number {
  let args: ReturnType<typeof parseArgs>;
  try {
    args = parseArgs(argv);
  } catch (error) {
    console.error(`write-manifest: ${(error as Error).message}\n${USAGE}`);
    return 2;
  }
  try {
    const manifest = writeManifest(args);
    const text = `${JSON.stringify(manifest, null, 2)}\n`;
    if (args.out === undefined) {
      write(text);
    } else {
      writeFileSync(args.out, text);
      console.error(`write-manifest: ${args.out}: ${manifest.version}, ${Object.keys(manifest.platforms).join(", ")}`);
    }
    return 0;
  } catch (error) {
    if (!(error instanceof ManifestError)) throw error;
    console.error(`write-manifest: ${error.message}`);
    return 1;
  }
}

if (process.argv[1] !== undefined && basename(process.argv[1]) === "write-manifest.ts") {
  process.exitCode = main(process.argv.slice(2));
}
