/*
 * The Window menu's actions (the Mac's, apple/macOS/macOS.swift): next and previous session in the sidebar's order,
 * the next session that needs the user in «Lo que te espera»'s order, and close the session shown. The menu and the
 * window's own keyboard listener both run them, so the shortcuts work with the focus anywhere, the terminal included.
 */
import { type DesktopOs, type ClientState, type SessionRef, SessionOrder, type ManualOrder, sameRef, sessionRef, waitingSessions } from "@koe/state";
import { StateValue, type ReadonlyState } from "@koe/koewire-client";
import { type Navigation, inSettings } from "./navigation";
import { overlayWindowOpen } from "./ui/overlayRegistry";

/** One of the Window menu's actions. */
export type WindowAction = "next_session" | "previous_session" | "next_session_needing_you" | "close_session";

export const WINDOW_ACTIONS: readonly WindowAction[] = ["next_session", "previous_session", "next_session_needing_you", "close_session"];

/** A key as the shortcut tables say it: `KeyboardEvent.key` (lower case for letters and named keys: `arrowleft`) and
 * its modifiers; Alt only where it says so (the panels' shortcuts). */
export interface Shortcut {
  readonly key: string;
  readonly ctrl: boolean;
  readonly meta: boolean;
  readonly shift: boolean;
  readonly alt?: boolean;
}

/** The arrows as a shortcut writes them. */
const ARROWS: Readonly<Record<string, string>> = { arrowleft: "←", arrowright: "→", arrowup: "↑", arrowdown: "↓" };

/**
 * The shortcuts of the Window menu. On macOS, the Mac's (⌃Tab, ⌃⇧Tab, ⌘⇧A, ⌃Q). On Linux and Windows, Ctrl variants
 * that clash neither with Quit (Ctrl+Q), nor with the terminal's copy and paste (Ctrl+Shift+C/V), nor with editing.
 */
export function windowShortcut(action: WindowAction, os: DesktopOs): { readonly accelerator: string; readonly shortcut: Shortcut } {
  const mac = os === "macos";
  switch (action) {
    case "next_session":
      return { accelerator: "Ctrl+Tab", shortcut: { key: "tab", ctrl: true, meta: false, shift: false } };
    case "previous_session":
      return { accelerator: "Ctrl+Shift+Tab", shortcut: { key: "tab", ctrl: true, meta: false, shift: true } };
    case "next_session_needing_you":
      return mac
        ? { accelerator: "Cmd+Shift+A", shortcut: { key: "a", ctrl: false, meta: true, shift: true } }
        : { accelerator: "Ctrl+Shift+A", shortcut: { key: "a", ctrl: true, meta: false, shift: true } };
    case "close_session":
      return mac
        ? { accelerator: "Ctrl+Q", shortcut: { key: "q", ctrl: true, meta: false, shift: false } }
        : { accelerator: "Ctrl+Shift+W", shortcut: { key: "w", ctrl: true, meta: false, shift: true } };
  }
}

/**
 * `shortcut` as a menu writes it on `os`: the Mac's symbols in their order (`⌃⌥⇧⌘W`), elsewhere the modifiers' names
 * joined with `+` (`Ctrl+Alt+Shift+W`), `shift` being the language's name of that key (Mayús in Spanish); an arrow as
 * its symbol (`Ctrl+Alt+→`).
 */
export function shortcutLabel(shortcut: Shortcut, os: DesktopOs, shift = "Shift"): string {
  const key = shortcut.key === "tab" ? "Tab" : (ARROWS[shortcut.key] ?? (shortcut.key.length === 1 ? shortcut.key.toUpperCase() : shortcut.key));
  const alt = shortcut.alt === true;
  if (os === "macos") return `${shortcut.ctrl ? "⌃" : ""}${alt ? "⌥" : ""}${shortcut.shift ? "⇧" : ""}${shortcut.meta ? "⌘" : ""}${key === "Tab" ? "⇥" : key}`;
  return [shortcut.ctrl ? "Ctrl" : "", alt ? "Alt" : "", shortcut.meta ? "Meta" : "", shortcut.shift ? shift : "", key].filter((part) => part !== "").join("+");
}

/** The shortcut that goes one level back in Settings, besides Escape: ⌘[ on macOS, Alt+← elsewhere (the system's «back»). */
export function backShortcut(os: DesktopOs): string {
  return os === "macos" ? "⌘[" : "Alt+←";
}

/**
 * Whether `event` goes one level back in Settings: Escape that no dialog, menu or popover took (they prevent its
 * default) and that is not typed into a field, ⌘[ on macOS or Alt+← elsewhere.
 */
export function isBack(event: Pick<KeyboardEvent, "key" | "ctrlKey" | "metaKey" | "shiftKey" | "altKey" | "defaultPrevented" | "target">, os: DesktopOs): boolean {
  if (event.defaultPrevented || event.shiftKey) return false;
  const target = event.target;
  const editing = target instanceof HTMLElement && (target.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName));
  if (event.key === "Escape") return !event.ctrlKey && !event.metaKey && !event.altKey && !editing;
  if (os === "macos") return event.key === "[" && event.metaKey && !event.ctrlKey && !event.altKey;
  return event.key === "ArrowLeft" && event.altKey && !event.ctrlKey && !event.metaKey && !editing;
}

/** The Window action `event` is the shortcut of, if any. */
export function windowActionOf(event: Pick<KeyboardEvent, "key" | "ctrlKey" | "metaKey" | "shiftKey" | "altKey">, os: DesktopOs): WindowAction | undefined {
  if (event.altKey) return undefined;
  const key = event.key.toLowerCase();
  return WINDOW_ACTIONS.find((action) => {
    const { shortcut } = windowShortcut(action, os);
    return shortcut.key === key && shortcut.ctrl === event.ctrlKey && shortcut.meta === event.metaKey && shortcut.shift === event.shiftKey;
  });
}

/** Whether `event` is `shortcut` (`?` and `/` count as one key: with Shift, systems tell either); Alt only when the
 * shortcut has it. */
export function shortcutMatches(shortcut: Shortcut, event: Pick<KeyboardEvent, "key" | "ctrlKey" | "metaKey" | "shiftKey" | "altKey">): boolean {
  if (event.altKey !== (shortcut.alt === true)) return false;
  const slash = (key: string): string => (key === "/" ? "?" : key);
  return slash(shortcut.key) === slash(event.key.toLowerCase()) && shortcut.ctrl === event.ctrlKey && shortcut.meta === event.metaKey && shortcut.shift === event.shiftKey;
}

/**
 * Every session in the sidebar's order: each engine's in the registry's order (the own one first), its projects'
 * (each one's main session first) and then its loose ones; Koe's of every engine after them, as their bands are
 * pinned under the list. With `userOrder`, each engine's own order (the sessions the person dragged).
 */
export function sidebarSessionOrder(state: ClientState, userOrder?: (engineId: string) => ManualOrder | undefined): SessionRef[] {
  const listed: SessionRef[] = [];
  const koes: SessionRef[] = [];
  for (const engine of state.engines) {
    const order = SessionOrder.of(engine.state, userOrder?.(engine.engineId));
    for (const group of order.projects) for (const session of group.sessions) listed.push(sessionRef(engine.engineId, session.id));
    for (const session of order.loose) listed.push(sessionRef(engine.engineId, session.id));
    if (order.koe !== undefined) koes.push(sessionRef(engine.engineId, order.koe.id));
  }
  return [...listed, ...koes];
}

/**
 * The session after (or before) `selected` in `order`, wrapping at the ends. With nothing selected (or a session
 * that is gone), the first one (the last one going back). Undefined when there is nowhere else to go: an empty list,
 * or a single session that is already the selected one.
 */
export function adjacentSession(order: readonly SessionRef[], selected: SessionRef | null, forward: boolean): SessionRef | undefined {
  if (order.length === 0) return undefined;
  const index = selected === null ? -1 : order.findIndex((ref) => sameRef(ref, selected));
  if (index < 0) return forward ? order[0] : order[order.length - 1];
  if (order.length === 1) return undefined;
  return order[(index + (forward ? 1 : order.length - 1)) % order.length];
}

/**
 * The next session of «Lo que te espera» (`waiting`, in the list's order): the first; when the selected one still
 * waits, the one after it (cycling). Undefined when none waits, or only the
 * selected one does.
 */
export function nextNeedingYou(waiting: readonly SessionRef[], selected: SessionRef | null): SessionRef | undefined {
  return adjacentSession(waiting, selected, true);
}

/** A request to close a session, which the session's header answers (`useCloseSession`). */
export interface CloseRequest {
  readonly ref: SessionRef;
  /** Counts the requests, so the same session asked twice is two requests. */
  readonly seq: number;
}

/** Two runs of one action closer than this are one key press seen twice (the native menu's and the page's). */
export const REPEAT_GUARD_MS = 80;

/**
 * Runs the Window actions on the window's navigation. A dialog over the window (a confirmation, the pairing sheet, the
 * quit question) keeps them from acting until it closes.
 */
export class WindowActions {
  private readonly client: { readonly state: ReadonlyState<ClientState> };
  private readonly navigation: Navigation;
  private readonly now: () => number;
  private readonly closeRequest = new StateValue<CloseRequest | null>(null);
  private seq = 0;
  private last: { action: WindowAction; at: number } | null = null;
  /** Whether a dialog covers the window; the overlay registry unless said (the tests). */
  dialogOpen: () => boolean = overlayWindowOpen;
  /** Each engine's own order of the sidebar (`userOrdersOf`), so next and previous follow what the list shows. */
  userOrder: (engineId: string) => ManualOrder | undefined = () => undefined;

  constructor(client: { readonly state: ReadonlyState<ClientState> }, navigation: Navigation, now: () => number = Date.now) {
    this.client = client;
    this.navigation = navigation;
    this.now = now;
  }

  /** The pending request to close a session (the header of that session answers it and clears it). */
  get closeRequests(): ReadonlyState<CloseRequest | null> {
    return this.closeRequest;
  }

  /** The close request `seq` was answered. */
  closeHandled(seq: number): void {
    if (this.closeRequest.value?.seq === seq) this.closeRequest.set(null);
  }

  /** Runs `action`; false when it did nothing. */
  run(action: WindowAction): boolean {
    if (this.dialogOpen()) return false;
    const at = this.now();
    if (this.last !== null && this.last.action === action && at - this.last.at < REPEAT_GUARD_MS) return false;
    const acted = this.act(action);
    if (acted) this.last = { action, at };
    return acted;
  }

  private act(action: WindowAction): boolean {
    const state = this.client.state.value;
    const nav = this.navigation.state.value;
    // A selection that is gone (another client deleted it) counts as none: the moves start at an end.
    const selected = nav.selected !== null && state.session(nav.selected) !== undefined ? nav.selected : null;
    switch (action) {
      case "next_session":
      case "previous_session": {
        const target = adjacentSession(sidebarSessionOrder(state, this.userOrder), selected, action === "next_session");
        if (target !== undefined) this.navigation.select(target);
        // From Settings with a single session: back to it.
        else if (inSettings(nav) && selected !== null) this.navigation.showSessions();
        else return false;
        return true;
      }
      case "next_session_needing_you": {
        // The sessions of «Lo que te espera», in its order: the engine's list, not a reckoning of this app.
        const waiting = waitingSessions(state);
        const target = nextNeedingYou(waiting, !inSettings(nav) ? selected : null);
        if (target === undefined) return false;
        this.navigation.select(target);
        return true;
      }
      case "close_session": {
        if (inSettings(nav) || selected === null) return false;
        this.seq += 1;
        this.closeRequest.set({ ref: selected, seq: this.seq });
        return true;
      }
    }
  }
}
