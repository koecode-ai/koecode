/*
 * The voice settings of this computer, as the voice feature's store keeps them and voice reads them: Android's
 * AppSettingsTest, its voice cases. The store is the app's (`store/voice.json`), over files in memory; a second open of
 * the same files is the app started again.
 */
import { FeatureStores, MemoryFiles } from "@koe/shell";
import { describe, expect, it } from "vitest";
import {
  defaultVoiceLocale,
  readVoicePreferences,
  StateValue,
  VOICE_BEHAVIOR_DEFAULTS,
  VoiceBehaviorStore,
  VoicePreferences,
  VoiceSettingKeys,
  VoiceSettingsReader,
  VoiceSettingsStore,
} from "../../src/index";
import { BARGE_IN_AVAILABLE } from "../../src/settings/VoicePreferences";
import { MemoryStore } from "../mode/fixtures";

/** The voice settings over `files`, as the app opens them at start. */
async function open(files: MemoryFiles): Promise<{ stores: FeatureStores; settings: VoiceSettingsStore }> {
  const stores = await FeatureStores.open(files, ["voice"]);
  return { stores, settings: new VoiceSettingsStore(stores.store("voice")) };
}

describe("AppSettings, the voice settings", () => {

  it("an empty profile has the iPhone's defaults, and the system's language", async () => {
    const { settings } = await open(new MemoryFiles());
    const voice = settings.preferences.value;
    expect(voice).toEqual(VoicePreferences.Default);
    expect(voice.languageTag).toBeNull();
    expect(voice.voiceId).toBeNull();
    expect(voice.koeVoiceId).toBeNull();
    expect(voice.speed).toBe(1.0);
    expect(voice.tones).toEqual({ enabled: true, feedbackVolume: 0.8, toolVolume: 0.7, processingVolume: 0.7 });
    expect(voice.silenceSec).toBe(1.5);
    expect(voice.stopOnHeadphonesLost).toBe(true);
    expect(voice.bargeIn).toBe(false);
    // Nothing is kept unless the user asks.
    expect(voice.keepAudio).toBe(false);
    // The language is the system's: Spanish for a Spanish system, English for any other.
    expect(VoicePreferences.locale(voice, defaultVoiceLocale("es-ES"))).toBe("es-ES");
    expect(defaultVoiceLocale("es")).toBe("es-ES");
    expect(defaultVoiceLocale("es_MX.UTF-8")).toBe("es-ES");
    expect(defaultVoiceLocale("de-DE")).toBe("en-US");
    expect(defaultVoiceLocale("en")).toBe("en-US");
    expect(defaultVoiceLocale(null)).toBe("en-US");
  });

  it("a speed stored is kept, whatever the default", async () => {
    const files = new MemoryFiles();
    const first = await open(files);
    first.settings.setVoiceSpeed(1.0);
    await first.stores.flush();
    expect((await open(files)).settings.preferences.value.speed).toBe(1.0);
  });

  it("every voice setting is kept between launches", async () => {
    const files = new MemoryFiles();
    const first = await open(files);
    first.settings.setVoiceLanguage("es-ES");
    first.settings.setVoiceId("piper-es_ES-carlfm-x_low");
    first.settings.setKoeVoiceId("kokoro-ef_dora");
    first.settings.setVoiceSpeed(1.4);
    first.settings.setTonesEnabled(false);
    first.settings.setToneVolume("feedback", 0.25);
    first.settings.setToneVolume("tool", 0.5);
    first.settings.setToneVolume("processing", 0.1);
    first.settings.setSilence(2.2);
    first.settings.setStopOnHeadphonesLost(false);
    first.settings.setBargeIn(false);
    first.settings.setKeepAudio(true);
    await first.stores.flush();

    const voice = (await open(files)).settings.preferences.value;
    expect(voice).toEqual({
      languageTag: "es-ES",
      voiceId: "piper-es_ES-carlfm-x_low",
      koeVoiceId: "kokoro-ef_dora",
      speed: 1.4,
      tones: { enabled: false, feedbackVolume: 0.25, toolVolume: 0.5, processingVolume: 0.1 },
      silenceSec: 2.2,
      stopOnHeadphonesLost: false,
      bargeIn: false,
      keepAudio: true,
    });
    expect(VoicePreferences.locale(voice, "en-US")).toBe("es-ES");
    // In the app's data, under the voice feature's own file.
    expect(files.json("store/voice.json")).toMatchObject({ voice_language: "es-ES", voice_speed: 1.4 });
  });

  it("every value read is clamped to its range", async () => {
    const { settings } = await open(new MemoryFiles());
    settings.setVoiceSpeed(5);
    settings.setSilence(0.1);
    settings.setToneVolume("feedback", 1.7);
    settings.setToneVolume("tool", -1);
    const high = settings.preferences.value;
    expect(high.speed).toBe(2.0);
    expect(high.silenceSec).toBe(0.5);
    expect(high.tones.feedbackVolume).toBe(1);
    expect(high.tones.toolVolume).toBe(0);
    settings.setVoiceSpeed(0.1);
    settings.setSilence(9.0);
    const low = settings.preferences.value;
    expect(low.speed).toBe(0.5);
    expect(low.silenceSec).toBe(3.0);
  });

  it("a value unreadable, of another type or unknown is its default", () => {
    const store = new MemoryStore({
      [VoiceSettingKeys.language]: "not a language!",
      [VoiceSettingKeys.voiceId]: 42,
      [VoiceSettingKeys.koeVoiceId]: "  ",
      [VoiceSettingKeys.speed]: "fast",
      [VoiceSettingKeys.tonesEnabled]: "yes",
      [VoiceSettingKeys.feedbackVolume]: null,
      [VoiceSettingKeys.toolVolume]: [0.2],
      [VoiceSettingKeys.processingVolume]: Number.NaN,
      [VoiceSettingKeys.silenceSec]: { seconds: 2 },
      [VoiceSettingKeys.stopOnHeadphonesLost]: 0,
      [VoiceSettingKeys.bargeIn]: "off",
    });
    expect(readVoicePreferences(store)).toEqual(VoicePreferences.Default);
  });

  it("talking over Koe stays off while the desktop does not offer it, even when an earlier version stored it on", () => {
    expect(BARGE_IN_AVAILABLE).toBe(false);
    const store = new MemoryStore({ [VoiceSettingKeys.bargeIn]: true });
    expect(readVoicePreferences(store).bargeIn).toBe(false);
    const reader = new VoiceSettingsReader(new StateValue(readVoicePreferences(store)), () => "es-ES");
    expect(reader.current().bargeIn).toBe(false);
  });

  it("a damaged file of the voice settings is an empty profile", async () => {
    const files = new MemoryFiles({ "store/voice.json": "{ not json" });
    expect((await open(files)).settings.preferences.value).toEqual(VoicePreferences.Default);
  });

  it("keeps both voices per language, including the choices from before the upgrade", async () => {
    const files = new MemoryFiles({ "store/voice.json": JSON.stringify({
      voice_language: "es-ES", voice_id: "kokoro-em_alex", voice_koe_id: "kokoro-ef_dora",
    }) });
    const { settings, stores } = await open(files);
    settings.setVoiceLanguage("en-US");
    expect(settings.preferences.value).toEqual(VoicePreferences.of({ languageTag: "en-US" }));
    settings.setVoiceId("heart");
    settings.setVoiceLanguage("es-ES");
    await stores.flush();
    const again = (await open(files)).settings;
    expect(again.preferences.value).toMatchObject({ voiceId: "kokoro-em_alex", koeVoiceId: "kokoro-ef_dora" });
    again.setVoiceLanguage(null);
    expect(again.preferences.value).toMatchObject({ voiceId: "heart", koeVoiceId: null });
  });

  it("voice reads every change without restarting", async () => {
    const { settings } = await open(new MemoryFiles());
    const reader = new VoiceSettingsReader(settings.preferences, () => "en-US");
    const before = reader.current();
    expect(before.locale).toBe("en-US");
    expect(before.recognizer).toBe("parakeet");
    expect(before.permissionPhrases).toContain("yes");
    // The same object while nothing changes: read at every frame or sentence, it costs nothing.
    expect(reader.current()).toBe(before);

    settings.setVoiceLanguage("es-ES");
    settings.setVoiceSpeed(1.5);
    settings.setSilence(2.0);
    settings.setTonesEnabled(false);
    settings.setStopOnHeadphonesLost(false);
    settings.setBargeIn(false);
    const after = reader.current();
    expect(after.locale).toBe("es-ES");
    expect(after.speech.locale).toBe("es-ES");
    expect(after.speech.speed).toBe(1.5);
    expect(after.userSilenceSec).toBe(2.0);
    expect(after.tones.enabled).toBe(false);
    expect(after.stopVoiceOnHeadphonesLost).toBe(false);
    expect(after.bargeIn).toBe(false);
    expect(after.permissionPhrases).toContain("sí");
    expect(reader.locale()).toBe("es-ES");
  });

  it("a change that leaves every value as it was keeps the same settings, and the system's language is read each time", async () => {
    const { settings } = await open(new MemoryFiles());
    let system = "en-US";
    const reader = new VoiceSettingsReader(settings.preferences, () => system);
    const before = settings.preferences.value;
    settings.setVoiceSpeed(1.0);
    expect(settings.preferences.value).toBe(before);
    system = "es-ES";
    expect(reader.current().locale).toBe("es-ES");
  });

  it("Koe speaks with Koe's voice once one is chosen, every other session with the general one", async () => {
    const { settings } = await open(new MemoryFiles());
    const reader = new VoiceSettingsReader(settings.preferences, () => "es-ES");
    settings.setVoiceId("kokoro-em_alex");
    // «The same as the general one» by default.
    expect(reader.current({ koe: true }).speech.voiceId).toBe("kokoro-em_alex");
    settings.setKoeVoiceId("kokoro-ef_dora");
    expect(reader.current({ koe: true }).speech.voiceId).toBe("kokoro-ef_dora");
    expect(reader.current().speech.voiceId).toBe("kokoro-em_alex");
    expect(reader.current({ koe: false }).speech.voiceId).toBe("kokoro-em_alex");
    // Everything else is the same for both.
    expect({ ...reader.current({ koe: true }), speech: null }).toEqual({ ...reader.current(), speech: null });
  });

  it("Koe's voice goes back to the general one when cleared, and is independent of other languages", async () => {
    const { settings } = await open(new MemoryFiles());
    settings.setKoeVoiceId("kokoro-ef_dora");
    settings.setKoeVoiceId(null);
    expect(settings.preferences.value.koeVoiceId).toBeNull();
    settings.setKoeVoiceId("kokoro-ef_dora");
    settings.setVoiceLanguage("es-ES");
    expect(settings.preferences.value.koeVoiceId).toBeNull();
  });

  it("voice mode's behaviour and Koe's voice are kept between launches", async () => {
    const files = new MemoryFiles();
    const first = await open(files);
    const behavior = new VoiceBehaviorStore(first.stores.store("voice"));
    behavior.update({ autoActivateVoice: true, voiceHandoff: false, autoReadLastMessage: false, showLiveTranscript: false });
    first.settings.setKoeVoiceId("kokoro-ef_dora");
    await first.stores.flush();

    const again = await open(files);
    expect(new VoiceBehaviorStore(again.stores.store("voice")).value).toEqual({
      autoActivateVoice: true,
      voiceHandoff: false,
      autoReadLastMessage: false,
      showLiveTranscript: false,
    });
    expect(again.settings.preferences.value.koeVoiceId).toBe("kokoro-ef_dora");
  });

  it("voice mode's behaviour is read at each use, with no restart", async () => {
    const { stores } = await open(new MemoryFiles());
    const behavior = new VoiceBehaviorStore(stores.store("voice"));
    expect(behavior.value).toEqual(VOICE_BEHAVIOR_DEFAULTS);
    behavior.update({ voiceHandoff: false, autoReadLastMessage: false, showLiveTranscript: false });
    expect(behavior.state.value).toEqual({ ...VOICE_BEHAVIOR_DEFAULTS, voiceHandoff: false, autoReadLastMessage: false, showLiveTranscript: false });
  });
});
