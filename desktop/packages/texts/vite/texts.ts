/**
 * The Vite plugin that gives the window its interface texts: the common catalog of the monorepo
 * (`../assets/texts/source`) as its generator writes it for the desktop (`go run ./cmd/texts generate -target
 * desktop`): one table per language, every key that reaches the desktop, a plural as the object of its forms. Nothing
 * of the table is written in `desktop/`: it is generated on every build, into a folder under the git-ignored
 * `desktop/node_modules/.cache/koe-texts/` that is removed once read, and handed to the window as the module
 * `virtual:koe-texts`, which @koe/texts reads whole (src/table.ts).
 *
 * - `vite build` (and `tauri build`): the table is generated once; a catalog the generator refuses (a key missing
 *   from a language, for example) fails the build with the generator's own lines, each after `assets/texts:`, which
 *   name the file and the key.
 * - `vite` (dev, and `tauri dev` on top) and Vitest: the server watches `assets/texts/source`; a change generates the
 *   table again and reloads the window.
 *
 * Go comes from `KOE_GO`, else `go` on the PATH, as for the guide and the engine's texts. Every config whose modules
 * reach @koe/texts adds it: the app's vite.config.ts and vitest.config.ts, and the Vitest configs of the packages.
 *
 * The voice's table comes the same way, from the catalog's area `spoken` (`go run ./cmd/texts spoken -target
 * desktop`), with its own plugin, `spokenTexts()`, and module, `virtual:koe-spoken`, under
 * `desktop/node_modules/.cache/koe-spoken/`.
 */
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync } from "node:fs";
import { dirname, isAbsolute, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import type { Plugin } from "vite";

/** The module the window imports its texts from. */
export const TEXTS_MODULE = "virtual:koe-texts";

const desktop = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..", "..");

/** The catalog's Go module (its generator), from this file: desktop/packages/texts/vite → the monorepo's assets/. */
export const TEXTS_GENERATOR = resolve(desktop, "..", "assets", "texts");

/** Where the generator writes (each run its own folder, removed once read): ignored by git. */
export const TEXTS_CACHE = join(desktop, "node_modules", ".cache", "koe-texts");

/** The languages the window needs a table of: those of @koe/texts (src/language.ts). */
export const TEXT_LANGUAGES = ["en", "es"] as const;

/** A text of the table: a string, or a plural's forms (`one`, `other`…). */
export type GeneratedText = string | Readonly<Record<string, string>>;

/** The generated tables: key → text, by language. */
export type GeneratedTexts = Readonly<Record<(typeof TEXT_LANGUAGES)[number], Readonly<Record<string, GeneratedText>>>>;

export interface TextsOptions {
  /** The catalog's Go module; the monorepo's by default (the tests give a copy). */
  generator?: string;
  /** The Go to run; `KOE_GO`, else `go` on the PATH, by default. */
  go?: string;
  /** Where the runs' folders go; TEXTS_CACHE by default. */
  cache?: string;
}

/** The repository the generator reads: two folders above its module (assets/texts → the root). */
function repositoryOf(generator: string): string {
  return resolve(generator, "..", "..");
}

/** What the generator reads, and the dev server watches: the catalog's source. */
export function textsInputs(generator: string = TEXTS_GENERATOR): string[] {
  return [join(generator, "source")];
}

/** Reads what the generator wrote in `dir`: one `<language>.json` per language. */
export function readGeneratedTexts(dir: string): GeneratedTexts {
  const written = new Set(readdirSync(dir));
  const table = {} as Record<(typeof TEXT_LANGUAGES)[number], Readonly<Record<string, GeneratedText>>>;
  for (const language of TEXT_LANGUAGES) {
    if (!written.has(`${language}.json`)) throw new Error(`assets/texts: the desktop's table has no ${language}.json`);
    table[language] = JSON.parse(readFileSync(join(dir, `${language}.json`), "utf8")) as Record<string, GeneratedText>;
  }
  return table;
}

/**
 * Runs the generator's `command` for the desktop into a folder of its own under the cache, reads what it wrote with
 * `read` and removes the folder; throws with the generator's lines, each after `assets/texts:`, if it refuses the
 * catalog. `what` names the output in the errors.
 */
function runGenerator<T>(command: string, what: string, read: (dir: string) => T, options: TextsOptions, defaultCache: string): T {
  const generator = options.generator ?? TEXTS_GENERATOR;
  const go = options.go ?? (process.env["KOE_GO"] || "go");
  const cache = options.cache ?? defaultCache;
  mkdirSync(cache, { recursive: true });
  const out = mkdtempSync(join(cache, "run-"));
  try {
    try {
      execFileSync(go, ["run", "./cmd/texts", command, "-target", "desktop", "-repo", repositoryOf(generator), "-out", out], {
        cwd: generator,
        // The generator is the standard library only, built with the Go at hand: nothing is downloaded.
        env: { ...process.env, GOTOOLCHAIN: "local", GOPROXY: "off" },
        stdio: ["ignore", "ignore", "pipe"],
        encoding: "utf8",
      });
    } catch (error) {
      const failure = error as NodeJS.ErrnoException & { stderr?: string };
      if (failure.code === "ENOENT") {
        throw new Error(`assets/texts: ${what} need Go to be generated, and '${go}' was not found: install Go or set KOE_GO`);
      }
      const lines = (failure.stderr ?? failure.message).split("\n").filter((line) => line.trim() !== "");
      throw new Error(`${what} could not be generated from the catalog (${generator}):\n${lines.map((line) => `assets/texts: ${line}`).join("\n")}`);
    }
    return read(out);
  } finally {
    rmSync(out, { recursive: true, force: true });
  }
}

/**
 * Runs the generator for the desktop and returns the tables; throws with the generator's lines, each after
 * `assets/texts:`, if it refuses the catalog.
 */
export function generateTexts(options: TextsOptions = {}): GeneratedTexts {
  return runGenerator("generate", "the texts", readGeneratedTexts, options, TEXTS_CACHE);
}

/** The module's code: one table per language. */
export function textsModuleCode(table: GeneratedTexts): string {
  return TEXT_LANGUAGES.map((language) => `export const ${language} = ${JSON.stringify(table[language])};\n`).join("");
}

/**
 * A plugin that answers `module` with `code(generate())`, generated once per build; in dev it watches `inputs` and
 * generates it again, reloading the window, when one of them changes.
 */
function generatedModule<T>(name: string, module: string, inputs: readonly string[], generate: () => T, code: (table: T) => string): Plugin {
  const resolved = `\0${module}`;
  let generated: T | undefined;
  const isInput = (file: string): boolean =>
    inputs.some((input) => {
      const inside = relative(input, file);
      return !inside.startsWith("..") && !isAbsolute(inside);
    });
  return {
    name,
    resolveId(id) {
      return id === module ? resolved : undefined;
    },
    load(id) {
      if (id !== resolved) return undefined;
      let table: T;
      try {
        table = generated ??= generate();
      } catch (error) {
        return this.error((error as Error).message);
      }
      return code(table);
    },
    configureServer(server) {
      server.watcher.add([...inputs]);
      server.watcher.on("all", (_event, file) => {
        if (!isInput(file)) return;
        generated = undefined;
        const loaded = server.moduleGraph.getModuleById(resolved);
        if (loaded === undefined) return;
        server.moduleGraph.invalidateModule(loaded);
        server.ws.send({ type: "full-reload" });
      });
    },
  };
}

export function texts(options: TextsOptions = {}): Plugin {
  return generatedModule("koe-texts", TEXTS_MODULE, textsInputs(options.generator), () => generateTexts(options), textsModuleCode);
}

// --- The voice's table -------------------------------------------------------------------------------------------

/** The module the voice imports its table from (@koe/voice, src/texts.ts). */
export const SPOKEN_MODULE = "virtual:koe-spoken";

/** Where the generator writes the voice's table (each run its own folder, removed once read): ignored by git. */
export const SPOKEN_CACHE = join(desktop, "node_modules", ".cache", "koe-spoken");

/** A language's words for answering a permission: allow once, cancel, allow for good. */
export interface GeneratedSpokenWords {
  readonly affirmative: readonly string[];
  readonly negative: readonly string[];
  readonly always: readonly string[];
}

/**
 * The voice's table, spoken.json (assets/texts/README.md, «The voice: `spoken`»): the phrases of every voice
 * language, already complete by the catalog's rule for a missing phrase, the fallback for any other code, the words
 * of each language that has them and the English ones for the rest, and the number each spoken number word names.
 */
export interface GeneratedSpoken {
  readonly languages: readonly string[];
  readonly fallback: Readonly<Record<string, string>>;
  readonly texts: Readonly<Record<string, Readonly<Record<string, string>>>>;
  readonly fallbackWords: GeneratedSpokenWords;
  readonly words: Readonly<Record<string, GeneratedSpokenWords>>;
  readonly numbers: Readonly<Record<string, number>>;
}

/** Reads what the generator wrote in `dir`: spoken.json. */
export function readGeneratedSpoken(dir: string): GeneratedSpoken {
  if (!readdirSync(dir).includes("spoken.json")) throw new Error("assets/texts: the desktop's voice has no spoken.json");
  return JSON.parse(readFileSync(join(dir, "spoken.json"), "utf8")) as GeneratedSpoken;
}

/**
 * Runs the generator of the voice's table for the desktop (`texts spoken -target desktop`) and returns it; throws
 * with the generator's lines, each after `assets/texts:`, if it refuses the catalog.
 */
export function generateSpoken(options: TextsOptions = {}): GeneratedSpoken {
  return runGenerator("spoken", "the voice's phrases", readGeneratedSpoken, options, SPOKEN_CACHE);
}

/** The module's code: the table as its default export. */
export function spokenModuleCode(table: GeneratedSpoken): string {
  return `export default ${JSON.stringify(table)};\n`;
}

/**
 * The Vite plugin that gives the voice its table, spoken.json, generated from the catalog's area `spoken` on every
 * build, as `texts()` does for the interface: the module `virtual:koe-spoken`, which @koe/voice reads (src/texts.ts).
 * Every config whose modules reach @koe/voice adds it: the app's vite.config.ts and vitest.config.ts, and the voice's
 * Vitest configs.
 */
export function spokenTexts(options: TextsOptions = {}): Plugin {
  return generatedModule("koe-spoken", SPOKEN_MODULE, textsInputs(options.generator), () => generateSpoken(options), spokenModuleCode);
}
