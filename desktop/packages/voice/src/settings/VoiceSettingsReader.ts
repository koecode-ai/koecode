import type { VoiceVocabulary } from "@koecode/koewire";
import { type ClientState, isKoe, type SessionRef } from "@koe/state";
import type { ReadonlyState } from "../state/StateValue";
import type { VoiceAudioSettings } from "../adapter/VoiceAudioTypes";
import { SpokenAnswers } from "../answer/SpokenAnswers";
import type { ModelEntry } from "../mode/VoiceModels";
import { VoicePreferences } from "./VoicePreferences";

/** Whom voice speaks for: Koe has its own voice when the user chose one. */
export interface VoiceReading {
  /** The session voice follows is Koe (`role: orchestrator`). */
  readonly koe?: boolean;
}

/**
 * The user's voice settings as voice reads them: {@link current} turns the latest {@link VoicePreferences} into the
 * adapter's {@link VoiceAudioSettings} at each use, so a change in Settings › Conversation applies from the next
 * utterance, sentence or tone without restarting voice (iPhone: `applyVoiceSettings` on each change). The same object
 * while nothing changes: read at every sentence, it costs nothing.
 *
 * Koe speaks with Koe's voice when one is chosen, and every other session with the general one (the Mac's
 * `tts_koe_voice`).
 *
 * Android's `voice/VoiceSettingsReader.kt`.
 *
 * @param defaultLocale the language when the user chose none: the system's, read again each time.
 * @param vocabulary the permission words of a language, for the recognizer's bias.
 */
export class VoiceSettingsReader {
  private readonly preferences: ReadonlyState<VoicePreferences>;
  private readonly defaultLocale: () => string;
  private readonly vocabulary: (locale: string) => readonly string[];
  private readonly models: ReadonlyState<readonly ModelEntry[]> | undefined;
  private readonly cached = new Map<boolean, { preferences: VoicePreferences; locale: string; models: readonly ModelEntry[] | undefined; settings: VoiceAudioSettings }>();

  constructor(
    preferences: ReadonlyState<VoicePreferences>,
    defaultLocale: () => string,
    vocabulary: (locale: string) => readonly string[] = (locale) => SpokenAnswers.vocabulary(locale),
    models?: ReadonlyState<readonly ModelEntry[]>,
  ) {
    this.preferences = preferences;
    this.models = models;
    this.defaultLocale = defaultLocale;
    this.vocabulary = vocabulary;
  }

  /** The language of the recognizer, the TTS and the spoken phrases now. */
  locale(): string {
    return VoicePreferences.locale(this.preferences.value, this.defaultLocale());
  }

  current(reading: VoiceReading = {}): VoiceAudioSettings {
    const koe = reading.koe === true;
    const preferences = this.preferences.value;
    const locale = VoicePreferences.locale(preferences, this.defaultLocale());
    const cached = this.cached.get(koe);
    const models = this.models?.value;
    if (cached && cached.preferences === preferences && cached.locale === locale && cached.models === models) return cached.settings;
    // When Koe's own download is gone, use the general selection until it comes back.
    const chosen = koe ? preferences.koeVoiceId : null;
    const hasVoice = chosen && (!models?.length || models.some(m => m.state.kind === "installed" && m.voices.includes(chosen)));
    const voiceId = hasVoice ? chosen : preferences.voiceId;
    const settings: VoiceAudioSettings = Object.freeze({
      locale,
      recognizer: "parakeet",
      userSilenceSec: preferences.silenceSec,
      speech: Object.freeze({ locale, voiceId, speed: preferences.speed }),
      tones: preferences.tones,
      stopVoiceOnHeadphonesLost: preferences.stopOnHeadphonesLost,
      bargeIn: preferences.bargeIn,
      keepAudio: preferences.keepAudio,
      // Off until the user can record their voice in the settings.
      speakerFilter: false,
      permissionPhrases: this.vocabulary(locale),
      vocabulary: [],
      boostedVocabulary: [],
    });
    this.cached.set(koe, { preferences, locale, models, settings });
    return settings;
  }
}

/**
 * The settings voice reads, for the session it follows now (`following`): Koe's voice in Koe (`role: orchestrator`),
 * the general one in every other session, and that session's voice vocabulary as its engine gives it
 * (`Session.voice_vocabulary`): its `terms` and `boosted` as they are, in their order.
 * None when no session is followed, or its engine has not sent it yet: the
 * desktop works out no terms of its own. Read at each use, as the adapter does: the same object while neither the
 * settings nor the vocabulary changed. A `session.patch` decodes the whole session again, so the vocabulary is
 * compared by its words, not by its arrays.
 */
export function followingSettings(
  reader: VoiceSettingsReader,
  client: ReadonlyState<ClientState>,
  following: () => SessionRef | null,
): () => VoiceAudioSettings {
  let last: { base: VoiceAudioSettings; vocabulary: VoiceVocabulary | undefined; settings: VoiceAudioSettings } | null = null;
  return () => {
    const ref = following();
    const session = ref === null ? undefined : client.value.session(ref);
    const base = reader.current({ koe: session !== undefined && isKoe(session) });
    const vocabulary = session?.voiceVocabulary;
    if (last !== null && last.base === base && sameVocabulary(last.vocabulary, vocabulary)) return last.settings;
    const settings =
      vocabulary === undefined || vocabulary.terms.length === 0
        ? base
        : Object.freeze({ ...base, vocabulary: vocabulary.terms, boostedVocabulary: vocabulary.boosted });
    last = { base, vocabulary, settings };
    return settings;
  };
}

function sameVocabulary(a: VoiceVocabulary | undefined, b: VoiceVocabulary | undefined): boolean {
  if (a === b) return true;
  if (a === undefined || b === undefined) return false;
  return sameWords(a.terms, b.terms) && sameWords(a.boosted, b.boosted);
}

function sameWords(a: readonly string[], b: readonly string[]): boolean {
  return a.length === b.length && a.every((word, i) => word === b[i]);
}
