/*
 * Android's `voice/VoiceStateLabelsTest.kt`: the names of the voice's states in the status bar's indicator. Here the
 * name is a text key, and each key has its text in both languages.
 */
import { createTexts } from "@koe/texts";
import { describe, expect, it } from "vitest";
import { VoiceState, voiceStateLabelKey } from "../../src/index";

describe("VoiceStateLabelsTest", () => {
  it("each state has its name, and the mute is said apart", () => {
    expect(voiceStateLabelKey(VoiceState.ListeningReady)).toBe("voice_phase_listening");
    expect(voiceStateLabelKey(VoiceState.ListeningReady, true)).toBe("voice_mic_muted");
    expect(voiceStateLabelKey(VoiceState.Capturing, true)).toBe("voice_phase_listening");
    expect(voiceStateLabelKey(VoiceState.WaitingForAgent)).toBe("voice_phase_thinking");
    expect(voiceStateLabelKey(VoiceState.Speaking)).toBe("voice_phase_speaking");
    expect(voiceStateLabelKey(VoiceState.AwaitingPermission)).toBe("voice_phase_permission");
    // Only listening is shared, by ready and capturing.
    expect(new Set(VoiceState.entries.map((state) => voiceStateLabelKey(state))).size).toBe(VoiceState.entries.length - 1);
  });

  it("every name is in Spanish and in English", () => {
    const keys = [...VoiceState.entries.map((state) => voiceStateLabelKey(state)), voiceStateLabelKey(VoiceState.ListeningReady, true)];
    for (const language of ["es", "en"] as const) {
      const texts = createTexts(language);
      for (const key of keys) expect(texts.has(key), `${key} (${language})`).toBe(true);
    }
    expect(createTexts("es").t("voice_mic_muted")).toBe("Micrófono silenciado");
    expect(createTexts("es").t("voice_phase_thinking")).toBe("Pensando");
  });
});
