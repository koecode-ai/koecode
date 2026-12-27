import { StateValue, type ReadonlyState } from "@koe/koewire-client";
import type { ReadonlyState as Heard } from "../state/StateValue";
import type { ModelCatalogIpc, ModelEntry, VoiceEntry, VoiceModels } from "../mode/VoiceModels";
import { installedVoices, voiceLanguages, voicesOf } from "./VoiceCatalog";
import { VoicePreferences, type ToneVolume, type VoiceSettingsEditor } from "./VoicePreferences";
import type { VoiceSettingsReader } from "./VoiceSettingsReader";
import type { VoiceSpeech } from "./VoiceSpeech";

/** Which «Probar» is speaking: the general voice's or Koe's. */
export type VoiceTestKind = "voice" | "koe";

/** What Settings › Conversation shows ({@link VoiceSettingsViewModel.state}). */
export interface VoiceSettingsState {
  readonly preferences: VoicePreferences;
  /** The language of the recognizer and the TTS: the one chosen, or the system's. */
  readonly locale: string;
  /** Every voice of the catalog, or null while they are read («Cargando voces…»). */
  readonly allVoices: readonly VoiceEntry[] | null;
  /** Which «Probar» speaks; null when none does. */
  readonly speaking: VoiceTestKind | null;
  /** Voice mode is on: «Probar» waits, the voice speaks for voice mode. */
  readonly voiceModeOn: boolean;
  /** Parakeet and the voices' models, with their state. */
  readonly models: readonly ModelEntry[];
}

export const VoiceSettingsState = {
  /**
   * The languages to choose from: those with a voice in the catalog that Parakeet transcribes. A language chosen
   * before that has none is not offered: it is not one voice can use.
   */
  languages(state: VoiceSettingsState): string[] {
    return voiceLanguages(state.allVoices ?? []);
  },

  /** The voices of {@link VoiceSettingsState.locale}, best first (the catalog's `TtsVoice.ordered`). */
  voices(state: VoiceSettingsState): VoiceEntry[] {
    return voicesOf(state.allVoices ?? [], state.locale);
  },

  /** The voice in use: the one chosen if the language has it, or the first local voice of the language; null with none. */
  available(state: VoiceSettingsState): VoiceEntry[] {
    return installedVoices(state.allVoices ?? [], state.models, state.locale);
  },

  voice(state: VoiceSettingsState): VoiceEntry | null {
    const voices = VoiceSettingsState.available(state);
    return voices.find((voice) => voice.id === state.preferences.voiceId) ?? voices[0] ?? null;
  },

  /** Koe's own voice, when one of the language is chosen; null: «the same as the general one». */
  koeVoice(state: VoiceSettingsState): VoiceEntry | null {
    const chosen = state.preferences.koeVoiceId;
    return chosen === null ? null : (VoiceSettingsState.available(state).find((voice) => voice.id === chosen) ?? null);
  },

  /** Parakeet's model; undefined while the catalog is read. */
  parakeet(state: VoiceSettingsState): ModelEntry | undefined {
    return state.models.find((model) => model.kind === "recognizer");
  },

  /** The voices' models, in the catalog's order. */
  voiceModels(state: VoiceSettingsState): ModelEntry[] {
    return state.models.filter((model) => model.kind === "voice");
  },
} as const;

export interface VoiceSettingsViewModelOptions {
  readonly preferences: Heard<VoicePreferences>;
  readonly editor: VoiceSettingsEditor;
  /** The settings as voice reads them: «Probar» speaks as voice mode would. */
  readonly reader: VoiceSettingsReader;
  /** The catalog's voices; null outside the app (none). */
  readonly catalog: ModelCatalogIpc | null;
  /** The models with their state, their download, cancel and delete; null outside the app. */
  readonly models: VoiceModels | null;
  readonly speech: VoiceSpeech;
  /** The test phrase in a locale's language (the catalog's `spoken_test_phrase`). */
  readonly testPhrase: (locale: string) => string;
  /** Whether voice mode is on; never, unless said. */
  readonly voiceModeOn?: Heard<boolean>;
  /** Opens the voice test; none, unless said («Probar la voz» is then off). */
  readonly openVoiceTest?: (() => void) | null;
}

/**
 * Settings › Conversation (the Mac's `SharedConversationSettingsView`): the language shared by the recognizer and the
 * TTS, the voice ordered by quality with «Probar», Koe's voice with its own test, the speed, the tones and their three
 * volumes, the silence, stopping when the headphones go, Parakeet and the voices' models with their download, and
 * «Probar la voz». Every change is stored at once and voice reads it at once.
 *
 * Android's `feature/voice/VoiceSettingsViewModel.kt`, without its recognizer choice and language pack (the desktop
 * has only Parakeet).
 */
export class VoiceSettingsViewModel {
  private readonly options: VoiceSettingsViewModelOptions;
  private readonly value: StateValue<VoiceSettingsState>;
  private readonly stops: (() => void)[] = [];
  private testing: Promise<void> | null = null;
  private closed = false;

  constructor(options: VoiceSettingsViewModelOptions) {
    this.options = options;
    this.value = new StateValue<VoiceSettingsState>({
      preferences: options.preferences.value,
      locale: options.reader.locale(),
      allVoices: options.catalog === null ? [] : null,
      speaking: null,
      voiceModeOn: options.voiceModeOn?.value ?? false,
      models: options.models?.entries.value ?? [],
    });
    this.stops.push(options.preferences.subscribe((preferences) => this.update({ preferences, locale: options.reader.locale() })));
    if (options.voiceModeOn !== undefined) this.stops.push(options.voiceModeOn.subscribe((voiceModeOn) => this.update({ voiceModeOn })));
    if (options.models !== null) {
      this.stops.push(options.models.entries.subscribe((models) => this.update({ models })));
      void options.models.refresh();
    }
    if (options.catalog !== null) {
      // A catalog that cannot list them shows none: the default voice still speaks.
      options.catalog.voices(null).then(
        (voices) => this.update({ allVoices: voices }),
        () => this.update({ allVoices: [] }),
      );
    }
  }

  get state(): ReadonlyState<VoiceSettingsState> {
    return this.value;
  }

  /** «Probar la voz» can open the voice test. */
  get canOpenVoiceTest(): boolean {
    return this.options.openVoiceTest != null;
  }

  setLanguage(tag: string): void {
    this.options.editor.setVoiceLanguage(tag);
  }

  /** `id` null: the first local voice of the language. */
  setVoice(id: string | null): void {
    this.options.editor.setVoiceId(id);
  }

  /** `id` null: «the same as the general one». */
  setKoeVoice(id: string | null): void {
    this.options.editor.setKoeVoiceId(id);
  }

  setSpeed(speed: number): void {
    this.options.editor.setVoiceSpeed(speed);
  }

  setTonesEnabled(enabled: boolean): void {
    this.options.editor.setTonesEnabled(enabled);
  }

  setVolume(kind: ToneVolume, volume: number): void {
    this.options.editor.setToneVolume(kind, volume);
  }

  setSilence(seconds: number): void {
    this.options.editor.setSilence(seconds);
  }

  setStopOnHeadphonesLost(stop: boolean): void {
    this.options.editor.setStopOnHeadphonesLost(stop);
  }

  setBargeIn(on: boolean): void {
    this.options.editor.setBargeIn(on);
  }

  setKeepAudio(on: boolean): void {
    this.options.editor.setKeepAudio(on);
  }

  /**
   * «Probar»: the test phrase of the language with the voice and speed voice would use (Koe's for `koe`); tapped while
   * it speaks, it stops (the Mac's button turns into «Detener»). Nothing while voice mode is on: the voice is busy.
   */
  test(kind: VoiceTestKind = "voice"): void {
    if (this.value.value.speaking !== null) {
      this.options.speech.stop();
      return;
    }
    if (this.value.value.voiceModeOn || this.closed) return;
    const settings = this.options.reader.current({ koe: kind === "koe" });
    this.update({ speaking: kind });
    const testing = this.options.speech
      .say(this.options.testPhrase(settings.locale), settings.speech)
      .catch(() => {
        // Nothing to say about a test that could not speak: the button comes back.
      })
      .finally(() => {
        if (this.testing === testing) {
          this.testing = null;
          this.update({ speaking: null });
        }
      });
    this.testing = testing;
  }

  /** Opens the voice test (it stops voice mode first). */
  openVoiceTest(): void {
    this.options.openVoiceTest?.();
  }

  download(id: string): void {
    this.options.models?.download(id);
  }

  cancel(id: string): void {
    this.options.models?.cancel(id);
  }

  remove(id: string): void {
    this.options.models?.remove(id);
  }

  /** The screen went away: a test still speaking stops, and nothing is heard any more. */
  close(): void {
    if (this.closed) return;
    this.closed = true;
    if (this.value.value.speaking !== null) this.options.speech.stop();
    for (const stop of this.stops.splice(0)) stop();
  }

  private update(changes: Partial<VoiceSettingsState>): void {
    if (this.closed && changes.speaking === undefined) return;
    this.value.set({ ...this.value.value, ...changes });
  }
}
