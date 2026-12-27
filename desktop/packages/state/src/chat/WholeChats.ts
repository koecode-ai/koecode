import { chatWatchCovers } from "@koe/koewire-client";
import type { ChatWatchParams } from "@koecode/koewire";

/**
 * The watch that covers what both `watch` and `other` cover. Ids are compared
 * without case; the ones kept are `watch`'s (Android's `ChatWatchParams.intersect`).
 */
export function intersectWatch(watch: ChatWatchParams, other: ChatWatchParams): ChatWatchParams {
  if (watch.all === true) return other;
  if (other.all === true) return watch;
  return { sessionIds: (watch.sessionIds ?? []).filter((id) => chatWatchCovers(other, id)) };
}

/**
 * Which loaded chats of an engine are whole: watched ever since they were loaded, or caught up since
 * (Android's `WholeChats`). The engine sends a chat's `chat.upsert` only to
 * whoever watches it, and a new `chat.watch` replays nothing, so a chat loaded earlier that becomes watched
 * again may have missed some: {@link missing} says which, to be filled with `chat.history {after}`.
 *
 * Every watch asked for gets a generation ({@link sending}). What is whole narrows at once (the engine may
 * apply a watch whose answer is lost) and widens only when the chats of the latest watch were filled
 * ({@link filled}), so an older catch-up never widens past a later watch.
 */
export class WholeChats {
  /** The watch whose chats are whole; none before any watch. */
  private whole: ChatWatchParams = {};
  private generation = 0;
  private notTaken = false;

  /** The last watch asked for has not been taken by the engine yet (asked offline, or its call failed). */
  get unsent(): boolean {
    return this.notTaken;
  }

  /** The generation of the last watch asked for. */
  get current(): number {
    return this.generation;
  }

  /** `watch` is about to be sent, or remembered for the next session: its generation. */
  sending(watch: ChatWatchParams): number {
    this.whole = intersectWatch(this.whole, watch);
    this.notTaken = true;
    return ++this.generation;
  }

  /** The engine took the watch of `generation`. */
  taken(generation: number): void {
    if (generation === this.generation) this.notTaken = false;
  }

  /** The chats of `loaded` that `watch` covers and that may have missed something. */
  missing(watch: ChatWatchParams, loaded: Iterable<string>): Set<string> {
    const out = new Set<string>();
    for (const id of loaded) if (chatWatchCovers(watch, id) && !chatWatchCovers(this.whole, id)) out.add(id);
    return out;
  }

  /** What `watch` (of `generation`) was missing is filled: its chats are whole, unless a later watch came since. */
  filled(watch: ChatWatchParams, generation: number): void {
    if (generation === this.generation) this.whole = watch;
  }
}
