/**
 * The voice's table as the window gets it: the module `virtual:koe-spoken` of @koe/texts' vite/texts.ts
 * (`spokenTexts()`), which runs the common catalog's generator for the desktop (assets/texts, `texts spoken -target
 * desktop`) on every build: spoken.json (assets/texts/README.md, «The voice: `spoken`»).
 */
declare module "virtual:koe-spoken" {
  interface Words {
    readonly affirmative: readonly string[];
    readonly negative: readonly string[];
    readonly always: readonly string[];
  }
  const table: {
    /** The voice's languages, in the catalog's order. */
    readonly languages: readonly string[];
    /** The phrases of a code that is not a language of the voice: key → template with `{name}` arguments. */
    readonly fallback: Readonly<Record<string, string>>;
    /** The phrases of each language of the voice, complete. */
    readonly texts: Readonly<Record<string, Readonly<Record<string, string>>>>;
    /** The words of a language without its own: the English ones. */
    readonly fallbackWords: Words;
    /** The words of each language that has them. */
    readonly words: Readonly<Record<string, Words>>;
    /** Every number word of every language, with the number (1 to 5) it names. */
    readonly numbers: Readonly<Record<string, number>>;
  };
  export default table;
}
