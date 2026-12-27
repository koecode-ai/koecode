// @vitest-environment node
/*
 * vite/texts.ts, the plugin that generates the desktop's interface texts from the common catalog (assets/texts): what
 * it hands the window, that `vite` dev generates them again when the catalog changes, and that a catalog the generator
 * refuses, or a machine without Go, fails the build with a message that names assets/texts, the file and the key. The
 * same for the voice's table (`spokenTexts()`, the catalog's area `spoken`).
 */
import { cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, relative } from "node:path";
import type { ViteDevServer } from "vite";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  SPOKEN_CACHE,
  SPOKEN_MODULE,
  TEXTS_CACHE,
  TEXTS_GENERATOR,
  generateSpoken,
  generateTexts,
  spokenModuleCode,
  spokenTexts,
  texts,
  textsInputs,
  textsModuleCode,
} from "../vite/texts";

const scratch: string[] = [];

afterEach(() => {
  for (const dir of scratch.splice(0)) rmSync(dir, { recursive: true, force: true });
});

/** The repository the catalog reads (assets/texts → the root). */
const REPOSITORY = join(TEXTS_GENERATOR, "..", "..");

/** A copy of what the generator reads, laid out as in the repository. Returns the copy's generator. */
function catalogCopy(): string {
  const root = mkdtempSync(join(tmpdir(), "koe-texts-"));
  scratch.push(root);
  const generator = join(root, "assets", "texts");
  cpSync(TEXTS_GENERATOR, generator, { recursive: true, filter: (file) => !relative(TEXTS_GENERATOR, file).startsWith("testdata") });
  for (const file of [join("assets", "guide", "source", "index.json"), join("protocol", "schema", "koewire", "texts.yaml")]) {
    mkdirSync(dirname(join(root, file)), { recursive: true });
    cpSync(join(REPOSITORY, file), join(root, file));
  }
  return generator;
}

describe("the texts' Vite plugin", () => {
  it("generates the desktop's table in en and es, with plurals as their forms, and leaves nothing in its cache", () => {
    const cache = mkdtempSync(join(tmpdir(), "koe-texts-cache-"));
    scratch.push(cache);
    const table = generateTexts({ cache });
    expect(table.en["cancel"]).toBe("Cancel");
    expect(table.es["cancel"]).toBe("Cancelar");
    expect(table.es["session_count"]).toEqual({ one: "{0} sesión", other: "{0} sesiones" });
    expect(Object.keys(table.es)).toEqual(Object.keys(table.en));
    expect(Object.keys(table.en).some((key) => key.startsWith("engine_text_"))).toBe(false);
    expect(readdirSync(cache)).toEqual([]);
    expect(textsModuleCode(table)).toMatch(/^export const en = \{.*\};\nexport const es = \{.*\};\n$/s);
  });

  it("keeps its cache in the git-ignored node_modules of desktop/ and reads the catalog's source", () => {
    expect(TEXTS_CACHE).toMatch(/[/\\]desktop[/\\]node_modules[/\\]\.cache[/\\]koe-texts$/);
    const [source] = textsInputs();
    expect(existsSync(join(source ?? "", "sessions.en.arb"))).toBe(true);
  });

  it("in dev, watches the catalog's source and reloads the window when it changes", () => {
    const generator = catalogCopy();
    const watched: string[] = [];
    let onChange: ((event: string, file: string) => void) | undefined;
    const module = { id: "\0virtual:koe-texts" };
    const invalidateModule = vi.fn();
    const send = vi.fn();
    const server = {
      watcher: {
        add: (paths: string | string[]) => watched.push(...(Array.isArray(paths) ? paths : [paths])),
        on: (_name: string, listener: (event: string, file: string) => void) => {
          onChange = listener;
        },
      },
      moduleGraph: { getModuleById: (id: string) => (id === module.id ? module : undefined), invalidateModule },
      ws: { send },
    } as unknown as ViteDevServer;
    const plugin = texts({ generator });
    (plugin.configureServer as (server: ViteDevServer) => void)(server);
    expect(watched).toEqual(textsInputs(generator));

    onChange?.("change", join(generator, "README.md"));
    onChange?.("change", join(generator, "source-other", "x.arb"));
    expect(send).not.toHaveBeenCalled();
    onChange?.("change", join(generator, "source", "sessions.es.arb"));
    expect(invalidateModule).toHaveBeenCalledTimes(1);
    expect(send).toHaveBeenCalledWith({ type: "full-reload" });
  });

  it("fails naming assets/texts, the file and the key when a language lacks one", () => {
    const generator = catalogCopy();
    const arb = join(generator, "source", "sessions.es.arb");
    const lines = readFileSync(arb, "utf8").split("\n");
    const kept = lines.filter((line) => !line.startsWith('  "session_ended":'));
    expect(kept.length).toBe(lines.length - 1);
    writeFileSync(arb, kept.join("\n"));
    expect(() => generateTexts({ generator })).toThrow(/assets\/texts: source\/sessions\.es\.arb: session_ended: missing/);
  });
});

describe("the voice's table's Vite plugin", () => {
  it("generates spoken.json for the desktop, complete in every voice language, and leaves nothing in its cache", () => {
    const cache = mkdtempSync(join(tmpdir(), "koe-spoken-cache-"));
    scratch.push(cache);
    const table = generateSpoken({ cache });
    expect(table.languages).toContain("fr");
    expect(table.texts["es"]?.["spoken_speak_now"]).toBe("Habla ahora");
    expect(table.fallback["spoken_permission_read_detail"]).toBe("I need permission to read {detail}.");
    for (const language of table.languages) expect(Object.keys(table.texts[language] ?? {})).toEqual(Object.keys(table.fallback));
    expect(table.words["es"]?.always).toContain("siempre");
    expect(table.fallbackWords.affirmative).toContain("yes");
    expect(table.numbers["cuatro"]).toBe(4);
    expect(readdirSync(cache)).toEqual([]);
    expect(spokenModuleCode(table)).toMatch(/^export default \{"languages":\[.*\};\n$/s);
  });

  it("keeps its cache in the git-ignored node_modules of desktop/", () => {
    expect(SPOKEN_CACHE).toMatch(/[/\\]desktop[/\\]node_modules[/\\]\.cache[/\\]koe-spoken$/);
  });

  it("in dev, reloads the window when a phrase of the voice changes", () => {
    const generator = catalogCopy();
    let onChange: ((event: string, file: string) => void) | undefined;
    const module = { id: `\0${SPOKEN_MODULE}` };
    const invalidateModule = vi.fn();
    const send = vi.fn();
    const server = {
      watcher: {
        add: () => undefined,
        on: (_name: string, listener: (event: string, file: string) => void) => {
          onChange = listener;
        },
      },
      moduleGraph: { getModuleById: (id: string) => (id === module.id ? module : undefined), invalidateModule },
      ws: { send },
    } as unknown as ViteDevServer;
    (spokenTexts({ generator }).configureServer as (server: ViteDevServer) => void)(server);
    onChange?.("change", join(generator, "README.md"));
    expect(send).not.toHaveBeenCalled();
    onChange?.("change", join(generator, "source", "spoken.es.arb"));
    expect(invalidateModule).toHaveBeenCalledWith(module);
    expect(send).toHaveBeenCalledWith({ type: "full-reload" });
  });

  it("fails naming assets/texts, the file and the key when Spanish lacks a phrase", () => {
    const generator = catalogCopy();
    const arb = join(generator, "source", "spoken.es.arb");
    const lines = readFileSync(arb, "utf8").split("\n");
    const kept = lines.filter((line) => !line.startsWith('  "spoken_speak_now":'));
    expect(kept.length).toBe(lines.length - 1);
    writeFileSync(arb, kept.join("\n"));
    expect(() => generateSpoken({ generator })).toThrow(/assets\/texts: source\/spoken\.es\.arb: spoken_speak_now: missing/);
  });
});
