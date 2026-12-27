import type { ComponentPropsWithRef } from "react";
import { classes } from "./types";
import "./Spinner.css";

export interface SpinnerProps extends Omit<ComponentPropsWithRef<"span">, "children"> {
  /**
   * What is in progress, in words: the spinner is then a `role="status"` with that name. Without it the spinner is
   * decorative (`aria-hidden`), for a caller that says it in text beside it.
   */
  label?: string | undefined;
}

/**
 * The shared activity spinner: the Mac's small indeterminate `NSProgressIndicator`, 12 × 12, in the chat's running
 * tools (apple/Shared/Views/Chat/ChatActivityIndicators.swift) and wherever something works without a measure. An
 * arc of `currentColor` that turns over a faint ring of the same colour; with reduced motion it stands still.
 *
 * `className`, the other attributes and `ref` go on the `<span>`.
 */
export function Spinner({ label, className, ...rest }: SpinnerProps) {
  return (
    <span
      {...rest}
      className={classes("koe-ui-spinner", className)}
      role={label === undefined ? undefined : "status"}
      aria-label={label}
      aria-hidden={label === undefined ? true : undefined}
    />
  );
}
