import { guidePages } from "@koe/distribution/vite";
import { monacoResources } from "@koe/project/vite";
import { fileIcons } from "@koe/shell/vite";
import { engineTexts } from "@koe/shell/vite/engine-texts";
import react from "@vitejs/plugin-react";
import { resolve } from "node:path";
import { defineConfig } from "vite";
import { spokenTexts, texts } from "@koe/texts/vite";
import { telemetryApp } from "../scripts/telemetry-app.ts";

const desktop = resolve(import.meta.dirname, "..");
// With KOECODE_BUILD_DIR the build goes outside the tree, like the Rust target (scripts/check.sh).
const buildDir = process.env["KOECODE_BUILD_DIR"];
// The publisher's TelemetryDeck app; without an id, no telemetry, and the SDK is left out of the build.
const telemetry = telemetryApp(desktop);

export default defineConfig({
  // The Mac's Monaco (../apple/Shared/Monaco/Resources, @koe/project) and file icons
  // (../apple/Shared/FileExplorer/Resources/FileIcons, @koe/shell), served in dev and copied into the build; and the
  // guide, generated from its one source (../assets/guide, @koe/distribution); and the engine's texts, the interface
  // texts and the voice's table, generated from the common catalog (../assets/texts, @koe/shell, @koe/texts and
  // @koe/voice).
  plugins: [react(), monacoResources(), fileIcons(), guidePages(), engineTexts(), texts(), spokenTexts()],
  clearScreen: false,
  define: {
    __KOECODE_TELEMETRYDECK_APP_ID__: JSON.stringify(telemetry.appId),
    __KOECODE_TELEMETRYDECK_NAMESPACE__: JSON.stringify(telemetry.namespace),
  },
  server: {
    port: 1420,
    strictPort: true,
    fs: {
      // The packages of the workspace and koewire, consumed as sources, and the Mac's guide illustrations
      // (apple/Shared/Assets.xcassets/Guide, @koe/distribution's guide.ts) and its app icon (koecode-icon.imageset, the
      // welcome's KoeAppTile), «Vincula tu móvil»'s badges and illustration (../assets/mobile-apps, @koe/engines), the
      // project icons' list (../assets/project-icons, @koe/shell), the empty home's drawings (../assets/home,
      // @koe/shell) and the title's island table (../assets/panel-layout/island.json, @koe/shell), bundled as they are.
      allow: [desktop, resolve(desktop, "..", "protocol", "clients", "typescript"), resolve(desktop, "..", "apple", "Shared", "Assets.xcassets", "Guide"), resolve(desktop, "..", "apple", "Shared", "Assets.xcassets", "koecode-icon.imageset"), resolve(desktop, "..", "assets", "mobile-apps"), resolve(desktop, "..", "assets", "project-icons"), resolve(desktop, "..", "assets", "home"), resolve(desktop, "..", "assets", "panel-layout")],
    },
  },
  envPrefix: ["VITE_", "TAURI_ENV_"],
  build: {
    outDir: buildDir ? resolve(buildDir, "app-dist") : resolve(import.meta.dirname, "dist"),
    emptyOutDir: true,
    target: "es2022",
  },
});
