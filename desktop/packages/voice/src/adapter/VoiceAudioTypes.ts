import type { AudioRouteFailureMessage } from "../route/AudioRouteEffect";

/** The recognizers the user can choose from: on the desktop, Parakeet only. Its stable id. */
export type RecognizerChoice = "parakeet";

/** Whether the recognizer reports words before the utterance ends. */
export const supportsPartialTranscription: Readonly<Record<RecognizerChoice, boolean>> = {
  parakeet: false,
};

/** Whether a recognizer can transcribe a language here and now (the crate's `RecognizerAvailability`). */
export type RecognizerAvailability =
  | { readonly kind: "Ready" }
  | { readonly kind: "NeedsLanguagePack" }
  | { readonly kind: "NeedsModel" }
  | { readonly kind: "Unsupported"; readonly reason: string };

/** Which recognizer voice mode uses, and why (the crate's `RecognizerResolution`). */
export type RecognizerResolution =
  | { readonly kind: "Use"; readonly recognizer: RecognizerChoice; readonly isFallback: boolean }
  | {
      readonly kind: "NoRecognizer";
      /** What each recognizer lacks, by id. */
      readonly availability: Readonly<Record<string, RecognizerAvailability>>;
    };

/** What voice mode picked when it started: the recognizer, or null when none can run. */
export interface RecognizerSelection {
  readonly recognizer: RecognizerChoice | null;
  readonly resolution: RecognizerResolution;
}

/** The user's speech settings (the crate's `SpeechSettings`): voice and speed, 0.5–2.0, 1.0 by default. */
export interface SpeechSettings {
  /** BCP 47 tag; null: the adapter's language. */
  readonly locale: string | null;
  /** A voice of the catalog (`TtsVoice.id`); null: the first one of the language. */
  readonly voiceId: string | null;
  readonly speed: number;
}

/** The user's tone settings (the crate's `ToneSettings`): a master switch and three volumes, 0–1. */
export interface ToneSettings {
  readonly enabled: boolean;
  readonly feedbackVolume: number;
  readonly toolVolume: number;
  readonly processingVolume: number;
}

export const ToneSettings = {
  /** The iPhone's defaults. */
  Default: Object.freeze({ enabled: true, feedbackVolume: 0.8, toolVolume: 0.7, processingVolume: 0.7 }) as ToneSettings,
} as const;

/** The feedback tones the adapter plays (the crate's `Tone`). */
export const Tone = {
  Ready: "ready",
  Sent: "sent",
  Tool: "tool",
  Processing: "processing",
  /** Another session finished, in voice mode (the crate's `SessionDone`). */
  SessionDone: "sessiondone",
  /** The agent turned voice mode off (the crate's `ListeningClosed`). */
  ListeningClosed: "listeningclosed",
} as const;
export type Tone = (typeof Tone)[keyof typeof Tone];

/** Silence before the processing pulse sounds (the crate's `Tone::PROCESSING_SILENCE_MS`, Android's `Tone`). */
export const PROCESSING_SILENCE_MS = 10_000;

/**
 * Whether `tone` sounds with `settings` and the speaker as it is: the rule of the crate's `ToneSynth::render` (the
 * switch, its volume, and with the speaker muted only «ready» and «sent»). The engine applies the same rule; the
 * adapter needs the answer at once, for the processing pulses.
 */
export function toneSounds(tone: Tone, settings: ToneSettings, speakerMuted: boolean): boolean {
  if (!settings.enabled) return false;
  if (speakerMuted && tone !== Tone.Ready && tone !== Tone.Sent) return false;
  const volume =
    tone === Tone.Tool ? settings.toolVolume : tone === Tone.Processing ? settings.processingVolume : settings.feedbackVolume;
  return volume > 0;
}

/** The silence of normal listening, 0.5–3.0 s, 1.5 by default (the crate's `VadConfig`). */
export const USER_SILENCE_DEFAULT_SEC = 1.5;

/**
 * The user's voice settings the adapter reads (iPhone: `CloudSettingsService` and
 * `VoiceServicesContainer.applyVoiceSettings`). Read again at each use, so a change applies from the next utterance,
 * sentence or tone without restarting voice. Their storage is in `settings/`.
 *
 * Android's `adapter/VoiceAudioTypes.kt` `VoiceAudioSettings`.
 */
export interface VoiceAudioSettings {
  /** The language of the recognizer and the TTS, BCP 47. */
  readonly locale: string;
  readonly recognizer: RecognizerChoice;
  /** The grace period of normal listening, clamped to 0.5–3.0 s by the engine. */
  readonly userSilenceSec: number;
  /** Voice and speed; its locale should be {@link locale}. */
  readonly speech: SpeechSettings;
  readonly tones: ToneSettings;
  /** Stop voice when the Bluetooth headphones go with no handover (on by default, as on the iPhone). */
  readonly stopVoiceOnHeadphonesLost: boolean;
  /**
   * The user may talk over Koe to interrupt it (barge-in), once the echo canceller is ready. The app's settings give it
   * only while the computer offers it (`BARGE_IN_AVAILABLE`).
   */
  readonly bargeIn: boolean;
  /** Keep each utterance's audio and transcript in the app's data folder (the engine's `voice-recordings/`). */
  readonly keepAudio: boolean;
  /**
   * The speaker filter: each utterance is judged against the voice print the engine keeps;
   * off by default.
   */
  readonly speakerFilter: boolean;
  /** The words a permission answer is biased towards («sí», «no», «siempre»… of {@link locale}). */
  readonly permissionPhrases: readonly string[];
  /**
   * The terms every other utterance is biased towards: the followed session's voice vocabulary as its engine gives it
   * (`Session.voice_vocabulary.terms`), most important first. Empty when the engine gives none.
   */
  readonly vocabulary: readonly string[];
  /** The terms of {@link vocabulary} to favour more, as the engine marks them (`Session.voice_vocabulary.boosted`). */
  readonly boostedVocabulary: readonly string[];
}

/** Kotlin's defaults, with the language given. */
export function voiceAudioSettings(locale: string, overrides: Partial<VoiceAudioSettings> = {}): VoiceAudioSettings {
  return {
    locale,
    recognizer: "parakeet",
    userSilenceSec: USER_SILENCE_DEFAULT_SEC,
    speech: { locale, voiceId: null, speed: 1.0 },
    tones: ToneSettings.Default,
    stopVoiceOnHeadphonesLost: true,
    bargeIn: true,
    keepAudio: false,
    speakerFilter: false,
    permissionPhrases: [],
    vocabulary: [],
    boostedVocabulary: [],
    ...overrides,
  };
}

/**
 * A failure the adapter reports to a voice machine. It knows no strings: the app's `describe` turns each into the
 * localized text the event carries (`InitializationFailed`, `TranscriptionFailed`, `AudioRecoveryFailed`).
 *
 * Android's `adapter/VoiceAudioTypes.kt` `VoiceAudioFailure`; `code` is its stable identifier.
 */
export type VoiceAudioFailure =
  /** No recognizer can run: `resolution` says what each one lacks (Parakeet without its model: `NeedsModel`). */
  | { readonly code: "no_recognizer"; readonly resolution: RecognizerResolution | null }
  /** The recognizer chosen could not get ready. */
  | { readonly code: "recognizer_failed"; readonly detail: string }
  /** The VAD could not load. */
  | { readonly code: "vad_failed"; readonly detail: string }
  /** No result came for an utterance in time (Swift's state watchdog, 20 s in transcribing). */
  | { readonly code: "transcription_timeout" }
  /** The recognizer gave no text (`detail`: its own words, for the logs only). */
  | { readonly code: "transcription_failed"; readonly detail: string }
  /** The route machine gave up: its message is the code. */
  | { readonly code: AudioRouteFailureMessage; readonly route: true }
  /**
   * The capture the user started could not open the microphone, and the route machine does not retry it: `capture` is
   * the engine's reason (`no_device`, `busy`, `permission_denied`…, the crate's `CaptureErrorKind::code`).
   */
  | { readonly code: "capture_refused"; readonly capture: string };

export const VoiceAudioFailure = {
  NoRecognizer: (resolution: RecognizerResolution | null): VoiceAudioFailure => ({ code: "no_recognizer", resolution }),
  RecognizerFailed: (detail: string): VoiceAudioFailure => ({ code: "recognizer_failed", detail }),
  VadFailed: (detail: string): VoiceAudioFailure => ({ code: "vad_failed", detail }),
  TranscriptionTimeout: Object.freeze({ code: "transcription_timeout" }) as VoiceAudioFailure,
  TranscriptionFailed: (detail: string): VoiceAudioFailure => ({ code: "transcription_failed", detail }),
  Route: (message: AudioRouteFailureMessage): VoiceAudioFailure => ({ code: message, route: true }),
  CaptureRefused: (capture: string): VoiceAudioFailure => ({ code: "capture_refused", capture }),
} as const;

/** How the playback gate changed (for the debug log): the crate's `GateTransition`. */
export type GateTransition =
  | { readonly kind: "Paused"; readonly reasons: readonly string[] }
  | { readonly kind: "Resumed"; readonly waitedMs: number; readonly outputLatencyMs: number; readonly marginMs: number };

/**
 * What the adapter tells the interface, on the voice loop. Every method is optional.
 *
 * Android's `adapter/VoiceAudioTypes.kt` `VoiceAudioListener`.
 */
export interface VoiceAudioListener {
  /** The recognizer picked when voice starts, or none (`recognizer` null). */
  onRecognizerSelected?(selection: RecognizerSelection): void;
  /** The text of the utterance being transcribed, so far. */
  onPartialTranscription?(text: string): void;
  /** How loud the mic is now, 0–1, about every 100 ms while capturing (the meter). */
  onInputLevel?(level: number): void;
  /** The mic delivers only zeros (muted at the source) with the permission granted, or hears again. */
  onHearingSilenceChanged?(silent: boolean): void;
  /** The headphones went with no handover and the setting stops voice: the adapter already turned the active machine off. */
  onHeadphonesLost?(): void;
  /** The playback gate made the VAD deaf or let it hear again (for the debug log). */
  onGate?(transition: GateTransition): void;
}
