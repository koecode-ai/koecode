/**
 * The Vite plugin that gives the window the KoeCode guide: the one source of the monorepo, `assets/guide/source`,
 * rendered for the desktop by the guide's generator (`go run ./cmd/guide generate -target desktop`, from
 * `assets/guide`). Nothing of the guide is written in `desktop/`: the pages and their index are generated on every
 * build, into a folder under the git-ignored `desktop/node_modules/.cache/koe-guide/`, and handed to the window as
 * the module `virtual:koe-guide` (src/guide.ts reads it).
 *
 * - `vite build` (and `tauri build`): the guide is generated once; a source the generator refuses fails the build
 *   with the generator's own message.
 * - `vite` (dev, and `tauri dev` on top) and Vitest: the server watches `assets/guide/source`; a change generates the
 *   guide again and reloads the window.
 *
 * Go comes from `KOE_GO`, else `go` on the PATH: the desktop already needs it for its engine (scripts/build-engine.sh).
 * Without it the build fails and says so. The app's vite.config.ts and the Vitest configs that load the guide add it:
 * `plugins: [react(), monacoResources(), fileIcons(), guidePages()]`.
 */
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync } from "node:fs";
import { dirname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import type { Plugin } from "vite";

/** The module the window imports the guide from. */
export const GUIDE_MODULE = "virtual:koe-guide";
const RESOLVED_GUIDE_MODULE = `\0${GUIDE_MODULE}`;

const desktop = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..", "..");

/** The guide's Go module (its generator), from this file: desktop/packages/distribution/vite → the monorepo's assets/. */
export const GUIDE_GENERATOR = resolve(desktop, "..", "assets", "guide");

/** The guide's source: the only place its pages are written. */
export const GUIDE_SOURCE = join(GUIDE_GENERATOR, "source");

/** Where the generator writes (each run its own folder, removed once read): ignored by git and by the guide's check. */
export const GUIDE_CACHE = join(desktop, "node_modules", ".cache", "koe-guide");

/** The generated guide: `guide-index.json` as it is, and every page's Markdown by `<page>.<language>`. */
export interface GeneratedGuide {
  readonly index: unknown;
  readonly pages: Readonly<Record<string, string>>;
}

/** A generated page's file name: `guide-<page>.<language>.md`. */
const PAGE_FILE = /^guide-([a-z0-9-]+)\.([a-z]{2})\.md$/;
const INDEX_FILE = "guide-index.json";

export interface GuidePagesOptions {
  /** The guide's Go module; the monorepo's by default (the tests give another). */
  generator?: string;
  /** The Go to run; `KOE_GO`, else `go` on the PATH, by default. */
  go?: string;
  /** Where the runs' folders go; GUIDE_CACHE by default. */
  cache?: string;
}

/** Reads what the generator wrote in `dir`. */
export function readGeneratedGuide(dir: string): GeneratedGuide {
  const pages: Record<string, string> = {};
  for (const name of readdirSync(dir).sort()) {
    const match = PAGE_FILE.exec(name);
    if (match !== null) pages[`${match[1]}.${match[2]}`] = readFileSync(join(dir, name), "utf8");
  }
  return { index: JSON.parse(readFileSync(join(dir, INDEX_FILE), "utf8")) as unknown, pages };
}

/** Runs the generator for the desktop and returns its output; throws with the generator's message if it refuses. */
export function generateGuide(options: GuidePagesOptions = {}): GeneratedGuide {
  const generator = options.generator ?? GUIDE_GENERATOR;
  const go = options.go ?? (process.env["KOE_GO"] || "go");
  const cache = options.cache ?? GUIDE_CACHE;
  mkdirSync(cache, { recursive: true });
  const out = mkdtempSync(join(cache, "run-"));
  try {
    try {
      execFileSync(go, ["run", "./cmd/guide", "generate", "-target", "desktop", "-source", join(generator, "source"), "-out", out], {
        cwd: generator,
        // The generator is the standard library only, built with the Go at hand: nothing is downloaded.
        env: { ...process.env, GOTOOLCHAIN: "local", GOPROXY: "off" },
        stdio: ["ignore", "ignore", "pipe"],
        encoding: "utf8",
      });
    } catch (error) {
      const failure = error as NodeJS.ErrnoException & { stderr?: string };
      if (failure.code === "ENOENT") {
        throw new Error(`the guide needs Go to be generated, and '${go}' was not found: install Go or set KOE_GO (desktop/docs/development.md)`);
      }
      throw new Error(`the guide's generator (${generator}) failed:\n${failure.stderr ?? failure.message}`);
    }
    return readGeneratedGuide(out);
  } finally {
    rmSync(out, { recursive: true, force: true });
  }
}

/** The module's code: the index and the pages as data. */
export function guideModuleCode(guide: GeneratedGuide): string {
  return `export const index = ${JSON.stringify(guide.index)};\nexport const pages = ${JSON.stringify(guide.pages)};\n`;
}

export function guidePages(options: GuidePagesOptions = {}): Plugin {
  const source = join(options.generator ?? GUIDE_GENERATOR, "source");
  let generated: GeneratedGuide | undefined;
  const inSource = (file: string): boolean => {
    const inside = relative(source, file);
    return inside !== "" && !inside.startsWith("..");
  };
  return {
    name: "koe-guide",
    resolveId(id) {
      return id === GUIDE_MODULE ? RESOLVED_GUIDE_MODULE : undefined;
    },
    load(id) {
      if (id !== RESOLVED_GUIDE_MODULE) return undefined;
      let guide: GeneratedGuide;
      try {
        guide = generated ??= generateGuide(options);
      } catch (error) {
        return this.error((error as Error).message);
      }
      return guideModuleCode(guide);
    },
    configureServer(server) {
      server.watcher.add(source);
      server.watcher.on("all", (_event, file) => {
        if (!inSource(file)) return;
        generated = undefined;
        const module = server.moduleGraph.getModuleById(RESOLVED_GUIDE_MODULE);
        if (module === undefined) return;
        server.moduleGraph.invalidateModule(module);
        server.ws.send({ type: "full-reload" });
      });
    },
  };
}
