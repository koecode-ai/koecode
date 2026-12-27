/*
 * No inspector in a release build: Tauri opens its devtools in debug builds only, unless its `devtools`
 * feature is on. Neither the app's crate nor any of the desktop's crates may ask for it, nor may a window ask for
 * them in its configuration. Transitively, `cargo tree -e features -i tauri` shows no `devtools` either (checked by
 * hand when dependencies change; it needs the crates offline).
 */
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { DESKTOP_ROOT } from "../check-plugins.ts";

function manifests(): string[] {
  const crates = readdirSync(join(DESKTOP_ROOT, "crates")).map((name) => join("crates", name, "Cargo.toml"));
  return ["Cargo.toml", join("src-tauri", "Cargo.toml"), ...crates];
}

describe("devtools in release", () => {
  it("no crate turns on Tauri's `devtools` feature", () => {
    for (const manifest of manifests()) {
      let text: string;
      try {
        text = readFileSync(join(DESKTOP_ROOT, manifest), "utf8");
      } catch {
        continue;
      }
      expect(text, manifest).not.toMatch(/devtools/);
    }
  });

  it("no window configuration asks for them", () => {
    const configs = readdirSync(join(DESKTOP_ROOT, "src-tauri")).filter((name) => /^tauri(\..+)?\.conf\.json$/.test(name));
    expect(configs.length).toBeGreaterThan(1);
    for (const name of configs) expect(readFileSync(join(DESKTOP_ROOT, "src-tauri", name), "utf8"), name).not.toMatch(/devtools/i);
  });
});
