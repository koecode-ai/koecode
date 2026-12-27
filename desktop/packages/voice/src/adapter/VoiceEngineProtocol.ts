import type { GateTransition, RecognizerSelection, ToneSettings } from "./VoiceAudioTypes";

/**
 * The commands of the adapter to the Rust half of the voice (`koe-voice`'s `VoiceEngine`, crates/koe-voice/src/engine):
 * the same JSON through the Tauri plugin and through the test bridge (`engine/protocol.rs` is the other side). Only
 * events, levels and finished utterances come back: never frames.
 */
export type EngineCommand =
  | { readonly cmd: "load"; readonly generation: number; readonly recognizer: string | null; readonly locale: string }
  | { readonly cmd: "stop"; readonly unload: boolean }
  | {
      readonly cmd: "pipeline";
      readonly listening: boolean;
      readonly permission: boolean;
      readonly userSilenceSec: number;
      readonly locale: string;
      readonly phrases: readonly string[];
      /** The terms of `phrases` to favour more (names written as a term), with a higher hotword score. */
      readonly boosted: readonly string[];
      /** The user may talk over the TTS: once the echo canceller is ready, the engine tells it with `bargedIn`. */
      readonly bargeIn: boolean;
      /** Keep each utterance's audio and transcript on this computer. */
      readonly keepAudio: boolean;
      /** Judge each utterance against the stored voice print; fails closed when it cannot. */
      readonly speakerFilter: boolean;
    }
  /** Drops the utterance under way: one that talked over the TTS goes on while `listening` is false. */
  | { readonly cmd: "dropUtterance" }
  | { readonly cmd: "captureStart"; readonly run: number; readonly allowBluetooth: boolean }
  | { readonly cmd: "captureTeardown"; readonly run: number }
  | {
      readonly cmd: "transcribe";
      readonly id: number;
      /** The capture's utterance it is of: its audio, if kept, gets this transcript. */
      readonly utterance?: number;
      /** base64 of 16-bit little-endian samples at 16 kHz. */
      readonly samples: string;
      readonly locale: string;
      readonly phrases: readonly string[];
      readonly boosted: readonly string[];
    }
  /**
   * Recording the user's voice: start (drops earlier phrases), one phrase (`speakerEnrolled`
   * with `id`), save (the phrases become the voice print), forget («Borrar mi voz»), status. The voice print stays in
   * the engine: it never comes back. Start, save, forget and status answer `speakerProfile`.
   */
  | { readonly cmd: "speakerEnrolStart" }
  | { readonly cmd: "speakerEnrol"; readonly id: number; readonly samples: string }
  | { readonly cmd: "speakerSave" }
  | { readonly cmd: "speakerForget" }
  | { readonly cmd: "speakerStatus" }
  | {
      readonly cmd: "speak";
      readonly message: number;
      readonly text: string;
      readonly locale: string;
      readonly voice: string | null;
      readonly speed: number;
    }
  /** Loads the voice of `locale` and `voice` (the voice test's «Speech» step), so the first phrase does not wait for it: `speechPrepared` with `token`. */
  | { readonly cmd: "prepareSpeech"; readonly token: number; readonly locale: string; readonly voice: string | null }
  | { readonly cmd: "stopTts" }
  /** Holds the TTS where it is; `resumeTts` goes on from there. */
  | { readonly cmd: "pauseTts" }
  | { readonly cmd: "resumeTts" }
  | {
      readonly cmd: "tone";
      readonly token: number;
      readonly tone: string;
      readonly settings: ToneSettings;
      readonly speakerMuted: boolean;
    }
  | { readonly cmd: "deactivateSession" }
  | { readonly cmd: "setPreferredInput"; readonly selection: unknown }
  | { readonly cmd: "routes" }
  | { readonly cmd: "shutdown" };

/**
 * Whose voice an utterance is (the crate's `engine/speaker.rs`): the user's, clearly another's (at least 1.5 s of speech
 * below the threshold), too short to judge, or `failed`: the filter is on and could not judge it (`error`: `no_print`,
 * `print_corrupt`, `no_model`, `model_corrupt`, `model_failed`, `embedding_failed`). `score` is the cosine against the
 * voice print.
 */
export interface SpeakerVerdict {
  readonly verdict: "user" | "other" | "unsure" | "failed";
  readonly score: number | null;
  readonly error: string | null;
}

/** How a TTS message ended (the crate's `Outcome`). */
export type TtsOutcome = "Completed" | "Empty" | "Stopped" | "Interrupted" | "Failed";

/** The events of the engine (`engine/protocol.rs`, `Event::to_json`). */
export type EngineEvent =
  | {
      readonly event: "loaded";
      readonly generation: number;
      readonly selection: RecognizerSelection | null;
      readonly failure: { readonly code: "vad_failed" | "recognizer_failed" | "no_recognizer"; readonly detail: string } | null;
    }
  | { readonly event: "captureStarted"; readonly run: number; readonly routeHasBluetooth: boolean }
  | {
      readonly event: "captureFailed";
      readonly run: number;
      readonly started: boolean;
      readonly code: string;
      readonly micHeld: boolean;
      readonly serverLost: boolean;
    }
  | { readonly event: "captureEnded"; readonly run: number }
  | { readonly event: "captureAbandoned"; readonly run: number }
  | { readonly event: "teardownCompleted"; readonly run: number }
  | { readonly event: "level"; readonly level: number; readonly audible: boolean }
  | { readonly event: "speechStarted"; readonly run: number; readonly id: number }
  /** The user talked over the TTS: utterance `id` is open since its start, as after `speechStarted`. */
  | { readonly event: "bargedIn"; readonly run: number; readonly id: number }
  | { readonly event: "utterance"; readonly run: number; readonly id: number; readonly streamed: boolean; readonly samples: string }
  | { readonly event: "discarded"; readonly run: number; readonly id: number; readonly reason: string }
  | { readonly event: "partial"; readonly id: number; readonly text: string }
  | {
      readonly event: "result";
      readonly id: number;
      readonly text: string | null;
      readonly error: string | null;
      readonly facts?: Readonly<Record<string, unknown>>;
      /** Whose voice it is, when a voice print is set. */
      readonly speaker?: SpeakerVerdict | null;
    }
  /** Phrase `id` of the voice recording: how many are held now, or why it was not taken (`too_short`, `no_model`…). */
  | { readonly event: "speakerEnrolled"; readonly id: number; readonly phrases: number; readonly error: string | null }
  /** Whether a usable voice print is stored; `error` says why one did not work (`print_corrupt`, `no_phrases`…). */
  | { readonly event: "speakerProfile"; readonly enrolled: boolean; readonly error: string | null }
  | ({ readonly event: "gate" } & GateTransition)
  | { readonly event: "ttsStarted"; readonly message: number }
  | {
      readonly event: "ttsFinished";
      readonly message: number;
      readonly outcome: TtsOutcome;
      readonly error: string | null;
      readonly idle: boolean;
    }
  | { readonly event: "toneEnded"; readonly token: number }
  /** The voice of `prepareSpeech` `token` is ready, or `error` says why it could not load. */
  | { readonly event: "speechPrepared"; readonly token: number; readonly error: string | null }
  | {
      readonly event: "routes";
      readonly bluetoothInputIds: readonly string[];
      readonly routeHasBluetooth: boolean;
      readonly micPermission: boolean;
    }
  /** A route event of the platform (devices, sleep): an `AudioRouteEvent` as JSON. */
  | { readonly event: "route"; readonly route: unknown }
  /**
   * A model of the catalog changed state (the plugin's, for the voice settings): `state` is the crate's
   * `ModelState::to_json` (`{kind: 'absent' | 'downloading' | 'installing' | 'installed' | 'failed', …}`). The adapter
   * ignores it.
   */
  | { readonly event: "model"; readonly id: string; readonly state: unknown };

/** The connection to the engine: the Tauri plugin in the app, the test bridge or a fake in the tests. */
export interface VoiceEngineConnection {
  /** Sends one command; commands run in the order they are sent. */
  send(command: EngineCommand): void;
  /** Delivers every event of the engine to `onEvent`, from whatever callback the transport has. Called once. */
  subscribe(onEvent: (event: EngineEvent) => void): void;
}

/** 16-bit samples as the engine takes them: base64 of little-endian bytes. */
export function samplesToBase64(samples: Int16Array): string {
  const bytes = new Uint8Array(samples.length * 2);
  const view = new DataView(bytes.buffer);
  samples.forEach((sample, i) => view.setInt16(i * 2, sample, true));
  let binary = "";
  for (let i = 0; i < bytes.length; i += 0x8000) binary += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(binary);
}

/** The inverse of {@link samplesToBase64}. */
export function samplesFromBase64(text: string): Int16Array {
  const binary = atob(text);
  const view = new DataView(new ArrayBuffer(binary.length));
  for (let i = 0; i < binary.length; i++) view.setUint8(i, binary.charCodeAt(i));
  const samples = new Int16Array(Math.floor(binary.length / 2));
  for (let i = 0; i < samples.length; i++) samples[i] = view.getInt16(i * 2, true);
  return samples;
}
