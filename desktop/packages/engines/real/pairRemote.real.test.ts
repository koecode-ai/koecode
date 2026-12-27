import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  EngineConnections,
  EngineRegistry,
  InMemoryEngineStore,
  OWN_ENGINE_ID,
  Spki,
  TransportDialer,
  hexToBytes,
} from "@koe/koewire-client";
import { type ClientState, ClientStore, hostOs } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines } from "@koe/testing/real";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { EnginePairing, removeEngine } from "../src/index";
import { CapturingTransport, MACHINE_NAME, containsBytes, describeClient, nodeCertificateProbe, pinEncodings, protocol } from "./support";

/*
 * Pairing a remote engine, reconnecting to it and removing it, against real engines, with the code the app runs: the
 * Rust core of connections (through koe-conn-bridge), the shell's registry, connections and store, and
 * this package's `EnginePairing` and `removeEngine`. Engine A is the own one, on its Unix socket; engine B is a remote
 * one, over TCP with mutual TLS, that opens its pairing windows with `koecode pair --json`. Two apps, each with its own
 * client identity (its own bridge and identity file): the first pairs B by link, the second by PIN. The cases run in
 * order over the same engines.
 */

/** The limit for each pairing, from the user's confirmation to the engine stored. */
const PAIR_MS = 10_000;
/** The limit for an engine that is back to be connected again. */
const RECONNECT_MS = 10_000;

/** One app: its identity, its transport (keeping every frame), its registry and its log. */
interface App {
  readonly name: string;
  readonly identityFile: string;
  readonly store: InMemoryEngineStore;
  bridge: BridgeTransport;
  capture: CapturingTransport;
  registry: EngineRegistry;
  readonly log: string[];
}

interface WireDevice {
  readonly device_id: string;
  readonly name: string;
  readonly connected?: boolean;
}

let engines: RealEngines | undefined;
let A: RealEngine;
let B: RealEngine;
let binary: string;
let dir: string;
const apps: App[] = [];
let first: App;
let second: App;
/** B's id in the registries: its `engine_id`. */
let bId: string;
/** The device each app is on B. */
let firstDevice: string;
let secondDevice: string;
/** The PIN of the second app's window. */
let pin: string;
let connections: EngineConnections | undefined;
let client: ClientStore | undefined;

function loggerOf(app: { log: string[] }) {
  return (event: string, fields?: Record<string, unknown>) => {
    app.log.push(`${new Date().toISOString()} ${event} ${JSON.stringify(fields ?? {})}`);
  };
}

async function makeApp(name: string): Promise<App> {
  const identityFile = join(dir, name, "identity.json");
  const store = new InMemoryEngineStore();
  const log: string[] = [];
  const bridge = BridgeTransport.start({ binary, identityFile, deviceName: name });
  const registry = await EngineRegistry.load(store, loggerOf({ log }));
  // Several engines at once: these tests are about an account with Pro.
  registry.allowSeveral(true);
  registry.setOwnSocket(A.socket);
  const app: App = { name, identityFile, store, bridge, capture: new CapturingTransport(bridge), registry, log };
  apps.push(app);
  return app;
}

function pairingOf(app: App, deviceName: string): EnginePairing {
  return new EnginePairing({
    registry: app.registry,
    dialer: new TransportDialer(app.capture),
    probe: nodeCertificateProbe(),
    client: describeClient(deviceName),
    logger: loggerOf(app),
  });
}

beforeAll(async () => {
  binary = bridgeBinary();
  dir = mkdtempSync(join(tmpdir(), "koe-e5-apps-"));
  engines = await startEngines(2);
  [A, B] = engines.engines as [RealEngine, RealEngine];
  first = await makeApp("first");
  second = await makeApp("second");
}, 15 * 60_000);

afterAll(async () => {
  connections?.stop();
  client?.close();
  for (const app of apps) await app.bridge.stop();
  await engines?.cleanup();
  if (dir !== undefined) rmSync(dir, { recursive: true, force: true });
}, 60_000);

describe("pairing a remote engine against a real one", () => {
  it("by link, the preview shows the name, first address and short fingerprint before anything is sent; paired in < 10 s and B lists the machine", async () => {
    showLogsOnFailure();
    const window = await B.pair();
    const pairing = pairingOf(first, MACHINE_NAME);

    const sentBefore = first.capture.frames.length;
    const preview = pairing.preview(window.link);
    expect(first.capture.frames.length, "the preview sends nothing").toBe(sentBefore);
    expect(preview.name).toBe(B.name);
    expect(preview.host).toBe("127.0.0.1");
    expect(preview.port).toBe(B.port);
    expect(preview.fingerprint).toBe(Spki.shortFingerprint(hexToBytes(window.spki)));
    expect(preview.known).toBeNull();

    const started = Date.now();
    const result = await pairing.pairLink(preview.link);
    const took = Date.now() - started;
    measured(`paired by link in ${took} ms`);
    expect(took).toBeLessThan(PAIR_MS);

    expect(result.kind).toBe("paired");
    expect(result.engine).toMatchObject({ kind: "remote", spkiPin: window.spki, port: B.port, hosts: ["127.0.0.1"] });
    bId = result.engine.id;
    expect(first.registry.get(bId)).toBeDefined();
    expect(first.capture.sentTypes()).toContain("pairing.claim");

    const devices = await B.clientJson<WireDevice[]>("devices");
    const mine = devices.filter((d) => d.name === MACHINE_NAME);
    expect(mine, "B lists the app's device with the machine's name").toHaveLength(1);
    firstDevice = mine[0]!.device_id;
    expect(result.engine.kind === "remote" ? result.engine.deviceId : undefined).toBe(firstDevice);
  });

  it("by PIN with another identity, the TLS certificate's fingerprint first, then CPace; paired in < 10 s with that SPKI pinned", async () => {
    showLogsOnFailure();
    const window = await B.pair();
    pin = window.pin;
    expect(pin).toMatch(/^\d{6}$/);
    const pairing = pairingOf(second, "Second desktop");

    const started = Date.now();
    const pinPairing = await pairing.startPin("127.0.0.1", B.port);
    expect(pinPairing.fingerprint, "the short fingerprint of the certificate seen in TLS").toBe(Spki.shortFingerprint(hexToBytes(window.spki)));
    expect(pinPairing.alreadyPaired).toBe(false);
    expect(pinPairing.engineName).toBe(B.name);
    const result = await pinPairing.claim(pin);
    const took = Date.now() - started;
    measured(`paired by PIN in ${took} ms (probe, connection and CPace)`);
    expect(took).toBeLessThan(PAIR_MS);

    expect(result.kind).toBe("paired");
    expect(result.engine).toMatchObject({ kind: "remote", id: bId, spkiPin: window.spki, port: B.port, hosts: ["127.0.0.1"] });
    const sent = second.capture.sentTypes();
    expect(sent).toContain("pairing.pin_exchange");
    expect(sent).toContain("pairing.pin_confirm");
    expect(sent, "the PIN pairing never claims with a token").not.toContain("pairing.claim");

    const devices = await B.clientJson<WireDevice[]>("devices");
    const theirs = devices.filter((d) => d.name === "Second desktop");
    expect(theirs).toHaveLength(1);
    secondDevice = theirs[0]!.device_id;
    expect(secondDevice).not.toBe(firstDevice);
    expect(devices.map((d) => d.device_id)).toContain(firstDevice);
    // Two client identities: each app is its own device of B.
    expect(await second.bridge.clientIdentitySpki()).not.toBe(await first.bridge.clientIdentitySpki());
  });

  it("the PIN is in no frame captured (either way) and in no log of either app or its core", () => {
    const needles = pinEncodings(pin);
    // The search finds a PIN where there is one.
    for (const needle of needles) expect(containsBytes(Uint8Array.of(0x01, ...needle, 0x02), needle)).toBe(true);
    const frames = apps.flatMap((app) => app.capture.frames);
    expect(frames.length).toBeGreaterThan(0);
    for (const frame of frames) {
      for (const needle of needles) expect(containsBytes(frame.data, needle), `a ${frame.direction} frame of ${frame.engineId} carries the PIN`).toBe(false);
    }
    for (const app of apps) {
      for (const line of app.log) expect(line.includes(pin), `${app.name}'s log: ${line}`).toBe(false);
      expect(app.bridge.stderr.includes(pin), `${app.name}'s core output`).toBe(false);
    }
  });

  it("the first app closes and opens again; with the same identity and registry it reconnects to B by itself, with nothing asked", async () => {
    showLogsOnFailure();
    await first.registry.saved();
    await first.bridge.stop();

    // The app opens again: a new core with the same identity file, the registry loaded from the same store.
    first.bridge = BridgeTransport.start({ binary, identityFile: first.identityFile, deviceName: first.name });
    first.capture = new CapturingTransport(first.bridge);
    first.registry = await EngineRegistry.load(first.store, loggerOf(first));
    first.registry.allowSeveral(true);
    first.registry.setOwnSocket(A.socket);
    expect(first.registry.get(bId)).toMatchObject({ kind: "remote", deviceId: firstDevice });

    const describe = describeClient(MACHINE_NAME);
    connections = EngineConnections.create({
      registry: first.registry,
      dialer: new TransportDialer(first.capture),
      client: describe,
      deviceRpc: protocol.deviceRpc.answer,
      logger: loggerOf(first),
    });
    client = ClientStore.following(connections, first.registry, { logger: loggerOf(first), os: hostOs() });
    const started = Date.now();
    connections.start();
    await within(RECONNECT_MS, "both engines connected", (s) => s.engines.length === 2 && s.engines.every((e) => e.status === "connected"));
    measured(`B connected again ${Date.now() - started} ms after the app opened`);

    expect(connections.get(bId)!.state.value).toMatchObject({ kind: "connected", transport: "tcp" });
    expect(client.state.value.engine(bId)!.state.role).toBe("device");
    expect(first.capture.sentTypes((id) => id === bId).filter((t) => t.startsWith("pairing.")), "nothing claimed again").toEqual([]);
    const devices = await B.clientJson<WireDevice[]>("devices");
    expect(devices.find((d) => d.device_id === firstDevice)?.connected).toBe(true);
  });

  it("removing B tells it (device.unpair), closes its connection and deletes it; B no longer lists the device, and the own engine's state is the same value", async () => {
    showLogsOnFailure();
    const own = client!.state.value.engine(OWN_ENGINE_ID)!.state;

    const removed = await removeEngine(connections!, bId);

    expect(removed.told, "B answered device.unpair").toBe(true);
    expect(first.registry.get(bId)).toBeUndefined();
    await within(5_000, "B gone from the app", (s) => s.engine(bId) === undefined);
    expect(client!.state.value.engine(OWN_ENGINE_ID)!.state, "the own engine's state is the same value").toBe(own);
    expect(client!.state.value.engine(OWN_ENGINE_ID)!.status).toBe("connected");

    const devices = await B.clientJson<WireDevice[]>("devices");
    expect(devices.map((d) => d.device_id)).not.toContain(firstDevice);
    expect(devices.map((d) => d.device_id), "the other identity stays paired").toContain(secondDevice);
  });
});

/** Waits until the app's state passes `check`, up to `ms`. */
async function within(ms: number, what: string, check: (s: ClientState) => boolean): Promise<ClientState> {
  const deadline = Date.now() + ms;
  for (;;) {
    const state = client!.state.value;
    if (check(state)) return state;
    if (Date.now() > deadline) throw new Error(`not within ${ms} ms: ${what}`);
    await new Promise((r) => setTimeout(r, 25));
  }
}

function measured(text: string): void {
  console.info(`[real-engines] ${text}`);
}

function showLogsOnFailure(): void {
  onTestFailed(() => {
    for (const app of apps) {
      console.error(`--- ${app.name}'s log ---\n${app.log.join("\n")}\n--- its core ---\n${app.bridge.stderr}`);
    }
  });
}
