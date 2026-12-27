import type { PcmClip } from "../audio/PcmClip";
import { payloadEquals } from "./VoiceEvent";

/**
 * What a transition asks the voice services to do, in order (Swift's `VoiceSideEffect`). The controller hands them
 * to its `VoiceEffectHandler`; the adapter runs them. Equal by payload, as in Swift ({@link voiceEffectEquals}).
 *
 * Kotlin's sealed interface as a union tagged by `kind`, built like `VoiceEvent`: constants for the effects without
 * payload, builders for the others.
 *
 * Android's `fsm/VoiceEffect.kt`.
 */
export type VoiceEffect =
  // Services
  /** Load every voice service (VAD, ASR, TTS). */
  | { readonly kind: "InitializeServices" }
  /** Stop every service and free its resources. */
  | { readonly kind: "StopAllServices" }
  /** Stop the services without unloading the models (a temporary pause). */
  | { readonly kind: "PauseAllServices" }
  // VAD
  /** Start capturing audio and the VAD. */
  | { readonly kind: "StartVad" }
  /** Pause the VAD (audio is still captured). */
  | { readonly kind: "PauseVad" }
  /** Resume the VAD. */
  | { readonly kind: "ResumeVad" }
  /** Tune the VAD for short answers (permissions). */
  | { readonly kind: "ConfigureVadForPermission" }
  /** Restore the VAD's normal tuning. */
  | { readonly kind: "ConfigureVadNormal" }
  // ASR
  /** Transcribe the captured utterance. */
  | { readonly kind: "TranscribeAudio"; readonly audio: PcmClip }
  // TTS
  /** Read a reply aloud. */
  | { readonly kind: "SpeakResponse"; readonly text: string }
  /** Read a permission prompt aloud. */
  | { readonly kind: "SpeakPermissionPrompt"; readonly tool: string; readonly allowAlways: boolean }
  /** Stop TTS at once. */
  | { readonly kind: "StopTts" }
  /** Hold the TTS where it is (the user talked over it). */
  | { readonly kind: "PauseTts" }
  /** Go on from where `PauseTts` held it. */
  | { readonly kind: "ResumeTts" }
  /** Say that the agent is compacting. */
  | { readonly kind: "SpeakCompactingMessage" }
  | { readonly kind: "SpeakUnsentNotice" }
  // Feedback
  /** Play the "ready to listen" tone. */
  | { readonly kind: "PlayReadyTone" }
  /** Play the "message sent" tone. */
  | { readonly kind: "PlaySentTone" }
  /** Play the tool tone. */
  | { readonly kind: "PlayToolTone" }
  /** Play the error tone. */
  | { readonly kind: "PlayErrorTone" }
  /** Play the processing tone (a reminder that the agent is working). */
  | { readonly kind: "PlayProcessingTone" }
  /** Start watching the silence for the processing tone. */
  | { readonly kind: "StartProcessingFeedback" }
  /** Stop watching the silence. */
  | { readonly kind: "StopProcessingFeedback" }
  /** Processing started (resets the silence counter). */
  | { readonly kind: "MarkProcessingStarted" }
  /** A message was sent (resets the silence counter). */
  | { readonly kind: "MarkMessageSent" }
  // Agent
  /** Send the transcription to the agent. */
  | { readonly kind: "SendToAgent"; readonly text: string }
  /**
   * Leave the transcription in the session's text field: a request of the agent waits that it does not answer, and it
   * cannot go now. An agent whose prompts are typed in its terminal has the permission's dialog
   * there, which would take the text and its Enter for the answer.
   */
  | { readonly kind: "KeepDictation"; readonly text: string }
  /** Send the answer to the permission `requestId`. */
  | { readonly kind: "SendPermissionResponse"; readonly granted: boolean; readonly always: boolean; readonly requestId: string | null }
  /**
   * Take a transcription as a possible answer to the pending permission: the adapter parses it and sends the
   * matching event back.
   */
  | { readonly kind: "ProcessPermissionTranscription"; readonly text: string }
  /** Cancel the agent's current operation. */
  | { readonly kind: "CancelAgentOperation" }
  // UI
  /** Update the voice notification (Swift's Live Activity). */
  | { readonly kind: "NotifyLiveActivity"; readonly state: string; readonly message: string | null }
  /** Show an error to the user. */
  | { readonly kind: "ShowError"; readonly message: string };

/** The tag of every effect. */
export type VoiceEffectKind = VoiceEffect["kind"];

/** The effect of kind `K`. */
export type VoiceEffectOf<K extends VoiceEffectKind> = Extract<VoiceEffect, { kind: K }>;

function constant<K extends VoiceEffectKind>(kind: K): VoiceEffectOf<K> {
  return Object.freeze({ kind }) as VoiceEffectOf<K>;
}

/** The effects: a constant for each one without payload, a builder for each one with. */
export const VoiceEffect = {
  // Services
  InitializeServices: constant("InitializeServices"),
  StopAllServices: constant("StopAllServices"),
  PauseAllServices: constant("PauseAllServices"),
  // VAD
  StartVad: constant("StartVad"),
  PauseVad: constant("PauseVad"),
  ResumeVad: constant("ResumeVad"),
  ConfigureVadForPermission: constant("ConfigureVadForPermission"),
  ConfigureVadNormal: constant("ConfigureVadNormal"),
  // ASR
  TranscribeAudio: (audio: PcmClip): VoiceEffectOf<"TranscribeAudio"> => ({ kind: "TranscribeAudio", audio }),
  // TTS
  SpeakResponse: (text: string): VoiceEffectOf<"SpeakResponse"> => ({ kind: "SpeakResponse", text }),
  SpeakPermissionPrompt: (tool: string, allowAlways: boolean): VoiceEffectOf<"SpeakPermissionPrompt"> => ({
    kind: "SpeakPermissionPrompt",
    tool,
    allowAlways,
  }),
  StopTts: constant("StopTts"),
  PauseTts: constant("PauseTts"),
  ResumeTts: constant("ResumeTts"),
  SpeakUnsentNotice: constant("SpeakUnsentNotice"),
  SpeakCompactingMessage: constant("SpeakCompactingMessage"),
  // Feedback
  PlayReadyTone: constant("PlayReadyTone"),
  PlaySentTone: constant("PlaySentTone"),
  PlayToolTone: constant("PlayToolTone"),
  PlayErrorTone: constant("PlayErrorTone"),
  PlayProcessingTone: constant("PlayProcessingTone"),
  StartProcessingFeedback: constant("StartProcessingFeedback"),
  StopProcessingFeedback: constant("StopProcessingFeedback"),
  MarkProcessingStarted: constant("MarkProcessingStarted"),
  MarkMessageSent: constant("MarkMessageSent"),
  // Agent
  SendToAgent: (text: string): VoiceEffectOf<"SendToAgent"> => ({ kind: "SendToAgent", text }),
  KeepDictation: (text: string): VoiceEffectOf<"KeepDictation"> => ({ kind: "KeepDictation", text }),
  SendPermissionResponse: (granted: boolean, always: boolean, requestId: string | null): VoiceEffectOf<"SendPermissionResponse"> => ({
    kind: "SendPermissionResponse",
    granted,
    always,
    requestId,
  }),
  ProcessPermissionTranscription: (text: string): VoiceEffectOf<"ProcessPermissionTranscription"> => ({
    kind: "ProcessPermissionTranscription",
    text,
  }),
  CancelAgentOperation: constant("CancelAgentOperation"),
  // UI
  NotifyLiveActivity: (state: string, message: string | null): VoiceEffectOf<"NotifyLiveActivity"> => ({
    kind: "NotifyLiveActivity",
    state,
    message,
  }),
  ShowError: (message: string): VoiceEffectOf<"ShowError"> => ({ kind: "ShowError", message }),
} as const;

/** Grouping of the effects for the debug log (Kotlin's `VoiceEffect.Category`, with its tags). */
export const VoiceEffectCategory = {
  Services: "SVC",
  Vad: "VAD",
  Asr: "ASR",
  Tts: "TTS",
  Feedback: "AUDIO",
  Agent: "AGENT",
  Ui: "UI",
} as const;
export type VoiceEffectCategory = (typeof VoiceEffectCategory)[keyof typeof VoiceEffectCategory];

interface EffectInfo {
  readonly category: VoiceEffectCategory;
  /** Swift's `shortName`, the same strings. */
  readonly shortName: string;
  /** Whether running it may take a while. */
  readonly isAsync: boolean;
}

const C = VoiceEffectCategory;
const INFO: { readonly [K in VoiceEffectKind]: EffectInfo } = {
  InitializeServices: { category: C.Services, shortName: "initServices", isAsync: true },
  StopAllServices: { category: C.Services, shortName: "stopAll", isAsync: false },
  PauseAllServices: { category: C.Services, shortName: "pauseAll", isAsync: false },
  StartVad: { category: C.Vad, shortName: "startVAD", isAsync: false },
  PauseVad: { category: C.Vad, shortName: "pauseVAD", isAsync: false },
  ResumeVad: { category: C.Vad, shortName: "resumeVAD", isAsync: false },
  ConfigureVadForPermission: { category: C.Vad, shortName: "vadPermission", isAsync: false },
  ConfigureVadNormal: { category: C.Vad, shortName: "vadNormal", isAsync: false },
  TranscribeAudio: { category: C.Asr, shortName: "transcribe", isAsync: true },
  SpeakResponse: { category: C.Tts, shortName: "speak", isAsync: true },
  SpeakPermissionPrompt: { category: C.Tts, shortName: "speakPermission", isAsync: true },
  StopTts: { category: C.Tts, shortName: "stopTTS", isAsync: false },
  PauseTts: { category: C.Tts, shortName: "pauseTTS", isAsync: false },
  ResumeTts: { category: C.Tts, shortName: "resumeTTS", isAsync: false },
  SpeakUnsentNotice: { category: C.Tts, shortName: "speakUnsent", isAsync: false },
  SpeakCompactingMessage: { category: C.Tts, shortName: "speakCompacting", isAsync: false },
  PlayReadyTone: { category: C.Feedback, shortName: "readyTone", isAsync: true },
  PlaySentTone: { category: C.Feedback, shortName: "sentTone", isAsync: false },
  PlayToolTone: { category: C.Feedback, shortName: "toolTone", isAsync: false },
  PlayErrorTone: { category: C.Feedback, shortName: "errorTone", isAsync: false },
  PlayProcessingTone: { category: C.Feedback, shortName: "processingTone", isAsync: false },
  StartProcessingFeedback: { category: C.Feedback, shortName: "startProcFeedback", isAsync: false },
  StopProcessingFeedback: { category: C.Feedback, shortName: "stopProcFeedback", isAsync: false },
  MarkProcessingStarted: { category: C.Feedback, shortName: "markProcessing", isAsync: false },
  MarkMessageSent: { category: C.Feedback, shortName: "markSent", isAsync: false },
  SendToAgent: { category: C.Agent, shortName: "sendAgent", isAsync: false },
  KeepDictation: { category: C.Agent, shortName: "keepDictation", isAsync: false },
  SendPermissionResponse: { category: C.Agent, shortName: "permissionResp", isAsync: false },
  ProcessPermissionTranscription: { category: C.Agent, shortName: "processPermTrans", isAsync: false },
  CancelAgentOperation: { category: C.Agent, shortName: "cancelAgent", isAsync: false },
  NotifyLiveActivity: { category: C.Ui, shortName: "liveActivity", isAsync: false },
  ShowError: { category: C.Ui, shortName: "showError", isAsync: false },
};

/** The grouping of `effect` for the debug log. */
export function voiceEffectCategory(effect: VoiceEffect): VoiceEffectCategory {
  return INFO[effect.kind].category;
}

/** The short name of `effect` for the debug log (Swift's `shortName`). */
export function voiceEffectShortName(effect: VoiceEffect): string {
  return INFO[effect.kind].shortName;
}

/** Whether running `effect` may take a while. */
export function voiceEffectIsAsync(effect: VoiceEffect): boolean {
  return INFO[effect.kind].isAsync;
}

/** Swift's `==` of two effects: the same kind and the same payload (a `PcmClip` by content). */
export function voiceEffectEquals(a: VoiceEffect, b: VoiceEffect): boolean {
  return a.kind === b.kind && payloadEquals(a, b);
}
