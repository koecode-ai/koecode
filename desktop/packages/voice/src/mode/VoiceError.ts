import type { ActionProblem } from "@koe/state";

/**
 * What the bar offers beside a failure: `microphonePrivacy`, the system's privacy settings of the microphone (macOS,
 * where the user denied the app the microphone).
 */
export type VoiceErrorHelp = "microphonePrivacy";

/**
 * A failure voice mode shows in its bar (Android's `VoiceError` of `VoiceUiState.kt`): one of the voice services,
 * already in words (localized by `SpokenPhrases.describe` or by the machine), or an action on the session (send,
 * answer, cancel) that did not go through, told as the chat tells it.
 */
export type VoiceError =
  | { readonly kind: "message"; readonly text: string; readonly help?: VoiceErrorHelp }
  | { readonly kind: "action"; readonly problem: ActionProblem };

export const VoiceError = {
  message: (text: string, help?: VoiceErrorHelp): VoiceError => (help === undefined ? { kind: "message", text } : { kind: "message", text, help }),
  action: (problem: ActionProblem): VoiceError => ({ kind: "action", problem }),
};
