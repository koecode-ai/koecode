import type { VoiceAudioSettings } from "../adapter/VoiceAudioTypes";
import { StateValue, type ReadonlyState } from "../state/StateValue";
import type { TimerScheduler } from "../time/TimerScheduler";
import { installedVoices, voiceDisplayName } from "../settings/VoiceCatalog";

/** A model's state (the crate's `ModelState::to_json`). */
export type ModelState =
  | { readonly kind: "absent"; readonly partialBytes?: number }
  | { readonly kind: "downloading"; readonly bytes: number; readonly totalBytes: number }
  | { readonly kind: "installing" }
  | { readonly kind: "installed"; readonly dir?: string; readonly localCopy?: boolean }
  /** `error` is the crate's `ModelError::code` (`network`, `checksum`, `storage`, `disk_full`); `detail` is for the log. */
  | { readonly kind: "failed"; readonly error: string; readonly detail?: string; readonly partialBytes?: number };

/** One model of the catalog (the crate's `ModelEntry::to_json`). */
export interface ModelEntry {
  readonly id: string;
  /** Parakeet (`recognizer`), a TTS model with one voice or more (`voice`) or the speaker filter's CAM++ (`speaker`). */
  readonly kind: "recognizer" | "voice" | "speaker";
  readonly downloadBytes: number;
  readonly installedBytes: number;
  /** The ids of its voices (`TtsVoice.id`). */
  readonly voices: readonly string[];
  readonly state: ModelState;
}

/** One voice of the TTS (the crate's `VoiceEntry::to_json`). */
export interface VoiceEntry {
  readonly id: string;
  /** Its own name (a person's), never translated. */
  readonly name: string;
  /** BCP 47. */
  readonly locale: string;
  /** The crate's `TtsVoice.quality`: higher is better (200, 300, 400). */
  readonly quality: number;
  /** The model it is in; null for a voice with none to download. */
  readonly model: string | null;
  readonly installed: boolean;
}

/** How the app reaches the catalog: the `koe-voice` plugin's `models`, `voices` and `model_*` commands, or a fake. */
export interface ModelCatalogIpc {
  models(): Promise<readonly ModelEntry[]>;
  /** The voices of `language` (every one when null), ordered as the settings list them. */
  voices(language: string | null): Promise<readonly VoiceEntry[]>;
  download(id: string): Promise<void>;
  cancel(id: string): Promise<void>;
  remove(id: string): Promise<void>;
}

/** A model voice mode needs and does not have yet, with the name of the voice when it is a voice's. */
export interface MissingModel {
  readonly model: ModelEntry;
  /** The voice of the settings it carries; null for Parakeet. */
  readonly voiceName: string | null;
}

/** How often the catalog is read again while a model downloads or installs. */
export const MODELS_POLL_MS = 1_000;
export const MODELS_POLL_KEY = "voiceModels.poll";

/** The language part of a BCP 47 tag, lower case (`es-ES` → `es`). */
function languagePart(tag: string): string {
  return tag.split(/[-_]/)[0]!.toLowerCase();
}

/** The voice the settings use: the one chosen, or the first one of their language (the catalog's order). */
export function settingsVoice(settings: VoiceAudioSettings, voices: readonly VoiceEntry[]): VoiceEntry | null {
  const chosen = settings.speech.voiceId;
  if (chosen !== null) {
    const voice = voices.find((each) => each.id === chosen);
    if (voice !== undefined) return voice;
  }
  const language = languagePart(settings.speech.locale ?? settings.locale);
  return voices.find((each) => languagePart(each.locale) === language) ?? null;
}

/**
 * The models' catalog of the `koe-voice` plugin as voice mode and its settings see it: every model with its state,
 * kept while something downloads (the plugin's `model` events, and the catalog read again every
 * {@link MODELS_POLL_MS}, because those events only flow once the voice engine started), and what the voice settings
 * need that is not downloaded.
 *
 * Outside the app (no plugin) the catalog is empty and nothing is missing.
 */
export class VoiceModels {
  private readonly entriesValue = new StateValue<readonly ModelEntry[]>([]);
  private closed = false;
  private readonly ipc: ModelCatalogIpc | null;
  private readonly timers: TimerScheduler;
  private readonly onError: (what: string, error: unknown) => void;

  constructor(ipc: ModelCatalogIpc | null, timers: TimerScheduler, onError: (what: string, error: unknown) => void = () => {}) {
    this.ipc = ipc;
    this.timers = timers;
    this.onError = onError;
  }

  /** Every model with its last known state. */
  get entries(): ReadonlyState<readonly ModelEntry[]> {
    return this.entriesValue;
  }

  /** Reads the catalog again. */
  async refresh(): Promise<readonly ModelEntry[]> {
    if (this.ipc === null || this.closed) return this.entriesValue.value;
    try {
      this.publish(await this.ipc.models());
    } catch (error) {
      this.onError("models", error);
    }
    return this.entriesValue.value;
  }

  /** A model changed state (the plugin's `model` event). */
  modelChanged(id: string, state: ModelState): void {
    const entries = this.entriesValue.value;
    if (!entries.some((entry) => entry.id === id)) {
      void this.refresh();
      return;
    }
    this.publish(entries.map((entry) => (entry.id === id ? { ...entry, state } : entry)));
  }

  /**
   * What voice needs with `settings` and is not installed: Parakeet, and the model of the voice they use. Empty when
   * everything is there (or outside the app).
   */
  async missing(settings: VoiceAudioSettings): Promise<readonly MissingModel[]> {
    if (this.ipc === null) return [];
    const entries = await this.refresh();
    let voices: readonly VoiceEntry[] = [];
    try {
      voices = await this.ipc.voices(settings.locale);
    } catch (error) {
      this.onError("voices", error);
    }
    const out: MissingModel[] = [];
    const recognizer = entries.find((entry) => entry.kind === "recognizer");
    if (recognizer !== undefined && recognizer.state.kind !== "installed") out.push({ model: recognizer, voiceName: null });
    const available = installedVoices(voices, entries, settings.locale);
    const voice = settingsVoice(settings, available.length ? available : voices);
    const voiceModel = voice?.model == null ? undefined : entries.find((entry) => entry.id === voice.model);
    if (voice !== null && voiceModel !== undefined && voiceModel.state.kind !== "installed") out.push({ model: voiceModel, voiceName: voiceDisplayName(voice) });
    return out;
  }

  /** Downloads model `id` (resuming a partial one); its progress comes in {@link entries}. */
  download(id: string): void {
    this.call("model_download", (ipc) => ipc.download(id));
  }

  cancel(id: string): void {
    this.call("model_cancel", (ipc) => ipc.cancel(id));
  }

  remove(id: string): void {
    this.call("model_delete", (ipc) => ipc.remove(id));
  }

  /** Stops reading the catalog (the app closes). */
  close(): void {
    this.closed = true;
    this.timers.cancel(MODELS_POLL_KEY);
  }

  private call(what: string, run: (ipc: ModelCatalogIpc) => Promise<void>): void {
    if (this.ipc === null || this.closed) return;
    run(this.ipc).then(
      () => this.refresh(),
      (error: unknown) => {
        this.onError(what, error);
        return this.refresh();
      },
    );
  }

  private publish(entries: readonly ModelEntry[]): void {
    this.entriesValue.set(entries);
    const busy = entries.some((entry) => entry.state.kind === "downloading" || entry.state.kind === "installing");
    if (busy && !this.closed) this.timers.schedule(MODELS_POLL_KEY, MODELS_POLL_MS, () => void this.refresh());
    else this.timers.cancel(MODELS_POLL_KEY);
  }
}
