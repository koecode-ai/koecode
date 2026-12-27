/*
 * The window of each system (tauri.<os>.conf.json, merged by Tauri over tauri.conf.json): the system's title bar as
 * an overlay with vibrancy on macOS, the page's own bar on Windows (Mica) and Linux (in GTK's frame), the same window
 * otherwise. The window list is an array, which a merge replaces whole, so each file must
 * keep the shared window's label, title and sizes.
 */
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { DESKTOP_ROOT } from "../check-plugins.ts";

type Window = Record<string, unknown>;

function config(name: string): Record<string, unknown> {
  return JSON.parse(readFileSync(join(DESKTOP_ROOT, "src-tauri", name), "utf8")) as Record<string, unknown>;
}

function windows(name: string): Window[] {
  return (config(name)["app"] as { windows: Window[] }).windows;
}

const SHARED = ["label", "title", "width", "height", "minWidth", "minHeight"];

describe("the window of each system", () => {
  const [base] = windows("tauri.conf.json");

  it("keeps the shared window: label, title (the Dock's and the taskbar's) and sizes, 800×500 at least", () => {
    expect(base).toMatchObject({ label: "main", title: "KoeCode", minWidth: 800, minHeight: 500 });
    for (const os of ["macos", "windows", "linux"]) {
      const own = windows(`tauri.${os}.conf.json`);
      expect(own).toHaveLength(1);
      for (const key of SHARED) expect(own[0]?.[key], `${os} ${key}`).toEqual(base?.[key]);
    }
  });

  it("macOS: the title bar as an overlay without its title, the traffic lights where the Mac has them, vibrancy", () => {
    const [mac] = windows("tauri.macos.conf.json");
    // The Mac's close button starts at x = 19 and the lights are centred in the 52-high top row (centre at 26). tao
    // takes x as the button's left edge, but y as how much it grows the title bar's container over the button's own
    // height, with the button kept at its offset inside: y = 19 left the lights about 8 px too high, against the top
    // of the sidebar card; 27 centres them in the row.
    expect(mac).toMatchObject({ titleBarStyle: "Overlay", hiddenTitle: true, transparent: true, trafficLightPosition: { x: 19, y: 27 } });
    expect(mac?.["decorations"]).toBeUndefined();
    expect((mac?.["windowEffects"] as { effects: string[] }).effects).toEqual(["sidebar"]);
    // A transparent window on macOS needs the private API, in the config and as tauri's feature, for every OS.
    expect((config("tauri.conf.json")["app"] as Record<string, unknown>)["macOSPrivateApi"]).toBe(true);
    expect(readFileSync(join(DESKTOP_ROOT, "src-tauri/Cargo.toml"), "utf8")).toMatch(/^tauri = \{[^}]*"macos-private-api"/m);
  });

  it("Windows: no system decorations, transparent with Mica", () => {
    const [win] = windows("tauri.windows.conf.json");
    expect(win).toMatchObject({ decorations: false, transparent: true });
    expect((win?.["windowEffects"] as { effects: string[] }).effects).toEqual(["mica"]);
  });

  it("the name people see is «KoeCode» on macOS and Windows; Linux keeps the lowercase package name", () => {
    // The .app, the Dock, the app menu, About and the Windows installer take productName; the .deb and the AppImage
    // are koecode_<version>_<arch> (write-manifest.ts, package.sh), with /usr/share/doc/koecode and koecode.desktop.
    expect(config("tauri.conf.json")["productName"]).toBe("koecode");
    expect(config("tauri.macos.conf.json")["productName"]).toBe("KoeCode");
    expect(config("tauri.windows.conf.json")["productName"]).toBe("KoeCode");
    expect(config("tauri.linux.conf.json")["productName"]).toBeUndefined();
  });

  it("Linux: hidden until GTK's frame is set, with a transparent background and no effect", () => {
    // koe-platform's frame.rs gives the window GTK's frame (its shadow, its edges and the theme's rounded corners)
    // before showing it: GTK takes the title bar only before the window shows. Without tao's decorations tao gives it
    // an empty title bar on Wayland, so GTK draws none of its own. The window and the page are transparent behind
    // the page's own background, which it clips to the frame's corners; `transparent` would make the window
    // app-paintable, and GTK draws no frame for such a window.
    const [linux] = windows("tauri.linux.conf.json");
    expect(linux).toMatchObject({ decorations: false, transparent: false, backgroundColor: "#00000000", visible: false });
    expect(linux?.["windowEffects"]).toBeUndefined();
  });

  it("the page may move, resize, minimize, maximize and close the window", () => {
    const permissions = (config("capabilities/default.json")["permissions"] as string[]).filter((p) => p.startsWith("core:"));
    for (const command of ["start-dragging", "start-resize-dragging", "minimize", "toggle-maximize", "close"]) {
      expect(permissions).toContain(`core:window:allow-${command}`);
    }
  });
});
