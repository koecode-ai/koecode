import { engineTexts } from "@koe/shell/vite/engine-texts";
import { defineProject } from "vitest/config";
import { texts } from "@koe/texts/vite";

// The signed account client talks to appsim on loopback.
export default defineProject({
  // The interface texts (@koe/texts) and the engine's texts (@koe/shell's renderer), generated from the common catalog (../../assets/texts), as in the
  // app's vite.config.ts.
  plugins: [engineTexts(), texts()],
  test: {
    name: "real-account",
    environment: "node",
    include: ["real/**/*.real.test.ts"],
    fileParallelism: false,
    testTimeout: 90_000,
    hookTimeout: 5 * 60_000,
  },
});
