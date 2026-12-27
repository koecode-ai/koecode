/*
 * The chat bar's text field: Enter sends; Shift or Alt+Enter breaks the
 * line; Ctrl or Cmd+Enter never sends, nor an Enter that confirms an input method's composition. The field grows with
 * its lines up to six and then scrolls. What is being written belongs to each session (`SessionRef`): changing to
 * another one (of either engine) leaves the draft in its own, and coming back gives it back; the chat keeps its
 * field in voice mode. As the Mac's, the field takes the keyboard focus when it appears (a session opened, back
 * from the terminal), with the cursor at the end of its draft, unless the user is typing elsewhere or a dialog is open
 * (`mayTakeFocus`). It does so only while a panel shows the session's chat: on another tab it waits, so that a
 * terminal keeps its keyboard. Back from voice mode, which may end on its own, it takes it only from the bar itself or the
 * session's chat, never from a terminal the user is in.
 */
import { TextArea, mayTakeFocus } from "@koe/shell";
import type { VoiceOptions } from "@koecode/koewire";
import { prepareAll } from "./Images";
import { type ClientDispatcher, promptBytes, type SessionRef, refKey } from "@koe/state";
import { type KeyboardEvent, useCallback, useLayoutEffect, useRef } from "react";
import { perDispatcher } from "./barState";

/** The most lines the field grows to (`ChatComposerRules.maxVisibleLines`); past them it scrolls. */
export const CHAT_FIELD_MAX_LINES = 6;

/** The drafts of every session, by `refKey`. */
export class ChatDrafts {
  readonly recovered = new Set<string>();
  readonly retries = new Map<string, { id: string; text: string; files: File[] }>();
  readonly files = new Map<string, File[]>();
  readonly preparing = new Set<string>();
  readonly problems = new Map<string, "chat_image_busy" | "chat_image_unavailable" | "chat_image_not_delivered" | "chat_image_too_large" | "chat_image_refused">();
  readonly listeners = new Set<(key: string) => void>();

  private notify(key: string) {
    for (const listener of this.listeners) listener(key);
  }

  dictate(dispatcher: ClientDispatcher, ref: SessionRef, text: string, voice: VoiceOptions) {
    const key = refKey(ref);
    if (!this.files.get(key)?.length && !this.preparing.has(key)) return dispatcher.send(ref, text, voice);
    this.append(ref, text);
    return this.sendImages(dispatcher, ref, voice);
  }

  /** Leaves `text` in the field of `ref`, after what is written there. */
  append(ref: SessionRef, text: string): void {
    this.setDraft(ref, [this.draft(ref), text].filter(Boolean).join(" "));
    this.notify(refKey(ref));
  }

  async sendImages(dispatcher: ClientDispatcher, ref: SessionRef, voice?: VoiceOptions) {
    const key = refKey(ref);
    const files = this.files.get(key);
    const original = this.draft(ref);
    const text = original.trim();
    const {input, limit} = dispatcher.imageSettings(ref);
    const blocked = this.preparing.has(key) || !files?.length || !input;
    if (blocked) {
      this.problems.set(key, this.preparing.has(key) ? "chat_image_busy" : "chat_image_unavailable");
      this.notify(key);
      return null;
    }
    this.preparing.add(key);
    this.problems.delete(key);
    this.notify(key);
    try {
      const params = { sessionId: ref.sessionId, messageId: crypto.randomUUID(), text, ...(voice ? {voice} : {}) };
      const images = await prepareAll(files, images => promptBytes({...params, images}), limit);
      if (this.draft(ref) !== original || this.files.get(key) !== files) {
        this.problems.set(key, "chat_image_not_delivered");
        return null;
      }
      const current = dispatcher.imageSettings(ref).input;
      if (!current) {
        this.problems.set(key, "chat_image_unavailable");
        return null;
      }
      const id = dispatcher.send(ref, text, voice, images);
      if (id === null) this.problems.set(key, "chat_image_not_delivered");
      else {
        this.setDraft(ref, "");
        this.files.set(key, []);
      }
      return id;
    } catch (error) {
      this.problems.set(key, error instanceof RangeError ? "chat_image_too_large" : "chat_image_refused");
      return null;
    } finally {
      this.preparing.delete(key);
      this.notify(key);
    }
  }

  private readonly texts = new Map<string, string>();

  draft(ref: SessionRef): string {
    return this.texts.get(refKey(ref)) ?? "";
  }

  setDraft(ref: SessionRef, text: string): void {
    if (text === "") this.texts.delete(refKey(ref));
    else this.texts.set(refKey(ref), text);
  }
}

/** The drafts of the app whose dispatcher is `dispatcher`: one set per window, kept while the app runs. */
export const chatDrafts = perDispatcher(() => new ChatDrafts());

/** The key code a WebKit view (WebKitGTK, WKWebView) gives a key that an input method takes, `isComposing` or not. */
const IME_KEY_CODE = 229;

/** Whether a key press in the field sends: Enter alone, not while an input method composes a character. */
export function sendsOnKey(
  event: Pick<KeyboardEvent, "key" | "shiftKey" | "altKey" | "ctrlKey" | "metaKey"> & { readonly keyCode?: number; readonly nativeEvent?: { readonly isComposing?: boolean } },
): boolean {
  if (event.key !== "Enter" || event.nativeEvent?.isComposing === true || event.keyCode === IME_KEY_CODE) return false;
  return !event.shiftKey && !event.altKey && !event.ctrlKey && !event.metaKey;
}

/** The text to send (`ChatComposerRules.sendableText`): without the blanks around it, its inner line breaks kept; null when blank. */
export function sendableText(text: string): string | null {
  const trimmed = text.trim();
  return trimmed === "" ? null : trimmed;
}

/** Whether the focus is nowhere, in `field`'s bar or in its session's chat: where voice mode ending may take it from. */
function focusNearField(field: HTMLElement, sessionKey: string): boolean {
  const doc = field.ownerDocument;
  if (!mayTakeFocus(doc)) return false;
  const active = doc.activeElement;
  if (active === null || active === doc.body || active === doc.documentElement) return true;
  if (field.closest(".koe-chat-bar")?.contains(active) === true) return true;
  return active.closest(".koe-chat")?.getAttribute("data-ref") === sessionKey;
}

/**
 * The field of `sessionRef`'s chat bar, its text held by the bar, with `hint` while empty. `onSubmit` is Enter's send. `afterVoice`:
 * voice mode let the bar go, so it takes the focus only from the bar or the session's chat. `takesFocus`: a panel
 * shows the session's chat; the field takes the focus when it appears or when the chat comes, never otherwise.
 */
export function ChatField({
  sessionRef,
  text,
  hint,
  onText,
  onSubmit,
  afterVoice,
  takesFocus,
}: {
  sessionRef: SessionRef;
  text: string;
  hint: string;
  onText: (text: string) => void;
  onSubmit: () => void;
  afterVoice: boolean;
  takesFocus: boolean;
}) {
  const input = useRef<HTMLTextAreaElement>(null);
  const key = refKey(sessionRef);

  // Shown: the field takes the focus, with the cursor after its draft, unless the user types elsewhere.
  useLayoutEffect(() => {
    const element = input.current;
    if (element === null || element.ownerDocument.activeElement === element || !takesFocus || !(afterVoice ? focusNearField(element, key) : mayTakeFocus(element.ownerDocument))) return;
    element.focus();
    element.setSelectionRange(element.value.length, element.value.length);
  }, [key, takesFocus, afterVoice]);

  // Grows with its text, up to six lines, and again when its width changes the lines' wrapping.
  const fit = useCallback(() => {
    const element = input.current;
    if (element === null) return;
    const style = getComputedStyle(element);
    const line = parseFloat(style.lineHeight);
    if (!(line > 0)) return;
    const padding = (parseFloat(style.paddingTop) || 0) + (parseFloat(style.paddingBottom) || 0);
    element.style.height = "auto";
    const content = element.scrollHeight - padding;
    element.style.height = `${Math.min(content, line * CHAT_FIELD_MAX_LINES) + padding}px`;
  }, []);
  useLayoutEffect(fit, [text, fit]);
  useLayoutEffect(() => {
    const element = input.current;
    if (element === null || typeof ResizeObserver === "undefined") return undefined;
    let width = element.clientWidth;
    const observer = new ResizeObserver(() => {
      if (element.clientWidth === width) return;
      width = element.clientWidth;
      fit();
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, [fit]);

  return (
    <TextArea
      ref={input}
      className="koe-chat-input"
      rows={1}
      value={text}
      placeholder={hint}
      aria-label={hint}
      onChange={onText}
      onKeyDown={(event) => {
        if (!sendsOnKey(event)) return;
        event.preventDefault();
        onSubmit();
      }}
    />
  );
}
