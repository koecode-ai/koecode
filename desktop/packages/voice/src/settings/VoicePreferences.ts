import { StateValue, type ReadonlyState } from "@koe/koewire-client";
import type { FeatureStore, StoredValue } from "@koe/shell";
import { languageOf } from "@koe/texts";
import { ToneSettings, USER_SILENCE_DEFAULT_SEC } from "../adapter/VoiceAudioTypes";

/** The speed of the voice: 0.5–2.0 in steps of 0.1, 1.0 by default (the iPhone's slider). */
export const VoiceSpeed = { MIN: 0.5, MAX: 2.0, DEFAULT: 1.0, STEP: 0.1 } as const;

/** The silence that ends an utterance: 0.5–3.0 s in steps of 0.1, 1.5 s by default (the iPhone's slider). */
export const VoiceSilence = { MIN_SEC: 0.5, MAX_SEC: 3.0, DEFAULT_SEC: USER_SILENCE_DEFAULT_SEC, STEP_SEC: 0.1 } as const;

/**
 * Whether this computer offers talking over Koe to interrupt it (barge-in): the one rule. Off while the desktop does
 * not keep its own voice out of the microphone: with a laptop's speakers and microphone Koe hears itself and stops on
 * its own. While it is off the setting is hidden in Settings › Conversation and voice never
 * arms barge-in, whatever an earlier version stored; the code behind it stays.
 */
export const BARGE_IN_AVAILABLE: boolean = false;

/** The three volumes of the tones, 0–1 (Android's `ToneVolume`). */
export type ToneVolume = "feedback" | "tool" | "processing";
export const TONE_VOLUMES: readonly ToneVolume[] = ["feedback", "tool", "processing"];

/** The volume of `kind` in `tones`. */
export function toneVolume(tones: ToneSettings, kind: ToneVolume): number {
  return kind === "feedback" ? tones.feedbackVolume : kind === "tool" ? tones.toolVolume : tones.processingVolume;
}

/**
 * The voice settings the user chooses in Settings › Conversation (the Mac's `SharedConversationSettingsView` and
 * Android's `VoicePreferences`), as this computer keeps them: they are the app's, not an engine's. Every value is in its
 * range: {@link readVoicePreferences} clamps what it reads. There is no recognizer to choose: on the desktop it is
 * always Parakeet.
 */
export interface VoicePreferences {
  /** The language of the recognizer and the TTS (BCP 47, `es-ES`), or null for the system's ({@link defaultVoiceLocale}). */
  readonly languageTag: string | null;
  /** The voice (a catalog `VoiceEntry.id`), or null for the first local voice of the language. */
  readonly voiceId: string | null;
  /** Koe's voice, or null for «the same as the general one». */
  readonly koeVoiceId: string | null;
  /** {@link VoiceSpeed.MIN}–{@link VoiceSpeed.MAX}. */
  readonly speed: number;
  /** The tones' switch and their three volumes. */
  readonly tones: ToneSettings;
  /** {@link VoiceSilence.MIN_SEC}–{@link VoiceSilence.MAX_SEC}. */
  readonly silenceSec: number;
  /** Stop voice when the headphones go with no handover (on by default, as on the iPhone). */
  readonly stopOnHeadphonesLost: boolean;
  /** Talking over Koe interrupts it (barge-in): off by default, and always off while {@link BARGE_IN_AVAILABLE} is. */
  readonly bargeIn: boolean;
  /** Keep each utterance's audio and transcript on this computer, to check recognition with one's own voice (off). */
  readonly keepAudio: boolean;
}

export const VoicePreferences = {
  /** An empty profile: the iPhone's defaults. */
  Default: Object.freeze<VoicePreferences>({
    languageTag: null,
    voiceId: null,
    koeVoiceId: null,
    speed: VoiceSpeed.DEFAULT,
    tones: ToneSettings.Default,
    silenceSec: VoiceSilence.DEFAULT_SEC,
    stopOnHeadphonesLost: true,
    bargeIn: false,
    keepAudio: false,
  }),

  /** The defaults with `changes`. */
  of(changes: Partial<VoicePreferences> = {}): VoicePreferences {
    return { ...VoicePreferences.Default, ...changes };
  },

  /** The language: the one chosen, or `fallback` (the system's) when none is. */
  locale(preferences: VoicePreferences, fallback: string): string {
    return preferences.languageTag ?? fallback;
  },

  equal(a: VoicePreferences, b: VoicePreferences): boolean {
    return (
      a.languageTag === b.languageTag &&
      a.voiceId === b.voiceId &&
      a.koeVoiceId === b.koeVoiceId &&
      a.speed === b.speed &&
      a.silenceSec === b.silenceSec &&
      a.stopOnHeadphonesLost === b.stopOnHeadphonesLost &&
      a.bargeIn === b.bargeIn &&
      a.keepAudio === b.keepAudio &&
      a.tones.enabled === b.tones.enabled &&
      a.tones.feedbackVolume === b.tones.feedbackVolume &&
      a.tones.toolVolume === b.tones.toolVolume &&
      a.tones.processingVolume === b.tones.processingVolume
    );
  },
} as const;

/**
 * The voice's language when the user chose none: Spanish when the system is in Spanish, English otherwise (the only
 * two languages with voices in the catalog).
 */
export function defaultVoiceLocale(systemLanguage: string | null | undefined): string {
  return languageOf(systemLanguage) === "es" ? "es-ES" : "en-US";
}

/** Where each setting is kept in the voice feature's store (Android's `AppSettings` keys, plus Koe's voice). */
export const VoiceSettingKeys = {
  language: "voice_language",
  voiceId: "voice_id",
  koeVoiceId: "voice_koe_id",
  speed: "voice_speed",
  tonesEnabled: "voice_tones_enabled",
  feedbackVolume: "voice_feedback_volume",
  toolVolume: "voice_tool_volume",
  processingVolume: "voice_processing_volume",
  silenceSec: "voice_silence_sec",
  stopOnHeadphonesLost: "voice_stop_on_headphones_lost",
  bargeIn: "voice_barge_in",
  keepAudio: "voice_keep_audio",
} as const;

const VOLUME_KEYS: Readonly<Record<ToneVolume, string>> = {
  feedback: VoiceSettingKeys.feedbackVolume,
  tool: VoiceSettingKeys.toolVolume,
  processing: VoiceSettingKeys.processingVolume,
};

function voiceKey(key: string, locale: string): string {
  return key + "." + locale.replaceAll("_", "-").toLowerCase();
}

/** A language tag the voice can mean: a language of two or three letters with an optional region (`es`, `es-ES`). */
const LANGUAGE_TAG = /^[a-z]{2,3}(?:[-_][a-z0-9]{2,8})*$/i;

function clamp(value: StoredValue | undefined, fallback: number, min: number, max: number): number {
  if (typeof value !== "number" || Number.isNaN(value)) return fallback;
  return Math.min(max, Math.max(min, value));
}

function text(value: StoredValue | undefined): string | null {
  return typeof value === "string" && value.trim() !== "" ? value : null;
}

function flag(value: StoredValue | undefined, fallback: boolean): boolean {
  return typeof value === "boolean" ? value : fallback;
}

/**
 * The voice settings kept in `store`, each clamped to its range; a value that is missing, of another type, not a
 * number or not a language is its default (Android's `AppSettings.voice`).
 */
export function readVoicePreferences(store: FeatureStore, fallback = "en-US"): VoicePreferences {
  const d = VoicePreferences.Default;
  const language = text(store.get(VoiceSettingKeys.language));
  const languageTag = language !== null && LANGUAGE_TAG.test(language) ? language : null;
  const choice = (key: string) => text(store.get(voiceKey(key, languageTag ?? fallback))) ?? text(store.get(key));
  return {
    languageTag,
    voiceId: choice(VoiceSettingKeys.voiceId),
    koeVoiceId: choice(VoiceSettingKeys.koeVoiceId),
    speed: clamp(store.get(VoiceSettingKeys.speed), d.speed, VoiceSpeed.MIN, VoiceSpeed.MAX),
    tones: {
      enabled: flag(store.get(VoiceSettingKeys.tonesEnabled), d.tones.enabled),
      feedbackVolume: clamp(store.get(VOLUME_KEYS.feedback), d.tones.feedbackVolume, 0, 1),
      toolVolume: clamp(store.get(VOLUME_KEYS.tool), d.tones.toolVolume, 0, 1),
      processingVolume: clamp(store.get(VOLUME_KEYS.processing), d.tones.processingVolume, 0, 1),
    },
    silenceSec: clamp(store.get(VoiceSettingKeys.silenceSec), d.silenceSec, VoiceSilence.MIN_SEC, VoiceSilence.MAX_SEC),
    stopOnHeadphonesLost: flag(store.get(VoiceSettingKeys.stopOnHeadphonesLost), d.stopOnHeadphonesLost),
    bargeIn: BARGE_IN_AVAILABLE && flag(store.get(VoiceSettingKeys.bargeIn), d.bargeIn),
    keepAudio: flag(store.get(VoiceSettingKeys.keepAudio), d.keepAudio),
  };
}

/** How Settings › Conversation changes the {@link VoicePreferences} (Android's `VoiceSettingsEditor`). */
export interface VoiceSettingsEditor {
  /** The voice language (`tag` null: the system's). */
  setVoiceLanguage(tag: string | null): void;
  /** The voice (`id` null: the first local voice of the language). */
  setVoiceId(id: string | null): void;
  /** Koe's voice (`id` null: the same as the general one). */
  setKoeVoiceId(id: string | null): void;
  setVoiceSpeed(speed: number): void;
  setTonesEnabled(enabled: boolean): void;
  setToneVolume(kind: ToneVolume, volume: number): void;
  setSilence(seconds: number): void;
  setStopOnHeadphonesLost(stop: boolean): void;
  setBargeIn(on: boolean): void;
  setKeepAudio(on: boolean): void;
}

/**
 * The voice settings of this computer, over the voice feature's store (`store/voice.json` in the app's data):
 * {@link preferences} is what they are now, read again after each change, so voice and the settings see a change at
 * once. The store keeps what it is given; reading clamps it.
 */
export class VoiceSettingsStore implements VoiceSettingsEditor {
  private readonly fallback: string;
  private readonly store: FeatureStore;
  private readonly value: StateValue<VoicePreferences>;

  constructor(store: FeatureStore, fallback = "en-US") {
    this.fallback = fallback;
    this.store = store;
    this.value = new StateValue(readVoicePreferences(store, fallback));
  }

  /** The settings now; the same object while nothing changes. */
  get preferences(): ReadonlyState<VoicePreferences> {
    return this.value;
  }

  setVoiceLanguage(tag: string | null): void {
    this.change(() => this.put(VoiceSettingKeys.language, tag));
  }

  setVoiceId(id: string | null): void {
    this.change(() => this.put(voiceKey(VoiceSettingKeys.voiceId, this.locale), id));
  }

  setKoeVoiceId(id: string | null): void {
    this.change(() => this.put(voiceKey(VoiceSettingKeys.koeVoiceId, this.locale), id));
  }

  setVoiceSpeed(speed: number): void {
    this.change(() => this.store.set(VoiceSettingKeys.speed, speed));
  }

  setTonesEnabled(enabled: boolean): void {
    this.change(() => this.store.set(VoiceSettingKeys.tonesEnabled, enabled));
  }

  setToneVolume(kind: ToneVolume, volume: number): void {
    this.change(() => this.store.set(VOLUME_KEYS[kind], volume));
  }

  setSilence(seconds: number): void {
    this.change(() => this.store.set(VoiceSettingKeys.silenceSec, seconds));
  }

  setStopOnHeadphonesLost(stop: boolean): void {
    this.change(() => this.store.set(VoiceSettingKeys.stopOnHeadphonesLost, stop));
  }

  setBargeIn(on: boolean): void {
    this.change(() => this.store.set(VoiceSettingKeys.bargeIn, on));
  }

  setKeepAudio(on: boolean): void {
    this.change(() => this.store.set(VoiceSettingKeys.keepAudio, on));
  }

  private put(key: string, value: string | null): void {
    if (value === null) this.store.delete(key);
    else this.store.set(key, value);
  }

  private get locale(): string {
    return VoicePreferences.locale(this.value.value, this.fallback);
  }

  private change(write: () => void): void {
    // Bind pre-locale choices to the original language before the first edit.
    for (const key of [VoiceSettingKeys.voiceId, VoiceSettingKeys.koeVoiceId]) {
      const legacy = text(this.store.get(key));
      if (legacy !== null) {
        this.store.set(voiceKey(key, this.locale), legacy);
        this.store.delete(key);
      }
    }
    write();
    this.reload();
  }

  reload(): void {
    const read = readVoicePreferences(this.store, this.fallback);
    if (!VoicePreferences.equal(read, this.value.value)) this.value.set(read);
  }
}
