/*
 * The geometry of what the harness draws in place of the system (the tooltip's stand-in) and of the check that
 * the window's own controls fit: plain functions with no imports, so the page (main.tsx) and the runner
 * (scripts/screenshots.ts) both use them and the tests read them without a browser.
 */

export interface Box {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

export interface Size {
  readonly width: number;
  readonly height: number;
}

/**
 * Where a menu of `size` opened at `point` goes inside `viewport`, as a system menu places itself: its top-left corner
 * at the point; to the left of the point when it would cross the right edge, above it when it would cross the bottom
 * one; never outside the window (`margin` from its edges), even when it is larger than the room on both sides.
 */
export function menuPlacement(point: { readonly x: number; readonly y: number }, size: Size, viewport: Size, margin = 4): { x: number; y: number } {
  const along = (at: number, length: number, room: number): number => {
    if (at + length <= room - margin) return at;
    if (at - length >= margin) return at - length;
    return Math.max(margin, room - margin - length);
  };
  return { x: along(point.x, size.width, viewport.width), y: along(point.y, size.height, viewport.height) };
}

/** A control of the window's bars, as the runner finds it on the page. */
export interface ChromeControl extends Box {
  /** What it is, for the message (`close`, `collapse`, `traffic lights`…). */
  readonly name: string;
}

/**
 * What is wrong with the window's controls at the size `viewport`: a control drawn with no size, one out of
 * the window, and two that overlap (by more than half a pixel, so neighbours that touch pass). Empty when they fit.
 */
export function chromeCollisions(controls: readonly ChromeControl[], viewport: Size): string[] {
  const problems: string[] = [];
  const at = (box: ChromeControl) => `${box.name} (${Math.round(box.x)},${Math.round(box.y)} ${Math.round(box.width)}×${Math.round(box.height)})`;
  for (const box of controls) {
    if (box.width <= 0 || box.height <= 0) problems.push(`${box.name} has no size`);
    else if (box.x < 0 || box.y < 0 || box.x + box.width > viewport.width || box.y + box.height > viewport.height) problems.push(`${at(box)} is outside the ${viewport.width}×${viewport.height} window`);
  }
  const SLACK = 0.5;
  for (let i = 0; i < controls.length; i++) {
    for (let j = i + 1; j < controls.length; j++) {
      const a = controls[i]!;
      const b = controls[j]!;
      const across = Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x);
      const down = Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y);
      if (across > SLACK && down > SLACK) problems.push(`${at(a)} overlaps ${at(b)}`);
    }
  }
  return problems;
}
