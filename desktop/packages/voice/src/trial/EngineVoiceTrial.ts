import { recognitionResultOf, type RecognitionResult } from "../adapter/TranscriptionMatcher";
import type { VoiceAudioSettings } from "../adapter/VoiceAudioTypes";
import type { EngineEvent, VoiceEngineConnection } from "../adapter/VoiceEngineProtocol";
import type { MissingModel } from "../mode/VoiceModels";
import type { TimerScheduler } from "../time/TimerScheduler";
import { MicUnavailableError, TrialPlaybackError, type VoiceTrial } from "./VoiceTestViewModel";

/**
 * The voice test's numbers in the engine start here: its loads' generations, its capture runs, its messages to speak
 * and its whole transcriptions (negative), far from voice mode's own (1, 2, 3…) and from the settings' «Probar»
 * (from 1e9). Their events are the test's alone.
 */
export const VOICE_TRIAL_FIRST_ID = 2_000_000_000;

/** The silence that ends the test's phrase (the iPhone's test: 1 s). */
export const VOICE_TRIAL_SILENCE_SEC = 1.0;

/** How long the test waits for the engine's routes before it assumes the microphone is allowed. */
export const VOICE_TRIAL_ROUTES_WAIT_MS = 2_000;
export const VOICE_TRIAL_ROUTES_KEY = "voiceTrial.routes";

/** What the trial runs on in the app. */
export interface EngineVoiceTrialOptions {
  readonly engine: VoiceEngineConnection;
  /** The voice settings now (the general voice's: the test is not Koe's). */
  readonly settings: () => VoiceAudioSettings;
  readonly timers: TimerScheduler;
  /** Stops voice mode in every session; resolves once its services let go of the engine. */
  readonly stopVoiceMode: () => Promise<void> | void;
  /** The models voice needs with `settings` and are not downloaded. */
  readonly missingModels: (settings: VoiceAudioSettings) => Promise<readonly MissingModel[]>;
  /** The call to speak and what it heard read back (`spoken_speak_now`, `spoken_test_response`), in the voice's language. */
  readonly speakNow: () => string;
  readonly response: (heard: string) => string;
  /** The trial let the engine go. */
  readonly onRelease?: () => void;
}

type Loaded = Extract<EngineEvent, { event: "loaded" }>;

interface Listening {
  readonly run: number;
  /** The utterance the engine opened in this run (its partials and a streamed result carry it). */
  utterance: number | null;
  /** The id of the whole transcription asked for an utterance nothing streamed. */
  whole: number | null;
  readonly onLevel: (level: number) => void;
  readonly onPartial: (text: string) => void;
  readonly resolve: (result: RecognitionResult) => void;
  readonly reject: (error: unknown) => void;
}

/**
 * The voice test over the voice engine of the app (Android's `VoiceTrial` over its services): the same engine voice
 * mode uses, stopped first, with numbers of its own ({@link VOICE_TRIAL_FIRST_ID}) so the events it causes are
 * {@link handle}d here and never reach voice mode's adapter.
 *
 * `load` gets the VAD and the recognizer ready (its outcome answers {@link loadDetector} and
 * {@link prepareRecognizer}); one capture run listens for one utterance with 1 s of silence; the TTS says the phrases.
 * {@link release} stops all of it and frees the models.
 */
export class EngineVoiceTrial implements VoiceTrial {
  private readonly options: EngineVoiceTrialOptions;
  private next = VOICE_TRIAL_FIRST_ID;
  private loading: { readonly generation: number; readonly done: (event: Loaded) => void } | null = null;
  private loaded: Loaded | null = null;
  /** The voice being loaded: its token, and what settles {@link warmUpSpeech}. */
  private preparing: { readonly token: number; readonly done: (error: string | null) => void } | null = null;
  private readonly speaking = new Map<number, (completed: boolean) => void>();
  private listening: Listening | null = null;
  private routes: ((permitted: boolean) => void) | null = null;
  /** The engine's VAD listens for the test. */
  private vadOn = false;
  private released = false;

  constructor(options: EngineVoiceTrialOptions) {
    this.options = options;
  }

  /** Whether `event` is about the test's numbers: a load, a capture run, a message or a whole transcription. */
  static owns(event: EngineEvent): boolean {
    switch (event.event) {
      case "loaded":
        return event.generation > VOICE_TRIAL_FIRST_ID;
      case "captureStarted":
      case "captureFailed":
      case "captureEnded":
      case "captureAbandoned":
      case "teardownCompleted":
      case "speechStarted":
      case "utterance":
      case "discarded":
        return event.run > VOICE_TRIAL_FIRST_ID;
      case "ttsStarted":
      case "ttsFinished":
        return event.message > VOICE_TRIAL_FIRST_ID;
      case "speechPrepared":
        return event.token > VOICE_TRIAL_FIRST_ID;
      case "result":
      case "partial":
        return event.id < -VOICE_TRIAL_FIRST_ID;
      default:
        return false;
    }
  }

  locale(): string {
    return this.options.settings().locale;
  }

  micPermission(): Promise<boolean> {
    return new Promise((resolve) => {
      const answer = (permitted: boolean) => {
        this.routes = null;
        this.options.timers.cancel(VOICE_TRIAL_ROUTES_KEY);
        resolve(permitted);
      };
      this.routes = answer;
      // An engine that does not answer (outside the app) lets the test go on: the capture says what is wrong.
      this.options.timers.schedule(VOICE_TRIAL_ROUTES_KEY, VOICE_TRIAL_ROUTES_WAIT_MS, () => answer(true));
      this.options.engine.send({ cmd: "routes" });
    });
  }

  stopVoiceMode(): Promise<void> | void {
    return this.options.stopVoiceMode();
  }

  missingModels(): Promise<readonly MissingModel[]> {
    return this.options.missingModels(this.options.settings());
  }

  async loadDetector(): Promise<void> {
    const settings = this.options.settings();
    const generation = ++this.next;
    this.loaded = null;
    const event = await new Promise<Loaded>((resolve) => {
      this.loading = { generation, done: resolve };
      this.options.engine.send({ cmd: "load", generation, recognizer: settings.recognizer, locale: settings.locale });
    });
    this.loaded = event;
    if (event.failure?.code === "vad_failed") throw new Error(`vad failed: ${event.failure.detail}`);
  }

  async prepareRecognizer(): Promise<boolean> {
    const failure = this.loaded?.failure ?? null;
    if (failure === null) return this.loaded !== null;
    if (failure.code === "no_recognizer") return false;
    throw new Error(`${failure.code}: ${failure.detail}`);
  }

  /** Loads the voice in the engine, which otherwise loads it with the call to speak while the screen already listens. */
  async warmUpSpeech(): Promise<void> {
    if (this.released) return;
    const { speech } = this.options.settings();
    const token = ++this.next;
    const error = await new Promise<string | null>((resolve) => {
      this.preparing = { token, done: resolve };
      this.options.engine.send({ cmd: "prepareSpeech", token, locale: speech.locale ?? this.locale(), voice: speech.voiceId });
    });
    if (error !== null) throw new Error(`speech failed: ${error}`);
  }

  say(text: string): Promise<void> {
    if (this.released) return Promise.resolve();
    const { speech } = this.options.settings();
    const message = ++this.next;
    return new Promise<void>((resolve, reject) => {
      this.speaking.set(message, (completed) => completed ? resolve() : reject(new TrialPlaybackError()));
      this.options.engine.send({
        cmd: "speak",
        message,
        text,
        locale: speech.locale ?? this.locale(),
        voice: speech.voiceId,
        speed: speech.speed,
      });
    });
  }

  listen(onLevel: (level: number) => void, onPartial: (text: string) => void): Promise<RecognitionResult> {
    this.stopListening();
    const run = ++this.next;
    return new Promise((resolve, reject) => {
      this.listening = { run, utterance: null, whole: null, onLevel, onPartial, resolve, reject };
      this.setVad(true);
      this.options.engine.send({ cmd: "captureStart", run, allowBluetooth: true });
    });
  }

  speakNow(): string {
    return this.options.speakNow();
  }

  response(heard: string): string {
    return this.options.response(heard);
  }

  release(): void {
    if (this.released) return;
    this.released = true;
    this.options.timers.cancel(VOICE_TRIAL_ROUTES_KEY);
    this.routes = null;
    this.loading = null;
    const preparing = this.preparing;
    this.preparing = null;
    preparing?.done(null);
    this.stopListening();
    if (this.speaking.size > 0) this.options.engine.send({ cmd: "stopTts" });
    const waiting = [...this.speaking.values()];
    this.speaking.clear();
    for (const done of waiting) done(true);
    // Parakeet holds about 1 GB: voice mode loads it again when it starts.
    this.options.engine.send({ cmd: "stop", unload: true });
    this.options.onRelease?.();
  }

  /**
   * Hears an event of the engine; true when it was the test's (voice mode's adapter must not see it). The routes are
   * heard and passed on; the level is the test's while it listens.
   */
  handle(event: EngineEvent): boolean {
    if (event.event === "routes") {
      this.routes?.(event.micPermission);
      return false;
    }
    const listening = this.listening;
    if (event.event === "level") {
      if (listening === null) return false;
      listening.onLevel(event.level);
      return true;
    }
    if ((event.event === "partial" || event.event === "result") && listening !== null && (event.id === listening.utterance || event.id === listening.whole)) {
      if (event.event === "partial") listening.onPartial(event.text);
      else this.heard(recognitionResultOf(event.text, event.error));
      return true;
    }
    if (!EngineVoiceTrial.owns(event)) return false;
    switch (event.event) {
      case "loaded":
        if (this.loading?.generation === event.generation) {
          const { done } = this.loading;
          this.loading = null;
          done(event);
        }
        break;
      case "speechPrepared":
        if (this.preparing?.token === event.token) {
          const { done } = this.preparing;
          this.preparing = null;
          done(event.error);
        }
        break;
      case "ttsFinished": {
        const done = this.speaking.get(event.message);
        this.speaking.delete(event.message);
        done?.(event.outcome === "Completed");
        break;
      }
      case "captureFailed":
        if (listening?.run === event.run) this.failed(new MicUnavailableError(event.code, event.micHeld));
        break;
      case "captureEnded":
        // The input ended before a phrase did (a device unplugged).
        if (listening?.run === event.run) this.failed(new MicUnavailableError("device_lost", false));
        break;
      case "speechStarted":
        if (listening?.run === event.run) listening.utterance = event.id;
        break;
      case "utterance":
        if (listening?.run === event.run) this.utteranceEnded(listening, event.id, event.streamed, event.samples);
        break;
      default:
        break;
    }
    return true;
  }

  /** The phrase ended: its streamed result comes by itself; otherwise it is transcribed whole. */
  private utteranceEnded(listening: Listening, id: number, streamed: boolean, samples: string): void {
    listening.utterance = id;
    // The phrase is in: the VAD stops listening while it is transcribed.
    this.setVad(false);
    if (streamed) return;
    if (samples === "") {
      this.heard(recognitionResultOf(null));
      return;
    }
    const whole = -++this.next;
    listening.whole = whole;
    this.options.engine.send({ cmd: "transcribe", id: whole, utterance: id, samples, locale: this.locale(), phrases: [], boosted: [] });
  }

  private heard(result: RecognitionResult): void {
    const listening = this.listening;
    this.stopListening();
    listening?.resolve(result);
  }

  private failed(error: MicUnavailableError): void {
    const listening = this.listening;
    this.stopListening();
    listening?.reject(error);
  }

  /** Ends the capture run in progress, if any (its promise is the caller's to settle). */
  private stopListening(): void {
    const listening = this.listening;
    if (listening === null) return;
    this.listening = null;
    this.setVad(false);
    this.options.engine.send({ cmd: "captureTeardown", run: listening.run });
  }

  /** What the engine's capture thread reads: the test's phrase, in its language, ended by 1 s of silence. */
  private setVad(on: boolean): void {
    if (this.vadOn === on) return;
    this.vadOn = on;
    this.options.engine.send({
      cmd: "pipeline",
      listening: on,
      permission: false,
      userSilenceSec: VOICE_TRIAL_SILENCE_SEC,
      locale: this.locale(),
      phrases: [],
      boosted: [],
      // The trial's phrase is said after Koe's, never over it.
      bargeIn: false,
      // The trial's phrase is a test, not the user's speech.
      keepAudio: false,
      // The trial hears whoever speaks.
      speakerFilter: false,
    });
  }
}
