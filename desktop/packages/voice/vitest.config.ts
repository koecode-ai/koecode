import { engineTexts } from "@koe/shell/vite/engine-texts";
import { defineProject } from "vitest/config";
import { spokenTexts, texts } from "@koe/texts/vite";

export default defineProject({
  // The interface texts (@koe/texts), the engine's texts (@koe/shell's renderer) and the voice's table (src/texts.ts),
  // generated from the common catalog (../../assets/texts), as in the app's vite.config.ts.
  plugins: [engineTexts(), texts(), spokenTexts()],
  test: {
    name: "voice",
    // The machines, the adapter and voice mode run in Node; the components' tests (*.test.tsx) say
    // `@vitest-environment jsdom` in their first comment.
    environment: "node",
    include: ["test/**/*.test.{ts,tsx}"],
    // Kotlin's equalities that a deep comparison does not give: PcmClip by content, every ToolFinished equal.
    setupFiles: ["testFixtures/setup.ts"],
  },
});
