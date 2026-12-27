/**
 * The catalog's area `spoken` as written, ../assets/texts/source/spoken.<lang>.arb, so the tests compare what the voice
 * reads from the generated table with the source, and with the rule of assets/texts/README.md for a missing phrase.
 * Kotlin's `SpokenCatalog`.
 */
import { readFileSync } from "node:fs";
import { join } from "node:path";
import type { SpokenWords } from "../../src/texts";

const SOURCES = join(import.meta.dirname, "..", "..", "..", "..", "..", "assets", "texts", "source");

type Arb = Readonly<Record<string, unknown>>;

const files = new Map<string, Arb>();

function arb(language: string): Arb {
  let file = files.get(language);
  if (file === undefined) {
    file = JSON.parse(readFileSync(join(SOURCES, `spoken.${language}.arb`), "utf8")) as Arb;
    files.set(language, file);
  }
  return file;
}

const template = arb("en");

interface ArbWords {
  readonly affirmative?: readonly string[];
  readonly negative?: readonly string[];
  readonly always?: readonly string[];
  readonly numbers?: Readonly<Record<string, readonly string[]>>;
}

export const SpokenCatalog = {
  /** `@@x-languages` of spoken.en.arb: the voice's languages, in order. */
  languages: template["@@x-languages"] as readonly string[],

  /** The phrases' keys, as the English template has them. */
  keys: Object.keys(template).filter((key) => key.startsWith("spoken_")),

  /**
   * The phrase `key` in `language` by the README's rule: the language's own, else the phrase's `x-fallback`, else the
   * English; a code outside the voice's languages says the same as a language that lacks the phrase.
   */
  expected(key: string, language: string): string {
    const own = SpokenCatalog.languages.includes(language) ? arb(language)[key] : undefined;
    if (typeof own === "string") return own;
    const fallback = (template[`@${key}`] as { "x-fallback"?: string } | undefined)?.["x-fallback"];
    return fallback ?? (template[key] as string);
  },

  /** `@@x-words` of `language`, or null when it has none: affirmative, negative, always. */
  words(language: string): SpokenWords | null {
    const words = arb(language)["@@x-words"] as ArbWords | undefined;
    if (words === undefined) return null;
    return { affirmative: words.affirmative ?? [], negative: words.negative ?? [], always: words.always ?? [] };
  },

  /** Every number word of every language, with the number it names. */
  numbers(): ReadonlyMap<string, number> {
    const numbers = new Map<string, number>();
    for (const language of SpokenCatalog.languages) {
      const words = (arb(language)["@@x-words"] as ArbWords | undefined)?.numbers ?? {};
      for (const [number, said] of Object.entries(words)) for (const word of said) numbers.set(word, Number(number));
    }
    return numbers;
  },
} as const;
