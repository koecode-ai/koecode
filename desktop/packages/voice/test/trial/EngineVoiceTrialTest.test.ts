/*
 * The voice test over the voice engine: the commands it sends (its own numbers), the events it claims so voice mode's
 * adapter never sees them, one phrase heard through a capture run of its own, and what it frees when it goes.
 */
import { settle } from "@koe/testing";
import { describe, expect, it } from "vitest";
import {
  voiceAudioSettings,
  type EngineCommand,
  type EngineEvent,
  EngineVoiceTrial,
  MicUnavailableError,
  type RecognitionResult,
  type VoiceEngineConnection,
  VOICE_TRIAL_FIRST_ID,
  VOICE_TRIAL_ROUTES_KEY,
  VOICE_TRIAL_ROUTES_WAIT_MS,
  VOICE_TRIAL_SILENCE_SEC,
} from "../../src/index";
import { FakeTimerScheduler } from "../../testFixtures/index";

class RecordingEngine implements VoiceEngineConnection {
  readonly sent: EngineCommand[] = [];
  send(command: EngineCommand): void {
    this.sent.push(command);
  }
  subscribe(): void {}
  last<K extends EngineCommand["cmd"]>(cmd: K): Extract<EngineCommand, { cmd: K }> {
    const found = this.sent.filter((command) => command.cmd === cmd).at(-1);
    if (found === undefined) throw new Error(`no ${cmd} sent`);
    return found as Extract<EngineCommand, { cmd: K }>;
  }
  cmds(): string[] {
    return this.sent.map((command) => command.cmd);
  }
}

function rig() {
  const engine = new RecordingEngine();
  const timers = new FakeTimerScheduler();
  const stops: string[] = [];
  const released: string[] = [];
  const settings = voiceAudioSettings("es-ES", { speech: { locale: "es-ES", voiceId: "kokoro-ef_dora", speed: 1.2 } });
  const trial = new EngineVoiceTrial({
    engine,
    settings: () => settings,
    timers,
    stopVoiceMode: () => {
      stops.push("stop");
    },
    missingModels: async () => [],
    speakNow: () => "Habla ahora",
    response: (heard) => `Has dicho: ${heard}`,
    onRelease: () => released.push("released"),
  });
  // What reaches voice mode's adapter: every event the trial does not claim.
  const adapter: EngineEvent[] = [];
  const deliver = (event: EngineEvent) => {
    if (!trial.handle(event) && !EngineVoiceTrial.owns(event)) adapter.push(event);
  };
  return { engine, timers, trial, deliver, adapter, stops, released };
}

describe("EngineVoiceTrial", () => {
  it("asks the engine for its routes, and a denied microphone is said", async () => {
    const r = rig();
    const permitted = r.trial.micPermission();
    expect(r.engine.cmds()).toEqual(["routes"]);
    r.deliver({ event: "routes", bluetoothInputIds: [], routeHasBluetooth: false, micPermission: false });
    expect(await permitted).toBe(false);
    // The routes are voice mode's too.
    expect(r.adapter.map((event) => event.event)).toEqual(["routes"]);
    expect(r.timers.pendingKeys.has(VOICE_TRIAL_ROUTES_KEY)).toBe(false);
  });

  it("an engine that does not answer lets the test go on: the capture says what is wrong", async () => {
    const r = rig();
    const permitted = r.trial.micPermission();
    r.timers.advanceBy(VOICE_TRIAL_ROUTES_WAIT_MS);
    expect(await permitted).toBe(true);
  });

  it("loads the VAD and the recognizer with a generation of its own, in the voice's language", async () => {
    const r = rig();
    const loading = r.trial.loadDetector();
    const load = r.engine.last("load");
    expect(load).toMatchObject({ recognizer: "parakeet", locale: "es-ES" });
    expect(load.generation).toBeGreaterThan(VOICE_TRIAL_FIRST_ID);
    // Voice mode's own load is not the test's.
    r.deliver({ event: "loaded", generation: 3, selection: null, failure: null });
    expect(r.adapter).toHaveLength(1);
    r.deliver({ event: "loaded", generation: load.generation, selection: null, failure: null });
    await loading;
    expect(await r.trial.prepareRecognizer()).toBe(true);
    expect(r.adapter).toHaveLength(1);
  });

  it("a VAD that fails to load rejects; no recognizer is false; one that fails rejects", async () => {
    const r = rig();
    let loading = r.trial.loadDetector();
    r.deliver({ event: "loaded", generation: r.engine.last("load").generation, selection: null, failure: { code: "vad_failed", detail: "x" } });
    await expect(loading).rejects.toThrow();

    loading = r.trial.loadDetector();
    r.deliver({ event: "loaded", generation: r.engine.last("load").generation, selection: null, failure: { code: "no_recognizer", detail: "" } });
    await loading;
    expect(await r.trial.prepareRecognizer()).toBe(false);

    loading = r.trial.loadDetector();
    r.deliver({ event: "loaded", generation: r.engine.last("load").generation, selection: null, failure: { code: "recognizer_failed", detail: "y" } });
    await loading;
    await expect(r.trial.prepareRecognizer()).rejects.toThrow();
  });

  it("loads the voice of the settings before the first phrase, and a voice that cannot load rejects", async () => {
    const r = rig();
    let ready = false;
    const warming = r.trial.warmUpSpeech().then(() => (ready = true));
    const prepare = r.engine.last("prepareSpeech");
    expect(prepare).toMatchObject({ locale: "es-ES", voice: "kokoro-ef_dora" });
    expect(prepare.token).toBeGreaterThan(VOICE_TRIAL_FIRST_ID);
    // Only its own answer settles it, and voice mode's adapter never sees it.
    r.deliver({ event: "speechPrepared", token: prepare.token + 1, error: null });
    await settle();
    expect(ready).toBe(false);
    r.deliver({ event: "speechPrepared", token: prepare.token, error: null });
    await warming;
    expect(r.adapter).toEqual([]);

    const failing = r.trial.warmUpSpeech();
    r.deliver({ event: "speechPrepared", token: r.engine.last("prepareSpeech").token, error: "kokoro is not installed" });
    await expect(failing).rejects.toThrow("kokoro is not installed");
  });

  it("going while the voice loads lets the step go", async () => {
    const r = rig();
    const warming = r.trial.warmUpSpeech();
    r.trial.release();
    await warming;
  });

  it("says a phrase with the voice settings and waits for its end", async () => {
    const r = rig();
    let done = false;
    void r.trial.say("Habla ahora").then(() => (done = true));
    const speak = r.engine.last("speak");
    expect(speak).toMatchObject({ text: "Habla ahora", locale: "es-ES", voice: "kokoro-ef_dora", speed: 1.2 });
    expect(speak.message).toBeGreaterThan(VOICE_TRIAL_FIRST_ID);
    r.deliver({ event: "ttsStarted", message: speak.message });
    await settle();
    expect(done).toBe(false);
    r.deliver({ event: "ttsFinished", message: speak.message, outcome: "Completed", error: null, idle: true });
    await settle();
    expect(done).toBe(true);
    expect(r.adapter).toEqual([]);
  });

  it("does not accept interrupted playback as a completed response", async () => {
    const r = rig();
    const response = r.trial.say("hola");
    const { message } = r.engine.last("speak");
    r.deliver({ event: "ttsFinished", message, outcome: "Interrupted", error: null, idle: true });
    await expect(response).rejects.toThrow();
  });

  it("listens to one phrase with 1 s of silence, transcribes it whole and stops the capture", async () => {
    const r = rig();
    const levels: number[] = [];
    const partials: string[] = [];
    const heard = r.trial.listen((level) => levels.push(level), (text) => partials.push(text));
    const pipeline = r.engine.last("pipeline");
    expect(pipeline).toEqual({ cmd: "pipeline", listening: true, permission: false, userSilenceSec: VOICE_TRIAL_SILENCE_SEC, locale: "es-ES", phrases: [], boosted: [], bargeIn: false, keepAudio: false, speakerFilter: false });
    const { run } = r.engine.last("captureStart");
    expect(run).toBeGreaterThan(VOICE_TRIAL_FIRST_ID);

    r.deliver({ event: "captureStarted", run, routeHasBluetooth: false });
    r.deliver({ event: "level", level: 0.4, audible: true });
    r.deliver({ event: "speechStarted", run, id: 7 });
    r.deliver({ event: "partial", id: 7, text: "hola" });
    r.deliver({ event: "utterance", run, id: 7, streamed: false, samples: "AAAA" });
    const transcribe = r.engine.last("transcribe");
    expect(transcribe).toMatchObject({ utterance: 7, samples: "AAAA", locale: "es-ES", phrases: [] });
    expect(transcribe.id).toBeLessThan(-VOICE_TRIAL_FIRST_ID);
    r.deliver({ event: "result", id: transcribe.id, text: " hola mundo ", error: null });
    expect(await heard).toEqual<RecognitionResult>({ kind: "Transcribed", text: "hola mundo" });
    expect(levels).toEqual([0.4]);
    expect(partials).toEqual(["hola"]);
    expect(r.engine.last("captureTeardown").run).toBe(run);
    expect(r.engine.last("pipeline").listening).toBe(false);
    r.deliver({ event: "teardownCompleted", run });
    // Nothing of it reached voice mode.
    expect(r.adapter).toEqual([]);
  });

  it("a streamed phrase gives its result by itself", async () => {
    const r = rig();
    const heard = r.trial.listen(() => {}, () => {});
    const { run } = r.engine.last("captureStart");
    r.deliver({ event: "speechStarted", run, id: 4 });
    r.deliver({ event: "utterance", run, id: 4, streamed: true, samples: "AAAA" });
    expect(r.engine.cmds()).not.toContain("transcribe");
    r.deliver({ event: "result", id: 4, text: "", error: "empty" });
    expect(await heard).toEqual<RecognitionResult>({ kind: "Failed", error: "empty" });
  });

  it("a capture that fails says why (no device on Linux, busy)", async () => {
    const r = rig();
    const heard = r.trial.listen(() => {}, () => {});
    const { run } = r.engine.last("captureStart");
    r.deliver({ event: "captureFailed", run, started: false, code: "no_device", micHeld: false, serverLost: false });
    const error = await heard.catch((e: unknown) => e);
    expect(error).toBeInstanceOf(MicUnavailableError);
    expect(error).toMatchObject({ code: "no_device", heldByAnotherApp: false });
    expect(r.engine.last("captureTeardown").run).toBe(run);
  });

  it("going stops what it does and frees the models, once", () => {
    const r = rig();
    void r.trial.say("Habla ahora");
    void r.trial.listen(() => {}, () => {});
    const { run } = r.engine.last("captureStart");
    r.engine.sent.length = 0;
    r.trial.release();
    r.trial.release();
    expect(r.engine.sent).toEqual([
      { cmd: "pipeline", listening: false, permission: false, userSilenceSec: VOICE_TRIAL_SILENCE_SEC, locale: "es-ES", phrases: [], boosted: [], bargeIn: false, keepAudio: false, speakerFilter: false },
      { cmd: "captureTeardown", run },
      { cmd: "stopTts" },
      { cmd: "stop", unload: true },
    ]);
    expect(r.released).toEqual(["released"]);
    // A late event of its run is still not voice mode's.
    r.deliver({ event: "teardownCompleted", run });
    expect(r.adapter).toEqual([]);
  });

  it("stopping voice mode is the app's", async () => {
    const r = rig();
    await r.trial.stopVoiceMode();
    expect(r.stops).toEqual(["stop"]);
  });
});
