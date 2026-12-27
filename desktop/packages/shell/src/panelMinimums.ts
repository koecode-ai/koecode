/*
 * The smallest a session's panel can be drawn, in pixels, and what follows from it for a whole layout: the minimum of
 * each tab and of each node, compact mode, whether a panel can be split, how a divider moves and where each leaf is
 * drawn. The common panel model (./panelLayout.ts) knows shares only; the sizes in pixels are the views', so they live
 * here, as the Mac's and the iPad's live in apple/Shared/Models/PanelMinimums.swift (same figures, same rules). Every
 * caller asks here: the session view (window/SessionView.tsx) for its placement and compact mode, the dividers
 * (window/Separator.tsx) for their limits, and the rail's menu, the shortcuts and a tab dragged onto a panel for
 * `canSplit` and `canSplitRoot`. Pure functions: no view is read.
 */
import type { SessionTabId } from "./feature";
import { type PanelAxis, type PanelEdge, type PanelLayout, type PanelLeafFrame, type PanelLeafId, type PanelNode, type PanelRect, type PanelSplitPath, edgeAxis, panelFractions, panelLeaves, splitRoot } from "./panelLayout";

/** A size in pixels. */
export interface PanelSize {
  readonly width: number;
  readonly height: number;
}

/** The thickness of the line between two children of a split, in pixels: the room each divider takes along its axis. */
export const PANEL_DIVIDER_THICKNESS = 1;

/** How far an arrow key moves a divider: a share of its split's room (the Mac's `PanelDivider.accessibilityStep`). */
export const PANEL_DIVIDER_STEP = 0.05;

/**
 * The smallest `tab` stays usable at: the agent fits its chat's field and a terminal's prompt, the shell a few lines,
 * the lists and trees a few rows (the Mac's `PanelMinimums.size(of: SessionTab)`).
 */
export function tabMinimum(tab: SessionTabId): PanelSize {
  switch (tab) {
    case "agent":
      return { width: 280, height: 200 };
    case "shell":
      return { width: 240, height: 120 };
    case "files":
    case "tasks":
      return { width: 200, height: 160 };
    case "git":
    case "web":
    case "plan":
    case "sessions":
    case "context":
    case "mcp":
    case "knowledge":
      return { width: 240, height: 160 };
  }
}

/**
 * A leaf's minimum is its active tab's. A split's is its children's added up along its axis, with a divider between
 * each two, and the largest of them across it.
 */
export function nodeMinimum(node: PanelNode): PanelSize {
  if (node.type === "leaf") return tabMinimum(node.active);
  const children = node.children.map(nodeMinimum);
  const dividers = PANEL_DIVIDER_THICKNESS * Math.max(0, children.length - 1);
  const widths = children.map((child) => child.width);
  const heights = children.map((child) => child.height);
  const sum = (values: number[]): number => values.reduce((total, value) => total + value, 0);
  const most = (values: number[]): number => (values.length === 0 ? 0 : Math.max(...values));
  return node.axis === "horizontal" ? { width: sum(widths) + dividers, height: most(heights) } : { width: most(widths), height: sum(heights) + dividers };
}

/** The minimum of the whole layout: its root's. */
export function layoutMinimum(layout: PanelLayout): PanelSize {
  return nodeMinimum(layout.root);
}

/**
 * Whether `container` has been laid out: it has an area. Before (`null`, or a size of zero while the window is not
 * drawn yet) no rule in pixels applies: the layout is drawn with its saved shares, it is not compact, and splitting is
 * left to the model alone.
 */
export function isLaidOut(container: PanelSize | null): container is PanelSize {
  return container !== null && container.width > 0 && container.height > 0;
}

/**
 * Compact mode: `layout`, of more than one panel, does not fit in `container` in either axis. The window then draws
 * only the focused panel, whole, without dividers nor frame (`panelPlacement`); the layout stays as it is and comes
 * back as soon as it fits. The rule takes the container's size and nothing else: no timers, no margin to leave it.
 */
export function isCompact(layout: PanelLayout, container: PanelSize | null): boolean {
  return isLaidOut(container) && panelLeaves(layout).length > 1 && !fits(layout, container);
}

/** Whether the layout's minimum fits in `container` in both axes. */
function fits(layout: PanelLayout, container: PanelSize): boolean {
  const minimum = layoutMinimum(layout);
  return minimum.width <= container.width && minimum.height <= container.height;
}

/**
 * Whether `tab` can open in a new panel on `edge` of a panel drawn at `frame`, which shows `active`: the two panels'
 * minimums fit side by side along the edge's axis, with a divider, and each fits across it. By size alone: whether
 * the split changes anything is the model's (`splitTab` leaves the layout as it is when it would not).
 */
export function canSplitFrame(frame: PanelSize, active: SessionTabId, tab: SessionTabId, edge: PanelEdge): boolean {
  const kept = tabMinimum(active);
  const added = tabMinimum(tab);
  return edgeAxis(edge) === "horizontal"
    ? frame.width >= kept.width + added.width + PANEL_DIVIDER_THICKNESS && frame.height >= Math.max(kept.height, added.height)
    : frame.height >= kept.height + added.height + PANEL_DIVIDER_THICKNESS && frame.width >= Math.max(kept.width, added.width);
}

/**
 * Whether `tab` can open in a new panel on `edge` of `leaf` of `layout` (the one drawn) in a container of `container`:
 * `canSplitFrame` on the leaf's rectangle as it is drawn, minimums applied (`panelPlacement`). Never in compact mode,
 * where the layout does not fit already, nor for a leaf the layout does not have. Before the container is laid out
 * (`isLaidOut`), the size does not forbid it. The one rule of the rail's menu, the shortcuts and a tab's drop.
 */
export function canSplit(layout: PanelLayout, leaf: PanelLeafId, edge: PanelEdge, tab: SessionTabId, container: PanelSize | null): boolean {
  const placement = panelPlacement(layout, container);
  const drawn = placement.leaves.find((item) => item.leaf === leaf);
  if (drawn === undefined) return false;
  if (!isLaidOut(container)) return true;
  return !placement.compact && canSplitFrame(drawn, drawn.tab, tab, edge);
}

/**
 * Whether `tab` can open in a new panel on the whole `edge` of `layout` (the one drawn) in a container of `container`:
 * the layout it leaves (`splitRoot`) fits by its panels' minimums. Never in compact mode, where the layout does not
 * fit already; before the container is laid out (`isLaidOut`), the size does not forbid it. By size alone, as
 * `canSplit`: whether it changes anything is the model's. The one rule of the rail's menu and a tab's drop.
 */
export function canSplitRoot(layout: PanelLayout, edge: PanelEdge, tab: SessionTabId, container: PanelSize | null): boolean {
  if (!isLaidOut(container)) return true;
  return !isCompact(layout, container) && fits(splitRoot(layout, tab, edge), container);
}

// MARK: Dividers

/** The room a split `length` long leaves its `count` children, its dividers taken off. */
export function splitRoom(length: number, count: number): number {
  return Math.max(0, length - PANEL_DIVIDER_THICKNESS * Math.max(0, count - 1));
}

/**
 * The children's shares as they are drawn along a split `length` long (the Mac's `SessionSplit.shown`): each child
 * that its share would leave below its minimum (`minimums`, in pixels along the axis, one per child) gets its
 * minimum, and the room it takes comes from the others, each giving in proportion to what it has above its own.
 * Unchanged when every child fits already, when the split has no size yet, and when they cannot all fit (compact
 * mode draws the layout then).
 */
export function shownShares(sizes: readonly number[], minimums: readonly number[], length: number): number[] {
  const room = splitRoom(length, sizes.length);
  const floors = minimums;
  if (room <= 0 || floors.length !== sizes.length || floors.reduce((sum, floor) => sum + floor, 0) > room) return [...sizes];
  const lengths = sizes.map((size) => size * room);
  let deficit = 0;
  let spare = 0;
  lengths.forEach((childLength, index) => {
    const floor = floors[index] ?? 0;
    deficit += Math.max(0, floor - childLength);
    spare += Math.max(0, childLength - floor);
  });
  if (deficit <= 0) return [...sizes];
  return lengths.map((childLength, index) => {
    const floor = floors[index] ?? 0;
    if (childLength < floor) return floor / room;
    return spare > 0 ? (childLength - (deficit * (childLength - floor)) / spare) / room : childLength / room;
  });
}

/**
 * The children's shares after the divider after child `index` is dragged to `position` (in pixels from the split's
 * start) along a split `length` long (the Mac's `SessionSplit.sizes(_:draggingDividerAfter:to:length:minimums:)`):
 * only that child and the next one change, the divider going to the position as far as neither of them goes below
 * its minimum (`minimums`, in pixels, one per child); the others keep their shares. Undefined while the split has no
 * size yet, and when the two cannot both have their minimums.
 */
export function draggedShares(sizes: readonly number[], index: number, position: number, length: number, minimums: readonly number[]): number[] | undefined {
  const room = splitRoom(length, sizes.length);
  if (room <= 0 || minimums.length !== sizes.length || index < 0 || index + 1 >= sizes.length) return undefined;
  const lengths = sizes.map((size) => size * room);
  const start = lengths.slice(0, index).reduce((sum, childLength) => sum + childLength, 0) + PANEL_DIVIDER_THICKNESS * index;
  const pair = (lengths[index] ?? 0) + (lengths[index + 1] ?? 0);
  const lowest = minimums[index] ?? 0;
  const highest = pair - (minimums[index + 1] ?? 0);
  if (lowest > highest) return undefined;
  const first = Math.min(Math.max(position - start, lowest), highest);
  const next = [...sizes];
  next[index] = first / room;
  next[index + 1] = (pair - first) / room;
  return next;
}

/**
 * The children's shares after `steps` arrow keys on the divider after child `index` (+1 right or down, −1 left or
 * up): the divider moved by `PANEL_DIVIDER_STEP` of the split's room, as a drag would move it, so only its two
 * neighbours change and neither goes below its minimum (`draggedShares`). Undefined when it cannot move that way, so
 * nothing is written.
 */
export function steppedShares(sizes: readonly number[], index: number, steps: number, length: number, minimums: readonly number[]): number[] | undefined {
  const room = splitRoom(length, sizes.length);
  const lengths = sizes.map((size) => size * room);
  const divider = lengths.slice(0, index + 1).reduce((sum, childLength) => sum + childLength, 0) + PANEL_DIVIDER_THICKNESS * index;
  const next = draggedShares(sizes, index, divider + steps * PANEL_DIVIDER_STEP * room, length, minimums);
  if (next === undefined || next.every((share, at) => Math.abs(share - (sizes[at] ?? 0)) < 1e-9)) return undefined;
  return next;
}

/**
 * The children's shares after a key on the divider after child `index`: an arrow is one step (`steppedShares`, −1 for
 * left or up, +1 for right or down), Home and End take it to its two limits. Undefined when it does not move, so
 * nothing is written.
 */
export function dividerKeyShares(
  sizes: readonly number[],
  index: number,
  key: "back" | "forth" | "home" | "end",
  length: number,
  minimums: readonly number[],
): number[] | undefined {
  if (key === "back" || key === "forth") return steppedShares(sizes, index, key === "back" ? -1 : 1, length, minimums);
  const next = draggedShares(sizes, index, key === "home" ? -Infinity : Infinity, length, minimums);
  return next === undefined || next.every((share, at) => Math.abs(share - (sizes[at] ?? 0)) < 1e-9) ? undefined : next;
}

/**
 * Where the divider after child `index` is and may go, as the share of the split its leading child takes: `value`
 * now, from `min` to `max` within the two neighbours' minimums. Undefined while the split has no size or the two
 * cannot both have their minimums: the divider cannot move.
 */
export function dividerRange(sizes: readonly number[], index: number, length: number, minimums: readonly number[]): { value: number; min: number; max: number } | undefined {
  const room = splitRoom(length, sizes.length);
  if (room <= 0 || minimums.length !== sizes.length || index < 0 || index + 1 >= sizes.length) return undefined;
  const lead = sizes[index] ?? 0;
  const pair = lead + (sizes[index + 1] ?? 0);
  const min = (minimums[index] ?? 0) / room;
  const max = pair - (minimums[index + 1] ?? 0) / room;
  return min > max ? undefined : { value: lead, min, max };
}

// MARK: Placement

/** A leaf as it is drawn: its rectangle in the container (dividers excluded, minimums applied) and its active tab. A
 * covered leaf is kept mounted but not drawn: the others than the focused one in compact mode. */
export interface PlacedLeaf extends PanelLeafFrame {
  readonly tab: SessionTabId;
  readonly covered: boolean;
}

/** A split as it is drawn: what its view needs to draw its children and move its dividers. */
export interface PlacedSplit {
  /** Its place in the tree, as `resizeSplit` takes it. */
  readonly path: PanelSplitPath;
  readonly axis: PanelAxis;
  /** Its length along its axis, in pixels (0 before the container is laid out). */
  readonly length: number;
  /** Each child's minimum along the axis, in pixels. */
  readonly minimums: readonly number[];
  /** The children's shares as drawn (`shownShares`). */
  readonly shares: readonly number[];
  /** Whether each child is drawn: all of them, or in compact mode only the one holding the focus. */
  readonly open: readonly boolean[];
  /** Whether its dividers are drawn: never in compact mode. */
  readonly dividers: boolean;
  /** The active tabs of each child's leaves, in reading order, to name its dividers. */
  readonly tabs: readonly (readonly SessionTabId[])[];
}

/** How a layout is drawn in a container. */
export interface PanelPlacement {
  /** Compact mode (`isCompact`): only `focus` is drawn, whole, without dividers nor frame. */
  readonly compact: boolean;
  /** The leaf drawn with the focus (the layout's, or its first leaf when the focus names none). */
  readonly focus: PanelLeafId;
  /** Every leaf, in reading order. */
  readonly leaves: readonly PlacedLeaf[];
  /** Every split, parents before their children. */
  readonly splits: readonly PlacedSplit[];
}

/** The key of a split's path, to find its `PlacedSplit`. */
export function splitPathKey(path: PanelSplitPath): string {
  return path.join("/");
}

const leafTabs = (node: PanelNode): SessionTabId[] => (node.type === "leaf" ? [node.active] : node.children.flatMap(leafTabs));
const holds = (node: PanelNode, leaf: PanelLeafId): boolean => (node.type === "leaf" ? node.id === leaf : node.children.some((child) => holds(child, leaf)));

/**
 * The layout laid out in `container` (the Mac's `PanelPlacement.items`): each split's children one after another
 * along its axis, with a divider between each two, none below its minimum (`shownShares`). In compact mode
 * (`isCompact`) the focused leaf alone fills the container and the others are covered: kept, but not drawn. Before
 * the container is laid out, every rectangle is empty and the shares are the saved ones.
 */
export function panelPlacement(layout: PanelLayout, container: PanelSize | null): PanelPlacement {
  const size = isLaidOut(container) ? container : { width: 0, height: 0 };
  const bounds: PanelRect = { x: 0, y: 0, width: size.width, height: size.height };
  const leaves = panelLeaves(layout);
  const focus = leaves.some((leaf) => leaf.id === layout.focus) ? layout.focus : (leaves[0]?.id ?? layout.focus);
  const compact = isCompact(layout, container);
  const placedLeaves: PlacedLeaf[] = [];
  const splits: PlacedSplit[] = [];
  const place = (node: PanelNode, rect: PanelRect, path: PanelSplitPath): void => {
    if (node.type === "leaf") {
      const covered = compact && node.id !== focus;
      placedLeaves.push({ leaf: node.id, tab: node.active, covered, ...(compact ? bounds : rect) });
      return;
    }
    const horizontal = node.axis === "horizontal";
    const length = horizontal ? rect.width : rect.height;
    const minimums = node.children.map((child) => {
      const minimum = nodeMinimum(child);
      return horizontal ? minimum.width : minimum.height;
    });
    const shares = shownShares(panelFractions(node), minimums, length);
    const room = splitRoom(length, node.children.length);
    splits.push({
      path,
      axis: node.axis,
      length,
      minimums,
      shares,
      open: node.children.map((child) => !compact || holds(child, focus)),
      dividers: !compact,
      tabs: node.children.map(leafTabs),
    });
    let offset = horizontal ? rect.x : rect.y;
    node.children.forEach((child, index) => {
      if (index > 0) offset += PANEL_DIVIDER_THICKNESS;
      const childLength = room * (shares[index] ?? 0);
      const childRect = horizontal ? { ...rect, x: offset, width: childLength } : { ...rect, y: offset, height: childLength };
      place(child, childRect, [...path, index]);
      offset += childLength;
    });
  };
  place(layout.root, bounds, []);
  return { compact, focus, leaves: placedLeaves, splits };
}
