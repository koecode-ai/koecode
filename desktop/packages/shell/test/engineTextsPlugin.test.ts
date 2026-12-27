// @vitest-environment node
/*
 * vite/engineTexts.ts, the plugin that generates the engine's texts from the common catalog (assets/texts): what it
 * hands the window, that `vite` dev generates them again when the catalog or texts.yaml changes, and that a catalog
 * the generator refuses, or a machine without Go, fails the build with a message that says why.
 */
import { cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, relative } from "node:path";
import type { ViteDevServer } from "vite";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  ENGINE_TEXTS_CACHE,
  ENGINE_TEXTS_GENERATOR,
  engineTexts,
  engineTextsInputs,
  engineTextsModuleCode,
  generateEngineTexts,
} from "../vite/engineTexts";

const scratch: string[] = [];

afterEach(() => {
  for (const dir of scratch.splice(0)) rmSync(dir, { recursive: true, force: true });
});

/** The repository the catalog reads (assets/texts → the root). */
const REPOSITORY = join(ENGINE_TEXTS_GENERATOR, "..", "..");

/**
 * A copy of what the generator reads, laid out as in the repository: its Go module and source, the guide's index
 * (the catalog's platforms) and the engine's texts.yaml. Returns the copy's generator.
 */
function catalogCopy(): string {
  const root = mkdtempSync(join(tmpdir(), "koe-engine-texts-"));
  scratch.push(root);
  const generator = join(root, "assets", "texts");
  cpSync(ENGINE_TEXTS_GENERATOR, generator, { recursive: true, filter: (file) => !relative(ENGINE_TEXTS_GENERATOR, file).startsWith("testdata") });
  for (const file of [join("assets", "guide", "source", "index.json"), join("protocol", "schema", "koewire", "texts.yaml")]) {
    mkdirSync(dirname(join(root, file)), { recursive: true });
    cpSync(join(REPOSITORY, file), join(root, file));
  }
  return generator;
}

describe("the engine's texts' Vite plugin", () => {
  it("generates the desktop's table in en and es and leaves nothing behind in its cache", () => {
    const cache = mkdtempSync(join(tmpdir(), "koe-engine-texts-cache-"));
    scratch.push(cache);
    const table = generateEngineTexts({ cache });
    expect(table.en["engine_text_permission_write_file"]).toBe("Write file");
    expect(table.es["engine_text_permission_write_file"]).toBe("Escribir archivo");
    expect(Object.keys(table.es)).toEqual(Object.keys(table.en));
    expect(Object.keys(table.en).every((key) => key.startsWith("engine_text_"))).toBe(true);
    expect(readdirSync(cache)).toEqual([]);
    expect(engineTextsModuleCode(table)).toMatch(/^export const en = \{.*\};\nexport const es = \{.*\};\n$/s);
  });

  it("keeps its cache in the git-ignored node_modules of desktop/ and reads the catalog and texts.yaml", () => {
    expect(ENGINE_TEXTS_CACHE).toMatch(/[/\\]desktop[/\\]node_modules[/\\]\.cache[/\\]koe-engine-texts$/);
    const [source, schema] = engineTextsInputs();
    expect(existsSync(join(source ?? "", "engine.es.arb"))).toBe(true);
    expect(schema).toBe(join(REPOSITORY, "protocol", "schema", "koewire", "texts.yaml"));
    expect(existsSync(schema ?? "")).toBe(true);
  });

  it("in dev, watches the catalog's source and texts.yaml and reloads the window when they change", () => {
    const generator = catalogCopy();
    const watched: string[] = [];
    let onChange: ((event: string, file: string) => void) | undefined;
    const module = { id: "\0virtual:koe-engine-texts" };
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
    const plugin = engineTexts({ generator });
    (plugin.configureServer as (server: ViteDevServer) => void)(server);
    expect(watched).toEqual(engineTextsInputs(generator));

    onChange?.("change", join(generator, "README.md"));
    onChange?.("change", join(generator, "source-other", "x.arb"));
    expect(send).not.toHaveBeenCalled();
    onChange?.("change", join(generator, "source", "engine.es.arb"));
    onChange?.("change", join(generator, "..", "..", "protocol", "schema", "koewire", "texts.yaml"));
    expect(invalidateModule).toHaveBeenCalledTimes(2);
    expect(send).toHaveBeenCalledWith({ type: "full-reload" });
  });

  it("fails naming assets/texts and the code when engine.es.arb lacks one", () => {
    const generator = catalogCopy();
    const arb = join(generator, "source", "engine.es.arb");
    const lines = readFileSync(arb, "utf8").split("\n");
    const kept = lines.filter((line) => !line.startsWith('  "permission_write_file":'));
    expect(kept.length).toBe(lines.length - 1);
    writeFileSync(arb, kept.join("\n"));
    expect(() => generateEngineTexts({ generator })).toThrow(/assets\/texts: source\/engine\.es\.arb: permission_write_file: missing/);
  });
});
