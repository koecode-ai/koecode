/*
 * The panels of a session's window as a tree of splits whose leaves show the session's tabs: the model common to the
 * desktop and the Apple apps, pure data (no view is read), saved per session as versioned JSON. Its format and its
 * cases are common to every app: ../../../../assets/panel-layout (schema.json, cases.json and the README, which states
 * the rules this file follows). The objects are the saved JSON's own shape, and no function changes the layout it is
 * given: each returns a new one.
 *
 * The session view draws this tree (window/SessionView.tsx), and every gesture on its panels goes through
 * ./panelGestures.ts. The navigation saves one layout per session (engine and session) in `store/shell.json`; a layout in
 * the older three-panel format is not read, and that session starts with the agent alone.
 */
import { SESSION_TABS, type SessionTabId } from "./feature";

/** A leaf's identity within its layout: a counter (the highest id plus one for a new leaf), never a random value, so
 * the same operation always gives the same layout. */
export type PanelLeafId = number;

/** How a split lays out its children: `horizontal` side by side, left to right; `vertical` stacked, top to bottom. */
export type PanelAxis = "horizontal" | "vertical";

/** The side of a leaf, or of the whole layout, a split puts a tab on. */
export type PanelEdge = "left" | "right" | "top" | "bottom";

/** Where the focus moves from its leaf. */
export type PanelDirection = "left" | "right" | "up" | "down";

/** Where a dropped tab goes within a leaf: beside it, on one of its edges, or into it (`center`). */
export type PanelDropZone = PanelEdge | "center";

/** A panel: a group of tabs, one of them shown. */
export interface PanelLeaf {
  readonly type: "leaf";
  readonly id: PanelLeafId;
  readonly tabs: readonly SessionTabId[];
  readonly active: SessionTabId;
}

/** Panels side by side or stacked. `sizes` are the children's shares, fractions that add up to 1: minimum sizes in
 * pixels are the view's, never the model's. */
export interface PanelSplit {
  readonly type: "split";
  readonly axis: PanelAxis;
  readonly children: readonly PanelNode[];
  readonly sizes: readonly number[];
}

export type PanelNode = PanelSplit | PanelLeaf;

/** A split's place in a layout: the index of the child to go into at each level, from the root. */
export type PanelSplitPath = readonly number[];

/** The panels of a session's window: a tree of splits and leaves, and the leaf with the focus, where a tab picked in
 * the tab bar opens. Every operation ends by normalizing, so each arrangement has one way to be written. */
export interface PanelLayout {
  readonly version: typeof PANEL_LAYOUT_VERSION;
  readonly root: PanelNode;
  readonly focus: PanelLeafId;
}

/** A rectangle; the origin is the top-left corner and y grows down. */
export interface PanelRect {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

/** A leaf's rectangle ({@link panelFrames}). */
export interface PanelLeafFrame extends PanelRect {
  readonly leaf: PanelLeafId;
}

/** The leaf and zone under a point ({@link panelDropTarget}). */
export interface PanelDropTarget {
  readonly leaf: PanelLeafId;
  readonly zone: PanelDropZone;
}

export const PANEL_LAYOUT_VERSION = 1;

/** A new session's layout, and the one of a session whose saved layout cannot be read: the agent alone. */
export const AGENT_ALONE: PanelLayout = Object.freeze({
  version: PANEL_LAYOUT_VERSION,
  root: Object.freeze({ type: "leaf", id: 1, tabs: Object.freeze(["agent"] as const), active: "agent" } as const),
  focus: 1,
});

// MARK: Reading and writing

/** The layout saved as `text`, normalized; undefined when it is not version 1 or not a layout at all (broken JSON, the
 * older three-panel format, a node of an unknown type, no root). Older formats are not read. */
export function decodePanelLayout(text: string): PanelLayout | undefined {
  let value: unknown;
  try {
    value = JSON.parse(text);
  } catch {
    return undefined;
  }
  const layout = panelLayoutFromJSON(value);
  return layout === undefined ? undefined : normalizePanels(layout);
}

/** The layout a session draws from what it saved: the saved one when it reads, else {@link AGENT_ALONE}. */
export function readPanelLayout(text: string | undefined): PanelLayout {
  return (text === undefined ? undefined : decodePanelLayout(text)) ?? AGENT_ALONE;
}

/** The saved form of a layout. */
export function encodePanelLayout(layout: PanelLayout): string {
  return JSON.stringify(panelLayoutToJSON(layout));
}

/** A JSON value as a layout, as it is (not normalized); undefined when it does not have the format of version 1. A
 * tab name this app does not know reads as `tasks`, as in the Apple apps; normalizing keeps one of them. */
export function panelLayoutFromJSON(value: unknown): PanelLayout | undefined {
  if (!isObject(value) || value["version"] !== PANEL_LAYOUT_VERSION) return undefined;
  const root = nodeFromJSON(value["root"]);
  const focus = value["focus"];
  if (root === undefined || !isInteger(focus)) return undefined;
  return { version: PANEL_LAYOUT_VERSION, root, focus };
}

/** A layout as a JSON value with the format's keys only. */
export function panelLayoutToJSON(layout: PanelLayout): PanelLayout {
  return { version: PANEL_LAYOUT_VERSION, root: nodeToJSON(layout.root), focus: layout.focus };
}

function nodeFromJSON(value: unknown): PanelNode | undefined {
  if (!isObject(value)) return undefined;
  switch (value["type"]) {
    case "split": {
      const axis = value["axis"];
      const children = value["children"];
      const sizes = value["sizes"];
      if ((axis !== "horizontal" && axis !== "vertical") || !Array.isArray(children) || !Array.isArray(sizes)) return undefined;
      if (!sizes.every((size): size is number => typeof size === "number")) return undefined;
      const nodes: PanelNode[] = [];
      for (const child of children) {
        const node = nodeFromJSON(child);
        if (node === undefined) return undefined;
        nodes.push(node);
      }
      return { type: "split", axis, children: nodes, sizes: [...sizes] };
    }
    case "leaf": {
      const id = value["id"];
      const tabs = value["tabs"];
      const active = tabFromJSON(value["active"]);
      if (!isInteger(id) || !Array.isArray(tabs) || active === undefined) return undefined;
      const read: SessionTabId[] = [];
      for (const tab of tabs) {
        const known = tabFromJSON(tab);
        if (known === undefined) return undefined;
        read.push(known);
      }
      return { type: "leaf", id, tabs: read, active };
    }
    default:
      return undefined;
  }
}

function nodeToJSON(node: PanelNode): PanelNode {
  return node.type === "leaf"
    ? { type: "leaf", id: node.id, tabs: [...node.tabs], active: node.active }
    : { type: "split", axis: node.axis, children: node.children.map(nodeToJSON), sizes: [...node.sizes] };
}

function tabFromJSON(value: unknown): SessionTabId | undefined {
  if (typeof value !== "string") return undefined;
  return (SESSION_TABS as readonly string[]).includes(value) ? (value as SessionTabId) : "tasks";
}

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isInteger(value: unknown): value is number {
  return typeof value === "number" && Number.isInteger(value);
}

// MARK: Reading the tree

/** The leaves in reading order: depth first, each split's children in order. */
export function panelLeaves(layout: PanelLayout): PanelLeaf[] {
  return leavesOf(layout.root);
}

export function panelLeaf(layout: PanelLayout, id: PanelLeafId): PanelLeaf | undefined {
  return panelLeaves(layout).find((leaf) => leaf.id === id);
}

/** The leaf that shows `tab`, if any. */
export function leafIdContaining(layout: PanelLayout, tab: SessionTabId): PanelLeafId | undefined {
  return panelLeaves(layout).find((leaf) => leaf.tabs.includes(tab))?.id;
}

function leavesOf(node: PanelNode): PanelLeaf[] {
  return node.type === "leaf" ? [node] : node.children.flatMap(leavesOf);
}

function nextLeafId(root: PanelNode): PanelLeafId {
  return Math.max(0, ...leavesOf(root).map((leaf) => leaf.id)) + 1;
}

function firstLeafId(node: PanelNode): PanelLeafId {
  if (node.type === "leaf") return node.id;
  const first = node.children[0];
  return first === undefined ? 0 : firstLeafId(first);
}

function lastLeafId(node: PanelNode): PanelLeafId {
  if (node.type === "leaf") return node.id;
  const last = node.children[node.children.length - 1];
  return last === undefined ? 0 : lastLeafId(last);
}

function containsLeaf(node: PanelNode, id: PanelLeafId): boolean {
  return leavesOf(node).some((leaf) => leaf.id === id);
}

function mapLeaves(node: PanelNode, transform: (leaf: PanelLeaf) => PanelLeaf): PanelNode {
  return node.type === "leaf" ? transform(node) : { ...node, children: node.children.map((child) => mapLeaves(child, transform)) };
}

function removingTabs(node: PanelNode, isRemoved: (tab: SessionTabId) => boolean): PanelNode {
  return mapLeaves(node, (leaf) => ({ ...leaf, tabs: leaf.tabs.filter((tab) => !isRemoved(tab)) }));
}

function replacingLeaf(node: PanelNode, id: PanelLeafId, replacement: (node: PanelNode) => PanelNode): PanelNode {
  if (node.type === "leaf") return node.id === id ? replacement(node) : node;
  return { ...node, children: node.children.map((child) => replacingLeaf(child, id, replacement)) };
}

/** The sizes as fractions that add up to 1: scaled when they do not, shared equally when they are not one positive
 * number per child. */
export function panelFractions(split: PanelSplit): number[] {
  const count = split.children.length;
  if (count === 0) return [];
  if (split.sizes.length !== count || !split.sizes.every((size) => Number.isFinite(size) && size > 0)) {
    return split.children.map(() => 1 / count);
  }
  const total = split.sizes.reduce((sum, size) => sum + size, 0);
  return split.sizes.map((size) => size / total);
}

// MARK: Normalizing

/**
 * The layout with its rules kept (the README's «Normalizing»): each tab in one leaf at most (the first in reading
 * order), a leaf's active tab among its tabs, one id per leaf; no leaf without tabs, its space to the child before it
 * (after it when it was the first) and the focus to that child's nearest leaf; a split with one child replaced by the
 * child, and a child with its parent's axis flattened into it with its share split in proportion; sizes adding up to 1;
 * the focus on a leaf that exists (the first, when it names none); the agent alone when no leaf is left.
 */
export function normalizePanels(layout: PanelLayout): PanelLayout {
  const seenTabs = new Set<SessionTabId>();
  const seenIds = new Set<PanelLeafId>();
  let nextId = nextLeafId(layout.root);
  const deduplicated = mapLeaves(layout.root, (leaf) => {
    const tabs = leaf.tabs.filter((tab) => {
      if (seenTabs.has(tab)) return false;
      seenTabs.add(tab);
      return true;
    });
    const active = tabs.includes(leaf.active) ? leaf.active : (tabs[0] ?? leaf.active);
    let id = leaf.id;
    if (seenIds.has(id)) {
      id = nextId;
      nextId += 1;
    }
    seenIds.add(id);
    return { type: "leaf", id, tabs, active };
  });
  const heir: { id?: PanelLeafId } = {};
  const root = pruned(deduplicated, layout.focus, heir);
  if (root === undefined) return AGENT_ALONE;
  const focus = containsLeaf(root, layout.focus) ? layout.focus : (heir.id ?? firstLeafId(root));
  return { version: PANEL_LAYOUT_VERSION, root, focus };
}

/**
 * The node without its empty leaves, its splits reduced and flattened and its sizes adding up to 1; undefined when no
 * leaf is left. A child that is gone gives its space to the child before it (after it when it was the first); when it
 * held `focus`, `heir` becomes that child's leaf nearest to it.
 */
function pruned(node: PanelNode, focus: PanelLeafId, heir: { id?: PanelLeafId }): PanelNode | undefined {
  if (node.type === "leaf") return node.tabs.length === 0 ? undefined : node;
  const kept: { node: PanelNode; size: number }[] = [];
  // The space of the leading children that are gone, for the first child kept.
  let orphaned = 0;
  let orphanedFocus = false;
  const shares = panelFractions(node);
  node.children.forEach((child, index) => {
    const size = shares[index] ?? 0;
    const prunedChild = pruned(child, focus, heir);
    const last = kept[kept.length - 1];
    if (prunedChild !== undefined) {
      if (kept.length === 0 && orphanedFocus) heir.id = firstLeafId(prunedChild);
      kept.push({ node: prunedChild, size: kept.length === 0 ? size + orphaned : size });
    } else if (last !== undefined) {
      last.size += size;
      if (containsLeaf(child, focus)) heir.id = lastLeafId(last.node);
    } else {
      orphaned += size;
      orphanedFocus = orphanedFocus || containsLeaf(child, focus);
    }
  });
  const children: PanelNode[] = [];
  const sizes: number[] = [];
  for (const { node: keptNode, size } of kept) {
    if (keptNode.type === "split" && keptNode.axis === node.axis) {
      children.push(...keptNode.children);
      sizes.push(...keptNode.sizes.map((inner) => inner * size));
    } else {
      children.push(keptNode);
      sizes.push(size);
    }
  }
  if (children.length === 0) return undefined;
  if (children.length === 1) return children[0];
  return { type: "split", axis: node.axis, children, sizes };
}

// MARK: Operations

/** A tab picked in the tab bar: activated where it is, or put in the focused leaf in place of the tab it showed, which
 * goes back to the tab bar. Its leaf takes the focus. */
export function showTab(layout: PanelLayout, tab: SessionTabId): PanelLayout {
  return joinTab(layout, tab, leafIdContaining(layout, tab) ?? layout.focus);
}

/** `tab` dropped on the center of `target`: it leaves its leaf (closing it if it empties) and takes the place of the
 * target's active tab, which goes back to the tab bar; the target takes the focus. */
export function joinTab(layout: PanelLayout, tab: SessionTabId, target: PanelLeafId): PanelLayout {
  if (panelLeaf(layout, target) === undefined) return layout;
  const root = mapLeaves(layout.root, (leaf) => {
    if (leaf.id !== target) return { ...leaf, tabs: leaf.tabs.filter((t) => t !== tab) };
    if (leaf.tabs.includes(tab)) return { ...leaf, active: tab };
    const index = leaf.tabs.indexOf(leaf.active);
    const tabs = index < 0 ? [...leaf.tabs, tab] : leaf.tabs.map((t, i) => (i === index ? tab : t));
    return { ...leaf, tabs, active: tab };
  });
  return normalizePanels({ version: PANEL_LAYOUT_VERSION, root, focus: target });
}

/** `tab` in a new leaf on `edge` of `target`, with half of the target's space; it leaves the leaf it was in (closing it
 * if it empties) and the new leaf takes the focus. Splitting a leaf's only tab off that leaf changes nothing. */
export function splitTab(layout: PanelLayout, tab: SessionTabId, target: PanelLeafId, edge: PanelEdge): PanelLayout {
  const targetLeaf = panelLeaf(layout, target);
  if (targetLeaf === undefined || (targetLeaf.tabs.length === 1 && targetLeaf.tabs[0] === tab)) return layout;
  const added: PanelLeaf = { type: "leaf", id: nextLeafId(layout.root), tabs: [tab], active: tab };
  const rest = removingTabs(layout.root, (t) => t === tab);
  const root = replacingLeaf(rest, target, (node) => halved(node, added, edge));
  return normalizePanels({ version: PANEL_LAYOUT_VERSION, root, focus: added.id });
}

/** `tab` in a new leaf on the whole `edge` of the layout, with half of its space; the other leaves share the other half
 * in the proportion they had. The tab leaves the leaf it was in (closing it if it empties) and the new leaf takes the
 * focus. The only tab of a leaf that already takes that whole side changes nothing. */
export function splitRoot(layout: PanelLayout, tab: SessionTabId, edge: PanelEdge): PanelLayout {
  const end = leafTakingWhole(layout.root, edge);
  if (end !== undefined && end.tabs.length === 1 && end.tabs[0] === tab) return layout;
  const added: PanelLeaf = { type: "leaf", id: nextLeafId(layout.root), tabs: [tab], active: tab };
  const rest = removingTabs(layout.root, (t) => t === tab);
  return normalizePanels({ version: PANEL_LAYOUT_VERSION, root: halved(rest, added, edge), focus: added.id });
}

/** The axis a split toward `edge` lays its two halves along. */
export function edgeAxis(edge: PanelEdge): PanelAxis {
  return edge === "left" || edge === "right" ? "horizontal" : "vertical";
}

const isLeading = (edge: PanelEdge): boolean => edge === "left" || edge === "top";

/** `node` and `leaf` on its `edge`, half of the space each, in a split of their own: normalizing flattens it into a
 * parent, or with `node`, on the same axis. */
function halved(node: PanelNode, leaf: PanelLeaf, edge: PanelEdge): PanelSplit {
  return { type: "split", axis: edgeAxis(edge), children: isLeading(edge) ? [leaf, node] : [node, leaf], sizes: [0.5, 0.5] };
}

/** The leaf that takes the whole `edge` of `node`, normalized, by itself: the node when it is a leaf, or its child at
 * that end when it is split along the edge's axis. */
function leafTakingWhole(node: PanelNode, edge: PanelEdge): PanelLeaf | undefined {
  if (node.type === "leaf") return node;
  if (node.axis !== edgeAxis(edge)) return undefined;
  const end = node.children[isLeading(edge) ? 0 : node.children.length - 1];
  return end?.type === "leaf" ? end : undefined;
}

/** The panel closed: its leaf leaves the tree with its tabs (they stay in the tab bar), its space goes to the child
 * before it (after it when it was the first) and the focus to that child's nearest leaf. The last leaf does not close. */
export function closeLeaf(layout: PanelLayout, target: PanelLeafId): PanelLayout {
  if (panelLeaves(layout).length <= 1 || panelLeaf(layout, target) === undefined) return layout;
  const root = mapLeaves(layout.root, (leaf) => (leaf.id === target ? { ...leaf, tabs: [] } : leaf));
  return normalizePanels({ version: PANEL_LAYOUT_VERSION, root, focus: target });
}

/** The focus on `target`, when the layout has it. */
export function focusLeaf(layout: PanelLayout, target: PanelLeafId): PanelLayout {
  return panelLeaf(layout, target) === undefined ? layout : { ...layout, focus: target };
}

/** The focus on the leaf next to the focused one toward `direction`: of the leaves that share that side of its
 * rectangle (in a unit container), the one that shares the most of it, the first in reading order on a tie. Without
 * one the focus stays. */
export function moveFocus(layout: PanelLayout, direction: PanelDirection): PanelLayout {
  const all = boxes(layout.root, { leaf: 0, minX: 0, minY: 0, maxX: 1, maxY: 1 });
  const from = all.find((box) => box.leaf === layout.focus);
  if (from === undefined) return layout;
  let best: { leaf: PanelLeafId; shared: number } | undefined;
  for (const box of all) {
    if (box.leaf === from.leaf) continue;
    let touches: boolean;
    let shared: number;
    if (direction === "left" || direction === "right") {
      touches = direction === "right" ? box.minX === from.maxX : box.maxX === from.minX;
      shared = Math.min(box.maxY, from.maxY) - Math.max(box.minY, from.minY);
    } else {
      touches = direction === "down" ? box.minY === from.maxY : box.maxY === from.minY;
      shared = Math.min(box.maxX, from.maxX) - Math.max(box.minX, from.minX);
    }
    if (touches && shared > 0 && shared > (best?.shared ?? 0)) best = { leaf: box.leaf, shared };
  }
  return best === undefined ? layout : { ...layout, focus: best.leaf };
}

/** The layout to draw: this one without the tabs the session hides (its rule gives the set), normalized. The given one
 * stays as it is, so a tab hidden for a while is back in its place when it shows again. */
export function resolvePanels(layout: PanelLayout, hidden: ReadonlySet<SessionTabId>): PanelLayout {
  return normalizePanels({ ...layout, root: removingTabs(layout.root, (tab) => hidden.has(tab)) });
}

/**
 * Where the Web tab goes when an agent opens a page, with its `presentation` (`split`, `fullscreen`, or none; a value
 * it does not know counts as none). A page already on screen stays where it is, unless the agent asks for it whole:
 * then it goes to the agent's leaf. A page off screen goes to the agent's leaf, or beside it on the right for `split`.
 * The agent's leaf is the one showing the agent, or the focused one when no leaf does. The page's leaf takes the focus,
 * as when the user puts it there. Nothing is maximized.
 */
export function placeWebPage(layout: PanelLayout, presentation: string | null | undefined): PanelLayout {
  const agentLeaf = leafIdContaining(layout, "agent") ?? layout.focus;
  const webLeaf = leafIdContaining(layout, "web");
  if (webLeaf !== undefined) return joinTab(layout, "web", presentation === "fullscreen" ? agentLeaf : webLeaf);
  if (presentation === "split") return splitTab(layout, "web", agentLeaf, "right");
  return joinTab(layout, "web", agentLeaf);
}

/** The split at `path`, if there is one. */
export function panelSplitAt(layout: PanelLayout, path: PanelSplitPath): PanelSplit | undefined {
  let node: PanelNode | undefined = layout.root;
  for (const index of path) {
    node = node?.type === "split" ? node.children[index] : undefined;
  }
  return node?.type === "split" ? node : undefined;
}

/**
 * The shares a released divider left: `sizes` (scaled to add up to 1) for the children of the split at `path` of the
 * layout drawn, this one resolved without the `hidden` tabs. They are written on this layout's split that holds the
 * drawn children: the first, a split before its children, with the drawn split's axis and each drawn child's first
 * leaf in another of its children, in the same order. Those children share the space they had as `sizes` say, and the
 * others (holding only hidden tabs) keep theirs. Unchanged when `path` names no split, when `sizes` is not one
 * positive number per child, or when no split holds them so (a hidden tab took a whole level away).
 */
export function resizeSplit(
  layout: PanelLayout,
  path: PanelSplitPath,
  sizes: readonly number[],
  hidden: ReadonlySet<SessionTabId>,
): PanelLayout {
  const drawn = panelSplitAt(resolvePanels(layout, hidden), path);
  if (drawn === undefined || sizes.length !== drawn.children.length || !sizes.every((size) => Number.isFinite(size) && size > 0)) {
    return layout;
  }
  const total = sizes.reduce((sum, size) => sum + size, 0);
  const written = { done: false };
  const root = settingShares(
    layout.root,
    sizes.map((size) => size / total),
    drawn.axis,
    drawn.children.map(firstLeafId),
    written,
  );
  return written.done ? normalizePanels({ ...layout, root }) : layout;
}

/** The node with `shares` written on its first split, itself before its children, along `axis` that has each of
 * `leaves` in another child, in order (`resizeSplit`). */
function settingShares(
  node: PanelNode,
  shares: readonly number[],
  axis: PanelAxis,
  leaves: readonly PanelLeafId[],
  written: { done: boolean },
): PanelNode {
  if (written.done || node.type === "leaf") return node;
  const indices = leaves.map((leaf) => node.children.findIndex((child) => containsLeaf(child, leaf)));
  const inOrder = indices.every((index, position) => index >= 0 && (position === 0 || index > (indices[position - 1] ?? -1)));
  if (node.axis === axis && inOrder) {
    const sizes = panelFractions(node);
    const space = indices.reduce((sum, index) => sum + (sizes[index] ?? 0), 0);
    indices.forEach((index, position) => {
      sizes[index] = (shares[position] ?? 0) * space;
    });
    written.done = true;
    return { ...node, sizes };
  }
  return { ...node, children: node.children.map((child) => settingShares(child, shares, axis, leaves, written)) };
}

// MARK: Geometry

/** A leaf's rectangle by its edges: two leaves that touch share the same edge value, computed once by the split
 * between them, so adjacency is an exact comparison. */
interface PanelBox {
  leaf: PanelLeafId;
  minX: number;
  minY: number;
  maxX: number;
  maxY: number;
}

function boxOf(rect: PanelRect): PanelBox {
  return { leaf: 0, minX: rect.x, minY: rect.y, maxX: rect.x + rect.width, maxY: rect.y + rect.height };
}

/** The leaves' rectangles within `container`, in reading order. A child's far edge is computed from the running total
 * of the sizes, and the last child's is the split's own, so neighbours share an edge value exactly and no gap is
 * left. */
function boxes(node: PanelNode, container: PanelBox): PanelBox[] {
  if (node.type === "leaf") return [{ ...container, leaf: node.id }];
  const horizontal = node.axis === "horizontal";
  const low = horizontal ? container.minX : container.minY;
  const high = horizontal ? container.maxX : container.maxY;
  const shares = panelFractions(node);
  const result: PanelBox[] = [];
  let start = low;
  let total = 0;
  node.children.forEach((child, index) => {
    total += shares[index] ?? 0;
    const end = index === node.children.length - 1 ? high : low + (high - low) * total;
    const box = horizontal ? { ...container, minX: start, maxX: end } : { ...container, minY: start, maxY: end };
    result.push(...boxes(child, box));
    start = end;
  });
  return result;
}

/** Each leaf's rectangle within `container`, in reading order, from the sizes alone: together they cover the container
 * without overlapping. */
export function panelFrames(layout: PanelLayout, container: PanelRect): PanelLeafFrame[] {
  return boxes(layout.root, boxOf(container)).map((box) => ({
    leaf: box.leaf,
    x: box.minX,
    y: box.minY,
    width: box.maxX - box.minX,
    height: box.maxY - box.minY,
  }));
}

/** Where a tab dropped at `point` goes, with the leaves laid out in `container`: the first leaf in reading order whose
 * rectangle (edges included) holds the point, and the edge the point is nearer to than a third of the leaf's side
 * along it, the nearest when two are (left, right, top, bottom on a tie), or the center. Undefined for a point outside
 * every leaf. */
export function panelDropTarget(layout: PanelLayout, point: { readonly x: number; readonly y: number }, container: PanelRect): PanelDropTarget | undefined {
  return dropTargetIn(boxes(layout.root, boxOf(container)), point);
}

/** The same rule as {@link panelDropTarget} over leaves' rectangles given as they are drawn (the Mac's
 * `PanelLayout.target(at:among:)`): the window's, with the panels' minimums applied. */
export function panelDropTargetAmong(frames: readonly PanelLeafFrame[], point: { readonly x: number; readonly y: number }): PanelDropTarget | undefined {
  return dropTargetIn(
    frames.map((frame) => ({ leaf: frame.leaf, minX: frame.x, minY: frame.y, maxX: frame.x + frame.width, maxY: frame.y + frame.height })),
    point,
  );
}

function dropTargetIn(leafBoxes: readonly PanelBox[], point: { readonly x: number; readonly y: number }): PanelDropTarget | undefined {
  const box = leafBoxes.find((candidate) => holds(candidate, point));
  if (box === undefined) return undefined;
  const edge = nearestEdge(box, point, (box.maxX - box.minX) / 3, (box.maxY - box.minY) / 3);
  return { leaf: box.leaf, zone: edge ?? "center" };
}

/** The width of the strip along the container's edges where a dropped tab takes a whole side of the layout
 * ({@link panelRootEdge}), in pixels. */
export const PANEL_ROOT_EDGE_WIDTH = 24;

/** The side of the whole layout, laid out in `container`, a tab dropped at `point` takes: the container's edge the
 * point is nearer to than {@link PANEL_ROOT_EDGE_WIDTH}, the nearest when two are (left, right, top, bottom on a tie),
 * also over a divider that reaches the edge. Undefined away from the edges, outside the container and with one panel,
 * whose edges are the layout's already. */
export function panelRootEdge(layout: PanelLayout, point: { readonly x: number; readonly y: number }, container: PanelRect): PanelEdge | undefined {
  const box = boxOf(container);
  if (panelLeaves(layout).length <= 1 || !holds(box, point)) return undefined;
  return nearestEdge(box, point, PANEL_ROOT_EDGE_WIDTH, PANEL_ROOT_EDGE_WIDTH);
}

/** Whether `point` is in `box`, its edges included. */
function holds(box: PanelBox, { x, y }: { readonly x: number; readonly y: number }): boolean {
  return box.minX <= x && x <= box.maxX && box.minY <= y && y <= box.maxY;
}

/** The edge of `box` `point` is nearest to of those it is nearer to than `width` (left and right) or `height` (top and
 * bottom), strictly: left, right, top, bottom on a tie. Undefined when none is. */
function nearestEdge(box: PanelBox, { x, y }: { readonly x: number; readonly y: number }, width: number, height: number): PanelEdge | undefined {
  const edges: readonly { edge: PanelEdge; distance: number; reach: number }[] = [
    { edge: "left", distance: x - box.minX, reach: width },
    { edge: "right", distance: box.maxX - x, reach: width },
    { edge: "top", distance: y - box.minY, reach: height },
    { edge: "bottom", distance: box.maxY - y, reach: height },
  ];
  let nearest: { edge: PanelEdge; distance: number } | undefined;
  for (const candidate of edges) {
    if (candidate.distance < candidate.reach && candidate.distance < (nearest?.distance ?? Infinity)) nearest = candidate;
  }
  return nearest?.edge;
}
