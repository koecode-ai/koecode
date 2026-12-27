/*
 * What the tests of Settings › Conversation share: a catalog of models and voices, the speech of «Probar», and the
 * settings' model over the real store and reader.
 */
import { StateValue } from "@koe/koewire-client";
import {
  type ModelCatalogIpc,
  type ModelEntry,
  type ModelState,
  type SpeechSettings,
  type VoiceEntry,
  VoiceModels,
  type VoiceSpeech,
  VoiceSettingsReader,
  VoiceSettingsStore,
  VoiceSettingsViewModel,
} from "../../src/index";
import { FakeTimerScheduler } from "../../testFixtures/index";
import { MemoryStore } from "../mode/fixtures";

export const PARAKEET = "parakeet-tdt-0.6b-v3-int8";
export const KOKORO = "kokoro-multi-lang-v1_0";
export const PIPER_ES = "piper-es_ES-carlfm-x_low";
export const PIPER_EN = "piper-en_US-ljspeech-medium";

/** The catalog's voices as the crate gives them, in its order. */
export const DORA: VoiceEntry = { id: "kokoro-ef_dora", name: "kokoro-ef_dora", locale: "es-ES", quality: 400, model: KOKORO, installed: false };
export const ALEX: VoiceEntry = { id: "kokoro-em_alex", name: "kokoro-em_alex", locale: "es-ES", quality: 400, model: KOKORO, installed: false };
export const HEART: VoiceEntry = { id: "kokoro-af_heart", name: "kokoro-af_heart", locale: "en-US", quality: 400, model: KOKORO, installed: false };
export const LJSPEECH: VoiceEntry = { id: PIPER_EN, name: PIPER_EN, locale: "en-US", quality: 300, model: PIPER_EN, installed: false };
export const CARLFM: VoiceEntry = { id: PIPER_ES, name: PIPER_ES, locale: "es-ES", quality: 200, model: PIPER_ES, installed: true };
export const CATALOG_VOICES: readonly VoiceEntry[] = [DORA, ALEX, HEART, LJSPEECH, CARLFM];

export function model(id: string, kind: ModelEntry["kind"], state: ModelState, voices: readonly string[] = [], bytes = 600_000_000): ModelEntry {
  return { id, kind, downloadBytes: bytes, installedBytes: bytes, voices, state };
}

export const MODELS: readonly ModelEntry[] = [
  model(PARAKEET, "recognizer", { kind: "absent" }, [], 670_000_000),
  model(KOKORO, "voice", { kind: "absent" }, [DORA.id, ALEX.id, HEART.id], 330_000_000),
  model(PIPER_EN, "voice", { kind: "absent" }, [PIPER_EN], 63_000_000),
  model(PIPER_ES, "voice", { kind: "installed" }, [PIPER_ES], 28_000_000),
];

/** The same models, every one downloaded: every voice can speak. */
export const ALL_INSTALLED: readonly ModelEntry[] = MODELS.map((entry) => ({ ...entry, state: { kind: "installed" } }));

/** The plugin's catalog: its models and voices, and what was asked of it. */
export class FakeCatalog implements ModelCatalogIpc {
  entries: ModelEntry[];
  voiceList: readonly VoiceEntry[];
  readonly calls: string[] = [];
  /** The voices are held until {@link release}. */
  private held: ((voices: readonly VoiceEntry[]) => void) | null = null;
  private readonly hold: boolean;

  constructor(o: { entries?: readonly ModelEntry[]; voices?: readonly VoiceEntry[]; hold?: boolean } = {}) {
    this.entries = [...(o.entries ?? MODELS)];
    this.voiceList = o.voices ?? CATALOG_VOICES;
    this.hold = o.hold ?? false;
  }

  models(): Promise<readonly ModelEntry[]> {
    return Promise.resolve(this.entries);
  }

  voices(language: string | null): Promise<readonly VoiceEntry[]> {
    this.calls.push(`voices ${language}`);
    if (!this.hold) return Promise.resolve(this.voiceList);
    return new Promise((resolve) => {
      this.held = resolve;
    });
  }

  release(): void {
    this.held?.(this.voiceList);
  }

  download(id: string): Promise<void> {
    this.calls.push(`download ${id}`);
    return Promise.resolve();
  }

  cancel(id: string): Promise<void> {
    this.calls.push(`cancel ${id}`);
    return Promise.resolve();
  }

  remove(id: string): Promise<void> {
    this.calls.push(`delete ${id}`);
    return Promise.resolve();
  }

  set(id: string, state: ModelState): void {
    this.entries = this.entries.map((entry) => (entry.id === id ? { ...entry, state } : entry));
  }
}

/** «Probar»'s speech: what it said, and the phrase held until {@link finish} or a stop. */
export class FakeSpeech implements VoiceSpeech {
  readonly said: [string, SpeechSettings][] = [];
  stops = 0;
  private speaking: (() => void) | null = null;

  say(text: string, speech: SpeechSettings): Promise<void> {
    this.said.push([text, speech]);
    return new Promise((resolve) => {
      this.speaking = resolve;
    });
  }

  stop(): void {
    this.stops++;
    this.finish();
  }

  finish(): void {
    const done = this.speaking;
    this.speaking = null;
    done?.();
  }
}

/** The settings' model over a store in memory, the system in `system`'s language. */
export function settingsRig(o: { catalog?: FakeCatalog | null; system?: string } = {}) {
  const store = new VoiceSettingsStore(new MemoryStore(), o.system);
  const catalog = o.catalog === undefined ? new FakeCatalog() : o.catalog;
  const timers = new FakeTimerScheduler();
  const models = catalog === null ? null : new VoiceModels(catalog, timers);
  const reader = new VoiceSettingsReader(store.preferences, () => o.system ?? "en-US", undefined, models?.entries);
  const speech = new FakeSpeech();
  const voiceModeOn = new StateValue(false);
  const opened: string[] = [];
  const viewModel = new VoiceSettingsViewModel({
    preferences: store.preferences,
    editor: store,
    reader,
    catalog,
    models,
    speech,
    testPhrase: (locale) => `test ${locale}`,
    voiceModeOn,
    openVoiceTest: () => opened.push("voice test"),
  });
  return { store, reader, catalog, models, speech, voiceModeOn, opened, viewModel, timers };
}
