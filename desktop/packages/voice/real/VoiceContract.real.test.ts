// The contract test of the voice: the real controllers and the real adapter on the real voice loop, over the real engine
// of koe-voice (koe-voice-bridge: Silero, Parakeet and the TTS) with p02_davefx.wav instead of the microphone, and a
// fake AgentEffects that records what it gets.

import { join } from "node:path";
import { afterAll, beforeAll, expect, test } from "vitest";
import { LoopTimerScheduler, systemClock } from "../src/adapter/LoopTimers";
import { VoiceAudioAdapter } from "../src/adapter/VoiceAudioAdapter";
import { voiceAudioSettings } from "../src/adapter/VoiceAudioTypes";
import { MicrotaskVoiceLoop } from "../src/adapter/VoiceLoop";
import { VoiceSessionSnapshot } from "../src/fsm/VoiceContext";
import { VoiceController } from "../src/fsm/VoiceController";
import { VoiceEvent } from "../src/fsm/VoiceEvent";
import { VoiceState } from "../src/fsm/VoiceState";
import { AudioRouteController } from "../src/route/AudioRouteController";
import { RecordingAgent } from "../testFixtures/adapter/AdapterRig";
import { ANDROID_VOICE_WAVS, hasModel, StdioVoiceEngine, voiceBridgeBinary } from "../testFixtures/adapter/StdioVoiceEngine";

/** `p02` of android/scripts/voice/phrases.txt. */
const P02_TEXT = "haz commit de los cambios";
const PARAKEET_DIR = "sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8";

/** Lower case, no punctuation nor accents (as `koe-voice`'s `text::normalize`). */
function normalize(text: string): string[] {
  return text
    .normalize("NFD")
    .replace(/\p{M}/gu, "")
    .toLowerCase()
    .replace(/[^\p{L}\p{N}\s]/gu, " ")
    .split(/\s+/)
    .filter((w) => w !== "");
}

const withModels = hasModel(PARAKEET_DIR);
let binary = "";

beforeAll(() => {
  if (withModels) binary = voiceBridgeBinary();
});

let engine: StdioVoiceEngine | null = null;
afterAll(async () => {
  await engine?.close();
});

test.skipIf(!withModels)(
  "p02 goes initializing → listeningReady → capturing → transcribing, one sendToAgent, and the answer has one real start and end",
  async () => {
    const loop = new MicrotaskVoiceLoop((error) => {
      throw error;
    });
    const timers = new LoopTimerScheduler(loop);
    const session = VoiceSessionSnapshot.None;
    const routeController = new AudioRouteController(systemClock, timers);
    const controller = new VoiceController(systemClock, () => session);
    controller.isEnabled = true;
    engine = new StdioVoiceEngine(join(ANDROID_VOICE_WAVS, "p02_davefx.wav"), undefined, binary);
    const agent = new RecordingAgent();
    const adapter = new VoiceAudioAdapter({
      routeController,
      engine,
      loop,
      clock: systemClock,
      timers,
      agent,
      settings: () => voiceAudioSettings("es-ES"),
      session: () => session,
    });
    adapter.attach(controller);
    adapter.activeController = controller;

    const states: VoiceState[] = [];
    const handler = controller.handler!;
    controller.handler = {
      onTransition: (c, oldState, newState, event) => {
        if (states.at(-1) !== newState) states.push(newState);
        handler.onTransition(c, oldState, newState, event);
      },
      execute: (c, effect) => handler.execute(c, effect),
    };

    const onVoice = <T>(block: () => T): Promise<T> => new Promise((resolve) => loop.post(() => resolve(block())));
    const waitFor = async (what: string, condition: () => boolean, ms: number = 60_000): Promise<void> => {
      const deadline = Date.now() + ms;
      while (!(await onVoice(condition))) {
        if (Date.now() > deadline) {
          throw new Error(`timed out waiting for ${what}: states ${states.map((s) => s.name)}, stderr ${engine?.stderr.join("\n")}`);
        }
        await new Promise((resolve) => setTimeout(resolve, 20));
      }
    };

    await onVoice(() => controller.send(VoiceEvent.UserActivatedVoice));
    await waitFor("the phrase sent", () => controller.state.value === VoiceState.WaitingForAgent);

    expect(states.slice(0, 5)).toEqual([
      VoiceState.Initializing,
      VoiceState.ListeningReady,
      VoiceState.Capturing,
      VoiceState.Transcribing,
      VoiceState.WaitingForAgent,
    ]);
    const sends = agent.calls.filter((call) => call.startsWith("send:"));
    expect(sends).toHaveLength(1);
    // Parakeet spells «haz commit de» many ways with Piper's davefx voice («a committee», «hazmite», «haz conmite»): the phrase is the one said if it ends in «los cambios» and is about as long.
    const heard = normalize(sends[0]!.slice("send:".length));
    const expected = normalize(P02_TEXT);
    expect(heard.slice(-2)).toEqual(expected.slice(-2));
    expect(Math.abs(heard.length - expected.length)).toBeLessThanOrEqual(2);

    // The agent answers: the reply sounds through the TTS until its real end, and voice listens again.
    await onVoice(() => controller.send(VoiceEvent.AgentResponseReceived("Hecho. Ya está.")));
    await waitFor("listening again", () => controller.state.value === VoiceState.ListeningReady);
    expect(states.slice(5)).toEqual([VoiceState.Speaking, VoiceState.ListeningReady]);
    const events = controller.history.transitions.map((t) => t.event.kind);
    expect(events.filter((kind) => kind === "TtsStartedSpeaking")).toHaveLength(1);
    expect(events.filter((kind) => kind === "TtsFinishedSpeaking")).toHaveLength(1);
    expect(engine.events.filter((e) => e.event === "ttsStarted")).toHaveLength(1);
    expect(engine.events.filter((e) => e.event === "ttsFinished" && e.outcome === "Completed")).toHaveLength(1);

    await onVoice(() => controller.send(VoiceEvent.UserDeactivatedVoice));
    await waitFor("inactive", () => controller.state.value === VoiceState.Inactive);
    timers.cancelAll();
  },
);
