/// <reference path="./spokenModule.d.ts" />
import type { SpokenArguments, SpokenKey, TextArgument } from "@koe/texts";
import table from "virtual:koe-spoken";

export type { SpokenKey };

/** A language's words for answering a permission: allow once, cancel, allow for good. */
export interface SpokenWords {
  readonly affirmative: readonly string[];
  readonly negative: readonly string[];
  readonly always: readonly string[];
}

/** The own entries of a table read from JSON, so a code such as «constructor» is never one of Object's. */
function entries<T>(record: Readonly<Record<string, T>>): ReadonlyMap<string, T> {
  return new Map(Object.entries(record));
}

const phrasesByLanguage: ReadonlyMap<string, ReadonlyMap<string, string>> = new Map(
  Object.entries(table.texts).map(([language, phrases]) => [language, entries(phrases)]),
);
const fallbackPhrases = entries(table.fallback);
const wordsByLanguage = entries(table.words);
const numbers = entries(table.numbers);

/**
 * What the voice says and the words it understands, in every language of the voice: spoken.json, which the build
 * generates from the common catalog's area `spoken` (../assets/texts, README «The voice: `spoken`»; the plugin
 * `spokenTexts()` of @koe/texts/vite, module `virtual:koe-spoken`). The table is complete: the generator already
 * applied the rule for a missing phrase, so a phrase is `texts[language]`, or `fallback` for a code the voice does not
 * have, and the words are `words[language]`, or `fallbackWords`. Swift's and Kotlin's `SpokenTable` read the same table.
 */
export const SpokenTable = {
  /** The voice's languages, in the catalog's order: the order in which the other languages' words are tried. */
  languages: table.languages,

  /** The phrases' keys: every language has them all. */
  keys: [...fallbackPhrases.keys()] as readonly string[],

  /** The template of `key` in `language` (an ISO 639-1 code: «es», «en»…), its `{name}` arguments unfilled. */
  template(language: string, key: string): string {
    const template = (phrasesByLanguage.get(language) ?? fallbackPhrases).get(key);
    if (template === undefined) throw new Error(`${key} is not in the voice's table (spoken.json)`);
    return template;
  },

  /** The words of `language`: its own, or the fallback's (the English) when it has none. */
  words(language: string): SpokenWords {
    return wordsByLanguage.get(language) ?? table.fallbackWords;
  },

  /** Whether `language` has words of its own. */
  hasWords(language: string): boolean {
    return wordsByLanguage.has(language);
  },

  /** The number a spoken word names (1 to 5, in any language of the voice), or null. */
  number(word: string): number | null {
    return numbers.get(word) ?? null;
  },
} as const;

/**
 * Replaces each `{name}` of `template` with its argument, in one pass, so an argument that holds braces is said as it
 * is. A name without an argument stays as written.
 */
export function fillSpoken(template: string, args: Readonly<Record<string, TextArgument>>): string {
  return template.replace(/\{([^}]*)\}/g, (whole, name: string) => {
    const value = Object.hasOwn(args, name) ? args[name] : undefined;
    return value === undefined ? whole : String(value);
  });
}

/** The voice's language as the table names it: «es» for «es-ES», «es_ES» or «ES». */
export function spokenLanguage(locale: string): string {
  return locale.split("-")[0]!.split("_")[0]!.toLowerCase();
}

/**
 * The phrase `key` in `language`, a language of the voice («es», «fr», «ja»…) or any other code, which says the
 * catalog's fallback; its arguments are filled by name: `spokenText("fr", "spoken_permission_read_detail", { detail })`.
 */
export function spokenText<K extends SpokenKey>(language: string, key: K, ...args: SpokenArguments[K]): string {
  const [named] = args as readonly (Readonly<Record<string, TextArgument>> | undefined)[];
  return fillSpoken(SpokenTable.template(language, key), named ?? {});
}

/**
 * The phrases the voice says, in a language of the voice (an ISO 639-1 code), from the catalog: Swift's
 * `VoiceLocalization` phrases, with the same choice of phrase, and Kotlin's `SpokenText`. Each phrase is named by its
 * literal key of the catalog's area `spoken`; the texts are only there.
 */
export const SpokenText = {
  /**
   * The whole permission request: what the agent asks for, then the answers on offer (Swift's `permissionMessage`).
   * `detail` is what the request names (a file, a command), if anything.
   */
  permissionMessage(tool: string, detail: string | null, language: string, allowAlways: boolean): string {
    return `${SpokenText.toolAction(tool, detail, language)} ${SpokenText.permissionOptions(language, allowAlways)}`;
  },

  /**
   * What the agent asks for: its tool's phrase, with what the request names when it names something. A tool without
   * a phrase of its own is said by its name, as the agent gives it (Swift's `toolAction`).
   */
  toolAction(tool: string, detail: string | null, language: string): string {
    const named = detail ?? "";
    const withDetail = named.length > 0;
    switch (tool.toLowerCase()) {
      case "read":
        return withDetail ? spokenText(language, "spoken_permission_read_detail", { detail: named }) : spokenText(language, "spoken_permission_read");
      case "write":
        return withDetail ? spokenText(language, "spoken_permission_write_detail", { detail: named }) : spokenText(language, "spoken_permission_write");
      case "edit":
        return withDetail ? spokenText(language, "spoken_permission_edit_detail", { detail: named }) : spokenText(language, "spoken_permission_edit");
      case "bash":
        return withDetail ? spokenText(language, "spoken_permission_bash_detail", { detail: named }) : spokenText(language, "spoken_permission_bash");
      case "glob":
        return withDetail ? spokenText(language, "spoken_permission_glob_detail", { detail: named }) : spokenText(language, "spoken_permission_glob");
      case "grep":
        return withDetail ? spokenText(language, "spoken_permission_grep_detail", { detail: named }) : spokenText(language, "spoken_permission_grep");
      case "webfetch":
        return withDetail
          ? spokenText(language, "spoken_permission_webfetch_detail", { detail: named })
          : spokenText(language, "spoken_permission_webfetch");
      case "websearch":
        return withDetail
          ? spokenText(language, "spoken_permission_websearch_detail", { detail: named })
          : spokenText(language, "spoken_permission_websearch");
      case "task":
        return spokenText(language, "spoken_permission_task");
      default:
        return withDetail
          ? spokenText(language, "spoken_permission_other_detail", { tool, detail: named })
          : spokenText(language, "spoken_permission_other", { tool });
    }
  },

  /** The answers on offer: with «always», or without it when it is not on offer. */
  permissionOptions(language: string, allowAlways: boolean): string {
    return allowAlways ? spokenText(language, "spoken_permission_options_always") : spokenText(language, "spoken_permission_options");
  },

  /** That the answer was not understood, and the options again. */
  permissionNotUnderstood(language: string, allowAlways: boolean): string {
    return spokenText(language, "spoken_permission_not_understood", { options: SpokenText.permissionOptions(language, allowAlways) });
  },

  /** That the agent compacts its conversation. */
  compactingSession(language: string): string {
    return spokenText(language, "spoken_compacting_session");
  },

  /** The voice test: the call to speak. */
  speakNow(language: string): string {
    return spokenText(language, "spoken_speak_now");
  },

  /** The voice test: what it heard, read back. */
  testResponse(heard: string, language: string): string {
    return spokenText(language, "spoken_test_response", { text: heard });
  },

  /** The phrase that tries a voice, in its own language. */
  testPhrase(language: string): string {
    return spokenText(language, "spoken_test_phrase");
  },
} as const;
