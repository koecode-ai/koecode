import { resolve } from "node:path";
import { engineTexts } from "@koe/shell/vite/engine-texts";
import { defineProject } from "vitest/config";
import { texts } from "@koe/texts/vite";

const desktop = resolve(import.meta.dirname, "..", "..");

export default defineProject({
  // The interface texts (@koe/texts) and the engine's texts (@koe/shell's renderer), generated from the common catalog (../../assets/texts), as in the
  // app's vite.config.ts.
  plugins: [engineTexts(), texts()],
  // «Vincula tu móvil»'s badges and illustration are the common source's (../assets/mobile-apps), outside desktop/.
  server: { fs: { allow: [desktop, resolve(desktop, "..", "assets", "mobile-apps")] } },
  test: {
    name: "engines",
    environment: "jsdom",
    include: ["test/**/*.test.{ts,tsx}"],
    setupFiles: ["../shell/test/reducedMotion.setup.ts"],
  },
});
