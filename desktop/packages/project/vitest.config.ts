import { engineTexts } from "@koe/shell/vite/engine-texts";
import { defineProject } from "vitest/config";
import { texts } from "@koe/texts/vite";

export default defineProject({
  // The interface texts (@koe/texts) and the engine's texts (@koe/shell's renderer), generated from the common catalog (../../assets/texts), as in the
  // app's vite.config.ts.
  plugins: [engineTexts(), texts()],
  test: {
    name: "project",
    environment: "jsdom",
    include: ["test/**/*.test.{ts,tsx}"],
    setupFiles: ["test/setup.ts", "../shell/test/reducedMotion.setup.ts"],
  },
});
