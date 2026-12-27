import { defineConfig } from "vitest/config";

// One Vitest project per package (each package has its own vitest.config.ts), plus the app and the tools of
// scripts/. The tests against real engines are their own project, added by the package that owns them.
export default defineConfig({
  test: {
    projects: ["packages/*/vitest.config.ts", "app/vitest.config.ts", "scripts/vitest.config.ts"],
  },
});
