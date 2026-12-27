/*
 * macOS asks for the microphone the first time voice captures, with the app's usage description: it is in the app's
 * Info.plist (Tauri merges src-tauri/Info.plist) and in Spanish and English in the bundle's InfoPlist.strings, the same
 * texts as the Mac app's.
 */
import { existsSync, readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

const DESKTOP = resolve(import.meta.dirname, "../../..");
const SRC_TAURI = resolve(DESKTOP, "src-tauri");
const MAC_RESOURCES = resolve(DESKTOP, "../apple/macOS/Resources");
const KEY = "NSMicrophoneUsageDescription";

/** The value of `key` in a `.strings` file (`"key" = "value";`). */
function stringsValue(path: string, key: string): string | undefined {
  const match = new RegExp(`^"${key}"\\s*=\\s*"((?:[^"\\\\]|\\\\.)*)";`, "m").exec(readFileSync(path, "utf8"));
  return match?.[1];
}

/** The string after `<key>key</key>` in a plist. */
function plistValue(path: string, key: string): string | undefined {
  const match = new RegExp(`<key>${key}</key>\\s*<string>([^<]*)</string>`).exec(readFileSync(path, "utf8"));
  return match?.[1];
}

describe("the microphone's usage description on macOS", () => {
  it("is in the app's Info.plist, which also says the app speaks English and Spanish", () => {
    const plist = resolve(SRC_TAURI, "Info.plist");
    expect(plistValue(plist, KEY)).toBe(stringsValue(resolve(SRC_TAURI, "macos/en.lproj/InfoPlist.strings"), KEY));
    const text = readFileSync(plist, "utf8");
    expect(text).toMatch(/<key>CFBundleLocalizations<\/key>\s*<array>\s*<string>en<\/string>\s*<string>es<\/string>\s*<\/array>/);
  });

  it.each(["en", "es"])("is in %s in the bundle's resources, with the Mac app's text", (language) => {
    const strings = resolve(SRC_TAURI, `macos/${language}.lproj/InfoPlist.strings`);
    const value = stringsValue(strings, KEY);
    expect(value).toBeTruthy();
    const mac = resolve(MAC_RESOURCES, `${language}.lproj/InfoPlist.strings`);
    if (existsSync(mac)) expect(value).toBe(stringsValue(mac, KEY));

    const config = JSON.parse(readFileSync(resolve(SRC_TAURI, "tauri.conf.json"), "utf8")) as {
      bundle: { macOS?: { files?: Record<string, string> } };
    };
    expect(config.bundle.macOS?.files?.[`Resources/${language}.lproj/InfoPlist.strings`]).toBe(`macos/${language}.lproj/InfoPlist.strings`);
  });
});
