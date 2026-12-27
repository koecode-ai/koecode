import { type QueueEntry, RpcMethods, type SessionQueueParams, type SessionQueueResult } from "@koecode/koewire";
import type { HeldListKind } from "./HeldList";

/**
 * The messages waiting to reach one session, in delivery order, as its engine gives them (`session.queue`).
 * Immutable. The engine sends the whole queue (at most 50 entries) with each change, so an
 * event replaces the copy; the session's own count (`Session.queued_messages`) can be larger.
 */
export class SessionQueue {
  static readonly empty = new SessionQueue([]);

  readonly entries: readonly QueueEntry[];

  constructor(entries: readonly QueueEntry[]) {
    this.entries = entries;
  }
}

/**
 * A session's queue as a held list of the engine's state, keyed by the session's id: loaded by `session.queue`
 * when its chat is on screen, replaced by each `session.queue_changed` and emptied by `session.removed`. The store loads it again on a new
 * connection and after a gap, and lets it go with the chat; no timer reads it.
 */
export const sessionQueues: HeldListKind<string, SessionQueueParams, SessionQueueResult, SessionQueue> = {
  id: "sessions.queue",
  method: RpcMethods.SessionQueue,
  keyOf: (sessionId) => sessionId,
  params: (sessionId) => ({ sessionId }),
  fromResult: (result) => new SessionQueue(result.entries),
  reduce(list, frame, sessionId) {
    const message = frame.message;
    switch (message.type) {
      case "session.queue_changed":
        return message.sessionId === sessionId ? new SessionQueue(message.entries) : null;
      case "session.removed":
        return message.sessionId === sessionId && list.entries.length > 0 ? SessionQueue.empty : null;
      default:
        return null;
    }
  },
};
