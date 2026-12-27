/// <reference path="./textsModule.d.ts" />
import { en, es } from "virtual:koe-texts";
import { PLURAL_ARGUMENTS, type TextArgument, type TextArguments, type TextKey } from "./generated/keys";
import type { Language } from "./language";

/** A text of the table: a string, or a plural's forms by CLDR category (`one`, `other`…). */
export type TableText = string | Readonly<Record<string, string>>;

/** Key → text of one language. */
export type TextTable = Readonly<Record<string, TableText>>;

/** An argument of a text: replaces its placeholder {0}, {1}… Numbers are written in the language's format. */
export type TextArg = TextArgument;

/**
 * Resolves a key of the catalog to its text in the app's language. The key must reach the desktop app, and the
 * arguments are the ones its text declares, in their order (generated/keys.ts): anything else does not compile.
 */
export type Translate = <K extends TextKey>(key: K, ...args: TextArguments[K]) => string;

export interface Texts {
  readonly language: Language;
  readonly t: Translate;
  has(key: string): boolean;
}

export class TextsError extends Error {
  override name = "TextsError";
}

/**
 * The tables of every language, as the build generates them from the common catalog (../assets/texts, `texts
 * generate -target desktop`) with the plugin of vite/texts.ts: every key that reaches the desktop app, once.
 */
export const TEXT_TABLES: Readonly<Record<Language, TextTable>> = { en, es };

/**
 * Replaces {0}, {1}… with the arguments. A placeholder without its argument is left as it is, so a missing
 * argument shows instead of disappearing.
 */
export function formatText(template: string, args: readonly TextArg[], language: Language = "en"): string {
  if (args.length === 0) return template;
  const numbers = new Intl.NumberFormat(language);
  return template.replace(/\{(\d+)\}/g, (whole, index: string) => {
    const arg = args[Number(index)];
    if (arg === undefined) return whole;
    return typeof arg === "number" ? numbers.format(arg) : arg;
  });
}

/**
 * The form of a plural for a number, by the language's rules (Intl.PluralRules): `other` when the text has no form
 * of that category (Spanish's `many`, for example).
 */
export function pluralForm(forms: Readonly<Record<string, string>>, count: number, language: Language): string {
  const category = new Intl.PluralRules(language).select(count);
  const form = forms[category] ?? forms["other"];
  if (form === undefined) throw new TextsError(`a plural without its form other: ${JSON.stringify(forms)}`);
  return form;
}

export interface CreateTextsOptions {
  /** Called once per key that no table has; the text shown is the key itself. */
  onMissing?: (key: string) => void;
  /** The tables; the generated ones (TEXT_TABLES) by default. The tests of @koe/texts give their own. */
  tables?: Readonly<Record<Language, TextTable>>;
}

/** The texts of the whole app in one language, from the one table the build generates from the catalog. */
export function createTexts(language: Language, options: CreateTextsOptions = {}): Texts {
  const tables = options.tables ?? TEXT_TABLES;
  const table = tables[language];
  const fallback = tables.en;
  const plurals: Readonly<Partial<Record<string, number>>> = PLURAL_ARGUMENTS;
  const reported = new Set<string>();
  const resolve = (key: string, args: readonly TextArg[]): string => {
    const text = table[key] ?? fallback[key];
    if (text === undefined) {
      if (!reported.has(key)) {
        reported.add(key);
        options.onMissing?.(key);
      }
      return key;
    }
    if (typeof text === "string") return formatText(text, args, language);
    const count = args[plurals[key] ?? 0];
    return formatText(pluralForm(text, typeof count === "number" ? count : Number(count), language), args, language);
  };
  const t = ((key: TextKey, ...args: readonly TextArg[]) => resolve(key, args)) as Translate;
  return { language, t, has: (key: string): boolean => key in table || key in fallback };
}
