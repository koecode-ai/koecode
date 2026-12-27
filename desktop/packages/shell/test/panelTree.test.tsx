/*
 * The session view draws any layout of the common model (a `PanelLayout`), also the ones the three-panel model of before
 * could not: three panels stacked, four in three levels. Its dividers work with any number of children, and a tab
 * hidden for a while comes back to its panel.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { refKey, sessionRef } from "@koe/state";
import { act, cleanup, fireEvent, within } from "@testing-library/react";
import { useEffect } from "react";
import { afterEach, describe, expect, it } from "vitest";
import { type Feature, MemoryFiles, type PanelNode, type SessionTabId, type TabContribution, type TextKey } from "../src/index";
import { type Mounted, SHARED, all, feature, mount, one, sizedPanels } from "./support";

afterEach(() => cleanup());

const OWN_MAIN = sessionRef(OWN_ENGINE_ID, SHARED);

function testTab(id: SessionTabId, o: Partial<TabContribution> = {}): TabContribution {
  return { id, icon: "folder", title: "test_files" as TextKey, projectTab: false, render: () => <p data-content={id}>{id}</p>, ...o };
}
const tabsFeature = (more: Partial<Record<SessionTabId, Partial<TabContribution>>> = {}): Feature =>
  feature("test-tabs", { tabs: (["files", "git", "plan", "web"] as const).map((id) => testTab(id, more[id])) });

/** A saved layout written as a tree: a tab is a leaf, `h(sizes, …)` and `v(sizes, …)` a split. */
type Shape = SessionTabId | { axis: "horizontal" | "vertical"; sizes: number[]; children: Shape[] };
const h = (sizes: number[], ...children: Shape[]): Shape => ({ axis: "horizontal", sizes, children });
const v = (sizes: number[], ...children: Shape[]): Shape => ({ axis: "vertical", sizes, children });
function saved(shape: Shape): unknown {
  let id = 0;
  const node = (s: Shape): unknown =>
    typeof s === "string" ? { type: "leaf", id: ++id, tabs: [s], active: s } : { type: "split", axis: s.axis, children: s.children.map(node), sizes: s.sizes };
  return { version: 1, root: node(shape), focus: 1 };
}

async function open(shape: Shape, features: Feature[] = [tabsFeature()], files = savedFiles(shape)): Promise<Mounted> {
  return mount({ features, files });
}
const savedFiles = (shape: Shape): MemoryFiles =>
  new MemoryFiles({ "store/shell.json": JSON.stringify({ selected: refKey(OWN_MAIN), layouts: { [refKey(OWN_MAIN)]: saved(shape) } }) });

const panels = (m: Mounted): (string | undefined)[] => all(m.container, '.koe-panel').map((panel) => panel.dataset["tab"]);
const content = (m: Mounted): (string | undefined)[] => all(m.container, "[data-content]").map((e) => e.dataset["content"]);

/** What the DOM draws, as a tree: each split with its axis, its children's shares and its dividers; each panel its tab. */
interface Drawn {
  axis?: string;
  shares?: string[];
  dividers?: number;
  children?: Drawn[];
  tab?: string;
}
function drawn(element: HTMLElement): Drawn {
  if (element.matches(".koe-panel")) return { tab: element.dataset["tab"] ?? "" };
  const panes = all(element, ":scope > .koe-split-pane");
  return {
    axis: element.dataset["axis"] ?? "",
    shares: panes.map((pane) => pane.style.flexGrow),
    dividers: all(element, ':scope > [role="separator"]').length,
    children: panes.map((pane) => drawn(one(pane, ":scope > .koe-split, :scope > .koe-panel"))),
  };
}
const tree = (m: Mounted): Drawn => drawn(one(m.container, ".koe-panels > .koe-split, .koe-panels > .koe-panel"));

describe("the panels' tree", () => {
  it("draws three panels stacked, each tab once, with two dividers and the saved shares", async () => {
    const m = await open(v([0.2, 0.5, 0.3], "agent", "files", "git"));
    expect(panels(m)).toEqual(["agent", "files", "git"]);
    expect(content(m)).toEqual(["files", "git"]);
    expect(tree(m)).toEqual({ axis: "vertical", shares: ["0.2", "0.5", "0.3"], dividers: 2, children: [{ tab: "agent" }, { tab: "files" }, { tab: "git" }] });
    expect(all(m.container, '.koe-panels [role="separator"]').map((d) => d.getAttribute("aria-orientation"))).toEqual(["horizontal", "horizontal"]);
  });

  it("draws four panels in three levels in reading order, each split along its axis", async () => {
    const m = await open(h([0.4, 0.6], "agent", v([0.5, 0.5], "files", h([0.3, 0.7], "git", "plan"))));
    expect(panels(m)).toEqual(["agent", "files", "git", "plan"]);
    expect(all(m.container, '.koe-panel').map((p) => p.dataset["panel"])).toEqual(["0", "1", "2", "3"]);
    expect(tree(m)).toEqual({
      axis: "horizontal",
      shares: ["0.4", "0.6"],
      dividers: 1,
      children: [
        { tab: "agent" },
        {
          axis: "vertical",
          shares: ["0.5", "0.5"],
          dividers: 1,
          children: [{ tab: "files" }, { axis: "horizontal", shares: ["0.3", "0.7"], dividers: 1, children: [{ tab: "git" }, { tab: "plan" }] }],
        },
      ],
    });
    // The rail tells the focused panel's tab from the other panels' ones.
    expect(one(m.container, '[role="tab"][data-tab="agent"]').dataset["state"]).toBe("selected");
    expect(all(m.container, '[role="tab"][data-state="side"]').map((t) => t.dataset["tab"])).toEqual(["files", "git", "plan"]);
  });

  it("gives the focus to the panel the user goes into (focusin, or a press anywhere in it), saved with one write per change and none without one", async () => {
    const m = await open(h([0.4, 0.6], "agent", v([0.5, 0.5], "files", "git")));
    const store = m.stores.store("shell");
    const writes: string[] = [];
    const set = store.set.bind(store);
    store.set = (key, value) => {
      writes.push(key);
      set(key, value);
    };
    const leaf = (tab: string): HTMLElement => one(m.container, `.koe-panel[data-tab="${tab}"]`);
    const focusOf = (): number | undefined => m.app.navigation.layout(OWN_MAIN)?.focus;
    const selected = (): string | undefined => one(m.container, '[role="tab"][data-state="selected"]').dataset["tab"];
    for (const [tab, id] of [["files", 2], ["git", 3], ["agent", 1]] as const) {
      writes.length = 0;
      // Inside the content, as the terminal's field, the chat's or a list's would be.
      fireEvent.focusIn(one(leaf(tab), ".koe-panel-body").firstElementChild ?? leaf(tab));
      expect(focusOf()).toBe(id);
      expect(selected()).toBe(tab);
      expect(writes).toEqual(["layouts"]);
      // Again inside the same panel: nothing to write.
      fireEvent.focusIn(leaf(tab));
      fireEvent.pointerDown(leaf(tab));
      expect(writes).toEqual(["layouts"]);
    }
    // Only the focused panel wears the frame.
    expect(all(m.container, '.koe-panel[data-focused]').map((p) => p.dataset["tab"])).toEqual(["agent"]);
    // A press on a part that takes no focus moves it too.
    writes.length = 0;
    fireEvent.pointerDown(one(leaf("git"), ".koe-panel-body"));
    expect(focusOf()).toBe(3);
    expect(writes).toEqual(["layouts"]);
    // The layout itself does not change: only its focus.
    expect(panels(m)).toEqual(["agent", "files", "git"]);
  });

  it("makes each panel a group named after its active view, in reading order, with 1 to 4 panels", async () => {
    const named = tabsFeature({ git: { title: "test_git" as TextKey }, plan: { title: "test_plan" as TextKey } });
    const cases: [Shape, string[]][] = [
      ["agent", ["Agente"]],
      [h([0.5, 0.5], "files", "agent"), ["Archivos (prueba)", "Agente"]],
      [v([0.3, 0.3, 0.4], "agent", "git", "files"), ["Agente", "Git (prueba)", "Archivos (prueba)"]],
      [h([0.4, 0.6], "plan", v([0.5, 0.5], "files", h([0.3, 0.7], "git", "agent"))), ["Plan (prueba)", "Archivos (prueba)", "Git (prueba)", "Agente"]],
    ];
    for (const [shape, names] of cases) {
      const m = await open(shape, [named]);
      const groups = within(one(m.container, ".koe-panels")).getAllByRole("group");
      expect(groups.every((group) => group.matches(".koe-panel"))).toBe(true);
      expect(groups.map((group) => group.getAttribute("aria-label"))).toEqual(names);
      expect(all(m.container, ".koe-panel").map((panel) => panel.getAttribute("role"))).toEqual(names.map(() => "group"));
      // The rail's buttons are named too.
      expect(all(m.container, '.koe-session-rail [role="tab"]').every((tab) => (tab.getAttribute("aria-label") ?? "") !== "")).toBe(true);
      cleanup();
    }
  });

  it("says a split, a close and a drop in one live region, with a short phrase of the catalog", async () => {
    const named = tabsFeature({ git: { title: "test_git" as TextKey }, plan: { title: "test_plan" as TextKey } });
    const m = await open(h([0.5, 0.5], "agent", "files"), [named]);
    const region = one(m.container, '.koe-session [aria-live="polite"]');
    expect(region.getAttribute("role")).toBe("status");
    expect(region.textContent).toBe("");
    const key = (key: string, shift = false) => fireEvent.keyDown(window, { key, ctrlKey: true, altKey: true, shiftKey: shift });
    // «Dividir a la derecha» (Ctrl+Alt+Shift+→): the first tab off screen, Git, beside the agent.
    act(() => void key("ArrowRight", true));
    expect(panels(m)).toEqual(["agent", "git", "files"]);
    expect(region.textContent).toBe("Panel nuevo: Git (prueba)");
    // «Cerrar panel» (Ctrl+Alt+W) closes the focused panel, Git's.
    act(() => void key("w"));
    expect(panels(m)).toEqual(["agent", "files"]);
    expect(region.textContent).toBe("Panel cerrado: Git (prueba)");
    // A drop, as the session view's drop sends it: the plan on the center of Files takes its place.
    const files = Number(one(m.container, '.koe-panel[data-tab="files"]').dataset["leaf"]);
    act(() => m.app.navigation.changePanels(OWN_MAIN, new Set(), { kind: "drop", tab: "plan", target: { leaf: files, zone: "center" } }));
    expect(panels(m)).toEqual(["agent", "plan"]);
    expect(region.textContent).toBe("Movido a otro panel: Plan (prueba)");
    // A drop on an edge is a split; the same phrase twice is said again, as a new node.
    const before = region.firstElementChild;
    act(() => m.app.navigation.changePanels(OWN_MAIN, new Set(), { kind: "drop", tab: "git", target: { leaf: files, zone: "bottom" } }));
    expect(region.textContent).toBe("Panel nuevo: Git (prueba)");
    expect(region.firstElementChild).not.toBe(before);
    // A click on the rail or inside a panel says nothing new.
    const told = region.textContent;
    fireEvent.pointerDown(one(m.container, '.koe-panel[data-tab="agent"]'));
    fireEvent.click(one(m.container, '[role="tab"][data-tab="files"]'));
    expect(region.textContent).toBe(told);
  });

  it("frames the focused panel only, with two panels or more, and none with one (criterion of the focus frame)", async () => {
    const framedOf = (m: Mounted) => all(m.container, '.koe-panel[data-focused]').map((p) => p.dataset["tab"]);
    let m = await open(h([0.5, 0.5], "agent", "files"));
    expect(framedOf(m)).toEqual(["agent"]);
    expect(all(m.container, '.koe-panel[data-framed]')).toHaveLength(2);
    fireEvent.focusIn(one(m.container, '.koe-panel[data-tab="files"]'));
    expect(framedOf(m)).toEqual(["files"]);
    cleanup();
    m = await open(h([0.4, 0.6], "agent", v([0.5, 0.5], "files", "git")));
    fireEvent.pointerDown(one(m.container, '.koe-panel[data-tab="git"]'));
    expect(framedOf(m)).toEqual(["git"]);
    cleanup();
    m = await open("files");
    expect(framedOf(m)).toEqual([]);
    expect(all(m.container, '.koe-panel[data-framed]')).toHaveLength(0);
  });

  it("draws no panel for a tab the session hides, and gives its space to the panel before it", async () => {
    // Nobody registers Tasks: its panel is not drawn and the stack keeps two.
    const m = await open(v([0.2, 0.5, 0.3], "agent", "tasks", "git"));
    expect(panels(m)).toEqual(["agent", "git"]);
    expect(tree(m)).toEqual({ axis: "vertical", shares: ["0.7", "0.3"], dividers: 1, children: [{ tab: "agent" }, { tab: "git" }] });
  });

  it("names each divider after its two panels, gives its value in percent and moves it 5 % per arrow, as far as the minimums, with one write per key and one per drag", async () => {
    // 1002 px high: two dividers of 1 px and 1000 px of room, so a share is its pixels / 1000.
    const size = sizedPanels(800, 1002);
    try {
      const m = await open(v([0.3, 0.4, 0.3], "agent", "files", "git"), [tabsFeature({ git: { title: "test_git" as TextKey } })]);
      const split = one(m.container, ".koe-panels > .koe-split");
      const shares = (): number[] => all(split, ":scope > .koe-split-pane").map((pane) => Math.round(Number(pane.style.flexGrow) * 1000) / 1000);
      const savedShares = (): number[] => {
        const root = m.app.navigation.layout(OWN_MAIN)?.root as PanelNode;
        return root.type === "split" ? root.sizes.map((s) => Math.round(s * 1000) / 1000) : [];
      };
      const store = m.stores.store("shell");
      const writes: string[] = [];
      const set = store.set.bind(store);
      store.set = (key, value) => {
        writes.push(key);
        set(key, value);
      };
      const [first, middle] = within(split).getAllByRole("separator") as [HTMLElement, HTMLElement];
      expect(first.getAttribute("aria-label")).toBe("Separador entre Agente y Archivos (prueba)");
      expect(middle.getAttribute("aria-label")).toBe("Separador entre Archivos (prueba) y Git (prueba)");
      const aria = (d: HTMLElement) => ["aria-valuenow", "aria-valuemin", "aria-valuemax", "aria-valuetext"].map((a) => d.getAttribute(a));
      // Files takes 40 %; it may go from its 160 px to the pair's 700 less Git's 160.
      expect(aria(middle)).toEqual(["40", "16", "54", "40 %"]);
      // The agent's 200 px down to its 20 %, up to the pair less Files' 160.
      expect(aria(first)).toEqual(["30", "20", "54", "30 %"]);

      // The keyboard: 5 % of the room per arrow, only the two neighbours, each key one write.
      fireEvent.keyDown(middle, { key: "ArrowDown" });
      expect(savedShares()).toEqual([0.3, 0.45, 0.25]);
      expect(writes).toEqual(["layouts"]);
      fireEvent.keyDown(middle, { key: "ArrowDown" });
      fireEvent.keyDown(middle, { key: "ArrowDown" });
      // Git stops at its minimum, 160 px: the last step moves 4 %.
      expect(savedShares()).toEqual([0.3, 0.54, 0.16]);
      expect(aria(middle)).toEqual(["54", "16", "54", "54 %"]);
      expect(writes).toHaveLength(3);
      // At its limit an arrow, or End, moves nothing and writes nothing.
      fireEvent.keyDown(middle, { key: "ArrowDown" });
      fireEvent.keyDown(middle, { key: "End" });
      expect(writes).toHaveLength(3);
      fireEvent.keyDown(middle, { key: "Home" });
      expect(savedShares()).toEqual([0.3, 0.16, 0.54]);
      fireEvent.keyDown(middle, { key: "ArrowUp" });
      expect(writes).toHaveLength(4);

      // The mouse: drawn while it moves, as far as the minimums, written once when let go.
      writes.length = 0;
      fireEvent.mouseDown(middle, { button: 0, clientY: 461 });
      // The divider is 301 px down (the agent's 300 and a divider): 701 leaves Files 400.
      fireEvent.mouseMove(window, { clientY: 701 });
      expect(shares()).toEqual([0.3, 0.4, 0.3]);
      fireEvent.mouseMove(window, { clientY: 990 });
      expect(shares()).toEqual([0.3, 0.54, 0.16]);
      fireEvent.mouseMove(window, { clientY: 100 });
      expect(shares()).toEqual([0.3, 0.16, 0.54]);
      fireEvent.mouseMove(window, { clientY: 651 });
      expect(writes).toEqual([]);
      expect(savedShares()).toEqual([0.3, 0.16, 0.54]);
      act(() => void fireEvent.mouseUp(window));
      expect(writes).toEqual(["layouts"]);
      expect(savedShares()).toEqual([0.3, 0.35, 0.35]);
      expect(shares()).toEqual([0.3, 0.35, 0.35]);
      expect(panels(m)).toEqual(["agent", "files", "git"]);
    } finally {
      size.restore();
    }
  });

  it("draws a panel saved below its minimum at its minimum, without writing it", async () => {
    const size = sizedPanels(1001, 600);
    try {
      const m = await open(h([0.9, 0.1], "agent", "files"));
      const split = one(m.container, ".koe-panels > .koe-split");
      expect(all(split, ":scope > .koe-split-pane").map((pane) => Math.round(Number(pane.style.flexGrow) * 1000) / 1000)).toEqual([0.8, 0.2]);
      const root = m.app.navigation.layout(OWN_MAIN)?.root as PanelNode;
      expect(root.type === "split" ? root.sizes : []).toEqual([0.9, 0.1]);
    } finally {
      size.restore();
    }
  });

  it("brings a tab hidden for a while back to its panel: the saved layout does not change meanwhile", async () => {
    let gitShown = true;
    const listeners = new Set<() => void>();
    const toggling = tabsFeature({
      git: {
        available: () => gitShown,
        watch: (_app, changed) => {
          listeners.add(changed);
          return () => listeners.delete(changed);
        },
      },
    });
    const m = await open(h([0.6, 0.4], "agent", v([0.3, 0.7], "files", "git")), [toggling]);
    const before = m.app.navigation.layout(OWN_MAIN);
    const flip = (shown: boolean) =>
      act(() => {
        gitShown = shown;
        for (const changed of listeners) changed();
      });
    expect(panels(m)).toEqual(["agent", "files", "git"]);
    flip(false);
    expect(panels(m)).toEqual(["agent", "files"]);
    expect(m.app.navigation.layout(OWN_MAIN)).toBe(before);
    flip(true);
    expect(panels(m)).toEqual(["agent", "files", "git"]);
    expect(tree(m)).toEqual({
      axis: "horizontal",
      shares: ["0.6", "0.4"],
      dividers: 1,
      children: [{ tab: "agent" }, { axis: "vertical", shares: ["0.3", "0.7"], dividers: 1, children: [{ tab: "files" }, { tab: "git" }] }],
    });
  });

  it("draws only the focused panel, whole, without dividers nor frame, when the tree does not fit (compact mode, P10), and the tree as it was when it fits again: nothing written, no view made again", async () => {
    // Each tab's content counts the times it is made.
    const made = new Map<string, number>();
    function Counted({ id }: { id: string }) {
      useEffect(() => void made.set(id, (made.get(id) ?? 0) + 1), [id]);
      return <p data-content={id}>{id}</p>;
    }
    const counted = feature("test-tabs", { tabs: (["files", "git"] as const).map((id) => testTab(id, { render: () => <Counted id={id} /> })) });
    // The agent beside Files over Git: at least 280 + 1 + 240 = 521 across and 160 + 1 + 160 = 321 down.
    const shape = h([0.5, 0.5], "agent", v([0.5, 0.5], "files", "git"));
    const size = sizedPanels(1001, 601);
    try {
      const files = savedFiles(shape);
      const m = await open(shape, [counted], files);
      await m.stores.flush();
      const bytes = files.files.get("store/shell.json");
      const writes = files.writes.get("store/shell.json") ?? 0;
      const visible = (): (string | undefined)[] =>
        all(m.container, '.koe-panel')
          .filter((panel) => panel.closest("[hidden]") === null)
          .map((panel) => panel.dataset["tab"]);
      const compact = (): boolean => one(m.container, ".koe-panels").hasAttribute("data-compact");
      const dividers = (): number => all(m.container, '.koe-panels [role="separator"]').length;
      const frames = (): (string | undefined)[] => all(m.container, '.koe-panel[data-framed], .koe-panel[data-focused]').map((p) => p.dataset["tab"]);
      // The grow factor of each drawn pane, in document order: what share of its split's room it takes.
      const grows = (): number[] =>
        all(m.container, ".koe-split-pane")
          .filter((pane) => !pane.hidden)
          .map((pane) => Number(pane.style.flexGrow));
      expect([compact(), visible(), dividers()]).toEqual([false, ["agent", "files", "git"], 2]);
      expect(all(m.container, '.koe-panel[data-focused]').map((p) => p.dataset["tab"])).toEqual(["agent"]);
      expect(grows()).toEqual([0.5, 0.5, 0.5, 0.5]);

      // One pixel short across, then down: only the focused panel, whole; the others stay mounted, hidden. Whole: its
      // pane takes all of its split's room (grow 1), not its share of it, which flex would give a lone pane of 0.5.
      for (const [width, height] of [[520, 601], [1001, 320]] as const) {
        size.resize(width, height);
        expect([compact(), visible(), dividers(), frames()]).toEqual([true, ["agent"], 0, []]);
        expect(grows()).toEqual([1]);
        expect(panels(m)).toEqual(["agent", "files", "git"]);
      }
      // At the minimum it fits: the tree again, as it was.
      size.resize(521, 321);
      expect([compact(), visible(), dividers()]).toEqual([false, ["agent", "files", "git"], 2]);
      expect(all(m.container, '.koe-panel[data-focused]').map((p) => p.dataset["tab"])).toEqual(["agent"]);
      size.resize(400, 300);
      size.resize(1001, 601);
      expect([compact(), visible(), dividers()]).toEqual([false, ["agent", "files", "git"], 2]);
      expect(grows()).toEqual([0.5, 0.5, 0.5, 0.5]);
      // Nothing was written, byte for byte, and no view was made again.
      await m.stores.flush();
      expect(files.files.get("store/shell.json")).toBe(bytes);
      expect(files.writes.get("store/shell.json") ?? 0).toBe(writes);
      expect(Object.fromEntries(made)).toEqual({ files: 1, git: 1 });

      // The rail still works in compact mode (`showTab`): a tab in a hidden panel gives it the focus, and it is the
      // one drawn; the tree comes back with that focus.
      size.resize(500, 601);
      fireEvent.click(one(m.container, '[role="tab"][data-tab="git"]'));
      expect(visible()).toEqual(["git"]);
      expect(one(m.container, '[role="tab"][data-state="selected"]').dataset["tab"]).toBe("git");
      size.resize(1001, 601);
      expect(visible()).toEqual(["agent", "files", "git"]);
      expect(all(m.container, '.koe-panel[data-focused]').map((p) => p.dataset["tab"])).toEqual(["git"]);
      expect(Object.fromEntries(made)).toEqual({ files: 1, git: 1 });
    } finally {
      size.restore();
    }
  });
});
