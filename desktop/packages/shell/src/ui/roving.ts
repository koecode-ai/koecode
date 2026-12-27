/*
 * What the tab lists of `ui/` (TabRail, TabStrip) and the context menus share and Base UI does not give: the keys
 * and point of a keyboard-opened context menu, and scrolling one tab into view inside its own scroller only. Base
 * UI's tabs move the focus with the arrow keys.
 */

/** The axis a tab list lays its tabs along. */
export type RovingAxis = "vertical" | "horizontal";

/** A point in client coordinates, where a context menu opens. */
export interface ContextMenuPoint {
  readonly x: number;
  readonly y: number;
}

/** Whether a key asks for the context menu from the keyboard: Shift+F10 or the ContextMenu key. */
export function isContextMenuKey(event: { key: string; shiftKey: boolean }): boolean {
  return event.key === "ContextMenu" || (event.key === "F10" && event.shiftKey);
}

/** Where a context menu opened from the keyboard appears: the element's bottom-left corner. */
export function contextMenuPointOf(element: Element): ContextMenuPoint {
  const rect = element.getBoundingClientRect();
  return { x: rect.left, y: rect.bottom };
}

/**
 * Scrolls `scroller` the least that shows all of `element` along one axis. Unlike `scrollIntoView` it never moves
 * the page or any other ancestor.
 */
export function revealInScroller(scroller: HTMLElement, element: Element, axis: RovingAxis): void {
  const outer = scroller.getBoundingClientRect();
  const inner = element.getBoundingClientRect();
  if (axis === "vertical") {
    if (inner.top < outer.top) scroller.scrollTop -= outer.top - inner.top;
    else if (inner.bottom > outer.bottom) scroller.scrollTop += Math.min(inner.bottom - outer.bottom, inner.top - outer.top);
  } else if (inner.left < outer.left) scroller.scrollLeft -= outer.left - inner.left;
  else if (inner.right > outer.right) scroller.scrollLeft += Math.min(inner.right - outer.right, inner.left - outer.left);
}
