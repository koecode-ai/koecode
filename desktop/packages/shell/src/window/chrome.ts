import type { DesktopOs } from "@koe/state";

/** The effect behind the sidebar card: none means the page paints the measured solid colour. */
export type WindowEffectKind = "vibrancy" | "mica" | "none";

/** A window button the page draws itself. */
export type WindowButtonKind = "minimize" | "maximize" | "close";

/**
 * What the window looks like around the page, as the core reports it (`@koe/platform`'s `SystemInfo`): the system,
 * the effect it gave the window, the buttons the page draws and whether it draws the edges that resize the window.
 * `buttons` is null on macOS, where the system draws its traffic lights over the page (Overlay title bar); elsewhere
 * the two sides of the page's own top bar. `resizeEdges` only on Windows, whose window has no system frame (absent:
 * none): the macOS window keeps the system's edges, and on Linux GTK's frame resizes it from around the page.
 */
export interface WindowChrome {
  readonly os: DesktopOs;
  readonly effect: WindowEffectKind;
  readonly buttons: { readonly left: readonly WindowButtonKind[]; readonly right: readonly WindowButtonKind[] } | null;
  readonly resizeEdges?: boolean;
}

/** A window without chrome of its own to draw: the system's buttons, no effect (the tests). */
export const SYSTEM_WINDOW_CHROME: WindowChrome = Object.freeze({ os: "macos", effect: "none", buttons: null });

/** An edge or corner of the window, as Tauri's `startResizeDragging` names them. */
export type ResizeEdge = "North" | "South" | "East" | "West" | "NorthEast" | "NorthWest" | "SouthEast" | "SouthWest";

/**
 * Whether the window fills the screen, and the radius of its corners the page clips its content to, in CSS pixels:
 * on Linux GTK's frame rounds them while the window is not maximized, tiled nor full screen, and GTK 3 does not clip
 * the page to them. 0 while they are square, and on macOS and Windows, whose systems clip the window themselves.
 */
export interface WindowFrameState {
  readonly maximized: boolean;
  readonly fullscreen: boolean;
  readonly cornerRadius: number;
}

/** The radius of the window's corners and its changes, from the core (`@koe/platform`'s `windowCorners`). */
export interface WindowCornerSource {
  radius(): Promise<number>;
  /** Calls `listener` with each new radius; returns what stops it. */
  onChange(listener: (radius: number) => void): () => void;
}

/** Corners the page never clips: a window without a core, where the system clips the window itself. */
export const SQUARE_CORNERS: WindowCornerSource = Object.freeze({
  radius: () => Promise.resolve(0),
  onChange: () => () => {},
});

/**
 * What the page's own window controls do: Tauri's window (`tauriWindowControls`) in the app, `inertWindowControls`
 * in the tests and the harness. Closing goes through `close()`, which raises the same close request as the system's
 * button, so the app quits or hides exactly as it does today.
 */
export interface WindowControls {
  minimize(): Promise<void>;
  toggleMaximize(): Promise<void>;
  close(): Promise<void>;
  startResizeDragging(edge: ResizeEdge): Promise<void>;
  state(): Promise<WindowFrameState>;
  /**
   * Calls `listener` whenever the window's frame may have changed: its size (maximized, full screen…) or the radius
   * of its corners; returns what stops it.
   */
  onFrameChanged(listener: () => void): () => void;
}

/** Controls that do nothing, for a page with no window around it. */
export const inertWindowControls: WindowControls = Object.freeze({
  minimize: () => Promise.resolve(),
  toggleMaximize: () => Promise.resolve(),
  close: () => Promise.resolve(),
  startResizeDragging: () => Promise.resolve(),
  state: () => Promise.resolve({ maximized: false, fullscreen: false, cornerRadius: 0 }),
  onFrameChanged: () => () => {},
});

/**
 * Tauri's current window (`core:window:*` permissions in `src-tauri/capabilities/default.json`), with the radius of
 * its corners from `corners`.
 */
export function tauriWindowControls(corners: WindowCornerSource = SQUARE_CORNERS): WindowControls {
  return {
    async minimize() {
      const { getCurrentWindow } = await import("@tauri-apps/api/window");
      await getCurrentWindow().minimize();
    },
    async toggleMaximize() {
      const { getCurrentWindow } = await import("@tauri-apps/api/window");
      await getCurrentWindow().toggleMaximize();
    },
    async close() {
      const { getCurrentWindow } = await import("@tauri-apps/api/window");
      await getCurrentWindow().close();
    },
    async startResizeDragging(edge) {
      const { getCurrentWindow } = await import("@tauri-apps/api/window");
      await getCurrentWindow().startResizeDragging(edge);
    },
    async state() {
      const { getCurrentWindow } = await import("@tauri-apps/api/window");
      const window = getCurrentWindow();
      const [maximized, fullscreen, cornerRadius] = await Promise.all([window.isMaximized(), window.isFullscreen(), corners.radius()]);
      return { maximized, fullscreen, cornerRadius };
    },
    onFrameChanged(listener) {
      let stopped = false;
      let unlisten: (() => void) | undefined;
      const stopCorners = corners.onChange(() => listener());
      void import("@tauri-apps/api/window")
        .then(({ getCurrentWindow }) => getCurrentWindow().onResized(() => listener()))
        .then((stop) => {
          if (stopped) stop();
          else unlisten = stop;
        })
        .catch(() => {});
      return () => {
        stopped = true;
        stopCorners();
        unlisten?.();
      };
    },
  };
}
