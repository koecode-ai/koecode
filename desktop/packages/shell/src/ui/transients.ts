/*
 * The open transient overlays (menus and popovers) and the rules they share that Base UI does not have:
 * - a press outside the top ones and outside their anchors asks them to close, from the top down to the first one
 *   that holds the press; the press itself is not swallowed, so it still reaches what it fell on;
 * - opening a dialog asks every one of them to close (`dismissTransients`);
 * - a dialog opened from one of their entries gives the focus back to what that overlay gives it back to
 *   (`dialogReturnTarget`), since the entry has left the document by the time the dialog closes.
 * Base UI only portals and places them; its own requests to close are ignored, so the caller keeps owning `open`.
 */
import { useLayoutEffect, useRef } from "react";

export interface TransientOptions {
  /** The overlay's panel: a press inside it is not an outside press. */
  readonly panel: () => HTMLElement | null;
  /** The element that opened it: a press on it is not an outside press either. */
  readonly anchor: () => Element | null;
  /** It is asked to close: a press outside it, or a dialog opening. The caller closes it. */
  readonly onDismiss: () => void;
  /** Where it gives the focus back when it closes: what had the focus before it opened. */
  readonly returnFocus: () => HTMLElement | null;
}

interface Entry {
  readonly options: { current: TransientOptions };
}

const stack: Entry[] = [];

/** The focused element, if it is not the body. */
function focusedElement(): HTMLElement | null {
  const active = document.activeElement;
  return active instanceof HTMLElement && active !== document.body ? active : null;
}

function holds(entry: Entry, node: Node | null): boolean {
  if (node === null) return false;
  return entry.options.current.panel()?.contains(node) ?? false;
}

function onPointerDown(event: PointerEvent): void {
  const target = event.target instanceof Node ? event.target : null;
  // Collected first: a dismissal may close an entry and change the stack.
  const toDismiss: Entry[] = [];
  for (let i = stack.length - 1; i >= 0; i--) {
    const entry = stack[i];
    if (entry === undefined || holds(entry, target)) break;
    const anchor = entry.options.current.anchor();
    if (anchor !== null && target !== null && anchor.contains(target)) break;
    toDismiss.push(entry);
  }
  for (const entry of toDismiss) entry.options.current.onDismiss();
}

/**
 * The element a dialog opening now should give the focus back to: the focused element, or, when it sits in a
 * menu or popover that the dialog is about to close, what that overlay gives the focus back to.
 */
export function dialogReturnTarget(): HTMLElement | null {
  let element = focusedElement();
  for (let guard = 0; element !== null && guard < stack.length; guard++) {
    const holder = stack.find((entry) => holds(entry, element));
    if (holder === undefined) break;
    element = holder.options.current.returnFocus();
  }
  return element;
}

/** Asks every open menu and popover to close: a dialog is opening. */
export function dismissTransients(): void {
  for (const entry of [...stack]) entry.options.current.onDismiss();
}

/** Registers a menu or popover while `open` is true. The options are read when needed, so they may change. */
export function useTransient(open: boolean, options: TransientOptions): void {
  const latest = useRef(options);
  useLayoutEffect(() => {
    latest.current = options;
  });
  useLayoutEffect(() => {
    if (!open) return;
    const entry: Entry = { options: latest };
    if (stack.length === 0) document.addEventListener("pointerdown", onPointerDown, true);
    stack.push(entry);
    return () => {
      const index = stack.indexOf(entry);
      if (index >= 0) stack.splice(index, 1);
      if (stack.length === 0) document.removeEventListener("pointerdown", onPointerDown, true);
    };
  }, [open]);
}
