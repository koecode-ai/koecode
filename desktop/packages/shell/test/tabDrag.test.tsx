/* Dragging a rail tab onto the panels (one target, the four edges and the center of every panel, with a preview),
 * Ctrl+click (⌘+click on macOS) and the tab's tooltip. */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { sessionRef } from "@koe/state";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";
import { DRAG_THRESHOLD, type Feature, type PanelLayout, type PanelNode, SYSTEM_WINDOW_CHROME, type SessionTabId, type TabContribution, type TextKey, panelLeaves } from "../src/index";
import { type Mounted, SHARED, all, feature, mount, one } from "./support";

const OWN_MAIN = sessionRef(OWN_ENGINE_ID, SHARED);
const LINUX = { ...SYSTEM_WINDOW_CHROME, os: "linux" as const };

/*
 * jsdom lays nothing out. The rail's tabs are at x 0-40, one per 40 px down; the panels' container (and the drop
 * target over it while a tab is dragged) is x 100-900, y 0-600, so the panels are laid out in 800 × 600: the agent
 * alone and a tab beside it split it in two halves of 399.5 px, with the 1 px divider between them.
 */
const PANELS = { x: 100, y: 0, width: 800, height: 600 };
const realRect = Element.prototype.getBoundingClientRect;
const realElementFromPoint = document.elementFromPoint;
function boxOf(element: Element): [number, number, number, number] | undefined {
  if (element.matches(".koe-panels, .koe-panel-drop")) return [PANELS.x, PANELS.y, PANELS.width, PANELS.height];
  // One panel alone fills the container: what elementFromPoint finds without a drag.
  if (element.matches(".koe-panels > .koe-panel")) return [PANELS.x, PANELS.y, PANELS.width, PANELS.height];
  if (element.classList.contains("koe-session-rail-drag")) {
    const index = Array.from(element.parentElement?.querySelectorAll(".koe-session-rail-drag") ?? []).indexOf(element);
    return [0, index * 40, 40, 36];
  }
  return undefined;
}
beforeAll(() => {
  Element.prototype.getBoundingClientRect = function (this: Element) {
    const box = boxOf(this);
    if (box === undefined) return realRect.call(this);
    const [x, y, width, height] = box;
    return { x, y, width, height, left: x, top: y, right: x + width, bottom: y + height, toJSON: () => ({}) } as DOMRect;
  };
  // jsdom has no hit testing: the element painted on top at a point, among the ones laid out above, is the last one in
  // document order whose box holds it (the drop target is positioned over the panels, after them).
  document.elementFromPoint = (x: number, y: number): Element | null => {
    const hits = [...document.querySelectorAll("*")].filter((element) => {
      const box = boxOf(element);
      return box !== undefined && box[0] <= x && x < box[0] + box[2] && box[1] <= y && y < box[1] + box[3];
    });
    return hits.at(-1) ?? null;
  };
});
afterAll(() => {
  Element.prototype.getBoundingClientRect = realRect;
  document.elementFromPoint = realElementFromPoint;
});
afterEach(async () => {
  cleanup();
  // dnd-kit swallows clicks for 50 ms after a drag.
  await new Promise((done) => setTimeout(done, 60));
});

function testTab(id: SessionTabId, title: string, o: Partial<TabContribution> = {}): TabContribution {
  return { id, icon: "folder", title: title as TextKey, projectTab: false, render: () => <p data-content={id}>{id}</p>, ...o };
}
const tabsFeature = (): Feature =>
  feature("test-tabs", { tabs: [testTab("git", "test_git"), testTab("plan", "test_plan", { projectTab: true }), testTab("files", "test_files")] });

const tabButton = (m: Mounted, id: SessionTabId): HTMLElement => one(m.container, `[role="tab"][data-tab="${id}"]`);
/** The tab of each panel, in reading order. */
const panels = (m: Mounted): (string | undefined)[] => all(m.container, '.koe-panel').map((panel) => panel.dataset["tab"]);
/** The layout saved for the session, written as its shape: `H(agent V(files git))`; "none" before any. */
function saved(m: Mounted): string {
  const layout: PanelLayout | undefined = m.app.navigation.layout(OWN_MAIN);
  const text = (n: PanelNode): string => (n.type === "leaf" ? n.active : `${n.axis === "horizontal" ? "H" : "V"}(${n.children.map(text).join(" ")})`);
  return layout === undefined ? "none" : text(layout.root);
}
const target = (m: Mounted): HTMLElement | null => m.container.querySelector(".koe-panel-drop");
const preview = (m: Mounted): HTMLElement | null => m.container.querySelector(".koe-panel-drop-preview");
/** Where the preview is drawn, in the panels' container, and the zone it is for. */
function previewOf(m: Mounted): { zone: string | undefined; left: string; top: string; width: string; height: string } | null {
  const shown = preview(m);
  if (shown === null) return null;
  const { left, top, width, height } = shown.style;
  return { zone: shown.dataset["zone"], left, top, width, height };
}

async function open(o: { language?: "en" | "es"; linux?: boolean } = {}): Promise<Mounted> {
  const m = await mount({ features: [tabsFeature()], ...(o.language === undefined ? {} : { language: o.language }), ...(o.linux ? { windowChrome: LINUX } : {}) });
  fireEvent.click(one(m.container, `.koe-session-row[data-ref="${OWN_ENGINE_ID}/${SHARED}"]`));
  return m;
}

const pointer = { pointerId: 1, isPrimary: true, pointerType: "mouse" };
const moveTo = (x: number, y: number) => fireEvent.pointerMove(document, { ...pointer, buttons: 1, clientX: x, clientY: y });
/** Moves the pointer to `x`, `y` of the panels' container. */
const over = (x: number, y: number) => moveTo(PANELS.x + x, PANELS.y + y);

/** Presses tab `id` and drags it past the threshold, still over the rail. */
function pickUp(m: Mounted, id: SessionTabId) {
  const tab = tabButton(m, id);
  const index = all(m.container, ".koe-session-rail-drag").findIndex((wrapper) => wrapper.contains(tab));
  const y = index * 40 + 18;
  fireEvent.pointerDown(tab, { ...pointer, button: 0, buttons: 1, clientX: 18, clientY: y });
  moveTo(18 + DRAG_THRESHOLD + 2, y);
  moveTo(18 + DRAG_THRESHOLD + 6, y);
}

function release(x: number, y: number) {
  fireEvent.pointerUp(document, { ...pointer, button: 0, buttons: 0, clientX: x, clientY: y });
}

/** Drags tab `id` to `x`, `y` of the panels' container and drops it there. */
function drag(m: Mounted, id: SessionTabId, x: number, y: number) {
  pickUp(m, id);
  over(x, y);
  release(PANELS.x + x, PANELS.y + y);
}

describe("dragging a rail tab", () => {
  it("covers the panels with one target only while a tab is dragged, and previews where the pointer would drop it", async () => {
    const m = await open();
    // Without a drag there is no target: what is under the pointer over the panels is the panel.
    expect(target(m)).toBeNull();
    expect(document.elementFromPoint(500, 300)).toBe(one(m.container, '.koe-panel[data-tab="agent"]'));
    pickUp(m, "git");
    expect(target(m)).not.toBeNull();
    expect(document.elementFromPoint(500, 300)).toBe(target(m));
    // Over the rail, nothing is previewed.
    expect(previewOf(m)).toBeNull();
    // Each edge previews the half of the panel the new one takes; the center the whole panel.
    over(750, 300);
    expect(previewOf(m)).toEqual({ zone: "right", left: "400.5px", top: "0px", width: "399.5px", height: "600px" });
    over(50, 300);
    expect(previewOf(m)).toEqual({ zone: "left", left: "0px", top: "0px", width: "399.5px", height: "600px" });
    over(400, 20);
    expect(previewOf(m)).toEqual({ zone: "top", left: "0px", top: "0px", width: "800px", height: "299.5px" });
    over(400, 580);
    expect(previewOf(m)).toEqual({ zone: "bottom", left: "0px", top: "300.5px", width: "800px", height: "299.5px" });
    over(400, 300);
    expect(previewOf(m)).toEqual({ zone: "center", left: "0px", top: "0px", width: "800px", height: "600px" });
    release(PANELS.x + 400, 300);
    expect(target(m)).toBeNull();
    expect(panels(m)).toEqual(["git"]);
  });

  it("splits the panel on the edge it falls on and joins it on its center, on one to three panels (splitTab, joinTab)", async () => {
    const zones: readonly [string, number, number, string][] = [
      ["left", 50, 300, "H(git agent)"],
      ["right", 750, 300, "H(agent git)"],
      ["top", 400, 20, "V(git agent)"],
      ["bottom", 400, 580, "V(agent git)"],
      ["center", 400, 300, "git"],
    ];
    for (const [zone, x, y, shape] of zones) {
      const m = await open();
      drag(m, "git", x, y);
      expect(saved(m), zone).toBe(shape);
      cleanup();
      // dnd-kit swallows clicks for 50 ms after a drag: the next window's click on the session would be lost.
      await new Promise((done) => setTimeout(done, 60));
    }
    const m = await open();
    drag(m, "git", 750, 300);
    expect(panels(m)).toEqual(["agent", "git"]);
    // Each drop is said in the panels' live region.
    const region = one(m.container, '.koe-session [aria-live="polite"]');
    expect(region.textContent).toBe("Panel nuevo: Git (prueba)");
    // Two panels: Files on top of Git, which has room for both down.
    drag(m, "files", 600, 40);
    expect(saved(m)).toBe("H(agent V(files git))");
    expect(panels(m)).toEqual(["agent", "files", "git"]);
    // Three panels: the plan on the agent's center takes its place; the agent goes back to the rail.
    drag(m, "plan", 200, 300);
    expect(saved(m)).toBe("H(plan V(files git))");
    expect(region.textContent).toBe("Movido a otro panel: Plan (prueba)");
    // Git on the bottom edge of Files, where the two do not fit down (299.5 px for 160 + 1 + 160): it takes Files'
    // place, and its own panel, emptied, closes.
    drag(m, "git", 600, 280);
    expect(saved(m)).toBe("H(plan git)");
    // Files on the plan's top edge, where they fit.
    drag(m, "files", 200, 40);
    expect(saved(m)).toBe("H(V(files plan) git)");
    expect(panels(m)).toEqual(["files", "plan", "git"]);
    // The layout is the session's own, kept for the next launch; the dropped tab's panel has the focus.
    const layout = m.app.navigation.layout(OWN_MAIN)!;
    expect(panelLeaves(layout).find((leaf) => leaf.id === layout.focus)?.active).toBe("files");
  });

  it("takes an edge where the two panels would not fit by their minimums as the center", async () => {
    const m = await open();
    drag(m, "git", 750, 300);
    pickUp(m, "plan");
    // The agent's half is 399.5 px across: the agent (280) and the plan (240) do not fit side by side.
    over(40, 300);
    expect(previewOf(m)).toEqual({ zone: "center", left: "0px", top: "0px", width: "399.5px", height: "600px" });
    release(PANELS.x + 40, 300);
    expect(saved(m)).toBe("H(plan git)");
  });

  it("takes the whole right side over two stacked panels, and the whole bottom under two side by side, as the preview shows", async () => {
    const root = (m: Mounted) => {
      const shown = preview(m)!;
      const { left, top, width, height } = shown.style;
      return { root: shown.dataset["root"], zone: shown.dataset["zone"], left, top, width, height };
    };
    let m = await open();
    drag(m, "git", 400, 580);
    expect(saved(m)).toBe("V(agent git)");
    pickUp(m, "plan");
    over(790, 150);
    expect(root(m)).toEqual({ root: "right", zone: undefined, left: "400.5px", top: "0px", width: "399.5px", height: "600px" });
    release(PANELS.x + 790, 150);
    expect(target(m)).toBeNull();
    expect(saved(m)).toBe("H(V(agent git) plan)");
    expect(m.app.navigation.layout(OWN_MAIN)?.root).toMatchObject({ sizes: [0.5, 0.5] });
    expect(one(m.container, '.koe-session [aria-live="polite"]').textContent).toBe("Panel nuevo: Plan (prueba)");
    cleanup();
    await new Promise((done) => setTimeout(done, 60));
    m = await open();
    drag(m, "git", 750, 300);
    expect(saved(m)).toBe("H(agent git)");
    pickUp(m, "files");
    over(200, 590);
    expect(root(m)).toEqual({ root: "bottom", zone: undefined, left: "0px", top: "300.5px", width: "800px", height: "299.5px" });
    release(PANELS.x + 200, 590);
    expect(saved(m)).toBe("V(H(agent git) files)");
    const layout = m.app.navigation.layout(OWN_MAIN)!;
    expect(panelLeaves(layout).find((leaf) => leaf.id === layout.focus)?.active).toBe("files");
  });

  it("shows the dragged tab's icon and name in the chip that follows the pointer", async () => {
    let m = await open();
    expect(document.querySelector(".koe-tab-drag-chip")).toBeNull();
    pickUp(m, "git");
    let chip = one(document.body, ".koe-tab-drag-chip");
    expect(chip.dataset["tab"]).toBe("git");
    expect(one(chip, "svg.koe-icon").dataset["icon"]).toBeDefined();
    expect(one(chip, ".koe-tab-drag-chip-name").textContent).toBe("Git (prueba)");
    release(PANELS.x + 750, 300);
    // dnd-kit's overlay lets its content go once the drop's (empty) animation has resolved.
    await act(async () => {});
    expect(document.querySelector(".koe-tab-drag-chip")).toBeNull();
    cleanup();
    await new Promise((done) => setTimeout(done, 60));
    m = await open({ language: "en" });
    pickUp(m, "agent");
    chip = one(document.body, ".koe-tab-drag-chip");
    expect(one(chip, ".koe-tab-drag-chip-name").textContent).toBe("Agent");
    release(PANELS.x + 750, 300);
  });

  it("changes nothing on Escape, on a drop outside the panels, or on a drop that would change nothing", async () => {
    const m = await open();
    pickUp(m, "git");
    over(750, 300);
    expect(previewOf(m)?.zone).toBe("right");
    fireEvent.keyDown(document, { key: "Escape", code: "Escape" });
    expect(target(m)).toBeNull();
    release(PANELS.x + 750, 300);
    expect(panels(m)).toEqual(["agent"]);
    // Outside the panels, to the right of them.
    drag(m, "git", 850 + 100, 100);
    expect(panels(m)).toEqual(["agent"]);
    // The only tab shown, on its own panel: nothing is previewed, nothing changes.
    pickUp(m, "agent");
    over(750, 300);
    expect(preview(m)).toBeNull();
    release(PANELS.x + 750, 300);
    expect(panels(m)).toEqual(["agent"]);
    expect(saved(m)).toBe("none");
    // A plain click still shows the tab (once dnd-kit's 50 ms after a drag, when it swallows the click, are over).
    await act(() => new Promise((done) => setTimeout(done, 60)));
    fireEvent.click(tabButton(m, "files"));
    expect(panels(m)).toEqual(["files"]);
  });
});

describe("Ctrl+click on a rail tab", () => {
  it("opens a hidden tab on the right of the focused panel and closes the other panel it is in; a plain click shows", async () => {
    const m = await open({ linux: true });
    fireEvent.click(tabButton(m, "plan"), { ctrlKey: true });
    expect(panels(m)).toEqual(["agent", "plan"]);
    // The new panel has the focus: Ctrl+click on its own tab changes nothing.
    fireEvent.click(tabButton(m, "plan"), { ctrlKey: true });
    expect(panels(m)).toEqual(["agent", "plan"]);
    // From the agent's panel, it closes the plan's.
    fireEvent.click(tabButton(m, "agent"));
    fireEvent.click(tabButton(m, "plan"), { ctrlKey: true });
    expect(panels(m)).toEqual(["agent"]);
    fireEvent.click(tabButton(m, "agent"), { ctrlKey: true });
    expect(panels(m)).toEqual(["agent"]);
    fireEvent.click(tabButton(m, "git"));
    expect(panels(m)).toEqual(["git"]);
    fireEvent.contextMenu(tabButton(m, "files"));
    expect(m.app.contextMenu.constructor.name).toBe("FakeContextMenu");
    const menu = m.app.contextMenu as unknown as { texts(): string[]; dismiss(): void };
    expect(menu.texts()).toEqual(["Dividir a la izquierda", "Dividir a la derecha", "Dividir arriba", "Dividir abajo"]);
    act(() => menu.dismiss());
  });

  it("is ⌘+click on macOS", async () => {
    const m = await open();
    fireEvent.click(tabButton(m, "plan"), { metaKey: true });
    expect(panels(m)).toEqual(["agent", "plan"]);
    fireEvent.click(tabButton(m, "agent"));
    fireEvent.click(tabButton(m, "plan"), { metaKey: true });
    expect(panels(m)).toEqual(["agent"]);
  });
});

describe("a rail tab's tooltip", () => {
  it("names the tab and the three gestures, with ⌘ on macOS and Ctrl elsewhere, in English and Spanish", async () => {
    const titleOf = (m: Mounted) => tabButton(m, "agent").title;
    let m = await open({ linux: true });
    expect(titleOf(m)).toBe("Agente — arrastra, Ctrl+clic o clic derecho para dividir");
    expect(tabButton(m, "agent").getAttribute("aria-label")).toBe("Agente");
    cleanup();
    m = await open({ linux: true, language: "en" });
    expect(titleOf(m)).toBe("Agent — drag, Ctrl+click or right-click to split");
    cleanup();
    m = await open({ language: "en" });
    expect(titleOf(m)).toBe("Agent — drag, ⌘+click or right-click to split");
    cleanup();
    m = await open();
    expect(titleOf(m)).toBe("Agente — arrastra, ⌘+click o clic derecho para dividir");
  });
});
