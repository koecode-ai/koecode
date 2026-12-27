/*
 * The window's frame: the sidebar as a card whose top row drags the window, the strip over the
 * centre, the page's own window buttons on Windows and Linux, the edges that resize it on Windows, the corners it
 * clips itself to inside GTK's frame on Linux, and the collapse button.
 */
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { act, cleanup, fireEvent, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { MemoryFiles, type ResizeEdge, type WindowChrome, type WindowControls, type WindowFrameState } from "../src/index";
import { mount, one } from "./support";

/** Window controls that record what they are asked and report the frame they are told. */
class RecordingControls implements WindowControls {
  readonly calls: string[] = [];
  frame: WindowFrameState = { maximized: false, fullscreen: false, cornerRadius: 0 };
  private listener: (() => void) | null = null;
  minimize(): Promise<void> {
    this.calls.push("minimize");
    return Promise.resolve();
  }
  toggleMaximize(): Promise<void> {
    this.calls.push("toggleMaximize");
    return Promise.resolve();
  }
  close(): Promise<void> {
    this.calls.push("close");
    return Promise.resolve();
  }
  startResizeDragging(edge: ResizeEdge): Promise<void> {
    this.calls.push(`resize:${edge}`);
    return Promise.resolve();
  }
  state(): Promise<WindowFrameState> {
    return Promise.resolve(this.frame);
  }
  onFrameChanged(listener: () => void): () => void {
    this.listener = listener;
    return () => {
      this.listener = null;
    };
  }
  /** The window's frame changed: it tells the page. */
  changed(frame: WindowFrameState): void {
    this.frame = frame;
    this.listener?.();
  }
}

const WINDOWS: WindowChrome = { os: "windows", effect: "mica", buttons: { left: [], right: ["minimize", "maximize", "close"] }, resizeEdges: true };
const GNOME_LEFT: WindowChrome = { os: "linux", effect: "none", buttons: { left: ["close"], right: ["minimize"] } };
const MACOS: WindowChrome = { os: "macos", effect: "vibrancy", buttons: null };

afterEach(() => cleanup());

describe("the window's frame", () => {
  it("draws the sidebar as a card whose top row and the strip over the centre drag the window", async () => {
    const m = await mount({ windowChrome: MACOS });
    const card = one(m.container, ".koe-window-sidebar");
    expect(card.parentElement?.classList.contains("koe-window-sidebar-frame")).toBe(true);
    const top = one(card, ".koe-window-card-top");
    expect(top.hasAttribute("data-tauri-drag-region")).toBe(true);
    expect(one(m.container, ".koe-window-main > .koe-window-strip").hasAttribute("data-tauri-drag-region")).toBe(true);
    // The collapse button inside the drag row keeps its own clicks: it is not a drag region itself.
    const collapse = within(top).getByRole("button", { name: "Ocultar barra lateral" });
    expect(collapse.hasAttribute("data-tauri-drag-region")).toBe(false);
    // macOS: the system draws the traffic lights; the page draws no buttons and no resize edges.
    expect(m.container.querySelector(".koe-window-button")).toBeNull();
    expect(m.container.querySelector(".koe-window-resize-edge")).toBeNull();
    const root = document.documentElement;
    expect(root.dataset["windowControls"]).toBe("system");
    expect(root.dataset["windowEffect"]).toBe("vibrancy");
  });

  it("shows the Settings categories in the same card", async () => {
    const m = await mount();
    act(() => m.app.navigation.openSettings());
    const card = one(m.container, ".koe-window-sidebar");
    expect(card.querySelector(".koe-window-card-top")).not.toBeNull();
    expect(card.textContent).not.toBe("");
    expect(m.container.querySelector(".koe-window[data-view='settings'] .koe-window-main > .koe-window-strip")).not.toBeNull();
  });

  it("draws the own buttons on Windows, which minimize, maximize or restore, and close the window", async () => {
    const controls = new RecordingControls();
    const m = await mount({ windowChrome: WINDOWS, windowControls: controls });
    await m.settle();
    const strip = one(m.container, ".koe-window-main > .koe-window-strip");
    const buttons = within(strip).getAllByRole("button");
    expect(buttons.map((button) => button.getAttribute("aria-label"))).toEqual(["Minimizar", "Maximizar", "Cerrar"]);
    expect(buttons.map((button) => button.title)).toEqual(["Minimizar", "Maximizar", "Cerrar"]);
    for (const button of buttons) fireEvent.click(button);
    expect(controls.calls).toEqual(["minimize", "toggleMaximize", "close"]);
    expect(document.documentElement.dataset["windowControls"]).toBe("own");
    expect(document.documentElement.dataset["windowEffect"]).toBe("mica");

    // Maximized, the middle button restores.
    await act(async () => controls.changed({ maximized: true, fullscreen: false, cornerRadius: 0 }));
    await m.settle();
    expect(within(strip).getByRole("button", { name: "Restaurar" })).toBeTruthy();
  });

  it("follows the desktop's sides: GNOME's left buttons go in the card's top row", async () => {
    const m = await mount({ windowChrome: GNOME_LEFT, windowControls: new RecordingControls(), language: "en" });
    const top = one(m.container, ".koe-window-card-top");
    expect(within(top).getAllByRole("button").map((b) => b.getAttribute("aria-label"))).toEqual(["Close", "Main Menu", "Hide Sidebar"]);
    const strip = one(m.container, ".koe-window-main > .koe-window-strip");
    expect(within(strip).getAllByRole("button").map((b) => b.getAttribute("aria-label"))).toEqual(["Minimize"]);
  });

  it("resizes from the edges and corners, but not while the window fills the screen", async () => {
    const controls = new RecordingControls();
    const m = await mount({ windowChrome: WINDOWS, windowControls: controls });
    await m.settle();
    const edges = [...m.container.querySelectorAll<HTMLElement>(".koe-window-resize-edge")];
    expect(edges.map((edge) => edge.dataset["edge"]).sort()).toEqual(["East", "North", "NorthEast", "NorthWest", "South", "SouthEast", "SouthWest", "West"]);
    fireEvent.mouseDown(one(m.container, '.koe-window-resize-edge[data-edge="SouthEast"]'), { button: 0 });
    fireEvent.mouseDown(one(m.container, '.koe-window-resize-edge[data-edge="West"]'), { button: 2 });
    expect(controls.calls).toEqual(["resize:SouthEast"]);

    await act(async () => controls.changed({ maximized: true, fullscreen: false, cornerRadius: 0 }));
    await m.settle();
    expect(m.container.querySelector(".koe-window-resize-edge")).toBeNull();
  });

  it("on Linux leaves the edges to GTK's frame, and clips itself to its rounded corners while it rounds them", async () => {
    const controls = new RecordingControls();
    controls.frame = { maximized: false, fullscreen: false, cornerRadius: 12 };
    const m = await mount({ windowChrome: GNOME_LEFT, windowControls: controls });
    await m.settle();
    expect(m.container.querySelector(".koe-window-resize-edge")).toBeNull();
    const root = document.documentElement;
    expect(root.dataset["windowCorners"]).toBe("rounded");
    expect(root.style.getPropertyValue("--koe-window-corner-radius")).toBe("12px");

    // Maximized or tiled, GTK's corners are square: nothing is clipped.
    await act(async () => controls.changed({ maximized: true, fullscreen: false, cornerRadius: 0 }));
    await m.settle();
    expect(root.dataset["windowCorners"]).toBeUndefined();
    expect(root.style.getPropertyValue("--koe-window-corner-radius")).toBe("");

    // A theme with another radius.
    await act(async () => controls.changed({ maximized: false, fullscreen: false, cornerRadius: 8 }));
    await m.settle();
    expect(root.style.getPropertyValue("--koe-window-corner-radius")).toBe("8px");
    cleanup();
    expect(root.dataset["windowCorners"]).toBeUndefined();
  });

  it("marks full screen on the root, where the room for the traffic lights goes to 0", async () => {
    const controls = new RecordingControls();
    controls.frame = { maximized: false, fullscreen: true, cornerRadius: 0 };
    const m = await mount({ windowChrome: MACOS, windowControls: controls });
    await m.settle();
    expect(document.documentElement.dataset["windowFullscreen"]).toBe("true");
  });

  it("makes the welcome draggable, with the own buttons", async () => {
    const m = await mount({ welcome: true, windowChrome: WINDOWS, windowControls: new RecordingControls() });
    const strip = one(m.container, ".koe-window-welcome-strip");
    expect(strip.hasAttribute("data-tauri-drag-region")).toBe(true);
    expect(within(strip).getAllByRole("button")).toHaveLength(3);
    expect(m.container.querySelector(".koe-welcome")).not.toBeNull();
  });
});

describe("the collapse button", () => {
  it("hides the sidebar, stays at the left of the strip, and brings it back at the same width", async () => {
    const files = new MemoryFiles();
    const m = await mount({ files });
    act(() => m.app.navigation.setSidebarWidth(288));
    const hide = within(one(m.container, ".koe-window-card-top")).getByRole("button", { name: "Ocultar barra lateral" });
    expect(hide.title).toBe("Ocultar barra lateral");
    expect(hide.getAttribute("aria-expanded")).toBe("true");
    fireEvent.click(hide);
    expect(m.container.querySelector(".koe-window-sidebar")).toBeNull();
    expect(m.queryByRole("separator", { name: "Ancho de la barra lateral" })).toBeNull();
    const show = within(one(m.container, ".koe-window-main > .koe-window-strip")).getByRole("button", { name: "Mostrar barra lateral" });
    expect(show.getAttribute("aria-expanded")).toBe("false");

    // Closed and opened again: still collapsed.
    await m.stores.flush();
    expect(files.json("store/shell.json")).toEqual({ sidebarWidth: 288, sidebarCollapsed: true });
    cleanup();
    const again = await mount({ files, engines: m.engines });
    expect(again.container.querySelector(".koe-window-sidebar")).toBeNull();
    fireEvent.click(again.getByRole("button", { name: "Mostrar barra lateral" }));
    expect(one(again.container, ".koe-window-sidebar").style.width).toBe("288px");
  });

  it("is a button, so Enter and Space press it and it takes the keyboard focus", async () => {
    const m = await mount();
    const hide = m.getByRole("button", { name: "Ocultar barra lateral" });
    expect(hide.tagName).toBe("BUTTON");
    expect(hide.getAttribute("type")).toBe("button");
    hide.focus();
    expect(document.activeElement).toBe(hide);
  });
});

describe("the sidebar card's layer", () => {
  const styles = readFileSync(resolve(import.meta.dirname, "../src/styles.css"), "utf8");
  const tokens = readFileSync(resolve(import.meta.dirname, "../src/theme/tokens.css"), "utf8");
  const rule = (selector: string): string => {
    const at = styles.indexOf(`${selector} {`);
    expect(at, selector).toBeGreaterThanOrEqual(0);
    return styles.slice(at, styles.indexOf("}", at));
  };
  const declaration = (block: string, property: string): string | undefined =>
    new RegExp(`(?:^|[;{]\\s*)${property}:\\s*([^;]+);`, "u").exec(block)?.[1]?.trim();

  it("floats over the main column, so its shadow falls on the centre as on the Mac", () => {
    const frame = rule(".koe-window-sidebar-frame");
    expect(declaration(frame, "position")).toBe("relative");
    expect(declaration(frame, "z-index")).toBe("var(--koe-z-sidebar-card)");
    // Nothing clips the card's shadow at its edge: a frame that does lets the center cover it.
    expect(declaration(frame, "overflow")).toBeUndefined();
    expect(declaration(rule(".koe-window-sidebar"), "box-shadow")).toBe("var(--koe-sidebar-card-shadow)");
    // Above the separators (z-index 1), under the overlays.
    expect(/--koe-z-sidebar-card:\s*2;/u.test(tokens)).toBe(true);
  });

  it("clips to the frame only the window's background around the card", () => {
    const around = rule(".koe-window-sidebar-frame::before");
    expect(declaration(around, "box-shadow")).toBe("0 0 0 var(--koe-titlebar-h) var(--koe-window-bg)");
    expect(declaration(around, "clip-path")).toBe(
      "inset(calc(-1 * var(--koe-sidebar-card-inset)) 0 calc(-1 * var(--koe-sidebar-card-inset)) calc(-1 * var(--koe-sidebar-card-inset)))",
    );
    expect(declaration(around, "pointer-events")).toBe("none");
  });
});

describe("the window's rounded corners", () => {
  const styles = readFileSync(resolve(import.meta.dirname, "../src/styles.css"), "utf8");
  const rule = (selector: string): string => {
    const at = styles.indexOf(`${selector} {`);
    expect(at, selector).toBeGreaterThanOrEqual(0);
    return styles.slice(at, styles.indexOf("}", at));
  };

  it("clip the body, menus and dialogs included, and leave nothing painted outside them", () => {
    const body = rule(':root[data-window-corners="rounded"] body');
    expect(body).toContain("clip-path: inset(0 round var(--koe-window-corner-radius));");
    // The body's background would be painted on the whole canvas, outside the clip.
    expect(body).toContain("background: transparent;");
    expect(rule(':root[data-window-corners="rounded"] #root')).toContain("background: var(--koe-content-bg);");
  });
});
