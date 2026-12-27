import type { SessionRef } from "@koe/state";

/**
 * What the voice bar asks of voice mode (`VoiceCoordinator` in the app, a fake in the tests). Every action may be
 * called at any time: it is posted to the voice loop.
 *
 * Android's `voice/VoiceModeControls.kt`.
 */
export interface VoiceModeControls {
  /** Turns voice on for `ref` (the wave button). */
  activate(ref: SessionRef): void;
  /** Turns voice off («Finalizar»). */
  deactivate(): void;
  toggleMicMute(): void;
  toggleSpeakerMute(): void;
  /** Skips the reply being read. */
  skip(): void;
  /** Cancels what the agent is doing. */
  cancel(): void;
  /**
   * The answer to `ref`'s prompt `requestId` was tapped on its card (it already went), `granted` or not. If the engine
   * did not take it (`taken`), the prompt is asked again.
   */
  permissionTapped(ref: SessionRef, requestId: string, granted: boolean, taken: Promise<boolean>): void;
  /** An option of `ref`'s question card `requestId` was tapped (the answer already went), part `questionIndex`; `taken` as above. */
  questionTapped(ref: SessionRef, requestId: string, questionIndex: number, taken: Promise<boolean>): void;
  /** The error shown was seen. */
  dismissError(): void;
}
