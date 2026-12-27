/*
 * The chat bar: the one bar at the very bottom of the session, on every tab, the same
 * height and voice in the same place whatever the tab. It is the shell's slot `session.statusBar`.
 *
 * One row the whole width. Out of voice: the turn's stop on the left, what the tab gives
 * in the middle, voice's wave on the right (slot `session.barButton`). In voice mode, the same on every tab: one group
 * on the left with voice's mic and speaker (slot `session.barVoice` part `start`), the turn's stop and «Saltar» (part
 * `skip`), all glyphs alone; the field in the chat; «Finalizar» whole on the right (part `end`). No status text.
 *
 * Out of voice the middle is the field, in a capsule, on every tab (the chat, files, Git, the preview…): the user
 * writes to the agent from any of them. Over the agent's terminal, which has its own input, no field: the stop during a
 * turn and the wave (`shownAgentTerminals`). Send (`arrow.up`) sits inside its right end once it holds sendable text.
 * With the engine away the field says it itself («Offline»): a glyph at its leading end, whose tooltip is the whole
 * sentence, and its hint «Sin conexión: se envía al volver»; it stays editable, and what is sent waits in the outbox
 * («En cola»). The field takes the focus by itself only while a panel shows the session's chat (`shownChats`).
 *
 * Above the bars float, without moving them, voice's notes (slot `session.barNotes`). They are painted at the foot of the session's
 * panels, over the tab, so that they sit above the whole block of bars (the processes' dock, the project bar, this
 * bar) whatever it holds; the chat leaves room for them at its end ({@link NOTES_ROOM}), so they never cover its last
 * message.
 */
import { clipboardImages, listenImageDrops, pastedContent } from "@koe/platform";
import { DraftImage, MAX_IMAGES } from "./Images";
import { Icon, Slot, type SlotContribution, slot, useApp, useClientState, useEngine } from "@koe/shell";
import { type SessionRef, refKey } from "@koe/state";
import { useText } from "@koe/texts";
import { createPortal } from "react-dom";
import { type RefObject, useLayoutEffect, useRef, useState } from "react";
import { ChatPageModel } from "../chatModel";
import { ChatField, chatDrafts, sendableText } from "./ChatField";
import { StopTurnButton, useStopTurn } from "./StopTurn";
import { barVoice, barWave, shownAgentTerminals, shownChats, useHeld } from "./barState";
import "./chat.css";

/** The px size of send's symbol, and of the field's offline glyph. */
const SEND_SYMBOL_SIZE = 11;
const OFFLINE_SYMBOL_SIZE = 13;

/** The height of the notes floating above the bar, set on the session's column for the chat's room at its end. */
export const NOTES_ROOM = "--koe-chat-bar-notes-h";

/** Keeps {@link NOTES_ROOM} on the session's column at the height of `notes` (0 when it shows nothing). */
function useNotesRoom(notes: RefObject<HTMLDivElement | null>, host: HTMLElement | null | undefined): void {
  useLayoutEffect(() => {
    const element = notes.current;
    const column = element?.closest<HTMLElement>(".koe-session-content");
    if (element == null || column == null) return undefined;
    const measure = (): void => column.style.setProperty(NOTES_ROOM, `${element.offsetHeight}px`);
    measure();
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(measure);
    observer?.observe(element);
    return () => {
      observer?.disconnect();
      column.style.removeProperty(NOTES_ROOM);
    };
  }, [notes, host]);
}

/**
 * Where the notes of the bar `bar` go: the session's panels (null outside a session's column, where they stay in the
 * bar); undefined until the bar is in the document.
 */
function useNotesHost(bar: RefObject<HTMLDivElement | null>): HTMLElement | null | undefined {
  const [host, setHost] = useState<HTMLElement | null | undefined>(undefined);
  useLayoutEffect(() => {
    setHost(bar.current?.closest(".koe-session-content")?.querySelector<HTMLElement>(":scope > .koe-panels") ?? null);
  }, [bar]);
  return host;
}

/** The bar of `sessionRef`. Mounted again for each session, so that it loads that session's draft. */
export function ChatBar({ sessionRef }: { sessionRef: SessionRef }) {
  const app = useApp();
  const t = useText();
  const chatShown = useHeld(shownChats(app.dispatcher), sessionRef);
  const voiceHolds = useHeld(barVoice(app.dispatcher), sessionRef);
  const terminalShown = useHeld(shownAgentTerminals(app.dispatcher), sessionRef);
  const online = useEngine(sessionRef.engineId)?.snapshot.presentation.state === "connected";
  const page = ChatPageModel.of(useClientState(), sessionRef);
  const turn = useStopTurn(sessionRef);
  const drafts = chatDrafts(app.dispatcher);
  const [text, setText] = useState(() => drafts.draft(sessionRef));
  const hasWave = useHeld(barWave(app.dispatcher), sessionRef);
  // The field coming back because voice let the bar go (voice may end on its own): it takes the focus only from the bar.
  const [voiceSeen, setVoiceSeen] = useState(voiceHolds);
  const [afterVoice, setAfterVoice] = useState(false);
  const [chatSeen, setChatSeen] = useState(chatShown);
  if (voiceHolds !== voiceSeen || chatShown !== chatSeen) {
    setVoiceSeen(voiceHolds);
    setChatSeen(chatShown);
    setAfterVoice(voiceHolds !== voiceSeen && !voiceHolds);
  }
  const primary = useRef(false);
  const frame = useRef<HTMLDivElement>(null);
  const bar = useRef<HTMLDivElement>(null);
  const notes = useRef<HTMLDivElement>(null);
  const notesHost = useNotesHost(bar);
  useNotesRoom(notes, notesHost);

  const change = (value: string): void => {
    setText(value);
    drafts.setDraft(sessionRef, value);
  };
  const key = refKey(sessionRef);
  const engine = useEngine(sessionRef.engineId)?.state;
  const input = engine?.sessions.get(sessionRef.sessionId)?.imageInput;
  const [files, update] = useState<File[]>(() => {
    const initial = drafts.files.get(key) ?? [];
    drafts.files.set(key, initial);
    return initial;
  });
  const [problem, warn] = useState("");
  const [busy, wait] = useState(drafts.preparing.has(key));
  useLayoutEffect(() => {
    const refresh = (changed: string) => {
      if (key !== changed) return;
      setText(drafts.draft(sessionRef));
      update(drafts.files.get(key) ?? []);
      wait(drafts.preparing.has(key));
      const issue = drafts.problems.get(key);
      warn(issue === "chat_image_unavailable" ? ""
        : issue === "chat_image_busy" && !drafts.preparing.has(key) ? t("chat_image_not_delivered")
        : issue ? t(issue) : "");
    };
    drafts.listeners.add(refresh);
    refresh(key);
    return () => { drafts.listeners.delete(refresh); };
  }, [drafts, key, t]);
  const replace = (next: File[]) => {
    drafts.files.set(key, next);
    drafts.problems.delete(key);
    update(next);
    warn("");
  };
  useLayoutEffect(() => {
    const previous = drafts.retries.get(key);
    if (previous && !page?.entries.some(row => row.id === previous.id && row.kind === "user" && row.delivery === "failed")) {
      drafts.retries.delete(key);
      if (files === previous.files && text === previous.text) {
        change("");
        replace([]);
      }
      return;
    }
    if (text || files.length || !page) return;
    for (const row of page.entries.slice().reverse()) {
      if (row.kind !== "user" || row.delivery !== "failed" || (!row.pendingImages?.length && row.failureCode !== "session_input_in_use") || drafts.recovered.has(row.id)) continue;
      const restored = (row.pendingImages ?? []).map(image => new File([image.data.slice()], "image", {type:image.mimeType}));
      drafts.recovered.add(row.id);
      drafts.retries.set(key, {id:row.id, text:row.text, files:restored});
      change(row.text);
      replace(restored);
      break;
    }
  }, [page?.entries, files, text, key, drafts]);

  const attach = (list: FileList | File[]) => {
    if (!input || busy) return false;
    const added = Array.from(list).filter(f => f.type.startsWith("image/") || /\.(png|jpe?g|webp|heic|heif|gif|bmp)$/i.test(f.name));
    if (!added.length) return false;
    const held = drafts.files.get(key) ?? [];
    if (held.length + added.length > MAX_IMAGES) warn(t("chat_image_limit"));
    else replace([...held, ...added]);
    return true;
  };
  const nativePaste = async (id?: number) => {
    const element = frame.current?.querySelector("textarea");
    if (!element || !input || busy) return;
    try {
      const result = await clipboardImages(id);
      if (!element.isConnected || frame.current?.querySelector("textarea") !== element) return;
      attach(result);
    } catch { warn(t("chat_image_refused")); }
  };
  const drop = useRef(nativePaste);
  useLayoutEffect(() => { drop.current = nativePaste; });
  useLayoutEffect(() => {
    const preventFileNavigation = (event: DragEvent) => {
      if (event.dataTransfer?.types.includes("Files")) event.preventDefault();
    };
    window.addEventListener("dragover", preventFileNavigation, true);
    window.addEventListener("drop", preventFileNavigation, true);
    const stop = listenImageDrops((id,x,y) => {
      const hit = document.elementFromPoint(x,y);
      if (hit && frame.current?.contains(hit)) void drop.current(id);
    });
    return () => {
      window.removeEventListener("dragover", preventFileNavigation, true);
      window.removeEventListener("drop", preventFileNavigation, true);
      void stop.then(remove => remove());
    };
  }, []);
  const sendable = sendableText(text) ?? (files.length ? "" : null);
  const canSend = !busy && sendable !== null && page?.canSend === true && (!files.length || input === true);
  const send = async (): Promise<void> => {
    if (!canSend) return;
    const retry = drafts.retries.get(key);
    if (retry && retry.text === text && retry.files === files) {
      app.dispatcher.retry(sessionRef, retry.id);
      drafts.recovered.delete(retry.id);
      return;
    }
    const voice = barVoice(app.dispatcher).value(sessionRef)?.();
    const options = voice && { language: voice.language };
    if (files.length) {
      if (await drafts.sendImages(app.dispatcher, sessionRef, options) === null) return;
    } else if (app.dispatcher.send(sessionRef, sendable, options) === null) return;
    replace([]);
    voice?.sent();
    change("");
    // Send gives way to the wave under the pointer or the keyboard: the focus stays in the field.
    frame.current?.querySelector("textarea")?.focus();
  };

  const field = !terminalShown && (!voiceHolds || chatShown);
  const fieldOffline = !online && !voiceHolds;
  const shows = voiceHolds ? "voice" : field ? "field" : "controls";
  const sendButton = (
    <button
      type="button"
      className="koe-chat-bar-button koe-chat-bar-main"
      data-action="send"
      title={t("chat_send")}
      aria-label={t("chat_send")}
      disabled={!canSend}
      onMouseDown={(event) => event.preventDefault()}
      onClick={send}
    >
      <Icon name="arrow.up" size={SEND_SYMBOL_SIZE} weight="semibold" />
    </button>
  );
  // Send inside the field's end while it has text; before voice runs (no wave yet), send stays there, disabled.
  const showsSend = field && (sendable !== null || (!voiceHolds && !hasWave));

  const notesView = (
    <div ref={notes} className="koe-chat-bar-notes" data-ref={refKey(sessionRef)}>
      <Slot id="session.barNotes" ctx={{ ref: sessionRef }} />
    </div>
  );

  return (
    <div ref={bar} className="koe-chat-bar" data-ref={refKey(sessionRef)} data-shows={shows} data-middle={field ? "field" : "none"}>
      {notesHost === undefined ? null : notesHost === null ? notesView : createPortal(notesView, notesHost)}
      {(voiceHolds || turn.canStop) && (
        <span className="koe-chat-bar-start" data-voice={voiceHolds ? "true" : undefined}>
          {voiceHolds && <Slot id="session.barVoice" ctx={{ ref: sessionRef, part: "start" }} />}
          <StopTurnButton turn={turn} voice={voiceHolds} />
          {voiceHolds && <Slot id="session.barVoice" ctx={{ ref: sessionRef, part: "skip" }} />}
        </span>
      )}
      {!field ? (
        <span className="koe-chat-bar-gap" />
      ) : (
        <div className="koe-chat-composer">
          {(files.length > 0 || problem) && <div className="koe-chat-attachments" role="status">
            <div className="koe-chat-attachment-list" style={fieldOffline ? {
              paddingInlineStart: `calc(var(--koe-space-5) + ${OFFLINE_SYMBOL_SIZE}px + var(--koe-space-2) + var(--koe-space-3))`,
            } : undefined}>
              {files.map((file,i) => <DraftImage key={i} file={file} position={i+1} remove={() => replace(files.filter((_,n)=>n!==i))}/>)}
            </div>
            <div data-image-notice>{files.length && !input ? t("chat_image_unavailable")
              : problem}</div>
          </div>}
          <div ref={frame} className="koe-chat-bar-frame"
            onMouseDownCapture={e => { primary.current = e.button === 1; }}
            onMouseUpCapture={e => {
              if (e.button === 1) setTimeout(() => { primary.current = false; }, 0);
            }}
            onKeyDownCapture={() => { primary.current = false; }}
            onPaste={e => {
              if (!input || busy || primary.current) return;
              const pasted = pastedContent(e.clipboardData);
              if (pasted.kind === "native") {
                if (pasted.known) e.preventDefault();
                void nativePaste();
              } else if (pasted.kind === "files" && attach(e.clipboardData.files)) e.preventDefault();
            }}>
            {fieldOffline && (
              <span className="koe-chat-bar-offline" role="img" data-field="offline" title={t("chat_composer_offline")} aria-label={t("chat_composer_offline")}>
                <Icon name="bolt.horizontal.circle" size={OFFLINE_SYMBOL_SIZE} />
              </span>
            )}
            <ChatField sessionRef={sessionRef} text={text} hint={t(fieldOffline ? "chat_bar_offline_hint" : "chat_message_hint")} onText={change} onSubmit={send} afterVoice={afterVoice} takesFocus={chatShown} />
            {showsSend && <span className="koe-chat-bar-send">{sendButton}</span>}
          </div>
        </div>
      )}
      <span className="koe-chat-bar-end">
        {voiceHolds ? <Slot id="session.barVoice" ctx={{ ref: sessionRef, part: "end" }} /> : <Slot id="session.barButton" ctx={{ ref: sessionRef }} />}
      </span>
    </div>
  );
}

/** The bar in the shell's slot `session.statusBar`, mounted again for each session. */
export const chatBarSlot: SlotContribution = slot("session.statusBar", { id: "chat-bar", order: 0, render: ({ ref }) => <ChatBar key={refKey(ref)} sessionRef={ref} /> });
