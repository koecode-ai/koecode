import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { describe, expect, it, vi } from "vitest";
import {
  DEFAULT_REFERENCES,
  DESKTOP_ROOT,
  PORT,
  channelDifference,
  checkedPoint,
  comparedRegions,
  fileName,
  harnessPort,
  hexChannels,
  loadReferences,
  missingReferences,
  outputDir,
  parseArgs,
  referenceFor,
  referencesFile,
  selectScreens,
} from "../screenshots.ts";
import { accountSelection } from "../screenshotsAccount.ts";

const ALL = ["window-empty", "session-chat", "git", "controls"];

function referenceDir(content: unknown): string {
  const dir = mkdtempSync(join(tmpdir(), "koe-mac-reference-"));
  writeFileSync(join(dir, "references.json"), typeof content === "string" ? content : JSON.stringify(content));
  return dir;
}

const SAMPLE = {
  version: 1,
  screens: [
    { screen: "git", theme: "dark", image: "generated/git.png", scale: 1, imageClip: { x: 3, y: 6, width: 100, height: 50 }, viewport: { width: 100, height: 50 } },
    { screen: "controls", theme: "dark", pending: "later", image: "/abs/controls.png", scale: 2, viewport: { width: 300, height: 640 } },
  ],
  colors: [{ element: "window", theme: "dark", hex: "#1e1e1e", screen: "git", cssPoint: { x: 1, y: 2 } }],
};

describe("screenshots runner", () => {
  it("captures every screen without names, and only the named ones in the harness's order", () => {
    expect(selectScreens(ALL, [])).toEqual(ALL);
    expect(selectScreens(ALL, ["git"])).toEqual(["git"]);
    expect(selectScreens(ALL, ["controls", "window-empty"])).toEqual(["window-empty", "controls"]);
  });

  it("rejects unknown names before capturing, listing the valid ones", () => {
    expect(() => selectScreens(ALL, ["git", "gti"])).toThrow(/unknown screen: gti\nthe screens are: window-empty, session-chat, git, controls/);
  });

  it("writes into $KOECODE_BUILD_DIR/screenshots, else build/screenshots", () => {
    expect(outputDir({ KOECODE_BUILD_DIR: "/tmp/koe" })).toBe(resolve("/tmp/koe", "screenshots"));
    expect(outputDir({})).toBe(join(DESKTOP_ROOT, "build", "screenshots"));
  });

  it("names the captures and comparisons, with the emulated system's suffix outside macOS", () => {
    expect(fileName("git", "dark")).toBe("git-dark.png");
    expect(fileName("git", "dark", "macos", true)).toBe("git-dark-vs-mac.png");
    expect(fileName("git", "light", "gnome")).toBe("git-light-gnome.png");
    expect(fileName("git", "dark", "windows", true)).toBe("git-dark-vs-mac-windows.png");
    expect(fileName("git", "light", "macos", false, "es")).toBe("git-light-es.png");
    expect(fileName("git", "dark", "gnome", false, "es")).toBe("git-dark-gnome-es.png");
  });

  it("reads the screens, the options and the emulated system from the command line", () => {
    expect(parseArgs(["--", "git", "--measure"])).toEqual({ screens: ["git"], measure: true, colors: false, os: "macos", lang: "en", account: false });
    expect(parseArgs(["--colors", "--os", "kde", "files"])).toEqual({ screens: ["files"], measure: false, colors: true, os: "kde", lang: "en", account: false });
    expect(parseArgs(["--lang", "es"]).lang).toBe("es");
    expect(parseArgs(["--lang=es"]).lang).toBe("es");
    expect(() => parseArgs(["--lang", "fr"])).toThrow(/--lang needs one of: en, es/);
    expect(parseArgs(["--account"]).account).toBe(true);
    expect(parseArgs(["--os=windows"]).os).toBe("windows");
    expect(() => parseArgs(["--os", "beos"])).toThrow(/macos, windows, gnome, kde/);
    expect(() => parseArgs(["--os"])).toThrow(/--os needs one of/);
    expect(() => parseArgs(["--colour"])).toThrow(/unknown option --colour/);
  });

  it("takes the account's screens with --account, and leaves out those against appsim without it", () => {
    const all = ["window-empty", "account-signed-out", "account-pro", "git"];
    const billing = ["account-pro"];
    expect(accountSelection(all, billing, [], true)).toEqual({ screens: ["account-signed-out", "account-pro"], skipped: [] });
    expect(accountSelection(all, billing, ["git", "account-pro"], true)).toEqual({ screens: ["account-pro", "git"], skipped: [] });
    expect(accountSelection(all, billing, [], false)).toEqual({ screens: ["window-empty", "account-signed-out", "git"], skipped: ["account-pro"] });
    expect(accountSelection(all, billing, ["account-pro"], false)).toEqual({ screens: [], skipped: ["account-pro"] });
  });

  it("runs on 1420 unless KOE_SCREENSHOTS_PORT names another port", () => {
    expect(harnessPort({})).toBe(PORT);
    expect(harnessPort({ KOE_SCREENSHOTS_PORT: "1523" })).toBe(1523);
    expect(() => harnessPort({ KOE_SCREENSHOTS_PORT: "x" })).toThrow(/not a port/);
  });
});

describe("the Mac reference", () => {
  it("is $KOE_MAC_REFERENCE, else the development default", () => {
    expect(referencesFile({ KOE_MAC_REFERENCE: "/tmp/ref.json" })).toBe(resolve("/tmp/ref.json"));
    expect(referencesFile({})).toBe(DEFAULT_REFERENCES);
  });

  it("without references.json warns and does not fail: nothing to compare, every screen missing", () => {
    const warn = vi.fn();
    const references = loadReferences(join(mkdtempSync(join(tmpdir(), "koe-none-")), "references.json"), warn);
    expect(references).toBeNull();
    expect(warn).toHaveBeenCalledTimes(1);
    expect(warn.mock.calls[0]![0]).toMatch(/no Mac reference at .*references\.json \(set KOE_MAC_REFERENCE\)/);
    expect(referenceFor(references, "git", "dark")).toBeUndefined();
    expect(missingReferences(references, ["git"])).toEqual(["git (light, dark)"]);
  });

  it("resolves relative images against the file, skips pending entries and lists the missing ones", () => {
    const dir = referenceDir(SAMPLE);
    const warn = vi.fn();
    const references = loadReferences(join(dir, "references.json"), warn)!;
    expect(warn).not.toHaveBeenCalled();
    expect(referenceFor(references, "git", "dark")?.image).toBe(join(dir, "generated", "git.png"));
    expect(referenceFor(references, "git", "light")).toBeUndefined();
    expect(referenceFor(references, "controls", "dark")).toBeUndefined();
    expect(missingReferences(references, ["git", "controls"])).toEqual(["git (light)", "controls (light, dark)"]);
    expect(references.colors).toHaveLength(1);
  });

  it("fails on a file that is there but is not a reference", () => {
    expect(() => loadReferences(join(referenceDir("{"), "references.json"))).toThrow(/is not JSON/);
    expect(() => loadReferences(join(referenceDir({ screens: [] }), "references.json"))).toThrow(/"screens" and "colors"/);
    const badColor = { screens: [], colors: [{ ...SAMPLE.colors[0], hex: "#12" }] };
    expect(() => loadReferences(join(referenceDir(badColor), "references.json"))).toThrow(/colors\[0\]/);
    const badPoint = { screens: [], colors: [{ ...SAMPLE.colors[0], desktopPoint: { x: 1 } }] };
    expect(() => loadReferences(join(referenceDir(badPoint), "references.json"))).toThrow(/colors\[0\]\.desktopPoint/);
  });

  it("checks a colour at the desktop's own point when the entry gives one, else at the Mac's", () => {
    const color = SAMPLE.colors[0] as Parameters<typeof checkedPoint>[0];
    expect(checkedPoint(color)).toEqual({ x: 1, y: 2 });
    expect(checkedPoint({ ...color, desktopPoint: { x: 270, y: 594 } })).toEqual({ x: 270, y: 594 });
  });

  it("compares the window, or its clip, at the capture's scale, offset by where the window is in the Mac's image", () => {
    const base = { screen: "git", theme: "dark" as const, image: "/a.png", scale: 2, viewport: { width: 100, height: 50 } };
    expect(comparedRegions(base)).toEqual({ desktop: { x: 0, y: 0, width: 200, height: 100 }, mac: { x: 0, y: 0, width: 200, height: 100 } });
    const clipped = { ...base, imageClip: { x: 6, y: 12, width: 200, height: 100 }, clip: { x: 10, y: 5, width: 20, height: 10 } };
    expect(comparedRegions(clipped)).toEqual({ desktop: { x: 20, y: 10, width: 40, height: 20 }, mac: { x: 26, y: 22, width: 40, height: 20 } });
  });

  it("measures a colour's largest channel difference", () => {
    expect(hexChannels("#1E1e1f")).toEqual([30, 30, 31]);
    expect(hexChannels("1e1e1e")).toBeNull();
    expect(channelDifference("#1e1e1e", [30, 30, 30])).toBe(0);
    expect(channelDifference("#1e1e1e", [26, 26, 30])).toBe(4);
  });
});
