/* The title's island by the focused panel (panelIsland.ts), against the common table: each tab's own actions, the panel's mark and «Cerrar panel» only with two panels
 * or more on screen (never with one, nor in compact mode, nor with the shell's or the page's own ×), all from the
 * layout's focus. And the gesture of «Cerrar terminal», `closeView`: the
 * shell's panel closes, the agent taking its place when it was the only one. */
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import {
  type PanelLayout,
  type PanelNode,
  type PanelSize,
  SESSION_TABS,
  type SessionTabId,
  closeLeaf,
  decodePanelLayout,
  encodePanelLayout,
  focusLeaf,
  hasIslandCapsule,
  islandTabActions,
  layoutMinimum,
  leafIdContaining,
  panelGesture,
  panelIsland,
  panelLeaves,
  showTab,
} from "../src/index";

type Shape = SessionTabId | { axis: "horizontal" | "vertical"; children: Shape[] };
const h = (...children: Shape[]): Shape => ({ axis: "horizontal", children });
const v = (...children: Shape[]): Shape => ({ axis: "vertical", children });

function layout(shape: Shape, focus = 1): PanelLayout {
  let id = 0;
  const node = (s: Shape): PanelNode => {
    if (typeof s === "string") return { type: "leaf", id: ++id, tabs: [s], active: s };
    const children = s.children.map(node);
    return { type: "split", axis: s.axis, children, sizes: children.map(() => 1 / children.length) };
  };
  return { version: 1, root: node(shape), focus };
}

const NONE: ReadonlySet<SessionTabId> = new Set();
const same = (a: PanelLayout, b: PanelLayout): boolean => encodePanelLayout(a) === encodePanelLayout(b);

/** The common table (../assets/panel-layout/island.json, read where it is, never copied): each tab's own actions, and
 * the cases, a layout drawn in a container and the island it gives. Removing a row, or changing one, fails here and in
 * Apple's test; adding one means updating both counts. */
const FOLDER = resolve(import.meta.dirname, "../../../..", "assets/panel-layout");
interface Row {
  readonly name: string;
  readonly layout: unknown;
  readonly container: PanelSize | null;
  readonly expected: { tab: SessionTabId; icon: SessionTabId | null; actions: string[]; closePanel: boolean };
}
const TABLE = JSON.parse(readFileSync(resolve(FOLDER, "island.json"), "utf8")) as { tabs: Record<string, string[]>; cases: Row[] };
const ROWS = 42;

describe("the island's table", () => {
  it("names every tab once, with its own actions in order: the agent's view and clear, the shell's and the page's close, none for the others", () => {
    expect(Object.keys(TABLE.tabs).sort()).toEqual([...SESSION_TABS].sort());
    for (const tab of SESSION_TABS) expect(islandTabActions(tab)).toEqual(TABLE.tabs[tab]);
    expect(TABLE.tabs).toMatchObject({ agent: ["view", "clear"], shell: ["closeTerminal"], web: ["closeWebPage"], files: [] });
  });

  it(`has its ${ROWS} cases, each named once`, () => {
    expect(TABLE.cases).toHaveLength(ROWS);
    expect(new Set(TABLE.cases.map((row) => row.name)).size).toBe(ROWS);
  });

  for (const row of TABLE.cases) {
    it(`gives the island of «${row.name}»`, () => {
      const drawn = decodePanelLayout(JSON.stringify(row.layout));
      expect(drawn).toBeDefined();
      const island = panelIsland(drawn as PanelLayout, row.container);
      expect({ ...island, icon: island.icon ?? null }).toEqual(row.expected);
      const { icon, actions, closePanel } = row.expected;
      expect(hasIslandCapsule(island)).toBe(icon !== null || actions.length > 0 || closePanel);
    });
  }

  it("at the compact threshold the panels fit again, and the mark comes back", () => {
    const three = focusLeaf(layout(h("agent", v("files", "shell"))), 3);
    const minimum = layoutMinimum(three);
    expect(panelIsland(three, { width: minimum.width - 1, height: minimum.height }).icon).toBeUndefined();
    expect(panelIsland(three, minimum)).toEqual({ tab: "shell", icon: "shell", actions: ["closeTerminal"], closePanel: false });
  });

  it("«Cerrar panel» is closeLeaf of the focused leaf (the gesture closeFocused)", () => {
    const three = focusLeaf(layout(h("agent", v("files", "shell"))), 2);
    expect(same(panelGesture(three, NONE, { kind: "closeFocused" }), closeLeaf(three, 2))).toBe(true);
  });
});

describe("«Cerrar terminal» closes the shell's panel (closeView)", () => {
  it("with two panels or more the shell's leaf closes, as closeLeaf, wherever the focus is", () => {
    for (const shape of [h("agent", "shell"), h("files", v("shell", "git")), v("shell", h("agent", "web"))]) {
      const base = layout(shape);
      for (const leaf of panelLeaves(base)) {
        const focused = focusLeaf(base, leaf.id);
        const shell = leafIdContaining(focused, "shell") as number;
        expect(same(panelGesture(focused, NONE, { kind: "closeView", tab: "shell" }), closeLeaf(focused, shell))).toBe(true);
      }
    }
  });

  it("when the shell was the only panel, the agent takes its place (showTab)", () => {
    const alone = layout("shell");
    const after = panelGesture(alone, NONE, { kind: "closeView", tab: "shell" });
    expect(same(after, showTab(alone, "agent"))).toBe(true);
    expect(panelLeaves(after).map((leaf) => leaf.active)).toEqual(["agent"]);
  });

  it("changes nothing when no panel shows the tab", () => {
    const two = layout(h("agent", "files"));
    expect(same(panelGesture(two, NONE, { kind: "closeView", tab: "shell" }), two)).toBe(true);
  });
});
