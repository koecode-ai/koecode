// The voice handoff against two real engines: the app's VoiceCoordinator with the handoff over the app's KoeWire client and
// state (HandoffLink.of), connected to two `koecode serve` of the real-engines harness — A, the own engine, on its Unix
// socket, and B, a remote one paired over TCP with mutual TLS — and two other KoeWire clients, one on each engine's socket,
// that play the other devices. The voice engine is the fake one: the handoff needs no microphone, speaker nor model,
// so nothing is skipped.

import { mkdirSync } from "node:fs";
import { join } from "node:path";
import { CORE_PROTOCOL, EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, PairingCoordinator, ProtocolRegistry, TransportDialer } from "@koe/koewire-client";
import { ClientDispatcher, type ClientState, ClientStore, hostOs, type SessionRef, sessionRef } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines } from "@koe/testing/real";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { LoopTimerScheduler, systemClock } from "../src/adapter/LoopTimers";
import { voiceAudioSettings } from "../src/adapter/VoiceAudioTypes";
import { MicrotaskVoiceLoop } from "../src/adapter/VoiceLoop";
import { SpokenAnswers } from "../src/answer/SpokenAnswers";
import { VoiceState } from "../src/fsm/VoiceState";
import { VoiceAgent } from "../src/mode/VoiceAgent";
import { VoiceCoordinator } from "../src/mode/VoiceCoordinator";
import { HANDOFF_WAIT_MS, HandoffFrames, HandoffLink, type HandoffMessage } from "../src/mode/VoiceHandoff";
import { VoicePhrases } from "../src/mode/VoicePhrases";
import { FakeClock } from "../testFixtures/time/FakeTimers";
import { FakeVoiceEngine } from "../testFixtures/adapter/FakeVoiceEngine";

/** Another client's `request` is answered, and voice stops, within this. */
const ANSWER_MS = 1_000;
/** How long the app is given to connect to an engine. */
const CONNECT_MS = 30_000;

const SETTINGS = voiceAudioSettings("es-ES", { permissionPhrases: SpokenAnswers.vocabulary("es") });

interface WireSession {
  readonly id: string;
}

const protocol = new ProtocolRegistry([CORE_PROTOCOL]);

let engines: RealEngines | undefined;
let A: RealEngine;
let B: RealEngine;
const log: string[] = [];
const logger = (event: string, fields?: Record<string, unknown>) => void log.push(`${new Date().toISOString()} ${event} ${JSON.stringify(fields ?? {})}`);

/** A KoeWire client over its own bridge: its registry, connections and state. */
class Client {
  readonly bridge: BridgeTransport;
  readonly registry: EngineRegistry;
  readonly connections: EngineConnections;
  readonly client: ClientStore;

  private constructor(bridge: BridgeTransport, registry: EngineRegistry, deviceName: string) {
    this.bridge = bridge;
    this.registry = registry;
    const describeClient = () => protocol.describe({ deviceName, appVersion: "0.0.0" });
    this.connections = EngineConnections.create({ registry, dialer: new TransportDialer(bridge), client: describeClient, deviceRpc: protocol.deviceRpc.answer, logger });
    this.client = ClientStore.following(this.connections, registry, { logger, os: hostOs() });
  }

  /** A client of the engine on `socket` (its own), and of the remote engines `pair` pairs before it connects. */
  static async start(deviceName: string, socket: string, pair?: (registry: EngineRegistry, dialer: TransportDialer) => Promise<void>): Promise<Client> {
    const bridge = BridgeTransport.start({ binary: bridgeBinary(), deviceName });
    const registry = await EngineRegistry.load(new InMemoryEngineStore(), logger);
    // Several engines at once: these tests are about an account with Pro.
    registry.allowSeveral(true);
    registry.setOwnSocket(socket);
    await pair?.(registry, new TransportDialer(bridge));
    const client = new Client(bridge, registry, deviceName);
    client.connections.start();
    return client;
  }

  /** Once every engine of this client is connected with its sessions. */
  async connected(count: number): Promise<ClientState> {
    return within(CONNECT_MS, `${count} engines connected`, this.client, (s) => s.engines.length === count && s.engines.every((e) => e.status === "connected" && e.state.sessionsCurrent));
  }

  async stop(): Promise<void> {
    this.connections.stop();
    this.client.close();
    await this.bridge.stop();
  }
}

/** Another device: a KoeWire client of one engine, that hears and sends `voice.handoff` as the handoff does. */
class OtherDevice {
  readonly name: string;
  readonly client: Client;
  readonly link: HandoffLink;
  readonly heard: { readonly frame: HandoffMessage; readonly at: number }[] = [];

  constructor(name: string, client: Client) {
    this.name = name;
    this.client = client;
    this.link = HandoffLink.of(client.client, { log: (event, fields) => void log.push(`${name} ${event} ${JSON.stringify(fields ?? {})}`) });
    this.link.subscribe((frame) => void this.heard.push({ frame, at: Date.now() }));
  }

  send(frame: HandoffMessage): number {
    expect(this.link.send(frame), `${this.name} connected`).toBe(true);
    return Date.now();
  }

  /** The frames heard from index `from` on. */
  framesSince(from: number): HandoffMessage[] {
    return this.heard.slice(from).map((each) => each.frame);
  }

  /** When the first frame equal to `frame` was heard from index `from` on; fails after `ms`. */
  async hears(frame: HandoffMessage, from: number, ms: number): Promise<number> {
    const deadline = Date.now() + ms;
    for (;;) {
      const found = this.heard.slice(from).find((each) => JSON.stringify(each.frame) === JSON.stringify(frame));
      if (found !== undefined) return found.at;
      if (Date.now() > deadline) throw new Error(`${this.name} did not hear ${JSON.stringify(frame)} within ${ms} ms: ${JSON.stringify(this.framesSince(from))}`);
      await sleep(5);
    }
  }
}

let app: Client | undefined;
let deviceA: OtherDevice | undefined;
let deviceB: OtherDevice | undefined;
/** B's id in the app. */
let bId: string;
let ref: SessionRef;

beforeAll(async () => {
  engines = await startEngines(2);
  [A, B] = engines.engines as [RealEngine, RealEngine];
  const folder = join(engines.root, "projects", "voz");
  mkdirSync(folder, { recursive: true });
  await A.clientJson("project", "create", "voz", folder);
  const session = await A.clientJson<WireSession>("session", "create", "voz", "--name", "voz-handoff");
  ref = sessionRef(OWN_ENGINE_ID, session.id);

  // The app: A on its socket, and B paired by the token of its pairing link, as the user pairs a remote engine.
  app = await Client.start("Vitest (real engines, voice handoff)", A.socket, async (registry, dialer) => {
    const window = await B.pair();
    const describeClient = () => protocol.describe({ deviceName: "Vitest (real engines, voice handoff)", appVersion: "0.0.0" });
    bId = (await new PairingCoordinator({ registry, dialer, client: describeClient, logger }).pair(window.link)).id;
  });
  // The other devices, each a client of one engine only.
  deviceA = new OtherDevice("device on A", await Client.start("Vitest (other device on A)", A.socket));
  deviceB = new OtherDevice("device on B", await Client.start("Vitest (other device on B)", B.socket));
  const state = await app.connected(2);
  expect(state.engine(bId)?.kind).toBe("remote");
  await deviceA.client.connected(1);
  await deviceB.client.connected(1);
  await within(CONNECT_MS, "the session in the app", app.client, (s) => s.session(ref) !== undefined);
}, 15 * 60_000);

afterAll(async () => {
  await app?.stop();
  await deviceA?.client.stop();
  await deviceB?.client.stop();
  await engines?.cleanup();
}, 60_000);

/** Voice mode as the app starts it, over the app's client and every engine of it, with the fake voice engine. */
class VoiceRun {
  readonly coordinator: VoiceCoordinator;
  readonly states: VoiceState[] = [];
  private readonly timers: LoopTimerScheduler;

  constructor() {
    const loop = new MicrotaskVoiceLoop((error) => void log.push(`voice loop failed: ${String(error)}`));
    this.timers = new LoopTimerScheduler(loop);
    const phrases = new VoicePhrases({ voiceLocale: () => SETTINGS.locale, interfaceLanguage: () => "es" });
    this.coordinator = new VoiceCoordinator({
      client: app!.client.state,
      agent: VoiceAgent.of(new ClientDispatcher(app!.client, { logger })),
      engine: new FakeVoiceEngine(new FakeClock(0)),
      loop,
      clock: systemClock,
      timers: this.timers,
      settings: () => SETTINGS,
      phrases,
      engineText: (text) => phrases.engineText(text),
      handoffLink: HandoffLink.of(app!.client, { log: (event, fields) => void log.push(`app ${event} ${JSON.stringify(fields ?? {})}`) }),
    });
    this.coordinator.ui.subscribe((ui) => {
      if (this.states.at(-1) !== ui.state) this.states.push(ui.state);
    });
    this.coordinator.start();
    this.coordinator.show(ref);
  }

  get on(): boolean {
    return this.coordinator.ui.value.state !== VoiceState.Inactive;
  }

  get claiming(): boolean {
    return this.coordinator.ui.value.claiming;
  }

  /** When `condition` first held, polling every 5 ms; fails after `ms`. */
  async when(what: string, condition: () => boolean, ms: number): Promise<number> {
    const deadline = Date.now() + ms;
    while (!condition()) {
      if (Date.now() > deadline) throw new Error(`timed out waiting for ${what}: states ${this.states.map((s) => s.name).join(" → ")}`);
      await sleep(5);
    }
    return Date.now();
  }

  /** The wave button, and voice on once the handoff lets it (by a `response` or after the wait). */
  activate(): number {
    this.coordinator.activate(ref);
    return Date.now();
  }

  /** «Finalizar», and voice off. */
  async deactivate(): Promise<void> {
    this.coordinator.deactivate();
    await this.when("voice off", () => !this.on && !this.claiming, 5_000);
  }

  close(): void {
    this.coordinator.shutdown();
    this.timers.cancelAll();
  }
}

describe("the voice handoff against two real engines and other KoeWire clients", () => {
  let run: VoiceRun;

  beforeAll(() => {
    run = new VoiceRun();
  });

  afterAll(() => {
    run?.close();
  });

  it("turning voice on asks both engines; the first response starts it, and then both engines are told it is on", async () => {
    showLogOnFailure(() => run);
    const [fromA, fromB] = [deviceA!.heard.length, deviceB!.heard.length];

    const asked = run.activate();
    await deviceA!.hears(HandoffFrames.REQUEST, fromA, 5_000);
    const heardOnB = await deviceB!.hears(HandoffFrames.REQUEST, fromB, 5_000);
    expect(run.claiming, "voice waits for the other devices").toBe(true);
    expect(run.on).toBe(false);

    // The device on B, the remote engine, lets go at once: voice starts well before the wait ends.
    const answered = deviceB!.send(HandoffFrames.RESPONSE);
    const started = await run.when("voice on", () => run.on, HANDOFF_WAIT_MS);
    measured(`request heard on B ${heardOnB - asked} ms after the wave button; voice on ${started - answered} ms after B's response, ${started - asked} ms after the button`);
    expect(started - asked).toBeLessThan(HANDOFF_WAIT_MS);
    expect(run.claiming).toBe(false);

    // The safety net goes to both engines once voice is on, after the request.
    await deviceA!.hears(HandoffFrames.ACTIVE, fromA, 5_000);
    await deviceB!.hears(HandoffFrames.ACTIVE, fromB, 5_000);
    expect(deviceA!.framesSince(fromA)).toEqual([HandoffFrames.REQUEST, HandoffFrames.ACTIVE]);
    expect(deviceB!.framesSince(fromB)).toEqual([HandoffFrames.REQUEST, HandoffFrames.ACTIVE]);

    await run.deactivate();
  });

  it("with nobody answering, voice starts after 1.5 s; a late response does nothing", async () => {
    showLogOnFailure(() => run);
    const [fromA, fromB] = [deviceA!.heard.length, deviceB!.heard.length];

    const asked = run.activate();
    await deviceB!.hears(HandoffFrames.REQUEST, fromB, 5_000);
    const started = await run.when("voice on after the wait", () => run.on, HANDOFF_WAIT_MS + 3_000);
    measured(`with nobody answering, voice on ${started - asked} ms after the button`);
    expect(started - asked).toBeGreaterThanOrEqual(HANDOFF_WAIT_MS - 50);
    await deviceA!.hears(HandoffFrames.ACTIVE, fromA, 5_000);
    await deviceB!.hears(HandoffFrames.ACTIVE, fromB, 5_000);

    // A response that comes now neither stops voice nor asks anything.
    const sentBefore = [deviceA!.heard.length, deviceB!.heard.length];
    deviceA!.send(HandoffFrames.RESPONSE);
    await sleep(500);
    expect(run.on).toBe(true);
    expect([deviceA!.heard.length, deviceB!.heard.length]).toEqual(sentBefore);

    await run.deactivate();
  });

  it("«Finalizar» while the request waits drops it: voice does not start", async () => {
    showLogOnFailure(() => run);
    const fromB = deviceB!.heard.length;
    run.activate();
    await deviceB!.hears(HandoffFrames.REQUEST, fromB, 5_000);
    run.coordinator.deactivate();
    await run.when("the claim dropped", () => !run.claiming, 1_000);
    deviceB!.send(HandoffFrames.RESPONSE);
    await sleep(HANDOFF_WAIT_MS + 500);
    expect(run.on).toBe(false);
    expect(deviceB!.framesSince(fromB)).toEqual([HandoffFrames.REQUEST]);
  });

  it("another client's request through the remote engine stops voice and is answered through that engine within 1 s, also with voice off", async () => {
    showLogOnFailure(() => run);
    run.activate();
    await run.when("voice on", () => run.on, HANDOFF_WAIT_MS + 3_000);
    await sleep(200);

    let [fromA, fromB] = [deviceA!.heard.length, deviceB!.heard.length];
    let asked = deviceB!.send(HandoffFrames.REQUEST);
    let answered = await deviceB!.hears(HandoffFrames.RESPONSE, fromB, ANSWER_MS);
    const stopped = await run.when("voice off", () => !run.on, ANSWER_MS);
    measured(`voice on: B's request answered in ${answered - asked} ms, voice off in ${stopped - asked} ms`);
    expect(answered - asked).toBeLessThan(ANSWER_MS);
    expect(stopped - asked).toBeLessThan(ANSWER_MS);
    // Answered only through the engine the request came from.
    await sleep(300);
    expect(deviceA!.framesSince(fromA)).toEqual([]);
    expect(deviceB!.framesSince(fromB)).toEqual([HandoffFrames.RESPONSE]);

    // With voice off it still answers, so the other device goes on without waiting.
    [fromA, fromB] = [deviceA!.heard.length, deviceB!.heard.length];
    asked = deviceB!.send(HandoffFrames.REQUEST);
    answered = await deviceB!.hears(HandoffFrames.RESPONSE, fromB, ANSWER_MS);
    measured(`voice off: B's request answered in ${answered - asked} ms`);
    expect(answered - asked).toBeLessThan(ANSWER_MS);
    expect(run.on).toBe(false);

    // And through the own engine the same.
    asked = deviceA!.send(HandoffFrames.REQUEST);
    answered = await deviceA!.hears(HandoffFrames.RESPONSE, fromA, ANSWER_MS);
    expect(answered - asked).toBeLessThan(ANSWER_MS);
  });

  it("only another client's active: true without a handoff stops voice", async () => {
    showLogOnFailure(() => run);
    run.activate();
    await run.when("voice on", () => run.on, HANDOFF_WAIT_MS + 3_000);

    // None of these stops it.
    deviceA!.send({ active: false });
    deviceA!.send({});
    deviceB!.send({ handoff: "response", active: true });
    deviceB!.send(HandoffFrames.RESPONSE);
    await sleep(700);
    expect(run.on).toBe(true);

    const sent = deviceB!.send(HandoffFrames.ACTIVE);
    const stopped = await run.when("voice off", () => !run.on, ANSWER_MS);
    measured(`B's active: true turned voice off in ${stopped - sent} ms`);
  });
});

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

/** The first state of `client` that passes `check`, within `ms`; fails naming `what`. */
async function within(ms: number, what: string, client: ClientStore, check: (state: ClientState) => boolean): Promise<ClientState> {
  const deadline = Date.now() + ms;
  for (;;) {
    const state = client.state.value;
    if (check(state)) return state;
    if (Date.now() > deadline) throw new Error(`${what}: not within ${ms} ms`);
    await sleep(20);
  }
}

function measured(line: string): void {
  console.log(`[voice handoff] ${line}`);
}

function showLogOnFailure(run: () => VoiceRun | undefined): void {
  onTestFailed(() => {
    console.log(`states: ${run()?.states.map((s) => s.name).join(" → ")}`);
    console.log(`device on A heard: ${JSON.stringify(deviceA?.heard)}`);
    console.log(`device on B heard: ${JSON.stringify(deviceB?.heard)}`);
    console.log(`log:\n${log.join("\n")}`);
  });
}
