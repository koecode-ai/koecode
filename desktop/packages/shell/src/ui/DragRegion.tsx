import type { ComponentPropsWithRef } from "react";
import { classes } from "./types";

export interface DragRegionProps extends ComponentPropsWithRef<"div"> {}

/**
 * A zone that moves the window: the only way to mark one (the top strip over the content, the sidebar card's top
 * row, the welcome's top). It sets Tauri's `data-tauri-drag-region`, whose script starts the system's move on a
 * press and, on a double click, does what the system does on a title bar (maximize or restore).
 *
 * As in Tauri 2, only the element itself drags, not what is inside it: a button or a field in the zone keeps its
 * own clicks, and a child that is just a filler must be a `DragRegion` too (or let the press fall through to this one
 * with `pointer-events: none`).
 */
export function DragRegion({ className, ...rest }: DragRegionProps) {
  return <div {...rest} className={classes("koe-ui-drag-region", className)} data-tauri-drag-region="" />;
}
