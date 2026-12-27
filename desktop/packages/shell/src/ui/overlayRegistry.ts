/*
 * The overlays open now (dialogs, menus, popovers) and the part of the window each one covers. A native view drawn
 * over the web content (the Web tab's page webview) paints above every overlay, so its owner asks whether one would
 * fall on it (`overlaysCover`) and hides it while one does, following the changes (`subscribeOverlays`).
 * A dialog covers the whole window (its backdrop); a menu or a popover covers its panel's rectangle, read each time
 * it is asked, so a panel that Base UI places after it opens is seen where it ends up. The shell knows nothing of
 * who listens.
 */
import { useCallback, useLayoutEffect, useRef } from "react";

/** A rectangle over the window, in logical pixels from its top left. */
export interface OverlayBounds {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

/** What an open overlay covers: the whole window, or the rectangle the function gives (none while it has none). */
export type OverlayArea = "window" | (() => OverlayBounds | null);

/** An open overlay in the registry. */
export interface OverlayHandle {
  /** Its rectangle may have changed (it was placed, it moved, it changed size): the listeners are told. */
  moved(): void;
  /** It closed: it leaves the registry and the listeners are told. */
  close(): void;
}

const openOverlays = new Set<{ readonly area: OverlayArea }>();
const listeners = new Set<() => void>();

function changed(): void {
  for (const listener of [...listeners]) listener();
}

function overlap(a: OverlayBounds, b: OverlayBounds): boolean {
  if (a.width <= 0 || a.height <= 0 || b.width <= 0 || b.height <= 0) return false;
  return a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;
}

/** Whether an open overlay falls on `bounds`: any dialog, or a menu or popover whose rectangle overlaps them. */
export function overlaysCover(bounds: OverlayBounds): boolean {
  for (const entry of openOverlays) {
    if (entry.area === "window") return true;
    const area = entry.area();
    if (area !== null && overlap(area, bounds)) return true;
  }
  return false;
}

/** Whether a dialog (an overlay covering the whole window) is open now. */
export function overlayWindowOpen(): boolean {
  for (const entry of openOverlays) if (entry.area === "window") return true;
  return false;
}

/** `listener` runs whenever an overlay opens, closes or moves. Returns what stops it. */
export function subscribeOverlays(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/** Adds an open overlay covering `area`, until its handle's `close`. */
export function registerOverlay(area: OverlayArea): OverlayHandle {
  const entry = { area };
  openOverlays.add(entry);
  changed();
  let closed = false;
  return {
    moved: () => {
      if (!closed) changed();
    },
    close: () => {
      if (closed) return;
      closed = true;
      openOverlays.delete(entry);
      changed();
    },
  };
}

function boundsOf(element: Element): OverlayBounds {
  const rect = element.getBoundingClientRect();
  return { x: rect.left, y: rect.top, width: rect.width, height: rect.height };
}

/**
 * Registers a menu's or a popover's panel while `open` is true. The returned callback is given the panel (from its
 * ref callback, as Base UI's portal may add it a commit later): its rectangle is followed as its positioner places
 * it, it changes size or the window does.
 */
export function useOverlayPanel(open: boolean): (node: HTMLElement | null) => void {
  const state = useRef<{ node: HTMLElement | null; handle: OverlayHandle | null; stop: (() => void) | null }>({
    node: null,
    handle: null,
    stop: null,
  });

  const follow = useCallback(() => {
    const s = state.current;
    s.stop?.();
    s.stop = null;
    const node = s.node;
    if (node === null || s.handle === null) return;
    const moved = () => s.handle?.moved();
    const mutations = typeof MutationObserver === "function" ? new MutationObserver(moved) : null;
    const options = { attributes: true, attributeFilter: ["style", "class"] };
    mutations?.observe(node, options);
    if (node.parentElement !== null) mutations?.observe(node.parentElement, options);
    const sizes = typeof ResizeObserver === "function" ? new ResizeObserver(moved) : null;
    sizes?.observe(node);
    window.addEventListener("resize", moved);
    s.stop = () => {
      mutations?.disconnect();
      sizes?.disconnect();
      window.removeEventListener("resize", moved);
    };
  }, []);

  useLayoutEffect(() => {
    if (!open) return undefined;
    const s = state.current;
    s.handle = registerOverlay(() => (s.node?.isConnected ? boundsOf(s.node) : null));
    follow();
    return () => {
      s.stop?.();
      s.stop = null;
      s.handle?.close();
      s.handle = null;
    };
  }, [open, follow]);

  return useCallback(
    (node: HTMLElement | null) => {
      const s = state.current;
      if (s.node === node) return;
      s.node = node;
      follow();
      s.handle?.moved();
    },
    [follow],
  );
}

/** Registers a dialog while `open` is true: it covers the whole window. */
export function useOverlayWindow(open: boolean): void {
  useLayoutEffect(() => {
    if (!open) return undefined;
    const handle = registerOverlay("window");
    return () => handle.close();
  }, [open]);
}
