import { PCM_SAMPLE_RATE, type PcmClip } from "../audio/PcmClip";
import type { VoiceController } from "../fsm/VoiceController";
import { VoiceEvent } from "../fsm/VoiceEvent";
import { bargeInIntent } from "../text/BargeInIntent";
import type { TimerScheduler } from "../time/TimerScheduler";
import { VoiceAudioFailure } from "./VoiceAudioTypes";

/** Swift's state watchdog for `transcribing`: no result by then is a failure. */
export const TRANSCRIPTION_TIMEOUT_MS = 20_000;

/** The timeout's key on the shared TimerScheduler. */
export const TRANSCRIPTION_TIMEOUT_KEY = "voiceAudio.transcriptionTimeout";

/** A recognizer's final result for one utterance: its text, or why there is none. */
export type RecognitionResult =
  | { readonly kind: "Transcribed"; readonly text: string }
  | { readonly kind: "Failed"; readonly error: string };

/** The result for a recognizer's `text`: trimmed, and an empty one is a failure, as on the iPhone. */
export function recognitionResultOf(text: string | null, error: string | null = null): RecognitionResult {
  const trimmed = (text ?? "").trim();
  if (trimmed !== "") return { kind: "Transcribed", text: trimmed };
  return { kind: "Failed", error: error ?? "empty transcription" };
}

/** What a whole transcription asks the engine for: the utterance and the request it is transcribed with. */
export interface WholeTranscription {
  readonly id: number;
  /** The engine's id of the utterance, when the clip is one that just ended. */
  readonly utterance?: number;
  readonly audio: PcmClip;
}

/**
 * Matches each recognition result to the `TranscribeAudio` that waits for it: an utterance streamed while it was spoken
 * has its result come from its session (maybe before its `TranscribeAudio` ran); one that was not is transcribed
 * whole by the engine. No result within {@link TRANSCRIPTION_TIMEOUT_MS} is a failure (Swift's state watchdog for
 * `transcribing`). Voice loop.
 *
 * The ids of the utterances are the engine's (from 1 up); those of the whole transcriptions are this matcher's own,
 * from -1 down, so a late result never matches another utterance.
 *
 * Android's `adapter/TranscriptionMatcher.kt`.
 */
export class TranscriptionMatcher {
  private readonly timers: TimerScheduler;
  private readonly describe: (failure: VoiceAudioFailure) => string;
  private readonly post: (task: () => void) => void;
  private readonly onPartial: (text: string) => void;
  private readonly transcribeWhole: (request: WholeTranscription) => void;

  /** The utterance whose `SpeechEnded` is being sent: its `TranscribeAudio` reads it. */
  private endedUtterance: { readonly id: number; readonly streamed: boolean } | null = null;
  /** A result that came before its `TranscribeAudio`. */
  private earlyResult: { readonly id: number; readonly result: RecognitionResult } | null = null;
  /** The utterance whose result the machine waits for. */
  private awaited: { readonly id: number; readonly controller: VoiceController } | null = null;
  /** The last utterance the engine opened. */
  private latestUtterance = 0;
  private wholeIds = 0;

  /**
   * @param transcribeWhole asks the engine for a whole transcription; its partials and result come back with its id.
   */
  constructor(
    timers: TimerScheduler,
    describe: (failure: VoiceAudioFailure) => string,
    post: (task: () => void) => void,
    onPartial: (text: string) => void,
    transcribeWhole: (request: WholeTranscription) => void,
  ) {
    this.timers = timers;
    this.describe = describe;
    this.post = post;
    this.onPartial = onPartial;
    this.transcribeWhole = transcribeWhole;
  }

  /** A new utterance `id` started: a result kept for an earlier one will not be asked for. */
  speechStarted(id: number): void {
    this.latestUtterance = Math.max(this.latestUtterance, id);
    this.earlyResult = null;
  }

  /** Utterance `id` ended: `sendSpeechEnded` sends its `SpeechEnded`, whose `TranscribeAudio` runs inside it. */
  utteranceEnded(id: number, streamed: boolean, sendSpeechEnded: () => void): void {
    this.endedUtterance = { id, streamed };
    sendSpeechEnded();
    this.endedUtterance = null;
  }

  /**
   * The result of the utterance that just ended: the one its streaming session gives (maybe already here), or a whole
   * transcription of `audio` when nothing streamed it. `ready`: a recognizer is loaded.
   */
  transcribe(controller: VoiceController, audio: PcmClip, ready: boolean): void {
    const ended = this.endedUtterance;
    this.endedUtterance = null;
    this.cancelAwaited();
    if (ended !== null && ended.streamed) {
      const early = this.earlyResult;
      if (early !== null && early.id === ended.id) {
        this.earlyResult = null;
        this.post(() => this.deliver(controller, early.result));
      } else {
        this.await(controller, ended.id);
      }
      return;
    }
    if (!ready) {
      const error = this.describe(VoiceAudioFailure.RecognizerFailed("no recognizer ready"));
      this.post(() => controller.send(VoiceEvent.TranscriptionFailed(error)));
      return;
    }
    if (audio.samples.length === 0 || audio.sampleRate !== PCM_SAMPLE_RATE) {
      this.post(() => this.deliver(controller, recognitionResultOf(null)));
      return;
    }
    const id = -++this.wholeIds;
    this.await(controller, id);
    this.transcribeWhole({ id, ...(ended === null ? {} : { utterance: ended.id }), audio });
  }

  /** The final result of utterance `id`. */
  result(id: number, result: RecognitionResult): void {
    const waiting = this.awaited;
    if (waiting !== null && waiting.id === id) {
      this.cancelAwaited();
      this.deliver(waiting.controller, result);
    } else {
      // Its TranscribeAudio has not run yet (the recognizer answered before the SpeechEnded was posted), or never will
      // (the machine ignored the utterance): kept until the next one starts.
      this.earlyResult = { id, result };
    }
  }

  /** The text so far of utterance `id`: shown while it is the one spoken or awaited. */
  partial(id: number, text: string): void {
    if (this.awaited?.id === id || id === this.latestUtterance) this.onPartial(text);
  }

  /** Forgets every utterance (the capture or voice stopped). */
  clear(): void {
    this.cancelAwaited();
    this.earlyResult = null;
    this.endedUtterance = null;
  }

  private await(controller: VoiceController, id: number): void {
    this.awaited = { id, controller };
    this.timers.schedule(TRANSCRIPTION_TIMEOUT_KEY, TRANSCRIPTION_TIMEOUT_MS, () => {
      if (this.awaited?.id !== id) return;
      this.awaited = null;
      controller.send(VoiceEvent.TranscriptionFailed(this.describe(VoiceAudioFailure.TranscriptionTimeout)));
    });
  }

  private cancelAwaited(): void {
    this.awaited = null;
    this.timers.cancel(TRANSCRIPTION_TIMEOUT_KEY);
  }

  private deliver(controller: VoiceController, result: RecognitionResult): void {
    if (result.kind === "Transcribed") {
      // An utterance that talked over Koe: its words say whether Koe goes on.
      const context = controller.context.value;
      const intent = context.isBargeIn ? bargeInIntent(result.text, context.lastAgentResponse) : null;
      controller.send(VoiceEvent.TranscriptionCompleted(result.text, intent));
    }
    else controller.send(VoiceEvent.TranscriptionFailed(this.describe(VoiceAudioFailure.TranscriptionFailed(result.error))));
  }
}
