import type { TextKey } from "@koe/texts";
import type { VoiceAudioFailure } from "../adapter/VoiceAudioTypes";
import { AudioRouteFailureMessage } from "../route/AudioRouteEffect";

/**
 * The text keys of the failures of the voice services, shown in the voice bar in the interface's language. Each code
 * has its own text, and an unknown one the generic {@link VOICE_FAILURE_UNKNOWN}. The texts are the common catalog's
 * (../assets/texts).
 */

/** The text of a failure whose code this app does not know. */
export const VOICE_FAILURE_UNKNOWN: TextKey = "voice_failure_unknown";

/** Each failure the adapter reports ({@link VoiceAudioFailure}), by its code, other than the route's and the capture's. */
export const AUDIO_FAILURE_KEYS: Readonly<Record<Exclude<VoiceAudioFailure["code"], AudioRouteFailureMessage | "capture_refused">, TextKey>> = {
  no_recognizer: "voice_no_recognizer",
  recognizer_failed: "voice_init_failed",
  vad_failed: "voice_vad_failed",
  transcription_timeout: "voice_transcription_timeout",
  transcription_failed: "could_not_transcribe",
};

/** Each failure of the audio route (Swift's `notifyRecoveryFailed` handler). */
export const ROUTE_FAILURE_KEYS: Readonly<Record<AudioRouteFailureMessage, TextKey>> = {
  [AudioRouteFailureMessage.MicInUseByOtherApp]: "mic_in_use_by_other_app",
  [AudioRouteFailureMessage.AudioRecoveryFailed]: "voice_audio_recovery_failed",
  [AudioRouteFailureMessage.MicPermissionRevoked]: "no_mic_permission",
};

/** Why the engine could not capture (`captureFailed.code`, the crate's `CaptureErrorKind::code`). */
export const CAPTURE_FAILURE_KEYS: Readonly<Record<string, TextKey>> = {
  no_device: "voice_capture_no_device",
  permission_denied: "voice_capture_permission_denied",
  busy: "voice_capture_busy",
  device_lost: "voice_capture_device_lost",
  server_lost: "voice_capture_server_lost",
  failed: "voice_capture_failed",
};

/** The text of a failed download of a model: each takes the model's name. */
export type ModelFailureKey = "voice_model_failed_network" | "voice_model_failed_checksum" | "voice_model_failed_storage" | "voice_model_failed_disk_full";

/** Why a model's download failed (`ModelState.failed.error`, the crate's `ModelError::code`); `{0}` names the model. */
export const MODEL_FAILURE_KEYS: Readonly<Record<string, ModelFailureKey>> = {
  network: "voice_model_failed_network",
  checksum: "voice_model_failed_checksum",
  storage: "voice_model_failed_storage",
  disk_full: "voice_model_failed_disk_full",
};

function own<T>(table: Readonly<Record<string, T>>, key: string): T | undefined {
  return Object.prototype.hasOwnProperty.call(table, key) ? table[key] : undefined;
}

/** The text key of a failure of the adapter or of the route; the generic one for a code this app does not know. */
export function voiceFailureKey(failure: VoiceAudioFailure | { readonly code: string }): TextKey {
  if ("route" in failure) return own(ROUTE_FAILURE_KEYS, failure.code) ?? VOICE_FAILURE_UNKNOWN;
  // A capture the user started and the microphone refused: the engine's reason (CAPTURE_FAILURE_KEYS).
  if ("capture" in failure) return captureFailureKey(failure.capture);
  return own(AUDIO_FAILURE_KEYS, failure.code) ?? VOICE_FAILURE_UNKNOWN;
}

/** The text key of why the engine could not capture; the generic one for a code this app does not know. */
export function captureFailureKey(code: string): TextKey {
  return own(CAPTURE_FAILURE_KEYS, code) ?? VOICE_FAILURE_UNKNOWN;
}

/** The text key of why a model's download failed; the network's (retrying resumes) for an unknown code. */
export function modelFailureKey(code: string): ModelFailureKey {
  return own(MODEL_FAILURE_KEYS, code) ?? "voice_model_failed_network";
}
