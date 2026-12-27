import type { VoiceController } from "../fsm/VoiceController";

/**
 * The agent and session half of the voice effects (the other half of Swift's `VoiceServicesAdapter`): what
 * {@link VoiceAudioAdapter} cannot do because it needs the sessions, the agent or the interface. Voice mode in the app
 * implements it.
 *
 * Called on the voice loop, from the effects of `controller`: the voice machine of one session. Never send an event
 * to `controller` from inside a call: post it to the voice loop (the controller is in the middle of a transition). The
 * adapter only forwards {@link sendToAgent} and {@link keepDictation} for a controller that is not the active one
 * (the phrase of a session left halfway, Swift's `onSpeechInterruptedBySessionSwitch`); every other call comes from the active controller.
 *
 * Android's `adapter/AgentEffects.kt`.
 */
export interface AgentEffects {
  /** `SendToAgent`: the user's transcribed phrase goes to the agent of `controller`'s session. */
  sendToAgent(controller: VoiceController, text: string): void;

  /**
   * `KeepDictation`: the user's phrase, dictated while a request waits in `controller`'s session that it does not answer,
   * cannot go now: it waits in its text field.
   */
  keepDictation(controller: VoiceController, text: string): void;

  /** `SendPermissionResponse`: answer the permission `requestId` of `controller`'s session, and no other. */
  sendPermissionResponse(controller: VoiceController, granted: boolean, always: boolean, requestId: string | null): void;

  /**
   * `ProcessPermissionTranscription`: `text` may answer the pending permission (yes, no, always, an option of a
   * question). The implementation parses it ({@link SpokenAnswers}) and posts the matching `UserRespondedPermission`
   * to `controller`, or asks again.
   */
  processPermissionTranscription(controller: VoiceController, text: string): void;

  /** `CancelAgentOperation`: cancel what the agent of `controller`'s session is doing. */
  cancelAgentOperation(controller: VoiceController): void;

  /** `NotifyLiveActivity`: update the voice notice. */
  notifyLiveActivity(controller: VoiceController, state: string, message: string | null): void;

  /** `ShowError`: show `message` to the user. */
  showError(controller: VoiceController, message: string): void;

  /**
   * What `SpeakPermissionPrompt` reads aloud: the localized question for `tool`, or the current question of the agent
   * with its numbered options (Swift: `VoiceLocalization.permissionMessage`).
   */
  permissionPrompt(controller: VoiceController, tool: string, allowAlways: boolean): string;

  /** What `SpeakCompactingMessage` reads aloud (Swift: `VoiceLocalization.compactingSession`). */
  compactingMessage(controller: VoiceController): string;
}
