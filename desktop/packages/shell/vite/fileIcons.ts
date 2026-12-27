/**
 * The Vite plugin that gives the window the Mac's file icons: the vscode-icons SVGs of
 * `apple/Shared/FileExplorer/Resources/FileIcons` (and their `LICENSE.txt`), used as they are; nothing of them is
 * copied into `desktop/`.
 *
 * - `vite` (dev, and `tauri dev` on top): the server answers `/file-icons/<name>.svg` from the Mac's folder.
 * - `vite build` (and `tauri build`): the folder is copied into the output's `file-icons/`, which is outside git.
 *
 * The app's vite.config.ts adds it next to the Monaco one: `plugins: [react(), monacoResources(), fileIcons()]`.
 */
import { createReadStream, existsSync, statSync } from "node:fs";
import { cp } from "node:fs/promises";
import { dirname, join, relative, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";
import type { Plugin } from "vite";

/**
 * Where the icons go in the window: src/icons/fileIconTables.ts's `FILE_ICONS_PATH`, repeated here because Node
 * loads this file on its own when Vite reads its config (a test checks they match).
 */
export const FILE_ICONS_OUTPUT_PATH = "file-icons/";

/** The Mac's icons, from this file: desktop/packages/shell/vite → the monorepo's apple/. */
export const MAC_FILE_ICONS = resolve(
  dirname(fileURLToPath(import.meta.url)),
  "..",
  "..",
  "..",
  "..",
  "apple",
  "Shared",
  "FileExplorer",
  "Resources",
  "FileIcons",
);

const CONTENT_TYPES: Readonly<Record<string, string>> = {
  ".svg": "image/svg+xml",
  ".txt": "text/plain; charset=utf-8",
};

export interface FileIconsOptions {
  /** The folder to take; the Mac's by default (the tests give another). */
  icons?: string;
}

/** Copies the icons into `outDir/file-icons/`. */
export async function copyFileIcons(outDir: string, icons = MAC_FILE_ICONS): Promise<void> {
  await cp(icons, join(outDir, FILE_ICONS_OUTPUT_PATH), { recursive: true });
}

/** The file of `icons` that `/file-icons/<path>` names, or `undefined` if it is outside it, not a file or not served. */
export function fileIconFor(icons: string, urlPath: string): string | undefined {
  let path: string;
  try {
    path = decodeURIComponent(urlPath.split(/[?#]/)[0]!);
  } catch {
    return undefined;
  }
  const file = resolve(icons, `.${sep}${path}`);
  const inside = relative(icons, file);
  if (inside === "" || inside.startsWith("..") || resolve(icons, inside) !== file) return undefined;
  if (!Object.keys(CONTENT_TYPES).some((extension) => file.endsWith(extension))) return undefined;
  return existsSync(file) && statSync(file).isFile() ? file : undefined;
}

export function fileIcons(options: FileIconsOptions = {}): Plugin {
  const icons = options.icons ?? MAC_FILE_ICONS;
  const mount = `/${FILE_ICONS_OUTPUT_PATH}`;
  let outDir = "";
  let building = false;
  return {
    name: "koe-file-icons",
    configResolved(config) {
      outDir = resolve(config.root, config.build.outDir);
      building = config.command === "build";
    },
    buildStart() {
      if (!existsSync(join(icons, "default_file.svg"))) {
        this.error(`the Mac's file icons are not at ${icons} (default_file.svg, file_type_*.svg)`);
      }
    },
    configureServer(server) {
      server.middlewares.use((request, response, next) => {
        const url = request.url ?? "";
        if (!url.startsWith(mount)) return next();
        const file = fileIconFor(icons, url.slice(mount.length));
        if (!file) {
          response.statusCode = 404;
          response.end();
          return;
        }
        const type = Object.entries(CONTENT_TYPES).find(([extension]) => file.endsWith(extension))?.[1];
        response.setHeader("Content-Type", type ?? "application/octet-stream");
        createReadStream(file).pipe(response);
      });
    },
    async writeBundle(output) {
      if (building) await copyFileIcons(output.dir ?? outDir, icons);
    },
  };
}
