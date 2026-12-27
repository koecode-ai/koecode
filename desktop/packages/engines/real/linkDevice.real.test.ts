import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  EngineConnections,
  EngineRegistry,
  InMemoryEngineStore,
  OWN_ENGINE_ID,
  PairingLink,
  TransportDialer,
} from "@koe/koewire-client";
import { ClientDispatcher, ClientStore, EngineStore, hostOs } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines, withHosts } from "@koe/testing/real";
import { decodeFrame } from "@koecode/koewire";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { EnginePairing, type OwnEngineCalls, PairedDevicesModel, PairingWindowModel, type PairingWindowPhase, ownEngineCalls } from "../src/index";
import { CapturingTransport, CliPhone, describeClient, eventually, nodeCertificateProbe, protocol } from "./support";

/*
 * «Vincular dispositivo» and the paired devices against a real own engine, with the code the app runs: the Rust core
 * (koe-conn-bridge), the shell's connections, store and dispatcher, and this package's
 * `PairingWindowModel` and `PairedDevicesModel` with their own polls. The phones are `koecode client pair` with a
 * client folder of their own (by link and by PIN), and, for the revocation, a second desktop app that stays connected
 * over TCP. The engine is `koecode serve` built from ../engine by the real-engines harness; the cases run in order over it.
 */

/** The limit for a device that pairs with the window open to show in the app. */
const PAIRED_MS = 3_000;
/** The limit for a revocation to close its connection and take it off the list. */
const REVOKED_MS = 5_000;

let engines: RealEngines | undefined;
let A: RealEngine;
let dir: string;
let bridge: BridgeTransport | undefined;
let capture: CapturingTransport;
let connections: EngineConnections | undefined;
let client: ClientStore | undefined;
let calls: OwnEngineCalls;
let pairingWindow: PairingWindowModel;
let devices: PairedDevicesModel;
const phones: CliPhone[] = [];
const log: string[] = [];

/** The second desktop app, the phone that stays connected. */
let phoneBridge: BridgeTransport | undefined;
let phoneCapture: CapturingTransport;
let phoneRegistry: EngineRegistry;
let phoneConnections: EngineConnections | undefined;
const phoneLog: string[] = [];

const logger = (into: string[]) => (event: string, fields?: Record<string, unknown>) => {
  into.push(`${new Date().toISOString()} ${event} ${JSON.stringify(fields ?? {})}`);
};

beforeAll(async () => {
  const binary = bridgeBinary();
  dir = mkdtempSync(join(tmpdir(), "koe-e5-own-"));
  engines = await startEngines(1);
  [A] = engines.engines as [RealEngine];

  bridge = BridgeTransport.start({ binary, identityFile: join(dir, "app", "identity.json"), deviceName: "Vitest (own engine)" });
  capture = new CapturingTransport(bridge);
  const registry = await EngineRegistry.load(new InMemoryEngineStore(), logger(log));
  // Several engines at once: these tests are about an account with Pro.
  registry.allowSeveral(true);
  registry.setOwnSocket(A.socket);
  const describeApp = describeClient("Vitest (own engine)");
  connections = EngineConnections.create({ registry, dialer: new TransportDialer(capture), client: describeApp, deviceRpc: protocol.deviceRpc.answer, logger: logger(log) });
  client = ClientStore.following(connections, registry, { logger: logger(log), os: hostOs() });
  const dispatcher = new ClientDispatcher(client, { logger: logger(log) });
  calls = ownEngineCalls(dispatcher);
  pairingWindow = new PairingWindowModel(calls, { logger: logger(log) });
  devices = new PairedDevicesModel(calls, { logger: logger(log) });
  connections.start();
  await eventually(() => expect(client!.state.value.engine(OWN_ENGINE_ID)?.status).toBe("connected"), 10_000);

  phoneBridge = BridgeTransport.start({ binary, identityFile: join(dir, "phone", "identity.json"), deviceName: "Desktop phone" });
  phoneCapture = new CapturingTransport(phoneBridge);
  phoneRegistry = await EngineRegistry.load(new InMemoryEngineStore(), logger(phoneLog));
  // Several engines at once: these tests are about an account with Pro.
  phoneRegistry.allowSeveral(true);
}, 15 * 60_000);

afterAll(async () => {
  phoneConnections?.stop();
  connections?.stop();
  client?.close();
  await phoneBridge?.stop();
  await bridge?.stop();
  for (const phone of phones) phone.cleanup();
  await engines?.cleanup();
  if (dir !== undefined) rmSync(dir, { recursive: true, force: true });
}, 60_000);

describe("linking devices to a real own engine", () => {
  it("`koecode client pair <link>` with the window open is seen as paired in < 3 s; the window closed with it, so no pairing.close", async () => {
    showLogOnFailure();
    const closesBefore = closesSent();
    const release = pairingWindow.hold();
    try {
      const window = await openWindow();
      expect(window.pin).toMatch(/^\d{6}$/);
      expect(window.port).toBe(A.port);
      expect(() => PairingLink.parse(window.link)).not.toThrow();

      const phone = newPhone("Phone by link");
      const paired = await phone.pairLink(withHosts(window.link, ["127.0.0.1"]));
      expect(paired.code, paired.stderr).toBe(0);
      const at = Date.now();
      await phaseWithin(PAIRED_MS, (p) => p.kind === "paired" && p.deviceName === "Phone by link");
      measured(`paired by link, seen ${Date.now() - at} ms after the CLI ended`);
    } finally {
      release();
    }
    await settle();
    expect(closesSent() - closesBefore, "a window used by a device is not closed again").toBe(0);
    await devices.refresh();
    expect(devices.view.value.devices.map((d) => d.name)).toContain("Phone by link");
  });

  it("`koecode client pair --host … --pin …` with a new window is seen as paired in < 3 s", async () => {
    showLogOnFailure();
    const release = pairingWindow.hold();
    try {
      const window = await openWindow();
      const phone = newPhone("Phone by PIN");
      const paired = await phone.pairPin("127.0.0.1", A.port, window.pin);
      expect(paired.code, paired.stderr).toBe(0);
      const at = Date.now();
      await phaseWithin(PAIRED_MS, (p) => p.kind === "paired" && p.deviceName === "Phone by PIN");
      measured(`paired by PIN, seen ${Date.now() - at} ms after the CLI ended`);
    } finally {
      release();
    }
    await devices.refresh();
    expect(devices.view.value.devices.map((d) => d.name)).toEqual(expect.arrayContaining(["Phone by link", "Phone by PIN"]));
  });

  it("closing the window without pairing sends one pairing.close, and a later `koecode client pair` with its link fails pairing_closed", async () => {
    showLogOnFailure();
    const closesBefore = closesSent();
    const release = pairingWindow.hold();
    let link: string;
    try {
      link = (await openWindow()).link;
    } finally {
      release();
      release(); // A second call of the same release does nothing.
    }
    await eventually(() => expect(closesSent() - closesBefore).toBe(1), 3_000);
    await settle();
    expect(closesSent() - closesBefore, "exactly one pairing.close").toBe(1);
    expect(pairingWindow.phase.value.kind).toBe("idle");

    const late = await newPhone("Phone too late").pairLink(withHosts(link, ["127.0.0.1"]));
    expect(late.code).not.toBe(0);
    expect(late.stderr).toContain("pairing_closed");
  });

  it("revoking a connected device closes its connection with `revoked` and takes it off the list in < 5 s", async () => {
    showLogOnFailure();
    // The phone that stays connected: another desktop app, paired by link with the window of «Vincular dispositivo».
    const release = pairingWindow.hold();
    let engineId: string;
    try {
      const window = await openWindow();
      const pairing = new EnginePairing({
        registry: phoneRegistry,
        dialer: new TransportDialer(phoneCapture),
        probe: nodeCertificateProbe(),
        client: describeClient("Desktop phone"),
        logger: logger(phoneLog),
      });
      const result = await pairing.pairLink(pairing.preview(withHosts(window.link, ["127.0.0.1"])).link);
      expect(result.kind).toBe("paired");
      engineId = result.engine.id;
      await phaseWithin(PAIRED_MS, (p) => p.kind === "paired" && p.deviceName === "Desktop phone");
    } finally {
      release();
    }
    phoneConnections = EngineConnections.create({
      registry: phoneRegistry,
      dialer: new TransportDialer(phoneCapture),
      client: describeClient("Desktop phone"),
      deviceRpc: protocol.deviceRpc.answer,
      logger: logger(phoneLog),
    });
    phoneConnections.start();
    await eventually(() => expect(phoneConnections!.get(engineId)?.state.value.kind).toBe("connected"), 10_000);

    const phone = new EngineStore(phoneConnections.get(engineId)!);
    const releaseList = devices.hold();
    try {
      expect(phone.snapshot.value.history?.path.transport).toBe("tcp");
      await eventually(() => expect(devices.view.value.devices.find((d) => d.name === "Desktop phone")?.connected).toBe(true), 5_000);
      const device = devices.view.value.devices.find((d) => d.name === "Desktop phone")!;

      const at = Date.now();
      await devices.revoke(device.deviceId);
      expect(devices.view.value.failure).toBeNull();
      await eventually(() => {
        expect(receivedClose(engineId), "the engine closed the phone's connection").toBe("revoked");
        expect(phoneConnections!.get(engineId)?.state.value.kind).not.toBe("connected");
        expect(devices.view.value.devices.map((d) => d.deviceId)).not.toContain(device.deviceId);
      }, REVOKED_MS);
      measured(`revoked: connection closed and off the list ${Date.now() - at} ms after device.revoke`);

      // «Desvincular todos»: the CLI phones too; they can no longer reach the engine.
      await devices.revokeAll();
      expect(devices.view.value.devices).toEqual([]);
      const info = await phones[0]!.run("info", "--engine", A.name);
      expect(info.code, "a revoked phone is refused").not.toBe(0);
      expect(phone.snapshot.value.history?.path.transport).toBe("tcp");
      expect(phone.snapshot.value.history?.lostAt).toBeTypeOf("number");
    } finally {
      phone.close();
      releaseList();
    }
  });
});

function newPhone(name: string): CliPhone {
  const phone = new CliPhone(engines!.bin, name);
  phones.push(phone);
  return phone;
}

function closesSent(): number {
  return capture.sentTypes((id) => id === OWN_ENGINE_ID).filter((t) => t === "pairing.close").length;
}

/** The code of the last `close` frame the engine sent on the phone's connection to `engineId`, if any. */
function receivedClose(engineId: string): string | undefined {
  let reason: string | undefined;
  for (const frame of phoneCapture.frames) {
    if (frame.direction !== "in" || frame.engineId !== engineId) continue;
    const decoded = decodeFrame(frame.data);
    if (decoded.ok && decoded.frame.message.type === "close") reason = decoded.frame.message.code;
  }
  return reason;
}

/** Waits for the window to open and gives it. */
async function openWindow() {
  await phaseWithin(10_000, (p) => p.kind === "open");
  return pairingWindow.window!;
}

async function phaseWithin(ms: number, check: (phase: PairingWindowPhase) => boolean): Promise<void> {
  await eventually(() => expect(check(pairingWindow.phase.value), JSON.stringify(pairingWindow.phase.value)).toBe(true), ms, 25);
}

/** Lets the calls on their way arrive. */
function settle(): Promise<void> {
  return new Promise((r) => setTimeout(r, 1_500));
}

function measured(text: string): void {
  console.info(`[real-engines] ${text}`);
}

function showLogOnFailure(): void {
  onTestFailed(() => {
    console.error(`--- app log ---\n${log.join("\n")}\n--- its core ---\n${bridge?.stderr ?? ""}`);
    console.error(`--- phone app log ---\n${phoneLog.join("\n")}\n--- its core ---\n${phoneBridge?.stderr ?? ""}`);
  });
}
