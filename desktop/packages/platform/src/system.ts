import { type DesktopOs, hostOs } from "@koe/state";
import { type Language, languageOf } from "@koe/texts";
import { type PlatformIpc, WINDOW_CORNERS_EVENT, command, tauriPlatformIpc } from "./ipc";

/** The effect behind the window's sidebar: none means the page paints the measured solid colour. */
export type WindowEffect = "vibrancy" | "mica" | "none";

/** A window button the page draws itself. */
export type WindowButton = "minimize" | "maximize" | "close";

/** The window buttons the page draws on each side of its top bar, in order from the left. */
export interface WindowButtons {
  readonly left: readonly WindowButton[];
  readonly right: readonly WindowButton[];
}

/** The system the app runs on, as the core tells it. */
export interface SystemInfo {
  readonly os: DesktopOs;
  /** The language of the texts: Spanish when the system's locale is `es*`, English otherwise. */
  readonly language: Language;
  /** The system's locale, as `sys-locale` reads it (null: none). */
  readonly locale: string | null;
  /** This computer's name: the device name the engines show. Empty when the core did not say. */
  readonly hostname: string;
  /** The effect the core gave the window (vibrancy on macOS, Mica on Windows 11, none elsewhere). */
  readonly windowEffect: WindowEffect;
  /**
   * The window buttons the page draws: null on macOS, where the system draws its traffic lights; on Windows and
   * Linux, the core's sides (on GNOME its own `button-layout`, elsewhere the three on the right).
   */
  readonly windowButtons: WindowButtons | null;
  /**
   * Whether the page draws the edges that resize the window: only on Windows, whose window has no system frame. The
   * macOS window keeps the system's edges, and on Linux GTK's frame resizes the window from around the page.
   */
  readonly windowResizeEdges: boolean;
}

const OSES: readonly string[] = ["linux", "macos", "windows"];
const EFFECTS: readonly string[] = ["vibrancy", "mica", "none"];
const BUTTONS: readonly string[] = ["minimize", "maximize", "close"];

/** Minimize, maximize and close on the right: what a system without its own layout has. */
export const DEFAULT_WINDOW_BUTTONS: WindowButtons = { left: [], right: ["minimize", "maximize", "close"] };

/** The buttons of a side of the core's answer, without what is not a button. */
function buttonsOf(side: unknown): WindowButton[] | null {
  if (!Array.isArray(side)) return null;
  return side.filter((name): name is WindowButton => typeof name === "string" && BUTTONS.includes(name));
}

/**
 * The window buttons of the core's answer. When it says nothing usable (an older core, or no core): none on macOS,
 * the three on the right elsewhere.
 */
function windowButtonsOf(value: unknown, os: DesktopOs): WindowButtons | null {
  if (value === null) return null;
  const sides = typeof value === "object" ? (value as { left?: unknown; right?: unknown }) : undefined;
  const left = buttonsOf(sides?.left);
  const right = buttonsOf(sides?.right);
  if (left !== null && right !== null) return { left, right };
  return os === "macos" ? null : DEFAULT_WINDOW_BUTTONS;
}

/**
 * The system's OS, language and window chrome, from the core (`sys-locale`: WebKitGTK does not always follow
 * `LANG`, so the page does not guess it). Without the core (the page opened in a browser while developing) the
 * page's own guess.
 */
export async function systemInfo(ipc: PlatformIpc = tauriPlatformIpc): Promise<SystemInfo> {
  try {
    const info = await ipc.invoke<{
      os?: unknown;
      language?: unknown;
      locale?: unknown;
      hostname?: unknown;
      windowEffect?: unknown;
      windowButtons?: unknown;
      windowResizeEdges?: unknown;
    }>(command("system"));
    const locale = typeof info.locale === "string" ? info.locale : null;
    const os = typeof info.os === "string" && OSES.includes(info.os) ? (info.os as DesktopOs) : hostOs();
    return {
      os,
      language: info.language === "es" || info.language === "en" ? info.language : languageOf(locale ?? undefined),
      locale,
      hostname: typeof info.hostname === "string" ? info.hostname : "",
      windowEffect: typeof info.windowEffect === "string" && EFFECTS.includes(info.windowEffect) ? (info.windowEffect as WindowEffect) : "none",
      windowButtons: windowButtonsOf(info.windowButtons, os),
      windowResizeEdges: typeof info.windowResizeEdges === "boolean" ? info.windowResizeEdges : os === "windows",
    };
  } catch {
    const locale = (globalThis as { navigator?: { language?: string } }).navigator?.language;
    const os = hostOs();
    return {
      os,
      language: languageOf(locale),
      locale: locale ?? null,
      hostname: "",
      windowEffect: "none",
      windowButtons: windowButtonsOf(undefined, os),
      windowResizeEdges: os === "windows",
    };
  }
}

/** Quits the app (the core's `exit`). The engine of this computer goes on: stopping it is `quit.ts`'s business. */
export async function exitApp(ipc: PlatformIpc = tauriPlatformIpc): Promise<void> {
  await ipc.invoke<void>(command("exit"));
}

/**
 * The radius of the window's corners the page clips its content to, in CSS pixels, and its changes: on Linux GTK's
 * frame rounds the window's corners while it is not maximized, tiled nor full screen, and GTK 3 does not clip the
 * page to them. 0 while they are square, on macOS and Windows (whose systems clip the window themselves), and without
 * a core.
 */
export interface WindowCorners {
  radius(): Promise<number>;
  /** Calls `listener` with each new radius; returns what stops it. */
  onChange(listener: (radius: number) => void): () => void;
}

/** The core's radius of the window's corners (`window_corners` and its event). */
export function windowCorners(ipc: PlatformIpc = tauriPlatformIpc): WindowCorners {
  const radiusOf = (value: unknown): number => (typeof value === "number" && Number.isFinite(value) && value > 0 ? value : 0);
  return {
    radius: () =>
      ipc.invoke<unknown>(command("window_corners")).then(
        (value) => radiusOf(value),
        () => 0,
      ),
    onChange(listener) {
      let stopped = false;
      let unlisten: (() => void) | undefined;
      ipc
        .listen(WINDOW_CORNERS_EVENT, (payload) => listener(radiusOf(payload)))
        .then((stop) => {
          if (stopped) stop();
          else unlisten = stop;
        })
        .catch(() => {});
      return () => {
        stopped = true;
        unlisten?.();
      };
    },
  };
}
