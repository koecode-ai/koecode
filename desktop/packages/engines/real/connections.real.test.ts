import { join } from "node:path";
import {
  CORE_PROTOCOL, EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, ProtocolRegistry, TransportDialer,
} from "@koe/koewire-client";
import { ClientDispatcher, ClientStore } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, startEngines } from "@koe/testing/real";
import { expect, it } from "vitest";
import { EnginePairing, PairingWindowModel, ownEngineCalls } from "../src/index";
import { eventually, nodeCertificateProbe } from "./support";

const protocol = new ProtocolRegistry([CORE_PROTOCOL]);
const logger = () => {};

async function desktop(engine: RealEngine, binary: string, root: string, cleanup: (() => Promise<void>)[]) {
  const registry = await EngineRegistry.load(new InMemoryEngineStore(), logger);
  registry.allowSeveral(true);
  registry.setOwnSocket(engine.socket);
  const bridge = BridgeTransport.start({ binary, identityFile: join(root, engine.name, "identity.json"), deviceName: engine.name });
  cleanup.push(() => bridge.stop());
  const dialer = new TransportDialer(bridge);
  const client = () => protocol.describe({ deviceName: engine.name, appVersion: "0.0.0" });
  const connections = EngineConnections.create({ registry, dialer, client, deviceRpc: protocol.deviceRpc.answer, logger });
  const stores = ClientStore.following(connections, registry, { logger });
  const dispatcher = new ClientDispatcher(stores, { logger });
  const window = new PairingWindowModel(ownEngineCalls(dispatcher, stores.onEvent.bind(stores)), { logger });
  const pairing = new EnginePairing({ registry, dialer, client, logger, probe: nodeCertificateProbe(), forwards: connections.forwards });
  cleanup.push(async () => {
    connections.stop();
    stores.close();
  });
  connections.start();
  await eventually(() => expect(stores.store(OWN_ENGINE_ID)?.settings.state.value.can.direct).toBe(true), 10_000);
  return { own: stores.store(OWN_ENGINE_ID)!, stores, window, pairing };
}

it("shares confirmed settings across socket and paired device, from a real tunnel-only window", async () => {
  const binary = bridgeBinary();
  const engines = await startEngines(2, { env: { ...process.env, KOE_REAL_DERP: "local" } });
  const cleanup: (() => Promise<void>)[] = [];
  try {
    const host = await desktop(engines.engines[0]!, binary, engines.root, cleanup);
    const guest = await desktop(engines.engines[1]!, binary, engines.root, cleanup);
    const local = host.own.settings;
    const read = () => local.state.value;
    expect(host.own.snapshot.value.history?.path.transport).toBe("unix");
    expect(read().remote?.relayFixed).toBe(true);
    expect(await local.edit({ kind: "relay", relay: { kind: "none" } })).toEqual({ kind: "lost" });
    expect(await local.edit({ kind: "remote", enabled: false })).toBeNull();
    expect(await local.edit({ kind: "direct", enabled: false })).toBeNull();
    expect(read().direct?.addresses).toEqual([]);
    expect(read().remote?.enabled).toBe(false);

    // The local relay starts on demand. Use the same link as the QR, with no host substitution.
    const release = host.window.hold();
    cleanup.push(async () => release());
    await eventually(() => expect(host.window.phase.value.kind).toBe("failed"), 10_000);
    expect(host.window.window).toBeNull();
    expect(await local.edit({ kind: "remote", enabled: true })).toBeNull();
    await eventually(() => expect(host.window.phase.value.kind).toBe("open"), 15_000);
    const first = host.window.window!;
    expect(first.pin.length).toBe(0);
    expect(first.remoteAccess).toBe(true);
    expect(await local.edit({ kind: "rotate" })).toBeNull();
    await eventually(() => {
      expect(host.window.window?.remoteAccess).toBe(true);
      expect(host.window.window === first).toBe(false);
      expect(host.window.window?.link === first.link).toBe(false);
    }, 20_000);
    const preview = guest.pairing.preview(host.window.window!.link);
    expect(preview.host).toBeNull();
    expect(preview.remoteAccess).toBe(true);
    const result = await guest.pairing.pairLink(preview.link);
    expect(result.kind).toBe("paired");
    await eventually(() => expect(host.window.phase.value.kind).toBe("paired"), 5_000);
    release();
    const id = result.engine.id;
    await eventually(() => expect(guest.stores.store(id)?.settings.state.value.can.direct).toBe(true), 10_000);
    const device = guest.stores.store(id)!;
    const paired = device.settings;
    await device.refreshPath();
    expect(device.snapshot.value.history?.path).toMatchObject({ transport: "forward", peer: expect.stringMatching(/^(direct|relay)$/) });
    expect(paired.state.value.direct?.enabled).toBe(false);
    expect(paired.state.value.remote?.relay).toEqual(read().remote?.relay);

    expect(await local.edit({ kind: "address", additionalAddress: "office.example" })).toBeNull();
    await eventually(() => expect(paired.state.value.direct?.additionalAddress).toBe("office.example"), 5_000);
    expect(await paired.edit({ kind: "address", additionalAddress: "127.0.0.1" })).toEqual({ kind: "rejected", code: "invalid_params" });
    expect(paired.state.value.direct?.additionalAddress).toBe("office.example");
    expect(read().direct?.additionalAddress).toBe("office.example");
    expect(await paired.edit({ kind: "address", additionalAddress: "lab.example:9080" })).toBeNull();
    await eventually(() => expect(read().direct?.additionalAddress).toBe("lab.example:9080"), 5_000);
    expect(await paired.edit({ kind: "direct", enabled: true })).toBeNull();
    await eventually(() => expect(read().direct?.tcp.state).toBe("listening"), 5_000);
    expect(read().direct?.addresses).toEqual(paired.state.value.direct?.addresses);
    expect(await local.edit({ kind: "address", additionalAddress: "" })).toBeNull();
    await eventually(() => expect(paired.state.value.direct?.additionalAddress).toBe(""), 5_000);
    expect(await paired.edit({ kind: "direct", enabled: false })).toBeNull();
    await eventually(() => expect(read().direct?.addresses).toEqual([]), 5_000);
    expect(await paired.edit({ kind: "remote", enabled: false })).toBeNull();
    await eventually(() => expect(read().remote?.enabled).toBe(false), 5_000);
    await eventually(() => expect(device.snapshot.value.history?.lostAt).toBeTypeOf("number"), 10_000);
    expect(device.snapshot.value.history?.path.transport).toBe("forward");
    expect(read().online).toBe(true);
  } finally {
    try {
      for (const stop of cleanup.reverse()) await stop();
    } finally {
      await engines.cleanup();
    }
  }
}, 15 * 60_000);
