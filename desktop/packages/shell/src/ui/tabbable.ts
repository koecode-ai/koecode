/*
 * The Tab order inside a container (a dialog, a popover): which elements Tab stops at, and the trap that keeps
 * Tab and Shift+Tab inside it.
 */

const TABBABLE = [
  "a[href]",
  "area[href]",
  "button:not(:disabled)",
  "input:not(:disabled):not([type='hidden'])",
  "select:not(:disabled)",
  "textarea:not(:disabled)",
  "iframe",
  "audio[controls]",
  "video[controls]",
  "summary",
  "[contenteditable]:not([contenteditable='false'])",
  "[tabindex]",
].join(",");

/** The elements of a container the Tab key stops at, in document order. */
export function tabbablesIn(container: Element): HTMLElement[] {
  return Array.from(container.querySelectorAll<HTMLElement>(TABBABLE)).filter(
    (element) => element.tabIndex >= 0 && element.closest("[hidden], [inert], fieldset:disabled") === null,
  );
}

/**
 * Keeps Tab and Shift+Tab inside a container: the focus moves to the next or previous tabbable element and wraps
 * at the ends. With nothing tabbable, the container itself keeps the focus.
 */
export function trapTab(event: Pick<KeyboardEvent, "shiftKey" | "preventDefault">, container: HTMLElement): void {
  event.preventDefault();
  const tabbables = tabbablesIn(container);
  if (tabbables.length === 0) {
    container.focus({ preventScroll: true });
    return;
  }
  const active = document.activeElement;
  const index = active instanceof HTMLElement ? tabbables.indexOf(active) : -1;
  const last = tabbables.length - 1;
  let next: number;
  if (index < 0) next = event.shiftKey ? last : 0;
  else if (event.shiftKey) next = index === 0 ? last : index - 1;
  else next = index === last ? 0 : index + 1;
  tabbables[next]?.focus();
}
