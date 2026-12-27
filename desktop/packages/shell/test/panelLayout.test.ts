/*
 * The common table of panel layout cases (../assets/panel-layout/cases.json, read where it is, never copied) against
 * the desktop's model (src/panelLayout.ts): each row is a layout, an operation and what it gives. The Apple apps' test
 * (apple/macOSTests/PanelLayoutCasesTests.swift) reads the same table, so the two models cannot drift apart. Numbers are
 * compared with the README's tolerance, JSON objects with their keys in any order and arrays in order.
 */
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { SESSION_TABS, type SessionTabId } from "../src/feature";
import {
  AGENT_ALONE,
  type PanelDirection,
  type PanelEdge,
  type PanelLayout,
  type PanelRect,
  closeLeaf,
  decodePanelLayout,
  encodePanelLayout,
  focusLeaf,
  joinTab,
  moveFocus,
  normalizePanels,
  panelDropTarget,
  panelFrames,
  panelLayoutFromJSON,
  panelLeaves,
  panelRootEdge,
  placeWebPage,
  readPanelLayout,
  resizeSplit,
  resolvePanels,
  showTab,
  splitRoot,
  splitTab,
} from "../src/panelLayout";

const FOLDER = resolve(import.meta.dirname, "../../../..", "assets/panel-layout");

/** How many rows of each operation the table has, the same as the Apple apps' test: removing a row fails here, and
 * adding one is a change every app's test takes in the same commit. */
const COUNTS: Record<string, number> = {
  normalize: 14,
  decode: 7,
  show: 5,
  split: 10,
  join: 5,
  close: 6,
  focus: 11,
  resolve: 6,
  placeWebPage: 9,
  resize: 10,
  frames: 5,
  target: 12,
  splitRoot: 18,
  rootEdge: 17,
};

/** The README's tolerance for numbers. */
const TOLERANCE = 1e-9;

type Row = Record<string, unknown>;

/** The table as it is on disk. */
function table(): Row[] {
  const json = JSON.parse(readFileSync(resolve(FOLDER, "cases.json"), "utf8")) as { cases: Row[] };
  return json.cases;
}

/** `op`'s rows, as many as the table must have. */
function rows(op: string): Row[] {
  const found = table().filter((row) => row["op"] === op);
  expect(found.length, op).toBe(COUNTS[op]);
  return found;
}

function label(row: Row): string {
  return `${String(row["op"])}: ${String(row["name"])}`;
}

/** A row's layout, deeply frozen: an operation that changes the layout it is given throws. */
function layoutOf(value: unknown, row: Row): PanelLayout {
  const layout = panelLayoutFromJSON(value);
  if (layout === undefined) throw new Error(`${label(row)}: the layout does not read`);
  return deepFreeze(layout);
}

function deepFreeze<T>(value: T): T {
  if (typeof value === "object" && value !== null) {
    for (const inner of Object.values(value)) deepFreeze(inner);
    Object.freeze(value);
  }
  return value;
}

/** The layout as the JSON value its saved form is. */
function json(layout: PanelLayout): unknown {
  return JSON.parse(encodePanelLayout(layout));
}

function rect(value: unknown): PanelRect {
  return value as PanelRect;
}

/** Two JSON values alike: objects with the same keys in any order, arrays in the same order, numbers within the
 * tolerance. Undefined when they are; else where they differ. */
function difference(actual: unknown, expected: unknown, path = ""): string | undefined {
  if (typeof expected === "number") {
    return typeof actual === "number" && Math.abs(actual - expected) <= TOLERANCE ? undefined : `${path}: ${String(actual)} instead of ${expected}`;
  }
  if (Array.isArray(expected)) {
    if (!Array.isArray(actual)) return `${path}: ${JSON.stringify(actual)} instead of an array`;
    if (actual.length !== expected.length) return `${path}: ${actual.length} items instead of ${expected.length}`;
    for (const [index, item] of expected.entries()) {
      const found = difference(actual[index], item, `${path}[${index}]`);
      if (found !== undefined) return found;
    }
    return undefined;
  }
  if (typeof expected === "object" && expected !== null) {
    if (typeof actual !== "object" || actual === null || Array.isArray(actual)) return `${path}: ${JSON.stringify(actual)} instead of an object`;
    const actualKeys = Object.keys(actual).sort();
    const expectedKeys = Object.keys(expected).sort();
    if (actualKeys.join() !== expectedKeys.join()) return `${path}: keys ${actualKeys.join()} instead of ${expectedKeys.join()}`;
    for (const key of expectedKeys) {
      const found = difference((actual as Row)[key], (expected as Row)[key], `${path}.${key}`);
      if (found !== undefined) return found;
    }
    return undefined;
  }
  return actual === expected ? undefined : `${path}: ${JSON.stringify(actual)} instead of ${JSON.stringify(expected)}`;
}

function expectSame(actual: unknown, expected: unknown, message: string): void {
  const found = difference(actual, expected);
  expect(found, `${message}: ${found ?? ""}\n  got      ${JSON.stringify(actual)}\n  expected ${JSON.stringify(expected)}`).toBeUndefined();
}

/** Runs `op`'s rows: the row's layout through `apply`, compared with its expected layout; the layout given stays as
 * it was (it is frozen, and its JSON is the same after). */
function check(op: string, apply: (layout: PanelLayout, row: Row) => PanelLayout): void {
  for (const row of rows(op)) {
    const layout = layoutOf(row["layout"], row);
    const before = json(layout);
    const result = apply(layout, row);
    expectSame(json(layout), before, `${label(row)}: the layout given changed`);
    expectSame(json(result), row["expected"], label(row));
  }
}

describe("the panel layout table", () => {
  it("has every row it had, each operation known and each name once", () => {
    const all = table();
    const counts: Record<string, number> = {};
    for (const row of all) counts[String(row["op"])] = (counts[String(row["op"])] ?? 0) + 1;
    expect(counts).toEqual(COUNTS);
    const names = all.map(label);
    expect(new Set(names).size, "a row named twice").toBe(names.length);
  });

  it("every layout of the table reads and writes back as the same JSON", () => {
    for (const row of table()) {
      for (const key of ["layout", "expected"]) {
        const value = row[key];
        if (typeof value !== "object" || value === null || !("version" in value)) continue;
        expectSame(json(layoutOf(value, row)), value, `${label(row)} ${key}`);
      }
    }
  });

  it("every result is normalized, and so is every layout an operation starts from", () => {
    for (const row of table()) {
      const expected = row["expected"];
      if (typeof expected === "object" && expected !== null && "version" in expected) {
        expectSame(json(normalizePanels(layoutOf(expected, row))), expected, `${label(row)} expected`);
      }
      if (row["op"] !== "normalize" && row["layout"] !== undefined) {
        expectSame(json(normalizePanels(layoutOf(row["layout"], row))), row["layout"], `${label(row)} layout`);
      }
    }
  });

  it("its tabs are the desktop's", () => {
    const schema = JSON.parse(readFileSync(resolve(FOLDER, "schema.json"), "utf8")) as { $defs: { tab: { enum: string[] } } };
    expect(new Set(schema.$defs.tab.enum)).toEqual(new Set(SESSION_TABS));
  });

  it("the default layout is the agent alone, in leaf 1, with the focus on it", () => {
    expect(AGENT_ALONE).toEqual({ version: 1, root: { type: "leaf", id: 1, tabs: ["agent"], active: "agent" }, focus: 1 });
    expect(readPanelLayout(undefined)).toBe(AGENT_ALONE);
  });
});

describe("the panel layout's operations", () => {
  it("normalize", () => {
    check("normalize", (layout) => normalizePanels(layout));
  });

  it("decode: version 1 only, normalized; what does not read gives the agent alone", () => {
    for (const row of rows("decode")) {
      const text = row["json"];
      if (typeof text !== "string") throw new Error(`${label(row)}: no json`);
      const decoded = decodePanelLayout(text);
      if (row["expected"] === null) {
        expect(decoded, label(row)).toBeUndefined();
        expect(readPanelLayout(text), label(row)).toBe(AGENT_ALONE);
      } else {
        if (decoded === undefined) throw new Error(`${label(row)}: it does not read`);
        expectSame(json(decoded), row["expected"], label(row));
        expectSame(json(readPanelLayout(text)), row["expected"], label(row));
      }
    }
  });

  it("show", () => {
    check("show", (layout, row) => showTab(layout, row["tab"] as SessionTabId));
  });

  it("split", () => {
    check("split", (layout, row) => splitTab(layout, row["tab"] as SessionTabId, row["leaf"] as number, row["edge"] as PanelEdge));
  });

  it("splitRoot", () => {
    check("splitRoot", (layout, row) => splitRoot(layout, row["tab"] as SessionTabId, row["edge"] as PanelEdge));
  });

  it("join", () => {
    check("join", (layout, row) => joinTab(layout, row["tab"] as SessionTabId, row["leaf"] as number));
  });

  it("close", () => {
    check("close", (layout, row) => closeLeaf(layout, row["leaf"] as number));
  });

  it("focus, by leaf and by direction", () => {
    check("focus", (layout, row) =>
      row["direction"] === undefined ? focusLeaf(layout, row["leaf"] as number) : moveFocus(layout, row["direction"] as PanelDirection),
    );
  });

  it("resolve, leaving the saved layout as it was", () => {
    check("resolve", (layout, row) => resolvePanels(layout, new Set(row["hidden"] as SessionTabId[])));
  });

  it("placeWebPage", () => {
    check("placeWebPage", (layout, row) => placeWebPage(layout, row["presentation"] as string | null));
  });

  it("resize, on the split that holds the panels drawn", () => {
    check("resize", (layout, row) =>
      resizeSplit(layout, row["path"] as number[], row["sizes"] as number[], new Set(row["hidden"] as SessionTabId[])),
    );
  });
});

describe("the panel layout's geometry", () => {
  it("frames", () => {
    for (const row of rows("frames")) {
      const layout = layoutOf(row["layout"], row);
      const container = rect(row["container"]);
      const frames = panelFrames(layout, container);
      expectSame(frames, row["expected"], label(row));
      expect(
        frames.map((frame) => frame.leaf),
        `${label(row)}: reading order`,
      ).toEqual(panelLeaves(layout).map((leaf) => leaf.id));
      const area = frames.reduce((sum, frame) => sum + frame.width * frame.height, 0);
      expect(Math.abs(area - container.width * container.height), `${label(row)}: the leaves cover the container`).toBeLessThanOrEqual(TOLERANCE);
      for (const [index, a] of frames.entries()) {
        expect(
          a.x >= container.x && a.y >= container.y && a.x + a.width <= container.x + container.width && a.y + a.height <= container.y + container.height,
          `${label(row)}: leaf ${a.leaf} outside`,
        ).toBe(true);
        for (const b of frames.slice(index + 1)) {
          const width = Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x);
          const height = Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y);
          expect(width <= 0 || height <= 0, `${label(row)}: leaves ${a.leaf} and ${b.leaf} overlap`).toBe(true);
        }
      }
    }
  });

  it("target", () => {
    for (const row of rows("target")) {
      const layout = layoutOf(row["layout"], row);
      const target = panelDropTarget(layout, row["point"] as { x: number; y: number }, rect(row["container"]));
      expectSame(target ?? null, row["expected"], label(row));
    }
  });

  it("rootEdge", () => {
    for (const row of rows("rootEdge")) {
      const layout = layoutOf(row["layout"], row);
      const edge = panelRootEdge(layout, row["point"] as { x: number; y: number }, rect(row["container"]));
      expectSame(edge ?? null, row["expected"], label(row));
    }
  });
});
