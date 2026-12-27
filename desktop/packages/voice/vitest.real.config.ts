import { engineTexts } from "@koe/shell/vite/engine-texts";
import { defineProject } from "vitest/config";
import { spokenTexts, texts } from "@koe/texts/vite";

// The project `voice-real`: the voice against real engines. The contract test (the real controllers over the real
// engine of koe-voice: koe-voice-bridge, with Silero, Parakeet and the TTS over a WAV, outputs without a device) and
// the conversation tests (voice mode over the app's KoeWire client, against a `koecode serve` of the real-engines harness
// with the fake `claude`), and the handoff test (voice mode with the fake voice engine against two engines of the
// harness and other KoeWire clients). Not in the root's projects: they build the bridge and the engine, and all but the
// handoff need the downloaded models (scripts/voice-feasibility.sh fetches them; without Parakeet they are skipped).
// `npm run test:real` runs them with the other real projects.
export default defineProject({
  // The interface texts (@koe/texts), the engine's texts (@koe/shell's renderer) and the voice's table (src/texts.ts),
  // generated from the common catalog (../../assets/texts), as in the app's vite.config.ts.
  plugins: [engineTexts(), texts(), spokenTexts()],
  test: {
    name: "voice-real",
    environment: "node",
    include: ["real/**/*.real.test.ts"],
    setupFiles: ["testFixtures/setup.ts"],
    testTimeout: 120_000,
    hookTimeout: 15 * 60_000,
  },
});
