/*
 * The messages waiting for a session as its chat shows them (the Mac's `SessionQueueSummary`,
 * apple/Shared/Engine/EngineSessionQueue.swift): one compact line above the chat bar, «4 messages waiting: from
 * lighthouse api», and the entries it unfolds. Pure: the queue the engine gave and the session's count in,
 * texts out. Nothing here reads a clock, and an excerpt is shown as the engine clipped it.
 */
import type { TextKey } from "@koe/shell";
import type { Translate } from "@koe/texts";
import type { QueueEntry, QueueSender, QueueWaiting } from "@koecode/koewire";
import type { ChatQueue } from "../chatModel";
import { timeOf } from "../koe/autonomyLog";

/** At most this many distinct senders on the line, then an ellipsis. */
export const QUEUE_LINE_SENDERS = 2;

/** One waiting entry as the unfolded list shows it. */
export interface QueueRow {
  readonly id: string;
  /** A session's name, «Koe», «KoeCode» for the engine, «You» for the user's own words. */
  readonly sender: string;
  /** When it was queued: «21:32». */
  readonly queuedAt: string;
  /** The excerpt as the engine gave it (clipped by the engine, never asked for in full). */
  readonly excerpt: string;
  /** What the first entry waits for; null for the others and for a value this app does not know. */
  readonly waitsFor: string | null;
}

/** The line and its rows; `line` null when nothing waits (the line is hidden). */
export interface QueueSummary {
  readonly count: number;
  readonly line: string | null;
  readonly rows: readonly QueueRow[];
}

const WAITS_FOR: Record<string, TextKey> = {
  user: "queue_waits_user",
  turn_end: "queue_waits_turn_end",
  safe_point: "queue_waits_safe_point",
  user_typing: "queue_waits_user_typing",
  starting: "queue_waits_starting",
  behind: "queue_waits_behind",
  held: "queue_waits_held",
};

/** The phrase of what an entry waits for; null for a value this app does not know. */
export function queueWaitsFor(waiting: QueueWaiting, t: Translate): string | null {
  const key = WAITS_FOR[waiting as string];
  return key === undefined ? null : t(key);
}

/** Who sent an entry, in words: a session by its name, an unknown kind by its name or as the engine. */
export function queueSender(sender: QueueSender, t: Translate): string {
  const name = sender.name !== undefined && sender.name !== "" ? sender.name : null;
  switch (sender.kind) {
    case "session":
      return name ?? t("queue_sender_session");
    case "koe":
      return t("orchestrator_session_name");
    case "engine":
      return t("app_name");
    case "user":
      return t("queue_sender_user");
    default:
      return name ?? t("app_name");
  }
}

/**
 * The entries a session's queue line shows: in Koe's session, not the engine's own notices to Koe (`notice`: a
 * digest, a plan's notice, the user's answer to an escalation), which are internal to Koe; what the user or a session
 * sends to Koe still shows. Every entry of any other session (Android's `SessionQueueModel.shownEntries`).
 */
export function shownQueueEntries(entries: readonly QueueEntry[], koe: boolean): readonly QueueEntry[] {
  return koe ? entries.filter((entry) => entry.kind !== "notice") : entries;
}

/**
 * The line of a chat's queue: in Koe's session the notices are left out ({@link shownQueueEntries}) and only what
 * shows is counted, since the session's own count includes them.
 */
export function chatQueueSummary(queue: ChatQueue, t: Translate, language: string): QueueSummary {
  const entries = shownQueueEntries(queue.entries ?? [], queue.koe);
  return queueSummary(entries, queue.koe ? undefined : queue.queuedMessages, t, language);
}

/**
 * The summary of `entries` (the engine's queue, in delivery order). `queuedMessages` is the session's own count:
 * the queue the engine sends stops at 50 entries, so past that the session's count is the larger one. Nothing
 * waits while the queue the app holds is empty.
 */
export function queueSummary(entries: readonly QueueEntry[], queuedMessages: number | undefined, t: Translate, language: string): QueueSummary {
  const count = entries.length === 0 ? 0 : Math.max(entries.length, queuedMessages ?? 0);
  const rows = entries.map(
    (entry, index): QueueRow => ({
      id: entry.id,
      sender: queueSender(entry.sender, t),
      queuedAt: timeOf(entry.queuedAt, language),
      excerpt: entry.excerpt,
      waitsFor: index === 0 ? queueWaitsFor(entry.waiting, t) : null,
    }),
  );
  if (count === 0) return { count, line: null, rows };
  const senders: string[] = [];
  for (const row of rows) if (!senders.includes(row.sender)) senders.push(row.sender);
  let named = senders.slice(0, QUEUE_LINE_SENDERS).join(", ");
  if (senders.length > QUEUE_LINE_SENDERS) named += "…";
  const line = count === 1 ? t("queue_line_one", named) : t("queue_line", String(count), named);
  return { count, line, rows };
}
