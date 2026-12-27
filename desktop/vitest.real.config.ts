import { defineConfig } from "vitest/config";

// The tests against real engines: one project `real…` per package that has them
// (packages/<package>/vitest.real.config.ts). `npm run test:real`; not in `npm test`: they build the engine
// and the Rust core and take minutes.
export default defineConfig({
  test: {
    projects: ["packages/*/vitest.real.config.ts"],
  },
});
