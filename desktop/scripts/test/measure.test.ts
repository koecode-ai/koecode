import { describe, expect, it } from "vitest";
import { type Measure, outOfRange, report } from "../measure.ts";

const control = (actual: number, expected: number[] = [28]): Measure => ({ kind: "control", element: "button «Save» at 10,10", axis: "height", actual, expected });

describe("measuring pass", () => {
  it("accepts a size within 1 px of a token and rejects one further off", () => {
    expect(outOfRange([control(28), control(27), control(28.9)])).toEqual([]);
    expect(outOfRange([control(30.08), control(26.5)]).map((m) => m.actual)).toEqual([30.08, 26.5]);
  });

  it("accepts any of the expected sizes of a native control", () => {
    expect(outOfRange([control(22, [22, 28, 32]), control(32, [22, 28, 32])])).toEqual([]);
    expect(outOfRange([control(24, [22, 28, 32])])).toHaveLength(1);
  });

  it("wants neighbouring edges on one line: half a pixel at most", () => {
    const align = (actual: number): Measure => ({ kind: "align", element: "div.koe-files-tabbar at 566,0", axis: "bottom", actual, expected: [36] });
    expect(outOfRange([align(36.4)])).toEqual([]);
    expect(outOfRange([align(37)])).toHaveLength(1);
  });

  it("wants rows of one kind one height and their symbols centred on their text within 1 px", () => {
    const row = (kind: "row" | "baseline", actual: number, expected: number): Measure => ({ kind, element: "div.koe-ui-list-row «main.go» at 289,88", axis: kind === "row" ? "height" : "centre", actual, expected: [expected] });
    expect(outOfRange([row("row", 24.4, 24), row("baseline", 100, 99.2)])).toEqual([]);
    expect(outOfRange([row("row", 26, 24), row("baseline", 96.3, 100)])).toHaveLength(2);
  });

  it("wants the symbols of a list in one column: half a pixel at most", () => {
    const column = (actual: number): Measure => ({ kind: "column", element: "div.koe-ui-list-row «go.mod» at 289,64", axis: "centre", actual, expected: [12] });
    expect(outOfRange([column(12.4)])).toEqual([]);
    expect(outOfRange([column(13)])).toHaveLength(1);
  });

  it("wants no text cut through and no stray horizontal scroll bar", () => {
    const cut = (kind: "clip" | "scroll", actual: number): Measure => ({ kind, element: "span.koe-inbox-engine «sam-workstation» at 143,224", axis: "overflow", actual, expected: [0] });
    expect(outOfRange([cut("clip", 0.5), cut("scroll", 1)])).toEqual([]);
    expect(outOfRange([cut("clip", 12.83), cut("scroll", 61)])).toHaveLength(2);
  });

  it("wants no text under something floating over it", () => {
    const cover = (actual: number): Measure => ({ kind: "cover", element: "span.koe-chat-time «10:16 AM» at 706,7 under div.koe-agent-bar at 746,4", axis: "overlap", actual, expected: [0] });
    expect(outOfRange([cover(0.5)])).toEqual([]);
    expect(outOfRange([cover(4)])).toHaveLength(1);
    expect(report([{ screen: "session-split", theme: "dark", measures: [cover(4)] }])).toBe(
      "session-split (dark): cover overlap 4 not 0: span.koe-chat-time «10:16 AM» at 706,7 under div.koe-agent-bar at 746,4",
    );
  });

  it("reports each measure off the tokens under its screen and theme", () => {
    const text = report([
      { screen: "git", theme: "light", measures: [control(28), control(30.083)] },
      { screen: "files", theme: "dark", measures: [{ kind: "header", element: "div.koe-files-tabbar at 566,0", axis: "height", actual: 38, expected: [36] }] },
    ]);
    expect(text).toBe("git (light): control height 30.08 not 28: button «Save» at 10,10\nfiles (dark): header height 38 not 36: div.koe-files-tabbar at 566,0");
  });
});
