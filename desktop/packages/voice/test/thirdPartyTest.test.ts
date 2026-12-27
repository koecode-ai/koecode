/*
 * What @koe/voice ships besides its code: the app's own packages, the engine's KoeWire client and the app's Tauri API, and
 * no third-party component of its own. One that appears must be added here on purpose, with its license and attribution
 * in a `koe-third-party/1` list (crates/koe-voice/third-party.json has the voice's).
 */
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

const PACKAGE = resolve(import.meta.dirname, "..");

/** The runtime dependencies that are not third-party components of the voice. */
const NOT_THIRD_PARTY: Readonly<Record<string, string>> = {
  "@koe/organization": "the app's",
  "@koe/koewire-client": "the app's",
  "@koe/sessions": "the app's",
  "@koe/shell": "the app's",
  "@koe/state": "the app's",
  "@koe/texts": "the app's",
  "@koecode/koewire": "the engine's KoeWire client, in this repository",
  "@tauri-apps/api": "the app's own Tauri API, listed with the app",
};

describe("@koe/voice's third-party components", () => {
  it("are none: every runtime dependency is the app's", () => {
    const manifest = JSON.parse(readFileSync(resolve(PACKAGE, "package.json"), "utf8")) as {
      dependencies?: Record<string, string>;
      peerDependencies?: Record<string, string>;
    };
    expect(Object.keys(manifest.dependencies ?? {}).filter((name) => !(name in NOT_THIRD_PARTY))).toEqual([]);
    // React is the window's, as a peer.
    expect(Object.keys(manifest.peerDependencies ?? {})).toEqual(["react"]);
  });

  it("the voice's own list is the crate's, in the koe-third-party/1 format", () => {
    const list = JSON.parse(readFileSync(resolve(PACKAGE, "../../crates/koe-voice/third-party.json"), "utf8")) as {
      format: string;
      components: readonly { name: string; license: string; attribution: string }[];
    };
    expect(list.format).toBe("koe-third-party/1");
    for (const component of list.components) {
      expect(component.license, component.name).toBeTruthy();
      expect(component.attribution, component.name).toBeTruthy();
    }
  });
});
