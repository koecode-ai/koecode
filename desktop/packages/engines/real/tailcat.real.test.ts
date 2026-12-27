import { createHash } from "node:crypto";
import { mkdtempSync, readFileSync, readdirSync, rmSync, statSync } from "node:fs";
import { connect as tcpConnect } from "node:net";
import { networkInterfaces, tmpdir } from "node:os";
import { join } from "node:path";
import {
  CORE_PROTOCOL,
  DESKTOP_APP_HEADERS,
  EngineConnections,
  EngineRegistry,
  InMemoryEngineStore,
  OWN_ENGINE_ID,
  KoeWireSession,
  ProtocolRegistry,
  SessionContinuity,
  TransportDialer,
  call,
} from "@koe/koewire-client";
import { EngineStore } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines, withHosts } from "@koe/testing/real";
import { RpcMethods } from "@koecode/koewire";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { EnginePairing, removeEngine } from "../src/index";
import { CapturingTransport, MACHINE_NAME, nodeCertificateProbe } from "./support";

/*
 * Remote access (Tailcat) against real engines, without the Internet: the harness starts a DERP relay of its own on
 * 127.0.0.1 (KOE_REAL_DERP=local) and every engine uses it. Engine 1 is the app's own engine (its Unix socket);
 * engines 2 and 3 are remote ones. The app runs the code it ships: the Rust core (koe-conn-bridge), the registry,
 * the connections with the own engine's forwards, `EnginePairing` and route learning.
 *
 * If the relay cannot be used (remote access does not reach «running»), the test says so and only the part on the
 * LAN runs.
 */

/** TEST-NET-1 (RFC 5737): an address nothing answers, so a link with it can only pair through remote access. */
const TEST_NET = "192.0.2.1";
const PAIR_MS = 10_000;
const RECONNECT_MS = 10_000;
const OWN_RESTART_MS = 30_000;
const RUNNING_MS = 45_000;

const protocol = new ProtocolRegistry([CORE_PROTOCOL]);
const describeClient = () => protocol.describe({ deviceName: MACHINE_NAME, appVersion: "0.0.0" });

interface RemoteStatusWire {
  readonly status: { readonly enabled: boolean; readonly state: string; readonly address?: string };
}
/** A device as `devices` (the CLI) prints it. */
interface WireDevice {
  readonly device_id: string;
  readonly name: string;
  readonly connected?: boolean;
  readonly route?: string;
}

let engines: RealEngines | undefined;
let own: RealEngine;
let E2: RealEngine;
let E3: RealEngine;
let binary: string;
let dir: string;
let identityFile: string;
const store = new InMemoryEngineStore();
const log: string[] = [];
let bridge: BridgeTransport | undefined;
const bridgeOutputs: string[] = [];
let capture: CapturingTransport;
let registry: EngineRegistry;
let connections: EngineConnections | undefined;
let relayUsable = false;
/** The secrets that must be in no log: every link's token and every remote access address seen. */
const secrets = new Set<string>();
let e2Id: string;
let e3Id: string;

const logger = (event: string, fields?: Record<string, unknown>) => {
  log.push(`${new Date().toISOString()} ${event} ${JSON.stringify(fields ?? {})}`);
};

function linkParam(link: string, name: string): string | undefined {
  const query = link.slice(link.indexOf("?") + 1);
  return new URLSearchParams(query).get(name) ?? undefined;
}

function withParam(link: string, name: string, value: string): string {
  const at = link.indexOf("?");
  const parts = link
    .slice(at + 1)
    .split("&")
    .filter((part) => !part.startsWith(`${name}=`));
  return `${link.slice(0, at)}?${[...parts, `${name}=${value}`].join("&")}`;
}

function remember(link: string): void {
  for (const name of ["t", "tc"]) {
    const value = linkParam(link, name);
    if (value !== undefined) secrets.add(value);
  }
}

async function remoteStatus(engine: RealEngine): Promise<RemoteStatusWire["status"]> {
  return (await engine.rpc<RemoteStatusWire>("remote.status")).status;
}

async function until<T>(ms: number, what: string, check: () => T | undefined | null | false | Promise<T | undefined | null | false>): Promise<T> {
  const deadline = Date.now() + ms;
  for (;;) {
    const value = await check();
    if (value !== undefined && value !== null && value !== false) return value;
    if (Date.now() > deadline) throw new Error(`not within ${ms} ms: ${what}`);
    await new Promise((r) => setTimeout(r, 50));
  }
}

async function remoteRunning(engine: RealEngine, ms = RUNNING_MS): Promise<boolean> {
  try {
    await until(ms, `${engine.name}'s remote access running`, async () => (await remoteStatus(engine)).state === "running");
    return true;
  } catch {
    return false;
  }
}

/** The node key `engine` bound to the device whose certificate hashes to `identity` (its trusted_devices.json). */
function appDeviceNodeKey(engine: RealEngine, identity: string): string | undefined {
  const files = [engine.dataDir, engine.home].flatMap((root) => findFiles(root, "trusted_devices.json"));
  for (const file of files) {
    const { devices } = JSON.parse(readFileSync(file, "utf8")) as { devices: { certificate_der: string; node_key?: string }[] };
    const device = devices.find((d) => createHash("sha256").update(Buffer.from(d.certificate_der, "base64")).digest("hex") === identity);
    if (device !== undefined) return device.node_key;
  }
  return undefined;
}

function findFiles(root: string, name: string, depth = 4): string[] {
  let entries: string[];
  try {
    entries = readdirSync(root);
  } catch {
    return [];
  }
  return entries.flatMap((entry) => {
    const path = join(root, entry);
    if (entry === name) return [path];
    return depth > 0 && statSync(path, { throwIfNoEntry: false })?.isDirectory() === true ? findFiles(path, name, depth - 1) : [];
  });
}

async function devicesSeenBy(engine: RealEngine) {
  const id = `devices-of-${engine.name}`;
  const channel = await new TransportDialer(bridge!).dial(id, { kind: "unix", path: engine.socket }, { headers: DESKTOP_APP_HEADERS });
  const session = await KoeWireSession.open(channel, { client: describeClient(), mode: "paired", continuity: new SessionContinuity(), engineId: id });
  try {
    return (await call(session, RpcMethods.DeviceList, {}, 10_000)).devices;
  } finally {
    session.close();
  }
}

/** Starts the app: a core with the same identity, the registry from the same store, its connections and addresses. */
async function openApp(): Promise<void> {
  bridge = BridgeTransport.start({ binary, identityFile, deviceName: "tailcat" });
  capture = new CapturingTransport(bridge);
  registry = await EngineRegistry.load(store, logger);
  // Several engines at once: these tests are about an account with Pro.
  registry.allowSeveral(true);
  registry.setOwnSocket(own.socket);
  connections = EngineConnections.create({ registry, dialer: new TransportDialer(capture), client: describeClient, deviceRpc: protocol.deviceRpc.answer, logger });
  connections.start();
  await until(RECONNECT_MS, "the own engine connected", () => connections!.get(OWN_ENGINE_ID)?.state.value.kind === "connected");
}

async function closeApp(): Promise<void> {
  connections?.stop();
  await registry.saved();
  if (bridge !== undefined) {
    await bridge.stop();
    bridgeOutputs.push(bridge.stderr);
  }
}

function pairing(): EnginePairing {
  return new EnginePairing({
    registry,
    dialer: new TransportDialer(capture),
    probe: nodeCertificateProbe(),
    client: describeClient,
    logger,
    forwards: connections!.forwards,
  });
}

function pairByText(link: string) {
  const p = pairing();
  return p.pairLink(p.preview(link).link);
}

function stateOf(id: string) {
  return connections!.get(id)?.state.value;
}

beforeAll(async () => {
  binary = bridgeBinary();
  dir = mkdtempSync(join(tmpdir(), "koe-tc-apps-"));
  identityFile = join(dir, "identity.json");
  engines = await startEngines(3, { env: { ...process.env, KOE_REAL_DERP: "local" } });
  [own, E2, E3] = engines.engines as [RealEngine, RealEngine, RealEngine];
  // An unpaired engine keeps its tunnel idle until a pairing window opens.
  await Promise.all([own, E2, E3].map(engine => engine.pair()));
  const ready = await Promise.all([own, E2, E3].map((engine) => remoteRunning(engine)));
  relayUsable = ready.every(Boolean);
  if (!relayUsable) {
    console.warn(`[real-engines] the local DERP relay is not usable (remote access running: ${ready.join(", ")}): only the LAN part runs`);
  } else {
    measured(`local relay ${JSON.stringify((engines as unknown as { relay?: string }).relay ?? "up")}; remote access running on all three engines`);
  }
  await openApp();
}, 15 * 60_000);

afterAll(async () => {
  await closeApp().catch(() => {});
  await engines?.cleanup();
  if (dir !== undefined) rmSync(dir, { recursive: true, force: true });
}, 60_000);

describe("remote access with a local relay", () => {
  it("turning remote access off and on: pairing.open stops carrying tc and then carries the same one", async (ctx) => {
    if (!relayUsable) return ctx.skip();
    const before = await E3.pair();
    remember(before.originalLink);
    const tc = linkParam(before.originalLink, "tc");
    expect(tc, "the link carries tc while remote access runs").toBeDefined();

    await E3.rpc("remote.set", { enabled: false });
    await until(10_000, "off", async () => !(await remoteStatus(E3)).enabled);
    const off = await E3.pair();
    remember(off.originalLink);
    expect(linkParam(off.originalLink, "tc"), "no tc while off").toBeUndefined();

    await E3.rpc("remote.set", { enabled: true });
    expect(await remoteRunning(E3), "running again").toBe(true);
    const on = await E3.pair();
    remember(on.originalLink);
    expect(linkParam(on.originalLink, "tc"), "the same address back").toBe(tc);
  });

  it("pairs by a link whose hosts answer nothing (TEST-NET) only through remote access, in < 10 s, and keeps tc", async (ctx) => {
    if (!relayUsable) return ctx.skip();
    showLogsOnFailure();
    const window = await E2.pair();
    remember(window.originalLink);
    const link = withHosts(window.originalLink, [TEST_NET]);
    const p = pairing();
    const sent = capture.frames.length;
    const preview = p.preview(link);
    expect(capture.frames.length, "the preview sends nothing").toBe(sent);
    expect(preview.remoteAccess).toBe(true);

    const started = Date.now();
    const result = await p.pairLink(preview.link);
    const took = Date.now() - started;
    measured(`paired through remote access in ${took} ms`);
    expect(took).toBeLessThan(PAIR_MS);
    expect(result.kind).toBe("paired");
    e2Id = result.engine.id;
    expect(result.engine).toMatchObject({ kind: "remote", spkiPin: window.spki, hosts: [TEST_NET] });
    expect(result.engine.kind === "remote" ? result.engine.tailcat : undefined).toBe(linkParam(window.originalLink, "tc"));
    expect(capture.sentTypes((id) => id === OWN_ENGINE_ID), "a forward asked of the own engine").toContain("remote.forward");

    await until(RECONNECT_MS, "E2 connected through the forward", () => {
      const s = stateOf(e2Id);
      return s?.kind === "connected" && s.transport === "forward";
    });
    const engine = new EngineStore(connections!.get(e2Id)!);
    try {
      await engine.refreshPath();
      const path = engine.snapshot.value.history?.path;
      expect(path).toEqual({ transport: "forward", peer: expect.stringMatching(/^(direct|relay)$/) });
      if (path?.transport === "forward") measured(`local forward path: ${path.peer}`);
    } finally {
      engine.close();
    }
    const devices = await devicesSeenBy(E2);
    const route = devices.find((d) => d.connected === true)?.route;
    measured(`E2 sees the app's route as ${route}`);
    expect(route, "E2 sees the app through remote access").toMatch(/^tailcat_(direct|relay)$/);

    // The forward named the app (the SHA-256 of its certificate), and E2 bound the app's device
    // to that identity's own key, the one `remote.forward_key` gives, not to a key shared with other local clients.
    const identity = await bridge!.clientCertificateSha256();
    expect(identity).toMatch(/^[0-9a-f]{64}$/);
    const { node_key: forwardKey } = await own.rpc<{ node_key: string }>("remote.forward_key", { identity });
    expect(appDeviceNodeKey(E2, identity), "E2 holds the app's own forward key").toBe(forwardKey);
  });

  it("the app closes and opens again (the window closed): it reconnects to E2 through remote access by itself", async (ctx) => {
    if (!relayUsable) return ctx.skip();
    showLogsOnFailure();
    await closeApp();
    const started = Date.now();
    await openApp();
    await until(RECONNECT_MS, "E2 connected again", () => {
      const s = stateOf(e2Id);
      return s?.kind === "connected" && s.transport === "forward";
    });
    measured(`E2 connected again through the forward ${Date.now() - started} ms after the app opened`);
    const asked = capture.firstSentAt("remote.forward", (id) => id === OWN_ENGINE_ID, started);
    expect(asked, "a forward asked of the own engine").toBeDefined();
    measured(`its forward asked for ${asked! - started} ms after the app opened`);
    expect(asked! - started, "the forward asked for within 1 s").toBeLessThanOrEqual(1_000);
    expect(capture.sentTypes((id) => id === e2Id).filter((t) => t.startsWith("pairing.")), "nothing claimed again").toEqual([]);
  });

  it("the own engine restarts: the forwards are asked again and E2 is back in < 30 s", async (ctx) => {
    if (!relayUsable) return ctx.skip();
    showLogsOnFailure();
    await own.stop();
    await own.start();
    const started = Date.now();
    await until(OWN_RESTART_MS, "E2 back after the own engine restarted", () => {
      const s = stateOf(e2Id);
      return connections!.get(OWN_ENGINE_ID)?.state.value.kind === "connected" && s?.kind === "connected" && s.transport === "forward";
    });
    measured(`E2 back ${Date.now() - started} ms after the own engine started again`);
  });

  it("E2 restarts while a page of it is wanted: it is back through a forward in < 30 s", async (ctx) => {
    if (!relayUsable) return ctx.skip();
    showLogsOnFailure();
    const page = connections!.tunnels.want(e2Id);
    try {
      await page.routed();
      const before = connections!.get(e2Id)!.session.value;
      await E2.stop();
      await E2.start();
      const started = Date.now();
      await until(OWN_RESTART_MS, "E2 back after it restarted", () => {
        const s = stateOf(e2Id);
        return s?.kind === "connected" && s.transport === "forward" && connections!.get(e2Id)!.session.value !== before;
      });
      measured(`E2 back ${Date.now() - started} ms after it started again`);
    } finally {
      page.release();
    }
  });

  it("pairs E3 on the LAN with tc in its link; then 10 of 10 dials win on the LAN without a forward asked", async () => {
    showLogsOnFailure();
    const window = await E3.pair();
    remember(window.originalLink);
    const result = await pairByText(window.link);
    expect(result.kind).toBe("paired");
    e3Id = result.engine.id;
    expect(result.engine).toMatchObject({ kind: "remote", hosts: ["127.0.0.1"] });

    const dialer = new TransportDialer(capture);
    const before = capture.sentTypes(id => id === OWN_ENGINE_ID).filter(t => t === "remote.forward").length;
    for (let i = 0; i < 10; i++) {
      const channel = await dialer.dialCandidate(`lan-${i}`, { kind: "direct", host: "127.0.0.1", port: E3.port }, window.spki).opened;
      expect(channel.transport).toBe("tcp");
      channel.close();
    }
    expect(capture.sentTypes(id => id === OWN_ENGINE_ID).filter(t => t === "remote.forward")).toHaveLength(before);
  });

  it("a link with E3's fp and E2's tc fails with spki_mismatch and sends no pairing.claim", async (ctx) => {
    if (!relayUsable) return ctx.skip();
    showLogsOnFailure();
    const a = await E3.pair();
    const b = await E2.pair();
    remember(a.originalLink);
    remember(b.originalLink);
    const link = withParam(withHosts(a.originalLink, []), "tc", linkParam(b.originalLink, "tc")!);
    const claimsBefore = capture.sentTypes().filter((t) => t === "pairing.claim").length;
    const pairingFrames = () => capture.sentTypes((id) => id.startsWith("pairing:")).length;
    const pairingFramesBefore = pairingFrames();
    const forgetE3 = registry.get(e3Id);
    // E3 is paired already: the attack is tried by an app that does not know it.
    if (forgetE3 !== undefined) await removeEngine(connections!, e3Id);
    e3Id = "";
    const storedBefore = JSON.stringify(registry.engines);

    const error = await pairByText(link).then(
        () => null,
        (e: unknown) => e,
      );
    expect(error, "the pairing fails").not.toBeNull();
    // The core's spki_mismatch is the app's pin_rejected (ConnectionError).
    expect((error as { kind?: string }).kind).toBe("pin_rejected");
    expect(capture.sentTypes().filter((t) => t === "pairing.claim").length, "no pairing.claim, no token").toBe(claimsBefore);
    // TLS fails on the pin before the session starts: not even a hello goes out.
    expect(pairingFrames(), "no KoeWire message at all on the pairing's connection").toBe(pairingFramesBefore);
    expect(JSON.stringify(registry.engines), "nothing stored").toBe(storedBefore);
  });

  it("the forward the own engine opens listens only on 127.0.0.1", async (ctx) => {
    if (!relayUsable) return ctx.skip();
    const session = connections!.get(OWN_ENGINE_ID)!.session.value!;
    const address = registry.get(e2Id)!;
    const tc = address.kind === "remote" ? address.tailcat! : "";
    const forward = await call(session, RpcMethods.RemoteForward, { address: tc }, 10_000);
    try {
      expect(await reachable("127.0.0.1", forward.port)).toBe(true);
      const outside = Object.values(networkInterfaces())
        .flat()
        .filter((i) => i !== undefined && !i.internal && i.family === "IPv4")
        .map((i) => i!.address);
      for (const host of outside) expect(await reachable(host, forward.port), `the forward on ${host}`).toBe(false);
      measured(`forward on 127.0.0.1 only (tried ${outside.length} other addresses)`);
    } finally {
      await call(session, RpcMethods.RemoteForwardClose, { forwardId: forward.forwardId }, 10_000).catch(() => {});
    }
  });

  it("E2 revokes the app: the connection stops retrying (LAN and remote access) and its forward is closed", async (ctx) => {
    if (!relayUsable) return ctx.skip();
    showLogsOnFailure();
    const entry = registry.get(e2Id);
    const deviceId = entry?.kind === "remote" ? entry.deviceId : undefined;
    const tc = entry?.kind === "remote" ? entry.tailcat : undefined;
    expect(deviceId).toBeDefined();
    expect(tc).toBeDefined();
    await E2.rpc("device.revoke", { device_id: deviceId });
    await until(10_000, "E2 off the registry", () => registry.get(e2Id) === undefined);
    await until(5_000, "its forward closed", () => connections!.forwards.size === 0);
    const dialsAfter = capture.frames.filter((f) => f.engineId === e2Id).length;
    await new Promise((r) => setTimeout(r, 3_000));
    expect(capture.frames.filter((f) => f.engineId === e2Id).length, "no new attempt").toBe(dialsAfter);
    // Its remote access address left the app's data with it; this app keeps no node key (the forward uses the own
    // engine's).
    await registry.saved();
    expect(JSON.stringify(store.contents), "the stored engines").not.toContain(tc!);
  });

  it("unpairing a remote engine connected through remote access from the app's model cuts its connection", async (ctx) => {
    if (!relayUsable) return ctx.skip();
    showLogsOnFailure();
    const window = await E3.pair();
    remember(window.originalLink);
    const result = await pairByText(withHosts(window.originalLink, [TEST_NET]));
    e3Id = result.engine.id;
    await until(RECONNECT_MS, "E3 through the forward", () => {
      const s = stateOf(e3Id);
      return s?.kind === "connected" && s.transport === "forward";
    });
    const removed = await removeEngine(connections!, e3Id);
    expect(removed.told).toBe(true);
    expect(connections!.get(e3Id)).toBeUndefined();
    await until(5_000, "its forward closed", () => connections!.forwards.size === 0);
    const devices = await E3.clientJson<WireDevice[]>("devices");
    expect(devices.filter((d) => d.connected === true), "E3 has no device connected").toEqual([]);
  });

  it("no remote access address nor token in any log: the app's, its core's and the engines'", async () => {
    await closeApp();
    bridge = undefined;
    expect(secrets.size).toBeGreaterThan(0);
    const logs: [string, string][] = [
      ["the app's log", log.join("\n")],
      ...bridgeOutputs.map((o, i) => [`the core's output ${i + 1}`, o] as [string, string]),
      ...[own, E2, E3].map((e) => [`${e.name}'s log`, readFileSync(e.log, "utf8")] as [string, string]),
    ];
    let found = 0;
    for (const [name, text] of logs) {
      for (const secret of secrets) {
        if (text.includes(secret)) {
          found++;
          console.error(`[real-engines] ${name} carries a secret of a link (${secret.slice(0, 4)}…)`);
        }
      }
    }
    measured(`${secrets.size} secrets searched in ${logs.length} logs: ${found} found`);
    expect(found).toBe(0);
  });
});

function reachable(host: string, port: number): Promise<boolean> {
  return new Promise((resolve) => {
    const socket = tcpConnect({ host, port });
    socket.setTimeout(2_000, () => {
      socket.destroy();
      resolve(false);
    });
    socket.once("connect", () => {
      socket.destroy();
      resolve(true);
    });
    socket.once("error", () => resolve(false));
  });
}

function measured(text: string): void {
  console.info(`[real-engines] ${text}`);
}

function showLogsOnFailure(): void {
  onTestFailed(() => {
    console.error(`--- the app's log ---\n${log.join("\n")}\n--- its core ---\n${bridge?.stderr ?? ""}`);
  });
}
