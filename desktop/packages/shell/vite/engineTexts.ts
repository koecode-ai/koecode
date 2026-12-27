/**
 * The Vite plugin that gives the window the engine's texts: the template of every code of the engine's catalog, in
 * each of the app's languages, as the common catalog of the monorepo generates it for the desktop
 * (`go run ./cmd/texts engine -target desktop`, from `assets/texts`): the English from
 * `protocol/schema/koewire/texts.yaml`, the Spanish from `assets/texts/source/engine.es.arb`. Nothing of the table is written
 * in `desktop/`: it is generated on every build, into a folder under the git-ignored
 * `desktop/node_modules/.cache/koe-engine-texts/` that is removed once read, and handed to the window as the module
 * `virtual:koe-engine-texts` (src/engineText.ts reads it).
 *
 * - `vite build` (and `tauri build`): the table is generated once; a catalog the generator refuses (a code without its
 *   Spanish, for example) fails the build with the generator's own lines, each after `assets/texts:`.
 * - `vite` (dev, and `tauri dev` on top) and Vitest: the server watches `assets/texts/source` and `texts.yaml`; a
 *   change generates the table again and reloads the window.
 *
 * Go comes from `KOE_GO`, else `go` on the PATH, as for the guide (@koe/distribution's vite/guide.ts). Every config
 * whose modules reach @koe/shell adds it: the app's vite.config.ts and vitest.config.ts, and the Vitest configs of
 * the packages that depend on @koe/shell.
 */
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync } from "node:fs";
import { dirname, isAbsolute, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import type { Plugin } from "vite";

/** The module the window imports the engine's texts from. */
export const ENGINE_TEXTS_MODULE = "virtual:koe-engine-texts";
const RESOLVED_ENGINE_TEXTS_MODULE = `\0${ENGINE_TEXTS_MODULE}`;

const desktop = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..", "..");

/** The catalog's Go module (its generator), from this file: desktop/packages/shell/vite → the monorepo's assets/. */
export const ENGINE_TEXTS_GENERATOR = resolve(desktop, "..", "assets", "texts");

/** Where the generator writes (each run its own folder, removed once read): ignored by git. */
export const ENGINE_TEXTS_CACHE = join(desktop, "node_modules", ".cache", "koe-engine-texts");

/** The languages the window needs a table of: those of @koe/texts. */
export const ENGINE_TEXT_LANGUAGES = ["en", "es"] as const;

/** The generated table: `engine_text_<code>` → template, by language. */
export type GeneratedEngineTexts = Readonly<Record<(typeof ENGINE_TEXT_LANGUAGES)[number], Readonly<Record<string, string>>>>;

export interface EngineTextsOptions {
  /** The catalog's Go module; the monorepo's by default (the tests give a copy). */
  generator?: string;
  /** The Go to run; `KOE_GO`, else `go` on the PATH, by default. */
  go?: string;
  /** Where the runs' folders go; ENGINE_TEXTS_CACHE by default. */
  cache?: string;
}

/** The repository the generator reads: two folders above its module (assets/texts → the root). */
function repositoryOf(generator: string): string {
  return resolve(generator, "..", "..");
}

/** What the generator reads, and the dev server watches: the catalog's source and the engine's texts.yaml. */
export function engineTextsInputs(generator: string = ENGINE_TEXTS_GENERATOR): string[] {
  return [join(generator, "source"), join(repositoryOf(generator), "protocol", "schema", "koewire", "texts.yaml")];
}

/** Reads what the generator wrote in `dir`: one `<language>.json` per language. */
export function readGeneratedEngineTexts(dir: string): GeneratedEngineTexts {
  const written = new Set(readdirSync(dir));
  const table = {} as Record<(typeof ENGINE_TEXT_LANGUAGES)[number], Readonly<Record<string, string>>>;
  for (const language of ENGINE_TEXT_LANGUAGES) {
    if (!written.has(`${language}.json`)) throw new Error(`assets/texts: the engine's table has no ${language}.json`);
    table[language] = JSON.parse(readFileSync(join(dir, `${language}.json`), "utf8")) as Record<string, string>;
  }
  return table;
}

/**
 * Runs the generator for the desktop and returns the table; throws with the generator's lines, each after
 * `assets/texts:`, if it refuses the catalog.
 */
export function generateEngineTexts(options: EngineTextsOptions = {}): GeneratedEngineTexts {
  const generator = options.generator ?? ENGINE_TEXTS_GENERATOR;
  const go = options.go ?? (process.env["KOE_GO"] || "go");
  const cache = options.cache ?? ENGINE_TEXTS_CACHE;
  mkdirSync(cache, { recursive: true });
  const out = mkdtempSync(join(cache, "run-"));
  try {
    try {
      execFileSync(go, ["run", "./cmd/texts", "engine", "-target", "desktop", "-repo", repositoryOf(generator), "-out", out], {
        cwd: generator,
        // The generator is the standard library only, built with the Go at hand: nothing is downloaded.
        env: { ...process.env, GOTOOLCHAIN: "local", GOPROXY: "off" },
        stdio: ["ignore", "ignore", "pipe"],
        encoding: "utf8",
      });
    } catch (error) {
      const failure = error as NodeJS.ErrnoException & { stderr?: string };
      if (failure.code === "ENOENT") {
        throw new Error(`assets/texts: the engine's texts need Go to be generated, and '${go}' was not found: install Go or set KOE_GO`);
      }
      const lines = (failure.stderr ?? failure.message).split("\n").filter((line) => line.trim() !== "");
      throw new Error(`the engine's texts could not be generated from the catalog (${generator}):\n${lines.map((line) => `assets/texts: ${line}`).join("\n")}`);
    }
    return readGeneratedEngineTexts(out);
  } finally {
    rmSync(out, { recursive: true, force: true });
  }
}

/** The module's code: one table per language. */
export function engineTextsModuleCode(table: GeneratedEngineTexts): string {
  return ENGINE_TEXT_LANGUAGES.map((language) => `export const ${language} = ${JSON.stringify(table[language])};\n`).join("");
}

export function engineTexts(options: EngineTextsOptions = {}): Plugin {
  const inputs = engineTextsInputs(options.generator);
  let generated: GeneratedEngineTexts | undefined;
  // The file itself (texts.yaml) or one inside the folder (source/).
  const isInput = (file: string): boolean =>
    inputs.some((input) => {
      const inside = relative(input, file);
      return !inside.startsWith("..") && !isAbsolute(inside);
    });
  return {
    name: "koe-engine-texts",
    resolveId(id) {
      return id === ENGINE_TEXTS_MODULE ? RESOLVED_ENGINE_TEXTS_MODULE : undefined;
    },
    load(id) {
      if (id !== RESOLVED_ENGINE_TEXTS_MODULE) return undefined;
      let table: GeneratedEngineTexts;
      try {
        table = generated ??= generateEngineTexts(options);
      } catch (error) {
        return this.error((error as Error).message);
      }
      return engineTextsModuleCode(table);
    },
    configureServer(server) {
      server.watcher.add(inputs);
      server.watcher.on("all", (_event, file) => {
        if (!isInput(file)) return;
        generated = undefined;
        const module = server.moduleGraph.getModuleById(RESOLVED_ENGINE_TEXTS_MODULE);
        if (module === undefined) return;
        server.moduleGraph.invalidateModule(module);
        server.ws.send({ type: "full-reload" });
      });
    },
  };
}
