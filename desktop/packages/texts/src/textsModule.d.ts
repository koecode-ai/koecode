/**
 * The interface texts as the window gets them: the module `virtual:koe-texts` of vite/texts.ts (`texts()`), which
 * runs the common catalog's generator for the desktop (assets/texts, `texts generate -target desktop`) on every
 * build. One table per language: key → text with {0}, {1}… for its arguments, or a plural's forms.
 */
declare module "virtual:koe-texts" {
  export const en: Readonly<Record<string, string | Readonly<Record<string, string>>>>;
  export const es: Readonly<Record<string, string | Readonly<Record<string, string>>>>;
}
