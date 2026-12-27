/** The languages of the app. English is the default; Spanish when the system is in Spanish (like Android's values/values-es). */
export type Language = "en" | "es";

export const LANGUAGES: readonly Language[] = ["en", "es"];

/**
 * The language of the app for a system locale ("es", "es-ES", "es_ES.UTF-8"…): Spanish for any Spanish locale,
 * English for everything else, also for an empty or unknown one.
 */
export function languageOf(locale: string | null | undefined): Language {
  const tag = (locale ?? "").trim().toLowerCase();
  return /^es(?:$|[-_.@])/.test(tag) ? "es" : "en";
}
