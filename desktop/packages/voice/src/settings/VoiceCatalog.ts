import type { ModelEntry, VoiceEntry } from "../mode/VoiceModels";

/**
 * The languages Parakeet transcribes: the 25 European languages of Parakeet TDT 0.6B v3's model card, the same list as
 * the crate's `ParakeetSpeechToText::LANGUAGES`.
 */
export const PARAKEET_LANGUAGES: ReadonlySet<string> = new Set([
  "bg", "hr", "cs", "da", "nl", "en", "et", "fi", "fr", "de", "el", "hu", "it", "lv", "lt",
  "mt", "pl", "pt", "ro", "sk", "sl", "es", "sv", "ru", "uk",
]);

/** The language part of a BCP 47 tag, lower case (`es-ES` → `es`). */
export function languagePart(tag: string): string {
  return tag.split(/[-_]/)[0]!.toLowerCase();
}

/** The region part of a BCP 47 tag, upper case (`es-ES` → `ES`), or "" when it has none. */
function regionPart(tag: string): string {
  const region = tag.split(/[-_]/).slice(1).find((part) => /^[a-z]{2}$|^\d{3}$/i.test(part));
  return region?.toUpperCase() ?? "";
}

/**
 * The voices of `locale`, best first: a voice of another region of the language only when `locale` has none of its own
 * region, then the crate's `TtsVoice.ordered` (every voice is local: by quality, then by name). Android's
 * `TtsVoice.of`.
 */
export function voicesOf(voices: readonly VoiceEntry[], locale: string): VoiceEntry[] {
  const language = languagePart(locale);
  const region = regionPart(locale);
  const ofLanguage = voices.filter((voice) => languagePart(voice.locale) === language);
  const ofRegion = region === "" ? ofLanguage : ofLanguage.filter((voice) => regionPart(voice.locale) === region);
  const chosen = ofRegion.length > 0 ? ofRegion : ofLanguage;
  return [...chosen].sort((a, b) => b.quality - a.quality || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
}

/**
 * The languages voice can use: those with a voice in the catalog that Parakeet transcribes, one tag each, in the
 * catalog's order.
 */
export function voiceLanguages(voices: readonly VoiceEntry[]): string[] {
  const out: string[] = [];
  for (const voice of voices) {
    if (!PARAKEET_LANGUAGES.has(languagePart(voice.locale))) continue;
    if (!out.some((tag) => tag.toLowerCase() === voice.locale.toLowerCase())) out.push(voice.locale);
  }
  return out;
}

/** The name of a language in `display` (`es-ES` in Spanish: «español (España)»), with a capital letter. */
export function languageName(tag: string, display: string): string {
  let name = tag;
  try {
    name = new Intl.DisplayNames([display], { type: "language" }).of(tag) ?? tag;
  } catch {
    // An engine without the name of the language shows its tag.
  }
  return name.charAt(0).toLocaleUpperCase(display) + name.slice(1);
}

/** A live model entry takes precedence over the catalog snapshot. */
export function installedVoices(voices: readonly VoiceEntry[], models: readonly ModelEntry[], locale: string): VoiceEntry[] {
  return voicesOf(voices.filter(voice => {
    const model = models.find(entry => entry.id === voice.model);
    return model ? model.state.kind === "installed" : voice.installed;
  }), locale);
}

const KOKORO = /^kokoro-[a-z]{2}_(.+)$/i;
const PIPER = /^piper-[a-z]{2,3}_[a-z]{2}-([^-]+)-/i;

/**
 * The name the settings show for a voice: the person's name the catalog's id carries (`kokoro-ef_dora` → «Dora»,
 * `piper-es_ES-carlfm-x_low` → «Carlfm»), never translated; the catalog's own name otherwise.
 */
export function voiceDisplayName(voice: Pick<VoiceEntry, "id" | "name">): string {
  const match = KOKORO.exec(voice.name) ?? PIPER.exec(voice.name);
  if (match === null) return voice.name;
  const name = match[1]!.replace(/_/g, " ");
  // Initials (a dataset's, `rdh`, `nst`) are said letter by letter: written in capitals.
  if (!/[aeiouy]/i.test(name)) return name.toUpperCase();
  return name.charAt(0).toUpperCase() + name.slice(1);
}
