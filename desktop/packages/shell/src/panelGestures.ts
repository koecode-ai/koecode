/*
 * Every gesture on a session's panels, as operations of the common model (./panelLayout.ts): the one place that decides
 * how a session's layout changes. The views and the navigation only name the gesture: a click on the rail, Ctrl+click
 * (⌘+click on macOS), a click inside a panel, the rail menu's entries, a tab dropped on a panel, the header's way back to the
 * agent, what the app opens by itself (`app.navigate`), the page an agent opens, the page going away and a divider let
 * go. The rail menu's entries and the panels' shortcuts are in ./panelCommands.ts, each one of these gestures.
 *
 * No panel has a role by its place: the focus (`PanelLayout.focus`) decides where a tab opens, as on the Mac
 * (apple/Shared/Models/SessionPanelActions.swift). A click on the rail and what the app opens is `showTab`; Ctrl+click
 * opens a tab on the right of the focused panel (`splitTab`), or closes the panel another tab is in (`closeLeaf`); a
 * click inside a panel gives it the focus (`focusLeaf`), and so does a shortcut to the next one (`moveFocus`);
 * «Dividir…» opens a tab beside the focused panel (`splitTab`), or on a whole side of them all from its submenu «Toda
 * la ventana» (`splitRoot`), and «Cerrar panel» closes a panel (`closeLeaf`); a tab dropped on a panel's edge opens
 * there (`splitTab`), on its center joins it (`joinTab`) and on the outer edge of all the panels takes that whole side
 * (`splitRoot`), where `panelDropOffer` says, with its preview. A divider writes with `resizeSplit`, an agent's page
 * goes where `placeWebPage` says and leaves the layout when it goes (`resolvePanels`), and hidden tabs leave the
 * drawing with `resolvePanels`. Each leaf shows one tab, its active one.
 */
import { SESSION_TABS, type SessionTabId } from "./feature";
import {
  AGENT_ALONE,
  type PanelDirection,
  type PanelDropTarget,
  type PanelEdge,
  type PanelLayout,
  type PanelLeafId,
  type PanelRect,
  type PanelSplitPath,
  closeLeaf,
  encodePanelLayout,
  focusLeaf,
  joinTab,
  leafIdContaining,
  moveFocus,
  panelDropTargetAmong,
  panelLeaves,
  panelRootEdge,
  placeWebPage,
  resizeSplit,
  resolvePanels,
  showTab,
  splitRoot,
  splitTab,
} from "./panelLayout";
import { type PanelSize, canSplit, canSplitRoot, isLaidOut, panelPlacement } from "./panelMinimums";

/** Where a dropped tab goes: a zone of a leaf, the one under the pointer (`panelDropTarget`), or a whole side of the
 * layout (`panelRootEdge`). */
export type PanelDropPlace =
  | (PanelDropTarget & { readonly root?: undefined })
  | { readonly root: PanelEdge; readonly leaf?: undefined; readonly zone?: undefined };

/** What the user, or the app, does to a session's panels. */
export type PanelGesture =
  /** A click on a rail tab, Enter or Space on it, the header's way back to the agent and `app.navigate` with a tab
   * (`showTab`): a tab on screen is activated where it is and its panel takes the focus; another one opens in the
   * focused panel. */
  | { readonly kind: "show"; readonly tab: SessionTabId }
  /** Ctrl+click (⌘+click on macOS): a tab another panel shows closes that panel (`closeLeaf`); any other opens on the
   * right of the focused panel (`splitTab`). */
  | { readonly kind: "toggleBeside"; readonly tab: SessionTabId }
  /** A click inside a panel, or the keyboard's focus going into it: that panel takes the focus (`focusLeaf`). */
  | { readonly kind: "focus"; readonly leaf: PanelLeafId }
  /** A press inside a view drawn outside the window's page (the native page): the panel showing `tab` takes the focus
   * (`focusLeaf`); nothing when no panel shows it. */
  | { readonly kind: "focusTab"; readonly tab: SessionTabId }
  /** «Dividir…» toward `edge`, from a tab's menu or a shortcut: the tab in a new panel on that side of the focused one
   * (`splitTab`). */
  | { readonly kind: "split"; readonly tab: SessionTabId; readonly edge: PanelEdge }
  /** «Dividir…» toward `edge` in the «Toda la ventana» submenu of a tab's menu: the tab in a new panel on that whole
   * side, beside all the others (`splitRoot`). */
  | { readonly kind: "splitRoot"; readonly tab: SessionTabId; readonly edge: PanelEdge }
  /** «Cerrar panel» in the menu of a tab on screen: the panel that shows it closes (`closeLeaf`). */
  | { readonly kind: "closePanel"; readonly tab: SessionTabId }
  /** «Cerrar panel» from the keyboard or the title's island: the focused panel closes (`closeLeaf`). */
  | { readonly kind: "closeFocused" }
  /** What lives in the panel of `tab` ended (the island's «Cerrar terminal»): that panel closes (`closeLeaf`), and when
   * it was the only one the agent takes its place (`showTab`). Nothing when no panel shows the tab. */
  | { readonly kind: "closeView"; readonly tab: SessionTabId }
  /** The focus to the panel next to the focused one toward `direction` (`moveFocus`), from a shortcut. */
  | { readonly kind: "moveFocus"; readonly direction: PanelDirection }
  /** A rail tab dropped on the panels (`panelDropOffer`): on a panel's edge it opens in a new panel there (`splitTab`),
   * on its center it takes the panel's place (`joinTab`), and on the outer edge of them all it opens in a new panel on
   * that whole side (`splitRoot`); the Mac's `.drop`. */
  | { readonly kind: "drop"; readonly tab: SessionTabId; readonly target: PanelDropPlace }
  /** A divider let go: the shares of the children of the split drawn at `path`. */
  | { readonly kind: "resize"; readonly path: PanelSplitPath; readonly sizes: readonly number[] }
  /** The page an agent opens, with its `presentation`, by the common rule (`placeWebPage`). */
  | { readonly kind: "webPage"; readonly presentation?: string | null | undefined }
  /** The session's page went (closed here, or cleared by another client): it leaves the layout, so the next page an
   * agent opens is one not on screen (the Mac's `closeWebPage`). */
  | { readonly kind: "closeWebPage" };

/** The page's tab alone: what {@link panelGesture} takes out of the layout when the page goes. */
const WEB_PAGE: ReadonlySet<SessionTabId> = new Set<SessionTabId>(["web"]);

/** No tab hidden: what a gesture on a layout already drawn without them takes. */
const NOTHING_HIDDEN: ReadonlySet<SessionTabId> = new Set();

/** The tabs a session hides: the ones it cannot show now (not registered, not available for it). */
export function hiddenTabs(visible: Iterable<SessionTabId>): Set<SessionTabId> {
  const shown = new Set(visible);
  return new Set(SESSION_TABS.filter((tab) => !shown.has(tab)));
}

/**
 * The saved layout as the window takes it: the agent alone without one, and the agent in the main panel's place when
 * none of its tabs can be shown (a tab nobody registers any more, a project's tab on a session without a project), so
 * the main panel never goes away; when the agent was in another panel it leaves it, so it does not show twice.
 */
function basePanels(saved: PanelLayout | undefined, hidden: ReadonlySet<SessionTabId>): PanelLayout {
  const layout = saved ?? AGENT_ALONE;
  const main = panelLeaves(layout)[0];
  if (main === undefined || hidden.has("agent") || !main.tabs.every((tab) => hidden.has(tab))) return layout;
  return joinTab(layout, "agent", main.id);
}

/**
 * The layout the window draws for a session: the saved one (`undefined`: the agent alone) without the `hidden` tabs
 * (`resolvePanels`). The saved layout does not change, so a tab hidden for a while comes back to its place.
 */
export function drawnPanels(saved: PanelLayout | undefined, hidden: ReadonlySet<SessionTabId>): PanelLayout {
  return resolvePanels(basePanels(saved, hidden), hidden);
}

/** The tab of the focused panel, the one the rail shows as selected (the Mac's `focusedTab`). */
export function focusedTab(drawn: PanelLayout): SessionTabId {
  return panelLeaves(drawn).find((leaf) => leaf.id === drawn.focus)?.active ?? "agent";
}

/** The tabs every other panel shows, accented in the rail (the Mac's `otherPanelTabs`). */
export function otherPanelTabs(drawn: PanelLayout): Set<SessionTabId> {
  return new Set(panelLeaves(drawn).filter((leaf) => leaf.id !== drawn.focus).map((leaf) => leaf.active));
}

/**
 * The layout after `gesture`, from the one saved for the session (`undefined`: none yet) and the tabs it hides. A
 * divider writes its shares on the saved layout (`resizeSplit`), keeping the places of the hidden tabs; so does a page
 * that goes, which takes only the Web tab out of it (`resolvePanels`), with the agent in the main panel's place when the
 * page was all it showed, as the window drew it; every other gesture starts from the layout drawn, as the user sees it.
 */
export function panelGesture(saved: PanelLayout | undefined, hidden: ReadonlySet<SessionTabId>, gesture: PanelGesture): PanelLayout {
  if (gesture.kind === "closeWebPage") return resolvePanels(basePanels(saved, new Set([...hidden, ...WEB_PAGE])), WEB_PAGE);
  const base = basePanels(saved, hidden);
  if (gesture.kind === "resize") return resizeSplit(base, gesture.path, gesture.sizes, hidden);
  // The focus moves on the saved layout, so a click keeps the places of the hidden tabs; a leaf drawn is a leaf saved.
  if (gesture.kind === "focus") return focusLeaf(base, gesture.leaf);
  const drawn = resolvePanels(base, hidden);
  if (gesture.kind === "focusTab") {
    const leaf = leafIdContaining(drawn, gesture.tab);
    return leaf === undefined ? base : focusLeaf(base, leaf);
  }
  // The neighbour is the one drawn; the focus moves on the saved layout, as a click's does.
  if (gesture.kind === "moveFocus") return focusLeaf(base, moveFocus(drawn, gesture.direction).focus);
  switch (gesture.kind) {
    case "webPage":
      return placeWebPage(drawn, gesture.presentation);
    case "show":
      return showTab(drawn, gesture.tab);
    case "toggleBeside":
      return toggleBeside(drawn, gesture.tab);
    case "split":
      return splitTab(drawn, gesture.tab, drawn.focus, gesture.edge);
    case "splitRoot":
      return splitRoot(drawn, gesture.tab, gesture.edge);
    case "closePanel": {
      const shown = leafIdContaining(drawn, gesture.tab);
      return shown === undefined ? drawn : closeLeaf(drawn, shown);
    }
    case "closeFocused":
      return closeLeaf(drawn, drawn.focus);
    case "closeView": {
      const shown = leafIdContaining(drawn, gesture.tab);
      if (shown === undefined) return drawn;
      return panelLeaves(drawn).length > 1 ? closeLeaf(drawn, shown) : showTab(drawn, "agent");
    }
    case "drop": {
      const { tab, target } = gesture;
      if (target.root !== undefined) return splitRoot(drawn, tab, target.root);
      return target.zone === "center" ? joinTab(drawn, tab, target.leaf) : splitTab(drawn, tab, target.leaf, target.zone);
    }
  }
}

/** Ctrl+click (the Mac's `toggleBeside`): the panel of a tab another panel shows closes; any other tab opens on the
 * right of the focused panel. */
function toggleBeside(layout: PanelLayout, tab: SessionTabId): PanelLayout {
  const shown = leafIdContaining(layout, tab);
  if (shown !== undefined && shown !== layout.focus) return closeLeaf(layout, shown);
  return splitTab(layout, tab, layout.focus, "right");
}

// MARK: What a gesture says to the screen reader

/** A short phrase of the catalog for a screen reader's live region, about the panel of `tab`. */
export interface PanelNews {
  readonly text: "panel_announce_split" | "panel_announce_moved" | "panel_announce_closed";
  readonly tab: SessionTabId;
}

/**
 * What `gesture`, which took the panels from `before` to `after` (both as saved), says to the screen reader: a split
 * (the menu's «Dividir…», its whole window's included, a shortcut, Ctrl+click, a drop on an edge) «Panel nuevo: …» with the tab it opened, a drop on
 * a center «Movido a otro panel: …» with the tab dropped, a close (the menu, a shortcut, Ctrl+click, the island) «Panel
 * cerrado: …» with the tab of the panel that closed. Nothing for a gesture that changed nothing, nor for the others
 * (a click on the rail, the focus, a divider, the page an agent opens): their result is on screen where the user looks.
 */
export function panelNews(before: PanelLayout | undefined, gesture: PanelGesture, after: PanelLayout): PanelNews | undefined {
  const was = before ?? AGENT_ALONE;
  if (encodePanelLayout(was) === encodePanelLayout(after)) return undefined;
  const closed = panelLeaves(after).length < panelLeaves(was).length;
  switch (gesture.kind) {
    case "split":
    case "splitRoot":
      return { text: "panel_announce_split", tab: gesture.tab };
    case "drop":
      return { text: gesture.target.zone === "center" ? "panel_announce_moved" : "panel_announce_split", tab: gesture.tab };
    case "toggleBeside":
      return { text: closed ? "panel_announce_closed" : "panel_announce_split", tab: gesture.tab };
    case "closePanel":
    case "closeView":
      return { text: "panel_announce_closed", tab: gesture.tab };
    case "closeFocused":
      return { text: "panel_announce_closed", tab: panelLeaves(was).find((leaf) => leaf.id === was.focus)?.active ?? "agent" };
    default:
      return undefined;
  }
}

// MARK: A tab dragged over the panels

/** What dropping a tab at a point of the panels does, and the rectangle its preview covers. */
export interface PanelDropOffer {
  /** The leaf and zone, or the whole side, the drop goes to (the gesture `drop`). */
  readonly target: PanelDropPlace;
  /** The rectangle, in the panels' container, of the leaf that shows the tab in the layout the drop leaves, as it will
   * be drawn: on an edge the new leaf's (half of the panel, or what the minimums leave it), on the outer edge the new
   * leaf's too, all along that side, on the center the panel the tab joins. */
  readonly preview: PanelRect;
}

/**
 * `tab` dropped at `point` (in the panels' container, from its top left) on `drawn`, the layout the window draws in
 * a container of `container` (the Mac's `PanelDropOffer`). With two panels or more, a point in the strip along the
 * container's edges takes that whole side (`panelRootEdge`), when the layout it leaves fits by its minimums
 * (`canSplitRoot`, the rule of the menu) and is another one; if not, the strip does not count. Anywhere else, the leaf
 * under the point and its zone, by `panelDropTargetAmong` over the leaves as drawn (`panelPlacement`: minimums applied,
 * only the focused one in compact mode). An edge where the two panels do not fit by their minimums (`canSplit`, the rule
 * of the menu and the shortcuts) counts as the center, so the preview always says what the drop does. None outside every
 * panel (a divider, a point outside the container), before the container is laid out, and for a drop that would change
 * nothing. The preview comes from the layout the gesture `drop` leaves, laid out in the same container.
 */
export function panelDropOffer(drawn: PanelLayout, tab: SessionTabId, point: { readonly x: number; readonly y: number }, container: PanelSize | null): PanelDropOffer | undefined {
  if (!isLaidOut(container)) return undefined;
  const side = panelRootEdge(drawn, point, { x: 0, y: 0, width: container.width, height: container.height });
  if (side !== undefined && canSplitRoot(drawn, side, tab, container)) {
    const offer = offerOn(drawn, tab, { root: side }, container);
    if (offer !== undefined) return offer;
  }
  const under = panelDropTargetAmong(panelPlacement(drawn, container).leaves.filter((leaf) => !leaf.covered), point);
  if (under === undefined) return undefined;
  const splits = under.zone !== "center" && canSplit(drawn, under.leaf, under.zone, tab, container);
  return offerOn(drawn, tab, splits ? under : { leaf: under.leaf, zone: "center" }, container);
}

/** What dropping `tab` on `target` does to `drawn`; undefined when it changes nothing. */
function offerOn(drawn: PanelLayout, tab: SessionTabId, target: PanelDropPlace, container: PanelSize): PanelDropOffer | undefined {
  const dropped = panelGesture(drawn, NOTHING_HIDDEN, { kind: "drop", tab, target });
  if (encodePanelLayout(dropped) === encodePanelLayout(drawn)) return undefined;
  // A split and a join both leave the focus on the leaf that shows the tab.
  const leaf = panelPlacement(dropped, container).leaves.find((placed) => placed.leaf === dropped.focus);
  if (leaf === undefined) return undefined;
  return { target, preview: { x: leaf.x, y: leaf.y, width: leaf.width, height: leaf.height } };
}
