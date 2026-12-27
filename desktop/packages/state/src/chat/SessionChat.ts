import type { ChatHistoryResult } from "@koecode/koewire";
import { ChatEntry, type Delivery } from "./ChatEntry";

/** Which way a `chat.history` page went. */
export type HistoryDirection =
  /** Without a cursor: the newest page, when the session opens. */
  | "newest"
  /** `before`: older items, paging back. */
  | "before"
  /** `after`: what was created or changed since, to fill a gap after a reconnection. */
  | "after";

interface Fields {
  /** Oldest first, one per `id`. */
  readonly entries: readonly ChatEntry[];
  /** The newest page arrived (`chat.history` without a cursor). */
  readonly loaded: boolean;
  /** There are older items to page back to ({@link backCursor}). */
  readonly hasMoreBefore: boolean;
  /** Cursor for `chat.history {before}`: the newest page's, then each older page's. */
  readonly backCursor: string | undefined;
  /**
   * Cursor for `chat.history {after}`, to fill a gap after a reconnection: the last forward page's, or
   * the newest page's until there is one (an `after` from it returns at most a page already held too,
   * which merges by `id` and `rev`).
   */
  readonly forwardCursor: string | undefined;
}

/**
 * The part of a session's chat this app holds: its entries in time order, unique by `id`, and where its
 * history pages stand (Android's `SessionChat`). Loaded on demand (`chat.history` when the session
 * opens); the live items (`chat.upsert`) and every page merge through the same {@link upsert}. Immutable.
 */
export class SessionChat implements Fields {
  static readonly EMPTY = new SessionChat();

  readonly entries: readonly ChatEntry[];
  readonly loaded: boolean;
  readonly hasMoreBefore: boolean;
  readonly backCursor: string | undefined;
  readonly forwardCursor: string | undefined;

  constructor(fields: Partial<Fields> = {}) {
    this.entries = fields.entries ?? [];
    this.loaded = fields.loaded ?? false;
    this.hasMoreBefore = fields.hasMoreBefore ?? false;
    this.backCursor = fields.backCursor;
    this.forwardCursor = fields.forwardCursor;
  }

  private copy(changes: Partial<Fields>): SessionChat {
    return new SessionChat({
      entries: this.entries,
      loaded: this.loaded,
      hasMoreBefore: this.hasMoreBefore,
      backCursor: this.backCursor,
      forwardCursor: this.forwardCursor,
      ...changes,
    });
  }

  /** The entry with `id`, if held. */
  get(id: string): ChatEntry | undefined {
    return this.entries.find((entry) => entry.id === id);
  }

  /**
   * Adds `entry`, or replaces the copy with its `id` when `entry`'s `rev` is higher (an older or equal
   * revision changes nothing). Entries stay ordered by `ts`; equal times keep their arrival order.
   *
   * With `older`, `entry` comes before everything held with its `ts` (an older page's item), not after
   * it: an engine writes many items in the same millisecond (a turn's messages), so a page back must not
   * land among the newer items of its last millisecond.
   */
  upsert(entry: ChatEntry, older = false): SessionChat {
    const index = this.entries.findIndex((held) => held.id === entry.id);
    if (index < 0) return this.copy({ entries: insertSorted([...this.entries], entry, older) });
    const current = this.entries[index] as ChatEntry;
    if (!replaces(current, entry)) return this;
    const entries = [...this.entries];
    if (current.ts === entry.ts) {
      entries[index] = entry;
      return this.copy({ entries });
    }
    entries.splice(index, 1);
    return this.copy({ entries: insertSorted(entries, entry, older) });
  }

  /** `entry` whole (`chat.item`) in place of the copy with its `id`, whose input the engine clipped, unless that one is newer. */
  withWhole(entry: ChatEntry): SessionChat {
    return this.copy({ entries: this.entries.map((held) => (held.id === entry.id && held.rev <= entry.rev ? entry : held)) });
  }

  /** Merges every entry of a page. */
  upsertAll(page: readonly ChatEntry[]): SessionChat {
    let chat: SessionChat = this;
    for (const entry of page) chat = chat.upsert(entry);
    return chat;
  }

  /** Takes the entry `id` away (a local prompt the engine never took). */
  remove(id: string): SessionChat {
    return this.copy({ entries: this.entries.filter((entry) => entry.id !== id) });
  }

  /**
   * Moves the local prompt `id` on, as the outbox learns it: accepted (`received`), failed, or queued
   * again. Only a prompt still held locally (`sending` or `failed`) changes: once the engine's copy
   * arrived, the engine says where it is.
   */
  settle(id: string, delivery: Delivery, failureCode?: string): SessionChat {
    const index = this.entries.findIndex((entry) => entry.id === id);
    const current = this.entries[index];
    if (current === undefined || !ChatEntry.isLocal(current)) return this;
    const entries = [...this.entries];
    entries[index] = { ...current, delivery, failureCode };
    return this.copy({ entries });
  }

  /**
   * The chat loaded again from `page`, the newest page, as a first load: what is held is replaced, except
   * the prompts still only held here (`sending`, `failed`), which stay in their place. For a gap after the
   * engine restarted: its chat of earlier runs comes again from the agent's own record, whose items may
   * have other ids and revs than the ones held, so merging would keep both copies.
   */
  reloaded(page: ChatHistoryResult): SessionChat {
    let chat = SessionChat.EMPTY.withPage("newest", page);
    for (const entry of this.entries) {
      if (ChatEntry.isLocal(entry) && chat.get(entry.id) === undefined) chat = chat.upsert(entry);
    }
    return chat;
  }

  /** A page of `chat.history` asked `direction`: its items merged, its cursors kept. */
  withPage(direction: HistoryDirection, page: ChatHistoryResult): SessionChat {
    const items = page.items.map(ChatEntry.from).filter((entry) => entry !== null);
    let merged: SessionChat = this;
    if (direction === "before") {
      // Newest first, each before what is held at its time: the page keeps its order, ahead of the rest.
      for (const entry of [...items].reverse()) merged = merged.upsert(entry, true);
    } else {
      merged = this.upsertAll(items);
    }
    switch (direction) {
      case "newest":
        return merged.copy({
          loaded: true,
          hasMoreBefore: page.hasMore,
          backCursor: page.cursor,
          forwardCursor: this.forwardCursor ?? page.cursor,
        });
      case "before":
        // An empty page has no cursor: there is nothing further back.
        return merged.copy({ hasMoreBefore: page.hasMore, backCursor: page.cursor ?? this.backCursor });
      case "after":
        return merged.copy({ forwardCursor: page.cursor ?? this.forwardCursor });
    }
  }
}

/**
 * Whether `next` replaces `current`: a higher `rev`, or the engine's copy of a prompt still only held
 * locally (`sending` or `failed`, whatever its rev).
 */
function replaces(current: ChatEntry, next: ChatEntry): boolean {
  if (next.rev > current.rev) return true;
  return ChatEntry.isLocal(current) && next.kind === "user" && !ChatEntry.isLocal(next);
}

function insertSorted(list: ChatEntry[], entry: ChatEntry, older: boolean): ChatEntry[] {
  let at: number;
  if (older) {
    // Before the first entry that is not earlier than it.
    at = list.findIndex((held) => held.ts >= entry.ts);
    if (at < 0) at = list.length;
  } else {
    // After the last entry that is not later than it: arrival order among equal times.
    at = list.length;
    while (at > 0 && (list[at - 1] as ChatEntry).ts > entry.ts) at--;
  }
  list.splice(at, 0, entry);
  return list;
}
