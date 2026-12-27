/*
 * «4 messages waiting: from lighthouse api» above the chat's text field, and the waiting entries when it is
 * unfolded (the Mac's `SessionQueueLineView`, apple/Shared/Views/Chat/SessionQueueLineView.swift). The queue is a held
 * list of the engine's state (`sessionQueues`): read when the chat opens and again by the store after a
 * reconnection, kept by `session.queue_changed`, let go when the chat leaves the screen. Nothing is read by a
 * timer.
 */
import { Icon, useApp } from "@koe/shell";
import { type SessionRef, refKey, sessionQueues } from "@koe/state";
import { useTexts } from "@koe/texts";
import { useEffect, useId, useState } from "react";
import type { ChatQueue } from "../chatModel";
import { type QueueRow, chatQueueSummary } from "./queueModel";

/** Reads `ref`'s queue while it can and the app does not hold it; lets it go when the chat leaves. */
function useQueueReading(ref: SessionRef, queue: ChatQueue): void {
  const app = useApp();
  const key = refKey(ref);
  const wanted = queue.canRead && queue.entries === null;
  useEffect(() => {
    if (wanted) void app.dispatcher.loadList(ref.engineId, sessionQueues, ref.sessionId);
    // `key` stands for `ref`.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [app, key, wanted]);
  useEffect(
    () => () => app.client.store(ref.engineId)?.release(sessionQueues, ref.sessionId),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [app, key],
  );
}

/** The line, for the chat of `sessionRef`; nothing while no message waits. Folded by default. */
export function QueueLine({ sessionRef, queue }: { sessionRef: SessionRef; queue: ChatQueue }) {
  useQueueReading(sessionRef, queue);
  const { t, language } = useTexts();
  const [expanded, setExpanded] = useState(false);
  const listId = useId();
  const summary = chatQueueSummary(queue, t, language);
  // An emptied queue folds, so the next one comes back folded.
  useEffect(() => {
    if (summary.line === null) setExpanded(false);
  }, [summary.line]);
  if (summary.line === null) return null;
  const toggle = t(expanded ? "queue_list_hide" : "queue_list_show");
  return (
    <div className="koe-chat-queue" data-count={summary.count} data-expanded={expanded}>
      <button type="button" className="koe-chat-queue-line" aria-expanded={expanded} aria-controls={listId} title={toggle} onClick={() => setExpanded(!expanded)}>
        <Icon name="tray.full" size={14} className="koe-chat-queue-icon" />
        <span className="koe-chat-queue-text" data-field="queue-line">
          {summary.line}
        </span>
        <Icon name="chevron.down" size={12} className="koe-chat-queue-chevron" />
      </button>
      {expanded && (
        <ol id={listId} className="koe-chat-queue-list" aria-label={summary.line}>
          {summary.rows.map((row) => (
            <QueueRowView key={row.id} row={row} />
          ))}
        </ol>
      )}
    </div>
  );
}

/** One waiting entry: who sent it and when, the excerpt, and what the first waits for. */
function QueueRowView({ row }: { row: QueueRow }) {
  return (
    <li className="koe-chat-queue-entry" data-entry={row.id}>
      <div className="koe-chat-queue-head">
        <span className="koe-chat-queue-sender" data-field="sender">
          {row.sender}
        </span>
        <span className="koe-chat-queue-time" data-field="queued-at">
          {row.queuedAt}
        </span>
      </div>
      <span className="koe-chat-queue-excerpt" data-field="excerpt">
        {row.excerpt}
      </span>
      {row.waitsFor !== null && (
        <span className="koe-chat-queue-waits" data-field="waits-for">
          <Icon name="clock" size={12} />
          {row.waitsFor}
        </span>
      )}
    </li>
  );
}
