import { defineProject } from "vitest/config";

export default defineProject({
  test: {
    name: "state",
    environment: "node",
    include: ["test/**/*.test.ts"],
  },
});
