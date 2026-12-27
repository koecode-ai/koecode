import { useText } from "@koe/texts";
import { useEffect, useLayoutEffect, useState } from "react";
import { useApp, useNavigation } from "../hooks";
import { Icon } from "../icons/Icon";
import type { IconName } from "../icons/symbols";
import { IconButton } from "../ui/IconButton";
import type { ResizeEdge, WindowButtonKind, WindowChrome, WindowFrameState } from "./chrome";

const NORMAL: WindowFrameState = { maximized: false, fullscreen: false, cornerRadius: 0 };

const sameFrame = (a: WindowFrameState, b: WindowFrameState): boolean =>
  a.maximized === b.maximized && a.fullscreen === b.fullscreen && a.cornerRadius === b.cornerRadius;

/**
 * The window's frame as the page sees it: whether it is maximized or full screen and the radius of its corners,
 * followed through the window's changes. It also writes the chrome on the document's root, where the tokens and the
 * window's styles read it (theme/tokens.css, styles.css):
 * - `data-window-effect`: the effect behind the sidebar card (`vibrancy`, `mica` or `none`);
 * - `data-window-controls`: `system` when the system draws the buttons over the page (macOS's traffic lights), `own`
 *   when the page draws them;
 * - `data-window-os`: the system, for the style of the own buttons;
 * - `data-window-fullscreen`: in full screen the traffic lights are gone, and with them the room kept for them;
 * - `data-window-corners="rounded"` and `--koe-window-corner-radius`: while the system's frame rounds the window's
 *   corners without clipping the page to them (GTK on Linux), the page clips itself to their radius.
 */
export function useWindowFrame(): WindowFrameState {
  const app = useApp();
  const chrome = app.windowChrome;
  const controls = app.windowControls;
  const [state, setState] = useState<WindowFrameState>(NORMAL);

  useLayoutEffect(() => {
    const root = document.documentElement;
    root.dataset["windowEffect"] = chrome.effect;
    root.dataset["windowControls"] = chrome.buttons === null ? "system" : "own";
    root.dataset["windowOs"] = chrome.os;
    return () => {
      delete root.dataset["windowEffect"];
      delete root.dataset["windowControls"];
      delete root.dataset["windowOs"];
    };
  }, [chrome]);

  useEffect(() => {
    let alive = true;
    const read = (): void => {
      controls
        .state()
        .then((next) => {
          if (alive) setState((current) => (sameFrame(current, next) ? current : next));
        })
        .catch(() => {});
    };
    read();
    const stop = controls.onFrameChanged(read);
    return () => {
      alive = false;
      stop();
    };
  }, [controls]);

  useLayoutEffect(() => {
    const root = document.documentElement;
    root.dataset["windowFullscreen"] = String(state.fullscreen);
    return () => {
      delete root.dataset["windowFullscreen"];
    };
  }, [state.fullscreen]);

  useLayoutEffect(() => {
    if (state.cornerRadius <= 0) return;
    const root = document.documentElement;
    root.dataset["windowCorners"] = "rounded";
    root.style.setProperty("--koe-window-corner-radius", `${state.cornerRadius}px`);
    return () => {
      delete root.dataset["windowCorners"];
      root.style.removeProperty("--koe-window-corner-radius");
    };
  }, [state.cornerRadius]);

  return state;
}

const BUTTON_ICONS: Readonly<Record<WindowButtonKind, IconName>> = { minimize: "minus", maximize: "square", close: "xmark" };

/**
 * The window buttons of one side of the page's own top bar (Windows and Linux; nothing on macOS, where the system
 * draws them). Minimize, maximize or restore, and close, each with its name in words for the screen readers and
 * the tooltip. Close asks the window to close, as the system's button does.
 */
export function WindowButtons({ side, frame }: { side: "left" | "right"; frame: WindowFrameState }) {
  const app = useApp();
  const t = useText();
  const chrome: WindowChrome = app.windowChrome;
  const buttons = chrome.buttons?.[side] ?? [];
  if (buttons.length === 0) return null;
  const controls = app.windowControls;
  const iconSize = chrome.os === "windows" ? 12 : 14;
  return (
    <div className="koe-window-buttons" data-side={side} data-os={chrome.os}>
      {buttons.map((button) => {
        const restore = button === "maximize" && frame.maximized;
        const label = button === "minimize" ? t("window_minimize") : button === "close" ? t("close") : restore ? t("window_restore") : t("window_maximize");
        const run = (): void => {
          const done = button === "minimize" ? controls.minimize() : button === "close" ? controls.close() : controls.toggleMaximize();
          done.catch((e: unknown) => app.log("window_button_failed", { button, error: String(e) }));
        };
        return (
          <button key={button} type="button" className="koe-window-button" data-button={button} aria-label={label} title={label} onClick={run}>
            <Icon name={restore ? "rectangle.on.rectangle" : BUTTON_ICONS[button]} size={iconSize} />
          </button>
        );
      })}
    </div>
  );
}

const EDGES: readonly ResizeEdge[] = ["North", "South", "East", "West", "NorthEast", "NorthWest", "SouthEast", "SouthWest"];

/**
 * The edges and corners that resize a window without a system frame (Windows): thin zones along the window's border
 * that start the system's resize. None when the window fills the screen, nor where the system's frame resizes the
 * window (macOS; Linux, GTK's frame around the page).
 */
export function ResizeEdges({ frame }: { frame: WindowFrameState }) {
  const app = useApp();
  if (app.windowChrome.resizeEdges !== true || frame.maximized || frame.fullscreen) return null;
  const controls = app.windowControls;
  return (
    <div className="koe-window-resize" aria-hidden="true">
      {EDGES.map((edge) => (
        <div
          key={edge}
          className="koe-window-resize-edge"
          data-edge={edge}
          onMouseDown={(event) => {
            if (event.button !== 0) return;
            event.preventDefault();
            controls.startResizeDragging(edge).catch((e: unknown) => app.log("window_resize_failed", { edge, error: String(e) }));
          }}
        />
      ))}
    </div>
  );
}

/**
 * The button that hides and shows the sidebar, as the Mac's (`sidebar.left`, at the top right of the sidebar card,
 * and at the left of the top strip while the sidebar is hidden). No shortcut of its own, as on the Mac; as a button,
 * Enter and Space press it.
 */
export function CollapseButton() {
  const app = useApp();
  const t = useText();
  const navigation = useNavigation();
  const collapsed = navigation.sidebarCollapsed;
  return (
    <IconButton
      className="koe-window-collapse"
      icon="sidebar.left"
      label={collapsed ? t("show_sidebar") : t("hide_sidebar")}
      aria-expanded={!collapsed}
      onClick={() => app.navigation.setSidebarCollapsed(!collapsed)}
    />
  );
}
