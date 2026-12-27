import { resolve } from "node:path";
import { engineTexts } from "@koe/shell/vite/engine-texts";
import { defineProject } from "vitest/config";
import { guidePages } from "./vite/guide";
import { texts } from "@koe/texts/vite";

const desktop = resolve(import.meta.dirname, "..", "..");

export default defineProject({
  // The guide's pages and index, generated from its one source (../../assets/guide), and the engine's texts
  // (@koe/shell), from theirs (../../assets/texts), as in the app's vite.config.ts.
  plugins: [guidePages(), engineTexts(), texts()],
  // The guide's illustrations are the Mac's (apple/Shared/Assets.xcassets/Guide), outside desktop/, as in the app's
  // vite.config.ts.
  server: { fs: { allow: [desktop, resolve(desktop, "..", "protocol", "clients", "typescript"), resolve(desktop, "..", "apple", "Shared", "Assets.xcassets", "Guide"), resolve(desktop, "..", "apple", "Shared", "Assets.xcassets", "koecode-icon.imageset")] } },
  test: {
    name: "distribution",
    environment: "jsdom",
    include: ["test/**/*.test.{ts,tsx}"],
  },
});
