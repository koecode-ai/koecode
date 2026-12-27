import { act, cleanup, fireEvent, render } from "@testing-library/react";
import type { ReactElement } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  KOE_FOX_AT_REST,
  KOE_FOX_PALETTE,
  KOE_FOX_WAVE,
  KoeFox,
  type KoeFoxPose,
  koeFoxCellSize,
  koeFoxGrid,
  koeFoxWaveCells,
  startKoeFoxLife,
} from "../src/ui/KoeFox";
import { KoeAppTile } from "../src/ui/KoeAppTile";

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

// The Mac's `KoePixelArt.compose(eyesClosed: false, earsUp: false, leftEarFlick: false, rightEarFlick: false, paws: true)`.
const AT_REST_WITH_PAWS = [
  "................",
  ".O............O.",
  ".OO..........OO.",
  ".OPO........OPO.",
  ".OPPO......OPPO.",
  ".OOPOOOOOOOOPOO.",
  ".OOOOOOOOOOOOOO.",
  ".OOOOOOOOOOOOOO.",
  ".OOKKOOOOOOKKOO.",
  ".OOKKOOOOOOKKOO.",
  "..OOOWWWWWWOOO..",
  "..OWWWWWWWWWWO..",
  "...WWWWKKWWWW...",
  "....WWWKKWWW....",
  ".....WWWWWW.....",
  "...OOO.WW.OOO...",
  "...WWW....WWW...",
];

const rowsOf = (pose: Partial<KoeFoxPose>, paws = true) => koeFoxGrid(paws, { ...KOE_FOX_AT_REST, ...pose }).map((row) => row.join(""));
/** `rows` with row `index` replaced by `line`. */
const withRows = (rows: readonly string[], changes: Record<number, string>) => rows.map((row, index) => changes[index] ?? row);

describe("KoeFox: its phases", () => {
  it("at rest is the Mac's grid: 16 columns, 17 rows with the paws, 16 without", () => {
    expect(rowsOf({})).toEqual(AT_REST_WITH_PAWS);
    expect(rowsOf({}, false)).toEqual([...AT_REST_WITH_PAWS.slice(0, 15), ".......WW......."]);
  });

  it("blinks: the eyes one row lower and one row high", () => {
    expect(rowsOf({ eyesClosed: true })).toEqual(withRows(AT_REST_WITH_PAWS, { 8: ".OOOOOOOOOOOOOO." }));
  });

  it("perks its ears up: one row higher and one longer, into the headroom", () => {
    expect(rowsOf({ earsUp: true })).toEqual(
      withRows(AT_REST_WITH_PAWS, { 0: ".O............O.", 1: ".OO..........OO.", 2: ".OPO........OPO.", 3: ".OPPO......OPPO.", 4: ".OPPO......OPPO." }),
    );
  });

  it("flicks one ear at a time: its tip folded down", () => {
    expect(rowsOf({ leftEarFlick: true })).toEqual(withRows(AT_REST_WITH_PAWS, { 1: "..............O.", 2: ".O...........OO.", 3: ".OOO........OPO." }));
    expect(rowsOf({ rightEarFlick: true })).toEqual(withRows(AT_REST_WITH_PAWS, { 1: ".O..............", 2: ".OO...........O.", 3: ".OPO........OOO." }));
  });

  it("draws one square per coloured cell in the Mac's palette, decorative", () => {
    const { container } = render(<KoeFox paws scale={2} />);
    const svg = container.querySelector("svg.koe-fox")!;
    expect(svg.getAttribute("aria-hidden")).toBe("true");
    expect(svg.getAttribute("viewBox")).toBe("0 0 16 17");
    expect([svg.getAttribute("width"), svg.getAttribute("height")]).toEqual(["32", "34"]);
    // At rest: the tests run with reduced motion (reducedMotion.setup.ts).
    expect(drawn(svg)).toEqual(AT_REST_WITH_PAWS);
    const coloured = AT_REST_WITH_PAWS.join("").replaceAll(".", "").length;
    const rects = [...svg.querySelectorAll("rect")];
    expect(rects).toHaveLength(coloured);
    expect(new Set(rects.map((rect) => rect.getAttribute("fill")))).toEqual(new Set(Object.values(KOE_FOX_PALETTE)));
  });

  it("draws a given pose, still", () => {
    vi.useFakeTimers();
    const { container } = render(<KoeFox paws pose={{ ...KOE_FOX_AT_REST, eyesClosed: true }} />);
    const svg = container.querySelector<SVGSVGElement>("svg.koe-fox")!;
    act(() => void vi.advanceTimersByTime(30_000));
    expect(svg.dataset["eyes"]).toBe("closed");
    expect(svg.dataset["still"]).toBe("true");
    expect(drawn(svg)).toEqual(rowsOf({ eyesClosed: true }));
  });
});

/** The rows an svg of the fox draws, from its squares. */
function drawn(svg: Element): string[] {
  const rows = Number(svg.getAttribute("viewBox")!.split(" ")[3]);
  const grid = Array.from({ length: rows }, () => Array.from({ length: 16 }, () => "."));
  const letter = Object.fromEntries(Object.entries(KOE_FOX_PALETTE).map(([cell, fill]) => [fill, cell]));
  for (const rect of svg.querySelectorAll("rect")) grid[Number(rect.getAttribute("y"))]![Number(rect.getAttribute("x"))] = letter[rect.getAttribute("fill")!]!;
  return grid.map((row) => row.join(""));
}

/** What a pose looks like in the timeline: the beats it is in. */
function named(pose: KoeFoxPose): string {
  const parts = [pose.earsUp && "ears up", pose.eyesClosed && "eyes closed", pose.leftEarFlick && "left flick", pose.rightEarFlick && "right flick", pose.wave !== null && `wave ${"ab"[pose.wave]}`].filter(Boolean);
  return parts.length === 0 ? "rest" : parts.join(", ");
}

/** Runs the fox's life for `seconds` with `randoms` as its dice (then 0.99), and gives each pose with its time in ms. */
function life(randoms: number[], seconds: number, wave = false): { timeline: [number, string][]; stop: () => void } {
  vi.useFakeTimers();
  const start = Date.now();
  const timeline: [number, string][] = [];
  const dice = [...randoms];
  const stop = startKoeFoxLife(
    (pose) => timeline.push([Date.now() - start, named(pose)]),
    () => dice.shift() ?? 0.99,
    wave,
  );
  vi.advanceTimersByTime(seconds * 1000);
  return { timeline, stop };
}

describe("KoeFox: its life, the Mac's liveLoop", () => {
  it("greets with its ears up for 1.2 s, then blinks for 0.12 s after 2.5 to 5 s awake", () => {
    // Dice: the first flick's wait (4 s, the longest), the idle wait (2.5 s, the shortest), one blink (tails); no
    // flick yet (2.62 s after the greeting), then the next idle wait (0.99: 4.975 s).
    const { timeline } = life([1, 0, 0.9], 8.8);
    expect(timeline).toEqual([
      [0, "ears up"],
      [1200, "rest"],
      [3700, "eyes closed"],
      [3820, "rest"],
      [3820 + 4975, "eyes closed"],
    ]);
  });

  it("blinks twice one time in four: two heads, then a second blink 0.15 s after the first", () => {
    const { timeline } = life([1, 0, 0.1, 0.1], 4.5);
    expect(timeline).toEqual([
      [0, "ears up"],
      [1200, "rest"],
      [3700, "eyes closed"],
      [3820, "rest"],
      [3970, "eyes closed"],
      [4090, "rest"],
    ]);
  });

  it("after a blink, once its time has come (2 to 4 s after the greeting, then every 5 to 9 s), flicks an ear for 0.15 s", () => {
    // Dice: the first flick's wait (2 s), the idle wait (2.5 s), one blink, the left ear; the next flick's wait (5 s),
    // the idle wait (2.5 s), one blink: no flick yet (only 2.62 s since the last); idle 2.5 s, one blink, the right
    // ear (5.24 s since the last).
    const { timeline } = life([0, 0, 0.9, 0.2, 0, 0, 0.9, 0, 0.9, 0.7], 13);
    expect(timeline).toEqual([
      [0, "ears up"],
      [1200, "rest"],
      [3700, "eyes closed"],
      [3820, "rest"],
      [3820, "left flick"],
      [3970, "rest"],
      [6470, "eyes closed"],
      [6590, "rest"],
      [9090, "eyes closed"],
      [9210, "rest"],
      [9210, "right flick"],
      [9360, "rest"],
    ]);
  });

  it("stops when told to", () => {
    const { timeline, stop } = life([1, 0, 0.9], 1);
    stop();
    vi.advanceTimersByTime(60_000);
    expect(timeline).toEqual([[0, "ears up"]]);
  });
});

describe("KoeFox: the empty home's wave", () => {
  it("lifts the paw on the viewer's right from under the chin while it waves", () => {
    expect(rowsOf({ earsUp: true, wave: 0 })).toEqual(withRows(rowsOf({ earsUp: true }), { 15: "...OOO.WW.......", 16: "...WWW.........." }));
    // Without paws there is no paw to lift.
    expect(rowsOf({ wave: 1 }, false)).toEqual(rowsOf({}, false));
  });

  it("swings the paw beside the cheek between two frames, past the art's 16 columns", () => {
    expect(koeFoxWaveCells(0)).toEqual([
      { column: 15, row: 10, cell: "O" },
      { column: 16, row: 10, cell: "O" },
      { column: 17, row: 10, cell: "O" },
      { column: 15, row: 11, cell: "W" },
      { column: 16, row: 11, cell: "W" },
      { column: 17, row: 11, cell: "W" },
    ]);
    expect(koeFoxWaveCells(1).map(({ column, row }) => [column, row])).toEqual([
      [16, 7],
      [17, 7],
      [18, 7],
      [16, 8],
      [17, 8],
      [18, 8],
    ]);
  });

  it("is drawn in a box 6 columns wider on each side, at rest too, so the fox stays in its middle", () => {
    const rest = render(<KoeFox paws wave scale={2} />).container.querySelector("svg.koe-fox")!;
    expect(rest.getAttribute("viewBox")).toBe(`-${KOE_FOX_WAVE.margin} 0 28 17`);
    expect([rest.getAttribute("width"), rest.getAttribute("height")]).toEqual(["56", "34"]);
    expect(drawn(rest)).toEqual(AT_REST_WITH_PAWS);
    cleanup();
    const waving = render(<KoeFox paws wave pose={{ ...KOE_FOX_AT_REST, earsUp: true, wave: 1 }} />).container.querySelector<SVGSVGElement>("svg.koe-fox")!;
    expect(waving.dataset["wave"]).toBe("1");
    const lifted = [...waving.querySelectorAll("rect")].filter((rect) => Number(rect.getAttribute("x")) >= 16).map((rect) => [Number(rect.getAttribute("x")), Number(rect.getAttribute("y"))]);
    expect(lifted).toEqual(koeFoxWaveCells(1).map(({ column, row }) => [column, row]));
    // Without `wave` the box is the art's, as everywhere else.
    cleanup();
    expect(render(<KoeFox paws />).container.querySelector("svg.koe-fox")!.getAttribute("viewBox")).toBe("0 0 16 17");
  });

  it("greets a moment after it appears: ears up, then the paw swings in frames of 0.32 s, ears down before it rests; then lives as the Mac's", () => {
    const { timeline } = life([1, 0, 0.9], 6, true);
    expect(timeline).toEqual([
      [400, "ears up"],
      [560, "ears up, wave a"],
      [670, "ears up, wave b"],
      [990, "ears up, wave a"],
      [1310, "ears up, wave b"],
      [1630, "ears up, wave a"],
      [1950, "ears up, wave b"],
      [1960, "wave b"],
      [2270, "wave a"],
      [2590, "wave b"],
      [2690, "rest"],
      [5190, "eyes closed"],
      [5310, "rest"],
    ]);
  });
});

/** A system whose reduced-motion preference is `reduced`, which `change(…)` changes as the system would. */
function reducedMotion(reduced: boolean): { change(reduced: boolean): void; queries: string[] } {
  const listeners = new Set<() => void>();
  const queries: string[] = [];
  const media = {
    matches: reduced,
    addEventListener: (_: string, listener: () => void) => void listeners.add(listener),
    removeEventListener: (_: string, listener: () => void) => void listeners.delete(listener),
  };
  vi.stubGlobal("matchMedia", (query: string) => (queries.push(query), media));
  return {
    queries,
    change(next) {
      media.matches = next;
      act(() => [...listeners].forEach((listener) => listener()));
    },
  };
}

describe("KoeFox: alive, still and reduced motion", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.spyOn(Math, "random").mockReturnValue(0);
  });

  const fox = (element: ReactElement) => render(element).container.querySelector<SVGSVGElement>("svg.koe-fox")!;
  const advance = (ms: number) => act(() => void vi.advanceTimersByTime(ms));

  it("waving, greets again from the start when the pointer comes over it; a fox that does not wave does not", () => {
    reducedMotion(false);
    const svg = fox(<KoeFox paws wave />);
    advance(3000);
    expect([svg.dataset["ears"], svg.dataset["wave"]]).toEqual([undefined, undefined]);
    fireEvent.pointerEnter(svg);
    advance(300);
    expect(svg.dataset["ears"]).toBeUndefined();
    advance(300);
    expect([svg.dataset["ears"], svg.dataset["wave"]]).toEqual(["up", "0"]);
    cleanup();
    const plain = fox(<KoeFox paws />);
    advance(1300);
    expect(plain.dataset["ears"]).toBeUndefined();
    fireEvent.pointerEnter(plain);
    advance(100);
    expect(plain.dataset["ears"]).toBeUndefined();
  });

  it("is alive by default: ears up when it appears, then blinks", () => {
    reducedMotion(false);
    const svg = fox(<KoeFox paws />);
    expect(svg.dataset["still"]).toBeUndefined();
    expect(drawn(svg)).toEqual(rowsOf({ earsUp: true }));
    advance(1200);
    expect(drawn(svg)).toEqual(AT_REST_WITH_PAWS);
    advance(2500);
    expect(svg.dataset["eyes"]).toBe("closed");
    expect(drawn(svg)).toEqual(rowsOf({ eyesClosed: true }));
  });

  it("stays at rest when the system asks for reduced motion, as the Mac's accessibilityReduceMotion", () => {
    const system = reducedMotion(true);
    const svg = fox(<KoeFox paws />);
    expect(system.queries).toContain("(prefers-reduced-motion: reduce)");
    // Not kept still by the app: the system's preference stops it.
    expect(svg.dataset["still"]).toBeUndefined();
    for (let second = 0; second < 30; second++) {
      advance(100);
      expect(drawn(svg)).toEqual(AT_REST_WITH_PAWS);
      advance(900);
    }
  });

  it("follows the preference: stops at rest when it is asked for, and comes alive again when it is lifted", () => {
    const system = reducedMotion(false);
    const svg = fox(<KoeFox paws />);
    advance(3700);
    expect(svg.dataset["eyes"]).toBe("closed");
    system.change(true);
    expect(drawn(svg)).toEqual(AT_REST_WITH_PAWS);
    advance(30_000);
    expect(drawn(svg)).toEqual(AT_REST_WITH_PAWS);
    system.change(false);
    expect(svg.dataset["ears"]).toBe("up");
  });

  it("is still where the Mac keeps it still (`.still()`)", () => {
    reducedMotion(false);
    const svg = fox(<KoeFox still />);
    expect(svg.dataset["still"]).toBe("true");
    advance(30_000);
    expect(drawn(svg)).toEqual(rowsOf({}, false));
  });
});

/**
 * A screen of `ratio` screen pixels per CSS px (`devicePixelRatio`) whose `change(…)` moves the window to another, as
 * the system does: the `(resolution: …dppx)` query on the old ratio stops matching.
 */
function screenOf(ratio: number): { change(next: number): void; watched(): string[] } {
  const listeners = new Map<string, Set<() => void>>();
  vi.stubGlobal("devicePixelRatio", ratio);
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: false,
    addEventListener: (_: string, listener: () => void) => void listeners.set(query, (listeners.get(query) ?? new Set()).add(listener)),
    removeEventListener: (_: string, listener: () => void) => void listeners.get(query)?.delete(listener),
  }));
  return {
    change(next) {
      const before = [...(listeners.get(`(resolution: ${ratio}dppx)`) ?? [])];
      ratio = next;
      vi.stubGlobal("devicePixelRatio", next);
      act(() => before.forEach((listener) => listener()));
    },
    watched: () => [...listeners].filter(([query, set]) => query.startsWith("(resolution") && set.size > 0).map(([query]) => query),
  };
}

/** The screen pixels one art pixel of `svg` takes at `ratio`. */
const screenPixels = (svg: Element, ratio: number) => (Number(svg.getAttribute("width")) / 16) * ratio;

describe("KoeFox: whole screen pixels, as the Mac's KoePixelView(fitting:)", () => {
  // The screens here answer no reduced motion: the welcome's fox lives, on fake timers.
  beforeEach(() => void vi.useFakeTimers());

  it("rounds an art pixel down to the whole screen pixels that fit, at least one", () => {
    const cases: [scale: number, ratio: number, screen: number][] = [
      [1, 1, 1],
      [1, 1.25, 1],
      [1, 1.5, 1],
      [1, 1.75, 1],
      [1, 2, 2],
      [4, 1.25, 5],
      [4, 1.5, 6],
      [6, 1.25, 7],
      [6, 1.5, 9],
      [6, 1.1, 6],
      [1, 0.5, 1],
    ];
    for (const [scale, ratio, screen] of cases) expect([scale, ratio, koeFoxCellSize(scale, ratio) * ratio]).toEqual([scale, ratio, screen]);
  });

  it("draws every art pixel the same whole number of screen pixels at 125 % and 150 %", () => {
    for (const ratio of [1.25, 1.5]) {
      screenOf(ratio);
      for (const scale of [1, 4, 6]) {
        const svg = render(<KoeFox paws still scale={scale} />).container.querySelector("svg.koe-fox")!;
        const pixels = screenPixels(svg, ratio);
        expect([ratio, scale, Math.abs(pixels - Math.round(pixels)) < 1e-9, pixels >= 1]).toEqual([ratio, scale, true, true]);
        expect(Number(svg.getAttribute("height")) * ratio).toBeCloseTo(17 * pixels, 9);
        cleanup();
      }
    }
  });

  it("follows the screen's ratio when the window moves to another screen", () => {
    const screen = screenOf(1.5);
    const svg = render(<KoeFox paws still />).container.querySelector("svg.koe-fox")!;
    expect(screenPixels(svg, 1.5)).toBeCloseTo(1, 9);
    expect(screen.watched()).toEqual(["(resolution: 1.5dppx)"]);
    screen.change(2);
    expect(screenPixels(svg, 2)).toBeCloseTo(2, 9);
    expect(screen.watched()).toEqual(["(resolution: 2dppx)"]);
  });

  it("keeps the welcome's paws two art pixels inside the icon's top edge at any ratio", () => {
    for (const ratio of [1, 1.25, 1.5, 1.1]) {
      screenOf(ratio);
      const tile = render(<KoeAppTile />).container;
      const fox = tile.querySelector("svg.koe-fox")!;
      const art = Number(fox.getAttribute("width")) / 16;
      expect([ratio, parseFloat(tile.querySelector<HTMLImageElement>("img")!.style.marginTop)]).toEqual([ratio, expect.closeTo(15 * art, 3)]);
      cleanup();
    }
  });
});
