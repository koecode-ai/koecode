// @vitest-environment node
/**
 * The Mac's file icons in the window: the tables are the Mac's, every SVG they name is in the Mac's folder, and the
 * Vite plugin serves that folder in dev and copies it into the build (nothing of it is copied into `desktop/`).
 */
import { existsSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, relative, resolve } from "node:path";
import { build, createServer, loadConfigFromFile } from "vite";
import { afterAll, describe, expect, it } from "vitest";
import { BUNDLED_FILE_ICONS, DEFAULT_FILE_ICON, FILE_ICONS_PATH, ICON_BY_EXTENSION, ICON_BY_FILENAME } from "../src/icons/fileIconTables";
import { FILE_ICONS_OUTPUT_PATH, MAC_FILE_ICONS, fileIconFor, fileIcons } from "../vite/fileIcons";

const DESKTOP = resolve(import.meta.dirname, "..", "..", "..");
const PROVIDER = resolve(DESKTOP, "..", "apple", "Shared", "FileExplorer", "Services", "FileIconProvider.swift");

const temporary: string[] = [];
afterAll(() => {
  for (const dir of temporary) rmSync(dir, { recursive: true, force: true });
});

function tempDir(): string {
  const dir = mkdtempSync(join(tmpdir(), "koe-file-icons-"));
  temporary.push(dir);
  return dir;
}

/** A `[String: String]` dictionary literal of the Swift source, by its property name. */
function swiftTable(source: string, property: string): Record<string, string> {
  const start = source.indexOf(`static let ${property}: [String: String] = [`);
  expect(start, property).toBeGreaterThan(0);
  const body = source.slice(start, source.indexOf("\n    ]", start));
  return Object.fromEntries([...body.matchAll(/^\s*"([^"]+)": "([^"]+)",/gm)].map((m) => [m[1]!, m[2]!]));
}

describe("the file-icon tables", () => {
  const swift = readFileSync(PROVIDER, "utf8");

  it("are the Mac's FileIconProvider tables", () => {
    const byName = swiftTable(swift, "iconByFilename");
    const byExtension = swiftTable(swift, "iconByExtension");
    expect(Object.keys(byName).length).toBeGreaterThan(20);
    expect(Object.keys(byExtension).length).toBeGreaterThan(100);
    expect(ICON_BY_FILENAME).toEqual(byName);
    expect(ICON_BY_EXTENSION).toEqual(byExtension);
    expect(swift).toContain(`return .custom("${DEFAULT_FILE_ICON}")`);
  });

  it("list the SVGs of the Mac's folder as bundled", () => {
    const svgs = readdirSync(MAC_FILE_ICONS).filter((file) => file.endsWith(".svg")).map((file) => file.slice(0, -4));
    expect([...BUNDLED_FILE_ICONS].sort()).toEqual(svgs.sort());
  });

  it("name only SVGs that are in the Mac's folder, except the one the Mac also lacks (drawn as doc)", () => {
    const named = new Set([DEFAULT_FILE_ICON, ...Object.values(ICON_BY_FILENAME), ...Object.values(ICON_BY_EXTENSION)]);
    const missing = [...named].filter((icon) => !existsSync(join(MAC_FILE_ICONS, `${icon}.svg`)));
    expect(missing).toEqual(["file_type_certificate"]);
    expect(BUNDLED_FILE_ICONS.has(DEFAULT_FILE_ICON)).toBe(true);
  });
});

describe("the file-icon plugin", () => {
  it("takes ../apple/Shared/FileExplorer/Resources/FileIcons, and the window reaches it where the plugin puts it", () => {
    expect(relative(DESKTOP, MAC_FILE_ICONS)).toBe(join("..", "apple", "Shared", "FileExplorer", "Resources", "FileIcons"));
    expect(FILE_ICONS_OUTPUT_PATH).toBe(FILE_ICONS_PATH);
  });

  it("is in the app's Vite config", async () => {
    const loaded = await loadConfigFromFile({ command: "build", mode: "production" }, join(DESKTOP, "app", "vite.config.ts"), undefined, "silent");
    const names = (loaded?.config.plugins ?? []).flat(5).map((plugin) => (plugin as { name?: string } | null)?.name);
    expect(names).toContain("koe-file-icons");
  });

  it("copies the Mac's icons and their license into the build's output, byte for byte", async () => {
    const root = tempDir();
    writeFileSync(join(root, "index.html"), "<!doctype html><title>t</title><script type=module>1</script>");
    const outDir = join(root, "out");
    await build({ root, configFile: false, logLevel: "silent", plugins: [fileIcons()], build: { outDir, emptyOutDir: true } });
    const mac = readdirSync(MAC_FILE_ICONS).sort();
    const output = readdirSync(join(outDir, FILE_ICONS_PATH)).sort();
    expect(output).toEqual(mac);
    expect(output).toContain("LICENSE.txt");
    for (const file of mac) {
      expect(readFileSync(join(outDir, FILE_ICONS_PATH, file)).equals(readFileSync(join(MAC_FILE_ICONS, file))), file).toBe(true);
    }
  });

  it("fails a build, naming the folder, when the Mac's icons are not there", async () => {
    const root = tempDir();
    writeFileSync(join(root, "index.html"), "<!doctype html><title>t</title>");
    await expect(
      build({ root, configFile: false, logLevel: "silent", plugins: [fileIcons({ icons: join(root, "missing") })], build: { outDir: join(root, "out") } }),
    ).rejects.toThrow(/missing/);
  });

  it("serves /file-icons/ from the Mac's folder in dev, and nothing outside it", async () => {
    const root = tempDir();
    writeFileSync(join(root, "index.html"), "<!doctype html><title>t</title>");
    const server = await createServer({ root, configFile: false, logLevel: "silent", plugins: [fileIcons()], server: { port: 0, host: "127.0.0.1" } });
    await server.listen();
    try {
      const address = server.httpServer!.address();
      const base = `http://127.0.0.1:${typeof address === "object" && address ? address.port : 0}`;
      const swift = await fetch(`${base}/file-icons/file_type_swift.svg`);
      expect(swift.status).toBe(200);
      expect(swift.headers.get("content-type")).toContain("image/svg+xml");
      expect(await swift.text()).toBe(readFileSync(join(MAC_FILE_ICONS, "file_type_swift.svg"), "utf8"));
      expect((await fetch(`${base}/file-icons/nope.svg`)).status).toBe(404);
    } finally {
      await server.close();
    }
  });

  it("never maps a path outside the folder, nor a file that is not an icon or its license", () => {
    const icons = MAC_FILE_ICONS;
    expect(fileIconFor(icons, "default_file.svg")).toBe(join(icons, "default_file.svg"));
    expect(fileIconFor(icons, "LICENSE.txt")).toBe(join(icons, "LICENSE.txt"));
    expect(fileIconFor(icons, "../../Services/FileIconProvider.swift")).toBeUndefined();
    expect(fileIconFor(icons, "%2e%2e/x.svg")).toBeUndefined();
    expect(fileIconFor(icons, "/etc/passwd")).toBeUndefined();
    expect(fileIconFor(icons, "%E0%A4%A")).toBeUndefined();
    expect(fileIconFor(icons, "")).toBeUndefined();
  });
});
