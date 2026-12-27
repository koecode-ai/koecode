import { guidePages } from "@koe/distribution/vite";
import { engineTexts } from "@koe/shell/vite/engine-texts";
import react from "@vitejs/plugin-react";
import { resolve } from "node:path";
import { defineProject } from "vitest/config";
import { spokenTexts, texts } from "@koe/texts/vite";

const desktop = resolve(import.meta.dirname, "..");

export default defineProject({
  // The guide (@koe/distribution) is generated from ../assets/guide, and the engine's texts (@koe/shell), the interface
  // texts (@koe/texts) and the voice's table (@koe/voice) from ../assets/texts, as in vite.config.ts.
  plugins: [react(), guidePages(), engineTexts(), texts(), spokenTexts()],
  // The guide's illustrations (@koe/distribution) are the Mac's, and «Vincula tu móvil»'s badges and illustration
  // (@koe/engines) the common source's (../assets/mobile-apps), and the project icons' list and the empty home's
  // drawings (@koe/shell) theirs (../assets/project-icons, ../assets/home), outside desktop/, as in vite.config.ts.
  server: { fs: { allow: [desktop, resolve(desktop, "..", "protocol", "clients", "typescript"), resolve(desktop, "..", "apple", "Shared", "Assets.xcassets", "Guide"), resolve(desktop, "..", "apple", "Shared", "Assets.xcassets", "koecode-icon.imageset"), resolve(desktop, "..", "assets", "mobile-apps"), resolve(desktop, "..", "assets", "project-icons"), resolve(desktop, "..", "assets", "home")] } },
  test: {
    name: "app",
    environment: "jsdom",
    include: ["test/**/*.test.{ts,tsx}"],
    setupFiles: ["../packages/shell/test/reducedMotion.setup.ts"],
  },
});
