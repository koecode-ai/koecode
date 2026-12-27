import { defineProject } from "vitest/config";
import { texts } from "./vite/texts.ts";

export default defineProject({
  // The interface texts (@koe/texts), generated from the common catalog (../../assets/texts), as in the app's
  // vite.config.ts.
  plugins: [texts()],
  test: {
    name: "texts",
    environment: "jsdom",
    include: ["test/**/*.test.{ts,tsx}"],
  },
});
