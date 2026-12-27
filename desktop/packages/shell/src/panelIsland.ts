/*
 * The title's island follows the focused panel: the one table of what the capsule after the title holds for the focused leaf, a pure function over the panels
 * as they are drawn, from the one table of Apple and the desktop (../assets/panel-layout/island.json, its README). The
 * focus is the layout's own (`PanelLayout.focus`), the same the rail and the frame show: there
 * is no second state. The header only draws what this says; each tab's own actions are drawn by the feature that owns
 * the tab (the slot `session.islandActions`), and «Cerrar panel» by the header itself.
 */
import island from "../../../../assets/panel-layout/island.json";
import type { SessionTabId } from "./feature";
import { focusedTab } from "./panelGestures";
import { type PanelLayout, panelLeaves } from "./panelLayout";
import { type PanelSize, isCompact } from "./panelMinimums";

/**
 * An action of a tab's own in the island:
 * - `view`, the agent seen as its chat or its terminal, and `clear`, clear its context (the agent's);
 * - `closeTerminal`, «Cerrar terminal»: asks first (`close_terminal_confirm`), closes the shell in the engine and
 *   closes its panel, the agent taking its place when it was the only one (the gesture `closeView`);
 * - `closeWebPage`, «Cerrar la página»: closes the page, as the × of its address bar did, and the page leaves the
 *   layout (`closeWebPage`).
 */
export type IslandTabAction = "view" | "clear" | "closeTerminal" | "closeWebPage";

/** Each tab's own actions, in their order, from the common table; a tab with none has no capsule of its own (Files,
 * Knowledge, Git, Tasks…). */
const TABLE: Readonly<Record<string, readonly string[]>> = island.tabs;

/** The actions that close their own panel as they close what lives in it: with one of them, no «Cerrar panel». */
const CLOSES_ITS_PANEL: ReadonlySet<IslandTabAction> = new Set(["closeTerminal", "closeWebPage"]);

/** What the island's capsule holds for the focused panel. */
export interface PanelIsland {
  /** The focused panel's tab (`focusedTab`). */
  readonly tab: SessionTabId;
  /** The panel's mark at the start of the capsule, small and grey: the focused panel's tab, as the rail draws it. Only
   * with two panels or more on screen (not in compact mode, where one alone is drawn); otherwise undefined. */
  readonly icon: SessionTabId | undefined;
  /** The tab's own actions, in order. */
  readonly actions: readonly IslandTabAction[];
  /** «Cerrar panel» (the gesture `closeFocused`, `closeLeaf` of the focused leaf), last: with two panels or more on
   * screen; never on the last panel, nor in compact mode, nor when the tab's own × already closes the panel (the
   * shell's «Cerrar terminal», the page's «Cerrar la página»: one × only). */
  readonly closePanel: boolean;
}

/** The actions `tab` has of its own in the island. */
export function islandTabActions(tab: SessionTabId): readonly IslandTabAction[] {
  return (TABLE[tab] ?? []) as readonly IslandTabAction[];
}

/**
 * The island of `drawn`, the layout as the window draws it in a container of `container` (null: not laid out yet):
 * the focused panel's tab's own actions and, with two panels or more on screen, the panel's mark first and «Cerrar
 * panel» last, unless one of the tab's actions closes its panel already. Several panels on screen means more than one leaf and not compact (`isCompact`, the rule that draws
 * the focused panel alone).
 */
export function panelIsland(drawn: PanelLayout, container: PanelSize | null): PanelIsland {
  const tab = focusedTab(drawn);
  const several = panelLeaves(drawn).length > 1 && !isCompact(drawn, container);
  const actions = islandTabActions(tab);
  const closesItself = actions.some((action) => CLOSES_ITS_PANEL.has(action));
  return { tab, icon: several ? tab : undefined, actions, closePanel: several && !closesItself };
}

/** Whether the island has a capsule at all: something to show in it. */
export function hasIslandCapsule(island: PanelIsland): boolean {
  return island.icon !== undefined || island.actions.length > 0 || island.closePanel;
}
