import {
  CORE_PROTOCOL,
  EngineConnections,
  EngineRegistry,
  InMemoryEngineStore,
  OWN_ENGINE_ID,
  PairingCoordinator,
  ProtocolRegistry,
  TransportDialer,
} from "@koe/koewire-client";
import { ClientDispatcher, type ClientState, ClientStore, hostOs } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines } from "@koe/testing/real";
import { RpcMethods } from "@koecode/koewire";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { KoeStateKeeper, koeState } from "../src/koe/koeState";
import { pauseChange } from "../src/koe/koeSettingsModel";

/*
 * «Pausar a Koe» against two real engines (scripts/real-engines.sh): engine A is the own one, on its Unix socket; engine B a
 * remote one, over TCP with mutual TLS, paired with the token of `koecode pair --json`. The app's code does it,
 * wired as app/src/boot.ts: the Rust core of connections (through koe-conn-bridge), the KoeWire client, the state with Koe's pause per engine (`KoeStateKeeper`), and the change
 * «Pausar a Koe» sends (`koeSettingsModel`). Then another client (`koecode client rpc` on each engine's socket)
 * reads `decision.list`: B has Koe paused; A is as it was.
 */

const protocol = new ProtocolRegistry([CORE_PROTOCOL]);
const describeClient = () => protocol.describe({ deviceName: "Vitest (real engines, sessions)", appVersion: "0.0.0" });

let engines: RealEngines | undefined;
let A: RealEngine;
let B: RealEngine;
let bridge: BridgeTransport | undefined;
let connections: EngineConnections | undefined;
let client: ClientStore | undefined;
let dispatcher: ClientDispatcher;
let stopKeeper: (() => void) | undefined;
let bId: string;
const log: string[] = [];

/** `decision.list` as the engine writes it (snake_case), only what this test reads. */
interface WireDecisions {
  readonly koe_paused: boolean;
}

beforeAll(async () => {
  const binary = bridgeBinary();
  engines = await startEngines(2);
  [A, B] = engines.engines as [RealEngine, RealEngine];

  bridge = BridgeTransport.start({ binary, deviceName: "Vitest (real engines, sessions)" });
  const dialer = new TransportDialer(bridge);
  const logger = (event: string, fields?: Record<string, unknown>) => void log.push(`${new Date().toISOString()} ${event} ${JSON.stringify(fields ?? {})}`);
  const registry = await EngineRegistry.load(new InMemoryEngineStore(), logger);
  // Several engines at once: these tests are about an account with Pro.
  registry.allowSeveral(true);
  registry.setOwnSocket(A.socket);
  const window = await B.pair();
  bId = (await new PairingCoordinator({ registry, dialer, client: describeClient, logger }).pair(window.link)).id;

  connections = EngineConnections.create({ registry, dialer, client: describeClient, deviceRpc: protocol.deviceRpc.answer, logger });
  client = ClientStore.following(connections, registry, { logger, os: hostOs() });
  dispatcher = new ClientDispatcher(client, { logger });
  stopKeeper = new KoeStateKeeper(client, dispatcher).start();
  connections.start();
}, 15 * 60_000);

afterAll(async () => {
  stopKeeper?.();
  connections?.stop();
  client?.close();
  await bridge?.stop();
  await engines?.cleanup();
}, 60_000);

describe("«Pausar a Koe» on two real engines", () => {
  it("pauses Koe on B and resumes it, as another client reads it; A unchanged", async () => {
    onTestFailed(() => console.log(log.join("\n")));
    // Both engines connected, with Koe's pause loaded in the app's one state of each.
    await within(30_000, "both pauses loaded", (s) => s.engines.length === 2 && [OWN_ENGINE_ID, bId].every((id) => koeState(s, id)?.paused !== undefined));
    expect(client!.canCall(bId, RpcMethods.DecisionPause)).toBe(true);
    const aBefore = (await A.rpc<WireDecisions>("decision.list")).koe_paused;
    expect(pausedOf(bId)).toBe(false);

    // The app pauses B, as the switch sends it, followed by B's `decision.paused` in the app's state.
    await send(true);
    await within(10_000, "paused in the app's state", () => pausedOf(bId));
    // Another client of B reads it so.
    expect((await B.rpc<WireDecisions>("decision.list")).koe_paused).toBe(true);
    // A has not changed, as another client and as the app see it.
    expect((await A.rpc<WireDecisions>("decision.list")).koe_paused).toBe(aBefore);
    expect(pausedOf(OWN_ENGINE_ID)).toBe(aBefore);

    // And resumes it.
    await send(false);
    await within(10_000, "resumed in the app's state", () => !pausedOf(bId));
    expect((await B.rpc<WireDecisions>("decision.list")).koe_paused).toBe(false);
  });
});

/** «Pausar a Koe» of engine `engineId` in the app's state. */
function pausedOf(engineId: string): boolean {
  const paused = koeState(client!.state.value, engineId)?.paused;
  if (paused === undefined) throw new Error(`no pause of ${engineId}`);
  return paused;
}

/** `decision.pause` to B, by the dispatcher, as «Pausar a Koe» sends it. */
async function send(paused: boolean): Promise<void> {
  const result = await dispatcher.request(bId, RpcMethods.DecisionPause, pauseChange(paused));
  expect(result.kind, JSON.stringify(result)).toBe("done");
}

/** The first client state that passes `check` within `ms`; fails naming `what`. */
async function within(ms: number, what: string, check: (state: ClientState) => boolean): Promise<ClientState> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    return await Promise.race([
      client!.state.first(check),
      new Promise<never>((_, reject) => {
        timer = setTimeout(() => reject(new Error(`${what}: not within ${ms} ms`)), ms);
      }),
    ]);
  } finally {
    clearTimeout(timer);
  }
}
