import { engineTexts } from "@koe/shell/vite/engine-texts";
import { defineProject } from "vitest/config";
import { texts } from "@koe/texts/vite";

// The project `real-sessions`: the tests of @koe/sessions against real engines, with the harness
// (scripts/real-engines.sh) reached through the Rust core (koe-conn-bridge). Not in the root's projects: it builds
// the engine and the core and takes minutes. `npm run test:real` runs it with the other real projects.
export default defineProject({
  // The interface texts (@koe/texts) and the engine's texts (@koe/shell's renderer), generated from the common catalog (../../assets/texts), as in the
  // app's vite.config.ts.
  plugins: [engineTexts(), texts()],
  test: {
    name: "real-sessions",
    environment: "node",
    include: ["real/**/*.real.test.ts"],
    fileParallelism: false,
    testTimeout: 60_000,
    hookTimeout: 15 * 60_000,
  },
});
