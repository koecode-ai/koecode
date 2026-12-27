import type { ComponentPropsWithRef, ReactNode } from "react";
import { classes } from "./types";
import "./StatusBar.css";

/** `regular` is the session status bar (28 px); `compact` the project bar (26 px, 11 px text). */
export type StatusBarSize = "regular" | "compact";

export interface StatusBarProps extends ComponentPropsWithRef<"div"> {
  size?: StatusBarSize | undefined;
  /** The items at the leading edge. */
  start?: ReactNode;
  /** The items at the trailing edge. */
  end?: ReactNode;
}

const present = (node: ReactNode) => node !== undefined && node !== null && node !== false;

/**
 * A bar along the bottom of a window or panel: the session status bar (apple/Shared/Views/SharedStatusBarView.swift),
 * 28 px with 12 × 6 padding on the control background at 50 %, in footnote-size secondary text; or, compact, the
 * project bar (apple/Shared/Processes/ProjectBarView.swift), 26 px with 11 px text. A separator runs along its
 * top edge. `start` groups at the leading edge, `end` at the trailing one, `children` in between.
 *
 * `className`, the other attributes and `ref` go on the root `<div>`.
 */
export function StatusBar({ size = "regular", start, end, className, children, ...rest }: StatusBarProps) {
  return (
    <div {...rest} className={classes("koe-ui-status-bar", className)} data-size={size}>
      {present(start) ? <div className="koe-ui-status-bar-start">{start}</div> : null}
      <div className="koe-ui-status-bar-middle">{children}</div>
      {present(end) ? <div className="koe-ui-status-bar-end">{end}</div> : null}
    </div>
  );
}
