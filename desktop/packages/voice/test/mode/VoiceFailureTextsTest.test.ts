/*
 * The desktop's own checks of the failures' texts (no Kotlin original): every failure of the voice services, of the
 * audio route, of the capture and of a model's download has its own text in Spanish and in English, in the interface's
 * language, and an unknown code the generic one.
 */
import { createTexts } from "@koe/texts";
import { describe, expect, it } from "vitest";
import {
  AUDIO_FAILURE_KEYS,
  AudioRouteFailureMessage,
  CAPTURE_FAILURE_KEYS,
  captureFailureKey,
  MODEL_FAILURE_KEYS,
  modelFailureKey,
  ROUTE_FAILURE_KEYS,
  VOICE_FAILURE_UNKNOWN,
  VoiceAudioFailure,
  voiceFailureKey,
  VoicePhrases,
} from "../../src/index";

const es = createTexts("es");
const en = createTexts("en");

describe("VoiceFailureTexts", () => {
  it("every failure of the adapter, the route and the capture has its own text, in both languages", () => {
    const keys = [...Object.values(AUDIO_FAILURE_KEYS), ...Object.values(ROUTE_FAILURE_KEYS), ...Object.values(CAPTURE_FAILURE_KEYS), VOICE_FAILURE_UNKNOWN];
    for (const key of keys) {
      expect(es.has(key), `${key} (es)`).toBe(true);
      expect(en.has(key), `${key} (en)`).toBe(true);
    }
    // Each code its own text.
    expect(new Set(keys.map((key) => en.t(key))).size).toBe(keys.length);
    expect(new Set(keys.map((key) => es.t(key))).size).toBe(keys.length);
  });

  it("each code of the adapter's failures and of the route's is mapped", () => {
    expect(voiceFailureKey(VoiceAudioFailure.NoRecognizer(null))).toBe("voice_no_recognizer");
    expect(voiceFailureKey(VoiceAudioFailure.RecognizerFailed("x"))).toBe("voice_init_failed");
    expect(voiceFailureKey(VoiceAudioFailure.VadFailed("x"))).toBe("voice_vad_failed");
    expect(voiceFailureKey(VoiceAudioFailure.TranscriptionTimeout)).toBe("voice_transcription_timeout");
    expect(voiceFailureKey(VoiceAudioFailure.TranscriptionFailed("x"))).toBe("could_not_transcribe");
    for (const message of Object.values(AudioRouteFailureMessage)) {
      expect(voiceFailureKey(VoiceAudioFailure.Route(message))).toBe(ROUTE_FAILURE_KEYS[message]);
    }
  });

  it("the capture's reasons (the crate's codes) each have theirs", () => {
    expect(["no_device", "permission_denied", "busy", "device_lost", "server_lost", "failed"].map(captureFailureKey)).toEqual([
      "voice_capture_no_device",
      "voice_capture_permission_denied",
      "voice_capture_busy",
      "voice_capture_device_lost",
      "voice_capture_server_lost",
      "voice_capture_failed",
    ]);
  });

  it("a capture the user started and the microphone refused says the engine's reason: none on Linux, busy", () => {
    expect(voiceFailureKey(VoiceAudioFailure.CaptureRefused("no_device"))).toBe("voice_capture_no_device");
    expect(voiceFailureKey(VoiceAudioFailure.CaptureRefused("busy"))).toBe("voice_capture_busy");
    expect(voiceFailureKey(VoiceAudioFailure.CaptureRefused("something_new"))).toBe(VOICE_FAILURE_UNKNOWN);
    expect(es.t(voiceFailureKey(VoiceAudioFailure.CaptureRefused("no_device")))).toBe("No se encuentra ningún micrófono. Conecta uno para usar el modo voz.");
    expect(en.t(voiceFailureKey(VoiceAudioFailure.CaptureRefused("busy")))).toBe("The microphone is busy: another app is using it.");
  });

  it("an unknown code shows the generic text", () => {
    expect(voiceFailureKey({ code: "something_new" })).toBe(VOICE_FAILURE_UNKNOWN);
    expect(captureFailureKey("toString")).toBe(VOICE_FAILURE_UNKNOWN);
    expect(es.t(VOICE_FAILURE_UNKNOWN)).toBe("El modo voz ha tenido un problema.");
  });

  it("a model's download failures name the model, in both languages", () => {
    for (const key of Object.values(MODEL_FAILURE_KEYS)) {
      expect(es.t(key, "X")).toContain("X");
      expect(en.t(key, "X")).toContain("X");
    }
    expect(modelFailureKey("disk_full")).toBe("voice_model_failed_disk_full");
    expect(modelFailureKey("other")).toBe("voice_model_failed_network");
  });

  it("the failures are described in the interface's language, whatever the voice's", () => {
    const phrases = new VoicePhrases({ voiceLocale: () => "en-US", interfaceLanguage: () => "es" });
    expect(phrases.describe(VoiceAudioFailure.VadFailed("x"))).toBe("No se pudo cargar el detector de voz");
    expect(phrases.describe({ code: "brand_new" } as unknown as VoiceAudioFailure)).toBe("El modo voz ha tenido un problema.");
  });
});
