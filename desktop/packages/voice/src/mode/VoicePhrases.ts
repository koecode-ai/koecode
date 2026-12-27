import { EngineTextRenderer } from "@koe/sessions";
import { type Language, type TextKey, type Texts, createTexts, languageOf } from "@koe/texts";
import type { Text } from "@koecode/koewire";
import { VoiceAudioFailure } from "../adapter/VoiceAudioTypes";
import { SpokenAnswers } from "../answer/SpokenAnswers";
import type { AudioRouteFailureMessage } from "../route/AudioRouteEffect";
import { voiceFailureKey } from "./VoiceFailureTexts";
import { SpokenText, spokenLanguage } from "../texts";

/**
 * What voice mode says and shows (the phrases of {@link VoicePhrases}), so the coordinator and the agent effects need
 * no text tables and their tests can give fixed texts. Android's `SpokenPhrases`.
 */
export interface SpokenPhrases {
  /** The permission prompt of `tool` with the answers on offer. */
  permissionPrompt(tool: string, allowAlways: boolean): string;
  /** «I didn't understand.» and the options again. */
  permissionNotUnderstood(allowAlways: boolean): string;
  /** A question with its options numbered. */
  question(question: string, labels: readonly string[]): string;
  /** «Compacting session.». */
  compacting(): string;
  /** The text of a failure of the voice services, shown to the user. */
  describe(failure: VoiceAudioFailure): string;
  /** The headphones went and the setting stopped voice: shown to the user. */
  headphonesLost(): string;
}

/** The text key of each failure of the audio route (Swift's `notifyRecoveryFailed` handler). */
export function routeFailureKey(message: AudioRouteFailureMessage): string {
  return voiceFailureKey(VoiceAudioFailure.Route(message));
}

export interface VoicePhrasesOptions {
  /** The voice's language as BCP 47 (`es-ES`), read at each phrase: a change of the setting speaks the next one. */
  readonly voiceLocale: () => string;
  /** The interface's language, for the failures (shown, not spoken). */
  readonly interfaceLanguage: () => Language;
  /** The engine's texts (a permission's message); by default the generated catalog. */
  readonly renderer?: EngineTextRenderer;
}

/**
 * The phrases voice mode says and the texts of its failures (Swift's `VoiceLocalization` and the `L10n` keys the
 * adapter uses), from this package's texts.
 *
 * The spoken phrases come from the common catalog's area `spoken` ({@link SpokenText}, over the table the build
 * generates), in the voice's language ({@link VoicePhrasesOptions.voiceLocale}), not the interface's: an app in English
 * speaks Spanish when the user chose es-ES for voice, and French when the voice speaks French. A language the voice
 * does not have says what the catalog's rule gives it (assets/texts/README.md, «The voice: `spoken`»). The engine's
 * texts follow the voice's language too, in English or Spanish. The failures ({@link describe}) are shown, not spoken,
 * so they follow the interface, as on the iPhone.
 *
 * Android's `voice/VoicePhrases.kt`.
 */
export class VoicePhrases implements SpokenPhrases {
  private readonly options: VoicePhrasesOptions;
  private readonly renderer: EngineTextRenderer;
  private readonly byLanguage = new Map<Language, Texts>();

  constructor(options: VoicePhrasesOptions) {
    this.options = options;
    this.renderer = options.renderer ?? new EngineTextRenderer();
  }

  /** The language of the engine's texts in the voice: Spanish for a Spanish voice, English for any other. */
  get voiceLanguage(): Language {
    return languageOf(this.options.voiceLocale());
  }

  /** The voice's language as the catalog names it: «es» for es-ES, «fr» for fr-FR. */
  private spokenLanguage(): string {
    return spokenLanguage(this.options.voiceLocale());
  }

  private texts(language: Language): Texts {
    let texts = this.byLanguage.get(language);
    if (texts === undefined) {
      texts = createTexts(language);
      this.byLanguage.set(language, texts);
    }
    return texts;
  }

  private shown(key: TextKey): string {
    return this.texts(this.options.interfaceLanguage()).t(key);
  }

  /**
   * The permission prompt of `tool` with the answers on offer (Swift's `permissionMessage` with no detail, as the
   * adapter calls it): the tool's phrase, then the answers on offer.
   */
  permissionPrompt(tool: string, allowAlways: boolean): string {
    return this.permissionMessage(tool, null, allowAlways);
  }

  /** The permission request of `tool`, naming `detail` (a file, a command) when there is one. */
  permissionMessage(tool: string, detail: string | null, allowAlways: boolean): string {
    return SpokenText.permissionMessage(tool, detail, this.spokenLanguage(), allowAlways);
  }

  /** «Say: allow, cancel, or always.» or, when «always» is not on offer, «Say: allow or cancel.». */
  permissionOptions(allowAlways: boolean): string {
    return SpokenText.permissionOptions(this.spokenLanguage(), allowAlways);
  }

  /** «I didn't understand.» and the options again. */
  permissionNotUnderstood(allowAlways: boolean): string {
    return SpokenText.permissionNotUnderstood(this.spokenLanguage(), allowAlways);
  }

  /** The question with its options numbered (Swift's `speakCurrentQuestion`). */
  question(question: string, labels: readonly string[]): string {
    return SpokenAnswers.questionPrompt(question, labels);
  }

  /** A text of the engine (a permission's message) in the voice's language, as the screen shows it in its own. */
  engineText(text: Text): string {
    return this.renderer.render(text, this.voiceLanguage);
  }

  /** «Compacting session.». */
  compacting(): string {
    return SpokenText.compactingSession(this.spokenLanguage());
  }

  /** The voice test: «Speak now». */
  speakNow(): string {
    return SpokenText.speakNow(this.spokenLanguage());
  }

  /** The voice test: what it heard, read back. */
  testResponse(heard: string): string {
    return SpokenText.testResponse(heard, this.spokenLanguage());
  }

  /** The phrase that tries a voice, in its own language. */
  testPhrase(): string {
    return SpokenText.testPhrase(this.spokenLanguage());
  }

  /** The text of a failure of the voice services, in the interface's language (the adapter's `describe`). */
  describe(failure: VoiceAudioFailure): string {
    return this.shown(voiceFailureKey(failure));
  }

  /** «The headphones disconnected: voice mode stopped.», in the interface's language. */
  headphonesLost(): string {
    return this.shown("voice_headphones_lost");
  }
}
