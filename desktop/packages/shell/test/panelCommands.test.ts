/* A rail tab's menu on a session's panels (panelCommands.ts), as the Mac's `SessionPanels.menu`: «Dividir…» toward each
 * edge of the focused panel, with two panels or more the submenu «Toda la ventana» toward each side of them all, and
 * «Cerrar panel» for a tab on screen, each one `splitTab`, `splitRoot` or `closeLeaf`, disabled where it would change
 * nothing or does not fit by the minimums (`canSplit`, `canSplitRoot`). And the panels'
 * shortcuts, the Mac's `PanelCommand`: the exact keys, the operation of each and when it is enabled. */
import { describe, expect, it } from "vitest";
import {
  PANEL_COMMANDS,
  type PanelLayout,
  type PanelSize,
  type RailMenuAction,
  type SessionPanels,
  type SessionTabId,
  canSplit,
  canSplitRoot,
  closeLeaf,
  encodePanelLayout,
  firstTabOffScreen,
  leafIdContaining,
  moveFocus,
  panelCommandGesture,
  panelCommandOf,
  panelGesture,
  panelLeaves,
  railMenu,
  shortcutLabel,
  splitRoot,
  splitTab,
} from "../src/index";
import { h, layout, v } from "./panelTree";

const ONE = layout("agent");
const TWO = layout(h("agent", "git"));
const THREE = layout(h("agent", v("files", "git")));
const FOUR = layout(h("agent", v("files", h("tasks", "git"))));
const ROOMY: PanelSize = { width: 1600, height: 1000 };
const NONE: ReadonlySet<SessionTabId> = new Set();
const TABS: readonly SessionTabId[] = ["agent", "files", "git", "tasks", "web", "shell"];

const panelsOf = (l: PanelLayout, container: PanelSize | null = ROOMY, hidden = NONE): SessionPanels => ({ layout: l, hidden, container });
/** An entry that does something as its id, in brackets when it is disabled. */
const idOf = (entry: RailMenuAction): string => (entry.enabled ? entry.id : `(${entry.id})`);
/** The menu as its ids, the submenu as its own alone. */
const menu = (panels: SessionPanels, tab: SessionTabId): string[] => railMenu(panels, tab).map((entry) => ("submenu" in entry ? entry.id : idOf(entry)));
/** The submenu of the whole window as its ids; undefined when the menu has none. */
const whole = (panels: SessionPanels, tab: SessionTabId): string[] | undefined =>
  railMenu(panels, tab).flatMap((entry) => ("submenu" in entry ? [entry.submenu.map(idOf)] : []))[0];
const same = (a: PanelLayout, b: PanelLayout): boolean => encodePanelLayout(a) === encodePanelLayout(b);

describe("a rail tab's menu", () => {
  it("offers «Dividir…» toward the four edges, in the Mac's order, and «Cerrar panel» only for a tab on screen with two panels or more", () => {
    expect(menu(panelsOf(ONE), "files")).toEqual(["split_left", "split_right", "split_up", "split_down"]);
    // The agent alone: splitting it beside itself changes nothing, and the last panel never closes.
    expect(menu(panelsOf(ONE), "agent")).toEqual(["(split_left)", "(split_right)", "(split_up)", "(split_down)"]);
    expect(menu(panelsOf(TWO), "git")).toEqual(["split_left", "split_right", "split_up", "split_down", "whole_window", "close_panel"]);
    expect(menu(panelsOf(TWO), "files")).toEqual(["split_left", "split_right", "split_up", "split_down", "whole_window"]);
    expect(menu(panelsOf(FOUR, ROOMY), "tasks")).toEqual(["split_left", "split_right", "split_up", "split_down", "whole_window", "close_panel"]);
    const texts = railMenu(panelsOf(TWO), "git").map((entry) => [entry.text, entry.icon]);
    expect(texts).toEqual([
      ["panel_split_left", "rectangle.lefthalf.inset.filled"],
      ["panel_split_right", "rectangle.righthalf.inset.filled"],
      ["panel_split_up", "rectangle.tophalf.inset.filled"],
      ["panel_split_down", "rectangle.bottomhalf.inset.filled"],
      ["panel_whole_window", "rectangle.inset.filled"],
      ["tab_context_close_panel", "xmark"],
    ]);
  });

  it("runs splitTab beside the focused panel and closeLeaf of the tab's panel, enabled as the model and the minimums say, on 1 to 4 panels with the focus on each leaf", () => {
    let disabled = 0;
    for (const container of [ROOMY, { width: 900, height: 500 }]) {
      for (const each of [ONE, TWO, THREE, FOUR]) {
        for (const leaf of panelLeaves(each)) {
          const start: PanelLayout = { ...each, focus: leaf.id };
          for (const tab of TABS) {
            const panels = panelsOf(start, container);
            for (const entry of railMenu(panels, tab)) {
              if ("submenu" in entry) continue;
              const after = panelGesture(start, NONE, entry.gesture);
              if (entry.id === "close_panel") {
                expect(after).toEqual(closeLeaf(start, leafIdContaining(start, tab)!));
                expect(entry.enabled).toBe(true);
                continue;
              }
              const edge = ({ split_left: "left", split_right: "right", split_up: "top", split_down: "bottom" } as const)[entry.id as "split_left" | "split_right" | "split_up" | "split_down"];
              expect(after).toEqual(splitTab(start, tab, leaf.id, edge));
              const enabled = !same(after, start) && canSplit(start, leaf.id, edge, tab, container);
              expect(entry.enabled).toBe(enabled);
              if (!entry.enabled) disabled++;
            }
          }
        }
      }
    }
    expect(disabled).toBeGreaterThan(20);
  });

  it("offers «Toda la ventana» with two panels or more, before «Cerrar panel»: splitRoot toward each side, enabled as the model and the minimums say", () => {
    const sides = { window_left: "left", window_right: "right", window_up: "top", window_down: "bottom" } as const;
    let disabled = 0;
    for (const container of [ROOMY, { width: 900, height: 500 }]) {
      for (const each of [ONE, TWO, THREE, FOUR]) {
        for (const leaf of panelLeaves(each)) {
          const start: PanelLayout = { ...each, focus: leaf.id };
          const panels = panelsOf(start, container);
          for (const tab of TABS) {
            const found = railMenu(panels, tab).flatMap((entry) => ("submenu" in entry ? [...entry.submenu] : []));
            expect(found.map((entry) => entry.id)).toEqual(each === ONE ? [] : Object.keys(sides));
            for (const entry of found) {
              const edge = sides[entry.id as keyof typeof sides];
              const after = panelGesture(start, NONE, entry.gesture);
              expect(after).toEqual(splitRoot(start, tab, edge));
              expect(entry.enabled).toBe(!same(after, start) && canSplitRoot(start, edge, tab, container));
              if (!entry.enabled) disabled++;
            }
          }
        }
      }
    }
    expect(disabled).toBeGreaterThan(10);
    // Git takes the whole right side already; the agent the left one. Files, off screen, goes to any.
    expect(whole(panelsOf(TWO), "git")).toEqual(["window_left", "(window_right)", "window_up", "window_down"]);
    expect(whole(panelsOf(TWO), "agent")).toEqual(["(window_left)", "window_right", "window_up", "window_down"]);
    expect(whole(panelsOf(TWO), "files")).toEqual(["window_left", "window_right", "window_up", "window_down"]);
    // The same names and symbols as «Dividir…».
    const entries = railMenu(panelsOf(TWO), "files");
    const named = (found: readonly RailMenuAction[]) => found.map((entry) => [entry.text, entry.icon]);
    expect(named(entries.flatMap((entry) => ("submenu" in entry ? [...entry.submenu] : [])))).toEqual(named(entries.filter((entry) => !("submenu" in entry)) as RailMenuAction[]));
    // 722 across for the agent, Git and Files side by side, 361 down for Files below them; compact mode, nowhere.
    expect(whole(panelsOf(TWO, { width: 722, height: 361 }), "files")).toEqual(["window_left", "window_right", "window_up", "window_down"]);
    expect(whole(panelsOf(TWO, { width: 721, height: 360 }), "files")).toEqual(["(window_left)", "(window_right)", "(window_up)", "(window_down)"]);
    expect(whole(panelsOf(FOUR, { width: 600, height: 300 }), "files")).toEqual(["(window_left)", "(window_right)", "(window_up)", "(window_down)"]);
  });

  it("disables a split that does not fit by the minimums, on the focused panel as drawn", () => {
    // 520 px across: the agent (280) and Git (240) need 521 with the divider; down, 200 + 1 + 160 fit in 600.
    expect(menu(panelsOf(ONE, { width: 520, height: 600 }), "git")).toEqual(["(split_left)", "(split_right)", "split_up", "split_down"]);
    expect(menu(panelsOf(ONE, { width: 521, height: 600 }), "git")).toEqual(["split_left", "split_right", "split_up", "split_down"]);
    // Two panels in 800 × 400: Git's half (~400) takes no Files beside it (240 + 1 + 200), and 400 high takes one below.
    const two = panelsOf({ ...TWO, focus: 2 }, { width: 800, height: 400 });
    expect(menu(two, "files")).toEqual(["(split_left)", "(split_right)", "split_up", "split_down", "whole_window"]);
    // In compact mode nothing splits; «Cerrar panel» still closes.
    expect(menu(panelsOf(FOUR, { width: 600, height: 300 }), "agent")).toEqual(["(split_left)", "(split_right)", "(split_up)", "(split_down)", "whole_window", "close_panel"]);
    // Before the container is laid out the size forbids nothing.
    expect(menu(panelsOf(ONE, null), "git")).toEqual(["split_left", "split_right", "split_up", "split_down"]);
  });
});

describe("the panels' shortcuts", () => {
  it("are exactly Ctrl+Alt and an arrow, Ctrl+Alt+Shift and → or ↓, and Ctrl+Alt+W, with their names (no Ctrl+1…9)", () => {
    expect(PANEL_COMMANDS.map((command) => [command.id, command.text, shortcutLabel(command.shortcut, "windows", "Mayús")])).toEqual([
      ["focus_left", "panel_focus_left", "Ctrl+Alt+←"],
      ["focus_right", "panel_focus_right", "Ctrl+Alt+→"],
      ["focus_up", "panel_focus_up", "Ctrl+Alt+↑"],
      ["focus_down", "panel_focus_down", "Ctrl+Alt+↓"],
      ["split_right", "panel_split_right", "Ctrl+Alt+Mayús+→"],
      ["split_down", "panel_split_down", "Ctrl+Alt+Mayús+↓"],
      ["close_panel", "tab_context_close_panel", "Ctrl+Alt+W"],
    ]);
    const key = (k: string, o: { ctrl?: boolean; alt?: boolean; shift?: boolean; meta?: boolean } = {}) =>
      panelCommandOf({ key: k, ctrlKey: o.ctrl ?? true, altKey: o.alt ?? true, shiftKey: o.shift ?? false, metaKey: o.meta ?? false })?.id;
    expect(key("ArrowLeft")).toBe("focus_left");
    expect(key("ArrowRight", { shift: true })).toBe("split_right");
    expect(key("ArrowDown", { shift: true })).toBe("split_down");
    expect(key("W")).toBe("close_panel");
    expect(key("ArrowUp", { shift: true })).toBeUndefined();
    expect(key("ArrowLeft", { alt: false })).toBeUndefined();
    expect(key("ArrowLeft", { ctrl: false })).toBeUndefined();
    expect(key("w", { meta: true })).toBeUndefined();
    for (const digit of "123456789") expect(key(digit)).toBeUndefined();
    expect(panelCommandOf({ key: "1", ctrlKey: true, altKey: false, shiftKey: false, metaKey: false })).toBeUndefined();
  });

  it("move the focus as moveFocus, enabled only when there is a panel on that side, on 1 to 4 panels with the focus on each", () => {
    const directions = { focus_left: "left", focus_right: "right", focus_up: "up", focus_down: "down" } as const;
    for (const each of [ONE, TWO, THREE, FOUR]) {
      for (const leaf of panelLeaves(each)) {
        const start: PanelLayout = { ...each, focus: leaf.id };
        for (const [id, direction] of Object.entries(directions) as [keyof typeof directions, (typeof directions)[keyof typeof directions]][]) {
          const gesture = panelCommandGesture(id, panelsOf(start));
          const moved = moveFocus(start, direction);
          if (moved.focus === start.focus) expect(gesture).toBeUndefined();
          else expect(panelGesture(start, NONE, gesture!)).toEqual(moved);
        }
      }
    }
    expect(panelCommandGesture("focus_right", panelsOf(TWO))).toEqual({ kind: "moveFocus", direction: "right" });
    expect(panelCommandGesture("focus_left", panelsOf(TWO))).toBeUndefined();
  });

  it("split the focused panel with the first rail tab off screen, in its order and without the hidden ones, when there is one and it fits", () => {
    // The rail's order is the session tabs': Files before Tasks before the shell.
    expect(firstTabOffScreen(panelsOf(ONE))).toBe("files");
    expect(firstTabOffScreen(panelsOf(THREE))).toBe("tasks");
    expect(firstTabOffScreen(panelsOf(THREE, ROOMY, new Set<SessionTabId>(["tasks"])))).toBe("shell");
    expect(panelCommandGesture("split_right", panelsOf(ONE))).toEqual({ kind: "split", tab: "files", edge: "right" });
    expect(panelCommandGesture("split_down", panelsOf({ ...THREE, focus: 3 }))).toEqual({ kind: "split", tab: "tasks", edge: "bottom" });
    let disabled = 0;
    for (const each of [ONE, TWO, THREE, FOUR]) {
      for (const leaf of panelLeaves(each)) {
        const start: PanelLayout = { ...each, focus: leaf.id };
        for (const [id, edge] of [["split_right", "right"], ["split_down", "bottom"]] as const) {
          const gesture = panelCommandGesture(id, panelsOf(start));
          const tab = firstTabOffScreen(panelsOf(start))!;
          // Enabled exactly when the panel fits beside the focused one (the same canSplit as the menu and the drop).
          expect(gesture !== undefined).toBe(canSplit(start, leaf.id, edge, tab, ROOMY));
          if (gesture !== undefined) expect(panelGesture(start, NONE, gesture)).toEqual(splitTab(start, tab, leaf.id, edge));
          else disabled++;
        }
      }
    }
    // FOUR's smallest panels, in 1600 × 1000, take no fifth one beside or below them.
    expect(disabled).toBeGreaterThan(0);
    // Every tab on screen: nothing to split.
    const hidden = new Set<SessionTabId>(["files", "tasks", "shell", "web", "plan", "sessions", "context", "mcp", "knowledge"]);
    expect(firstTabOffScreen(panelsOf(TWO, ROOMY, hidden))).toBeUndefined();
    expect(panelCommandGesture("split_right", panelsOf(TWO, ROOMY, hidden))).toBeUndefined();
    // It does not fit: 520 across for the agent and Files is enough (481), not 480; down, 360 for 361.
    expect(panelCommandGesture("split_right", panelsOf(ONE, { width: 480, height: 600 }))).toBeUndefined();
    expect(panelCommandGesture("split_right", panelsOf(ONE, { width: 481, height: 600 }))).toEqual({ kind: "split", tab: "files", edge: "right" });
    expect(panelCommandGesture("split_down", panelsOf(ONE, { width: 600, height: 360 }))).toBeUndefined();
    expect(panelCommandGesture("split_down", panelsOf(ONE, { width: 600, height: 361 }))).toEqual({ kind: "split", tab: "files", edge: "bottom" });
  });

  it("close the focused panel as closeLeaf, and never the only one", () => {
    expect(panelCommandGesture("close_panel", panelsOf(ONE))).toBeUndefined();
    for (const each of [TWO, THREE, FOUR]) {
      for (const leaf of panelLeaves(each)) {
        const start: PanelLayout = { ...each, focus: leaf.id };
        const gesture = panelCommandGesture("close_panel", panelsOf(start));
        expect(gesture).toEqual({ kind: "closeFocused" });
        expect(panelGesture(start, NONE, gesture!)).toEqual(closeLeaf(start, leaf.id));
      }
    }
  });
});
