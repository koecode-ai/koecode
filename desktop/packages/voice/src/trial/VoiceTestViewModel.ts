import type { RecognitionResult } from "../adapter/TranscriptionMatcher";
import type { MissingModel, ModelEntry } from "../mode/VoiceModels";
import { StateValue, type ReadonlyState } from "../state/StateValue";

/** The steps the voice test gets ready in, as the iPhone lists them. */
export const VoiceTestStep = {
  Microphone: "microphone",
  Detection: "detection",
  Recognition: "recognition",
  Speech: "speech",
} as const;
export type VoiceTestStep = (typeof VoiceTestStep)[keyof typeof VoiceTestStep];

/** The preparation order used by the progress bar. */
export const VOICE_TEST_STEPS: readonly VoiceTestStep[] = [VoiceTestStep.Microphone, VoiceTestStep.Detection, VoiceTestStep.Recognition, VoiceTestStep.Speech];

/** A phrase was interrupted or could not play. */
export class TrialPlaybackError extends Error {}

export const VoiceTestFailure = {
  /** The VAD, the recognizer or the voice could not load. */
  ModelLoad: "model_load",
  Playback: "playback",
  /** Another app holds the microphone. */
  MicInUse: "mic_in_use",
  /** The microphone could not be opened (the engine's capture code says why: no device, lost…). */
  Microphone: "microphone",
  /** Nothing was transcribed. */
  CouldNotTranscribe: "could_not_transcribe",
} as const;
export type VoiceTestFailure = (typeof VoiceTestFailure)[keyof typeof VoiceTestFailure];

/** Where the voice test is (the iPhone's `VoiceTestView.VoiceTestState`, Android's `VoiceTestPhase`). */
export type VoiceTestPhase =
  /** Getting ready: the steps before `step` are done. */
  | { readonly kind: "Loading"; readonly step: VoiceTestStep }
  /** The system does not let the app use the microphone (macOS's privacy settings): the screen says so. */
  | { readonly kind: "MicDenied" }
  /** A model the test needs is not downloaded (Parakeet, the voice's): the screen offers them as one download. */
  | { readonly kind: "NeedsModels"; readonly download: VoiceDownload }
  /** Ready: «Empezar prueba». */
  | { readonly kind: "Ready" }
  /** «Habla ahora», then listening until the utterance ends; `partial` is the text so far. */
  | { readonly kind: "Listening"; readonly partial: string }
  /** Reading back what it heard. */
  | { readonly kind: "Speaking"; readonly heard: string }
  | { readonly kind: "Completed"; readonly heard: string }
  /** `capture` is the engine's capture code when the microphone failed (`no_device`, `busy`…), null otherwise. */
  | { readonly kind: "Failed"; readonly failure: VoiceTestFailure; readonly capture: string | null };

export const VoiceTestPhase = {
  Loading: (step: VoiceTestStep): VoiceTestPhase => ({ kind: "Loading", step }),
  MicDenied: { kind: "MicDenied" } as VoiceTestPhase,
  NeedsModels: (download: VoiceDownload): VoiceTestPhase => ({ kind: "NeedsModels", download }),
  Ready: { kind: "Ready" } as VoiceTestPhase,
  Listening: (partial = ""): VoiceTestPhase => ({ kind: "Listening", partial }),
  Speaking: (heard: string): VoiceTestPhase => ({ kind: "Speaking", heard }),
  Completed: (heard: string): VoiceTestPhase => ({ kind: "Completed", heard }),
  Failed: (failure: VoiceTestFailure, capture: string | null = null): VoiceTestPhase => ({ kind: "Failed", failure, capture }),
} as const;

/**
 * What the test lacks as the person sees it: one download of «the voice», over every model the test waits for, with
 * one state and one progress. The models' names and sizes are in Settings › Conversation.
 */
export interface VoiceDownload {
  /**
   * `absent`: not started, or stopped (it is offered); `downloading` while a model downloads; `installing` once all of
   * them are downloaded and one still installs; `failed`: a model's download failed and nothing else is on its way.
   */
  readonly state: "absent" | "downloading" | "installing" | "failed";
  /** What is downloaded so far, over every model. */
  readonly bytes: number;
  /** The whole download: the sum of the downloads of the models the test waits for. */
  readonly totalBytes: number;
  /** The crate's `ModelError::code` of the failed download when `failed`; null otherwise. */
  readonly error: string | null;
}

/** The models the test waits for, as one download; null once every one of them is installed. */
function voiceDownloadOf(models: readonly ModelEntry[]): VoiceDownload | null {
  if (models.every(({ state }) => state.kind === "installed")) return null;
  const kinds = new Set(models.map(({ state }) => state.kind));
  const failed = models.find(({ state }) => state.kind === "failed");
  const state = kinds.has("downloading") ? "downloading" : kinds.has("installing") ? "installing" : failed !== undefined ? "failed" : "absent";
  return {
    state,
    bytes: models.reduce((sum, model) => sum + downloadedBytes(model), 0),
    totalBytes: models.reduce((sum, { downloadBytes }) => sum + downloadBytes, 0),
    error: state === "failed" && failed?.state.kind === "failed" ? failed.state.error : null,
  };
}

/** What of `model`'s download is done: all of it once downloaded, what came so far, or what a stopped one kept. */
function downloadedBytes({ state, downloadBytes }: ModelEntry): number {
  switch (state.kind) {
    case "installed":
    case "installing":
      return downloadBytes;
    case "downloading":
      return Math.min(state.bytes, downloadBytes);
    default:
      return Math.min(state.partialBytes ?? 0, downloadBytes);
  }
}

/** The microphone could not be opened, or died while listening: the engine's capture code says why. */
export class MicUnavailableError extends Error {
  readonly code: string;
  /** Another app holds it (the engine's `micHeld`). */
  readonly heldByAnotherApp: boolean;

  constructor(code: string, heldByAnotherApp: boolean) {
    super(`microphone unavailable: ${code}`);
    this.name = "MicUnavailableError";
    this.code = code;
    this.heldByAnotherApp = heldByAnotherApp;
  }
}

/** The capture code of a microphone the system does not let the app use. */
export const PERMISSION_DENIED = "permission_denied";

/**
 * What the voice test runs on (Android's `VoiceTrial`): the voice engine of the app, with voice mode stopped first. In
 * the tests, a fake.
 */
export interface VoiceTrial {
  /** The language the test listens and speaks in (the voice settings'), BCP 47. */
  locale(): string;
  /** Whether the system lets the app use the microphone (false only when macOS's privacy settings say no). */
  micPermission(): Promise<boolean>;
  /** Voice mode holds the microphone: it stops before the test listens. Resolves once it stopped. */
  stopVoiceMode(): Promise<void> | void;
  /** The models the test needs and are not downloaded: Parakeet and the voice's, as the catalog has them now. */
  missingModels(): Promise<readonly MissingModel[]>;
  /** Loads the VAD (Silero). Rejects when it cannot. */
  loadDetector(): Promise<void>;
  /** Gets the recognizer ready: false when none can run (Parakeet without its model). Rejects when it fails to load. */
  prepareRecognizer(): Promise<boolean>;
  /** Gets the TTS ready, so the first phrase does not wait for it: «Habla ahora» starts as the screen listens. Rejects when the voice cannot load. */
  warmUpSpeech(): Promise<void>;
  /** Says `text` in the test's language with the voice settings, until it ends. */
  say(text: string): Promise<void>;
  /**
   * Listens until one utterance ends (1 s of silence, as the iPhone's test) and returns its transcription. `onLevel`
   * gets the mic's level (0–1) and `onPartial` the text so far. Rejects with {@link MicUnavailableError} when the mic
   * cannot be opened or dies.
   */
  listen(onLevel: (level: number) => void, onPartial: (text: string) => void): Promise<RecognitionResult>;
  /** «Habla ahora», in the test's language. */
  speakNow(): string;
  /** «Has dicho: …», in the test's language. */
  response(heard: string): string;
  /** Frees the VAD and the recognizer (Parakeet holds about 1 GB) and stops speaking and listening. */
  release(): void;
}

/** The models' catalog as the test sees it: their states (the only source of them), and the download of what is missing. */
export interface VoiceTestModels {
  readonly entries: ReadonlyState<readonly ModelEntry[]>;
  download(id: string): void;
  cancel(id: string): void;
}

/**
 * The voice test (the iPhone's `VoiceTestView`, Android's `VoiceTestViewModel`), in the welcome and in Settings ›
 * Conversation: voice mode stopped first, the microphone, the models (offered as one download when some are missing), the
 * VAD, the recognizer and the TTS, then one phrase heard and shown, and read back. Closing it frees the trial and never
 * turns voice mode on again.
 *
 * Starts when the screen calls {@link start}; {@link close} when it goes.
 */
export class VoiceTestViewModel {
  private readonly trial: VoiceTrial;
  private readonly models: VoiceTestModels | null;
  private readonly phaseValue = new StateValue<VoiceTestPhase>(VoiceTestPhase.Loading(VoiceTestStep.Microphone));
  private readonly levelValue = new StateValue(0);
  /** The step in progress; a new one makes the old one stop at its next wait (Kotlin cancelled its job). */
  private stepToken = 0;
  private prepared = false;
  private closed = false;
  /**
   * The models the test waits for, as the catalog had them when it found them missing. Only which ones: their states
   * from then on come from the catalog's {@link VoiceTestModels.entries} alone.
   */
  private waiting: readonly ModelEntry[] = [];
  private readonly unsubscribe: () => void;

  constructor(trial: VoiceTrial, models: VoiceTestModels | null = null) {
    this.trial = trial;
    this.models = models;
    // The models downloaded while the test waits for them: it goes on by itself.
    this.unsubscribe = models === null ? () => {} : models.entries.subscribe(() => this.modelsChanged());
  }

  get phase(): ReadonlyState<VoiceTestPhase> {
    return this.phaseValue;
  }

  /** The mic's level while listening, for the meter. */
  get level(): ReadonlyState<number> {
    return this.levelValue;
  }

  /** The test passed once (the welcome's summary). */
  get completed(): boolean {
    return this.phaseValue.value.kind === "Completed";
  }

  /** The language the test listens and speaks in. */
  get locale(): string {
    return this.trial.locale();
  }

  /** Gets ready from the start (the screen appears, or «Reintentar» after a failure to load). */
  start(): void {
    this.step(async (alive) => {
      this.prepared = false;
      this.phaseValue.set(VoiceTestPhase.Loading(VoiceTestStep.Microphone));
      const permitted = await this.trial.micPermission();
      if (!alive()) return;
      if (!permitted) {
        this.phaseValue.set(VoiceTestPhase.MicDenied);
        return;
      }
      await this.prepare(alive);
    });
  }

  /** «Empezar prueba»: «Habla ahora», one utterance heard and shown, and read back. */
  startTest(): void {
    this.step(async (alive) => {
      this.phaseValue.set(VoiceTestPhase.Listening());
      try {
        await this.trial.say(this.trial.speakNow());
        if (!alive()) return;
        const result = await this.trial.listen(
          (level) => {
            if (alive()) this.levelValue.set(level);
          },
          (text) => {
            if (alive()) this.phaseValue.set(VoiceTestPhase.Listening(text));
          },
        );
        if (!alive()) return;
        this.levelValue.set(0);
        if (result.kind !== "Transcribed") {
          this.phaseValue.set(VoiceTestPhase.Failed(VoiceTestFailure.CouldNotTranscribe));
          return;
        }
        this.phaseValue.set(VoiceTestPhase.Speaking(result.text));
        await this.trial.say(this.trial.response(result.text));
        if (!alive()) return;
        this.phaseValue.set(VoiceTestPhase.Completed(result.text));
      } catch (error) {
        if (!alive()) return;
        this.phaseValue.set(error instanceof TrialPlaybackError ? VoiceTestPhase.Failed(VoiceTestFailure.Playback) : microphoneFailure(error));
      } finally {
        if (alive()) this.levelValue.set(0);
      }
    });
  }

  /** «Probar de nuevo» / «Reintentar»: listens again once ready; gets ready again otherwise (the iPhone's `retryTest`). */
  retry(): void {
    if (this.prepared) this.startTest();
    else this.start();
  }

  /** Downloads every model the test waits for that is not in nor on its way; it goes on by itself when they are in. */
  downloadModels(): void {
    if (this.phaseValue.value.kind !== "NeedsModels" || this.models === null) return;
    for (const model of this.waitingNow()) if (model.state.kind === "absent" || model.state.kind === "failed") this.models.download(model.id);
  }

  /** Stops the downloads on their way (what was downloaded, and the models already in, stay). */
  cancelModels(): void {
    if (this.phaseValue.value.kind !== "NeedsModels" || this.models === null) return;
    for (const model of this.waitingNow()) if (model.state.kind === "downloading" || model.state.kind === "installing") this.models.cancel(model.id);
  }

  /** The screen went: the step in progress stops and the trial lets the models go. Voice mode stays off. */
  close(): void {
    if (this.closed) return;
    this.closed = true;
    this.stepToken++;
    this.unsubscribe();
    this.levelValue.set(0);
    this.trial.release();
  }

  private async prepare(alive: () => boolean): Promise<void> {
    this.prepared = false;
    this.phaseValue.set(VoiceTestPhase.Loading(VoiceTestStep.Detection));
    try {
      // The test needs the microphone that voice mode would hold.
      await this.trial.stopVoiceMode();
      if (!alive()) return;
      const missing = await this.trial.missingModels();
      if (!alive()) return;
      if (missing.length > 0) {
        this.waitFor(missing);
        return;
      }
      await this.trial.loadDetector();
      if (!alive()) return;
      this.phaseValue.set(VoiceTestPhase.Loading(VoiceTestStep.Recognition));
      const recognizer = await this.trial.prepareRecognizer();
      if (!alive()) return;
      if (!recognizer) {
        const stillMissing = await this.trial.missingModels();
        if (!alive()) return;
        // The catalog has every model, yet the engine could not run one: there is nothing to download.
        if (stillMissing.length === 0) this.phaseValue.set(VoiceTestPhase.Failed(VoiceTestFailure.ModelLoad));
        else this.waitFor(stillMissing);
        return;
      }
      this.phaseValue.set(VoiceTestPhase.Loading(VoiceTestStep.Speech));
      await this.trial.warmUpSpeech();
      if (!alive()) return;
      this.prepared = true;
      this.phaseValue.set(VoiceTestPhase.Ready);
    } catch {
      if (alive()) this.phaseValue.set(VoiceTestPhase.Failed(VoiceTestFailure.ModelLoad));
    }
  }

  /** The test waits for `missing`: offered, or followed, as one download. */
  private waitFor(missing: readonly MissingModel[]): void {
    this.waiting = missing.map(({ model }) => model);
    this.showDownload();
  }

  /** The models the test waits for in their state now: the catalog's. */
  private waitingNow(): readonly ModelEntry[] {
    const entries = this.models?.entries.value ?? [];
    return this.waiting.map((model) => entries.find((entry) => entry.id === model.id) ?? model);
  }

  private modelsChanged(): void {
    if (this.phaseValue.value.kind !== "NeedsModels" || this.closed) return;
    this.showDownload();
  }

  /** The download as the catalog has it now; once every model is in, the test gets ready by itself. */
  private showDownload(): void {
    const download = voiceDownloadOf(this.waitingNow());
    if (download === null) this.step((alive) => this.prepare(alive));
    else this.phaseValue.set(VoiceTestPhase.NeedsModels(download));
  }

  /** One step at a time: a new one stops the one in progress at its next wait. */
  private step(block: (alive: () => boolean) => Promise<void>): void {
    if (this.closed) return;
    const token = ++this.stepToken;
    void block(() => token === this.stepToken && !this.closed);
  }
}

/** What a failure of the microphone while listening shows. */
function microphoneFailure(error: unknown): VoiceTestPhase {
  if (!(error instanceof MicUnavailableError)) return VoiceTestPhase.Failed(VoiceTestFailure.Microphone);
  if (error.code === PERMISSION_DENIED) return VoiceTestPhase.MicDenied;
  if (error.heldByAnotherApp) return VoiceTestPhase.Failed(VoiceTestFailure.MicInUse, error.code);
  return VoiceTestPhase.Failed(VoiceTestFailure.Microphone, error.code);
}
