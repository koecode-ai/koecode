import { chatDrafts } from "@koe/sessions";
import type { ActionResult, ClientDispatcher, PermissionDecision, SessionRef } from "@koe/state";
import type { VoiceOptions } from "@koecode/koewire";

/**
 * What voice mode asks of the sessions: the app's {@link ClientDispatcher} (the same send queue, `canCall` and calls
 * as the chat), a fake in the tests. Android's `voice/VoiceAgent.kt`.
 */
export interface VoiceAgent {
  /** Sends the dictated `text` with `voice` (`session.send {voice}`); its `message_id`, or null when nothing was sent. */
  send(ref: SessionRef, text: string, voice: VoiceOptions): string | null | Promise<string | null>;
  /** Leaves the dictated `text` in the session's text field, after what is written there. */
  keepDictation(ref: SessionRef, text: string): void;
  answerPermission(ref: SessionRef, requestId: string, decision: PermissionDecision): Promise<ActionResult<void>>;
  answerQuestion(ref: SessionRef, requestId: string, questionIndex: number, optionIndex: number): Promise<ActionResult<void>>;
  cancel(ref: SessionRef): Promise<ActionResult<void>>;
  /** Keeps the chats of `refs` live with no screen showing them (`ClientDispatcher.keepWatched`). */
  keepWatched(refs: Iterable<SessionRef>): Promise<void>;
}

export const VoiceAgent = {
  /** The agent over the app's dispatcher. */
  of(dispatcher: ClientDispatcher): VoiceAgent {
    return {
      send: (ref, text, voice) => chatDrafts(dispatcher).dictate(dispatcher, ref, text, voice),
      keepDictation: (ref, text) => chatDrafts(dispatcher).append(ref, text),
      answerPermission: (ref, requestId, decision) => dispatcher.answerPermission(ref, requestId, decision),
      answerQuestion: (ref, requestId, questionIndex, optionIndex) => dispatcher.answerQuestion(ref, requestId, questionIndex, optionIndex),
      cancel: (ref) => dispatcher.cancel(ref),
      keepWatched: (refs) => dispatcher.keepWatched(refs),
    };
  },
};
