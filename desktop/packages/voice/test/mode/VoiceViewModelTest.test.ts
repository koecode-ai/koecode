/*
 * Android's `feature/voice/VoiceViewModelTest.kt`: the voice bar's model, voice mode asked for only when used. The
 * cases of Android's microphone permission do not apply: on the desktop the system asks for it when voice first
 * captures (macOS, with the usage description) and Linux has none. The desktop's own cases follow: voice does not
 * start while a model it needs is missing.
 */
import { sessionRef } from "@koe/state";
import { settle } from "@koe/testing";
import { describe, expect, it } from "vitest";
import {
  canSpeak,
  type ModelCatalogIpc,
  type ModelEntry,
  type ModelState,
  MODELS_POLL_KEY,
  MODELS_POLL_MS,
  showsControls,
  spoken,
  StateValue,
  type VoiceEntry,
  type VoiceModeControls,
  VoiceModels,
  VoiceState,
  VoiceTone,
  VoiceUiState,
  VoiceViewModel,
  voiceAudioSettings,
  VoiceBehaviorStore,
  voiceTone,
  VOICE_BEHAVIOR_DEFAULTS,
} from "../../src/index";
import { FakeTimerScheduler } from "../../testFixtures/index";
import { MemoryStore } from "./fixtures";

const s1 = sessionRef("e1", "s1");

function ui(fields: Partial<VoiceUiState>): VoiceUiState {
  return { ...VoiceUiState.Initial, ...fields };
}

class FakeControls implements VoiceModeControls {
  readonly calls: string[] = [];
  activate(ref: { sessionId: string }): void {
    this.calls.push(`activate ${ref.sessionId}`);
  }
  deactivate(): void {
    this.calls.push("deactivate");
  }
  toggleMicMute(): void {
    this.calls.push("mic");
  }
  toggleSpeakerMute(): void {
    this.calls.push("speaker");
  }
  skip(): void {
    this.calls.push("skip");
  }
  cancel(): void {
    this.calls.push("cancel");
  }
  permissionTapped(ref: { sessionId: string }, requestId: string, granted: boolean): void {
    this.calls.push(`permission ${ref.sessionId} ${requestId} ${granted}`);
  }
  questionTapped(ref: { sessionId: string }, requestId: string, questionIndex: number): void {
    this.calls.push(`question ${ref.sessionId} ${requestId} ${questionIndex}`);
  }
  dismissError(): void {
    this.calls.push("dismiss");
  }
}

function rig() {
  const voiceUi = new StateValue<VoiceUiState>(VoiceUiState.Initial);
  const controls = new FakeControls();
  let built = 0;
  const viewModel = new VoiceViewModel({
    voiceUi,
    settings: () => voiceAudioSettings("es-ES"),
    controls: () => {
      built++;
      return controls;
    },
  });
  return { voiceUi, controls, viewModel, built: () => built };
}

const taken = Promise.resolve(true);

describe("VoiceViewModelTest", () => {
  it("what the user says shows while they speak in the bar's session", () => {
    const speaking = ui({ session: s1, running: true, state: VoiceState.Capturing, partial: "Ahora añade" });
    expect(spoken(speaking, s1, VOICE_BEHAVIOR_DEFAULTS)).toEqual({ text: "Ahora añade", transcribing: false });
    // Another session's.
    expect(spoken(speaking, sessionRef("e1", "s2"), VOICE_BEHAVIOR_DEFAULTS)).toBeNull();
    // Waiting for speech, and the agent at work.
    expect(spoken({ ...speaking, state: VoiceState.ListeningReady }, s1, VOICE_BEHAVIOR_DEFAULTS)).toBeNull();
    expect(spoken({ ...speaking, state: VoiceState.WaitingForAgent }, s1, VOICE_BEHAVIOR_DEFAULTS)).toBeNull();
    // Before the first word nothing shows: the waves of «Finalizar» already say it (the Mac's).
    expect(spoken({ ...speaking, partial: " " }, s1, VOICE_BEHAVIOR_DEFAULTS)).toBeNull();
  });

  it("without partial text nothing shows, neither while the user speaks nor while the utterance is decoded", () => {
    const parakeet = { recognizer: null, resolution: { kind: "Use", recognizer: "parakeet", isFallback: false } } as const;
    const speaking = ui({ session: s1, running: true, state: VoiceState.Capturing, recognizer: parakeet });
    expect(spoken(speaking, s1, VOICE_BEHAVIOR_DEFAULTS)).toBeNull();
    expect(spoken({ ...speaking, state: VoiceState.Transcribing }, s1, VOICE_BEHAVIOR_DEFAULTS)).toBeNull();
    // A long dictation: what was decoded so far, alone.
    expect(spoken({ ...speaking, partial: "La primera parte" }, s1, VOICE_BEHAVIOR_DEFAULTS)).toEqual({ text: "La primera parte", transcribing: false });
  });

  it("with partial text the words stay while the utterance is finished, with no waveform", () => {
    const heard = ui({ session: s1, running: true, state: VoiceState.Transcribing, partial: "Ahora añade un test" });
    expect(spoken(heard, s1, VOICE_BEHAVIOR_DEFAULTS)).toEqual({ text: "Ahora añade un test", transcribing: true });
  });

  it("what the user says shows while they speak only with «Show the transcript while I speak» on, as it comes", () => {
    const behavior = new VoiceBehaviorStore(new MemoryStore());
    const viewModel = new VoiceViewModel({ voiceUi: new StateValue(VoiceUiState.Initial), controls: () => new FakeControls(), settings: () => voiceAudioSettings("es-ES"), behavior: behavior.state });
    const speaking = ui({ session: s1, running: true, state: VoiceState.Capturing, partial: "Ahora añade" });
    const finishing = ui({ session: s1, running: true, state: VoiceState.Transcribing, partial: "Ahora añade" });
    // On as it comes: as before.
    expect(viewModel.behavior.value.showLiveTranscript).toBe(true);
    expect(spoken(speaking, s1, viewModel.behavior.value)).toEqual({ text: "Ahora añade", transcribing: false });
    // Off: nothing of it, neither its words nor while it is finished; read at once, with no restart.
    behavior.update({ showLiveTranscript: false });
    expect(spoken(speaking, s1, viewModel.behavior.value)).toBeNull();
    expect(spoken(finishing, s1, viewModel.behavior.value)).toBeNull();
    // On again: it shows again.
    behavior.update({ showLiveTranscript: true });
    expect(spoken(finishing, s1, viewModel.behavior.value)).toEqual({ text: "Ahora añade", transcribing: true });
  });

  it("showing the bar does not build voice mode", () => {
    const r = rig();
    r.voiceUi.set(ui({ level: 0.5 }));
    expect(r.viewModel.ui.value.state).toBe(VoiceState.Inactive);
    expect(r.built()).toBe(0);
  });

  it("the wave button turns voice on in its session", async () => {
    const r = rig();
    await r.viewModel.wave(s1);
    expect(r.controls.calls).toEqual(["activate s1"]);
    expect(r.viewModel.needed.value).toBeNull();
  });

  it("the meter's level comes apart from the bar's state", () => {
    const r = rig();
    r.voiceUi.set(ui({ state: VoiceState.Capturing, level: 0.7 }));
    expect(r.viewModel.level.value).toBe(0.7);
    expect(r.viewModel.ui.value.level).toBe(0);
    expect(r.viewModel.ui.value.state).toBe(VoiceState.Capturing);

    // Only the level changed: the bar is not drawn again.
    let drawn = 0;
    r.viewModel.ui.subscribe(() => drawn++);
    r.voiceUi.set(ui({ state: VoiceState.Capturing, level: 0.2 }));
    expect(drawn).toBe(0);
    expect(r.viewModel.level.value).toBe(0.2);
  });

  it("a card tapped without voice does not build voice mode", () => {
    const r = rig();
    r.viewModel.promptTapped({ ref: s1, requestId: "r1", taken, answer: { kind: "permission", granted: true } });
    r.viewModel.promptTapped({ ref: s1, requestId: "q1", taken, answer: { kind: "question", questionIndex: 0 } });
    expect(r.built()).toBe(0);
  });

  it("a card tapped with voice running is told to voice mode", () => {
    const r = rig();
    r.voiceUi.set(ui({ session: s1, state: VoiceState.AwaitingPermission, running: true }));
    r.viewModel.promptTapped({ ref: s1, requestId: "r1", taken, answer: { kind: "permission", granted: true } });
    r.viewModel.promptTapped({ ref: s1, requestId: "r2", taken, answer: { kind: "permission", granted: false } });
    r.viewModel.promptTapped({ ref: s1, requestId: "q1", taken, answer: { kind: "question", questionIndex: 1 } });
    expect(r.controls.calls).toEqual(["permission s1 r1 true", "permission s1 r2 false", "question s1 q1 1"]);
  });

  it("the bar's actions reach voice mode", () => {
    const r = rig();
    r.viewModel.toggleMic();
    r.viewModel.toggleSpeaker();
    r.viewModel.skip();
    r.viewModel.cancel();
    r.viewModel.dismissError();
    r.viewModel.finish();
    expect(r.controls.calls).toEqual(["mic", "speaker", "skip", "cancel", "dismiss", "deactivate"]);
  });

  it("the controls show once voice is past its start", () => {
    expect(showsControls(ui({ state: VoiceState.Initializing }))).toBe(false);
    expect(showsControls(ui({ state: VoiceState.Error }))).toBe(false);
    expect(showsControls(ui({ state: VoiceState.ListeningReady }))).toBe(true);
    expect(showsControls(ui({ state: VoiceState.Speaking }))).toBe(true);
  });

  it("«Finalizar» takes the iPhone's colours", () => {
    expect(voiceTone(ui({ state: VoiceState.ListeningReady }))).toBe(VoiceTone.Ready);
    expect(voiceTone(ui({ state: VoiceState.Capturing }))).toBe(VoiceTone.Hearing);
    expect(voiceTone(ui({ state: VoiceState.Speaking }))).toBe(VoiceTone.Busy);
    expect(voiceTone(ui({ state: VoiceState.Capturing, micMuted: true }))).toBe(VoiceTone.Off);
    expect(canSpeak(ui({ state: VoiceState.AwaitingPermission }))).toBe(true);
    expect(canSpeak(ui({ state: VoiceState.ListeningReady, micMuted: true }))).toBe(false);
    expect(canSpeak(ui({ state: VoiceState.Speaking }))).toBe(false);
  });
});

// --- The models voice needs (the desktop's own) ---------------------------------------------------------------------

const PARAKEET = "parakeet-tdt-0.6b-v3-int8";
const PIPER_ES = "piper-es_ES-carlfm-x_low";
const KOKORO = "kokoro-multi-lang-v1_0";

function model(id: string, kind: ModelEntry["kind"], state: ModelState, downloadBytes = 600_000_000): ModelEntry {
  return { id, kind, downloadBytes, installedBytes: downloadBytes, voices: [], state };
}

const VOICES: readonly VoiceEntry[] = [
  { id: "kokoro-ef_dora", name: "Dora", locale: "es-ES", quality: 400, model: KOKORO, installed: false },
  { id: "piper-es_ES-carlfm-x_low", name: "Carlfm", locale: "es-ES", quality: 200, model: PIPER_ES, installed: true },
  { id: "kokoro-af_heart", name: "Heart", locale: "en-US", quality: 400, model: KOKORO, installed: false },
];

class FakeCatalog implements ModelCatalogIpc {
  entries: ModelEntry[];
  readonly downloads: string[] = [];
  constructor(entries: ModelEntry[]) {
    this.entries = entries;
  }
  models(): Promise<readonly ModelEntry[]> {
    return Promise.resolve(this.entries);
  }
  voices(): Promise<readonly VoiceEntry[]> {
    return Promise.resolve(VOICES);
  }
  download(id: string): Promise<void> {
    this.downloads.push(id);
    this.set(id, { kind: "downloading", bytes: 0, totalBytes: 600_000_000 });
    return Promise.resolve();
  }
  cancel(): Promise<void> {
    return Promise.resolve();
  }
  remove(): Promise<void> {
    return Promise.resolve();
  }
  set(id: string, state: ModelState): void {
    this.entries = this.entries.map((entry) => (entry.id === id ? { ...entry, state } : entry));
  }
}

function modelsRig(entries: ModelEntry[], voiceId: string | null = null) {
  const catalog = new FakeCatalog(entries);
  const timers = new FakeTimerScheduler();
  const models = new VoiceModels(catalog, timers);
  const controls = new FakeControls();
  const settings = voiceAudioSettings("es-ES", { speech: { locale: "es-ES", voiceId, speed: 1 } });
  const viewModel = new VoiceViewModel({ voiceUi: new StateValue(VoiceUiState.Initial), controls: () => controls, models, settings: () => settings });
  return { catalog, timers, models, controls, viewModel };
}

describe("VoiceViewModel with the models' catalog", () => {
  it("an automatic request expires if the session changed or a download is missing", async () => {
    const r = modelsRig([model(PARAKEET, "recognizer", { kind: "absent" }), model(PIPER_ES, "voice", { kind: "installed" })], PIPER_ES);
    await r.viewModel.wave(s1, () => true);
    expect(r.viewModel.needed.value).toBeNull();
    r.catalog.set(PARAKEET, { kind: "installed" });
    await r.viewModel.wave(s1, () => false);
    expect(r.controls.calls).toEqual([]);
  });

  it("with Parakeet and the voice downloaded, voice starts", async () => {
    const r = modelsRig([model(PARAKEET, "recognizer", { kind: "installed" }), model(PIPER_ES, "voice", { kind: "installed" }), model(KOKORO, "voice", { kind: "absent" })], PIPER_ES);
    await r.viewModel.wave(s1);
    expect(r.controls.calls).toEqual(["activate s1"]);
  });

  it("without Parakeet or the chosen voice, voice does not start and the bar says what is missing and its size", async () => {
    const r = modelsRig([model(PARAKEET, "recognizer", { kind: "absent" }, 640_000_000), model(PIPER_ES, "voice", { kind: "absent" }), model(KOKORO, "voice", { kind: "absent" }, 330_000_000)], "kokoro-ef_dora");
    await r.viewModel.wave(s1);
    expect(r.controls.calls).toEqual([]);
    const needed = r.viewModel.needed.value!;
    expect(needed.ref).toEqual(s1);
    expect(needed.missing.map((each) => [each.model.id, each.model.downloadBytes, each.voiceName])).toEqual([
      [PARAKEET, 640_000_000, null],
      [KOKORO, 330_000_000, "Dora"],
    ]);
  });

  it("an installed voice avoids a needless download when the preferred one is missing", async () => {
    // Dora is first in Spanish, and its model is not downloaded.
    const r = modelsRig([model(PARAKEET, "recognizer", { kind: "installed" }), model(PIPER_ES, "voice", { kind: "installed" }), model(KOKORO, "voice", { kind: "absent" })]);
    await r.viewModel.wave(s1);
    expect(r.viewModel.needed.value).toBeNull();
  });

  it("the download shows its progress and, once done, voice starts where it was asked for without restarting", async () => {
    const r = modelsRig([model(PARAKEET, "recognizer", { kind: "absent" }), model(PIPER_ES, "voice", { kind: "installed" })], PIPER_ES);
    await r.viewModel.wave(s1);
    r.viewModel.downloadNeeded();
    await settle();
    expect(r.catalog.downloads).toEqual([PARAKEET]);
    expect(r.viewModel.needed.value?.missing[0]?.model.state.kind).toBe("downloading");
    // The catalog is read again while it downloads: the progress moves.
    expect(r.timers.pendingKeys.has(MODELS_POLL_KEY)).toBe(true);
    r.catalog.set(PARAKEET, { kind: "downloading", bytes: 300_000_000, totalBytes: 600_000_000 });
    r.timers.advanceBy(MODELS_POLL_MS);
    await settle();
    expect(r.viewModel.needed.value?.missing[0]?.model.state).toEqual({ kind: "downloading", bytes: 300_000_000, totalBytes: 600_000_000 });
    // A second tap on «Descargar» does not download it twice.
    r.viewModel.downloadNeeded();
    expect(r.catalog.downloads).toEqual([PARAKEET]);
    expect(r.controls.calls).toEqual([]);

    // Installed (the plugin's event): voice starts.
    r.models.modelChanged(PARAKEET, { kind: "installed" });
    expect(r.viewModel.needed.value).toBeNull();
    expect(r.controls.calls).toEqual(["activate s1"]);
    expect(r.timers.pendingKeys.has(MODELS_POLL_KEY)).toBe(false);
  });

  it("a download already in progress when voice is asked for shows its progress, and voice waits for it", async () => {
    const r = modelsRig([model(PARAKEET, "recognizer", { kind: "downloading", bytes: 10, totalBytes: 100 }), model(PIPER_ES, "voice", { kind: "installed" })], PIPER_ES);
    await r.viewModel.wave(s1);
    expect(r.controls.calls).toEqual([]);
    expect(r.viewModel.needed.value?.missing[0]?.model.state).toEqual({ kind: "downloading", bytes: 10, totalBytes: 100 });
    r.catalog.set(PARAKEET, { kind: "installed" });
    r.timers.advanceBy(MODELS_POLL_MS);
    await settle();
    expect(r.controls.calls).toEqual(["activate s1"]);
  });

  it("closing the note leaves voice off, also when the model arrives later", async () => {
    const r = modelsRig([model(PARAKEET, "recognizer", { kind: "absent" }), model(PIPER_ES, "voice", { kind: "installed" })], PIPER_ES);
    await r.viewModel.wave(s1);
    r.viewModel.downloadNeeded();
    r.viewModel.dismissNeeded();
    r.models.modelChanged(PARAKEET, { kind: "installed" });
    expect(r.viewModel.needed.value).toBeNull();
    expect(r.controls.calls).toEqual([]);
  });

  it("a failed download stays in the note with its reason, and «Descargar» tries again", async () => {
    const r = modelsRig([model(PARAKEET, "recognizer", { kind: "absent" }), model(PIPER_ES, "voice", { kind: "installed" })], PIPER_ES);
    await r.viewModel.wave(s1);
    r.viewModel.downloadNeeded();
    r.models.modelChanged(PARAKEET, { kind: "failed", error: "disk_full" });
    expect(r.viewModel.needed.value?.missing[0]?.model.state).toEqual({ kind: "failed", error: "disk_full" });
    r.viewModel.downloadNeeded();
    expect(r.catalog.downloads).toEqual([PARAKEET, PARAKEET]);
  });

  it("outside the app (no catalog) nothing is missing", async () => {
    const models = new VoiceModels(null, new FakeTimerScheduler());
    expect(await models.missing(voiceAudioSettings("es-ES"))).toEqual([]);
  });
});
