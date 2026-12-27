import { engineTexts } from "@koe/shell/vite/engine-texts";
import { defineProject } from "vitest/config";
import { texts } from "@koe/texts/vite";

// The project `real-organization`: this package's tests against a real engine, started by the
// harness (scripts/real-engines.sh) and reached through the Rust core (koe-conn-bridge). In the root's
// vitest.real.config.ts with every package's; `npm run test:real` runs them. Not in `npm test`: it builds the
// engine and the core.
export default defineProject({
  // The interface texts (@koe/texts) and the engine's texts (@koe/shell's renderer), generated from the common catalog (../../assets/texts), as in the
  // app's vite.config.ts.
  plugins: [engineTexts(), texts()],
  test: {
    name: "real-organization",
    environment: "node",
    include: ["real/**/*.real.test.ts"],
    // One file at a time: each one starts its own engines.
    fileParallelism: false,
    testTimeout: 60_000,
    hookTimeout: 15 * 60_000,
  },
});
