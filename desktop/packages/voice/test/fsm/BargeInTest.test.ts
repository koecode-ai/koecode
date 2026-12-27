/*
 * Barge-in, the desktop's own (no Kotlin or Swift original yet): the user talks over Koe, Koe holds, and the words
 * transcribed say whether it goes on or stops.
 */
import { beforeEach, describe, expect, it } from "vitest";
import { VoiceEffect, VoiceEvent, VoiceState } from "../../src/index";
import { bargeInIntent } from "../../src/text/BargeInIntent";
import { speechEnded, VoiceFsmRig } from "../../testFixtures/index";

const { PauseTts, PauseVad, PlayReadyTone, PlaySentTone, ResumeTts, SendToAgent, StartProcessingFeedback, StopTts } = VoiceEffect;
const { TranscriptionCompleted, TranscriptionFailed, TtsFinishedSpeaking, UserBargedIn, UserCancelled } = VoiceEvent;

const KOE = "Te explico los pasos del plan, uno a uno.";

describe("barge-in", () => {
  let rig: VoiceFsmRig;

  /** Koe reads its reply; the user talks over it and stops talking. */
  function bargeInTranscribing(): void {
    rig.goToSpeaking(KOE);
    rig.clearEffects();
    expect(rig.send(UserBargedIn)).toBe(true);
    expect(rig.state).toBe(VoiceState.Capturing);
    expect(rig.effects).toEqual([PauseTts]);
    expect(rig.context.isBargeIn).toBe(true);
    rig.send(speechEnded());
    expect(rig.state).toBe(VoiceState.Transcribing);
    rig.clearEffects();
  }

  beforeEach(() => {
    rig = new VoiceFsmRig();
  });

  it("Koe's echo or a filler lets Koe go on from where it was held", () => {
    bargeInTranscribing();
    rig.send(TranscriptionCompleted("Yeah.", "echo"));
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.effects).toEqual([ResumeTts]);
    expect(rig.context.isBargeIn).toBe(false);
    // And its end is a normal one.
    rig.clearEffects();
    rig.send(TtsFinishedSpeaking);
    expect(rig.effects).not.toContainEqual(StopTts);
  });

  it("a failed transcription lets Koe go on too", () => {
    bargeInTranscribing();
    rig.send(TranscriptionFailed("nothing heard"));
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.effects).toEqual([ResumeTts]);
  });

  it("a barge-in dropped before its end lets Koe go on too", () => {
    rig.goToSpeaking(KOE);
    rig.send(UserBargedIn);
    rig.clearEffects();
    rig.send(VoiceEvent.SpeechDiscarded);
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.effects).toEqual([ResumeTts]);
    expect(rig.context.isBargeIn).toBe(false);
  });

  it("the user's next message stops Koe and is sent", () => {
    bargeInTranscribing();
    rig.send(TranscriptionCompleted("Cambia el plan a tres fases", "message"));
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.effects).toEqual([StopTts, PlaySentTone, SendToAgent("Cambia el plan a tres fases"), StartProcessingFeedback]);
    expect(rig.context.isBargeIn).toBe(false);
  });

  it("asking Koe to be quiet stops it as a skip, and nothing is sent", () => {
    bargeInTranscribing();
    rig.send(TranscriptionCompleted("Para.", "stop"));
    expect(rig.effects).toContainEqual(StopTts);
    expect(rig.effects.some((effect) => effect.kind === "SendToAgent")).toBe(false);
    expect(rig.context.isBargeIn).toBe(false);
    // As a skip from speaking would: back to listening after the tone.
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.effects).toEqual([StopTts, PlayReadyTone]);
  });

  it("a message said over a reply, with a permission not heard yet, is kept and the prompt read", () => {
    bargeInTranscribing();
    rig.send(VoiceEvent.AgentRequestedPermission("Bash", null, true));
    rig.clearEffects();
    rig.send(TranscriptionCompleted("Cambia el plan a tres fases", "message"));
    expect(rig.effects).toEqual([
      StopTts,
      VoiceEffect.KeepDictation("Cambia el plan a tres fases"),
      PauseVad,
      VoiceEffect.ConfigureVadForPermission,
      VoiceEffect.SpeakPermissionPrompt("Bash", true),
    ]);
  });

  it("a prompt held by Koe's echo goes on and is heard at its end, not read twice", () => {
    rig.goToListeningReady();
    rig.send(VoiceEvent.AgentRequestedPermission("Bash", null, true));
    rig.send(UserBargedIn);
    rig.send(speechEnded());
    rig.send(TranscriptionCompleted("Bash.", "echo"));
    expect(rig.context.permissionPrompt).toBe("reading");
    rig.clearEffects();
    rig.send(TtsFinishedSpeaking);
    expect(rig.effects).toEqual([PlayReadyTone]);
    expect(rig.context.permissionPrompt).toBe("heard");
  });

  it("words said over a prompt do not answer it: it is read again whole", () => {
    rig.goToListeningReady();
    rig.send(VoiceEvent.AgentRequestedPermission("Bash", null, true));
    rig.send(UserBargedIn);
    rig.send(speechEnded());
    rig.clearEffects();
    rig.send(TranscriptionCompleted("sí", "message"));
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.effects).toEqual([
      StopTts,
      VoiceEffect.KeepDictation("sí"),
      PauseVad,
      VoiceEffect.ConfigureVadForPermission,
      VoiceEffect.SpeakPermissionPrompt("Bash", true),
    ]);
  });

  it("leaving the barge-in any other way stops Koe once", () => {
    rig.goToSpeaking(KOE);
    rig.send(UserBargedIn);
    rig.clearEffects();
    rig.send(UserCancelled);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.effects).toEqual([StopTts, PauseVad, PlayReadyTone]);
    expect(rig.context.isBargeIn).toBe(false);
  });

  it("outside a barge-in a transcription is sent as always, whatever it says", () => {
    rig.goToTranscribing();
    rig.clearEffects();
    rig.send(TranscriptionCompleted("Vale."));
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.effects).toContainEqual(SendToAgent("Vale."));
    expect(rig.effects).not.toContainEqual(StopTts);
  });
});

describe("bargeInIntent", () => {
  it("takes the echo canceller's leftovers and a listener's fillers for echo", () => {
    for (const text of ["Yeah.", "Okay.", "Thank you.", "Sí.", "vale", "Mm-hmm.", "", "  "]) {
      expect(bargeInIntent(text, KOE), text).toBe("echo");
    }
  });

  it("takes a few of Koe's own words, in its order, for echo", () => {
    expect(bargeInIntent("los pasos del plan", KOE)).toBe("echo");
    expect(bargeInIntent("Uno a uno.", KOE)).toBe("echo");
    // Out of its order, or more than a few, they are the user's.
    expect(bargeInIntent("plan del pasos", KOE)).toBe("message");
    expect(bargeInIntent("te explico los pasos del plan", KOE)).toBe("message");
  });

  it("takes a word asking Koe to be quiet for stop", () => {
    for (const text of ["Para.", "Stop!", "Cállate.", "Espera", "Wait.", "No."]) {
      expect(bargeInIntent(text, KOE), text).toBe("stop");
    }
  });

  it("takes anything else for the user's message", () => {
    expect(bargeInIntent("Cambia el plan a tres fases", KOE)).toBe("message");
    expect(bargeInIntent("Para el servidor de desarrollo", KOE)).toBe("message");
    expect(bargeInIntent("Okay, haz el commit", null)).toBe("message");
  });
});
