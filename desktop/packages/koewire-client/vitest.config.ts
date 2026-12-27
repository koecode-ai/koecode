import { defineProject } from "vitest/config";

export default defineProject({
  test: {
    name: "koewire-client",
    environment: "node",
    include: ["test/**/*.test.ts"],
  },
});
