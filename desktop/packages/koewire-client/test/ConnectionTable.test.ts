/// <reference types="node" />
import { env } from "node:process";
import { afterAll, afterEach, expect, it, vi } from "vitest";
import { decodeFrame, encodeFrame, frameOf, type Message, RpcMethods } from "@koecode/koewire";
import table from "../../../../assets/connections/cases.json";
import { followNetwork } from "../../platform/src/network";
import { FakePlatformIpc } from "../../platform/test/fakeIpc";
import { EngineConnections, ConnectionError, EngineRegistry, HostConnection, InMemoryEngineStore, PairingCoordinator, TransportDialer,
  type ConnectionLogger, type FrameChannel, type FrameChannelHandler } from "../src/index";
import { FramePipe } from "@koe/testing";
import { CLIENT, ENGINE, ENGINE_SPKI, authStatus, pairedEngineInput, welcome } from "./support";

const ran: string[] = [];
const ids = table.cases.map(c => c.id);
afterAll(() => {
  expect(table.version).toBe(1);
  expect(ids).toHaveLength(35);
  expect(new Set(ids).size).toBe(ids.length);
  expect(ran).toEqual(ids);
});
afterEach(() => { vi.restoreAllMocks(); vi.useRealTimers(); });

type Input = typeof table.cases[number]["input"];
type Effect = { ms: number; round: number; candidate?: string; op: string; delay?: number };
const ROUTE_READS = [RpcMethods.RemoteStatus.name, RpcMethods.LocalNetworkStatus.name] as readonly string[];
const ordered = (events: Effect[]) => [...events].sort((a,b) => a.ms-b.ms || a.round-b.round ||
  a.op.localeCompare(b.op) || (a.candidate ?? "").localeCompare(b.candidate ?? ""));

async function drive(input: Input, networkEvent = "koe-platform:network-changed") {
  vi.useFakeTimers({ now: 0 });
  expect(["wifi","cellular"]).toContain(input.network);
  expect(["reconnect","link"]).toContain(input.mode);
  const link = input.mode === "link";
  const trace: Effect[] = [];
  const peers = new Map<string, (op: string) => void>();
  const addresses = input.app ? [...input.direct, input.app] : input.direct;
  const identify = (host: unknown, port: unknown) => {
    const row = addresses.find(a => a.host === host && a.port === port);
    if (!row) throw new Error("unexpected destination");
    return row.id;
  };
  let round = 0;
  const logs: unknown[] = [];
  const starts: Effect[] = [];
  const cancelled: Effect[] = [];
  const adopted: Effect[] = [];
  const released: number[] = [];
  const waits: number[] = [];
  const timers = vi.spyOn(globalThis, "setTimeout");
  const cleared = vi.spyOn(globalThis, "clearTimeout");
  const logger: ConnectionLogger = (event, f = {}) => {
    logs.push([event,f]);
    if (event === "connection_round") expect(f.round).toBe(++round);
    if (event === "connection_result") {
      const candidate = f.route === "tunnel" ? "t" : identify(f.host, f.port);
      expect(f.round).toBe(round);
      if (f.result === "start") starts.push({ ms: Date.now(), round, candidate, op: "start" });
      if (f.result !== "start" && f.result !== "lost") {
        trace.push({ ms: Date.now(), round, candidate, op: String(f.result) });
      }
    }
    if (event === "connection_control") trace.push({ ms: Date.now(), round, op: String(f.action) });
    if (event === "host_retry") {
      waits.push(timers.mock.calls.length);
      trace.push({ ms: Date.now(), round, op: "wait", delay: Number(f.wait_ms) });
    }
  };
  const registry = new EngineRegistry(new InMemoryEngineStore());
  registry.allowSeveral(true);
  const engineId = ENGINE.engineId;
  const tailcat = "tc_secret";
  const hosts = input.direct.map(a => a.host);
  const port = input.direct[0]?.port ?? 8765;
  if (!link) await registry.upsert(pairedEngineInput({
    id: engineId, pin: ENGINE_SPKI, hosts, port, ...(input.tunnel ? { tailcat } : {}),
    routes: { version: 1, source: "engine", rows: input.direct.map(a => ({ ...a, kind: "additional" })),
      ...(input.app ? { app: input.app } : {}) },
  }));
  const dialer = new TransportDialer(new FramePipe());
  dialer.dialCandidate = (_, route, pin) => {
    expect(pin).toBe(ENGINE_SPKI);
    const candidate = route.kind === "forward" ? "t" : identify(route.host, route.port);
    const generation = round;
    const record = (op: string) => trace.push({ ms: Date.now(), round: generation, candidate, op });
    if (candidate !== "t") record("start");
    let resolve!: (c: FrameChannel) => void;
    let reject!: (e: ConnectionError) => void;
    const opened = new Promise<FrameChannel>((yes,no) => { resolve = yes; reject = no; });
    let handler: FrameChannelHandler | undefined;
    let rejected = false;
    let open = false;
    let closed = false;
    const send = (m: Message) => handler?.onFrame(encodeFrame(frameOf(m)));
    const channel: FrameChannel = {
      host: route.kind === "direct" ? route.host : undefined,
      transport: route.kind === "direct" ? "tcp" : "forward",
      listen: h => { handler = h; },
      close: () => { if (!closed) record("close"); closed = true; },
      peerCertificates: async () => { throw new Error(); },
      send: async bytes => {
        const frame = decodeFrame(bytes);
        if (!frame.ok) throw frame.error;
        const m = frame.frame.message;
        if (m.type === "rpc" && m.method === "pairing.claim") record("claim");
        // Once connected, the client reads the engine's routes.
        else if (m.type !== "hello" && !(m.type === "rpc" && ROUTE_READS.includes(m.method))) record("unexpected");
      },
    };
    peers.set(generation + candidate, op => {
      if (op === "fail" || op === "pin") rejected = true;
      if (op === "fail") return reject(ConnectionError.unreachable("secret"));
      if (op === "pin") return reject(ConnectionError.pinRejected("secret"));
      if (op === "drop") return handler?.onClosed({ kind: "io", message: "secret" });
      if (op === "revoked") return send({ type: "close", code: "revoked", message: "secret" });
      if (!["open","welcome","authenticated"].includes(op)) throw new Error(op);
      if (!open) { resolve(channel); open = true; }
      if (op !== "open") void opened.then(() => {
        const authenticated = !link || op === "authenticated";
        send(authStatus(authenticated));
        send(welcome({ authenticated }));
      });
    });
    return {
      handle: `candidate-${generation}-${candidate}`,
      opened,
      adopt: async () => { adopted.push({ ms: Date.now(), round: generation, candidate, op: "win" }); },
      cancel: () => {
        if (!rejected && !closed) cancelled.push({ ms: Date.now(), round: generation, candidate, op: "cancel" });
        if (open) channel.close();
      },
    };
  };
  const lease = () => ({
    port: async () => { trace.push({ ms: Date.now(), round, op: "start", candidate: "t" }); return 41000; },
    release: () => { released.push(round); },
  });
  const forwards = {
    forwardKey: async () => null, onOwnChanged: () => () => {},
    available: () => input.tunnel, lease: () => input.tunnel ? lease() : null, pairingForward: lease, port: async () => null, release: vi.fn(),
  };
  const options = { registry, dialer, logger, engineId, client: () => CLIENT, forwards, clock: Date.now };
  const host = new HostConnection(options);
  const connections = new EngineConnections(registry, engine =>
    engine.id === engineId ? host : new HostConnection({ ...options, engineId: engine.id }));
  connections.start(false);
  const ipc = new FakePlatformIpc();
  const stop = await followNetwork(connections, ipc);
  // Queue external callbacks first, including greetings at exactly the grace deadline.
  let delivered = 0;
  for (const e of input.events) setTimeout(() => {
    expect(input.events[delivered++]).toBe(e);
    if ("candidate" in e) {
      const peer = peers.get(e.round + e.candidate);
      if (!peer) throw new Error("missing peer " + e.candidate);
      peer(e.op);
    } else {
      expect(round).toBe(e.round);
      switch (e.op) {
        case "retry": host.connect(); break;
        case "change": ipc.emit(networkEvent, { fallback: true, direct: {} }); break;
        case "stop": host.disconnect(); break;
        default: throw new Error(e.op);
      }
    }
  }, e.ms);
  if (link) {
    // WebCrypto runs on a real worker. Finish the synthetic digest before
    // advancing virtual time so its completion cannot move a claim to a later tick.
    const hash = await crypto.subtle.digest("SHA-256", new TextEncoder().encode("secret"));
    vi.spyOn(crypto.subtle, "digest").mockResolvedValueOnce(hash);
    const url = `koecode://pair?h=${hosts.join(",")}&p=${port}&fp=${ENGINE_SPKI}&t=secret${input.tunnel ? "&tc="+tailcat : ""}`;
    void new PairingCoordinator(options).pair(url).catch(() => {});
  } else host.connect();
  await vi.advanceTimersByTimeAsync(input.until);
  expect(JSON.stringify(logs)).not.toMatch(/secret|koecode:\/\/|41000/);
  expect(delivered).toBe(input.events.length);
  expect(starts).toEqual(trace.filter(e => e.op === "start"));
  expect(ordered(cancelled)).toEqual(ordered(trace.filter(e => e.op === "cancel")));
  if (!link) expect(adopted).toEqual(trace.filter(e => e.op === "win"));
  const endedTunnels = trace.filter(e => e.candidate === "t" && ["close", "fail", "pin"].includes(e.op));
  expect(released.length).toBeGreaterThanOrEqual(endedTunnels.length);
  for (const [i, wait] of trace.filter(e => e.op === "wait").entries()) {
    const index = waits[i]!;
    expect(timers.mock.calls[index]?.[1]).toBe(wait.delay);
    if (trace.some(e => e.op === "cancelWait" && e.round === wait.round)) {
      expect(cleared).toHaveBeenCalledWith(timers.mock.results[index]!.value);
    }
  }
  timers.mockRestore();
  cleared.mockRestore();
  const result = [...trace];
  stop();
  connections.stop();
  host.close();
  return result;
}

for (const { id, input, expected } of table.cases) it(id, async () => {
  const actual = await drive(input);
  ran.push(id);
  expect(ordered(actual)).toEqual(ordered(expected));
  for (const claim of actual.filter(e => e.op === "claim")) {
    expect(actual.slice(0, actual.indexOf(claim))).toContainEqual({ ...claim, op: "win" });
  }
});

// Replay every notification captured by the native callback tests through the
// same IPC listener, including the four different states of the previous round.
if (env.KOE_NETWORK_EVENTS !== undefined) {
  for (const [index, event] of env.KOE_NETWORK_EVENTS.split(",").entries()) {
    for (const { id, input, expected } of table.cases.filter(row => row.input.events.some(e => e.op === "change"))) {
      it(`native notification ${index + 1} during ${id}`, async () => {
        expect(ordered(await drive(input, event))).toEqual(ordered(expected));
      });
    }
  }
}
