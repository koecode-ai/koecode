/*
 * Koe, the pixel fox: the Mac's `KoePixelView` (apple/Shared/Views/KoePixelView.swift), drawn from the same 16-column
 * grid (`KoePixelArt`) and palette as the app icon and the website sprite. One row of headroom on top for the perked
 * ears; with `paws`, the front paws under the chin as in the icon (17 rows).
 *
 * Alive as on the Mac: when it appears it perks its ears up for a moment, as if it had been called, then blinks now and
 * then (sometimes twice) and flicks an ear. Still where the Mac keeps it still (`still`, the Mac's `.still()`), and
 * everywhere while the system asks for reduced motion (the Mac's `accessibilityReduceMotion`). With `wave` (the empty
 * home's), it greets waving a paw beside its cheek instead ({@link KOE_FOX_WAVE}), and again when the pointer comes over
 * it.
 *
 * Every art pixel is a whole number of screen pixels, as the Mac's `KoePixelView(fitting:)` makes it: at a fractional
 * scale of the screen (125 % or 150 % on Windows, GNOME's fractional scaling) a cell of 1 CSS px would otherwise come
 * out one or two screen pixels wide by turns.
 */
import { type ReactNode, useEffect, useState } from "react";
import { Icon } from "../icons/Icon";

/** The art's columns; its rows are 16, or 17 with the paws. */
export const KOE_FOX_COLUMNS = 16;

/** The art's rows: headroom + 15 head rows, plus the paws' bottom row when shown. */
export function koeFoxRows(paws: boolean): number {
  return paws ? 17 : 16;
}

/** The fox's colours by cell letter (the Mac's `KoePixelArt.palette`); "." is transparent. */
export const KOE_FOX_PALETTE: Readonly<Record<string, string>> = {
  O: "#F2873A",
  P: "#F7B98A",
  W: "#FFF3E6",
  K: "#2B1D14",
};

/**
 * The layers of the art and the row each one starts at, with the names of the Mac's `KoePixelArt`.
 * Rows are art rows 0...14 shifted down by one (row 0 is headroom).
 */
export const KOE_PIXEL_ART = {
  head: [
    ".OOPOOOOOOOOPOO.",
    ".OOOOOOOOOOOOOO.",
    ".OOOOOOOOOOOOOO.",
    ".OOOOOOOOOOOOOO.",
    ".OOOOOOOOOOOOOO.",
    "..OOOWWWWWWOOO..",
    "..OWWWWWWWWWWO..",
    "...WWWWKKWWWW...",
    "....WWWKKWWW....",
    ".....WWWWWW.....",
    ".......WW.......",
  ],
  headTop: 5,
  leftEar: [".O......", ".OO.....", ".OPO....", ".OPPO..."],
  leftEarFlicked: ["........", ".O......", ".OOO....", ".OPPO..."],
  rightEar: ["..............O.", ".............OO.", "............OPO.", "...........OPPO."],
  rightEarFlicked: ["................", "..............O.", "............OOO.", "...........OPPO."],
  earsPerked: [".O............O.", ".OO..........OO.", ".OPO........OPO.", ".OPPO......OPPO.", ".OPPO......OPPO."],
  earsTop: 1,
  // Art rows 14-15 of the icon: paws beside the chin, cream toes below.
  pawsRows: ["...OOO....OOO...", "...WWW....WWW..."],
  pawsTop: 15,
  eyesOpen: ["...KK......KK...", "...KK......KK..."],
  eyesShut: ["...KK......KK..."],
  eyesTop: 8,
} as const;

/**
 * The wave of the empty home's greeting: the paw on the viewer's right lifted beside the cheek and swung between two
 * frames, the paw it rests on gone from under the chin meanwhile. The swing reaches past the art's 16 columns, so a
 * fox that waves is drawn in a box `margin` columns wider on each side, the fox still in its middle. The Mac's
 * `KoePixelWave`.
 */
export const KOE_FOX_WAVE = {
  /** The columns a waving fox's box adds on each side. */
  margin: 6,
  /** The lifted paw in each frame: its rows, from the column and the row of its top-left cell (art columns and rows). */
  frames: [
    { top: 10, left: 15, rows: ["OOO", "WWW"] },
    { top: 7, left: 16, rows: ["OOO", "WWW"] },
  ],
  /** The columns of the paws' rows the lifted paw leaves empty. */
  restingPaw: [10, 13],
  /** The greeting's times, in seconds: it starts `delay` after the fox appears, so the screen shows first. */
  delay: 0.35,
  /** From the greeting's start, when the ears go up and when they come down. */
  earsUp: [0.05, 1.61],
  /** From the greeting's start, when the paw lifts and when it rests again, the ears down a little before. */
  waving: [0.21, 2.34],
  /** How long a frame of the swing lasts: the frames change every `swing` from the greeting's start. */
  swing: 0.32,
} as const;

/** A change of the fox's pose in its wave, `at` ms after the fox appears. */
interface KoeFoxWaveStep {
  readonly at: number;
  readonly change: Partial<KoeFoxPose>;
}

/**
 * The changes of pose of the wave's greeting, in their order ({@link KOE_FOX_WAVE}'s times), and when it ends, the paw
 * at rest again.
 */
function koeFoxWave(): { readonly steps: readonly KoeFoxWaveStep[]; readonly end: number } {
  const { delay, earsUp, waving, swing } = KOE_FOX_WAVE;
  const ms = (seconds: number) => Math.round((delay + seconds) * 1000);
  const steps: KoeFoxWaveStep[] = [
    { at: ms(earsUp[0]), change: { earsUp: true } },
    { at: ms(earsUp[1]), change: { earsUp: false } },
    { at: ms(waving[0]), change: { wave: Math.floor(waving[0] / swing) % 2 === 0 ? 0 : 1 } },
  ];
  for (let frame = Math.floor(waving[0] / swing) + 1; frame * swing < waving[1]; frame++) steps.push({ at: ms(frame * swing), change: { wave: frame % 2 === 0 ? 0 : 1 } });
  return { steps: steps.sort((a, b) => a.at - b.at), end: ms(waving[1]) };
}

/** A frame of {@link KOE_FOX_WAVE}'s swing. */
export type KoeFoxWaveFrame = 0 | 1;

/** What the fox is doing: the four states of the Mac's `KoePixelView`, and the home's wave. */
export interface KoeFoxPose {
  readonly eyesClosed: boolean;
  readonly earsUp: boolean;
  readonly leftEarFlick: boolean;
  readonly rightEarFlick: boolean;
  /** The frame of the wave the lifted paw is in; null when it does not wave. */
  readonly wave: KoeFoxWaveFrame | null;
}

/** At rest: eyes open, ears down. */
export const KOE_FOX_AT_REST: KoeFoxPose = { eyesClosed: false, earsUp: false, leftEarFlick: false, rightEarFlick: false, wave: null };

/** The fox's grid in `pose`, as the Mac's `KoePixelArt.compose` composes it. */
export function koeFoxGrid(paws: boolean, pose: KoeFoxPose = KOE_FOX_AT_REST): string[][] {
  const art = KOE_PIXEL_ART;
  const grid = Array.from({ length: koeFoxRows(paws) }, () => Array.from({ length: KOE_FOX_COLUMNS }, () => "."));
  // Draws a layer over the grid; "." cells are transparent.
  const stamp = (layer: readonly string[], top: number) => {
    layer.forEach((line, offset) => {
      const row = grid[top + offset];
      if (row === undefined) return;
      [...line].forEach((cell, column) => {
        if (cell !== "." && column < KOE_FOX_COLUMNS) row[column] = cell;
      });
    });
  };
  stamp(art.head, art.headTop);
  if (paws) {
    stamp(art.pawsRows, art.pawsTop);
    // The paw that waves is lifted from under the chin.
    if (pose.wave !== null) {
      const [from, to] = KOE_FOX_WAVE.restingPaw;
      art.pawsRows.forEach((_, offset) => grid[art.pawsTop + offset]?.fill(".", from, to));
    }
  }
  if (pose.earsUp) {
    stamp(art.earsPerked, art.earsTop - 1);
  } else {
    stamp(pose.leftEarFlick ? art.leftEarFlicked : art.leftEar, art.earsTop);
    stamp(pose.rightEarFlick ? art.rightEarFlicked : art.rightEar, art.earsTop);
  }
  if (pose.eyesClosed) stamp(art.eyesShut, art.eyesTop + 1);
  else stamp(art.eyesOpen, art.eyesTop);
  return grid;
}

/** The Mac's beats (`KoePixelView.liveLoop`), in seconds: a moment, or a range a random moment is taken from. */
export const KOE_FOX_BEATS = {
  /** The ears perked up when it appears. */
  greeting: 1.2,
  /** Until the first ear flick may come. */
  firstFlick: [2, 4],
  /** Awake between blinks. */
  idle: [2.5, 5],
  /** Eyes shut in a blink. */
  blink: 0.12,
  /** Between the two blinks of a double blink (one blink in four). */
  doubleBlinkGap: 0.15,
  /** An ear flicked. */
  flick: 0.15,
  /** Until the next ear flick may come. */
  nextFlick: [5, 9],
} as const;

/** The cells of the wave's lifted paw in `frame`, in art columns and rows (beyond the 16 columns). */
export function koeFoxWaveCells(frame: KoeFoxWaveFrame): { readonly column: number; readonly row: number; readonly cell: string }[] {
  const { top, left, rows } = KOE_FOX_WAVE.frames[frame];
  return rows.flatMap((line, offset) => [...line].map((cell, column) => ({ column: left + column, row: top + offset, cell })));
}

/**
 * Keeps the fox alive as the Mac's `liveLoop` does: the greeting, then idle beats, each change of pose given to
 * `show`. Returns the function that stops it. `random` (in [0, 1)) decides the beats, as the Mac's `Double.random`
 * and `Bool.random` do. With `wave`, the greeting is the home's: a moment later, ears up while a paw swings through
 * {@link KOE_FOX_WAVE}'s frames, in place of the Mac's ears up alone.
 */
export function startKoeFoxLife(show: (pose: KoeFoxPose) => void, random: () => number = Math.random, wave = false): () => void {
  const beats = KOE_FOX_BEATS;
  let pose = KOE_FOX_AT_REST;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let nextFlick = 0;
  const set = (change: Partial<KoeFoxPose>) => {
    pose = { ...pose, ...change };
    show(pose);
  };
  const after = (seconds: number, then: () => void) => {
    timer = setTimeout(then, seconds * 1000);
  };
  const between = ([low, high]: readonly [number, number]) => low + random() * (high - low);
  const coin = () => random() < 0.5;

  const blink = (then: () => void) => {
    set({ eyesClosed: true });
    after(beats.blink, () => {
      set({ eyesClosed: false });
      then();
    });
  };
  const idle = () => after(between(beats.idle), () => blink(afterBlink));
  // One blink in four is double: the Mac's `Bool.random(), Bool.random()`, the second coin only after heads.
  const afterBlink = () => (coin() && coin() ? after(beats.doubleBlinkGap, () => blink(maybeFlick)) : maybeFlick());
  const maybeFlick = () => {
    if (Date.now() < nextFlick) return idle();
    set(coin() ? { leftEarFlick: true } : { rightEarFlick: true });
    after(beats.flick, () => {
      set({ leftEarFlick: false, rightEarFlick: false });
      nextFlick = Date.now() + between(beats.nextFlick) * 1000;
      idle();
    });
  };

  const greeted = () => {
    set({ earsUp: false, wave: null });
    nextFlick = Date.now() + between(beats.firstFlick) * 1000;
    idle();
  };
  const waveFrom = (steps: readonly KoeFoxWaveStep[], end: number, now: number) => {
    const [step, ...rest] = steps;
    if (step === undefined) return after((end - now) / 1000, greeted);
    after((step.at - now) / 1000, () => {
      set(step.change);
      waveFrom(rest, end, step.at);
    });
  };
  if (wave) {
    const { steps, end } = koeFoxWave();
    waveFrom(steps, end, 0);
  } else {
    set({ earsUp: true });
    after(beats.greeting, greeted);
  }
  return () => clearTimeout(timer);
}

/**
 * The CSS size of one art pixel at `scale` CSS px on a screen of `ratio` screen pixels per CSS px: the whole screen
 * pixels that fit (at least one), as the Mac's `KoePixelView.pixel`.
 */
export function koeFoxCellSize(scale: number, ratio: number): number {
  // The epsilon keeps a product that should be whole (4 × 1.25) from flooring below it.
  return Math.max(1, Math.floor(scale * ratio + 1e-9)) / ratio;
}

/** The screen's pixels per CSS px (`devicePixelRatio`), following its changes (another screen, another zoom). */
function useDevicePixelRatio(): number {
  const [ratio, setRatio] = useState(() => window.devicePixelRatio || 1);
  useEffect(() => {
    if (typeof window.matchMedia !== "function") return;
    // A query on the present ratio changes when the ratio does; then it is asked again on the new one.
    let media: MediaQueryList | undefined;
    const watch = () => {
      media?.removeEventListener("change", watch);
      const current = window.devicePixelRatio || 1;
      setRatio(current);
      media = window.matchMedia(`(resolution: ${current}dppx)`);
      media.addEventListener("change", watch);
    };
    watch();
    return () => media?.removeEventListener("change", watch);
  }, []);
  return ratio;
}

/** The CSS size of one art pixel of the fox at `scale` on this screen ({@link koeFoxCellSize}). */
export function useKoeFoxCellSize(scale: number): number {
  return koeFoxCellSize(scale, useDevicePixelRatio());
}

/** The system's preference for reduced motion. */
const REDUCED_MOTION_QUERY = "(prefers-reduced-motion: reduce)";

/** Whether the system asks for reduced motion, following its changes. */
function useReducedMotion(): boolean {
  const query = () => (typeof window.matchMedia === "function" ? window.matchMedia(REDUCED_MOTION_QUERY) : undefined);
  const [reduced, setReduced] = useState(() => query()?.matches ?? false);
  useEffect(() => {
    const media = query();
    if (media === undefined) return;
    const changed = () => setReduced(media.matches);
    changed();
    media.addEventListener("change", changed);
    return () => media.removeEventListener("change", changed);
  }, []);
  return reduced;
}

/**
 * The fox's pose: its life's while `alive` (greeting with the wave with `wave`), at rest otherwise. A new `greeting`
 * starts its life again, greeting first.
 */
function useKoeFoxLife(alive: boolean, wave: boolean, greeting: number): KoeFoxPose {
  const [pose, setPose] = useState(KOE_FOX_AT_REST);
  useEffect(() => {
    if (!alive) return;
    setPose(KOE_FOX_AT_REST);
    const stop = startKoeFoxLife(setPose, Math.random, wave);
    return () => {
      stop();
      setPose(KOE_FOX_AT_REST);
    };
  }, [alive, wave, greeting]);
  return pose;
}

/**
 * The fox at about `scale` CSS px per art pixel, rounded to whole screen pixels so every pixel stays square, decorative: who it is goes in the text
 * beside it. Alive (see the file's note) unless `still`; `pose` draws that pose, still (the screenshot harness's
 * phases). With `wave` (and `paws`) it greets waving, in a box wide enough for the swing ({@link KOE_FOX_WAVE}), at
 * rest too, so that it does not move what is beside it; it greets again each time the pointer comes over it.
 */
export function KoeFox({
  scale = 1,
  paws = false,
  still = false,
  wave = false,
  pose,
  className,
}: {
  scale?: number;
  paws?: boolean;
  still?: boolean;
  wave?: boolean;
  pose?: KoeFoxPose;
  className?: string;
}): ReactNode {
  const reducedMotion = useReducedMotion();
  // Where the app keeps it still, whatever the system asks for.
  const kept = still || pose !== undefined;
  const alive = !reducedMotion && !kept;
  const waves = wave && paws;
  const [greeting, setGreeting] = useState(0);
  const live = useKoeFoxLife(alive, waves, greeting);
  const shown = pose ?? live;
  const cell = useKoeFoxCellSize(scale);
  const rows = koeFoxRows(paws);
  // The box's first column: the wave's margin to the left of the art's column 0.
  const left = waves ? -KOE_FOX_WAVE.margin : 0;
  const columns = KOE_FOX_COLUMNS - 2 * left;
  const cells: ReactNode[] = [];
  const draw = (cell: string, column: number, row: number) => {
    const fill = KOE_FOX_PALETTE[cell];
    if (fill !== undefined) cells.push(<rect key={`${row}-${column}`} x={column} y={row} width={1} height={1} fill={fill} />);
  };
  koeFoxGrid(paws, shown).forEach((line, row) => line.forEach((cell, column) => draw(cell, column, row)));
  if (paws && shown.wave !== null) for (const { cell, column, row } of koeFoxWaveCells(shown.wave)) draw(cell, column, row);
  return (
    <svg
      className={className === undefined ? "koe-fox" : `koe-fox ${className}`}
      width={columns * cell}
      height={rows * cell}
      viewBox={`${left} 0 ${columns} ${rows}`}
      shapeRendering="crispEdges"
      aria-hidden="true"
      focusable="false"
      data-paws={paws ? "true" : undefined}
      data-still={kept ? "true" : undefined}
      data-eyes={shown.eyesClosed ? "closed" : undefined}
      data-ears={shown.earsUp ? "up" : shown.leftEarFlick ? "left-flick" : shown.rightEarFlick ? "right-flick" : undefined}
      data-wave={shown.wave ?? undefined}
      onPointerEnter={waves && alive ? () => setGreeting((count) => count + 1) : undefined}
    >
      {cells}
    </svg>
  );
}

/**
 * Koe's footprint on a session (`Session.koe_footprint` `koe`): a paw print in Koe's orange (`pawprint.fill`, as on the Mac;
 * Android draws Material's `Pets`), named for assistive technology and the tooltip («La lleva Koe»). Worn among
 * its sidebar row's indicators, before the bell and the status dot, and after the session's name in its header. Koe's own messages keep the fox, which names who speaks.
 */
export function KoeFootprintMark({ label, className, size = 20 }: { label: string; className?: string; size?: number }): ReactNode {
  return (
    <span
      className={className === undefined ? "koe-footprint" : `koe-footprint ${className}`}
      role="img"
      aria-label={label}
      title={label}
      data-field="koe-footprint"
      style={{ color: KOE_FOX_PALETTE.O }}
    >
      <Icon name="pawprint.fill" size={size} />
    </span>
  );
}
