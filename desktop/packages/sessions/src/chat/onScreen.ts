import type { ConnectionLogger } from "@koe/koewire-client";
import type { ClientDispatcher, SessionRef } from "@koe/state";
import { HeldSessions } from "./barState";

/**
 * The chats on screen, from every engine, as `dispatcher.watch` must know them: each chat view says it shows
 * (and stops showing) its session, and the union goes to the dispatcher once per change of the window. A
 * session shown in two panels counts once and stays watched until both close.
 *
 * Changes made in the same tick (one session's chat leaving and another's coming, as the selection moves) are
 * sent together in one `chat.watch`.
 */
export class OnScreenChats {
  private readonly dispatcher: ClientDispatcher;
  private readonly logger: ConnectionLogger;
  private readonly shown = new HeldSessions();
  private scheduled = false;

  constructor(dispatcher: ClientDispatcher, logger: ConnectionLogger) {
    this.dispatcher = dispatcher;
    this.logger = logger;
    this.shown.subscribe(() => this.schedule());
  }

  /** The sessions whose chat is on screen now. */
  get refs(): SessionRef[] {
    return this.shown.refs;
  }

  /** `ref`'s chat is on screen; the function returned takes it away. */
  show(ref: SessionRef): () => void {
    return this.shown.hold(ref);
  }

  private schedule(): void {
    if (this.scheduled) return;
    this.scheduled = true;
    queueMicrotask(() => {
      this.scheduled = false;
      this.dispatcher.watch(this.refs).catch((e: unknown) => {
        this.logger("chat_watch_failed", { error: String(e) });
      });
    });
  }
}

const byDispatcher = new WeakMap<ClientDispatcher, OnScreenChats>();

/** The chats on screen of the app whose dispatcher is `dispatcher` (one per app). */
export function onScreenChats(dispatcher: ClientDispatcher, logger: ConnectionLogger): OnScreenChats {
  let chats = byDispatcher.get(dispatcher);
  if (chats === undefined) {
    chats = new OnScreenChats(dispatcher, logger);
    byDispatcher.set(dispatcher, chats);
  }
  return chats;
}
