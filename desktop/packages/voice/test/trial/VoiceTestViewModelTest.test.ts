/*
 * The voice test's model: voice mode stopped first, the models offered when missing, one phrase heard, shown and read
 * back. Android's VoiceTestViewModelTest, without its runtime permission and its system recognizer (the desktop asks
 * the system nothing before it listens, and has only Parakeet), plus the desktop's own cases.
 */
import { settle } from "@koe/testing";
import { describe, expect, it } from "vitest";
import {
  type MissingModel,
  MicUnavailableError,
  type ModelEntry,
  type ModelState,
  type RecognitionResult,
  VoiceTestFailure,
  VoiceTestPhase,
  VoiceTestStep,
  VoiceTestViewModel,
  type VoiceTrial,
} from "../../src/index";
import { StateValue } from "../../src/state/StateValue";

class Deferred<T> {
  readonly promise: Promise<T>;
  resolve!: (value: T) => void;
  reject!: (error: unknown) => void;
  settled = false;

  constructor() {
    this.promise = new Promise<T>((resolve, reject) => {
      this.resolve = (value) => {
        this.settled = true;
        resolve(value);
      };
      this.reject = (error) => {
        this.settled = true;
        reject(error);
      };
    });
  }
}

const PARAKEET = "parakeet-tdt-0.6b-v3-int8";
const VOICE = "vits-piper-es_ES-dora";

function entry(id: string, state: ModelState): ModelEntry {
  return { id, kind: "recognizer", downloadBytes: 670, installedBytes: 670, voices: [], state };
}

class FakeTrial implements VoiceTrial {
  permission = true;
  failLoad = false;
  failSpeech = false;
  recognizer = true;
  missing: readonly MissingModel[] = [];
  readonly calls: string[] = [];
  readonly said: string[] = [];
  speech = new Deferred<void>();
  heard = new Deferred<RecognitionResult>();
  private onLevel: (level: number) => void = () => {};
  private onPartial: (text: string) => void = () => {};

  partial(text: string): void {
    this.onPartial(text);
  }

  level(value: number): void {
    this.onLevel(value);
  }

  locale(): string {
    return "es-ES";
  }

  async micPermission(): Promise<boolean> {
    return this.permission;
  }

  stopVoiceMode(): void {
    this.calls.push("stop voice mode");
  }

  async missingModels(): Promise<readonly MissingModel[]> {
    return this.missing;
  }

  async loadDetector(): Promise<void> {
    this.calls.push("detector");
    if (this.failLoad) throw new Error("no vad");
  }

  async prepareRecognizer(): Promise<boolean> {
    this.calls.push("recognizer");
    return this.recognizer;
  }

  async warmUpSpeech(): Promise<void> {
    this.calls.push("speech");
    if (this.failSpeech) throw new Error("no voice");
  }

  async say(text: string): Promise<void> {
    this.said.push(text);
    await this.speech.promise;
  }

  listen(onLevel: (level: number) => void, onPartial: (text: string) => void): Promise<RecognitionResult> {
    this.onLevel = onLevel;
    this.onPartial = onPartial;
    return this.heard.promise;
  }

  speakNow(): string {
    return "habla ahora";
  }

  response(heard: string): string {
    return `has dicho: ${heard}`;
  }

  release(): void {
    this.calls.push("release");
  }
}

class FakeModels {
  readonly entries = new StateValue<readonly ModelEntry[]>([entry(PARAKEET, { kind: "absent" })]);
  readonly downloads: string[] = [];
  readonly cancels: string[] = [];

  download(id: string): void {
    this.downloads.push(id);
  }

  cancel(id: string): void {
    this.cancels.push(id);
  }

  set(state: ModelState): void {
    this.entries.set([entry(PARAKEET, state)]);
  }
}

function rig() {
  const trial = new FakeTrial();
  const models = new FakeModels();
  const viewModel = new VoiceTestViewModel(trial, models);
  return { trial, models, viewModel };
}

const parakeetMissing: MissingModel = { model: entry(PARAKEET, { kind: "absent" }), voiceName: null };

describe("VoiceTestViewModel", () => {
  it("gets ready step by step, voice mode stopped first", async () => {
    const { trial, viewModel } = rig();
    viewModel.start();
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.Loading(VoiceTestStep.Microphone));
    await settle();
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.Ready);
    expect(trial.calls).toEqual(["stop voice mode", "detector", "recognizer", "speech"]);
  });

  it("a microphone the system denies is said, and retrying checks again", async () => {
    const { trial, viewModel } = rig();
    trial.permission = false;
    viewModel.start();
    await settle();
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.MicDenied);
    expect(trial.calls).toEqual([]);
    trial.permission = true;
    viewModel.start();
    await settle();
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.Ready);
  });

  it("no recognizer offers Parakeet's download, and Parakeet downloaded goes on", async () => {
    const { trial, models, viewModel } = rig();
    trial.recognizer = false;
    trial.missing = [parakeetMissing];
    viewModel.start();
    await settle();
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.NeedsModels({ state: "absent", bytes: 0, totalBytes: 670, error: null }));
    // Missing before loading: nothing is loaded for nothing.
    expect(trial.calls).toEqual(["stop voice mode"]);

    viewModel.downloadModels();
    expect(models.downloads).toEqual([PARAKEET]);
    models.set({ kind: "downloading", bytes: 1, totalBytes: 2 });
    // The progress, as it goes.
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.NeedsModels({ state: "downloading", bytes: 1, totalBytes: 670, error: null }));
    viewModel.cancelModels();
    expect(models.cancels).toEqual([PARAKEET]);

    trial.recognizer = true;
    trial.missing = [];
    models.set({ kind: "installed" });
    await settle();
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.Ready);
  });

  // The voice may come in before the recognizer: the test must not offer it again until it is ready.
  it("the models it waits for are one download, whose state comes from the catalog alone: one in before the other is never missing again", async () => {
    const { trial, models, viewModel } = rig();
    const voice = entry(VOICE, { kind: "absent" });
    models.entries.set([entry(PARAKEET, { kind: "absent" }), voice]);
    trial.missing = [parakeetMissing, { model: voice, voiceName: "Dora" }];
    viewModel.start();
    await settle();
    const seen: VoiceTestPhase[] = [];
    viewModel.phase.subscribe((phase) => seen.push(phase));
    viewModel.downloadModels();
    expect(models.downloads).toEqual([PARAKEET, VOICE]);

    const set = (parakeet: ModelState, dora: ModelState) => models.entries.set([entry(PARAKEET, parakeet), entry(VOICE, dora)]);
    set({ kind: "downloading", bytes: 100, totalBytes: 670 }, { kind: "downloading", bytes: 300, totalBytes: 670 });
    // The voice is in first; the recognizer still downloads, then installs.
    set({ kind: "downloading", bytes: 400, totalBytes: 670 }, { kind: "installed" });
    set({ kind: "installing" }, { kind: "installed" });
    trial.missing = [];
    set({ kind: "installed" }, { kind: "installed" });
    await settle();

    const downloads = seen.flatMap((phase) => (phase.kind === "NeedsModels" ? [phase.download] : []));
    expect(downloads.map(({ state, bytes }) => [state, bytes])).toEqual([
      ["downloading", 400],
      ["downloading", 1070],
      ["installing", 1340],
    ]);
    expect(downloads.every(({ totalBytes }) => totalBytes === 1340)).toBe(true);
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.Ready);
  });

  it("a download that stops is the whole download's failure, once nothing else is on its way, and downloading again resumes only what is not in", async () => {
    const { trial, models, viewModel } = rig();
    const voice = entry(VOICE, { kind: "absent" });
    models.entries.set([entry(PARAKEET, { kind: "absent" }), voice]);
    trial.missing = [parakeetMissing, { model: voice, voiceName: "Dora" }];
    viewModel.start();
    await settle();
    viewModel.downloadModels();
    models.entries.set([entry(PARAKEET, { kind: "downloading", bytes: 10, totalBytes: 670 }), entry(VOICE, { kind: "failed", error: "network", partialBytes: 5 })]);
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.NeedsModels({ state: "downloading", bytes: 15, totalBytes: 1340, error: null }));
    models.entries.set([entry(PARAKEET, { kind: "installed" }), entry(VOICE, { kind: "failed", error: "network", partialBytes: 5 })]);
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.NeedsModels({ state: "failed", bytes: 675, totalBytes: 1340, error: "network" }));
    models.downloads.length = 0;
    viewModel.downloadModels();
    expect(models.downloads).toEqual([VOICE]);
  });

  it("a recognizer the engine cannot run though the catalog has it is a failure to load, not an empty download", async () => {
    const { trial, viewModel } = rig();
    trial.recognizer = false;
    viewModel.start();
    await settle();
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.Failed(VoiceTestFailure.ModelLoad));
    expect(trial.calls).toEqual(["stop voice mode", "detector", "recognizer"]);
  });

  // Not in Kotlin's: the desktop loads its voice (Kokoro, seconds) in the «Speech» step, so «Habla ahora» does not keep the listening screen waiting
  it("the voice is ready before «Empezar prueba», and a voice that cannot load is a failure to load", async () => {
    const { trial, viewModel } = rig();
    viewModel.start();
    await settle();
    expect(trial.calls).toEqual(["stop voice mode", "detector", "recognizer", "speech"]);
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.Ready);

    trial.failSpeech = true;
    viewModel.start();
    await settle();
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.Failed(VoiceTestFailure.ModelLoad));
  });

  it("the test says speak now, listens, shows what it heard and reads it back", async () => {
    const { trial, viewModel } = rig();
    viewModel.start();
    await settle();
    viewModel.startTest();
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.Listening());
    expect(trial.said).toEqual(["habla ahora"]);
    trial.speech.resolve();
    await settle();

    trial.partial("hola");
    trial.level(0.6);
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.Listening("hola"));
    expect(viewModel.level.value).toBe(0.6);

    trial.speech = new Deferred();
    trial.heard.resolve({ kind: "Transcribed", text: "hola mundo" });
    await settle();
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.Speaking("hola mundo"));
    expect(trial.said.at(-1)).toBe("has dicho: hola mundo");
    expect(viewModel.completed).toBe(false);

    trial.speech.resolve();
    await settle();
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.Completed("hola mundo"));
    expect(viewModel.completed).toBe(true);
    expect(viewModel.level.value).toBe(0);
  });

  it("nothing transcribed is a failure, and retrying listens again without loading again", async () => {
    const { trial, viewModel } = rig();
    trial.speech.resolve();
    viewModel.start();
    await settle();
    viewModel.startTest();
    trial.heard.resolve({ kind: "Failed", error: "empty transcription" });
    await settle();
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.Failed(VoiceTestFailure.CouldNotTranscribe));

    trial.heard = new Deferred();
    const loads = trial.calls.filter((call) => call === "detector").length;
    viewModel.retry();
    await settle();
    expect(viewModel.phase.value.kind).toBe("Listening");
    expect(trial.calls.filter((call) => call === "detector").length).toBe(loads);
  });

  it("a microphone another app holds is said", async () => {
    const { trial, viewModel } = rig();
    trial.speech.resolve();
    viewModel.start();
    await settle();
    viewModel.startTest();
    trial.heard.reject(new MicUnavailableError("busy", true));
    await settle();
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.Failed(VoiceTestFailure.MicInUse, "busy"));
  });

  it("a model that fails to load is said, and retrying loads again", async () => {
    const { trial, viewModel } = rig();
    trial.failLoad = true;
    viewModel.start();
    await settle();
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.Failed(VoiceTestFailure.ModelLoad));
    trial.failLoad = false;
    viewModel.retry();
    await settle();
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.Ready);
  });

  it("leaving the test frees the recognizer and the VAD", async () => {
    const { trial, viewModel } = rig();
    viewModel.start();
    await settle();
    viewModel.close();
    expect(trial.calls.at(-1)).toBe("release");
  });

  it("no microphone on Linux, or one that dies, is said with the engine's reason", async () => {
    const { trial, viewModel } = rig();
    trial.speech.resolve();
    viewModel.start();
    await settle();
    viewModel.startTest();
    trial.heard.reject(new MicUnavailableError("no_device", false));
    await settle();
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.Failed(VoiceTestFailure.Microphone, "no_device"));
  });

  it("a capture the system denies (macOS's privacy settings) is said as the permission", async () => {
    const { trial, viewModel } = rig();
    trial.speech.resolve();
    viewModel.start();
    await settle();
    viewModel.startTest();
    trial.heard.reject(new MicUnavailableError("permission_denied", false));
    await settle();
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.MicDenied);
  });

  it("closing it while it listens stops there: no phrase is read back, and voice mode is not turned on again", async () => {
    const { trial, viewModel } = rig();
    trial.speech.resolve();
    viewModel.start();
    await settle();
    viewModel.startTest();
    await settle();
    viewModel.close();
    trial.heard.resolve({ kind: "Transcribed", text: "hola" });
    await settle();
    expect(trial.said).toEqual(["habla ahora"]);
    expect(viewModel.phase.value.kind).toBe("Listening");
    expect(trial.calls.filter((call) => call === "stop voice mode")).toHaveLength(1);
    expect(trial.calls.at(-1)).toBe("release");
    // Closed: nothing starts again.
    viewModel.start();
    await settle();
    expect(viewModel.phase.value.kind).toBe("Listening");
  });

  it("a new step stops the one in progress at its next wait", async () => {
    const { trial, viewModel } = rig();
    viewModel.start();
    await settle();
    viewModel.startTest();
    // «Habla ahora» still sounding when it is asked to get ready again.
    viewModel.start();
    trial.speech.resolve();
    await settle();
    expect(viewModel.phase.value).toEqual(VoiceTestPhase.Ready);
    expect(trial.said).toEqual(["habla ahora"]);
  });
});
