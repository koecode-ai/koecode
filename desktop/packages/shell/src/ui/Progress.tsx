import type { ComponentPropsWithRef } from "react";
import { type Tint, classes, tintStyle } from "./types";
import "./Progress.css";

export interface ProgressProps extends Omit<ComponentPropsWithRef<"div">, "role" | "children"> {
  /** How much is done, out of `total`. Without it the bar is indeterminate. */
  value?: number | undefined;
  /** What `value` is out of; 1 by default. Zero or less gives an empty track. */
  total?: number;
  /** The colour of the fill; the accent by default. */
  tint?: Tint | undefined;
}

/**
 * A linear progress bar: the Mac's tinted `ProgressView(value:total:)` (apple/Shared/Views/Plans/PlanTabView.swift).
 * The fill is `value / total`, clamped to the track; without a value the bar is indeterminate, which it announces
 * by leaving out `aria-valuenow`. Its width is the caller's (`className` or `style`).
 *
 * `className`, the other attributes and `ref` go on the `role="progressbar"` `<div>`.
 */
export function Progress({ value, total = 1, tint, className, style, ...rest }: ProgressProps) {
  const max = Number.isFinite(total) && total > 0 ? total : 0;
  const determinate = value !== undefined && !Number.isNaN(value);
  const now = determinate ? Math.min(Math.max(value, 0), max) : undefined;
  const percent = now === undefined || max === 0 ? 0 : (now / max) * 100;
  return (
    <div
      {...rest}
      role="progressbar"
      className={classes("koe-ui-progress", className)}
      data-state={determinate ? "determinate" : "indeterminate"}
      aria-valuemin={determinate ? 0 : undefined}
      aria-valuemax={determinate ? max : undefined}
      aria-valuenow={now}
      style={tintStyle(tint, style)}
    >
      <span className="koe-ui-progress-fill" style={determinate ? { width: `${percent}%` } : undefined} />
    </div>
  );
}
