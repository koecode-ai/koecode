/*
 * Whether the app's window is in front (Android's `AppForeground`): shown and with the focus. The engine's
 * `app.select_session` shows a session at once in front and asks with a notification behind; the engine's alerts
 * leave alone the session on screen only while the window is in front. A test gives its own with `setForeground`.
 */
import { type ReadonlyState, StateValue } from "@koe/koewire-client";
import type { ClientStore } from "@koe/state";

/** Whether the window is in front, and its changes. */
export class WindowForeground {
  private readonly current: StateValue<boolean>;

  constructor(initial: boolean) {
    this.current = new StateValue(initial);
  }

  get value(): boolean {
    return this.current.value;
  }

  get state(): ReadonlyState<boolean> {
    return this.current;
  }

  set(value: boolean): void {
    this.current.set(value);
  }

  /**
   * The page's window: in front while its document is visible and has the focus. It follows the window's
   * `focus`/`blur` and the document's `visibilitychange` (hidden to the tray, minimized, another window on top).
   */
  static following(win: Window): WindowForeground {
    const doc = win.document;
    const now = () => doc.visibilityState !== "hidden" && doc.hasFocus();
    const foreground = new WindowForeground(now());
    const update = () => foreground.set(now());
    win.addEventListener("focus", update);
    win.addEventListener("blur", update);
    doc.addEventListener("visibilitychange", update);
    return foreground;
  }
}

const byClient = new WeakMap<ClientStore, WindowForeground>();

/** Whether the window of the app whose state is `client` is in front: the page's, unless a test gave another. */
export function foregroundOf(client: ClientStore): WindowForeground {
  let foreground = byClient.get(client);
  if (foreground === undefined) {
    const win = (globalThis as { window?: Window }).window;
    foreground = win === undefined ? new WindowForeground(true) : WindowForeground.following(win);
    byClient.set(client, foreground);
  }
  return foreground;
}

/** Gives the app whose state is `client` another foreground (the tests': `new WindowForeground(false)`). */
export function setForeground(client: ClientStore, foreground: WindowForeground): void {
  byClient.set(client, foreground);
}
