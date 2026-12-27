// Android's adapter/VoiceAudioAdapterTest.kt: the adapter with the real controllers over the fake engine
// (testFixtures/adapter). What goes frame by frame is the engine's, in Rust: the fake engine follows its rules, and the
// engine's own tests (crates/koe-voice/src/tests/voice_engine_test.rs) check the real gate, pipeline and queue.

import { afterEach, describe, expect, test } from "vitest";
import { PcmClip } from "../../src/audio/PcmClip";
import { HELD_FLUSH_QUIET_MS } from "../../src/adapter/VoiceAudioAdapter";
import { PROCESSING_CHECK_MS } from "../../src/adapter/ProcessingPulses";
import { TRANSCRIPTION_TIMEOUT_MS } from "../../src/adapter/TranscriptionMatcher";
import { PROCESSING_SILENCE_MS, ToneSettings } from "../../src/adapter/VoiceAudioTypes";
import { VoiceController } from "../../src/fsm/VoiceController";
import { VoiceEffect } from "../../src/fsm/VoiceEffect";
import { VoiceEvent } from "../../src/fsm/VoiceEvent";
import { VoiceState } from "../../src/fsm/VoiceState";
import { AudioInputSelection, AudioRouteEffect, AudioRouteFailureMessage, AudioRouteTimer } from "../../src/route/AudioRouteEffect";
import { AudioInterruptionCause, AudioRouteEvent } from "../../src/route/AudioRouteEvent";
import { AudioFailureReason, AudioRouteState } from "../../src/route/AudioRouteState";
import { AdapterRig, ES } from "../../testFixtures/adapter/AdapterRig";
import { BARGE_IN_FRAMES } from "../../testFixtures/adapter/FakeVoiceEngine";
import { voiceAudioSettings } from "../../src/adapter/VoiceAudioTypes";

let rig = new AdapterRig();

afterEach(() => {
  rig = new AdapterRig();
});

function use(newRig: AdapterRig): AdapterRig {
  rig = newRig;
  return newRig;
}

const controller = () => rig.controller;
const execute = (effect: VoiceEffect) => rig.adapter.execute(rig.controller, effect);
const executeRoute = (effect: AudioRouteEffect) => rig.adapter.execute(rig.routeController, effect);

function expectEvent<T>(events: readonly T[], expected: T): void {
  expect(events).toContainEqual(expected);
}

/** A whole turn up to the agent: speech, transcription, sent. */
function goToWaitingForAgent(text: string = "hola"): void {
  rig.goToListening();
  rig.passGate();
  rig.speak();
  rig.drain();
  rig.recognizer.sessions.at(-1)!.answer(text);
  rig.drain();
  if (rig.state !== VoiceState.WaitingForAgent) throw new Error(`not waiting: ${rig.state.name}`);
  // The sent tone ends: only what comes next keeps the gate closed.
  rig.toneOutput.endAll();
  rig.drain();
}

describe("the whole turn (AC1)", () => {
  test("a whole turn: ready tone, speech, transcription, sent to the agent", () => {
    rig.controller.send(VoiceEvent.UserActivatedVoice);
    expect(rig.state).toBe(VoiceState.Initializing);
    rig.drain();
    // Services loaded: the recognizer is prepared in the shared language.
    expect(rig.recognizer.prepared).toEqual([ES]);
    expect(rig.adapter.hasRecognizer).toBe(true);
    expect(rig.toneOutput.kinds).toEqual(["tone.ready"]);

    // The ready tone ends in the engine: the event is posted, not sent from there.
    rig.toneOutput.end(0);
    expect(rig.state).toBe(VoiceState.Initializing);
    rig.drain();
    expect(rig.state).toBe(VoiceState.ListeningReady);
    rig.until("capture", () => rig.routeState === AudioRouteState.Capturing);
    expect(rig.adapter.isVadListening).toBe(true);

    rig.passGate();
    rig.speak(20, 60);
    // Speech start and end come from the engine: nothing reached the machine yet.
    expect(rig.state).toBe(VoiceState.ListeningReady);
    rig.drain();
    expect(rig.state).toBe(VoiceState.Transcribing);
    expect(rig.adapter.isVadListening).toBe(false);

    expect(rig.recognizer.sessions).toHaveLength(1);
    const session = rig.recognizer.sessions[0]!;
    expect(session.finished).toBe(true);
    expect(session.locale).toBe(ES);
    expect(session.phrases).toEqual([]);
    expect(session.samples).toBeGreaterThanOrEqual(20 * 512);

    session.answer("hola mundo");
    expect(rig.state).toBe(VoiceState.Transcribing);
    rig.drain();
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.agent.calls).toEqual(["send:hola mundo"]);
    expect(rig.toneOutput.kinds).toEqual(["tone.ready", "tone.sent"]);
    expectEvent(rig.voiceEvents(), VoiceEvent.SpeechStarted);
    expectEvent(rig.voiceEvents(), VoiceEvent.TranscriptionCompleted("hola mundo"));
  });

  test("a result that comes before its TranscribeAudio is kept for it", () => {
    rig.recognizer.answerOnFinish = "rápido";
    rig.goToListening();
    rig.passGate();
    rig.speak();
    rig.drain();
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.agent.calls).toEqual(["send:rápido"]);
  });

  test("cancelling with the tones off drops the phrase, and the next one is sent alone", () => {
    rig.goToListening();
    rig.passGate();
    // No ready tone sounds, so no playback makes the VAD deaf.
    rig.settings = { ...rig.settings, tones: { ...ToneSettings.Default, enabled: false } };
    rig.feed(Array.from({ length: 10 }, () => "speech" as const));
    rig.until("capturing", () => rig.state === VoiceState.Capturing);
    rig.controller.send(VoiceEvent.UserCancelled);
    rig.drain();
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.adapter.isVadListening).toBe(true);

    rig.speak();
    rig.drain();
    expect(rig.state).toBe(VoiceState.Transcribing);
    expect(rig.recognizer.sessions).toHaveLength(2);
    rig.recognizer.sessions.at(-1)!.answer("siguiente");
    rig.drain();
    expect(rig.agent.calls).toEqual(["send:siguiente"]);
  });

  test("speech cut short by our own audio listens again and reads the held reply", () => {
    rig.goToListening();
    rig.passGate();
    rig.feed(Array.from({ length: 10 }, () => "speech" as const));
    rig.until("capturing", () => rig.state === VoiceState.Capturing);
    // A reply arrives while the user speaks: held until they are quiet.
    rig.controller.send(VoiceEvent.AgentResponseReceived("Hecho."));
    expect(rig.state).toBe(VoiceState.Capturing);

    // Our own audio starts under the speech: the gate makes the VAD deaf and the utterance is dropped.
    execute(VoiceEffect.PlayToolTone);
    rig.feed(Array.from({ length: 5 }, () => "speech" as const));
    rig.drain();
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.recognizer.sessions[0]!.cancelled).toBe(true);

    // Quiet: the held reply is read, without waiting for the user to speak again.
    rig.toneOutput.endAll();
    rig.timers.advanceBy(HELD_FLUSH_QUIET_MS);
    expect(rig.engine.synthesized).toEqual(["Hecho."]);
  });

  test("an empty result is a transcription failure, described by the app, and the machine listens again", () => {
    rig.goToListening();
    rig.passGate();
    rig.speak();
    rig.drain();
    rig.recognizer.sessions[0]!.answer("   ");
    rig.drain();
    // The recognizer's own words («empty transcription») never reach the user: `describe` gives the text.
    expectEvent(rig.voiceEvents(), VoiceEvent.TranscriptionFailed("transcription_failed"));
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.toneOutput.kinds.at(-1)).toBe("tone.ready");
  });

  test("no result in 20 s is a transcription failure", () => {
    rig.goToListening();
    rig.passGate();
    rig.speak();
    rig.drain();
    expect(rig.state).toBe(VoiceState.Transcribing);
    rig.timers.advanceBy(TRANSCRIPTION_TIMEOUT_MS - 1);
    expect(rig.voiceEvents().some((e) => e.kind === "TranscriptionFailed")).toBe(false);
    rig.timers.advanceBy(1);
    expectEvent(rig.voiceEvents(), VoiceEvent.TranscriptionFailed("transcription_timeout"));
    expect(rig.state).toBe(VoiceState.ListeningReady);
    // A late answer finds nobody waiting.
    rig.recognizer.sessions[0]!.answer("tarde");
    rig.drain();
    expect(rig.agent.calls).toEqual(["error:transcription_timeout"]);
  });
});

describe("initialization", () => {
  test("without Parakeet's model voice says so and fails to start: InitializationFailed(NeedsModel)", () => {
    use(new AdapterRig({ recognizerAvailability: { kind: "NeedsModel" } }));
    rig.controller.send(VoiceEvent.UserActivatedVoice);
    rig.drain();
    expect(rig.state).toBe(VoiceState.Error);
    expectEvent(rig.voiceEvents(), VoiceEvent.InitializationFailed("no_recognizer"));
    expect(rig.listener.selections).toHaveLength(1);
    const selection = rig.listener.selections[0]!;
    expect(selection.recognizer).toBeNull();
    expect(selection.resolution).toEqual({ kind: "NoRecognizer", availability: { parakeet: { kind: "NeedsModel" } } });
    expect(rig.toneOutput.plays).toEqual([]);
    expect(rig.engine.sent("captureStart")).toEqual([]);
  });

  test("voice stopped while loading drops what was loaded", () => {
    rig.controller.send(VoiceEvent.UserActivatedVoice);
    // The load posted its result; voice stops before the voice loop runs it.
    expect(rig.voice.pending).toBe(1);
    rig.controller.send(VoiceEvent.UserDeactivatedVoice);
    rig.drain();
    expect(rig.state).toBe(VoiceState.Inactive);
    expect(rig.voiceEvents()).not.toContainEqual(VoiceEvent.ServicesReady);
    expect(rig.engine.detectors).toHaveLength(1);
    expect(rig.engine.detectors[0]!.closed).toBe(true);
    expect(rig.adapter.hasRecognizer).toBe(false);
  });
});

describe("each audio effect → its call", () => {
  test("StartVad starts the capture deaf, Pause and Resume switch the VAD, a mic muted keeps it shut", () => {
    rig.controller.send(VoiceEvent.UserActivatedVoice);
    rig.drain();
    execute(VoiceEffect.StartVad);
    expect(rig.routeState).toBe(AudioRouteState.Starting);
    expect(rig.adapter.isVadListening).toBe(false);
    rig.until("capture", () => rig.routeState === AudioRouteState.Capturing);
    expect(rig.engine.sources.map((s) => s.allowBluetooth)).toEqual([true]);

    // A second StartVad leaves the capture alone.
    execute(VoiceEffect.StartVad);
    expect(rig.engine.sources).toHaveLength(1);

    execute(VoiceEffect.ResumeVad);
    expect(rig.adapter.isVadListening).toBe(true);
    expect(rig.engine.listening).toBe(true);
    execute(VoiceEffect.PauseVad);
    expect(rig.adapter.isVadListening).toBe(false);
    expect(rig.engine.listening).toBe(false);

    rig.session = { ...rig.session, isMicMuted: true };
    execute(VoiceEffect.ResumeVad);
    expect(rig.adapter.isVadListening).toBe(false);
  });

  test("voice turned on with the mic muted opens the capture and the VAD once unmuted", () => {
    rig.session = { ...rig.session, isMicMuted: true };
    rig.controller.send(VoiceEvent.UserActivatedVoice);
    rig.drain();
    rig.toneOutput.end(rig.toneOutput.plays.length - 1);
    rig.drain();
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.routeState).toBe(AudioRouteState.Idle);

    rig.session = { ...rig.session, isMicMuted: false };
    rig.controller.toggleMute();
    rig.drain();
    rig.until("capture", () => rig.routeState === AudioRouteState.Capturing);
    expect(rig.adapter.isVadListening).toBe(true);
  });

  test("the permission preset tunes the VAD and biases the recognizer, the normal one follows the user's silence", () => {
    rig.settings = { ...rig.settings, userSilenceSec: 2.0 };
    rig.goToListening();
    expect(rig.engine.sent("pipeline").at(-1)).toMatchObject({ permission: false, userSilenceSec: 2.0 });

    execute(VoiceEffect.ConfigureVadForPermission);
    expect(rig.adapter.isPermissionMode).toBe(true);
    expect(rig.engine.sent("pipeline").at(-1)).toMatchObject({ permission: true, phrases: ["sí", "no", "siempre"] });
    rig.passGate();
    // A short «sí»: the engine confirms it with the permission preset.
    rig.speak(5, 20);
    rig.drain();
    expect(rig.recognizer.sessions[0]!.phrases).toEqual(["sí", "no", "siempre"]);
    expect(rig.recognizer.sessions[0]!.finished).toBe(true);

    execute(VoiceEffect.ConfigureVadNormal);
    expect(rig.adapter.isPermissionMode).toBe(false);
    expect(rig.engine.sent("pipeline").at(-1)).toMatchObject({ permission: false, userSilenceSec: 2.0, phrases: [] });
  });

  test("outside permission mode the recognizer is biased towards the project's vocabulary, inside it towards the answers", () => {
    rig.settings = { ...rig.settings, vocabulary: ["KoeCode", "worktree"] };
    rig.goToListening();
    expect(rig.engine.sent("pipeline").at(-1)).toMatchObject({ permission: false, phrases: ["KoeCode", "worktree"] });
    rig.passGate();
    rig.speak(5, 20);
    rig.drain();
    expect(rig.recognizer.sessions[0]!.phrases).toEqual(["KoeCode", "worktree"]);

    execute(VoiceEffect.ConfigureVadForPermission);
    expect(rig.engine.sent("pipeline").at(-1)).toMatchObject({ permission: true, phrases: ["sí", "no", "siempre"] });
    execute(VoiceEffect.ConfigureVadNormal);
    expect(rig.engine.sent("pipeline").at(-1)).toMatchObject({ permission: false, phrases: ["KoeCode", "worktree"] });
  });

  test("the engine keeps the utterances only when the user asked to", () => {
    rig.goToListening();
    expect(rig.engine.sent("pipeline").at(-1)).toMatchObject({ keepAudio: false });
    use(new AdapterRig({ settings: voiceAudioSettings(ES, { keepAudio: true }) }));
    rig.goToListening();
    expect(rig.engine.sent("pipeline").at(-1)).toMatchObject({ keepAudio: true });
  });

  test("the vocabulary's boosted names go with it, and none in permission mode", () => {
    rig.settings = { ...rig.settings, vocabulary: ["KoeCode", "worktree"], boostedVocabulary: ["KoeCode"] };
    rig.goToListening();
    expect(rig.engine.sent("pipeline").at(-1)).toMatchObject({ phrases: ["KoeCode", "worktree"], boosted: ["KoeCode"] });
    execute(VoiceEffect.ConfigureVadForPermission);
    expect(rig.engine.sent("pipeline").at(-1)).toMatchObject({ permission: true, boosted: [] });
  });

  test("TranscribeAudio with nothing streamed transcribes the clip whole", () => {
    rig.controller.send(VoiceEvent.UserActivatedVoice);
    rig.drain();
    execute(VoiceEffect.TranscribeAudio(new PcmClip([16_384, -16_384, 0])));
    expect(rig.recognizer.sessions).toHaveLength(1);
    const session = rig.recognizer.sessions[0]!;
    expect(session.written()).toEqual([16_384, -16_384, 0]);
    expect(session.finished).toBe(true);
    session.answer("vale");
    rig.drain();
    expectEvent(rig.voiceEvents(), VoiceEvent.TranscriptionCompleted("vale"));
  });

  test("TranscribeAudio before any recognizer is ready fails", () => {
    execute(VoiceEffect.TranscribeAudio(new PcmClip([16_384])));
    rig.controller.send(VoiceEvent.UserActivatedVoice);
    rig.drain();
    expectEvent(rig.voiceEvents(), VoiceEvent.TranscriptionFailed("recognizer_failed"));
  });

  test("speech effects queue the text, the permission and compacting texts come from the agent side", () => {
    execute(VoiceEffect.SpeakResponse("Hecho."));
    execute(VoiceEffect.SpeakPermissionPrompt("Bash", false));
    execute(VoiceEffect.SpeakCompactingMessage);
    rig.ttsOutput.endAll();
    expect(rig.engine.synthesized).toEqual(["Hecho.", "¿Permites Bash?", "Compactando la sesión."]);
    expect(rig.agent.calls).toEqual(["prompt:Bash:false", "compacting"]);
    expect(rig.ttsOutput.kinds.every((k) => k === "tts")).toBe(true);
    expect(rig.engine.sent("speak").map((c) => [c.locale, c.speed])).toEqual([
      [ES, 1],
      [ES, 1],
      [ES, 1],
    ]);
  });

  test("the agent's reply is read without its markdown, tags without brackets", () => {
    execute(VoiceEffect.SpeakResponse("## Hecho\n**Listo**: mira `<Button>` en [main.kt](src/main.kt)."));
    rig.ttsOutput.endAll();
    // The engine strips the tags' brackets and splits the sentences (the crate's engine test of the same reply).
    expect(rig.engine.synthesized).toEqual(["Hecho\nListo: mira <Button> en main.kt."]);
    // Our own phrases are read as they are.
    execute(VoiceEffect.SpeakPermissionPrompt("Bash", false));
    expect(rig.engine.synthesized.at(-1)).toBe("¿Permites Bash?");
  });

  test("TTS start and end become TtsStartedSpeaking and TtsFinishedSpeaking", () => {
    goToWaitingForAgent();
    controller().send(VoiceEvent.AgentResponseReceived("Ya está."));
    expect(rig.engine.synthesized).toEqual(["Ya está."]);
    rig.ttsOutput.start(0);
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    rig.drain();
    expect(rig.state).toBe(VoiceState.Speaking);
    rig.ttsOutput.end(0);
    rig.drain();
    expectEvent(rig.voiceEvents(), VoiceEvent.TtsFinishedSpeaking);
    // Its end plays the ready tone; when it ends, listening again.
    expect(rig.toneOutput.kinds.at(-1)).toBe("tone.ready");
    rig.toneOutput.end(rig.toneOutput.plays.length - 1);
    rig.drain();
    expect(rig.state).toBe(VoiceState.ListeningReady);
  });

  test("speech that did not sound whole ends as TtsCut", () => {
    execute(VoiceEffect.SpeakResponse("Uno."));
    rig.ttsOutput.start(0);
    rig.ttsOutput.end(0, false);
    rig.drain();
    expectEvent(rig.voiceEvents(), VoiceEvent.TtsCut);

    // The next one starts anew.
    execute(VoiceEffect.SpeakResponse("Dos."));
    rig.ttsOutput.end(1);
    rig.drain();
    expectEvent(rig.voiceEvents(), VoiceEvent.TtsFinishedSpeaking);
  });

  test("a synthesis failure before any sound is TtsFailed", () => {
    goToWaitingForAgent();
    rig.engine.failOn = "Falla.";
    controller().send(VoiceEvent.AgentResponseReceived("Falla."));
    rig.drain();
    expectEvent(rig.voiceEvents(), VoiceEvent.TtsFailed("speak skipped: boom: Falla."));
  });

  test("with the speaker muted nothing is synthesized and the machine hears a skip", () => {
    rig.session = { ...rig.session, isSpeakerMuted: true };
    execute(VoiceEffect.SpeakResponse("Hola"));
    rig.drain();
    expect(rig.engine.synthesized).toEqual([]);
    expectEvent(rig.voiceEvents(), VoiceEvent.TtsFailed("speak skipped: speaker muted"));
  });

  test("StopTts stops synthesis and output at once and reports no end of its own", () => {
    execute(VoiceEffect.SpeakResponse("Uno. Dos."));
    rig.ttsOutput.start(0);
    rig.drain();
    execute(VoiceEffect.StopTts);
    expect(rig.engine.cancels).toBe(1);
    expect(rig.ttsOutput.stops).toBe(1);
    rig.drain();
    expectEvent(rig.voiceEvents(), VoiceEvent.TtsStartedSpeaking);
    expect(rig.voiceEvents().some((e) => e.kind === "TtsFinishedSpeaking" || e.kind === "TtsFailed")).toBe(false);
    expect(rig.adapter.tts.isBusy).toBe(false);
  });

  test("a TTS start overtaken by a skip does not reach the machine", () => {
    execute(VoiceEffect.SpeakResponse("Uno. Dos."));
    rig.ttsOutput.start(0); // Its TtsStartedSpeaking is posted, not yet run…
    execute(VoiceEffect.StopTts); // …when the user skips.
    rig.drain();
    expect(rig.voiceEvents().some((e) => e.kind === "TtsStartedSpeaking")).toBe(false);
    expect(rig.adapter.tts.isBusy).toBe(false);
  });

  test("tones play on the tone output with the user's settings", () => {
    execute(VoiceEffect.PlaySentTone);
    execute(VoiceEffect.PlayToolTone);
    execute(VoiceEffect.PlayProcessingTone);
    execute(VoiceEffect.PlayErrorTone);
    expect(rig.toneOutput.kinds).toEqual(["tone.sent", "tone.tool", "tone.processing"]);
    expect(rig.engine.sent("tone").every((c) => c.settings === rig.settings.tones)).toBe(true);

    // Speaker muted: only «ready» and «sent» still sound.
    rig.session = { ...rig.session, isSpeakerMuted: true };
    execute(VoiceEffect.PlayToolTone);
    execute(VoiceEffect.PlaySentTone);
    expect(rig.toneOutput.kinds.at(-1)).toBe("tone.sent");
    expect(rig.toneOutput.plays).toHaveLength(4);
  });

  test("with tones off the ready tone completes at once", () => {
    rig.settings = { ...rig.settings, tones: { ...ToneSettings.Default, enabled: false } };
    rig.controller.send(VoiceEvent.UserActivatedVoice);
    rig.drain();
    expect(rig.toneOutput.plays).toEqual([]);
    expect(rig.state).toBe(VoiceState.ListeningReady);
  });

  test("processing pulses sound after 10 s of silence and stop when asked", () => {
    execute(VoiceEffect.StartProcessingFeedback);
    rig.timers.advanceBy(PROCESSING_SILENCE_MS - PROCESSING_CHECK_MS);
    expect(rig.toneOutput.plays).toEqual([]);
    rig.timers.advanceBy(PROCESSING_CHECK_MS);
    expect(rig.toneOutput.kinds).toEqual(["tone.processing"]);

    // A sound resets the silence.
    rig.timers.advanceBy(6_000);
    execute(VoiceEffect.MarkProcessingStarted);
    rig.timers.advanceBy(6_000);
    expect(rig.toneOutput.plays).toHaveLength(1);

    execute(VoiceEffect.StopProcessingFeedback);
    rig.timers.advanceBy(60_000);
    expect(rig.toneOutput.plays).toHaveLength(1);
  });

  test("held replies are read after 2 s of quiet listening", () => {
    rig.goToListening();
    controller().send(VoiceEvent.AgentResponseReceived("Te lo guardo."));
    expect(rig.controller.context.value.heldResponses).toEqual(["Te lo guardo."]);
    rig.timers.advanceBy(HELD_FLUSH_QUIET_MS - 1);
    expect(rig.engine.synthesized).toEqual([]);
    rig.timers.advanceBy(1);
    expect(rig.engine.synthesized).toEqual(["Te lo guardo."]);
  });

  test("StopAllServices stops capture and speech and frees the VAD and the recognizer", () => {
    rig.goToListening();
    execute(VoiceEffect.SpeakResponse("Algo"));
    controller().send(VoiceEvent.UserDeactivatedVoice);
    expect(rig.routeState).toBe(AudioRouteState.Idle);
    expect(rig.routes.deactivations).toBe(1);
    expect(rig.adapter.isVadListening).toBe(false);
    expect(rig.adapter.tts.isBusy).toBe(false);
    rig.until("detector closed", () => rig.engine.detectors[0]!.closed);
    rig.drain();
    expect(rig.engine.sources[0]!.ended).toBe(true);
    // The teardown unblocks the source, in case its read is stuck.
    expect(rig.engine.sources[0]!.stops).toBe(1);
    expect(rig.recognizer.releases).toBe(1);
    expect(rig.adapter.hasRecognizer).toBe(false);
    expectEvent(rig.routeEvents(), AudioRouteEvent.TeardownCompleted);
  });

  test("voice stopped while the recognizer loads frees what the load took", () => {
    rig.recognizer.holdPrepare = true;
    controller().send(VoiceEvent.UserActivatedVoice);
    rig.drain();
    expect(rig.state).toBe(VoiceState.Initializing);
    controller().send(VoiceEvent.UserDeactivatedVoice);
    rig.engine.finishPrepare();
    rig.drain();
    expect(rig.engine.detectors[0]!.closed).toBe(true);
    expect(rig.recognizer.releases).toBe(1);
    expect(rig.adapter.hasRecognizer).toBe(false);
    expect(rig.voiceEvents().some((e) => e.kind === "ServicesReady")).toBe(false);
  });

  test("PauseAllServices stops the capture but keeps the models", () => {
    rig.goToListening();
    execute(VoiceEffect.PauseAllServices);
    expect(rig.routeState).toBe(AudioRouteState.Idle);
    rig.until("capture ended", () => rig.engine.sources[0]!.ended);
    expect(rig.engine.detectors[0]!.closed).toBe(false);
    expect(rig.recognizer.releases).toBe(0);
    expect(rig.adapter.hasRecognizer).toBe(true);
  });
});

describe("agent effects → AgentEffects", () => {
  test("agent effects go to AgentEffects with their controller", () => {
    execute(VoiceEffect.SendToAgent("hola"));
    execute(VoiceEffect.KeepDictation("luego"));
    execute(VoiceEffect.SendPermissionResponse(true, true, "r1"));
    execute(VoiceEffect.ProcessPermissionTranscription("sí"));
    execute(VoiceEffect.CancelAgentOperation);
    execute(VoiceEffect.NotifyLiveActivity("listening", null));
    execute(VoiceEffect.ShowError("mal"));
    execute(VoiceEffect.MarkMessageSent);
    expect(rig.agent.calls).toEqual([
      "send:hola",
      "keep:luego",
      "permission:true:true:r1",
      "processPermission:sí",
      "cancel",
      "live:listening:null",
      "error:mal",
    ]);
    expect(rig.agent.controllers.every((c) => c === controller())).toBe(true);
  });

  test("a controller that is not the active one only gets its phrase sent", () => {
    const other = new VoiceController(rig.clock);
    other.isEnabled = true;
    rig.adapter.attach(other);
    rig.adapter.execute(other, VoiceEffect.PlaySentTone);
    rig.adapter.execute(other, VoiceEffect.SpeakResponse("no"));
    rig.adapter.execute(other, VoiceEffect.StartVad);
    rig.adapter.execute(other, VoiceEffect.SendToAgent("rescatada"));
    rig.adapter.execute(other, VoiceEffect.KeepDictation("guardada"));
    expect(rig.toneOutput.plays).toEqual([]);
    expect(rig.engine.synthesized).toEqual([]);
    expect(rig.routeState).toBe(AudioRouteState.Idle);
    expect(rig.agent.calls).toEqual(["send:rescatada", "keep:guardada"]);
    expect(rig.agent.controllers.every((c) => c === other)).toBe(true);
  });
});

describe("playback gate and stale ready tone (leak 1)", () => {
  test("the VAD hears nothing while the TTS sounds nor until its end drains", () => {
    goToWaitingForAgent();
    controller().send(VoiceEvent.AgentResponseReceived("Respuesta larga."));
    rig.ttsOutput.start(0);
    rig.drain();
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.engine.gatePaused).toBe(true);

    // Even with the VAD open by mistake, the reply sounding is never heard.
    execute(VoiceEffect.ResumeVad);
    rig.speak();
    rig.drain();
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.recognizer.sessions).toHaveLength(1);

    rig.ttsOutput.end(0);
    rig.drain();
    rig.toneOutput.end(rig.toneOutput.plays.length - 1);
    rig.drain();
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.adapter.isVadListening).toBe(true);

    // Listening, but the end of the ready tone is still draining: deaf.
    rig.speak();
    rig.drain();
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.recognizer.sessions).toHaveLength(1);

    // Drained: the user is heard again.
    rig.passGate();
    rig.speak();
    rig.drain();
    expect(rig.state).toBe(VoiceState.Transcribing);
    expect(rig.recognizer.sessions).toHaveLength(2);
  });

  test("a ready tone that ends with speech under way is stale and dropped", () => {
    controller().send(VoiceEvent.UserActivatedVoice);
    rig.drain();
    expect(rig.toneOutput.kinds).toEqual(["tone.ready"]);
    // A reply arrives during the tone.
    rig.adapter.tts.speak("Una respuesta.");
    rig.toneOutput.end(0);
    rig.drain();
    expect(rig.voiceEvents()).not.toContainEqual(VoiceEvent.ReadyToneCompleted);
    expect(rig.state).toBe(VoiceState.Initializing);
  });
});

describe("route effects and callbacks", () => {
  test("route notifications become voice events, posted", () => {
    rig.goToListening();
    executeRoute(AudioRouteEffect.NotifyInterrupted);
    executeRoute(AudioRouteEffect.NotifyRecovered);
    executeRoute(AudioRouteEffect.NotifyRecoveryFailed(AudioRouteFailureMessage.MicInUseByOtherApp));
    expect(rig.voiceEvents()).not.toContainEqual(VoiceEvent.AudioInterrupted);
    rig.drain();
    const events = rig.voiceEvents();
    expectEvent(events, VoiceEvent.AudioInterrupted);
    expectEvent(events, VoiceEvent.AudioRecovered);
    expectEvent(events, VoiceEvent.AudioRecoveryFailed("micInUseByOtherApp"));
  });

  test("route effects reach the platform", () => {
    executeRoute(AudioRouteEffect.SetPreferredInput(AudioInputSelection.Port("car")));
    executeRoute(AudioRouteEffect.SetPreferredInput(AudioInputSelection.None));
    executeRoute(AudioRouteEffect.DeactivateSession);
    executeRoute(AudioRouteEffect.PlayReadyTone);
    rig.toneOutput.end(0);
    rig.drain();
    expect(rig.routes.preferred).toEqual([AudioInputSelection.Port("car"), AudioInputSelection.None]);
    expect(rig.routes.deactivations).toBe(1);
    // The route's ready tone tells the voice machine nothing.
    expect(rig.toneOutput.kinds).toEqual(["tone.ready"]);
    expect(rig.voiceEvents()).toEqual([]);
    rig.routes.bluetoothIds = new Set(["buds"]);
    expect(rig.adapter.bluetoothInputIds(rig.routeController)).toEqual(new Set(["buds"]));
  });

  test("platform route events are posted to the route machine", () => {
    rig.goToListening();
    rig.adapter.postRouteEvent(AudioRouteEvent.InterruptionBegan(AudioInterruptionCause.Call));
    expect(rig.routeState).toBe(AudioRouteState.Capturing);
    rig.drain();
    expect(rig.routeState.kind).toBe("Suspended");
  });

  test("a stop while the capture takes the route gives the route back", () => {
    rig.controller.send(VoiceEvent.UserActivatedVoice);
    rig.drain();
    rig.engine.holdBegin = true;
    execute(VoiceEffect.StartVad);

    // The stop deactivates the session while the engine is still taking the route.
    rig.routeController.send(AudioRouteEvent.StopRequested);
    expect(rig.routes.holdsRoute).toBe(false);
    rig.engine.releaseBegin(); // The capture run is over.

    rig.until("route given back", () => rig.routeState === AudioRouteState.Idle && !rig.routes.holdsRoute);
  });

  test("a mic held by another app fails the start with micHeld", () => {
    rig.engine.failNextStart = { micHeld: true };
    controller().send(VoiceEvent.UserActivatedVoice);
    rig.drain();
    rig.toneOutput.end(0);
    rig.drain();
    rig.until("start failed", () => rig.routeState.kind === "Failed");
    expect(rig.routeState).toBe(AudioRouteState.Failed(AudioFailureReason.MicHeldByOtherApp));
    expectEvent(rig.routeEvents(), AudioRouteEvent.StartFailed(true));
    expectEvent(rig.voiceEvents(), VoiceEvent.AudioInterrupted);
  });

  test("no microphone when the user turns voice on (Linux without an input) stops voice with the engine's reason, without retrying", () => {
    rig.engine.failNextStart = { micHeld: false, code: "no_device" };
    controller().send(VoiceEvent.UserActivatedVoice);
    rig.drain();
    rig.toneOutput.end(0);
    rig.drain();
    rig.until("voice stopped", () => controller().state.value === VoiceState.Error);
    expectEvent(rig.routeEvents(), AudioRouteEvent.StartFailed(false));
    // The rig describes a failure by its code.
    expectEvent(rig.voiceEvents(), VoiceEvent.AudioRecoveryFailed("capture_refused"));
    expect(rig.engine.sent("captureStart")).toHaveLength(1);
  });

  test("a microphone another app holds when the user turns voice on is said, and voice waits for it without retrying", () => {
    rig.engine.failNextStart = { micHeld: true };
    controller().send(VoiceEvent.UserActivatedVoice);
    rig.drain();
    rig.toneOutput.end(0);
    rig.drain();
    rig.until("start failed", () => rig.routeState.kind === "Failed");
    expect(rig.routeState).toBe(AudioRouteState.Failed(AudioFailureReason.MicHeldByOtherApp));
    expect(rig.agent.calls).toContain("error:capture_refused");
    expect(controller().state.value).not.toBe(VoiceState.Error);
    expect(rig.engine.sent("captureStart")).toHaveLength(1);
  });

  test("a read error after the start is InputDeviceDied, a dead audio server MediaServicesReset", () => {
    rig.goToListening();
    rig.engine.fail(false);
    rig.until("device died", () => rig.routeEvents().includes(AudioRouteEvent.InputDeviceDied));

    use(new AdapterRig());
    rig.goToListening();
    rig.engine.fail(true);
    rig.until("media reset", () => rig.routeEvents().includes(AudioRouteEvent.MediaServicesReset));
  });
});

describe("route timers (AC1)", () => {
  test("the watchdog restarts a capture with no reads for more than 5 s, through the retry timer", () => {
    rig.goToListening();
    // Reads keep it alive.
    rig.timers.advanceBy(4_000);
    rig.feed(["quiet"]);
    rig.drain();
    rig.timers.advanceBy(4_000);
    rig.feed(["quiet"]);
    rig.drain();
    rig.timers.advanceBy(2_000);
    expect(rig.routeState).toBe(AudioRouteState.Capturing);

    // Then nothing: at the next check (15 s) it is 7 s stale.
    rig.timers.advanceBy(5_000);
    expectEvent(rig.routeEvents(), AudioRouteEvent.WatchdogTapStale);
    expect(rig.routeState).toBe(AudioRouteState.Restarting);
    rig.until("teardown", () => rig.routeEvents().includes(AudioRouteEvent.TeardownCompleted));
    expectEvent(rig.voiceEvents(), VoiceEvent.AudioInterrupted);

    // The first retry comes 0.5 s after the teardown.
    expect(rig.engine.sources).toHaveLength(1);
    rig.timers.advanceBy(500);
    expectEvent(rig.routeEvents(), AudioRouteEvent.RetryTimerFired);
    rig.until("restart", () => rig.routeState === AudioRouteState.Capturing);
    expect(rig.engine.sources).toHaveLength(2);
    rig.drain();
    expectEvent(rig.voiceEvents(), VoiceEvent.AudioRecovered);
  });

  test("absolute silence with the permission revoked is a terminal failure", () => {
    rig.goToListening();
    rig.routes.micPermission = false;
    for (let i = 0; i < 16; i++) {
      rig.timers.advanceBy(1_000);
      if (rig.routeState === AudioRouteState.Capturing) {
        rig.feed(["zeros"]);
        rig.drain();
      }
    }
    expect(rig.routeState).toBe(AudioRouteState.Failed(AudioFailureReason.PermissionRevoked));
    rig.drain();
    expectEvent(rig.voiceEvents(), VoiceEvent.AudioRecoveryFailed("micPermissionRevoked"));
  });

  test("absolute silence with the permission is only signalled, until the mic hears again", () => {
    rig.goToListening();
    for (let i = 0; i < 16; i++) {
      rig.timers.advanceBy(1_000);
      rig.feed(["zeros"]);
      rig.drain();
    }
    expect(rig.routeState).toBe(AudioRouteState.Capturing);
    expect(rig.listener.silence).toEqual([true]);
    rig.feed(["quiet"]);
    rig.drain();
    expect(rig.listener.silence).toEqual([true, false]);
  });

  test("losing the Bluetooth route settles 2.5 s and a handover restarts the capture", () => {
    rig.goToListening();
    rig.adapter.postRouteEvent(AudioRouteEvent.RouteDeviceLost(new Set(["buds"]), new Set()));
    rig.drain();
    expect(rig.routeState).toBe(AudioRouteState.SettlingRouteLoss);
    expect(rig.routes.preferred).toEqual([AudioInputSelection.None]);
    expectEvent(rig.voiceEvents(), VoiceEvent.AudioInterrupted);

    // The car appears meanwhile: the outcome is read when the timer fires, not when it was armed.
    rig.routes.bluetoothIds = new Set(["car"]);
    rig.timers.advanceBy(2_499);
    expect(rig.routeState).toBe(AudioRouteState.SettlingRouteLoss);
    rig.timers.advanceBy(1);
    expectEvent(
      rig.routeEvents(),
      AudioRouteEvent.SettleTimerFired({ remainingBluetooth: true, hasTakeover: true, stopVoicePreferred: true }),
    );
    expect(rig.routeState).toBe(AudioRouteState.Restarting);
    rig.until("teardown", () => rig.routeEvents().includes(AudioRouteEvent.TeardownCompleted));
    rig.timers.advanceBy(500);
    rig.until("restart", () => rig.routeState === AudioRouteState.Capturing);
    rig.drain();
    expectEvent(rig.voiceEvents(), VoiceEvent.AudioRecovered);
    expect(rig.state).toBe(VoiceState.ListeningReady);
  });

  test("losing the headphones with no handover stops voice", () => {
    rig.goToListening();
    rig.adapter.postRouteEvent(AudioRouteEvent.RouteDeviceLost(new Set(["buds"]), new Set()));
    rig.drain();
    rig.timers.advanceBy(2_500);
    expectEvent(
      rig.routeEvents(),
      AudioRouteEvent.SettleTimerFired({ remainingBluetooth: false, hasTakeover: false, stopVoicePreferred: true }),
    );
    expect(rig.routeState).toBe(AudioRouteState.Idle);
    rig.drain();
    expect(rig.listener.headphonesLost).toBe(1);
    expect(rig.state).toBe(VoiceState.Inactive);
  });

  test("the handoff check reads whether an idle Bluetooth input is available when it fires", () => {
    rig.goToListening();
    rig.routes.bluetoothIds = new Set(["buds"]);
    rig.routes.onBluetooth = false;
    rig.adapter.onTimerFired(rig.routeController, AudioRouteTimer.BtHandoffCheck);
    expectEvent(rig.routeEvents(), AudioRouteEvent.BtHandoffCheckFired(true));
    expect(rig.routes.preferred).toEqual([AudioInputSelection.FirstAvailableBluetooth]);
    expect(rig.routeState).toBe(AudioRouteState.Restarting);
  });
});

describe("barge-in: talking over Koe", () => {
  const KOE = "Te explico los pasos del plan, uno a uno.";
  const speech = (frames: number) => Array<"speech">(frames).fill("speech");
  const quiet = (frames: number) => Array<"quiet">(frames).fill("quiet");

  /** Koe reads its reply, with the VAD paused; the sent tone's gate has drained. */
  function koeSpeaks(): void {
    goToWaitingForAgent();
    controller().send(VoiceEvent.AgentResponseReceived(KOE));
    rig.ttsOutput.start(0);
    rig.drain();
    expect(rig.state).toBe(VoiceState.Speaking);
    rig.passGate();
  }

  /** The user talks over Koe and stops talking: its words are being transcribed, Koe held. */
  function userTalksOver(): void {
    rig.feed([...speech(BARGE_IN_FRAMES + 5), ...quiet(60)]);
    rig.drain();
    expect(rig.state).toBe(VoiceState.Transcribing);
    expect(rig.ttsOutput.pauses).toBe(1);
    expectEvent(rig.voiceEvents(), VoiceEvent.UserBargedIn);
  }

  test("the pipeline allows it by default, and not with the speaker muted or the setting off", () => {
    koeSpeaks();
    expect(rig.engine.commands.filter((c) => c.cmd === "pipeline").at(-1)).toMatchObject({ listening: false, bargeIn: true });
    // Not while a permission prompt is read: an echo must never answer it.
    execute(VoiceEffect.ConfigureVadForPermission);
    expect(rig.engine.commands.filter((c) => c.cmd === "pipeline").at(-1)).toMatchObject({ permission: true, bargeIn: false });

    use(new AdapterRig({ settings: voiceAudioSettings(ES, { bargeIn: false }) }));
    koeSpeaks();
    expect(rig.engine.commands.filter((c) => c.cmd === "pipeline").at(-1)).toMatchObject({ bargeIn: false });
  });

  test("Koe's echo transcribed as a filler lets Koe go on, and nothing is sent", () => {
    koeSpeaks();
    userTalksOver();
    rig.recognizer.sessions.at(-1)!.answer("Yeah.");
    rig.drain();
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.ttsOutput.resumes).toBe(1);
    expect(rig.ttsOutput.stops).toBe(0);
    expect(rig.agent.calls).toEqual(["send:hola"]);
    expectEvent(rig.voiceEvents(), VoiceEvent.TranscriptionCompleted("Yeah.", "echo"));
    // Koe's end is a normal one.
    rig.ttsOutput.end(0);
    rig.drain();
    expectEvent(rig.voiceEvents(), VoiceEvent.TtsFinishedSpeaking);
  });

  test("the user's own words stop Koe and are sent", () => {
    koeSpeaks();
    userTalksOver();
    rig.recognizer.sessions.at(-1)!.answer("Cambia el plan a tres fases");
    rig.drain();
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.ttsOutput.stops).toBe(1);
    expect(rig.ttsOutput.resumes).toBe(0);
    expect(rig.agent.calls).toEqual(["send:hola", "send:Cambia el plan a tres fases"]);
  });

  test("asking Koe to be quiet stops it, and nothing is sent", () => {
    koeSpeaks();
    userTalksOver();
    rig.recognizer.sessions.at(-1)!.answer("Para.");
    rig.drain();
    expect(rig.ttsOutput.stops).toBe(1);
    expect(rig.agent.calls).toEqual(["send:hola"]);
    expect(rig.state).toBe(VoiceState.ListeningReady);
  });

  test("cancelling while talking over Koe, with the tones off, drops the words, and the next phrase is sent alone", () => {
    koeSpeaks();
    rig.settings = { ...rig.settings, tones: { ...ToneSettings.Default, enabled: false } };
    rig.feed(speech(BARGE_IN_FRAMES + 5));
    rig.drain();
    expect(rig.state).toBe(VoiceState.Capturing);
    rig.controller.send(VoiceEvent.UserCancelled);
    rig.drain();
    expect(rig.state).toBe(VoiceState.ListeningReady);
    rig.passGate();

    rig.speak();
    rig.drain();
    expect(rig.state).toBe(VoiceState.Transcribing);
    rig.recognizer.sessions.at(-1)!.answer("siguiente");
    rig.drain();
    expect(rig.agent.calls).toEqual(["send:hola", "send:siguiente"]);
  });

  test("short runs of what the echo canceller leaves never reach the machine", () => {
    koeSpeaks();
    for (let i = 0; i < 5; i++) rig.feed([...speech(BARGE_IN_FRAMES - 1), ...quiet(3)]);
    rig.drain();
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.ttsOutput.pauses).toBe(0);
  });

  test("until the echo canceller is ready Koe's voice closes the gate, as without barge-in", () => {
    rig.engine.echoReady = false;
    koeSpeaks();
    rig.feed([...speech(BARGE_IN_FRAMES * 2), ...quiet(60)]);
    rig.drain();
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.voiceEvents()).not.toContainEqual(VoiceEvent.UserBargedIn);
  });
});
