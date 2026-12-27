/* Every gesture on a session's panels as operations of the common model (panelGestures.ts), on layouts of one to four
 * panels: a click on the rail and what the app opens is `showTab`, a click inside a panel `focusLeaf`, Ctrl+click
 * `splitTab` beside the focused panel or `closeLeaf`, a tab dropped on a panel's edge `splitTab` and on its center
 * `joinTab`, and on the outer edge of them all `splitRoot`, where `panelDropOffer` says with its preview; the menu's and the shortcuts' «Dividir…» `splitTab` beside the
 * focused panel, «Cerrar panel» `closeLeaf` and the shortcuts' moves `moveFocus`. */
import { describe, expect, it } from "vitest";
import {
  AGENT_ALONE,
  type PanelGesture,
  type PanelLayout,
  type PanelDropZone,
  type PanelEdge,
  type PanelNode,
  type PanelSize,
  type SessionTabId,
  drawnPanels,
  focusLeaf,
  focusedTab,
  hiddenTabs,
  joinTab,
  leafIdContaining,
  otherPanelTabs,
  panelDropOffer,
  panelGesture,
  panelLeaves,
  panelNews,
  panelPlacement,
  showTab,
  splitRoot,
  splitTab,
} from "../src/index";

const NONE: ReadonlySet<SessionTabId> = new Set();
import { h, layout, v } from "./panelTree";

/** What a layout shows, written as its shape: `H(agent V(files git))`. */
function shown(l: PanelLayout): string {
  const text = (n: PanelNode): string => (n.type === "leaf" ? n.active : `${n.axis === "horizontal" ? "H" : "V"}(${n.children.map(text).join(" ")})`);
  return text(l.root);
}

/** The sizes of every split, depth first. */
function sizes(l: PanelLayout): number[][] {
  const all: number[][] = [];
  const walk = (n: PanelNode): void => {
    if (n.type === "leaf") return;
    all.push(n.sizes.map((s) => Math.round(s * 1000) / 1000));
    n.children.forEach(walk);
  };
  walk(l.root);
  return all;
}

const ONE = layout("agent");
const TWO = layout(h("agent", "git"));
const THREE = layout(h([0.6, 0.4], "agent", v([0.3, 0.7], "files", "git")));
const FOUR = layout(h([0.5, 0.5], "agent", v([0.4, 0.6], "files", h("tasks", "git"))));

/** `l` with the focus on its leaf `id`. */
const focused = (l: PanelLayout, id: number): PanelLayout => ({ ...l, focus: id });

const act = (l: PanelLayout | undefined, gesture: PanelGesture, hidden = NONE): PanelLayout => panelGesture(l, hidden, gesture);
const on = (l: PanelLayout, kind: "show" | "toggleBeside" | "closePanel", tab: SessionTabId): string => shown(act(l, { kind, tab }));
const dropped = (l: PanelLayout, tab: SessionTabId, leaf: number, zone: PanelDropZone): string => shown(act(l, { kind: "drop", tab, target: { leaf, zone } }));

describe("panel gestures", () => {
  it("stack a split below the focused panel and start from the agent without a saved layout", () => {
    // Three stacked: a split below the second panel of a vertical split goes into it.
    const two = act(ONE, { kind: "split", tab: "files", edge: "bottom" });
    expect(shown(two)).toBe("V(agent files)");
    expect(two.focus).toBe(leafIdContaining(two, "files"));
    expect(shown(act(two, { kind: "split", tab: "git", edge: "bottom" }))).toBe("V(agent files git)");
    // Without anything saved, the agent alone.
    expect(shown(act(undefined, { kind: "split", tab: "files", edge: "right" }))).toBe("H(agent files)");
  });

  it("close the panel of a tab on screen and the focused one as closeLeaf, keeping the shares of the rest (the menu's and the shortcut's «Cerrar panel»)", () => {
    const closedRight = act(THREE, { kind: "closePanel", tab: "files" });
    expect(shown(closedRight)).toBe("H(agent git)");
    expect(sizes(closedRight)).toEqual([[0.6, 0.4]]);
    // The first panel closes like any other; the last one never does, and a tab off screen closes nothing.
    expect(shown(act(THREE, { kind: "closePanel", tab: "agent" }))).toBe("V(files git)");
    expect(on(ONE, "closePanel", "agent")).toBe("agent");
    expect(act(ONE, { kind: "closeFocused" })).toEqual(ONE);
    expect(act(THREE, { kind: "closePanel", tab: "tasks" })).toEqual(THREE);
  });

  it("move the focus to the panel on each side as moveFocus, on the panels drawn, keeping the hidden tabs' places", () => {
    // Right of the agent, Git shares more of its side (0.7) than Files (0.3).
    expect(act(THREE, { kind: "moveFocus", direction: "right" }).focus).toBe(3);
    expect(act(focused(THREE, 3), { kind: "moveFocus", direction: "up" }).focus).toBe(2);
    expect(act(focused(THREE, 2), { kind: "moveFocus", direction: "down" }).focus).toBe(3);
    // Files hidden: Git is right of the agent as drawn, and Files stays saved where it was.
    const moved = act(THREE, { kind: "moveFocus", direction: "right" }, hiddenTabs(["agent", "git"]));
    expect(shown(moved)).toBe(shown(THREE));
    expect(moved.focus).toBe(3);
  });

  it("show a rail tab as showTab: where it is, with that panel's focus, or in the focused panel, with 1 to 4 panels and the focus on each", () => {
    const tabs: SessionTabId[] = ["agent", "files", "git", "tasks", "web", "shell"];
    for (const each of [ONE, TWO, THREE, FOUR]) {
      for (const leaf of panelLeaves(each)) {
        const start = focused(each, leaf.id);
        for (const tab of tabs) {
          const after = act(start, { kind: "show", tab });
          expect(after).toEqual(showTab(start, tab));
          const shownIn = leafIdContaining(start, tab);
          // A tab on screen only takes its panel's focus: nothing else moves.
          if (shownIn !== undefined) expect(after).toEqual(focusLeaf(start, shownIn));
          else expect(after.focus).toBe(leaf.id);
        }
      }
    }
  });

  it("open a tab off screen in the focused panel, whichever it is, and keep the dividers where they were", () => {
    // The focus on Git, the third panel: Tasks takes its place, and the others stay.
    const onGit = focused(THREE, 3);
    const tasks = act(onGit, { kind: "show", tab: "tasks" });
    expect(shown(tasks)).toBe("H(agent V(files tasks))");
    expect(tasks.focus).toBe(3);
    expect(sizes(tasks)).toEqual([[0.6, 0.4], [0.3, 0.7]]);
    // A tab shown in another panel is activated there: no swap with the first panel.
    expect(shown(act(onGit, { kind: "show", tab: "agent" }))).toBe(shown(THREE));
    expect(act(onGit, { kind: "show", tab: "agent" }).focus).toBe(1);
    expect(on(ONE, "show", "files")).toBe("files");
  });

  it("give the focus to a panel clicked inside, and keep the hidden tabs' places in the saved layout", () => {
    for (const each of [ONE, TWO, THREE, FOUR]) {
      for (const leaf of panelLeaves(each)) expect(act(each, { kind: "focus", leaf: leaf.id })).toEqual(focusLeaf(each, leaf.id));
    }
    // Files hidden: a click on Git's panel moves the focus and Files stays saved where it was.
    const clicked = act(THREE, { kind: "focus", leaf: 3 }, hiddenTabs(["agent", "git"]));
    expect(shown(clicked)).toBe(shown(THREE));
    expect(clicked.focus).toBe(3);
    // A leaf the layout does not have changes nothing.
    expect(act(THREE, { kind: "focus", leaf: 99 })).toEqual(THREE);
  });

  it("tell the focused panel's tab, selected in the rail, from the other panels' tabs, accented", () => {
    expect(focusedTab(ONE)).toBe("agent");
    expect(focusedTab(focused(FOUR, 3))).toBe("tasks");
    expect([...otherPanelTabs(focused(FOUR, 3))].sort()).toEqual(["agent", "files", "git"]);
    expect([...otherPanelTabs(ONE)]).toEqual([]);
  });

  it("draw the agent in place of a main tab that is hidden or nobody registers; a side panel whose tab is hidden closes, as the Mac's sanitizeDetachedTabs", () => {
    const visible = (...tabs: SessionTabId[]) => hiddenTabs(tabs);
    expect(shown(drawnPanels(layout("tasks"), visible("agent", "files")))).toBe("agent");
    expect(shown(drawnPanels(layout(h("files", "tasks")), visible("agent", "files")))).toBe("files");
    // The third one takes the right one's place.
    expect(shown(drawnPanels(layout(h("agent", v("tasks", "files"))), visible("agent", "files")))).toBe("H(agent files)");
    const drawn = drawnPanels(THREE, visible("agent", "files"));
    expect(shown(drawn)).toBe("H(agent files)");
    expect(sizes(drawn)).toEqual([[0.6, 0.4]]);
    expect(drawnPanels(undefined, visible("agent"))).toEqual(AGENT_ALONE);
    // A project tab saved on a session that has no project now.
    expect(shown(drawnPanels(layout(h("plan", "files")), visible("agent", "files")))).toBe("H(agent files)");
    // A hidden main tab whose agent was on the right: the agent is not shown twice.
    expect(shown(drawnPanels(layout(h("git", v("agent", "files"))), visible("agent", "files")))).toBe("H(agent files)");
  });

  it("leave the saved layout as it is while a tab is hidden, so it comes back to its place when it shows again", () => {
    const saved = THREE;
    const withoutFiles = drawnPanels(saved, hiddenTabs(["agent", "git"]));
    expect(shown(withoutFiles)).toBe("H(agent git)");
    // Moving a divider meanwhile writes on the saved layout, with the hidden tab still in it.
    const resized = act(saved, { kind: "resize", path: [], sizes: [0.4, 0.6] }, hiddenTabs(["agent", "git"]));
    expect(shown(resized)).toBe("H(agent V(files git))");
    expect(sizes(resized)).toEqual([[0.4, 0.6], [0.3, 0.7]]);
    expect(shown(drawnPanels(resized, hiddenTabs(["agent", "files", "git"])))).toBe("H(agent V(files git))");
  });

  it("drop a tab on a panel's edge as splitTab and on its center as joinTab, on 1 to 4 panels (the Mac's .drop)", () => {
    expect(dropped(ONE, "git", 1, "right")).toBe("H(agent git)");
    expect(dropped(ONE, "git", 1, "left")).toBe("H(git agent)");
    expect(dropped(ONE, "git", 1, "top")).toBe("V(git agent)");
    expect(dropped(ONE, "git", 1, "bottom")).toBe("V(agent git)");
    expect(dropped(ONE, "git", 1, "center")).toBe("git");
    // Three stacked: a split of the same axis takes the new panel in.
    expect(dropped(THREE, "tasks", 2, "bottom")).toBe("H(agent V(files tasks git))");
    expect(dropped(THREE, "tasks", 3, "right")).toBe("H(agent V(files H(git tasks)))");
    // A tab shown elsewhere leaves its panel, which closes if it empties.
    expect(dropped(THREE, "git", 1, "left")).toBe("H(git agent files)");
    expect(dropped(THREE, "agent", 3, "center")).toBe("V(files agent)");
    for (const each of [ONE, TWO, THREE, FOUR]) {
      for (const leaf of panelLeaves(each)) {
        for (const tab of ["agent", "files", "git", "tasks", "web"] as SessionTabId[]) {
          for (const zone of ["left", "right", "top", "bottom"] as const) {
            expect(act(each, { kind: "drop", tab, target: { leaf: leaf.id, zone } })).toEqual(splitTab(each, tab, leaf.id, zone));
          }
          expect(act(each, { kind: "drop", tab, target: { leaf: leaf.id, zone: "center" } })).toEqual(joinTab(each, tab, leaf.id));
        }
      }
    }
  });

  it("change nothing when a tab falls on its own panel alone", () => {
    for (const zone of ["left", "right", "top", "bottom", "center"] as const) expect(dropped(ONE, "agent", 1, zone)).toBe("agent");
    expect(dropped(THREE, "files", 2, "center")).toBe(shown(THREE));
    expect(dropped(THREE, "files", 2, "bottom")).toBe(shown(THREE));
  });

  it("Ctrl+click opens a tab on the right of the focused panel, and closes the other panel a tab is in (the Mac's toggleBeside)", () => {
    const open = act(ONE, { kind: "toggleBeside", tab: "tasks" });
    expect(shown(open)).toBe("H(agent tasks)");
    // The new panel has the focus: Ctrl+click on its own tab changes nothing; from the agent's panel it closes it.
    expect(on(open, "toggleBeside", "tasks")).toBe("H(agent tasks)");
    expect(on(focused(open, 1), "toggleBeside", "tasks")).toBe("agent");
    // On the right of whichever panel has the focus.
    expect(on(focused(THREE, 2), "toggleBeside", "tasks")).toBe("H(agent V(H(files tasks) git))");
    expect(on(focused(THREE, 3), "toggleBeside", "files")).toBe("H(agent git)");
    expect(on(focused(THREE, 1), "toggleBeside", "git")).toBe("H(agent files)");
    for (const each of [ONE, TWO, THREE, FOUR]) {
      for (const leaf of panelLeaves(each)) {
        const start = focused(each, leaf.id);
        for (const tab of ["agent", "files", "git", "tasks", "web"] as SessionTabId[]) {
          const shownIn = leafIdContaining(start, tab);
          const after = act(start, { kind: "toggleBeside", tab });
          if (shownIn !== undefined && shownIn !== leaf.id) expect(panelLeaves(after).length).toBe(panelLeaves(start).length - 1);
          else if (shownIn === undefined) expect(panelLeaves(after).length).toBe(panelLeaves(start).length + 1);
          else expect(after).toEqual(start);
        }
      }
    }
  });

  it("write a divider's shares on the split drawn at its path, and nothing for a path that names no split", () => {
    const resized = act(THREE, { kind: "resize", path: [1], sizes: [0.2, 0.8] });
    expect(sizes(resized)).toEqual([[0.6, 0.4], [0.2, 0.8]]);
    expect(act(THREE, { kind: "resize", path: [0], sizes: [0.2, 0.8] })).toBe(THREE);
    // Three stacked panels: only the two around the divider change.
    const stacked = layout(v("agent", "files", "git"));
    expect(sizes(act(stacked, { kind: "resize", path: [], sizes: [1 / 3, 0.5, 1 / 6] }))).toEqual([[0.333, 0.5, 0.167]]);
  });

  it("place an agent's page by the common rule: in the agent's panel, beside it for split, and where it is when it is already shown", () => {
    expect(shown(act(TWO, { kind: "webPage" }))).toBe("H(web git)");
    expect(shown(act(TWO, { kind: "webPage", presentation: "split" }))).toBe("H(agent web git)");
    expect(shown(act(TWO, { kind: "webPage", presentation: "fullscreen" }))).toBe("H(web git)");
    const withPage = layout(h("agent", "web"));
    expect(shown(act(withPage, { kind: "webPage" }))).toBe("H(agent web)");
    expect(shown(act(withPage, { kind: "webPage", presentation: "split" }))).toBe("H(agent web)");
    expect(shown(act(withPage, { kind: "webPage", presentation: "fullscreen" }))).toBe("web");
  });

  it("take a page that goes out of the layout, as the Mac's closeWebPage, so the next one is a page not on screen", () => {
    // Beside the agent: the agent alone, and the next page without a presentation in its panel; with split, beside it.
    const closed = act(act(ONE, { kind: "webPage", presentation: "split" }), { kind: "closeWebPage" });
    expect(shown(closed)).toBe("agent");
    expect(shown(act(closed, { kind: "webPage" }))).toBe("web");
    expect(shown(act(closed, { kind: "webPage", presentation: "split" }))).toBe("H(agent web)");
    // In the agent's panel, two and three panels: the agent comes back to it, the others stay with their shares.
    expect(shown(act(act(TWO, { kind: "webPage" }), { kind: "closeWebPage" }))).toBe("H(agent git)");
    const three = act(act(THREE, { kind: "webPage", presentation: "split" }), { kind: "closeWebPage" });
    expect(shown(three)).toBe("H(agent V(files git))");
    expect(sizes(three)).toEqual([[0.6, 0.4], [0.3, 0.7]]);
    // The page alone in the main panel, with its own leaf: the agent takes the main panel's place, as it was drawn.
    expect(shown(act(layout(h("web", "git")), { kind: "closeWebPage" }))).toBe("H(agent git)");
    // A hidden tab keeps its place in the saved layout; a layout without the page does not change.
    const hidden = new Set<SessionTabId>(["files"]);
    expect(shown(act(layout(h("agent", v("files", "web"))), { kind: "closeWebPage" }, hidden))).toBe("H(agent files)");
    expect(act(THREE, { kind: "closeWebPage" })).toEqual(THREE);
    expect(shown(act(undefined, { kind: "closeWebPage" }))).toBe("agent");
  });
});

/*
 * A tab dragged over the panels (`panelDropOffer`): the panel and zone under the pointer over the panels as drawn, and
 * the preview, the rectangle of the leaf that shows the tab once dropped. In the panels' container, 1000 × 600 unless
 * said: the agent alone splits in two across (280 + 1 + 240) and down (200 + 1 + 160).
 */
describe("a tab dragged over the panels", () => {
  const ROOMY: PanelSize = { width: 1000, height: 600 };
  /** A point of `leaf` drawn in `container`, a sixth of the panel in from `zone`'s edge, or its middle (the Mac's seed). */
  function pointIn(l: PanelLayout, leaf: number, zone: PanelDropZone, container: PanelSize = ROOMY): { x: number; y: number } {
    const frame = panelPlacement(l, container).leaves.find((placed) => placed.leaf === leaf)!;
    const midX = frame.x + frame.width / 2;
    const midY = frame.y + frame.height / 2;
    switch (zone) {
      case "left":
        return { x: frame.x + frame.width / 6, y: midY };
      case "right":
        return { x: frame.x + frame.width - frame.width / 6, y: midY };
      case "top":
        return { x: midX, y: frame.y + frame.height / 6 };
      case "bottom":
        return { x: midX, y: frame.y + frame.height - frame.height / 6 };
      case "center":
        return { x: midX, y: midY };
    }
  }
  /** The rectangle `leaf` of `l` is drawn at in `container`. */
  function frameOf(l: PanelLayout, leaf: number, container: PanelSize = ROOMY) {
    const placed = panelPlacement(l, container).leaves.find((item) => item.leaf === leaf)!;
    return { x: placed.x, y: placed.y, width: placed.width, height: placed.height };
  }

  it("offer each edge and the center of each panel, with the preview the leaf of the tab in the layout the drop leaves, on 1 to 3 panels", () => {
    const zones = ["left", "right", "top", "bottom", "center"] as const;
    let offers = 0;
    for (const each of [ONE, TWO, THREE, layout(v("agent", "files", "git"))]) {
      for (const leaf of panelLeaves(each)) {
        for (const tab of ["agent", "files", "git", "tasks"] as SessionTabId[]) {
          for (const zone of zones) {
            const offer = panelDropOffer(each, tab, pointIn(each, leaf.id, zone), ROOMY);
            const after = act(each, { kind: "drop", tab, target: { leaf: leaf.id, zone } });
            if (offer === undefined) {
              // Nothing is offered only for a drop that changes nothing, or an edge that does not fit.
              const center = act(each, { kind: "drop", tab, target: { leaf: leaf.id, zone: "center" } });
              const same = (l: PanelLayout): boolean => JSON.stringify(l) === JSON.stringify(each);
              expect(same(after) || same(center)).toBe(true);
              continue;
            }
            offers++;
            const done = act(each, { kind: "drop", tab, target: offer.target });
            expect(offer.target.leaf).toBe(leaf.id);
            expect(offer.preview).toEqual(frameOf(done, done.focus));
            expect(leafIdContaining(done, tab)).toBe(done.focus);
          }
        }
      }
    }
    expect(offers).toBeGreaterThan(100);
  });

  it("preview half of the panel on an edge and the whole panel on the center", () => {
    expect(panelDropOffer(ONE, "git", { x: 900, y: 300 }, ROOMY)).toEqual({ target: { leaf: 1, zone: "right" }, preview: { x: 500.5, y: 0, width: 499.5, height: 600 } });
    expect(panelDropOffer(ONE, "git", { x: 100, y: 300 }, ROOMY)).toEqual({ target: { leaf: 1, zone: "left" }, preview: { x: 0, y: 0, width: 499.5, height: 600 } });
    expect(panelDropOffer(ONE, "git", { x: 500, y: 50 }, ROOMY)).toEqual({ target: { leaf: 1, zone: "top" }, preview: { x: 0, y: 0, width: 1000, height: 299.5 } });
    expect(panelDropOffer(ONE, "git", { x: 500, y: 550 }, ROOMY)).toEqual({ target: { leaf: 1, zone: "bottom" }, preview: { x: 0, y: 300.5, width: 1000, height: 299.5 } });
    expect(panelDropOffer(ONE, "git", { x: 500, y: 300 }, ROOMY)).toEqual({ target: { leaf: 1, zone: "center" }, preview: { x: 0, y: 0, width: 1000, height: 600 } });
    // On the right panel of two: the center is that panel; its left edge a third of the room, as the split leaves it.
    expect(panelDropOffer(TWO, "files", { x: 750, y: 300 }, ROOMY)).toEqual({ target: { leaf: 2, zone: "center" }, preview: { x: 500.5, y: 0, width: 499.5, height: 600 } });
    expect(panelDropOffer(TWO, "files", { x: 520, y: 300 }, ROOMY)?.preview).toEqual({ x: 500, y: 0, width: 249.5, height: 600 });
  });

  it("count an edge where the two panels do not fit by their minimums as the center (canSplit)", () => {
    // 520 px across: the agent (280) and Git (240) need 521 with the divider; down there is room.
    const narrow: PanelSize = { width: 520, height: 600 };
    expect(panelDropOffer(ONE, "git", { x: 500, y: 300 }, narrow)).toEqual({ target: { leaf: 1, zone: "center" }, preview: { x: 0, y: 0, width: 520, height: 600 } });
    expect(panelDropOffer(ONE, "git", { x: 10, y: 300 }, narrow)?.target).toEqual({ leaf: 1, zone: "center" });
    expect(panelDropOffer(ONE, "git", { x: 260, y: 590 }, narrow)?.target).toEqual({ leaf: 1, zone: "bottom" });
    expect(panelDropOffer(ONE, "git", { x: 260, y: 350 }, { width: 520, height: 360 })?.target).toEqual({ leaf: 1, zone: "center" });
    expect(panelDropOffer(ONE, "git", { x: 500, y: 300 }, { width: 521, height: 600 })?.target).toEqual({ leaf: 1, zone: "right" });
    // In compact mode only the focused panel is drawn, and nothing splits.
    const compact: PanelSize = { width: 1000, height: 300 };
    expect(panelDropOffer(THREE, "tasks", { x: 990, y: 150 }, compact)?.target).toEqual({ leaf: 1, zone: "center" });
  });

  it("offer nothing outside the panels, on a divider, before the container is laid out, or for a drop that changes nothing", () => {
    expect(panelDropOffer(ONE, "git", { x: 1001, y: 300 }, ROOMY)).toBeUndefined();
    expect(panelDropOffer(ONE, "git", { x: 500, y: -1 }, ROOMY)).toBeUndefined();
    // TWO's divider is the pixel between 499.5 and 500.5.
    expect(panelDropOffer(TWO, "files", { x: 500, y: 300 }, ROOMY)).toBeUndefined();
    expect(panelDropOffer(ONE, "git", { x: 0, y: 0 }, null)).toBeUndefined();
    expect(panelDropOffer(ONE, "git", { x: 0, y: 0 }, { width: 0, height: 0 })).toBeUndefined();
    expect(panelDropOffer(ONE, "agent", { x: 900, y: 300 }, ROOMY)).toBeUndefined();
    // Git on its own panel: nothing, once that panel has the focus (before, the drop gives it the focus, as on the Mac).
    expect(panelDropOffer(TWO, "git", { x: 750, y: 300 }, ROOMY)?.target).toEqual({ leaf: 2, zone: "center" });
    expect(panelDropOffer(focused(TWO, 2), "git", { x: 750, y: 300 }, ROOMY)).toBeUndefined();
  });
});

describe("a tab dragged to the outer edge of the panels", () => {
  const ROOMY: PanelSize = { width: 1600, height: 1000 };
  const SIDES = ["left", "right", "top", "bottom"] as const;
  /** A point `depth` in from `side` of the container, `along` it (a share of its length). */
  const at = (side: PanelEdge, size: PanelSize = ROOMY, along = 0.3, depth = 5): { x: number; y: number } =>
    side === "left" || side === "right"
      ? { x: side === "left" ? depth : size.width - depth, y: size.height * along }
      : { x: size.width * along, y: side === "top" ? depth : size.height - depth };

  it("offers the whole side with 2, 3 and 4 panels: the preview is the new panel's rectangle, from side to side", () => {
    for (const each of [TWO, layout(v("agent", "git")), THREE, FOUR]) {
      for (const side of SIDES) {
        // Along the side, also over a divider that reaches it (half of it).
        for (const along of [0.3, 0.5, 0.9]) {
          const offer = panelDropOffer(each, "web", at(side, ROOMY, along), ROOMY)!;
          expect(offer.target, `${shown(each)} ${side}`).toEqual({ root: side });
          const done = act(each, { kind: "drop", tab: "web", target: offer.target });
          expect(done).toEqual(splitRoot(each, "web", side));
          const placed = panelPlacement(done, ROOMY).leaves.find((leaf) => leaf.leaf === done.focus)!;
          expect(placed.tab).toBe("web");
          expect(offer.preview).toEqual({ x: placed.x, y: placed.y, width: placed.width, height: placed.height });
          const across = side === "left" || side === "right";
          expect(across ? offer.preview.height : offer.preview.width).toBe(across ? ROOMY.height : ROOMY.width);
          expect(across ? offer.preview.x : offer.preview.y).toBe(side === "left" || side === "top" ? 0 : (across ? ROOMY.width : ROOMY.height) - (across ? offer.preview.width : offer.preview.height));
        }
      }
    }
  });

  it("is the panel's own zone past the strip, and always with one panel", () => {
    expect(panelDropOffer(TWO, "web", at("left", ROOMY, 0.3, 23), ROOMY)?.target).toEqual({ root: "left" });
    expect(panelDropOffer(TWO, "web", at("left", ROOMY, 0.3, 24), ROOMY)?.target).toEqual({ leaf: 1, zone: "left" });
    for (const side of SIDES) expect(panelDropOffer(ONE, "web", at(side), ROOMY)?.target).toEqual({ leaf: 1, zone: side });
  });

  it("goes by the panel below where the side does not fit or would change nothing", () => {
    // The agent over Git, 520 across: Web (240) beside the widest (280) needs 521. Down there is room for the three.
    const stacked = layout(v("agent", "git"));
    const narrow: PanelSize = { width: 520, height: 1000 };
    expect(panelDropOffer(stacked, "web", at("right", narrow), narrow)?.target).toEqual({ leaf: 1, zone: "center" });
    expect(panelDropOffer(stacked, "web", at("right", { ...narrow, width: 521 }), { ...narrow, width: 521 })?.target).toEqual({ root: "right" });
    expect(panelDropOffer(stacked, "web", at("bottom", narrow), narrow)?.target).toEqual({ root: "bottom" });
    // Compact: the focused panel is drawn alone, and only its center takes the tab.
    const compact: PanelSize = { width: 500, height: 300 };
    expect(panelDropOffer(TWO, "web", at("left", compact), compact)?.target).toEqual({ leaf: 1, zone: "center" });
    // Git takes the whole right side already: on its own panel's edge nothing is offered.
    expect(panelDropOffer(TWO, "git", at("right"), ROOMY)).toBeUndefined();
    // Its other sides do change the layout.
    expect(panelDropOffer(TWO, "git", at("left"), ROOMY)?.target).toEqual({ root: "left" });
    expect(panelDropOffer(TWO, "git", at("bottom"), ROOMY)?.target).toEqual({ root: "bottom" });
  });
});

describe("what a gesture says to the screen reader (panelNews)", () => {
  const said = (before: PanelLayout | undefined, gesture: PanelGesture): string | undefined => {
    const news = panelNews(before, gesture, panelGesture(before, NONE, gesture));
    return news === undefined ? undefined : `${news.text} ${news.tab}`;
  };

  it("says a split, a drop on an edge or Ctrl+click that opens, with the tab opened", () => {
    expect(said(undefined, { kind: "split", tab: "git", edge: "right" })).toBe("panel_announce_split git");
    expect(said(layout(h("agent", "files")), { kind: "drop", tab: "git", target: { leaf: 2, zone: "bottom" } })).toBe("panel_announce_split git");
    expect(said(layout("agent"), { kind: "toggleBeside", tab: "files" })).toBe("panel_announce_split files");
  });

  it("says a whole side taken, from the menu or a drop on the outer edge, as a split, and nothing when it took that side already", () => {
    const two = layout(h("agent", "files"));
    expect(said(two, { kind: "splitRoot", tab: "git", edge: "left" })).toBe("panel_announce_split git");
    expect(said(two, { kind: "splitRoot", tab: "files", edge: "right" })).toBeUndefined();
    expect(said(two, { kind: "drop", tab: "git", target: { root: "bottom" } })).toBe("panel_announce_split git");
    expect(said(two, { kind: "drop", tab: "files", target: { root: "right" } })).toBeUndefined();
  });

  it("says a drop on a center as a move, with the tab dropped", () => {
    expect(said(layout(h("agent", "files")), { kind: "drop", tab: "git", target: { leaf: 2, zone: "center" } })).toBe("panel_announce_moved git");
    // The agent leaves its own panel for the center of Files: still a move.
    expect(said(layout(h("agent", "files")), { kind: "drop", tab: "agent", target: { leaf: 2, zone: "center" } })).toBe("panel_announce_moved agent");
  });

  it("says a close (the menu, a shortcut, Ctrl+click, the island) with the tab of the panel that closed", () => {
    const two = layout(h("agent", "files"));
    expect(said(two, { kind: "closePanel", tab: "files" })).toBe("panel_announce_closed files");
    expect(said(focusLeaf(two, 2), { kind: "closeFocused" })).toBe("panel_announce_closed files");
    expect(said(two, { kind: "closeFocused" })).toBe("panel_announce_closed agent");
    expect(said(two, { kind: "toggleBeside", tab: "files" })).toBe("panel_announce_closed files");
    expect(said(layout(h("agent", "shell")), { kind: "closeView", tab: "shell" })).toBe("panel_announce_closed shell");
  });

  it("says nothing for a gesture that changes nothing, nor for a click, the focus, a divider or a page", () => {
    const two = layout(h("agent", "files"));
    expect(said(layout("agent"), { kind: "closeFocused" })).toBeUndefined();
    expect(said(two, { kind: "split", tab: "files", edge: "right" })).toBe("panel_announce_split files");
    expect(said(layout("files"), { kind: "split", tab: "files", edge: "right" })).toBeUndefined();
    expect(said(two, { kind: "show", tab: "git" })).toBeUndefined();
    expect(said(two, { kind: "focus", leaf: 2 })).toBeUndefined();
    expect(said(two, { kind: "moveFocus", direction: "right" })).toBeUndefined();
    expect(said(two, { kind: "resize", path: [], sizes: [0.3, 0.7] })).toBeUndefined();
    expect(said(two, { kind: "webPage", presentation: "split" })).toBeUndefined();
  });
});

describe("a press inside the native page (focusTab)", () => {
  it("gives the focus to the panel that shows the tab, as focusLeaf, and changes nothing when none does", () => {
    for (const shape of [h("agent", "web"), v("web", h("files", "agent")), h("files", v("git", "web"))]) {
      const base = layout(shape);
      for (const leaf of panelLeaves(base)) {
        const from = focusLeaf(base, leaf.id);
        const web = leafIdContaining(from, "web") as number;
        expect(panelGesture(from, NONE, { kind: "focusTab", tab: "web" })).toEqual(focusLeaf(from, web));
      }
    }
    const without = layout(h("agent", "files"));
    expect(panelGesture(without, NONE, { kind: "focusTab", tab: "web" })).toEqual(without);
    // A hidden tab keeps its place in the saved layout.
    const hidden = layout(h("agent", "git", "web"));
    const after = panelGesture(hidden, new Set<SessionTabId>(["git"]), { kind: "focusTab", tab: "web" });
    expect(shown(after)).toBe("H(agent git web)");
    expect(after.focus).toBe(3);
  });
});
