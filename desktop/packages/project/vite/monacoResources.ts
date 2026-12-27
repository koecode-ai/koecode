/**
 * The Vite plugin that puts the Mac's Monaco in the window. `apple/Shared/Monaco/Resources`
 * (`monaco-editor.html`, `monaco-diff.html`, `vs/`, 15 MB) is used as it is: nothing of it is copied into
 * `desktop/`, nor is its HTML touched.
 *
 * - `vite` (dev, and `tauri dev` on top): the server answers `/monaco/<file>` from the Mac's folder.
 * - `vite build` (and `tauri build`, which embeds the build): the folder is copied into the output's `monaco/`,
 *   which is outside git (`app/dist`, or `$KOECODE_BUILD_DIR/app-dist`).
 *
 * The app's vite.config.ts adds it: `plugins: [react(), monacoResources()]`.
 */
import { createReadStream, existsSync, statSync } from "node:fs";
import { cp } from "node:fs/promises";
import { dirname, extname, join, relative, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";
import type { Plugin } from "vite";

/**
 * Where the resources go in the window: src/monaco/monacoPages.ts's `MONACO_PATH`, repeated here because Node loads
 * this file on its own when Vite reads its config (a test checks they match).
 */
export const MONACO_OUTPUT_PATH = "monaco/";

/** The Mac's resources, from this file: desktop/packages/project/vite → the monorepo's apple/. */
export const MAC_MONACO_RESOURCES = resolve(
  dirname(fileURLToPath(import.meta.url)),
  "..",
  "..",
  "..",
  "..",
  "apple",
  "Shared",
  "Monaco",
  "Resources",
);

const CONTENT_TYPES: Readonly<Record<string, string>> = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".svg": "image/svg+xml",
  ".ttf": "font/ttf",
  ".woff": "font/woff",
  ".woff2": "font/woff2",
  ".png": "image/png",
  ".map": "application/json; charset=utf-8",
};

export interface MonacoResourcesOptions {
  /** The folder to take; the Mac's by default (the tests give another). */
  resources?: string;
}

/** Copies the resources into `outDir/monaco/`. */
export async function copyMonacoResources(outDir: string, resources = MAC_MONACO_RESOURCES): Promise<void> {
  await cp(resources, join(outDir, MONACO_OUTPUT_PATH), { recursive: true });
}

/** The file of `resources` that `/monaco/<path>` names, or `undefined` if it is outside it or not a file. */
export function monacoFileFor(resources: string, urlPath: string): string | undefined {
  let path: string;
  try {
    path = decodeURIComponent(urlPath.split(/[?#]/)[0]!);
  } catch {
    return undefined;
  }
  const file = resolve(resources, `.${sep}${path}`);
  const inside = relative(resources, file);
  if (inside === "" || inside.startsWith("..") || resolve(resources, inside) !== file) return undefined;
  return existsSync(file) && statSync(file).isFile() ? file : undefined;
}

export function monacoResources(options: MonacoResourcesOptions = {}): Plugin {
  const resources = options.resources ?? MAC_MONACO_RESOURCES;
  const mount = `/${MONACO_OUTPUT_PATH}`;
  let outDir = "";
  let building = false;
  return {
    name: "koe-monaco-resources",
    configResolved(config) {
      outDir = resolve(config.root, config.build.outDir);
      building = config.command === "build";
    },
    buildStart() {
      if (!existsSync(join(resources, "vs", "loader.js"))) {
        this.error(`the Mac's Monaco is not at ${resources} (monaco-editor.html, monaco-diff.html, vs/)`);
      }
    },
    configureServer(server) {
      server.middlewares.use((request, response, next) => {
        const url = request.url ?? "";
        if (!url.startsWith(mount)) return next();
        const file = monacoFileFor(resources, url.slice(mount.length));
        if (!file) {
          response.statusCode = 404;
          response.end();
          return;
        }
        response.setHeader("Content-Type", CONTENT_TYPES[extname(file)] ?? "application/octet-stream");
        createReadStream(file).pipe(response);
      });
    },
    async writeBundle(output) {
      if (building) await copyMonacoResources(output.dir ?? outDir, resources);
    },
  };
}
