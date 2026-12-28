/*
 * The Agent tab: a session's chat. Opening it asks for its newest history page (`chat.history`) and
 * never starts the session; its session is watched while it is
 * on screen (`dispatcher.watch`), so a chat loaded earlier gets what it missed when it comes back. Reaching the
 * top asks for the page before (`chat.history {before}`), keeping the view where it was.
 *
 * Its field is the session's chat bar, at the foot of the session (`ChatBar.tsx`): while this view is on screen the
 * bar shows the field (`shownChats`), and a prompt sent from this window takes the list down to it.
 */
import type { TabContribution } from "@koe/shell";
import { Button, Slot, Spinner, useApp, useClientState } from "@koe/shell";
import { type SessionRef, refKey } from "@koe/state";
import { useText } from "@koe/texts";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { ChatPageModel } from "../chatModel";
import { AgentTab } from "./AgentTab";
import { ApprovePlan } from "./ApprovePlan";
import { useBottomFollower } from "./BottomFollower";
import { ThreadBlockView, ACPToolTitles } from "./ThreadViews";
import { permissionCardBlockId, threadBlocks, threadEntries } from "./chatThread";
import { threadProcessingLine } from "./threadRows";
import { shownChats } from "./barState";
import { onScreenChats } from "./onScreen";
import { ChatPrompts } from "./PromptCards";
import { QueueLine } from "./QueueLine";
import { ThreadPlanBarView } from "./ThreadPlanBar";
import "./chat.css";

/** How close to the top (px) the list asks for the page before. */
export const LOAD_OLDER_MARGIN = 48;

/** `ref`'s chat is on screen while the component that calls this is: watched by its engine. */
export function useChatOnScreen(ref: SessionRef): void {
  const app = useApp();
  const key = refKey(ref);
  // `key` stands for `ref`: two refs that read the same are the same session.
  useEffect(() => onScreenChats(app.dispatcher, app.log).show(ref), [app, key]);
}

/**
 * Where a page asked for is: not asked, on its way, arrived, refused (with a retry), or not sent because the
 * engine was not connected (asked again once it is back).
 */
type LoadState = "idle" | "loading" | "done" | "failed" | "offline";

/**
 * A session's chat: its history and what arrives live, oldest at the top, drawn as the work thread (`threadBlocks`):
 * its last turn is open while the user's turn is in course, also while it waits for a permission (`inTurn`). The
 * permission it waits for is a card in the thread; the question and what waits in the agent's terminal stay under it.
 * At its foot, over the waiting messages' line, the agent's plan while the turn works (`ThreadPlanBarView`): the chat's
 * own, so it is never over the agent's terminal.
 */
export function ChatView({ sessionRef }: { sessionRef: SessionRef }) {
  const app = useApp();
  const t = useText();
  const state = useClientState();
  const page = ChatPageModel.of(state, sessionRef);
  const key = refKey(sessionRef);
  useChatOnScreen(sessionRef);
  // While it shows, the session's bar's field may take the focus: held before the first paint, so the field takes it as the
  // chat comes.
  useLayoutEffect(() => shownChats(app.dispatcher).hold(sessionRef), [app, key]);

  // The newest page, once per session shown and connection (Android's `ChatViewModel.load`): asked again when
  // the engine comes back after it could not be sent, or when the user retries a failed one.
  const [opening, setOpening] = useState<{ key: string; state: LoadState } | null>(null);
  const loaded = page?.loaded === true;
  const online = page?.online === true;
  const openState = opening?.key === key ? opening.state : "idle";
  useEffect(() => {
    if (loaded || !online || openState !== "idle") return;
    setOpening({ key, state: "loading" });
    void app.dispatcher.openChat(sessionRef).then((result) => {
      // Not connected, or the connection dropped on the way: asked again once it is back. Refused, or no history
      // on that engine: said, with a retry.
      const next: LoadState =
        result.kind === "done" ? "done" : result.kind === "not_connected" || (result.kind === "failed" && result.error.kind === "disconnected") ? "offline" : "failed";
      setOpening((current) => (current?.key === key && current.state === "loading" ? { key, state: next } : current));
    });
    // `key` stands for `sessionRef`.
  }, [app, key, loaded, online, openState]);
  useEffect(() => {
    // The engine is down: what was not sent, or was on its way, is asked again when it comes back.
    if (!online && (openState === "offline" || openState === "loading")) setOpening(null);
  }, [online, openState]);
  // Not sent though the engine reads as connected (it dropped and came back in between): the user retries.
  const openFailed = openState === "failed" || (openState === "offline" && online);

  // Older pages, one at a time; the view keeps its place while they come in above it.
  const list = useRef<HTMLDivElement>(null);
  const [older, setOlder] = useState<{ key: string; state: LoadState } | null>(null);
  const olderState = older?.key === key ? older.state : "idle";
  const keepFromBottom = useRef<number | null>(null);
  const hasMoreBefore = page?.hasMoreBefore === true;
  const loadOlder = useCallback(() => {
    if (!online || !loaded || !hasMoreBefore || olderState === "loading") return;
    const element = list.current;
    keepFromBottom.current = element === null ? null : element.scrollHeight - element.scrollTop;
    setOlder({ key, state: "loading" });
    void app.dispatcher.loadOlder(sessionRef).then((result) => {
      setOlder({ key, state: result.kind === "failed" ? "failed" : "idle" });
    });
  }, [app, key, online, loaded, hasMoreBefore, olderState]);

  const entries = page?.entries ?? [];
  const inTurn = page?.inTurn === true;
  // The session's pending permission goes in the thread, also from an engine that sends no entry of it (`threadEntries`);
  // the request is the same while its prompt is.
  const permission = page?.permission ?? null;
  const permissionId = permission?.requestId ?? null;
  const blocks = useMemo(
    () => threadBlocks(threadEntries(entries, permission, sessionRef.sessionId, Date.now()), inTurn),
    // `permissionId` stands for `permission`, and `key` for `sessionRef`.
    [entries, inTurn, permissionId, key],
  );
  const cardId = permissionCardBlockId(blocks, permission !== null);
  const first = entries[0]?.id;
  useLayoutEffect(() => {
    const element = list.current;
    const from = keepFromBottom.current;
    if (element === null || from === null) return;
    keepFromBottom.current = null;
    element.scrollTop = element.scrollHeight - from;
  }, [first]);

  // Anchored at the bottom while the user is there (`BottomFollower.kt`): a chat opens at its end, follows what
  // arrives while the user stays at the bottom, keeps still when they scrolled up, and goes back down on sending.
  const follower = useBottomFollower(list, key);
  // A permission's card that appears is brought on screen when the user reads higher up: the agent waits on it.
  const seenCard = useRef<string | null>(null);
  useLayoutEffect(() => {
    if (cardId === seenCard.current) return;
    seenCard.current = cardId;
    if (cardId !== null) follower.permissionArrived(cardId);
  }, [cardId, follower]);
  const onScroll = useCallback(() => {
    follower.onScroll();
    const element = list.current;
    if (element !== null && element.scrollTop <= LOAD_OLDER_MARGIN) loadOlder();
  }, [follower, loadOlder]);

  // A prompt sent from this window at the end (typed in the bar or said; still `sending`, as only this window's are):
  // the list goes down to it, as on sending. One from another device or the terminal leaves the view where it is.
  const last = entries[entries.length - 1];
  const ownLast = last !== undefined && last.kind === "user" && last.delivery === "sending" ? last.id : null;
  const seenOwnLast = useRef(ownLast);
  useLayoutEffect(() => {
    if (ownLast === seenOwnLast.current) return;
    seenOwnLast.current = ownLast;
    if (ownLast !== null) follower.toBottom();
  }, [ownLast, follower]);

  const onRetry = useCallback((messageId: string) => void app.dispatcher.retry(sessionRef, messageId), [app, sessionRef]);

  if (page === null) return null;
  // The user's turn counts on its line, «Trabajando · 1 min 4 s»; the engine's own keeps today's.
  const userWorks = page.processing && !page.background;
  const processingLine = threadProcessingLine(blocks, page.processing, page.background);
  return (
    <div className="koe-chat" data-ref={key} data-loaded={page.loaded}>
      <div ref={list} className="koe-chat-list" role="log" aria-busy={openState === "loading" || olderState === "loading"} onClickCapture={follower.onClickCapture} onScroll={onScroll}>
        <div className="koe-chat-top">
          {!page.loaded ? (
            openFailed ? (
              <>
                <span className="koe-chat-note" data-note="history-failed">
                  {t("chat_history_failed")}
                </span>
                <Button variant="link" size="sm" className="koe-chat-link" data-action="retry-history" disabled={!online} onClick={() => setOpening(null)}>
                  {t("retry")}
                </Button>
              </>
            ) : (
              <span className="koe-chat-note" data-note={page.online ? "loading" : "unavailable"}>
                {t(page.online ? "loading" : "session_unavailable")}
              </span>
            )
          ) : page.hasMoreBefore ? (
            <Button variant="link" size="sm" className="koe-chat-link" data-action="load-older" disabled={!online || olderState === "loading"} onClick={loadOlder}>
              {t(olderState === "loading" ? "loading" : olderState === "failed" ? "chat_history_failed" : "chat_load_older")}
            </Button>
          ) : entries.length === 0 ? (
            <span className="koe-chat-note" data-note="empty">
              {t("chat_empty")}
            </span>
          ) : (
            <span className="koe-chat-note" data-note="beginning">
              {t("chat_no_older")}
            </span>
          )}
        </div>
        <ACPToolTitles.Provider value={page.usesACPToolTitles}>
          {blocks.map((block, index) => (
            <ThreadBlockView
              key={block.id}
              blocks={blocks}
              index={index}
              processing={userWorks}
              online={page.online}
              onRetry={onRetry}
              session={sessionRef}
              permission={block.id === cardId ? page.permission : null}
            />
          ))}
        </ACPToolTitles.Provider>
        {processingLine !== null && <ProcessingLine background={processingLine === "background"} />}
        <Slot id="session.chatTail" ctx={{ ref: sessionRef }} />
      </div>
      <ChatPrompts page={page} />
      <ApprovePlan sessionRef={sessionRef} entries={entries} />
      <ThreadPlanBarView entries={entries} working={inTurn} />
      <QueueLine key={key} sessionRef={sessionRef} queue={page.queue} />
    </div>
  );
}

/**
 * The line at the end of a chat while its session is in a turn and the thread has no turn line counting it
 * (`threadProcessingLine`): «Procesando...» for the user's in a chat without that turn's entries, and a discreet
 * grey «Trabajando en segundo plano» for one the engine opened (`turn_origin: background`, also while it
 * compacts), which offers no stop.
 */
export function ProcessingLine({ background }: { background: boolean }) {
  const t = useText();
  return (
    <div className="koe-chat-processing" data-processing={background ? "background" : "user"} role="status">
      {background ? <Spinner /> : (
        <span className="koe-chat-processing-dots" aria-hidden="true">
          <span />
          <span />
          <span />
        </span>
      )}
      <span>{t(background ? "working_in_background" : "processing")}</span>
    </div>
  );
}

/**
 * The Agent tab of every session: its chat (it replaces the shell's minimal one), or its agent's terminal when one is
 * contributed to `session.agentTerminal` and chosen with the tab's button (`AgentTab`).
 */
export const chatTab: TabContribution = Object.freeze({
  id: "agent",
  icon: "sparkles",
  title: "agent",
  projectTab: false,
  render: ({ ref }: { ref: SessionRef }) => <AgentTab key={refKey(ref)} sessionRef={ref} />,
});
