import { describe, expect, it } from "vitest";
import { chromeCollisions, menuPlacement } from "../../app/screens/standIns.ts";

const WINDOW = { width: 800, height: 500 };

describe("context menu stand-in placement", () => {
  it("opens at the point when it fits", () => {
    expect(menuPlacement({ x: 100, y: 120 }, { width: 140, height: 60 }, WINDOW)).toEqual({ x: 100, y: 120 });
  });

  it("flips to the left and up near the right and bottom edges, as a system menu does", () => {
    expect(menuPlacement({ x: 750, y: 480 }, { width: 140, height: 60 }, WINDOW)).toEqual({ x: 610, y: 420 });
  });

  it("stays inside the window when it fits on neither side", () => {
    expect(menuPlacement({ x: 100, y: 250 }, { width: 140, height: 480 }, WINDOW)).toEqual({ x: 100, y: 16 });
  });
});

describe("window controls check", () => {
  const close = { name: "close", x: 760, y: 10, width: 30, height: 30 };
  const collapse = { name: "collapse", x: 300, y: 12, width: 28, height: 28 };

  it("passes controls that are apart or only touch", () => {
    expect(chromeCollisions([close, collapse, { name: "maximize", x: 730, y: 10, width: 30, height: 30 }], WINDOW)).toEqual([]);
  });

  it("names two controls that overlap", () => {
    const problems = chromeCollisions([close, { ...collapse, x: 770 }], WINDOW);
    expect(problems).toHaveLength(1);
    expect(problems[0]).toMatch(/^close .* overlaps collapse/);
  });

  it("fails a control with no size or out of the window", () => {
    expect(chromeCollisions([{ ...close, width: 0 }], WINDOW)).toEqual(["close has no size"]);
    expect(chromeCollisions([{ ...close, x: 790 }], WINDOW)[0]).toMatch(/outside the 800×500 window/);
  });
});
