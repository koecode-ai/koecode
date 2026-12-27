/**
 * The engine's texts as the window gets them: the module `virtual:koe-engine-texts` of vite/engineTexts.ts
 * (`engineTexts()`), which runs the common catalog's generator for the desktop (assets/texts, `texts engine -target
 * desktop`) on every build. One table per language, `engine_text_<code>` → template with `{name}` for an argument
 * (assets/texts/README.md, «The engine's texts»).
 */
declare module "virtual:koe-engine-texts" {
  export const en: Readonly<Record<string, string>>;
  export const es: Readonly<Record<string, string>>;
}
