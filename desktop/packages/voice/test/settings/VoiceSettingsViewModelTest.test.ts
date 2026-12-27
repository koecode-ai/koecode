/*
 * Settings › Conversation's model: the choices stored, the languages and voices of the catalog, «Probar» with the
 * general voice and with Koe's, and the models' download. Android's VoiceSettingsViewModelTest, without its system
 * recognizer (the desktop has only Parakeet), plus the desktop's own cases.
 */
import { settle } from "@koe/testing";
import { describe, expect, it } from "vitest";
import {
  EngineVoiceSpeech,
  type EngineCommand,
  type EngineEvent,
  languageName,
  PARAKEET_LANGUAGES,
  SPEECH_TEST_FIRST_MESSAGE,
  type VoiceEngineConnection,
  voiceDisplayName,
  voiceLanguages,
  VoicePhrases,
  VoicePreferences,
  VoiceSettingsState,
  voicesOf,
} from "../../src/index";
import { ALL_INSTALLED, ALEX, CARLFM, CATALOG_VOICES, DORA, FakeCatalog, HEART, KOKORO, LJSPEECH, PARAKEET, PIPER_ES, settingsRig } from "./settingsRig";

const ids = (voices: readonly { id: string }[]) => voices.map((voice) => voice.id);

describe("VoiceSettingsViewModel", () => {
  it("the language is the system's until one is chosen, and each has its own voice and Koe's", async () => {
    const r = settingsRig({ system: "en-US" });
    await settle();
    expect(r.viewModel.state.value.locale).toBe("en-US");
    r.viewModel.setVoice(HEART.id);
    r.viewModel.setKoeVoice(LJSPEECH.id);
    r.viewModel.setLanguage("es-ES");
    expect(r.store.preferences.value.languageTag).toBe("es-ES");
    expect(r.store.preferences.value.voiceId).toBeNull();
    expect(r.store.preferences.value.koeVoiceId).toBeNull();
    expect(r.viewModel.state.value.locale).toBe("es-ES");
  });

  it("the languages are those with a voice, and the voices of the language come best first", async () => {
    const r = settingsRig();
    r.viewModel.setLanguage("es-ES");
    await settle();
    const state = r.viewModel.state.value;
    expect(VoiceSettingsState.languages(state)).toEqual(["es-ES", "en-US"]);
    // By quality, then by name: the crate's TtsVoice.ordered (every voice is local).
    expect(ids(VoiceSettingsState.voices(state))).toEqual([DORA.id, ALEX.id, CARLFM.id]);
    // None chosen: the first local voice of the language.
    expect(VoiceSettingsState.voice(state)?.id).toBe(CARLFM.id);
    r.viewModel.setVoice(CARLFM.id);
    expect(VoiceSettingsState.voice(r.viewModel.state.value)?.id).toBe(CARLFM.id);
    r.viewModel.setVoice(null);
    expect(r.store.preferences.value.voiceId).toBeNull();
  });

  it("a language with no voice in the catalog is not offered, even when it is the current one", async () => {
    const r = settingsRig();
    r.store.setVoiceLanguage("de-DE");
    await settle();
    const state = r.viewModel.state.value;
    expect(VoiceSettingsState.languages(state)).not.toContain("de-DE");
    expect(VoiceSettingsState.voices(state)).toEqual([]);
    expect(VoiceSettingsState.voice(state)).toBeNull();
  });

  it("every choice is stored", () => {
    const r = settingsRig();
    r.viewModel.setSpeed(1.3);
    r.viewModel.setTonesEnabled(false);
    r.viewModel.setVolume("tool", 0.4);
    r.viewModel.setSilence(2.5);
    r.viewModel.setStopOnHeadphonesLost(false);
    r.viewModel.setKoeVoice(DORA.id);
    expect(r.store.preferences.value).toEqual(
      VoicePreferences.of({
        koeVoiceId: DORA.id,
        speed: 1.3,
        tones: { enabled: false, feedbackVolume: 0.8, toolVolume: 0.4, processingVolume: 0.7 },
        silenceSec: 2.5,
        stopOnHeadphonesLost: false,
      }),
    );
    expect(r.viewModel.state.value.preferences).toBe(r.store.preferences.value);
  });

  it("«Probar» says the test phrase with the voice and speed chosen, and a second tap stops it", async () => {
    const r = settingsRig();
    r.viewModel.setLanguage("es-ES");
    r.viewModel.setVoice(ALEX.id);
    r.viewModel.setSpeed(1.5);
    r.viewModel.test();
    expect(r.viewModel.state.value.speaking).toBe("voice");
    expect(r.speech.said).toEqual([["test es-ES", { locale: "es-ES", voiceId: ALEX.id, speed: 1.5 }]]);
    r.viewModel.test();
    await settle();
    expect(r.viewModel.state.value.speaking).toBeNull();
    expect(r.speech.stops).toBe(1);

    r.viewModel.test();
    r.speech.finish();
    await settle();
    expect(r.viewModel.state.value.speaking).toBeNull();
    expect(r.speech.said).toHaveLength(2);
  });

  it("the models' download, cancel and delete go to the catalog, and their progress is shown", async () => {
    const catalog = new FakeCatalog();
    const r = settingsRig({ catalog });
    await settle();
    expect(VoiceSettingsState.parakeet(r.viewModel.state.value)?.state.kind).toBe("absent");
    expect(VoiceSettingsState.voiceModels(r.viewModel.state.value).map((model) => model.id)).toEqual([KOKORO, "piper-en_US-ljspeech-medium", PIPER_ES]);

    r.viewModel.download(PARAKEET);
    catalog.set(PARAKEET, { kind: "downloading", bytes: 10, totalBytes: 100 });
    await settle();
    expect(VoiceSettingsState.parakeet(r.viewModel.state.value)?.state).toEqual({ kind: "downloading", bytes: 10, totalBytes: 100 });
    r.viewModel.cancel(PARAKEET);

    catalog.set(PARAKEET, { kind: "installed" });
    r.models!.modelChanged(PARAKEET, { kind: "installed" });
    expect(VoiceSettingsState.parakeet(r.viewModel.state.value)?.state.kind).toBe("installed");

    r.viewModel.remove(PARAKEET);
    await settle();
    expect(catalog.calls.filter((call) => !call.startsWith("voices"))).toEqual([`download ${PARAKEET}`, `cancel ${PARAKEET}`, `delete ${PARAKEET}`]);
    expect(VoiceSettingsState.parakeet(r.viewModel.state.value)?.downloadBytes).toBe(670_000_000);
  });

  it("the voices still loading show none yet", async () => {
    const catalog = new FakeCatalog({ hold: true });
    const r = settingsRig({ catalog, system: "en-US" });
    await settle();
    expect(r.viewModel.state.value.allVoices).toBeNull();
    catalog.release();
    await settle();
    expect(ids(VoiceSettingsState.voices(r.viewModel.state.value))).toEqual([HEART.id, LJSPEECH.id]);
  });
});

describe("VoiceSettingsViewModel, the desktop's own", () => {
  it("Koe's voice is «the same as the general one» until one is chosen, and its «Probar» speaks with it", async () => {
    const r = settingsRig({ system: "es-ES", catalog: new FakeCatalog({ entries: ALL_INSTALLED }) });
    await settle();
    expect(VoiceSettingsState.koeVoice(r.viewModel.state.value)).toBeNull();
    r.viewModel.setVoice(ALEX.id);

    r.viewModel.test("koe");
    expect(r.viewModel.state.value.speaking).toBe("koe");
    expect(r.speech.said.at(-1)).toEqual(["test es-ES", { locale: "es-ES", voiceId: ALEX.id, speed: 1 }]);
    r.speech.finish();
    await settle();

    r.viewModel.setKoeVoice(DORA.id);
    expect(VoiceSettingsState.koeVoice(r.viewModel.state.value)?.id).toBe(DORA.id);
    r.viewModel.test("koe");
    expect(r.speech.said.at(-1)?.[1].voiceId).toBe(DORA.id);
    r.speech.finish();
    await settle();
    r.viewModel.test("voice");
    expect(r.speech.said.at(-1)?.[1].voiceId).toBe(ALEX.id);
    r.viewModel.setKoeVoice(null);
    expect(r.store.preferences.value.koeVoiceId).toBeNull();
  });

  it("falls back to the general selection only while Koe's model is missing", async () => {
    const r = settingsRig({ system: "es-ES" });
    await settle();
    r.viewModel.setKoeVoice(ALEX.id);
    r.viewModel.setVoice(CARLFM.id);
    r.viewModel.test("koe");
    expect(r.speech.said.at(-1)?.[1].voiceId).toBe(CARLFM.id);
    r.speech.finish();
    await settle();
    r.models!.modelChanged(KOKORO, { kind: "installed" });
    r.viewModel.test("koe");
    expect(r.speech.said.at(-1)?.[1].voiceId).toBe(ALEX.id);
    r.speech.finish();
  });

  it("with voice mode on, «Probar» says nothing", async () => {
    const r = settingsRig();
    r.voiceModeOn.set(true);
    expect(r.viewModel.state.value.voiceModeOn).toBe(true);
    r.viewModel.test();
    r.viewModel.test("koe");
    expect(r.speech.said).toEqual([]);
    r.voiceModeOn.set(false);
    r.viewModel.test();
    expect(r.speech.said).toHaveLength(1);
  });

  it("closing the section stops a test that speaks, and its model hears nothing more", async () => {
    const r = settingsRig();
    r.viewModel.test();
    r.viewModel.close();
    await settle();
    expect(r.speech.stops).toBe(1);
    expect(r.viewModel.state.value.speaking).toBeNull();
    r.viewModel.setSpeed(1.7);
    expect(r.viewModel.state.value.preferences.speed).toBe(1);
  });

  it("«Probar la voz» opens the voice test when the app gives one", () => {
    const r = settingsRig();
    expect(r.viewModel.canOpenVoiceTest).toBe(true);
    r.viewModel.openVoiceTest();
    expect(r.opened).toEqual(["voice test"]);
  });

  it("outside the app there is no catalog: no voices, no models, and the settings still work", async () => {
    const r = settingsRig({ catalog: null });
    await settle();
    expect(r.viewModel.state.value.allVoices).toEqual([]);
    expect(r.viewModel.state.value.models).toEqual([]);
    r.viewModel.setSpeed(0.8);
    expect(r.store.preferences.value.speed).toBe(0.8);
  });
});

describe("the catalog's voices and languages", () => {
  it("a region without voices of its own gets the language's; a language alone gets them all", () => {
    expect(ids(voicesOf(CATALOG_VOICES, "es-MX"))).toEqual([DORA.id, ALEX.id, CARLFM.id]);
    expect(ids(voicesOf(CATALOG_VOICES, "en"))).toEqual([HEART.id, LJSPEECH.id]);
    expect(ids(voicesOf([...CATALOG_VOICES, { ...DORA, id: "mx", name: "mx", locale: "es-MX", quality: 200 }], "es-MX"))).toEqual(["mx"]);
    expect(voicesOf(CATALOG_VOICES, "ja-JP")).toEqual([]);
  });

  it("only languages Parakeet transcribes are offered", () => {
    const japanese = { ...DORA, id: "ja", name: "ja", locale: "ja-JP" };
    expect(PARAKEET_LANGUAGES.has("ja")).toBe(false);
    expect(voiceLanguages([...CATALOG_VOICES, japanese])).toEqual(["es-ES", "en-US"]);
  });

  it("«Probar» says the catalog's phrase in the voice's language", () => {
    const testPhrase = (locale: string) => new VoicePhrases({ voiceLocale: () => locale, interfaceLanguage: () => "en" }).testPhrase();
    expect(testPhrase("fr-FR")).toBe("Bonjour, ceci est un test de voix en français.");
    expect(testPhrase("pt-BR")).toMatch(/português/);
    expect(testPhrase("sv-SE")).toMatch(/svenska/);
    expect(testPhrase("es-ES")).toBe("Hola, esta es una prueba de voz en español.");
    expect(testPhrase("en-GB")).toBe("Hello, this is a voice test in English.");
  });

  it("each voice shows the person's name its id carries, and each language its own name", () => {
    expect(CATALOG_VOICES.map(voiceDisplayName)).toEqual(["Dora", "Alex", "Heart", "Ljspeech", "Carlfm"]);
    expect(voiceDisplayName({ id: "x", name: "María" })).toBe("María");
    // A dataset's initials, in capitals (3123efb9).
    expect(voiceDisplayName({ id: "piper-nl_BE-rdh-medium", name: "piper-nl_BE-rdh-medium" })).toBe("RDH");
    expect(voiceDisplayName({ id: "piper-sv_SE-nst-medium", name: "piper-sv_SE-nst-medium" })).toBe("NST");
    expect(voiceDisplayName({ id: "piper-en_GB-cori-medium", name: "piper-en_GB-cori-medium" })).toBe("Cori");
    // The engine's own words (ICU's), with a capital letter: «Español de España», «American English»…
    expect(languageName("es-ES", "es")).toMatch(/^Español/);
    expect(languageName("en-US", "en")).toMatch(/English/);
    expect(languageName("en-US", "es")).toMatch(/^I/);
  });
});

/** The engine as «Probar» and voice mode share it: the commands sent, and the events it gives. */
class SharedEngine implements VoiceEngineConnection {
  readonly commands: EngineCommand[] = [];
  send(command: EngineCommand): void {
    this.commands.push(command);
  }
  subscribe(): void {}
}

describe("EngineVoiceSpeech", () => {
  it("says the phrase as one more message of the engine's TTS, ends with its ttsFinished, and stops at once", async () => {
    const engine = new SharedEngine();
    const speech = new EngineVoiceSpeech(engine);
    let ended = false;
    void speech.say("Hola", { locale: "es-ES", voiceId: DORA.id, speed: 1.2 }).then(() => {
      ended = true;
    });
    const message = SPEECH_TEST_FIRST_MESSAGE + 1;
    expect(engine.commands).toEqual([{ cmd: "speak", message, text: "Hola", locale: "es-ES", voice: DORA.id, speed: 1.2 }]);
    expect(speech.handle({ event: "ttsStarted", message })).toBe(true);
    // Voice mode's own messages are not the test's.
    expect(speech.handle({ event: "ttsFinished", message: 3, outcome: "Completed", error: null, idle: true })).toBe(false);
    expect(speech.handle({ event: "toneEnded", token: 1 } as EngineEvent)).toBe(false);
    await settle();
    expect(ended).toBe(false);
    speech.handle({ event: "ttsFinished", message, outcome: "Completed", error: null, idle: true });
    await settle();
    expect(ended).toBe(true);

    let stopped = false;
    void speech.say("Otra", { locale: "es-ES", voiceId: null, speed: 1 }).then(() => {
      stopped = true;
    });
    speech.stop();
    await settle();
    expect(stopped).toBe(true);
    expect(engine.commands.at(-1)).toEqual({ cmd: "stopTts" });
    // Nothing to stop: nothing is sent.
    speech.stop();
    expect(engine.commands.filter((command) => command.cmd === "stopTts")).toHaveLength(1);
  });
});
