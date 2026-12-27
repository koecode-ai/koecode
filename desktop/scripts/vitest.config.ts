import { defineProject } from "vitest/config";

// The tests of the desktop's own tools that have no package (scripts/check-plugins.ts).
export default defineProject({
  test: {
    name: "scripts",
    environment: "node",
    include: ["test/**/*.test.ts"],
  },
});
