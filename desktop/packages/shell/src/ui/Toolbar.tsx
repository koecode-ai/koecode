import type { ComponentPropsWithRef, ReactNode } from "react";
import { classes } from "./types";
import "./Toolbar.css";

export interface ToolbarProps extends ComponentPropsWithRef<"div"> {
  /** The controls grouped at the leading edge. */
  start?: ReactNode;
  /** The controls grouped at the trailing edge. */
  end?: ReactNode;
  /** A separator on the bottom edge, drawn inside the 36 px; on unless said. */
  divider?: boolean | undefined;
}

const present = (node: ReactNode) => node !== undefined && node !== null && node !== false;

/**
 * A bar of controls over a panel's content (apple/Shared/GitDiff/Views/GitDiffSplitView.swift): 36 px high
 * with 12 px sides, the same height as a `PanelHeader`. `start` groups at the leading edge, `end` at the trailing
 * one, and `children` take the space between them. A `ToolbarSeparator` divides groups.
 *
 * `className`, the other attributes (a `role="toolbar"` among them) and `ref` go on the root `<div>`.
 */
export function Toolbar({ start, end, divider = true, className, children, ...rest }: ToolbarProps) {
  return (
    <div {...rest} className={classes("koe-ui-toolbar", className)} data-divider={divider ? undefined : "false"}>
      {present(start) ? <div className="koe-ui-toolbar-start">{start}</div> : null}
      <div className="koe-ui-toolbar-middle">{children}</div>
      {present(end) ? <div className="koe-ui-toolbar-end">{end}</div> : null}
    </div>
  );
}

export type ToolbarSeparatorProps = Omit<ComponentPropsWithRef<"span">, "children">;

/** A vertical divider between groups of controls in a `Toolbar` (or a `StatusBar`). */
export function ToolbarSeparator({ className, ...rest }: ToolbarSeparatorProps) {
  return <span role="separator" aria-orientation="vertical" {...rest} className={classes("koe-ui-toolbar-separator", className)} />;
}
