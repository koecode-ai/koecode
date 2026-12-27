import { defineProject } from "vitest/config";

// The project `real`: the tests against real engines, started by the harness
// (scripts/real-engines.sh) and reached through the Rust core (koe-conn-bridge). Not in the root's
// projects: it builds the engine and the core and takes minutes. `npm run test:real` runs it.
export default defineProject({
  test: {
    name: "real",
    environment: "node",
    include: ["real/**/*.real.test.ts"],
    // One file at a time: each one starts its own engines.
    fileParallelism: false,
    testTimeout: 60_000,
    hookTimeout: 15 * 60_000,
  },
});
