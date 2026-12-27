// The harness page (screens.html): the app over the fake engine of the sample world, on the screen `?screen=` names.
// The stylesheets load as in main.tsx: the tokens, then the base look, before any other sheet.
import "@koe/shell/theme/tokens.css";
import "@koe/shell/theme/base.css";
import { AppProvider, Window } from "@koe/shell";
import "@koe/shell/styles.css";
import { languageOf } from "@koe/texts";
import { StrictMode, useLayoutEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import { type ScreenContext, bootHarness } from "./harness";
import { DEFAULT_HARNESS_OS, harnessOsOf } from "./os";
import { sampleWorld } from "./sample";
import { SCREENS, type ScreenWindow, screenNamed } from "./screens";
import { menuPlacement } from "./standIns";
import "./screens.css";

/**
 * What the runner reads on the page's root element:
 * - `data-screen-ready="true"` once the screen is settled (nothing else is waited for);
 * - `data-screen-error` with the reason when it cannot be shown;
 * - `data-screen-full-page="true"` on a gallery (`render`), which is captured whole; a window is captured at its size;
 * - `data-screen-hover` with the selector the runner hovers before the shot, when the entry has one.
 *
 * `?os=` names the emulated system (os.ts, `macos` without it): the fake core reports that system's window chrome. On
 * `macos` the page draws a stand-in of the traffic lights where the Mac draws them, since the browser has none; the
 * app never draws them. The context menus are the app's own (`ContextMenuHost`), drawn as in the app. A screen's
 * `tooltip` names an element whose `title` the page draws as a stand-in of the system's tooltip, which a browser
 * never shows in a capture.
 *
 * `window.koeScreenWindows` gives the window size and scale of the screens that are not taken at the harness's (their
 * `window`).
 */
const root = document.documentElement;

declare global {
  interface Window {
    /** The names of the screens, in capture order. */
    koeScreens?: readonly string[];
    /** The screens taken against appsim, which the runner starts for them with `--account`. */
    koeBillingScreens?: readonly string[];
    /** The screens taken at a window size of their own, by name. */
    koeScreenWindows?: Readonly<Record<string, ScreenWindow>>;
    /** The booted screen's context, to try things from the console. */
    koeScreen?: ScreenContext;
  }
}

async function main(): Promise<void> {
  window.koeScreens = SCREENS.map((screen) => screen.name);
  window.koeBillingScreens = SCREENS.flatMap((screen) => (screen.billing === true ? [screen.name] : []));
  window.koeScreenWindows = Object.fromEntries(SCREENS.flatMap((screen) => (screen.window === undefined ? [] : [[screen.name, screen.window]])));
  const params = new URLSearchParams(location.search);
  const name = params.get("screen");
  const mount = document.getElementById("root");
  if (mount === null) throw new Error("no #root");
  if (name === null) {
    // Opened by hand: the list of screens.
    createRoot(mount).render(
      <ul>
        {SCREENS.map((screen) => (
          <li key={screen.name}>
            <a href={`?screen=${screen.name}`}>{screen.name}</a>
          </li>
        ))}
      </ul>,
    );
    root.dataset["screenReady"] = "true";
    return;
  }
  const entry = screenNamed(name);
  if (entry === undefined) throw new Error(`unknown screen "${name}"; the screens are: ${SCREENS.map((s) => s.name).join(", ")}`);

  const osParam = params.get("os");
  const os = osParam === null ? DEFAULT_HARNESS_OS : harnessOsOf(osParam);
  if (os === null) throw new Error(`unknown system "${osParam}"`);
  const world = sampleWorld();
  entry.sample?.(world);
  const theme = params.get("theme");
  if (theme === "light" || theme === "dark") world.stores["organization"] = { ...world.stores["organization"], appTheme: theme };
  // The texts of the app in English unless `?lang=es`: the sample world is in English too.
  const ctx = await bootHarness(world, languageOf(params.get("lang") ?? "en"), os);
  window.koeScreen = ctx;
  window.addEventListener("pagehide", () => ctx.booted.stop());
  createRoot(mount).render(
    <StrictMode>
      <AppProvider app={ctx.app}>{entry.render === undefined ? <Window /> : entry.render(ctx)}</AppProvider>
      {os === "macos" && entry.render === undefined && <TrafficLights />}
    </StrictMode>,
  );
  await ctx.settle();
  await entry.open?.(ctx);
  await ctx.settle();
  if (entry.tooltip !== undefined) {
    const anchor = await ctx.waitFor(entry.tooltip);
    const holder = document.createElement("div");
    document.body.append(holder);
    createRoot(holder).render(<TooltipStandIn anchor={anchor} />);
    await ctx.settle();
  }
  if (entry.focus !== undefined) {
    // As a keyboard focus, so that :focus-visible shows the ring.
    (await ctx.waitFor(entry.focus)).focus({ focusVisible: true } as FocusOptions);
  }
  await document.fonts.ready;
  await ctx.settle();
  if (entry.render !== undefined) root.dataset["screenFullPage"] = "true";
  if (entry.hover !== undefined) root.dataset["screenHover"] = entry.hover;
  root.dataset["screenReady"] = "true";
}

/** The stand-in of the Mac's traffic lights over the window (screens.css), outside the app's tree. */
function TrafficLights() {
  return (
    <div className="koe-screens-traffic-lights" aria-hidden="true">
      <span />
      <span />
      <span />
    </div>
  );
}

/** The gap between an element and the tooltip under it. */
const TOOLTIP_GAP = 6;

/**
 * The stand-in of the system's tooltip: the `title` of `anchor`, line by line, in a small panel under it, its left
 * edge on the element's, moved to stay inside the window as a system tooltip is. Outside the app's tree; it takes no
 * input.
 */
function TooltipStandIn({ anchor }: { anchor: HTMLElement }) {
  const panel = useRef<HTMLDivElement>(null);
  const [at, setAt] = useState<{ x: number; y: number } | null>(null);
  const text = anchor.title;
  useLayoutEffect(() => {
    const element = panel.current;
    if (element === null) return;
    const box = anchor.getBoundingClientRect();
    const size = element.getBoundingClientRect();
    setAt(menuPlacement({ x: box.left, y: box.bottom + TOOLTIP_GAP }, { width: size.width, height: size.height }, { width: window.innerWidth, height: window.innerHeight }));
  }, [anchor]);
  if (text === "") return null;
  return (
    <div ref={panel} className="koe-screens-tooltip" aria-hidden="true" style={{ left: at?.x ?? 0, top: at?.y ?? 0, visibility: at === null ? "hidden" : "visible" }}>
      {text}
    </div>
  );
}

main().catch((error: unknown) => {
  root.dataset["screenError"] = error instanceof Error ? error.message : String(error);
  console.error(error);
});
