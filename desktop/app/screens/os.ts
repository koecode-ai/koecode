/*
 * The systems the screenshot harness can emulate, and the window chrome the fake core reports for each. No imports, so
 * the runner (Node, `--os`) and the page (the browser, `?os=`) both read it.
 *
 * The page has no Tauri core: the fake `system` command (harness.ts) answers what the real one would on that system,
 * so the window draws the bar of that system. The browser has no window material, so the effect is always `none` and
 * the sidebar shows its solid colour, as on Linux.
 */

/** The emulated systems; `macos` is the default, since every Mac reference is of the Mac. */
export const HARNESS_OSES = ["macos", "windows", "gnome", "kde"] as const;
export type HarnessOs = (typeof HARNESS_OSES)[number];
export const DEFAULT_HARNESS_OS: HarnessOs = "macos";

export type WindowButton = "minimize" | "maximize" | "close";

/** The chrome part of the core's `system` answer. */
export interface HarnessChrome {
  /** The core's OS name. */
  readonly os: "macos" | "windows" | "linux";
  /** The window effect the core applied: none in a browser. */
  readonly windowEffect: "vibrancy" | "mica" | "none";
  /** The window buttons the page draws: null on macOS (the system draws its traffic lights). */
  readonly windowButtons: { readonly left: readonly WindowButton[]; readonly right: readonly WindowButton[] } | null;
  /** Whether the page draws the edges that resize the window: only on Windows. */
  readonly windowResizeEdges: boolean;
}

const ALL_RIGHT = { left: [], right: ["minimize", "maximize", "close"] } as const;

/** What the core reports on each emulated system. GNOME is its default layout (`appmenu:close`): only close. */
export const HARNESS_CHROME: Readonly<Record<HarnessOs, HarnessChrome>> = {
  macos: { os: "macos", windowEffect: "none", windowButtons: null, windowResizeEdges: false },
  windows: { os: "windows", windowEffect: "none", windowButtons: ALL_RIGHT, windowResizeEdges: true },
  gnome: { os: "linux", windowEffect: "none", windowButtons: { left: [], right: ["close"] }, windowResizeEdges: false },
  kde: { os: "linux", windowEffect: "none", windowButtons: ALL_RIGHT, windowResizeEdges: false },
};

/** `value` as an emulated system, or null when it is not one. */
export function harnessOsOf(value: string | null | undefined): HarnessOs | null {
  return HARNESS_OSES.find((os) => os === value) ?? null;
}
