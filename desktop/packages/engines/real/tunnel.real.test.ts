import { type ChildProcessWithoutNullStreams, spawn } from "node:child_process";
import { request as httpRequest } from "node:http";
import { randomBytes } from "node:crypto";
import type { Socket } from "node:net";
import { join } from "node:path";
import { createInterface } from "node:readline";
import { CORE_PROTOCOL, EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, ProtocolRegistry, TransportDialer, call } from "@koe/koewire-client";
import { BridgeTransport, type BridgeTunnelProxy, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines, withHosts } from "@koe/testing/real";
import { RpcMethods } from "@koecode/koewire";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { EnginePairing } from "../src/index";
import { CapturingTransport, MACHINE_NAME, nodeCertificateProbe } from "./support";

/*
 * The preview of a remote engine's page through its loopback tunnel, against real engines. The app's core runs in
 * koe-conn-bridge: the engine connections and a page's proxy (koe-tunnel-proxy), the same as in a page's web view.
 * This test plays the web view: a Node HTTP client sends its requests to the page's proxy with its credentials, as
 * WebKitGTK does (plain `http` in absolute form, the WebSocket by `CONNECT`).
 *
 * The page is the engine's test development server (engine/internal/testutil/devserver), which listens only on ::1,
 * as Vite does by default, checks `Host` like Vite, echoes a WebSocket and serves an API with CORS on a second port.
 * Engine 1 is the app's own engine (its Unix socket); engine 2 is reached by TCP and engine 3 only through the own
 * engine's forward, with the harness' local relay (KOE_REAL_DERP=local). The engines run on this computer, so the
 * proxy's own record of what it dialled says that nothing went to this computer's loopback directly.
 */

/** TEST-NET-1 (RFC 5737): an address nothing answers, so a link with it can only connect through remote access. */
const TEST_NET = "192.0.2.1";
const CONNECT_MS = 15_000;
const RUNNING_MS = 45_000;
/** The engine's tunnels at once per device (engine/internal/loopback, MaxTunnelsPerDevice); one more is answered 503. */
const ENGINE_TUNNELS_PER_DEVICE = 32;

const protocol = new ProtocolRegistry([CORE_PROTOCOL]);
const describeClient = () => protocol.describe({ deviceName: MACHINE_NAME, appVersion: "0.0.0" });

let engines: RealEngines | undefined;
let own: RealEngine;
let E2: RealEngine;
let E3: RealEngine;
let relayUsable = false;
let devserver: ChildProcessWithoutNullStreams | undefined;
/** The page's port (P) and the API's (Q). */
let P: number;
let Q: number;
let bridge: BridgeTransport;
let capture: CapturingTransport;
let registry: EngineRegistry;
let connections: EngineConnections;
const proxies: BridgeTunnelProxy[] = [];
const log: string[] = [];
const logger = (event: string, fields?: Record<string, unknown>) => {
  log.push(`${new Date().toISOString()} ${event} ${JSON.stringify(fields ?? {})}`);
};

async function until<T>(ms: number, what: string, check: () => T | undefined | null | false | Promise<T | undefined | null | false>): Promise<T> {
  const deadline = Date.now() + ms;
  for (;;) {
    const value = await check();
    if (value !== undefined && value !== null && value !== false) return value;
    if (Date.now() > deadline) throw new Error(`not within ${ms} ms: ${what}`);
    await new Promise((r) => setTimeout(r, 50));
  }
}

/** Starts the development server as a user's process, only on ::1: its ports. */
async function startDevserver(bin: string): Promise<{ page: number; api: number }> {
  devserver = spawn(join(bin, "devserver"), [], { stdio: ["pipe", "pipe", "pipe"] });
  devserver.stderr.on("data", (chunk: Buffer) => logger("devserver", { stderr: chunk.toString("utf8") }));
  const lines = createInterface({ input: devserver.stdout });
  const first = await new Promise<string>((resolve, reject) => {
    lines.once("line", resolve);
    devserver!.once("exit", (code) => reject(new Error(`devserver exited (${code})`)));
  });
  const ports = JSON.parse(first) as { page_port: number; api_port: number };
  return { page: ports.page_port, api: ports.api_port };
}

function pairing(): EnginePairing {
  return new EnginePairing({
    registry,
    dialer: new TransportDialer(capture),
    probe: nodeCertificateProbe(),
    client: describeClient,
    logger,
    forwards: connections.forwards,
  });
}

async function pair(link: string): Promise<string> {
  const p = pairing();
  const result = await p.pairLink(p.preview(link).link);
  expect(result.kind).toBe("paired");
  return result.engine.id;
}

function connectedBy(engineId: string, transport: "tcp" | "forward"): Promise<unknown> {
  return until(CONNECT_MS, `${engineId} connected by ${transport}`, () => {
    const state = connections.get(engineId)?.state.value;
    return state?.kind === "connected" && state.transport === transport;
  });
}

/** Whether the engine announced the loopback tunnel in its `welcome`. */
function opensTunnels(engineId: string): boolean {
  return connections.get(engineId)?.session.value?.host.capabilities.has("localhost_tunnel") === true;
}

async function proxyOf(engineId: string): Promise<BridgeTunnelProxy> {
  const proxy = await bridge.tunnelProxy(engineId);
  proxies.push(proxy);
  return proxy;
}

interface Answer {
  readonly status: number;
  readonly headers: Record<string, string | string[] | undefined>;
  readonly body: string;
}

/** `GET url` through the page's proxy, in absolute form (as WebKitGTK sends plain `http`). */
function getThrough(proxy: BridgeTunnelProxy, url: string, headers: Record<string, string> = {}): Promise<Answer> {
  const target = new URL(url);
  return new Promise((resolve, reject) => {
    const req = httpRequest({
      host: "127.0.0.1",
      port: proxy.port,
      method: "GET",
      path: url,
      agent: false,
      headers: { host: target.host, "proxy-authorization": proxy.authorization, ...headers },
    });
    req.setTimeout(CONNECT_MS, () => req.destroy(new Error(`GET ${url}: no answer`)));
    req.on("response", (res) => {
      const chunks: Buffer[] = [];
      res.on("data", (chunk: Buffer) => chunks.push(chunk));
      res.on("end", () => resolve({ status: res.statusCode ?? 0, headers: res.headers, body: Buffer.concat(chunks).toString("utf8") }));
      res.on("error", reject);
    });
    req.on("error", reject);
    req.end();
  });
}

/** `CONNECT authority` through the page's proxy: the open socket, or the proxy's status when it refuses. */
function connectThrough(proxy: BridgeTunnelProxy, authority: string): Promise<{ status: number; socket: Socket; head: Buffer }> {
  return new Promise((resolve, reject) => {
    const req = httpRequest({
      host: "127.0.0.1",
      port: proxy.port,
      method: "CONNECT",
      path: authority,
      agent: false,
      headers: { host: authority, "proxy-authorization": proxy.authorization },
    });
    req.setTimeout(CONNECT_MS, () => req.destroy(new Error(`CONNECT ${authority}: no answer`)));
    req.on("connect", (res, socket, head) => {
      req.setTimeout(0);
      resolve({ status: res.statusCode ?? 0, socket, head });
    });
    // A refusal is an ordinary answer to the CONNECT.
    req.on("response", (res) => {
      res.resume();
      resolve({ status: res.statusCode ?? 0, socket: res.socket, head: Buffer.alloc(0) });
    });
    req.on("error", reject);
    req.end();
  });
}

/** Reads from `socket` until `done(buffered)` says it has enough. */
function readUntil(socket: Socket, first: Buffer, done: (buffered: Buffer) => boolean): Promise<Buffer> {
  return new Promise((resolve, reject) => {
    let buffered = first;
    if (done(buffered)) return resolve(buffered);
    const timer = setTimeout(() => finish(new Error(`no answer: ${JSON.stringify(buffered.toString("latin1"))}`)), CONNECT_MS);
    const onData = (chunk: Buffer) => {
      buffered = Buffer.concat([buffered, chunk]);
      if (done(buffered)) finish();
    };
    const onEnd = () => finish(new Error(`closed after ${JSON.stringify(buffered.toString("latin1"))}`));
    function finish(error?: Error) {
      clearTimeout(timer);
      socket.off("data", onData);
      socket.off("end", onEnd);
      socket.off("error", onEnd);
      if (error === undefined) resolve(buffered);
      else reject(error);
    }
    socket.on("data", onData);
    socket.on("end", onEnd);
    socket.on("error", onEnd);
  });
}

/** The WebSocket echo of the page, by `CONNECT localhost:P` (as WebKitGTK opens a WebSocket): what came back. */
async function echoThrough(proxy: BridgeTunnelProxy, message: string): Promise<string> {
  const { status, socket, head } = await connectThrough(proxy, `localhost:${P}`);
  expect(status, "the CONNECT for the WebSocket").toBe(200);
  try {
    socket.write(
      [
        "GET /echo HTTP/1.1",
        `Host: localhost:${P}`,
        `Origin: http://localhost:${P}`,
        "Upgrade: websocket",
        "Connection: Upgrade",
        `Sec-WebSocket-Key: ${randomBytes(16).toString("base64")}`,
        "Sec-WebSocket-Version: 13",
        "",
        "",
      ].join("\r\n"),
    );
    const upgrade = await readUntil(socket, head, (b) => b.includes("\r\n\r\n"));
    const end = upgrade.indexOf("\r\n\r\n") + 4;
    expect(upgrade.subarray(0, end).toString("latin1")).toMatch(/^HTTP\/1\.1 101 /);
    // One masked text frame (a client's), short enough for the 7-bit length.
    const payload = Buffer.from(message, "utf8");
    const mask = randomBytes(4);
    const masked = Buffer.from(payload.map((byte, i) => byte ^ mask[i % 4]!));
    socket.write(Buffer.concat([Buffer.from([0x81, 0x80 | payload.length]), mask, masked]));
    const frame = await readUntil(socket, upgrade.subarray(end), (b) => b.length >= 2 && b.length >= 2 + (b[1]! & 0x7f));
    expect(frame[0], "a final text frame").toBe(0x81);
    return frame.subarray(2, 2 + (frame[1]! & 0x7f)).toString("utf8");
  } finally {
    socket.destroy();
  }
}

/**
 * Serves the page through `proxy`, a page of `engineId`: the page (the devserver saw `Host: localhost:P`), its
 * WebSocket echo and the API on Q with its CORS headers; every dial a tunnel of that engine, none direct.
 */
async function servesThePage(proxy: BridgeTunnelProxy, engineId: string): Promise<void> {
  const page = await getThrough(proxy, `http://localhost:${P}/`);
  expect(page.status, page.body).toBe(200);
  expect(page.headers["x-devserver-host"], "the Host the devserver got").toBe(`localhost:${P}`);
  expect(page.body).toContain("<title>devserver</title>");
  expect(page.headers["proxy-authorization"]).toBeUndefined();

  expect(await echoThrough(proxy, "hola desde la vista previa")).toBe("hola desde la vista previa");

  const origin = `http://localhost:${P}`;
  const api = await getThrough(proxy, `http://localhost:${Q}/api`, { origin });
  expect(api.status, api.body).toBe(200);
  expect(api.headers["access-control-allow-origin"]).toBe(origin);
  expect(api.headers["x-devserver-host"]).toBe(`localhost:${Q}`);

  const dials = await proxy.dials();
  expect(dials.direct, "nothing dialled on this computer's loopback").toEqual([]);
  expect(new Set(dials.tunnels.map((t) => t.engineId)), "every tunnel to the page's engine").toEqual(new Set([engineId]));
  expect(new Set(dials.tunnels.map((t) => t.port))).toEqual(new Set([P, Q]));
}

function showLogsOnFailure(): void {
  onTestFailed(() => {
    console.error(`--- the app's log ---\n${log.join("\n")}\n--- its core ---\n${bridge.stderr}`);
  });
}

beforeAll(async () => {
  engines = await startEngines(3, { env: { ...process.env, KOE_REAL_DERP: "local" } });
  [own, E2, E3] = engines.engines as [RealEngine, RealEngine, RealEngine];
  const running = await Promise.all(
    [own, E3].map((engine) =>
      until(RUNNING_MS, `${engine.name}'s remote access running`, async () => (await engine.rpc<{ status: { state: string } }>("remote.status")).status.state === "running").then(
        () => true,
        () => false,
      ),
    ),
  );
  relayUsable = running.every(Boolean);
  if (!relayUsable) console.warn("[real-engines] the local relay is not usable: only the TCP part runs");
  ({ page: P, api: Q } = await startDevserver(engines.bin));

  bridge = BridgeTransport.start({ binary: bridgeBinary(), deviceName: "tunnel" });
  capture = new CapturingTransport(bridge);
  registry = await EngineRegistry.load(new InMemoryEngineStore(), logger);
  // Several engines at once: these tests are about an account with Pro.
  registry.allowSeveral(true);
  registry.setOwnSocket(own.socket);
  connections = EngineConnections.create({ registry, dialer: new TransportDialer(capture), client: describeClient, deviceRpc: protocol.deviceRpc.answer, logger });
  connections.start();
  await until(CONNECT_MS, "the own engine connected", () => connections.get(OWN_ENGINE_ID)?.state.value.kind === "connected");
}, 15 * 60_000);

afterAll(async () => {
  for (const proxy of proxies) await proxy.stop().catch(() => {});
  connections?.stop();
  await bridge?.stop();
  devserver?.stdin.end();
  await engines?.cleanup();
}, 60_000);

describe("a remote engine's loopback page through its tunnel, by the page's proxy", () => {
  let e2Id: string;

  it("by TCP: the page on ::1 only, its WebSocket echo and the API of another port", async () => {
    showLogsOnFailure();
    const window = await E2.pair();
    e2Id = await pair(window.link);
    await connectedBy(e2Id, "tcp");
    expect(opensTunnels(e2Id), "E2's welcome announces localhost_tunnel").toBe(true);
    // A page of a remote engine takes a lease before its first load; by TCP it is routed at once.
    const lease = connections.tunnels.want(e2Id);
    await lease.routed();
    try {
      await servesThePage(await proxyOf(e2Id), e2Id);
    } finally {
      lease.release();
    }
    expect(connections.tunnelForwards.size, "no tunnels forward by TCP").toBe(0);
  });

  it("by TCP: with the engine's tunnels for this device full, the next one fails alone and a KoeWire call answers", async () => {
    showLogsOnFailure();
    const proxy = await proxyOf(e2Id);
    const held: Socket[] = [];
    try {
      for (let i = 0; i < ENGINE_TUNNELS_PER_DEVICE; i++) {
        const { status, socket } = await connectThrough(proxy, `localhost:${P}`);
        expect(status, `tunnel ${i + 1}`).toBe(200);
        held.push(socket);
      }
      const over = await connectThrough(proxy, `localhost:${P}`);
      over.socket.destroy();
      expect(over.status, "the engine's refusal, through the proxy").toBe(503);
      expect(await proxy.refusal(P)).toBe("too_many_connections");

      const session = connections.get(e2Id)!.session.value!;
      const listed = await call(session, RpcMethods.SessionList, {}, 10_000);
      expect(Array.isArray(listed.sessions), "session.list answers with the tunnels full").toBe(true);
      expect(connections.get(e2Id)?.state.value.kind).toBe("connected");
    } finally {
      for (const socket of held) socket.destroy();
    }
    // The tunnels held were the only ones refused: once they close, the page loads again.
    await until(CONNECT_MS, "a tunnel again once the others closed", async () => (await getThrough(proxy, `http://localhost:${P}/`)).status === 200);
  });

  it("only through the own engine's forward, with the local relay: the same, by a tunnels forward", async (ctx) => {
    if (!relayUsable) return ctx.skip();
    showLogsOnFailure();
    const window = await E3.pair();
    const e3Id = await pair(withHosts(window.originalLink, [TEST_NET]));
    await connectedBy(e3Id, "forward");
    expect(opensTunnels(e3Id)).toBe(true);
    expect(connections.forwards.size, "the KoeWire connection's forward").toBe(1);
    const proxy = await proxyOf(e3Id);

    // Without a tunnels forward there is no way to E3's loopback: never by the KoeWire connection's forward.
    const before = await getThrough(proxy, `http://localhost:${P}/`);
    expect(before.status, "no tunnel by the KoeWire connection's forward").toBe(502);
    expect(await proxy.refusal(P)).toBe("engine_offline");
    expect(connections.tunnelForwards.size).toBe(0);

    const lease = connections.tunnels.want(e3Id);
    await lease.routed();
    try {
      expect(connections.tunnelForwards.size, "a tunnels forward of the own engine").toBe(1);
      await servesThePage(proxy, e3Id);
    } finally {
      lease.release();
    }
    await until(CONNECT_MS, "the tunnels forward closed once no page wants it", () => connections.tunnelForwards.size === 0);
    expect(connections.forwards.size, "the KoeWire connection's forward stays").toBe(1);
  });
});
