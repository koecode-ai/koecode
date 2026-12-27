import { CORE_PROTOCOL, EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, ProtocolRegistry, TransportDialer } from "@koe/koewire-client";
import { ClientDispatcher, type ClientState, ClientStore, hostOs } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines } from "@koe/testing/real";
import { RpcMethods } from "@koecode/koewire";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { EngineNames } from "../src/index";

/*
 * Renaming the engine against a real own engine, with the code the app runs: the Rust core
 * (koe-conn-bridge), the shell's connections, store and dispatcher, and this package's `EngineNames`. `engine.rename` as Settings › Engines sends it changes the name; the engine's
 * `engine.changed` renames it in the registry and in every engine view without reconnecting; a name the engine
 * refuses comes back with `engine_name_invalid`.
 */

const protocol = new ProtocolRegistry([CORE_PROTOCOL]);
const describeClient = () => protocol.describe({ deviceName: "Vitest (real engine, rename)", appVersion: "0.0.0" });

let engines: RealEngines | undefined;
let A: RealEngine;
let bridge: BridgeTransport | undefined;
let registry: EngineRegistry;
let connections: EngineConnections | undefined;
let client: ClientStore | undefined;
let dispatcher: ClientDispatcher;
let names: EngineNames | undefined;
const log: string[] = [];

beforeAll(async () => {
  engines = await startEngines(1);
  [A] = engines.engines as [RealEngine];
  bridge = BridgeTransport.start({ binary: bridgeBinary(), deviceName: "Vitest (real engine, rename)" });
  const logger = (event: string, fields?: Record<string, unknown>) => void log.push(`${new Date().toISOString()} ${event} ${JSON.stringify(fields ?? {})}`);
  registry = await EngineRegistry.load(new InMemoryEngineStore(), logger);
  registry.setOwnSocket(A.socket);
  connections = EngineConnections.create({ registry, dialer: new TransportDialer(bridge), client: describeClient, deviceRpc: protocol.deviceRpc.answer, logger });
  client = ClientStore.following(connections, registry, { logger, os: hostOs() });
  dispatcher = new ClientDispatcher(client, { logger });
  names = new EngineNames(registry, (engineId, handler) => client!.onEvent(engineId, handler), logger);
  connections.start();
}, 15 * 60_000);

afterAll(async () => {
  names?.dispose();
  connections?.stop();
  client?.close();
  await bridge?.stop();
  await engines?.cleanup();
}, 60_000);

describe("renaming the engine on a real engine", () => {
  it("engine.rename changes the name everywhere in the app without reconnecting", async () => {
    onTestFailed(() => console.log(log.join("\n")));
    const before = await within(30_000, "the engine connected", (s) => engineOf(s) !== undefined);
    const host = engineOf(before)!.host;
    const original = host.kind === "connected" ? host.info.engine.engineName : "";
    expect(registry.own.name).toBe(original);

    // Only the event renames it here: the answer is not applied, so the test sees `engine.changed` reach the registry.
    const result = await dispatcher.request(OWN_ENGINE_ID, RpcMethods.EngineRename, { name: "  Vitest Workbench  " });
    expect(result.kind === "done" ? result.value.engine.engineName : result).toBe("Vitest Workbench");
    const after = await within(10_000, "the new name in the app's state", (s) => engineOf(s)?.name === "Vitest Workbench");
    expect(registry.own.name).toBe("Vitest Workbench");
    expect(engineOf(after)!.host, "the same connection").toBe(host);

    // The engine keeps it: a fresh read says so.
    const info = await dispatcher.request(OWN_ENGINE_ID, RpcMethods.EngineInfo, {});
    expect(info.kind === "done" ? info.value.engine.engineName : info).toBe("Vitest Workbench");
  });

  it("a name the engine refuses comes back with engine_name_invalid and changes nothing", async () => {
    onTestFailed(() => console.log(log.join("\n")));
    const result = await dispatcher.request(OWN_ENGINE_ID, RpcMethods.EngineRename, { name: "x".repeat(65) });
    expect(result.kind).toBe("failed");
    if (result.kind === "failed" && result.error.kind === "remote") {
      expect(result.error.code).toBe("invalid_params");
      expect(result.error.error?.detail?.code).toBe("engine_name_invalid");
    } else {
      throw new Error(`expected the engine's refusal, got ${JSON.stringify(result)}`);
    }
    expect(registry.own.name).toBe("Vitest Workbench");
  });
});

function engineOf(state: ClientState) {
  return state.engines.find((engine) => engine.engineId === OWN_ENGINE_ID && engine.isConnected);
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
