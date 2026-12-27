import { Fragment, type KeyboardEvent as ReactKeyboardEvent, type MouseEvent as ReactMouseEvent, type ReactNode, useEffect, useRef, useState } from "react";
import { type PlacedSplit, dividerKeyShares, dividerRange, draggedShares } from "../panelMinimums";

/** A key that moves a divider: back (left or up), forth (right or down), and its two limits (Home and End). */
export type SeparatorKey = "back" | "forth" | "home" | "end";

export interface SeparatorProps {
  /** `vertical`: a vertical bar between a left and a right side; `horizontal`: a bar between top and bottom. */
  readonly orientation: "vertical" | "horizontal";
  readonly value: number;
  /** Its limits, for assistive technology and, without `onMove`, for its own clamp. None when it cannot move. */
  readonly min?: number;
  readonly max?: number;
  /** How much an arrow key moves it (without `onMove`). */
  readonly step?: number;
  /** What it divides, for assistive technology (already translated). */
  readonly label: string;
  /** Its value as read aloud (already translated), when the number alone does not say it. */
  readonly valueText?: string;
  /** The value for a pointer at `position` (client x for a vertical bar, client y for a horizontal one). */
  valueAt?(position: number): number;
  /** Each new value, while it is dragged too. */
  onChange?(value: number): void;
  /** The value it was left at: when the pointer lets it go, and after each key. */
  onCommit?(value: number): void;
  /**
   * Whoever owns it moves it instead, by its own rule: each pointer position while it is dragged (`drag`), the
   * release (`release`) and each key (`key`). The separator then neither clamps nor reports values.
   */
  readonly onMove?: {
    drag(position: number): void;
    release(): void;
    key(key: SeparatorKey): void;
  };
}

/**
 * A divider that can be moved by dragging it or, focused, with the arrow keys (Home and End: its limits). It only
 * reports the new value, or, with `onMove`, the pointer and the keys: whoever owns the value keeps it.
 */
export function Separator({ orientation, value, min, max, step = 0, label, valueText, valueAt, onChange, onCommit, onMove }: SeparatorProps) {
  const drag = useRef<{ stop: () => void } | null>(null);
  const latest = useRef({ valueAt, onChange, onCommit, onMove });
  latest.current = { valueAt, onChange, onCommit, onMove };

  useEffect(() => () => drag.current?.stop(), []);

  const clamp = (next: number): number => Math.min(max ?? next, Math.max(min ?? next, next));

  const onMouseDown = (event: ReactMouseEvent): void => {
    if (event.button !== 0) return;
    event.preventDefault();
    drag.current?.stop();
    let moved: number | undefined;
    const move = (e: MouseEvent): void => {
      const position = orientation === "vertical" ? e.clientX : e.clientY;
      const { onMove: owner, valueAt: at, onChange: change } = latest.current;
      if (owner !== undefined) {
        owner.drag(position);
        return;
      }
      if (at === undefined) return;
      moved = clamp(at(position));
      change?.(moved);
    };
    const release = (): void => {
      stop();
      const owner = latest.current.onMove;
      if (owner !== undefined) owner.release();
      else if (moved !== undefined) latest.current.onCommit?.(moved);
    };
    const stop = (): void => {
      window.removeEventListener("mousemove", move);
      window.removeEventListener("mouseup", release);
      drag.current = null;
    };
    window.addEventListener("mousemove", move);
    window.addEventListener("mouseup", release);
    drag.current = { stop };
  };

  const onKeyDown = (event: ReactKeyboardEvent): void => {
    const back = orientation === "vertical" ? "ArrowLeft" : "ArrowUp";
    const forth = orientation === "vertical" ? "ArrowRight" : "ArrowDown";
    const key: SeparatorKey | undefined =
      event.key === back ? "back" : event.key === forth ? "forth" : event.key === "Home" ? "home" : event.key === "End" ? "end" : undefined;
    if (key === undefined) return;
    event.preventDefault();
    if (onMove !== undefined) {
      onMove.key(key);
      return;
    }
    const next = clamp(key === "back" ? value - step : key === "forth" ? value + step : key === "home" ? (min ?? value) : (max ?? value));
    onChange?.(next);
    onCommit?.(next);
  };

  return (
    <div
      className="koe-separator"
      role="separator"
      tabIndex={0}
      aria-orientation={orientation}
      aria-label={label}
      aria-valuenow={Math.round(value * 100) / 100}
      aria-valuemin={min}
      aria-valuemax={max}
      aria-valuetext={valueText}
      onMouseDown={onMouseDown}
      onKeyDown={onKeyDown}
    />
  );
}

export interface SplitPanesProps {
  /** The split as it is drawn (`panelPlacement`): its axis, its shares, its length and its children's minimums in
   * pixels, which children are drawn and whether its dividers are. */
  readonly split: PlacedSplit;
  /** The name of the divider after child `index`, for assistive technology (already translated). */
  dividerLabel(index: number): string;
  /** A divider's value as read aloud, from the share in percent of the child before it (already translated). */
  dividerValue(percent: number): string;
  /** The shares a divider was left at: once, when it is let go, and after each key. */
  onSizes(sizes: number[]): void;
  readonly children: readonly ReactNode[];
}

/**
 * Children side by side or stacked, with a movable divider between each two (the Mac's `PanelTreeView` dividers). How
 * a divider moves is `panelMinimums`'s rule, in pixels: only its two neighbours change and neither goes below its
 * minimum (`draggedShares`, `steppedShares` 5 % per arrow key). While a divider is dragged only the view follows it;
 * the shares are reported once, when it is let go, and once per key. A child not drawn (the others than the focused
 * one in compact mode) stays mounted, hidden, so its view keeps its state.
 */
export function SplitPanes({ split, dividerLabel, dividerValue, onSizes, children }: SplitPanesProps) {
  const container = useRef<HTMLDivElement | null>(null);
  // The shares while a divider is dragged, until it is let go.
  const [draft, setDraft] = useState<readonly number[] | null>(null);
  const shown = draft !== null && draft.length === children.length ? draft : split.shares;
  const horizontal = split.axis === "horizontal";

  /** A drag of the divider after child `index`, from the shares drawn when it started. */
  const dragging = useRef<{ index: number; from: readonly number[]; to: number[] | null } | null>(null);
  const moveTo = (index: number, position: number): void => {
    const rect = container.current?.getBoundingClientRect();
    if (rect === undefined) return;
    if (dragging.current?.index !== index) dragging.current = { index, from: shown, to: null };
    const [start, length] = horizontal ? [rect.left, rect.width] : [rect.top, rect.height];
    const next = draggedShares(dragging.current.from, index, position - start, length, split.minimums);
    if (next === undefined) return;
    dragging.current.to = next;
    setDraft(next);
  };
  const release = (): void => {
    const done = dragging.current?.to;
    dragging.current = null;
    setDraft(null);
    if (done !== null && done !== undefined) onSizes(done);
  };
  const press = (index: number, key: SeparatorKey): void => {
    const next = dividerKeyShares(shown, index, key, split.length, split.minimums);
    if (next !== undefined) onSizes(next);
  };

  // The drawn children share the room by their shares among themselves: a child alone (compact mode) takes it whole,
  // as flex gives only that fraction of the room to grow factors that add up to less than 1.
  const openShares = shown.reduce((sum, share, index) => ((split.open[index] ?? true) ? sum + share : sum), 0);

  return (
    <div ref={container} className="koe-split" data-axis={split.axis}>
      {children.map((child, index) => {
        const open = split.open[index] ?? true;
        const grow = open && openShares > 0 ? (shown[index] ?? 0) / openShares : 0;
        const range = split.dividers && index < children.length - 1 ? dividerRange(shown, index, split.length, split.minimums) : undefined;
        const percent = Math.round((shown[index] ?? 0) * 100);
        return (
          <Fragment key={index}>
            <div className="koe-split-pane" hidden={!open} style={{ flexGrow: grow, flexBasis: 0 }}>
              {child}
            </div>
            {split.dividers && index < children.length - 1 && (
              <Separator
                orientation={horizontal ? "vertical" : "horizontal"}
                value={percent}
                {...(range === undefined ? {} : { min: Math.round(range.min * 100), max: Math.round(range.max * 100) })}
                label={dividerLabel(index)}
                valueText={dividerValue(percent)}
                onMove={{ drag: (position) => moveTo(index, position), release, key: (key) => press(index, key) }}
              />
            )}
          </Fragment>
        );
      })}
    </div>
  );
}
