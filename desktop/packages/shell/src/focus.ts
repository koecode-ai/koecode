/*
 * Whether a view that just appeared may take the keyboard focus, as the Mac's terminal and chat field take it when a
 * session or a tab is shown. Never while a dialog or a popover is open, nor from a field the user is typing in;
 * from a terminal or the chat bar (the session's own input, as it changes) it may.
 */

import { createContext } from "react";

/** Independent of the border, which disappears in compact mode. */
export const PanelFocused = createContext(false);

/** The session's own inputs: the focus may move between them. */
const SESSION_INPUTS = ".koe-terminal, .koe-chat-bar";

export function mayTakeFocus(doc: Document): boolean {
  if (doc.querySelector('[aria-modal="true"], dialog[open], [role="dialog"]') !== null) return false;
  const active = doc.activeElement;
  if (active === null || active === doc.body || active === doc.documentElement) return true;
  if (active.closest(SESSION_INPUTS) !== null) return true;
  const typing =
    active instanceof HTMLInputElement || active instanceof HTMLTextAreaElement || active instanceof HTMLSelectElement || (active as HTMLElement).isContentEditable === true;
  return !typing;
}
