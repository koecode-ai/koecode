// @vitest-environment node
/**
 * The Mac's Monaco is not copied into `desktop/`, and the build has it.
 *
 * - Under `desktop/`, outside the build's outputs (git-ignored: node_modules, dist, target, src-tauri/gen and
 *   src-tauri/binaries), there are 0 files of Monaco: no `monaco-editor.html`, `monaco-diff.html`, `vs/` (a folder
 *   with `loader.js`) nor `editor.main.js`, and no `monaco-editor` package in the lockfile.
 * - A Vite build with the plugin has the Mac's resources in its output's `monaco/`, byte for byte; the dev server
 *   answers them under `/monaco/` and nothing outside them; and the app's Vite config has the plugin.
 */
import { mkdtempSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { request } from "node:http";
import { tmpdir } from "node:os";
import { join, relative, resolve } from "node:path";
import { build, createServer, loadConfigFromFile } from "vite";
import { afterAll, describe, expect, it } from "vitest";
import { MONACO_PATH } from "../src/monaco/monacoPages";
import { MAC_MONACO_RESOURCES, MONACO_OUTPUT_PATH, monacoFileFor, monacoResources } from "../vite/monacoResources";

const DESKTOP = resolve(import.meta.dirname, "..", "..", "..");
/** The build's outputs, ignored by git (desktop/.gitignore). */
const OUTPUTS = new Set(["node_modules", "dist", "target", ".git"]);
const TAURI_OUTPUTS = new Set(["src-tauri/gen", "src-tauri/binaries"]);
const MONACO_NAMES = new Set(["monaco-editor.html", "monaco-diff.html", "editor.main.js"]);

const temporary: string[] = [];
afterAll(() => {
  for (const dir of temporary) rmSync(dir, { recursive: true, force: true });
});

function tempDir(): string {
  const dir = mkdtempSync(join(tmpdir(), "koe-monaco-"));
  temporary.push(dir);
  return dir;
}

/** The status of a GET of `path` exactly as written, without the URL normalization fetch does. */
function rawStatus(base: string, path: string): Promise<number> {
  return new Promise((done, fail) => {
    const call = request(`${base}${path}`, (response) => {
      response.resume();
      done(response.statusCode ?? 0);
    });
    call.path = path;
    call.on("error", fail);
    call.end();
  });
}

/** Every file under `dir`, relative to it. */
function filesOf(dir: string, skip: (path: string, name: string) => boolean = () => false): string[] {
  const out: string[] = [];
  const walk = (current: string) => {
    for (const name of readdirSync(current)) {
      const path = join(current, name);
      if (skip(relative(dir, path), name)) continue;
      if (statSync(path).isDirectory()) walk(path);
      else out.push(relative(dir, path));
    }
  };
  walk(dir);
  return out.sort();
}

describe("the Mac's Monaco, not a copy", () => {
  it("has 0 files of Monaco under desktop/ outside the build's outputs", () => {
    const files = filesOf(DESKTOP, (path, name) => OUTPUTS.has(name) || TAURI_OUTPUTS.has(path));
    expect(files.length).toBeGreaterThan(100);
    const monaco = files.filter((file) => {
      const parts = file.split(/[\\/]/);
      const name = parts.at(-1)!;
      return MONACO_NAMES.has(name) || (name === "loader.js" && parts.at(-2) === "vs");
    });
    expect(monaco).toEqual([]);
  });

  it("downloads no other Monaco: no monaco-editor package in the lockfile", () => {
    const lock = JSON.parse(readFileSync(join(DESKTOP, "package-lock.json"), "utf8")) as { packages: object };
    expect(Object.keys(lock.packages).filter((name) => /monaco/i.test(name))).toEqual([]);
  });

  it("takes ../apple/Shared/Monaco/Resources, and the window reaches it where the plugin puts it", () => {
    expect(relative(DESKTOP, MAC_MONACO_RESOURCES)).toBe(join("..", "apple", "Shared", "Monaco", "Resources"));
    expect(MONACO_OUTPUT_PATH).toBe(MONACO_PATH);
  });

  it("the app's Vite config has the plugin", async () => {
    const loaded = await loadConfigFromFile(
      { command: "build", mode: "production" },
      join(DESKTOP, "app", "vite.config.ts"),
      undefined,
      "silent",
    );
    const names = (loaded?.config.plugins ?? []).flat(5).map((plugin) => (plugin as { name?: string } | null)?.name);
    expect(names).toContain("koe-monaco-resources");
  });

  it("the build's output has the Mac's resources, byte for byte", async () => {
    const root = tempDir();
    writeFileSync(join(root, "index.html"), "<!doctype html><title>t</title><script type=module>1</script>");
    const outDir = join(root, "out");
    await build({
      root,
      configFile: false,
      logLevel: "silent",
      plugins: [monacoResources()],
      build: { outDir, emptyOutDir: true },
    });

    const mac = filesOf(MAC_MONACO_RESOURCES);
    const output = filesOf(join(outDir, MONACO_PATH));
    expect(output).toEqual(mac);
    expect(output).toContain("monaco-editor.html");
    expect(output).toContain("monaco-diff.html");
    expect(output).toContain(join("vs", "loader.js"));
    for (const file of ["monaco-editor.html", "monaco-diff.html", join("vs", "loader.js")]) {
      expect(readFileSync(join(outDir, MONACO_PATH, file)).equals(readFileSync(join(MAC_MONACO_RESOURCES, file)))).toBe(
        true,
      );
    }
    for (const file of mac) {
      expect(statSync(join(outDir, MONACO_PATH, file)).size).toBe(statSync(join(MAC_MONACO_RESOURCES, file)).size);
    }
  });

  it("a build fails, naming the folder, when the Mac's resources are not there", async () => {
    const root = tempDir();
    writeFileSync(join(root, "index.html"), "<!doctype html><title>t</title>");
    await expect(
      build({
        root,
        configFile: false,
        logLevel: "silent",
        plugins: [monacoResources({ resources: join(root, "missing") })],
        build: { outDir: join(root, "out") },
      }),
    ).rejects.toThrow(/missing/);
  });

  it("the dev server answers /monaco/ from the Mac's folder, and nothing outside it", async () => {
    const root = tempDir();
    writeFileSync(join(root, "index.html"), "<!doctype html><title>t</title>");
    const server = await createServer({
      root,
      configFile: false,
      logLevel: "silent",
      plugins: [monacoResources()],
      server: { port: 0, host: "127.0.0.1" },
    });
    await server.listen();
    try {
      const address = server.httpServer!.address();
      const base = `http://127.0.0.1:${typeof address === "object" && address ? address.port : 0}`;

      const editor = await fetch(`${base}/monaco/monaco-editor.html`);
      expect(editor.status).toBe(200);
      expect(editor.headers.get("content-type")).toContain("text/html");
      expect(await editor.text()).toBe(readFileSync(join(MAC_MONACO_RESOURCES, "monaco-editor.html"), "utf8"));

      const loader = await fetch(`${base}/monaco/vs/loader.js?v=1`);
      expect(loader.status).toBe(200);
      expect(loader.headers.get("content-type")).toContain("text/javascript");

      expect((await fetch(`${base}/monaco/vs/nope.js`)).status).toBe(404);
      expect((await fetch(`${base}/monaco/vs`)).status).toBe(404);
      // apple/Shared/Monaco/MonacoBridge.swift exists, one folder up. Sent as it is (fetch would normalize the dots).
      for (const path of ["/monaco/../MonacoBridge.swift", "/monaco/%2e%2e/MonacoBridge.swift", "/monaco/vs/../../MonacoBridge.swift"]) {
        expect(await rawStatus(base, path)).toBe(404);
      }
    } finally {
      await server.close();
    }
  });

  it("never maps a path outside the folder", () => {
    const resources = MAC_MONACO_RESOURCES;
    expect(monacoFileFor(resources, "monaco-diff.html")).toBe(join(resources, "monaco-diff.html"));
    expect(monacoFileFor(resources, "vs/../monaco-diff.html")).toBe(join(resources, "monaco-diff.html"));
    expect(monacoFileFor(resources, "../MonacoBridge.swift")).toBeUndefined();
    expect(monacoFileFor(resources, "%2e%2e/MonacoBridge.swift")).toBeUndefined();
    expect(monacoFileFor(resources, "/etc/passwd")).toBeUndefined();
    expect(monacoFileFor(resources, "%E0%A4%A")).toBeUndefined();
    expect(monacoFileFor(resources, "")).toBeUndefined();
  });
});
