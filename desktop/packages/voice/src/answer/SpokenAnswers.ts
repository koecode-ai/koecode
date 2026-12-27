import { MarkdownText } from "../text/MarkdownText";
import { type SpokenWords, SpokenTable, spokenLanguage } from "../texts";

/**
 * What a spoken answer to a permission says (Swift's `detectPermissionResponse` tuple): «always» is checked first,
 * then «no», then «yes».
 */
export const PermissionWord = {
  Always: "Always",
  Negative: "Negative",
  Affirmative: "Affirmative",
  None: "None",
} as const;
export type PermissionWord = (typeof PermissionWord)[keyof typeof PermissionWord];

/** What to do with the answer to a permission prompt (Swift's `processPermissionTranscription`, permissions). */
export type PermissionReply =
  /** Allow, once or always. «Always» on a permission that does not offer it allows once, as on the iPhone. */
  | { readonly kind: "Granted"; readonly always: boolean }
  | { readonly kind: "Denied" }
  /** Nothing recognisable: say «not understood» and the options again. */
  | { readonly kind: "NotUnderstood" };

export const PermissionReply = {
  Granted: (always: boolean): PermissionReply => ({ kind: "Granted", always }),
  Denied: Object.freeze({ kind: "Denied" }) as PermissionReply,
  NotUnderstood: Object.freeze({ kind: "NotUnderstood" }) as PermissionReply,
} as const;

/** What to do with the answer to a question (Swift's `processPermissionTranscription`, `AskUserQuestion`). */
export type QuestionReply =
  /** Answer with the option at `index` (0-based). */
  | { readonly kind: "Option"; readonly index: number }
  /** Cancel the question: «no» said before any of its parts was answered. */
  | { readonly kind: "Cancel" }
  /** Nothing recognisable: read the question again. */
  | { readonly kind: "NotUnderstood" };

export const QuestionReply = {
  Option: (index: number): QuestionReply => ({ kind: "Option", index }),
  Cancel: Object.freeze({ kind: "Cancel" }) as QuestionReply,
  NotUnderstood: Object.freeze({ kind: "NotUnderstood" }) as QuestionReply,
} as const;

// Swift's `CharacterSet.punctuationCharacters` is the Unicode P* categories: `\p{P}`.
const EDGE_PUNCTUATION = /^\p{P}+|\p{P}+$/gu;
const EDGE_SPACE_OR_PUNCTUATION = /^[\s\p{P}]+|[\s\p{P}]+$/gu;
/** Java's `\s` (Kotlin's `Regex("""\s""")`): ASCII whitespace only. */
const WHITESPACE = /[ \t\n\x0B\f\r]/;

function trimPunctuation(text: string): string {
  return text.replace(EDGE_PUNCTUATION, "");
}

/**
 * The spoken answers to permissions and questions, translated from the iPhone (`VoiceLocalization`'s
 * `detectPermissionResponse` and `VoiceServicesAdapter`'s `matchOptionLabel` and `parseSpokenNumber`). The words
 * («yes», «cancel», «always», the numbers 1 to 5) are not here: they are the common catalog's, in {@link SpokenTable};
 * how an answer is matched is this code. Pure: the language is the voice's ISO 639-1 code («es», «en»…), and the words
 * are what a recognizer may hear, not text shown to the user.
 *
 * Android's `answer/SpokenAnswers.kt`.
 */
export const SpokenAnswers = {
  /**
   * What `text` answers to a permission: first in `language` (always, then no, then yes), then in every other voice
   * language that has words, in the table's order.
   */
  detectPermissionResponse(text: string, language: string | null = null): PermissionWord {
    const own = language !== null ? SpokenAnswers.languageCode(language) : null;
    if (own !== null) {
      const word = classify(text, own);
      if (word !== null) return word;
    }
    for (const code of SpokenTable.languages) {
      if (code === own || !SpokenTable.hasWords(code)) continue;
      const word = classify(text, code);
      if (word !== null) return word;
    }
    return PermissionWord.None;
  },

  /** «Allow once» in `language`, and never when it also says «always». */
  isAffirmative(text: string, language: string): boolean {
    return !SpokenAnswers.isAlways(text, language) && matchesAny(text, SpokenTable.words(language).affirmative);
  },

  isNegative(text: string, language: string): boolean {
    return matchesAny(text, SpokenTable.words(language).negative);
  },

  isAlways(text: string, language: string): boolean {
    return matchesAny(text, SpokenTable.words(language).always);
  },

  /**
   * Every answer word of `language` (always, no, yes), to bias the recognizer while a permission waits
   * (`VoiceAudioSettings.permissionPhrases`).
   */
  vocabulary(language: string): string[] {
    const words: SpokenWords = SpokenTable.words(SpokenAnswers.languageCode(language));
    return [...new Set([...words.always, ...words.negative, ...words.affirmative])];
  },

  /**
   * The answer to a permission prompt, as `processPermissionTranscription` reads it: «always» (allow once when
   * `allowAlways` is false), «no», «yes», or not understood.
   */
  interpretPermission(text: string, language: string | null, allowAlways: boolean): PermissionReply {
    switch (SpokenAnswers.detectPermissionResponse(text, language)) {
      case PermissionWord.Always:
        return PermissionReply.Granted(allowAlways);
      case PermissionWord.Negative:
        return PermissionReply.Denied;
      case PermissionWord.Affirmative:
        return PermissionReply.Granted(false);
      case PermissionWord.None:
        return PermissionReply.NotUnderstood;
    }
  },

  /**
   * The answer to a question with `labels`, as `processPermissionTranscription` reads it. The option comes first (a
   * number, a number word or its label), so «uno» is never the «no» inside it; then «no» cancels while no part of
   * the question was answered (`anyAnswered` false); then «yes» picks the first option.
   */
  interpretQuestion(text: string, labels: readonly string[], language: string | null, anyAnswered: boolean): QuestionReply {
    const option = SpokenAnswers.matchOptionLabel(text, labels);
    if (option !== null) return QuestionReply.Option(option);
    const word = SpokenAnswers.detectPermissionResponse(text, language);
    if (word === PermissionWord.Negative && !anyAnswered) return QuestionReply.Cancel;
    if (word === PermissionWord.Affirmative && labels.length > 0) return QuestionReply.Option(0);
    return QuestionReply.NotUnderstood;
  },

  /**
   * The 0-based index of the option `text` names, or null: a number (1-based) said alone or as one of its words
   * («el uno», «number two»), then a label equal to the text, inside it, or containing it.
   */
  matchOptionLabel(text: string, labels: readonly string[]): number | null {
    const normalized = text.toLowerCase().replace(EDGE_SPACE_OR_PUNCTUATION, "");
    if (normalized.length === 0) return null;

    const option = (number: number | null): number | null =>
      number !== null && number >= 1 && number <= labels.length ? number - 1 : null;

    const whole = option(SpokenAnswers.parseSpokenNumber(normalized));
    if (whole !== null) return whole;
    for (const word of normalized.split(" ")) {
      const clean = trimPunctuation(word);
      if (clean.length === 0) continue;
      const found = option(SpokenAnswers.parseSpokenNumber(clean));
      if (found !== null) return found;
    }
    for (const [index, raw] of labels.entries()) {
      // As it was read: without its markdown («Usar **Postgres** 16» is said «usar postgres 16»).
      const label = trimPunctuation(MarkdownText.plain(raw).toLowerCase());
      if (label.length === 0) continue;
      if (normalized === label || normalized.includes(label) || label.includes(normalized)) return index;
    }
    return null;
  },

  /**
   * A spoken number: digits (ASCII, with an optional sign, in the 32-bit range of Kotlin's `toIntOrNull`), or the
   * words for 1–5 of every voice language.
   */
  parseSpokenNumber(text: string): number | null {
    const trimmed = text.trim();
    if (/^[+-]?[0-9]+$/.test(trimmed)) {
      const value = Number(trimmed);
      if (value >= -2_147_483_648 && value <= 2_147_483_647) return value;
    }
    return SpokenTable.number(trimmed);
  },

  /**
   * The question read aloud with its options numbered (Swift's `speakCurrentQuestion`): «question\n\n1. A.\n\n2. B.».
   * The agent's words lose their markdown ({@link MarkdownText.plain}); the numbers are ours and stay.
   */
  questionPrompt(question: string, labels: readonly string[]): string {
    return (
      `${MarkdownText.plain(question)}\n\n` +
      labels.map((label, i) => `${i + 1}. ${MarkdownText.plain(label)}`).join(".\n\n") +
      "."
    );
  },

  /** «es-ES», «es_ES» or «ES» → «es». */
  languageCode(language: string): string {
    return spokenLanguage(language);
  },
} as const;

function classify(text: string, language: string): PermissionWord | null {
  if (SpokenAnswers.isAlways(text, language)) return PermissionWord.Always;
  if (SpokenAnswers.isNegative(text, language)) return PermissionWord.Negative;
  if (SpokenAnswers.isAffirmative(text, language)) return PermissionWord.Affirmative;
  return null;
}

// Swift's `textMatchesKeyword`: a phrase («por supuesto») inside the text, a single word among its words (so
// «siempre» is never «si»).
function matchesAny(text: string, keywords: readonly string[]): boolean {
  const normalized = trimPunctuation(text.toLowerCase().trim());
  let textWords: string[] | undefined;
  return keywords.some((keyword) => {
    if (normalized === keyword) return true;
    if (keyword.includes(" ")) return normalized.includes(keyword);
    textWords ??= normalized.split(WHITESPACE);
    return textWords.includes(keyword);
  });
}
