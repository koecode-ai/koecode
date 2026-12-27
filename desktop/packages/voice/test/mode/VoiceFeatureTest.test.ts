/*
 * The desktop's own checks of how voice mode is plugged into the app (no Kotlin original): the plugin's connection
 * starts nothing until voice is used and keeps the commands in order, and the feature's start and stop.
 */
import { type AppContext, composeApp, coreFeature } from "@koe/shell";
import { sessionRef } from "@koe/state";
import { FakeHost, KoeWire, KoeWireFixtures, settle, storeRig } from "@koe/testing";
import type { DeviceAnswer, EngineId } from "@koe/koewire-client";
import { KoeValue, RpcMethods } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import {
  type EngineEvent,
  startVoiceMode,
  tauriVoiceEngine,
  tauriMicrophonePrivacy,
  tauriVoiceLog,
  voiceBar,
  voiceFeature,
  SPEECH_TEST_FIRST_MESSAGE,
  voiceMode,
  VoiceModeLog,
  VoiceState,
  type VoicePluginIpc,
} from "../../src/index";
import { FakeClock, FakeVoiceEngine } from "../../testFixtures/index";
import { runningVoice } from "../../src/mode/running";
import * as F from "./fixtures";

class FakeIpc implements VoicePluginIpc {
  readonly calls: { command: string; args: Record<string, unknown> }[] = [];
  readonly channels: ((event: EngineEvent) => void)[] = [];
  refuse: string | null = null;

  invoke(command: string, args: Record<string, unknown>): Promise<unknown> {
    this.calls.push({ command, args });
    return command === this.refuse ? Promise.reject(new Error("refused")) : Promise.resolve(null);
  }

  channel(onMessage: (event: EngineEvent) => void): unknown {
    this.channels.push(onMessage);
    return { channel: this.channels.length };
  }
}

describe("tauriVoiceEngine", () => {
  it("subscribes with the first command, never before, and sends the commands in order", async () => {
    const ipc = new FakeIpc();
    const events: EngineEvent[] = [];
    const engine = tauriVoiceEngine(() => {}, ipc);
    engine.subscribe((event) => events.push(event));
    await settle();
    expect(ipc.calls).toEqual([]);

    engine.send({ cmd: "stopTts" });
    engine.send({ cmd: "captureTeardown", run: 1 });
    await settle();
    expect(ipc.calls.map((call) => call.command)).toEqual(["subscribe", "command", "command"]);
    expect(ipc.calls.slice(1).map((call) => call.args)).toEqual([{ command: { cmd: "stopTts" } }, { command: { cmd: "captureTeardown", run: 1 } }]);

    ipc.channels[0]!({ event: "toneEnded", token: 3 });
    expect(events).toEqual([{ event: "toneEnded", token: 3 }]);
  });

  it("an engine never used is not started to be shut down", async () => {
    const ipc = new FakeIpc();
    const engine = tauriVoiceEngine(() => {}, ipc);
    engine.subscribe(() => {});
    engine.send({ cmd: "shutdown" });
    await settle();
    expect(ipc.calls).toEqual([]);
  });

  it("a refused command goes to the log and the next ones still go", async () => {
    const ipc = new FakeIpc();
    const errors: string[] = [];
    const engine = tauriVoiceEngine((command) => errors.push(command), ipc);
    engine.subscribe(() => {});
    ipc.refuse = "subscribe";
    engine.send({ cmd: "stopTts" });
    await settle();
    expect(errors).toEqual(["subscribe"]);
    expect(ipc.calls.map((call) => call.command)).toEqual(["subscribe", "command"]);
  });

  it("outside Tauri nothing is sent", async () => {
    const engine = tauriVoiceEngine(() => {}, null);
    engine.subscribe(() => {});
    engine.send({ cmd: "stopTts" });
    await settle();
  });
});

describe("tauriVoiceLog", () => {
  it("writes voice mode's lines through the plugin, and nothing outside Tauri", async () => {
    const ipc = new FakeIpc();
    tauriVoiceLog(ipc).log("voice_exchange_not_sent", { engine_id: "e1", active: true });
    tauriVoiceLog(ipc).log("voice_handoff_skipped");
    await settle();
    expect(ipc.calls).toEqual([
      { command: "log", args: { event: "voice_exchange_not_sent", facts: { engine_id: "e1", active: true } } },
      { command: "log", args: { event: "voice_handoff_skipped", facts: {} } },
    ]);
    expect(() => tauriVoiceLog(null).log("voice_handoff_skipped")).not.toThrow();
  });
});

describe("tauriMicrophonePrivacy", () => {
  it.each(["macos", "windows"] as const)("opens the microphone's privacy settings through the plugin on %s, and nothing outside Tauri", async (os) => {
    const ipc = new FakeIpc();
    const errors: unknown[] = [];
    const open = tauriMicrophonePrivacy((error) => errors.push(error), os, ipc);
    expect(open).not.toBeNull();
    open!();
    await settle();
    expect(ipc.calls).toEqual([{ command: "open_microphone_privacy", args: {} }]);
    expect(errors).toEqual([]);

    expect(tauriMicrophonePrivacy(() => {}, "linux", ipc)).toBeNull();
    expect(tauriMicrophonePrivacy(() => {}, "macos", null)).toBeNull();
  });
});

describe("voiceFeature", () => {
  it("is the voice feature, with the package's texts", () => {
    expect(voiceFeature.id).toBe("voice");
    expect(voiceFeature.start).toBeTypeOf("function");
  });

  it("brings «Modo voz» last in the Agent tab's status bar, after its state and git, and its parts to the chat bar: the wave, its row, its notes and what the user is saying; nothing beside the terminals", () => {
    expect(voiceFeature.slots?.map((each) => [each.slot, each.id, each.order])).toEqual([
      ["session.agentStatus", "voice", 30],
      ["session.barButton", "voice", 0],
      ["session.barVoice", "voice", 0],
      ["session.barNotes", "voice", 0],
      ["session.chatTail", "voice", 0],
    ]);
  });

  it("announces `voice_end` and answers the engine's `voice.end`: off unless voice is on in that session", async () => {
    const composition = composeApp([coreFeature, voiceFeature]);
    expect(composition.protocol.deviceCapabilities).toContain("voice_end");
    const handler = voiceFeature.deviceMethods!.find((each) => each.method === RpcMethods.VoiceEnd.name)!;
    const ended = (sessionId: string): Promise<DeviceAnswer> =>
      handler.handle({ engineId: "e1" as EngineId, method: handler.method, params: new Map([["session_id", KoeValue.str(sessionId)]]), signal: new AbortController().signal });
    const answer = (value: boolean): DeviceAnswer => ({ kind: "result", value: new Map([["ended", KoeValue.of(value)]]) });
    // Voice mode not started: off.
    expect(await ended(KoeWire.S1)).toEqual(answer(false));

    const host = new FakeHost("e1");
    host.sessions = [F.session(KoeWire.S1), F.session(KoeWire.S2)];
    const store = await storeRig(host);
    const engine = new FakeVoiceEngine(new FakeClock(0));
    const app = { client: store.client, dispatcher: store.dispatcher, language: "es", store: () => new F.MemoryStore() } as unknown as AppContext;
    const stop = startVoiceMode(app, engine);
    const ref = sessionRef("e1", KoeWire.S1);
    voiceMode.value!.show(ref);
    voiceMode.value!.activate(ref);
    store.session.stream({ message: { type: "voice.handoff", handoff: "response" } });
    await settle();
    expect(voiceMode.value!.ui.value.running).toBe(true);

    // Another session's agent closes nothing; the one voice follows does, after its closing tone.
    expect(await ended(KoeWire.S2)).toEqual(answer(false));
    expect(engine.sent("tone").some((each) => each.tone === "listeningclosed")).toBe(false);
    expect(await ended(KoeWire.S1.toUpperCase())).toEqual(answer(true));
    expect(engine.sent("tone").at(-1)?.tone).toBe("listeningclosed");
    engine.toneOutput.endAll();
    await settle();
    expect(voiceMode.value!.ui.value.state).toBe(VoiceState.Inactive);
    stop();
    expect(await ended(KoeWire.S1)).toEqual(answer(false));
  });

  it("asks no engine anything for its vocabulary: neither the project's folders nor its knowledge", async () => {
    const host = new FakeHost("e1");
    const project = "c56a4180-65aa-42ec-a945-5fd21dec0538";
    host.projects = [{ ...KoeWireFixtures.project(project, { name: "KoeCode" }), rootDirectory: "/repo/koecode" }];
    host.sessions = [{ ...F.session(KoeWire.S1), projectId: project, voiceVocabulary: { terms: ["KoeCode", "Koe", "Escritorio"], boosted: ["KoeCode"] } }];
    const store = await storeRig(host);
    const app = { client: store.client, dispatcher: store.dispatcher, language: "es", store: () => new F.MemoryStore() } as unknown as AppContext;

    const stop = startVoiceMode(app, new FakeVoiceEngine(new FakeClock(0)));
    const ref = sessionRef("e1", KoeWire.S1);
    voiceMode.value!.show(ref);
    voiceMode.value!.activate(ref);
    store.session.stream({ message: { type: "voice.handoff", handoff: "response" } });
    await settle();
    expect(voiceMode.value!.ui.value.session).toEqual(ref);
    expect(host.callsOf("files.list")).toEqual([]);
    expect(host.callsOf("knowledge.list")).toEqual([]);
    stop();
  });

  it("offers the microphone's privacy settings it is given to the bar and the voice test, and none without them", async () => {
    const host = new FakeHost("e1");
    const store = await storeRig(host);
    const app = { client: store.client, dispatcher: store.dispatcher, language: "es", store: () => new F.MemoryStore() } as unknown as AppContext;
    const opened: string[] = [];
    const open = () => opened.push("privacy");

    let stop = startVoiceMode(app, new FakeVoiceEngine(new FakeClock(0)), null, VoiceModeLog.NONE, open);
    expect(runningVoice.value?.openMicrophonePrivacy).toBe(open);
    expect(voiceBar.value?.canOpenMicrophonePrivacy).toBe(true);
    voiceBar.value!.openMicrophonePrivacy();
    expect(opened).toEqual(["privacy"]);
    stop();

    // Outside Tauri (and on Linux) there are none.
    stop = startVoiceMode(app, new FakeVoiceEngine(new FakeClock(0)), null, VoiceModeLog.NONE);
    expect(runningVoice.value?.openMicrophonePrivacy).toBeNull();
    expect(voiceBar.value?.canOpenMicrophonePrivacy).toBe(false);
    stop();
  });

  it("starts voice mode over the app's sessions, with the handoff over its engines, and stops it, with its services, when the app closes", async () => {
    const host = new FakeHost("e1");
    host.sessions = [F.session(KoeWire.S1)];
    const store = await storeRig(host);
    const engine = new FakeVoiceEngine(new FakeClock(0));
    const app = { client: store.client, dispatcher: store.dispatcher, language: "es", store: () => new F.MemoryStore() } as unknown as AppContext;

    const stop = startVoiceMode(app, engine);
    const coordinator = voiceMode.value;
    expect(coordinator).not.toBeNull();
    expect(voiceBar.value).not.toBeNull();
    const ref = sessionRef("e1", KoeWire.S1);
    coordinator!.show(ref);
    coordinator!.activate(ref);
    await settle();
    // The other devices are asked first, through the engine; voice waits for them.
    expect(store.session.sent.map((frame) => frame.message)).toEqual([{ type: "voice.handoff", handoff: "request" }]);
    expect(coordinator!.ui.value.claiming).toBe(true);
    expect(coordinator!.ui.value.state).toBe(VoiceState.Inactive);

    // Another device lets go: voice starts at once.
    store.session.stream({ message: { type: "voice.handoff", handoff: "response" } });
    await settle();
    expect(coordinator!.ui.value.claiming).toBe(false);
    expect(coordinator!.ui.value.session).toEqual(ref);
    expect(coordinator!.ui.value.state).toBe(VoiceState.Initializing);
    expect(engine.sent("load").map((load) => load.locale)).toEqual(["es-ES"]);

    stop();
    expect(voiceMode.value).toBeNull();
    expect(voiceBar.value).toBeNull();
    expect(coordinator!.ui.value.state).toBe(VoiceState.Inactive);
    expect(engine.sent("shutdown")).toHaveLength(1);
  });

  it("tells Koe's engine of the exchange while voice is busy in Koe, and of its end when the app closes", async () => {
    const host = new FakeHost("e1");
    host.sessions = [F.session(KoeWire.S1, { koe: true })];
    const store = await storeRig(host);
    const engine = new FakeVoiceEngine(new FakeClock(0));
    const app = { client: store.client, dispatcher: store.dispatcher, language: "es", store: () => new F.MemoryStore() } as unknown as AppContext;
    const lines: string[] = [];
    const log: VoiceModeLog = { log: (event) => lines.push(event) };

    const stop = startVoiceMode(app, engine, null, log);
    const coordinator = voiceMode.value!;
    const ref = sessionRef("e1", KoeWire.S1);
    coordinator.show(ref);
    coordinator.activate(ref);
    store.session.stream({ message: { type: "voice.handoff", handoff: "response" } });
    await settle();
    expect(coordinator.ui.value.state).toBe(VoiceState.Initializing);
    const reports = () => host.callsOf(RpcMethods.SessionVoiceExchange).map((call) => call.paramsOf(RpcMethods.SessionVoiceExchange));
    expect(reports()).toEqual([{ sessionId: KoeWire.S1, active: true }]);

    stop();
    await settle();
    expect(reports()).toEqual([
      { sessionId: KoeWire.S1, active: true },
      { sessionId: KoeWire.S1, active: false },
    ]);
    expect(lines).not.toContain("voice_exchange_not_sent");
  });

  it("a report the engine refuses is a line of the voice log, and nothing else", async () => {
    const host = new FakeHost("e1");
    host.sessions = [F.session(KoeWire.S1, { koe: true })];
    host.failing.set(RpcMethods.SessionVoiceExchange.name, "internal");
    const store = await storeRig(host);
    const app = { client: store.client, dispatcher: store.dispatcher, language: "es", store: () => new F.MemoryStore() } as unknown as AppContext;
    const lines: string[] = [];
    const stop = startVoiceMode(app, new FakeVoiceEngine(new FakeClock(0)), null, { log: (event) => lines.push(event) });
    const coordinator = voiceMode.value!;
    const ref = sessionRef("e1", KoeWire.S1);
    coordinator.show(ref);
    coordinator.activate(ref);
    store.session.stream({ message: { type: "voice.handoff", handoff: "response" } });
    await settle();
    expect(host.callsOf(RpcMethods.SessionVoiceExchange)).toHaveLength(1);
    expect(lines).toContain("voice_exchange_not_sent");
    expect(coordinator.ui.value.error).toBeNull();
    stop();
  });

  it("brings Settings › Conversation, which are this computer's: no engine picker", () => {
    expect(voiceFeature.settingsSections?.map((each) => [each.id, each.category, each.scope, each.order])).toEqual([
      ["voice", "conversation", "app", 10],
      ["voice.diagnostics", "help", "app", 400],
    ]);
  });

  it("voice reads this computer's settings from the feature's store, and «Probar» speaks through the voice engine unheard by voice mode", async () => {
    const host = new FakeHost("e1");
    host.sessions = [F.session(KoeWire.S1)];
    const store = await storeRig(host);
    const engine = new FakeVoiceEngine(new FakeClock(0));
    const settings = new F.MemoryStore({ voice_language: "en-US", voice_speed: 1.2 });
    const app = { client: store.client, dispatcher: store.dispatcher, language: "es", store: () => settings } as unknown as AppContext;
    const stop = startVoiceMode(app, engine);
    const running = runningVoice.value!;
    expect(running.settings.preferences.value.languageTag).toBe("en-US");

    // «Probar», with voice off: the engine says the phrase, and voice mode's machine hears nothing of it.
    const model = running.settingsModel();
    model.test();
    await settle();
    expect(engine.sent("speak")).toEqual([
      expect.objectContaining({ message: SPEECH_TEST_FIRST_MESSAGE + 1, text: "Hello, this is a voice test in English.", locale: "en-US", speed: 1.2 }),
    ]);
    engine.ttsOutput.endAll();
    await settle();
    expect(model.state.value.speaking).toBeNull();
    expect(running.coordinator.ui.value.error).toBeNull();
    model.close();

    // A change in the settings is what voice reads next: here, the language it loads.
    running.settings.setVoiceLanguage("es-ES");
    const ref = sessionRef("e1", KoeWire.S1);
    running.coordinator.show(ref);
    running.coordinator.activate(ref);
    store.session.stream({ message: { type: "voice.handoff", handoff: "response" } });
    await settle();
    expect(engine.sent("load").map((load) => load.locale)).toEqual(["es-ES"]);
    stop();
  });
});

