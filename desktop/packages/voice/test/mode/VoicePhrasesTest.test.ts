/*
 * Android's `voice/VoicePhrasesTest.kt` (an instrumented test there, a unit test here): the spoken phrases follow the
 * voice's language, whatever the interface's, in every language of the voice (the catalog's area `spoken`), and the
 * failures follow the interface's.
 */
import type { Language } from "@koe/texts";
import { describe, expect, it } from "vitest";
import { AudioRouteFailureMessage, VoiceAudioFailure, VoicePhrases } from "../../src/index";
import { SpokenText } from "../../src/texts";

describe("VoicePhrasesTest", () => {
  let locale = "es-ES";
  let ui: Language = "en";
  const phrases = new VoicePhrases({ voiceLocale: () => locale, interfaceLanguage: () => ui });

  it("permission prompts speak the voice's language", () => {
    locale = "es-ES";
    ui = "en";
    expect(phrases.permissionPrompt("Edit", true)).toBe("Necesito permiso para editar. Di: permitir, cancelar, o siempre.");
    expect(phrases.permissionPrompt("mcp__x", false)).toBe("Necesito permiso para mcp__x. Di: permitir o cancelar.");
    expect(phrases.permissionNotUnderstood(false)).toBe("No entendí. Di: permitir o cancelar.");
    expect(phrases.compacting()).toBe("Compactando sesión.");

    locale = "en-US";
    ui = "es";
    expect(phrases.permissionPrompt("Bash", true)).toBe("I need permission to run. Say: allow, cancel, or always.");
    expect(phrases.permissionNotUnderstood(true)).toBe("I didn't understand. Say: allow, cancel, or always.");
    expect(phrases.testResponse("hola")).toBe("You said: hola");
    expect(phrases.permissionMessage("Read", "a.txt", false)).toBe("I need permission to read a.txt. Say: allow or cancel.");
  });

  it("every language of the voice speaks its own", () => {
    locale = "fr-FR";
    expect(phrases.compacting()).toBe("Compactage de la session.");
    expect(phrases.testPhrase()).toBe("Bonjour, ceci est un test de voix en français.");
    locale = "ja_JP";
    expect(phrases.testPhrase()).toBe(SpokenText.testPhrase("ja"));
  });

  it("a language the voice does not have says the catalog's fallback", () => {
    locale = "xx";
    expect(phrases.compacting()).toBe("Compacting session.");
    expect(phrases.testPhrase()).toBe("1, 2, 3, 4, 5, 6, 7, 8, 9, 10.");
  });

  it("the question is read with its options numbered", () => {
    expect(phrases.question("¿Cuál?", ["A", "B"])).toBe("¿Cuál?\n\n1. A.\n\n2. B.");
  });

  it("failures are shown in the interface's language", () => {
    locale = "en-US";
    ui = "es";
    expect(phrases.describe(VoiceAudioFailure.TranscriptionTimeout)).toBe("La transcripción no respondió a tiempo");
    // The recognizer's own words never show: «empty transcription» becomes the localized text.
    expect(phrases.describe(VoiceAudioFailure.TranscriptionFailed("empty transcription"))).toBe("No se pudo transcribir. Intenta de nuevo.");
    expect(phrases.describe(VoiceAudioFailure.Route(AudioRouteFailureMessage.MicInUseByOtherApp))).toBe("Otra app está usando el micrófono");
    ui = "en";
    expect(phrases.describe(VoiceAudioFailure.Route(AudioRouteFailureMessage.MicInUseByOtherApp))).toBe("Another app is using the microphone");
  });

  // Every spoken phrase is in both languages, and the voice test's phrases follow the voice too.
  it("the voice test's phrases follow the voice's language", () => {
    ui = "en";
    locale = "es";
    expect(phrases.speakNow()).toBe("Habla ahora");
    expect(phrases.testResponse("hola")).toBe("Has dicho: hola");
    expect(phrases.testPhrase()).toBe("Hola, esta es una prueba de voz en español.");
    locale = "en-GB";
    expect(phrases.testPhrase()).toBe("Hello, this is a voice test in English.");
  });
});
