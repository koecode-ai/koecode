import type { CSSProperties, ComponentPropsWithRef } from "react";
import { type SystemColor, type Tint, classes, tintStyle } from "./types";
import "./StatusDot.css";

/** What a dot says: running (green), stopped (grey at half opacity) or waiting for the user (orange). */
export type StatusDotState = "running" | "stopped" | "attention";

/** The system colour of each state; `stopped` is also drawn at half opacity. */
export const STATUS_DOT_COLORS: Readonly<Record<StatusDotState, SystemColor>> = {
  running: "green",
  stopped: "gray",
  attention: "orange",
};

export interface StatusDotProps extends Omit<ComponentPropsWithRef<"span">, "children"> {
  /** The state it shows; `stopped` by default. */
  state?: StatusDotState | undefined;
  /** A colour of its own, such as a session's status colour; it wins over `state`. */
  tint?: Tint | undefined;
  /** The diameter in px; the token's 8 unless said (the tab strip uses 7, the dirty dot 6). */
  size?: number | undefined;
  /** What assistive technology reads. Without it the dot is decorative and hidden from it. */
  label?: string | undefined;
}

/**
 * A small status circle: the session row's dot (apple/Shared/Views/SessionRowView.swift), filled with the
 * state's colour, or the caller's tint.
 *
 * `className`, the other attributes and `ref` go on the `<span>`.
 */
export function StatusDot({ state = "stopped", tint, size, label, className, style, ...rest }: StatusDotProps) {
  const sized: CSSProperties | undefined = size === undefined ? style : { ...style, ["--koe-ui-dot-size" as string]: `${size}px` };
  return (
    <span
      {...rest}
      className={classes("koe-ui-status-dot", className)}
      data-state={tint ? undefined : state}
      role={label ? "img" : undefined}
      aria-label={label || undefined}
      aria-hidden={label ? undefined : true}
      style={tintStyle(tint ?? STATUS_DOT_COLORS[state], sized)}
    />
  );
}
