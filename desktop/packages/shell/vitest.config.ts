import { resolve } from "node:path";
import { defineProject } from "vitest/config";
import { engineTexts } from "./vite/engineTexts.ts";
import { texts } from "@koe/texts/vite";

const desktop = resolve(import.meta.dirname, "..", "..");

export default defineProject({
  // The interface texts (@koe/texts) and the engine's texts (src/engineText.ts), generated from the common catalog (../../assets/texts), as in the app's
  // vite.config.ts.
  plugins: [engineTexts(), texts()],
  // The welcome's app icon is the Mac's (apple/Shared/Assets.xcassets/koecode-icon.imageset), and the project icons'
  // list and the empty home's drawings their common sources' (../assets/project-icons, ../assets/home), outside
  // desktop/.
  server: { fs: { allow: [desktop, resolve(desktop, "..", "apple", "Shared", "Assets.xcassets", "koecode-icon.imageset"), resolve(desktop, "..", "assets", "project-icons"), resolve(desktop, "..", "assets", "home")] } },
  test: {
    name: "shell",
    environment: "jsdom",
    include: ["test/**/*.test.{ts,tsx}"],
    setupFiles: ["test/reducedMotion.setup.ts"],
  },
});
