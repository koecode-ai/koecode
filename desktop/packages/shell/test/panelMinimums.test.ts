/* The panels' minimums in pixels and what follows from them (panelMinimums.ts), with the figures and the cases of the
 * Mac's apple/macOSTests/PanelMinimumsTests.swift and PanelCompactModeTests.swift: the minimum of a tab and of a tree,
 * a divider that only moves room between its two neighbours, whether a panel can be split, and compact mode. */
import { describe, expect, it } from "vitest";
import {
  AGENT_ALONE,
  type PanelNode,
  type PanelPlacement,
  SESSION_TABS,
  canSplit,
  canSplitFrame,
  canSplitRoot,
  dividerKeyShares,
  dividerRange,
  draggedShares,
  isCompact,
  layoutMinimum,
  nodeMinimum,
  panelPlacement,
  shownShares,
  steppedShares,
  tabMinimum,
} from "../src/index";
import { h, layout, v } from "./panelTree";

const round = (values: readonly number[] | undefined): number[] | undefined => values?.map((value) => Math.round(value * 100) / 100);

/** What a placement draws: each leaf drawn with its size, a covered one in brackets. */
const drawn = (placement: PanelPlacement): string[] =>
  placement.leaves.map((leaf) => (leaf.covered ? `(${leaf.tab})` : `${leaf.tab} ${Math.round(leaf.width)}x${Math.round(leaf.height)}`));

/** The agent on the left, Files over the shell on the right (the Mac's `threePanels`), the focus on Files. */
const THREE = layout(h("agent", v("files", "shell")), 2);

describe("the panels' minimums", () => {
  it("gives each tab the Mac's minimum (PanelMinimums.swift)", () => {
    expect(tabMinimum("agent")).toEqual({ width: 280, height: 200 });
    expect(tabMinimum("shell")).toEqual({ width: 240, height: 120 });
    expect(tabMinimum("files")).toEqual({ width: 200, height: 160 });
    expect(tabMinimum("tasks")).toEqual({ width: 200, height: 160 });
    for (const tab of SESSION_TABS.filter((t) => !["agent", "shell", "files", "tasks"].includes(t))) {
      expect(tabMinimum(tab), tab).toEqual({ width: 240, height: 160 });
    }
  });

  it("adds a three-level tree's minimums up along each split, with 1 px per divider, and takes the largest across", () => {
    // The agent; on the right Files over the shell beside Git. Shell | Git: 240 + 1 + 240 across, 160 down. Files
    // over them: the wider 481 across, 160 + 1 + 160 down. The whole: 280 + 1 + 481 across, the taller 321 down.
    const tree = layout(h("agent", v("files", h("shell", "git"))));
    const root = tree.root as Extract<PanelNode, { type: "split" }>;
    const column = root.children[1] as Extract<PanelNode, { type: "split" }>;
    expect(nodeMinimum(column.children[1]!)).toEqual({ width: 481, height: 160 });
    expect(nodeMinimum(column)).toEqual({ width: 481, height: 321 });
    expect(layoutMinimum(tree)).toEqual({ width: 762, height: 321 });
    expect(layoutMinimum(AGENT_ALONE)).toEqual({ width: 280, height: 200 });
  });

  it("stops a divider of a three-child split at its neighbour's minimum, without moving the others", () => {
    // The agent, Files and Git side by side in 1000 px and two dividers.
    const sizes = [0.5, 0.25, 0.25];
    const minimums = [280, 200, 240];
    // Between Files (200 at least) and Git (240): the agent keeps its half.
    expect(round(draggedShares(sizes, 1, 0, 1002, minimums))).toEqual([0.5, 0.2, 0.3]);
    expect(round(draggedShares(sizes, 1, 2000, 1002, minimums))).toEqual([0.5, 0.26, 0.24]);
    // Between the agent (280) and Files: Git keeps its quarter.
    expect(round(draggedShares(sizes, 0, 0, 1002, minimums))).toEqual([0.28, 0.47, 0.25]);
    expect(round(draggedShares(sizes, 0, 2000, 1002, minimums))).toEqual([0.55, 0.2, 0.25]);
    // In between, it goes where the pointer is, in pixels of the split's 1000 px of room.
    expect(round(draggedShares(sizes, 0, 400, 1002, minimums))).toEqual([0.4, 0.35, 0.25]);
    // Without a size yet, or with two neighbours too small for both minimums, it does not move.
    expect(draggedShares(sizes, 0, 600, 0, minimums)).toBeUndefined();
    expect(draggedShares(sizes, 1, 600, 600, minimums)).toBeUndefined();
  });

  it("moves a divider 5 % per arrow key, as far as the minimums let it, and not at all at a limit", () => {
    const sizes = [0.5, 0.25, 0.25];
    const minimums = [280, 200, 240];
    expect(round(steppedShares(sizes, 0, 1, 1002, minimums))).toEqual([0.55, 0.2, 0.25]);
    expect(round(steppedShares(sizes, 0, -1, 1002, minimums))).toEqual([0.45, 0.3, 0.25]);
    // Files is at 250 px: one step down to 200 is its minimum; one more does not move.
    const atLimit = steppedShares(sizes, 0, 1, 1002, minimums)!;
    expect(steppedShares(atLimit, 0, 1, 1002, minimums)).toBeUndefined();
    // Git has 10 px above its minimum: the step stops there.
    expect(round(steppedShares([0.5, 0.25, 0.25], 1, 1, 1002, minimums))).toEqual([0.5, 0.26, 0.24]);
    // Its range, as the leading child's share: from its minimum to the pair less the other's.
    expect(round(Object.values(dividerRange(sizes, 0, 1002, minimums)!))).toEqual([0.5, 0.28, 0.55]);
    expect(dividerRange(sizes, 0, 0, minimums)).toBeUndefined();
    // A key: an arrow is a step, Home and End its limits; a key that moves nothing gives nothing to write.
    expect(round(dividerKeyShares(sizes, 0, "forth", 1002, minimums))).toEqual([0.55, 0.2, 0.25]);
    expect(round(dividerKeyShares(sizes, 0, "back", 1002, minimums))).toEqual([0.45, 0.3, 0.25]);
    expect(round(dividerKeyShares(sizes, 0, "home", 1002, minimums))).toEqual([0.28, 0.47, 0.25]);
    expect(round(dividerKeyShares(sizes, 0, "end", 1002, minimums))).toEqual([0.55, 0.2, 0.25]);
    expect(dividerKeyShares(dividerKeyShares(sizes, 0, "end", 1002, minimums)!, 0, "end", 1002, minimums)).toBeUndefined();
    expect(dividerKeyShares(sizes, 0, "forth", 0, minimums)).toBeUndefined();
  });

  it("draws a panel at least at its minimum, the room coming from the others, and keeps the saved shares", () => {
    // Files saved at a tenth of 1000 px is drawn 200 wide.
    const tree = layout(h([0.9, 0.1], "agent", "files"));
    expect(drawn(panelPlacement(tree, { width: 1001, height: 600 }))).toEqual(["agent 800x600", "files 200x600"]);
    expect((tree.root as Extract<PanelNode, { type: "split" }>).sizes).toEqual([0.9, 0.1]);
    expect(round(shownShares([0.9, 0.1], [280, 200], 1001))).toEqual([0.8, 0.2]);
    // Unchanged when all fit, and when they cannot all fit.
    expect(shownShares([0.5, 0.5], [280, 200], 1001)).toEqual([0.5, 0.5]);
    expect(shownShares([0.9, 0.1], [280, 200], 400)).toEqual([0.9, 0.1]);
  });

  it("splits a panel only where both minimums fit, on the rectangle as drawn", () => {
    // The agent alone: Files on the right needs 280 + 1 + 200 across; the shell below 200 + 1 + 120 down.
    expect(canSplit(AGENT_ALONE, 1, "right", "files", { width: 481, height: 600 })).toBe(true);
    expect(canSplit(AGENT_ALONE, 1, "right", "files", { width: 480, height: 600 })).toBe(false);
    expect(canSplit(AGENT_ALONE, 1, "left", "files", { width: 481, height: 600 })).toBe(true);
    expect(canSplit(AGENT_ALONE, 1, "bottom", "shell", { width: 600, height: 321 })).toBe(true);
    expect(canSplit(AGENT_ALONE, 1, "top", "shell", { width: 600, height: 320 })).toBe(false);
    expect(canSplit(AGENT_ALONE, 1, "bottom", "shell", { width: 239, height: 600 })).toBe(false);
    expect(canSplit(AGENT_ALONE, 7, "right", "files", { width: 1000, height: 600 })).toBe(false);
    // Files saved at a tenth is drawn 200 wide: Tasks (200) fits under it, the shell (240) does not.
    const tree = layout(h([0.9, 0.1], "agent", "files"));
    const size = { width: 1001, height: 600 };
    expect(canSplit(tree, 2, "bottom", "tasks", size)).toBe(true);
    expect(canSplit(tree, 2, "bottom", "shell", size)).toBe(false);
    expect(canSplit(tree, 2, "right", "tasks", size)).toBe(false);
    expect(canSplit(tree, 1, "right", "tasks", size)).toBe(true);
    expect(canSplitFrame({ width: 200, height: 600 }, "files", "tasks", "top")).toBe(true);
    // Before the container is laid out, the size forbids nothing.
    expect(canSplit(tree, 2, "right", "tasks", null)).toBe(true);
    expect(canSplit(tree, 2, "right", "tasks", { width: 0, height: 0 })).toBe(true);
  });
});

describe("the whole side of the panels", () => {
  it("splits where the layout it leaves fits by its minimums, and never in compact mode", () => {
    // The agent (280 × 200) over Files (200 × 160): Git beside them needs 280 + 1 + 240 across and 361 down.
    const stacked = layout(v("agent", "files"));
    expect(canSplitRoot(stacked, "right", "git", { width: 521, height: 361 })).toBe(true);
    expect(canSplitRoot(stacked, "left", "git", { width: 520, height: 361 })).toBe(false);
    // Below them, 361 + 1 + 160 down.
    expect(canSplitRoot(stacked, "bottom", "git", { width: 280, height: 522 })).toBe(true);
    expect(canSplitRoot(stacked, "top", "git", { width: 280, height: 521 })).toBe(false);
    // A tab that leaves one of the panels makes room: Files beside the agent, in what both take stacked.
    expect(canSplitRoot(stacked, "right", "files", { width: 481, height: 361 })).toBe(true);
    // Compact now (360 for 361 down), although Files beside the agent would fit.
    expect(isCompact(stacked, { width: 481, height: 360 })).toBe(true);
    expect(canSplitRoot(stacked, "right", "files", { width: 481, height: 360 })).toBe(false);
    // Before the container is laid out, the size forbids nothing.
    expect(canSplitRoot(stacked, "right", "git", null)).toBe(true);
  });
});

describe("compact mode", () => {
  it("is on below the tree's minimum in either axis, never with one panel nor before the container is laid out", () => {
    expect(layoutMinimum(THREE)).toEqual({ width: 521, height: 281 });
    expect(isCompact(THREE, { width: 521, height: 281 })).toBe(false);
    expect(isCompact(THREE, { width: 520, height: 281 })).toBe(true);
    expect(isCompact(THREE, { width: 521, height: 280 })).toBe(true);
    expect(isCompact(AGENT_ALONE, { width: 100, height: 100 })).toBe(false);
    expect(isCompact(THREE, null)).toBe(false);
    expect(isCompact(THREE, { width: 0, height: 0 })).toBe(false);
  });

  it("draws the tree above the threshold, and below it only the focused panel, whole, without dividers", () => {
    const above = panelPlacement(THREE, { width: 1001, height: 601 });
    expect(above.compact).toBe(false);
    expect(drawn(above)).toEqual(["agent 500x601", "files 500x300", "shell 500x300"]);
    expect(above.splits.map((s) => [s.path.join("/"), s.open, s.dividers])).toEqual([
      ["", [true, true], true],
      ["1", [true, true], true],
    ]);
    expect(drawn(panelPlacement(THREE, { width: 521, height: 281 }))).toEqual(["agent 280x281", "files 240x160", "shell 240x120"]);

    const below = panelPlacement(THREE, { width: 520, height: 600 });
    expect(below.compact).toBe(true);
    expect(drawn(below)).toEqual(["(agent)", "files 520x600", "(shell)"]);
    expect(below.splits.map((s) => [s.path.join("/"), s.open, s.dividers])).toEqual([
      ["", [false, true], false],
      ["1", [true, false], false],
    ]);
    // The same leaves either way, so the views stay the same ones.
    expect(below.leaves.map((l) => l.leaf)).toEqual(above.leaves.map((l) => l.leaf));
    // Another focus is the one drawn.
    expect(drawn(panelPlacement({ ...THREE, focus: 1 }, { width: 900, height: 200 }))).toEqual(["agent 900x200", "(files)", "(shell)"]);
    // Nothing splits where the layout does not fit already.
    expect(canSplit(THREE, 2, "bottom", "tasks", { width: 520, height: 2000 })).toBe(false);
    expect(canSplit(THREE, 2, "bottom", "tasks", { width: 521, height: 2000 })).toBe(true);
  });
});
