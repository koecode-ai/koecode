import { PcmClip } from "../audio/PcmClip";

/**
 * The inputs of the voice state machine, the only way to change its state (Swift's `VoiceConversationEvent`).
 *
 * Kotlin's sealed interface as a union tagged by `kind`: the events without payload are constants
 * (`VoiceEvent.UserActivatedVoice`), the others are built by a function of the same name
 * (`VoiceEvent.ToolStarted("Read")`). Equality is Swift's ({@link voiceEventEquals}): by payload, except
 * `ToolFinished`, whose tool and tool use id are ignored.
 *
 * Android's `fsm/VoiceEvent.kt`.
 */
export type VoiceEvent =
  // User
  /** The user turned voice mode on. */
  | { readonly kind: "UserActivatedVoice" }
  /** The user turned voice mode off. */
  | { readonly kind: "UserDeactivatedVoice" }
  /** The user toggled the mic mute (the new value is already in the snapshot). */
  | { readonly kind: "UserToggledMute" }
  /** The user muted or unmuted the speaker. */
  | { readonly kind: "UserToggledSpeakerMute"; readonly muted: boolean }
  /** The user skipped the reply being read. */
  | { readonly kind: "UserSkippedTts" }
  /** The user answered by voice the permission `requestId`, the one they heard: any other one ignores it. */
  | { readonly kind: "UserRespondedPermission"; readonly granted: boolean; readonly always: boolean; readonly requestId: string | null }
  /**
   * The permission or question `requestId` was answered and its answer already sent (a card's button, or the last part
   * of a question): the machine only stops waiting for it.
   */
  | { readonly kind: "PermissionAnswerSent"; readonly granted: boolean; readonly requestId: string | null }
  /** The user cancelled the current operation. */
  | { readonly kind: "UserCancelled" }
  /** The user sent a prompt (by text or voice). */
  | { readonly kind: "UserPromptSubmitted" }
  // Services
  /** The voice services (VAD, ASR) are loaded. */
  | { readonly kind: "ServicesReady" }
  /** The services failed to load. */
  | { readonly kind: "InitializationFailed"; readonly error: string }
  /** The ready tone finished playing. */
  | { readonly kind: "ReadyToneCompleted" }
  /** The VAD heard speech start. */
  | { readonly kind: "SpeechStarted" }
  /** The user talked over Koe (barge-in): the engine heard enough speech while the TTS sounded, the utterance open. */
  | { readonly kind: "UserBargedIn" }
  /** The VAD heard speech end (silence), with the utterance. */
  | { readonly kind: "SpeechEnded"; readonly audio: PcmClip }
  /**
   * The speech heard since `SpeechStarted` was dropped before it became an utterance (too short, or our own audio
   * started under it): no `SpeechEnded` will come.
   */
  | { readonly kind: "SpeechDiscarded" }
  /**
   * The recognizer finished. `bargeIn`: what the words of an utterance that talked over Koe mean (the adapter's
   * `bargeInIntent`), null for any other.
   */
  | { readonly kind: "TranscriptionCompleted"; readonly text: string; readonly bargeIn: BargeInIntent | null }
  /** The recognizer failed. */
  | { readonly kind: "TranscriptionFailed"; readonly error: string }
  /** Audio was interrupted (another app took the mic, or the capture died silently). */
  | { readonly kind: "AudioInterrupted" }
  /** Audio came back after an interruption. */
  | { readonly kind: "AudioRecovered" }
  /**
   * Recovering the audio failed for good (retries exhausted, or the mic held by another app). Without it the
   * machine waited for `AudioRecovered` forever with a dead mic.
   */
  | { readonly kind: "AudioRecoveryFailed"; readonly reason: string }
  /** TTS started speaking. */
  | { readonly kind: "TtsStartedSpeaking" }
  /** The speech sounded to its end. */
  | { readonly kind: "TtsFinishedSpeaking" }
  /** The speech started and ended before its end: the audio cut it, or a sentence could not be synthesized. */
  | { readonly kind: "TtsCut" }
  /** The speech will not start. */
  | { readonly kind: "TtsFailed"; readonly error: string }
  /** The user has been quiet long enough to read the held replies. */
  | { readonly kind: "HeldResponsesFlushDue" }
  // Agent
  /** The agent started working. */
  | { readonly kind: "AgentProcessingStarted" }
  /**
   * The turn about to start was not opened by the user (a background task notification or a message from another
   * session). Comes right before its `AgentProcessingStarted`.
   */
  | { readonly kind: "BackgroundTurnStarted" }
  /** The agent finished working (with no reply to read). */
  | { readonly kind: "PermissionCleared" }
  /**
   * The question `requestId`, of several parts, moved to its next one: the part read was answered by voice, on its card
   * or on another device. The next part is a prompt the user has not heard.
   */
  | { readonly kind: "NextQuestionPart"; readonly requestId: string }
  | { readonly kind: "AgentProcessingFinished" }
  /**
   * A prompt of the user's will never reach the agent: the engine refused it, or the outbox gave it up (its delivery
   * is `failed`). No turn comes for it, so the wait ends.
   */
  | { readonly kind: "PromptNotSent" }
  /** The agent asks for a permission. */
  | {
      readonly kind: "AgentRequestedPermission";
      readonly tool: string;
      readonly message: string | null;
      readonly allowAlways: boolean;
    }
  /**
   * The agent sent a reply to read aloud. `itemId` is the engine's id of its chat item, by which the app knows a reply
   * voice already took (`VoiceCoordinator`'s heard mark); the table does not read it.
   */
  | { readonly kind: "AgentResponseReceived"; readonly text: string; readonly itemId: string | null }
  /** The agent started compacting. */
  | { readonly kind: "AgentCompactingStarted" }
  /** The agent finished compacting. */
  | { readonly kind: "AgentCompactingFinished" }
  /** The agent started running a tool. */
  | { readonly kind: "ToolStarted"; readonly tool: string }
  /**
   * The agent finished running a tool. Every `ToolFinished` equals every other, as in Swift, where the tool name and
   * tool use id are ignored by `==`.
   */
  | { readonly kind: "ToolFinished"; readonly tool: string; readonly toolUseId: string | null }
  // System
  /** The session is connected and ready. */
  | { readonly kind: "SessionReady" }
  /** The user moved to another session: a silent move to a stable state, with no sounds. */
  | { readonly kind: "SessionSuspended" }
  /** The user came back to this session: paused services resume. */
  | { readonly kind: "SessionResumed" }
  /** The session disconnected or closed. */
  | { readonly kind: "SessionEnded" }
  /** A recoverable system error. */
  | { readonly kind: "SystemError"; readonly message: string }
  /** The user asked to retry after an error. */
  | { readonly kind: "RetryRequested" };

/**
 * What an utterance that talked over Koe means: Koe's own echo or a filler (Koe goes on), a word asking it to be
 * quiet (it stops, as a skip), or the user's next message (it stops and the message is sent).
 */
export type BargeInIntent = "echo" | "stop" | "message";

/** The tag of every event. */
export type VoiceEventKind = VoiceEvent["kind"];

/** The event of kind `K`. */
export type VoiceEventOf<K extends VoiceEventKind> = Extract<VoiceEvent, { kind: K }>;

function constant<K extends VoiceEventKind>(kind: K): VoiceEventOf<K> {
  return Object.freeze({ kind }) as VoiceEventOf<K>;
}

/** The events: a constant for each one without payload, a builder for each one with. */
export const VoiceEvent = {
  // User
  UserActivatedVoice: constant("UserActivatedVoice"),
  UserDeactivatedVoice: constant("UserDeactivatedVoice"),
  UserToggledMute: constant("UserToggledMute"),
  UserToggledSpeakerMute: (muted: boolean): VoiceEventOf<"UserToggledSpeakerMute"> => ({
    kind: "UserToggledSpeakerMute",
    muted,
  }),
  UserSkippedTts: constant("UserSkippedTts"),
  UserRespondedPermission: (granted: boolean, always: boolean, requestId: string | null): VoiceEventOf<"UserRespondedPermission"> => ({
    kind: "UserRespondedPermission",
    granted,
    always,
    requestId,
  }),
  PermissionAnswerSent: (granted: boolean, requestId: string | null): VoiceEventOf<"PermissionAnswerSent"> => ({
    kind: "PermissionAnswerSent",
    granted,
    requestId,
  }),
  UserCancelled: constant("UserCancelled"),
  UserPromptSubmitted: constant("UserPromptSubmitted"),
  // Services
  ServicesReady: constant("ServicesReady"),
  InitializationFailed: (error: string): VoiceEventOf<"InitializationFailed"> => ({ kind: "InitializationFailed", error }),
  ReadyToneCompleted: constant("ReadyToneCompleted"),
  SpeechStarted: constant("SpeechStarted"),
  UserBargedIn: constant("UserBargedIn"),
  SpeechDiscarded: constant("SpeechDiscarded"),
  SpeechEnded: (audio: PcmClip): VoiceEventOf<"SpeechEnded"> => ({ kind: "SpeechEnded", audio }),
  TranscriptionCompleted: (text: string, bargeIn: BargeInIntent | null = null): VoiceEventOf<"TranscriptionCompleted"> => ({
    kind: "TranscriptionCompleted",
    text,
    bargeIn,
  }),
  TranscriptionFailed: (error: string): VoiceEventOf<"TranscriptionFailed"> => ({ kind: "TranscriptionFailed", error }),
  AudioInterrupted: constant("AudioInterrupted"),
  AudioRecovered: constant("AudioRecovered"),
  AudioRecoveryFailed: (reason: string): VoiceEventOf<"AudioRecoveryFailed"> => ({ kind: "AudioRecoveryFailed", reason }),
  TtsStartedSpeaking: constant("TtsStartedSpeaking"),
  TtsFinishedSpeaking: constant("TtsFinishedSpeaking"),
  TtsCut: constant("TtsCut"),
  TtsFailed: (error: string): VoiceEventOf<"TtsFailed"> => ({ kind: "TtsFailed", error }),
  HeldResponsesFlushDue: constant("HeldResponsesFlushDue"),
  // Agent
  AgentProcessingStarted: constant("AgentProcessingStarted"),
  BackgroundTurnStarted: constant("BackgroundTurnStarted"),
  PermissionCleared: constant("PermissionCleared"),
  NextQuestionPart: (requestId: string): VoiceEventOf<"NextQuestionPart"> => ({ kind: "NextQuestionPart", requestId }),
  AgentProcessingFinished: constant("AgentProcessingFinished"),
  PromptNotSent: constant("PromptNotSent"),
  AgentRequestedPermission: (
    tool: string,
    message: string | null,
    allowAlways: boolean,
  ): VoiceEventOf<"AgentRequestedPermission"> => ({ kind: "AgentRequestedPermission", tool, message, allowAlways }),
  AgentResponseReceived: (text: string, itemId: string | null = null): VoiceEventOf<"AgentResponseReceived"> => ({
    kind: "AgentResponseReceived",
    text,
    itemId,
  }),
  AgentCompactingStarted: constant("AgentCompactingStarted"),
  AgentCompactingFinished: constant("AgentCompactingFinished"),
  ToolStarted: (tool: string): VoiceEventOf<"ToolStarted"> => ({ kind: "ToolStarted", tool }),
  ToolFinished: (tool: string, toolUseId: string | null = null): VoiceEventOf<"ToolFinished"> => ({
    kind: "ToolFinished",
    tool,
    toolUseId,
  }),
  // System
  SessionReady: constant("SessionReady"),
  SessionSuspended: constant("SessionSuspended"),
  SessionResumed: constant("SessionResumed"),
  SessionEnded: constant("SessionEnded"),
  SystemError: (message: string): VoiceEventOf<"SystemError"> => ({ kind: "SystemError", message }),
  RetryRequested: constant("RetryRequested"),
} as const;

/** Grouping of the events for the debug log (Kotlin's `VoiceEvent.Category`, with its tags). */
export const VoiceEventCategory = { User: "USER", Services: "SVC", Agent: "AGENT", System: "SYS" } as const;
export type VoiceEventCategory = (typeof VoiceEventCategory)[keyof typeof VoiceEventCategory];

/** The grouping of `event` for the debug log. */
export function voiceEventCategory(event: VoiceEvent): VoiceEventCategory {
  switch (event.kind) {
    case "UserActivatedVoice":
    case "UserDeactivatedVoice":
    case "UserToggledMute":
    case "UserToggledSpeakerMute":
    case "UserSkippedTts":
    case "UserRespondedPermission":
    case "PermissionAnswerSent":
    case "UserCancelled":
    case "UserPromptSubmitted":
      return VoiceEventCategory.User;
    case "ServicesReady":
    case "InitializationFailed":
    case "ReadyToneCompleted":
    case "SpeechStarted":
    case "UserBargedIn":
    case "SpeechEnded":
    case "SpeechDiscarded":
    case "TranscriptionCompleted":
    case "TranscriptionFailed":
    case "AudioInterrupted":
    case "AudioRecovered":
    case "AudioRecoveryFailed":
    case "TtsStartedSpeaking":
    case "TtsFinishedSpeaking":
    case "TtsCut":
    case "TtsFailed":
    case "HeldResponsesFlushDue":
      return VoiceEventCategory.Services;
    case "AgentProcessingStarted":
    case "BackgroundTurnStarted":
    case "NextQuestionPart":
    case "PermissionCleared":
    case "AgentProcessingFinished":
    case "PromptNotSent":
    case "AgentRequestedPermission":
    case "AgentResponseReceived":
    case "AgentCompactingStarted":
    case "AgentCompactingFinished":
    case "ToolStarted":
    case "ToolFinished":
      return VoiceEventCategory.Agent;
    case "SessionReady":
    case "SessionSuspended":
    case "SessionResumed":
    case "SessionEnded":
    case "SystemError":
    case "RetryRequested":
      return VoiceEventCategory.System;
  }
}

/** The short name of `event` for the debug log (Swift's `shortName`, the same strings). */
export function voiceEventShortName(event: VoiceEvent): string {
  switch (event.kind) {
    case "UserActivatedVoice":
      return "user.activate";
    case "UserDeactivatedVoice":
      return "user.deactivate";
    case "UserToggledMute":
      return "user.toggleMute";
    case "UserToggledSpeakerMute":
      return `user.speakerMute(${event.muted})`;
    case "UserSkippedTts":
      return "user.skipTTS";
    case "UserRespondedPermission":
      return `user.permission(${event.granted ? (event.always ? "always" : "yes") : "no"})`;
    case "PermissionAnswerSent":
      return `user.permissionSent(${event.granted ? "yes" : "no"})`;
    case "UserCancelled":
      return "user.cancel";
    case "UserPromptSubmitted":
      return "user.promptSent";
    case "ServicesReady":
      return "svc.ready";
    case "InitializationFailed":
      return "svc.initFailed";
    case "ReadyToneCompleted":
      return "svc.readyTone";
    case "SpeechStarted":
      return "svc.speechStart";
    case "UserBargedIn":
      return "svc.bargeIn";
    case "SpeechEnded":
      return "svc.speechEnd";
    case "SpeechDiscarded":
      return "svc.speechDiscarded";
    case "TranscriptionCompleted":
      return "svc.transcribed";
    case "TranscriptionFailed":
      return "svc.transcribeFailed";
    case "AudioInterrupted":
      return "svc.audioInterrupted";
    case "AudioRecovered":
      return "svc.audioRecovered";
    case "AudioRecoveryFailed":
      return "svc.audioRecoveryFailed";
    case "TtsStartedSpeaking":
      return "svc.ttsStart";
    case "TtsFinishedSpeaking":
      return "svc.ttsEnd";
    case "TtsCut":
      return "svc.ttsCut";
    case "TtsFailed":
      return "svc.ttsFailed";
    case "HeldResponsesFlushDue":
      return "svc.flushHeld";
    case "AgentProcessingStarted":
      return "agent.procStart";
    case "BackgroundTurnStarted":
      return "agent.backgroundTurn";
    case "AgentProcessingFinished":
      return "agent.procEnd";
    case "NextQuestionPart":
      return "agent.nextQuestionPart";
    case "PermissionCleared":
      return "agent.permissionCleared";
    case "PromptNotSent":
      return "agent.promptNotSent";
    case "AgentRequestedPermission":
      return "agent.permission";
    case "AgentResponseReceived":
      return "agent.response";
    case "AgentCompactingStarted":
      return "agent.compactStart";
    case "AgentCompactingFinished":
      return "agent.compactEnd";
    case "ToolStarted":
      return `agent.tool(${event.tool})`;
    case "ToolFinished":
      return `agent.toolEnd(${event.tool})`;
    case "SessionReady":
      return "sys.sessionReady";
    case "SessionSuspended":
      return "sys.sessionSuspend";
    case "SessionResumed":
      return "sys.sessionResume";
    case "SessionEnded":
      return "sys.sessionEnd";
    case "SystemError":
      return "sys.error";
    case "RetryRequested":
      return "sys.retry";
  }
}

/**
 * Swift's `==` of two events: the same kind and the same payload (a `PcmClip` by content), except `ToolFinished`,
 * which equals every other `ToolFinished`.
 */
export function voiceEventEquals(a: VoiceEvent, b: VoiceEvent): boolean {
  if (a.kind !== b.kind) return false;
  if (a.kind === "ToolFinished") return true;
  return payloadEquals(a, b);
}

/** The same fields with equal values: a `PcmClip` by content, the rest by `===`. Shared with the effects. */
export function payloadEquals(a: object, b: object): boolean {
  const left = a as Record<string, unknown>;
  const right = b as Record<string, unknown>;
  const keys = Object.keys(left);
  if (keys.length !== Object.keys(right).length) return false;
  return keys.every((key) => {
    const x = left[key];
    const y = right[key];
    return x instanceof PcmClip ? x.equals(y) : Object.is(x, y);
  });
}
