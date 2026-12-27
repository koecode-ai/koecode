// The voice exchange with Koe against a real engine: a `koecode serve` of the real-engines harness, with the fake
// claude, whose Koe is made with `koe.ensure`, and the app's KoeWire client, state and dispatcher on its Unix socket. The
// reports go as the app sends them (VoiceExchangeReporter over the dispatcher); the engine answers them without error,
// and `not_found` for a session it does not have. What the engine holds meanwhile is checked by hand (it types nothing
// into Koe). No voice engine is needed, so nothing is skipped.

import { mkdirSync } from "node:fs";
import { join } from "node:path";
import { CORE_PROTOCOL, EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, ProtocolRegistry, TransportDialer } from "@koe/koewire-client";
import { ClientDispatcher, type ClientState, ClientStore, hostOs, isKoe, type SessionRef, sessionRef } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines } from "@koe/testing/real";
import { RpcMethods } from "@koecode/koewire";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { LoopTimerScheduler } from "../src/adapter/LoopTimers";
import { MicrotaskVoiceLoop } from "../src/adapter/VoiceLoop";
import { VoiceState } from "../src/fsm/VoiceState";
import { VoiceExchangeReporter, voiceExchangeSession } from "../src/mode/VoiceExchange";
import type { VoiceModeLog } from "../src/mode/VoiceModeLog";

/** How long the app is given to connect to the engine, and to see a session. */
const CONNECT_MS = 30_000;
/** A session id no engine has. */
const NO_SESSION = "00000000-0000-4000-8000-000000000000";

const protocol = new ProtocolRegistry([CORE_PROTOCOL]);

let engines: RealEngines | undefined;
let A: RealEngine;
const log: string[] = [];
const logger = (event: string, fields?: Record<string, unknown>) => void log.push(`${new Date().toISOString()} ${event} ${JSON.stringify(fields ?? {})}`);

let bridge: BridgeTransport | undefined;
let connections: EngineConnections | undefined;
let client: ClientStore | undefined;
let dispatcher: ClientDispatcher;
/** Koe, as `koe.ensure` made it. */
let koe: SessionRef;
/** A session of a project, not Koe. */
let other: SessionRef;

/** The voice log's lines of the reports, as the app writes them. */
class RecordingLog implements VoiceModeLog {
  readonly lines: { event: string; fields: Record<string, unknown> }[] = [];
  log(event: string, fields: Readonly<Record<string, string | number | boolean | null>> = {}): void {
    this.lines.push({ event, fields: { ...fields } });
    log.push(`voice ${event} ${JSON.stringify(fields)}`);
  }
}

beforeAll(async () => {
  engines = await startEngines(1);
  [A] = engines.engines as [RealEngine];

  const deviceName = "Vitest (real engine, voice exchange)";
  bridge = BridgeTransport.start({ binary: bridgeBinary(), deviceName });
  const registry = await EngineRegistry.load(new InMemoryEngineStore(), logger);
  registry.setOwnSocket(A.socket);
  connections = EngineConnections.create({
    registry,
    dialer: new TransportDialer(bridge),
    client: () => protocol.describe({ deviceName, appVersion: "0.0.0" }),
    deviceRpc: protocol.deviceRpc.answer,
    logger,
  });
  client = ClientStore.following(connections, registry, { logger, os: hostOs() });
  dispatcher = new ClientDispatcher(client, { logger });
  connections.start();
  await within(CONNECT_MS, "the engine connected", (s) => s.engines.length === 1 && s.engines.every((e) => e.status === "connected" && e.state.sessionsCurrent));

  // Koe, as the app asks for it: in a folder of the harness, never the user's.
  const ensured = await dispatcher.request(OWN_ENGINE_ID, RpcMethods.KoeEnsure, { path: join(engines.root, "koe") });
  if (ensured.kind !== "done") throw new Error(`koe.ensure: ${JSON.stringify(ensured)}`);
  koe = sessionRef(OWN_ENGINE_ID, ensured.value.session.id);

  const folder = join(engines.root, "projects", "voz");
  mkdirSync(folder, { recursive: true });
  await A.clientJson("project", "create", "voz", folder);
  const session = await A.clientJson<{ id: string }>("session", "create", "voz", "--name", "voz-exchange");
  other = sessionRef(OWN_ENGINE_ID, session.id);
  await within(CONNECT_MS, "Koe and the other session in the app", (s) => s.session(koe) !== undefined && s.session(other) !== undefined);
}, 15 * 60_000);

afterAll(async () => {
  connections?.stop();
  client?.close();
  await bridge?.stop();
  await engines?.cleanup();
}, 60_000);

describe("the voice exchange with Koe on a real engine", () => {
  it("Koe is the engine's orchestrator, and the app may tell it of an exchange: only with Koe while voice is busy", () => {
    showLogOnFailure();
    const state = client!.state.value;
    expect(isKoe(state.session(koe)!)).toBe(true);
    expect(isKoe(state.session(other)!)).toBe(false);
    expect(client!.canCall(OWN_ENGINE_ID, RpcMethods.SessionVoiceExchange)).toBe(true);
    expect(voiceExchangeSession(VoiceState.Speaking, koe, state)).toEqual(koe);
    expect(voiceExchangeSession(VoiceState.ListeningReady, koe, state)).toBeNull();
    expect(voiceExchangeSession(VoiceState.Speaking, other, state)).toBeNull();
  });

  it("the engine answers active: true and then false without error", async () => {
    showLogOnFailure();
    const started = await dispatcher.request(koe, RpcMethods.SessionVoiceExchange, { sessionId: koe.sessionId, active: true });
    expect(started).toEqual({ kind: "done", value: {} });
    const ended = await dispatcher.request(koe, RpcMethods.SessionVoiceExchange, { sessionId: koe.sessionId, active: false });
    expect(ended).toEqual({ kind: "done", value: {} });
  });

  it("the reports of the app go out in order and the engine takes them all: nothing reaches the voice log", async () => {
    showLogOnFailure();
    const loop = new MicrotaskVoiceLoop((error) => void log.push(`voice loop failed: ${String(error)}`));
    const timers = new LoopTimerScheduler(loop);
    const voiceLog = new RecordingLog();
    const sent: [string, boolean][] = [];
    const send = VoiceExchangeReporter.sender(dispatcher, voiceLog);
    // A short renewal, so the test sees one on the real clock.
    const reporter = new VoiceExchangeReporter({
      timers,
      renewalMs: 300,
      send: async (ref, active) => {
        sent.push([ref.sessionId, active]);
        await send(ref, active);
      },
    });
    try {
      reporter.update(koe);
      await sleep(800);
      reporter.update(null);
      await reporter.close();
      await sleep(400);
      expect(sent.length).toBeGreaterThanOrEqual(3);
      expect(sent.slice(0, -1).every(([id, active]) => id === koe.sessionId && active)).toBe(true);
      expect(sent.at(-1)).toEqual([koe.sessionId, false]);
      expect(voiceLog.lines).toEqual([]);
    } finally {
      timers.cancelAll();
    }
  });

  it("a session the engine does not have is not_found, and only a line of the voice log", async () => {
    showLogOnFailure();
    const missing = sessionRef(OWN_ENGINE_ID, NO_SESSION);
    const result = await dispatcher.request(missing, RpcMethods.SessionVoiceExchange, { sessionId: NO_SESSION, active: true });
    expect(result.kind).toBe("failed");
    expect(result.kind === "failed" ? result.error.code : undefined).toBe("not_found");

    const voiceLog = new RecordingLog();
    await VoiceExchangeReporter.sender(dispatcher, voiceLog)(missing, true);
    expect(voiceLog.lines).toEqual([
      {
        event: "voice_exchange_not_sent",
        fields: expect.objectContaining({ engine_id: OWN_ENGINE_ID, session_id: NO_SESSION, active: true, reason: "not_found" }),
      },
    ]);
  });
});

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

/** The first state of the app that passes `check`, within `ms`; fails naming `what`. */
async function within(ms: number, what: string, check: (state: ClientState) => boolean): Promise<ClientState> {
  const deadline = Date.now() + ms;
  for (;;) {
    const state = client!.state.value;
    if (check(state)) return state;
    if (Date.now() > deadline) throw new Error(`${what}: not within ${ms} ms`);
    await sleep(20);
  }
}

function showLogOnFailure(): void {
  onTestFailed(() => console.log(`log:\n${log.join("\n")}`));
}
