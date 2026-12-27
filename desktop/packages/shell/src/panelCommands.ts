/*
 * What a rail tab's menu and the panels' keyboard shortcuts offer on a session's panels, as the Mac's and the iPad's
 * (apple/Shared/Models/SessionPanelCommands.swift): pure functions over the panels as they are drawn. Each entry and each
 * command is a gesture of ./panelGestures.ts, so an operation of the common model, and is enabled only when that
 * operation changes the layout and, for a split, fits by the panels' minimums (`canSplit` and `canSplitRoot`, the checks a
 * dropped tab uses too). The views only draw the menu and run the commands; the shortcuts window lists the same table.
 */
import { SESSION_TABS, type SessionTabId, type TextKey } from "./feature";
import type { IconName } from "./icons/symbols";
import { type PanelGesture, panelGesture } from "./panelGestures";
import { type PanelDirection, type PanelEdge, type PanelLayout, encodePanelLayout, panelLeaves } from "./panelLayout";
import { type PanelSize, canSplit, canSplitRoot } from "./panelMinimums";
import { type Shortcut, shortcutMatches } from "./windowActions";

/** A session's panels as its rail's menu and the shortcuts see them (the Mac's `SessionPanels`). */
export interface SessionPanels {
  /** The layout as it is drawn (`drawnPanels`). */
  readonly layout: PanelLayout;
  /** The tabs the rail hides (`hiddenTabs`). */
  readonly hidden: ReadonlySet<SessionTabId>;
  /** The size the panels are drawn in, as measured; null before it is laid out, when the size forbids nothing. */
  readonly container: PanelSize | null;
}

const NOTHING_HIDDEN: ReadonlySet<SessionTabId> = new Set();

/** Whether `gesture` changes `panels`' layout. */
export function changesPanels(panels: SessionPanels, gesture: PanelGesture): boolean {
  return encodePanelLayout(panelGesture(panels.layout, NOTHING_HIDDEN, gesture)) !== encodePanelLayout(panels.layout);
}

/** Whether `tab` can open in a new panel on `edge` of the focused one: the split changes the layout, and both panels
 * fit by their minimums as the focused one is drawn (`canSplit`). */
export function canSplitFocused(panels: SessionPanels, tab: SessionTabId, edge: PanelEdge): boolean {
  return changesPanels(panels, { kind: "split", tab, edge }) && canSplit(panels.layout, panels.layout.focus, edge, tab, panels.container);
}

/** Whether `tab` can open in a new panel on the whole `edge` of the window: it changes the layout, and the one it leaves
 * fits by its panels' minimums (`canSplitRoot`). */
function canSplitWindow(panels: SessionPanels, tab: SessionTabId, edge: PanelEdge): boolean {
  return changesPanels(panels, { kind: "splitRoot", tab, edge }) && canSplitRoot(panels.layout, edge, tab, panels.container);
}

/** The tabs on screen: each panel's active one. */
function shownTabs(layout: PanelLayout): Set<SessionTabId> {
  return new Set(panelLeaves(layout).map((leaf) => leaf.active));
}

/** The first tab of the rail, in its order and without the hidden ones, that no panel shows: the one a «Dividir»
 * shortcut opens. */
export function firstTabOffScreen(panels: SessionPanels): SessionTabId | undefined {
  const shown = shownTabs(panels.layout);
  return SESSION_TABS.find((tab) => !panels.hidden.has(tab) && !shown.has(tab));
}

/** An entry of a rail tab's menu that does something: its text, its symbol, the gesture it runs and whether it is
 * enabled. */
export interface RailMenuAction {
  readonly id: "split_left" | "split_right" | "split_up" | "split_down" | "window_left" | "window_right" | "window_up" | "window_down" | "close_panel";
  readonly text: TextKey;
  readonly icon: IconName;
  readonly gesture: PanelGesture;
  readonly enabled: boolean;
}

/** The submenu of a rail tab's menu: its text, its symbol and its entries. */
export interface RailSubmenu {
  readonly id: "whole_window";
  readonly text: TextKey;
  readonly icon: IconName;
  readonly submenu: readonly RailMenuAction[];
}

/** An entry of a rail tab's menu. */
export type RailMenuEntry = RailMenuAction | RailSubmenu;

/** «Dividir…» toward each edge, in the menu's order (the Mac's `SessionTabMenuEntry.splitEdges`). */
const SPLITS: readonly { readonly id: RailMenuAction["id"]; readonly windowId: RailMenuAction["id"]; readonly edge: PanelEdge; readonly text: TextKey; readonly icon: IconName }[] = [
  { id: "split_left", windowId: "window_left", edge: "left", text: "panel_split_left", icon: "rectangle.lefthalf.inset.filled" },
  { id: "split_right", windowId: "window_right", edge: "right", text: "panel_split_right", icon: "rectangle.righthalf.inset.filled" },
  { id: "split_up", windowId: "window_up", edge: "top", text: "panel_split_up", icon: "rectangle.tophalf.inset.filled" },
  { id: "split_down", windowId: "window_down", edge: "bottom", text: "panel_split_down", icon: "rectangle.bottomhalf.inset.filled" },
];

/** The text of «Cerrar panel», in the menu and among the shortcuts. */
export const CLOSE_PANEL_TEXT: TextKey = "tab_context_close_panel";

/**
 * The menu of `tab` in the rail (the Mac's `SessionPanels.menu`): «Dividir…» toward each edge of the focused panel
 * (`splitTab`), so any panel splits once it has the focus; while two panels or more are, the submenu «Toda la ventana»,
 * with «Dividir…» toward each side of them all (`splitRoot`); and «Cerrar panel» (`closeLeaf` of its panel) for a tab on
 * screen, also with two panels or more. An entry that would change nothing, or that does not fit, is disabled.
 */
export function railMenu(panels: SessionPanels, tab: SessionTabId): RailMenuEntry[] {
  const entries: RailMenuEntry[] = SPLITS.map(({ id, edge, text, icon }) => ({
    id,
    text,
    icon,
    gesture: { kind: "split", tab, edge },
    enabled: canSplitFocused(panels, tab, edge),
  }));
  if (panelLeaves(panels.layout).length <= 1) return entries;
  entries.push({
    id: "whole_window",
    text: "panel_whole_window",
    icon: "rectangle.inset.filled",
    submenu: SPLITS.map(({ windowId, edge, text, icon }) => ({
      id: windowId,
      text,
      icon,
      gesture: { kind: "splitRoot", tab, edge },
      enabled: canSplitWindow(panels, tab, edge),
    })),
  });
  if (shownTabs(panels.layout).has(tab)) {
    entries.push({ id: "close_panel", text: CLOSE_PANEL_TEXT, icon: "xmark", gesture: { kind: "closePanel", tab }, enabled: true });
  }
  return entries;
}

// MARK: The panels' shortcuts

/** One of the panels' commands. */
export type PanelCommandId = "focus_left" | "focus_right" | "focus_up" | "focus_down" | "split_right" | "split_down" | "close_panel";

/** A command of the panels' shortcuts: its name and its keys. */
export interface PanelCommand {
  readonly id: PanelCommandId;
  readonly text: TextKey;
  readonly shortcut: Shortcut;
}

const ctrlAlt = (key: string, shift = false): Shortcut => ({ key, ctrl: true, alt: true, meta: false, shift });

/**
 * The panels' shortcuts, the one table the window runs and the shortcuts window lists, and no other shortcut moves,
 * opens or closes a panel (the Mac's `PanelCommand`, with Ctrl+Alt for ⌥⌘): Ctrl+Alt and an arrow move the focus,
 * Ctrl+Alt+Shift and → or ↓ split, Ctrl+Alt+W closes the focused panel. No Ctrl+1…9.
 */
export const PANEL_COMMANDS: readonly PanelCommand[] = [
  { id: "focus_left", text: "panel_focus_left", shortcut: ctrlAlt("arrowleft") },
  { id: "focus_right", text: "panel_focus_right", shortcut: ctrlAlt("arrowright") },
  { id: "focus_up", text: "panel_focus_up", shortcut: ctrlAlt("arrowup") },
  { id: "focus_down", text: "panel_focus_down", shortcut: ctrlAlt("arrowdown") },
  { id: "split_right", text: "panel_split_right", shortcut: ctrlAlt("arrowright", true) },
  { id: "split_down", text: "panel_split_down", shortcut: ctrlAlt("arrowdown", true) },
  { id: "close_panel", text: CLOSE_PANEL_TEXT, shortcut: ctrlAlt("w") },
];

const FOCUS_DIRECTIONS: Readonly<Partial<Record<PanelCommandId, PanelDirection>>> = { focus_left: "left", focus_right: "right", focus_up: "up", focus_down: "down" };

/** The panels' command `event` is the shortcut of, if any. */
export function panelCommandOf(event: Pick<KeyboardEvent, "key" | "ctrlKey" | "metaKey" | "shiftKey" | "altKey">): PanelCommand | undefined {
  return PANEL_COMMANDS.find((command) => shortcutMatches(command.shortcut, event));
}

/**
 * What `command` does to `panels`, or undefined while it is disabled (the Mac's `PanelCommand.action`):
 * - a move, the focus to the panel on that side (`moveFocus`), when there is one;
 * - «Dividir», the first tab off screen (`firstTabOffScreen`) in a new panel on that side of the focused one
 *   (`split`), when there is one and it fits (`canSplitFocused`);
 * - «Cerrar panel», the focused panel closes (`closeFocused`), when it is not the only one.
 */
export function panelCommandGesture(command: PanelCommandId, panels: SessionPanels): PanelGesture | undefined {
  const direction = FOCUS_DIRECTIONS[command];
  if (direction !== undefined) {
    const gesture: PanelGesture = { kind: "moveFocus", direction };
    return changesPanels(panels, gesture) ? gesture : undefined;
  }
  if (command === "split_right" || command === "split_down") {
    const edge: PanelEdge = command === "split_right" ? "right" : "bottom";
    const tab = firstTabOffScreen(panels);
    return tab === undefined || !canSplitFocused(panels, tab, edge) ? undefined : { kind: "split", tab, edge };
  }
  return panelLeaves(panels.layout).length > 1 ? { kind: "closeFocused" } : undefined;
}
