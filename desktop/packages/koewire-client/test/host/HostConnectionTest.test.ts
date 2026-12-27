import { type EngineListener, FakeEngine, FramePipe } from "@koe/testing";
import { RpcMethods, encodeFrame, frameOf } from "@koecode/koewire";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  type ConnectionError,
  DESKTOP_APP_HEADERS,
  EngineConnections,
  type EngineId,
  EngineRegistry,
  HostConnection,
  type HostRemoved,
  type HostState,
  InMemoryEngineStore,
  OWN_ENGINE_ID,
  type PairedEngineInput,
  type ProtocolSession,
  TransportDialer,
  call,
  reconnectPolicy,
} from "../../src/index";
import { CLIENT, authStatus, pairedEngineInput } from "../support";

const PIN = "ab".repeat(32);
const SOCKET = "/tmp/koe-own.sock";

/** A host older than KoeWire: its `auth_status` says protocol 3. */
const oldHost: EngineListener = {
  accept: (socket) => socket.send(encodeFrame(frameOf({ ...authStatus(true, 4), engine: { ...authStatus().engine!, engineId: "engine-1" } }))),
};

/** A host that breaks the protocol on every connection: its first frame is not `auth_status`. */
const brokenHost: EngineListener = {
  accept: (socket) => socket.send(encodeFrame(frameOf({ type: "session.removed", sessionId: "s1" }))),
};

class Fixture {
  readonly transport = new FramePipe();
  readonly dialer = new TransportDialer(this.transport);
  /** Every time the core was asked to open a connection: the engine id and when. */
  readonly dials: { engineId: EngineId; at: number }[] = [];
  readonly registry: EngineRegistry;

  constructor(engines: PairedEngineInput[]) {
    this.registry = new EngineRegistry(new InMemoryEngineStore(), { version: 1, engines: new InMemoryEngineStore(engines).contents!.engines });
    // Several engines at once: these tests are about an account with Pro.
    this.registry.allowSeveral(true);
    const open = this.transport.open.bind(this.transport);
    this.transport.open = (engineId, target, options) => {
      this.dials.push({ engineId: target.kind === "candidate" ? target.engineId : engineId, at: Date.now() });
      return open(engineId, target, options);
    };
  }

  /** Puts `listener` at `host`:8765, presenting `pin`. */
  listen(host: string, listener: EngineListener, pin = PIN): () => void {
    return this.transport.listen(`tcp:${host}:8765`, listener, { spkiSha256: pin });
  }

  /** A fake engine at `host`. */
  engineAt(host: string, pin = PIN): FakeEngine {
    const engine = new FakeEngine({ name: host, engineId: this.registry.engines.find(e => e.hosts.includes(host))?.id ?? (host === "host-c" ? "c" : "engine-1") });
    this.listen(host, engine, pin);
    return engine;
  }

  connection(id: EngineId = this.registry.engines[0]!.id): HostConnection {
    return new HostConnection({
      engineId: id,
      registry: this.registry,
      dialer: this.dialer,
      client: () => CLIENT,
      timeouts: { callMs: 15_000, handshakeMs: 5_000 },
      wallClock: () => 42,
      clock: () => Date.now(),
    });
  }

  connections(): EngineConnections {
    return new EngineConnections(this.registry, (engine) => this.connection(engine.id));
  }

  /** The first engine, at `lan`, connected on its own. */
  async connected(): Promise<{ connection: HostConnection; engine: FakeEngine }> {
    const engine = this.engineAt("lan");
    const connection = this.connection();
    connection.connect();
    await connection.state.first((state) => state.kind === "connected");
    return { connection, engine };
  }

  /** What is on its way arrives, and who hears it reacts (Android's `runCurrent`). */
  settle(): Promise<void> {
    return this.transport.settle();
  }
}

function stateOf<K extends HostState["kind"]>(connection: HostConnection, kind: K): Extract<HostState, { kind: K }> {
  const state = connection.state.value;
  if (state.kind !== kind) throw new Error(`the host is ${state.kind}, not ${kind}`);
  return state as Extract<HostState, { kind: K }>;
}

const both = pairedEngineInput({ hosts: ["lan", "tailnet"] });
const lan = pairedEngineInput({ hosts: ["lan"] });

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
});

describe("HostConnectionTest", () => {
  it("the client tries the hosts in order, and the one that answers is shown", async () => {
    const f = new Fixture([both]);
    f.engineAt("tailnet");
    const connection = f.connection();
    expect(connection.state.value).toEqual({ kind: "disconnected", error: null });
    connection.connect();
    expect(connection.state.value.kind).toBe("connecting");
    await vi.advanceTimersByTimeAsync(250);
    const connected = await connection.state.first((state) => state.kind === "connected");
    expect(connected).toMatchObject({ kind: "connected", host: "tailnet", transport: "tcp", info: { authenticated: true } });
    expect(f.dials).toHaveLength(2);
    expect(f.registry.get(both.id)).toMatchObject({ lastConnectedAt: 42, name: "tailnet" });
    expect(connection.isRunning).toBe(true);
    connection.close();
    expect(connection.isRunning).toBe(false);
  });

  it("a failed round waits with backoff, and waking up retries at once", async () => {
    const f = new Fixture([both]);
    const connection = f.connection();
    connection.connect();
    await vi.advanceTimersByTimeAsync(250);
    const first = stateOf(connection, "unreachable");
    expect(first.error.kind).toBe("unreachable");
    expect(first.retryInMs).toBeGreaterThanOrEqual(500);
    expect(first.retryInMs).toBeLessThanOrEqual(1_000);
    expect(f.dials, "one round: the client tries both hosts").toHaveLength(2);

    await vi.advanceTimersByTimeAsync(first.retryInMs + 250);
    const second = stateOf(connection, "unreachable");
    expect(second.retryInMs).toBeGreaterThanOrEqual(1_000);
    expect(second.retryInMs).toBeLessThanOrEqual(2_000);
    expect(f.dials).toHaveLength(4);

    // The window is back in front: no waiting, and the backoff starts again.
    connection.wakeUp();
    await vi.advanceTimersByTimeAsync(250);
    expect(f.dials).toHaveLength(6);
    const third = stateOf(connection, "unreachable");
    expect(third.retryInMs).toBeGreaterThanOrEqual(500);
    expect(third.retryInMs).toBeLessThanOrEqual(1_000);
    connection.close();
  });

  it("a dropped connection reconnects, keeping the host's continuity", async () => {
    const f = new Fixture([lan]);
    const { connection, engine } = await f.connected();
    const firstSession = connection.session.value;
    const continuity = connection.continuity;
    const opened: ProtocolSession[] = [];
    connection.onOpened((session) => opened.push(session));
    engine.emit({ type: "session.removed", sessionId: "s1" });
    await f.settle();

    engine.dropConnections();
    const dropped = await connection.state.first((state) => state.kind === "unreachable");
    expect(dropped).toMatchObject({ dropped: true });
    expect(dropped.kind === "unreachable" && dropped.error.kind).toBe("connection_lost");
    expect(connection.session.value).toBeNull();
    await vi.advanceTimersByTimeAsync(1_000);
    await connection.state.first((state) => state.kind === "connected");
    expect(connection.session.value).not.toBe(firstSession);
    expect(connection.continuity).toBe(continuity);
    expect(opened, "every session opened, the last one first for a new listener").toEqual([firstSession, connection.session.value]);
    expect(f.dials).toHaveLength(2);
    // The new session resynced from where the first one left.
    await f.settle();
    expect(engine.connection.resync).toEqual({ type: "resync_complete", lastSeq: 1, replayed: 0, gap: false });
    connection.close();
  });

  it("a host that revokes this device is unpaired, and only that one", async () => {
    const other = pairedEngineInput({ id: "other", pin: "cd".repeat(32) });
    const f = new Fixture([lan, other]);
    const { connection, engine } = await f.connected();

    engine.closeConnections("revoked", "device revoked");
    const stopped = await connection.state.first((state) => state.kind === "disconnected");
    expect(stopped.kind === "disconnected" && stopped.error?.kind).toBe("unpaired");
    expect(f.registry.engines.map((e) => e.id)).toEqual(["other"]);
    expect(connection.session.value).toBeNull();
    expect(connection.isRunning).toBe(false);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(f.dials, "no reconnection").toHaveLength(1);
  });

  it("a pin rejected by every host is terminal, never unpaired", async () => {
    // Any server that answers at the engine's address can present another certificate (a machine that
    // got its old IP, or an attacker on the Wi-Fi): that must not unpair the engine.
    const f = new Fixture([both]);
    f.engineAt("lan", "ee".repeat(32));
    f.engineAt("tailnet", "ee".repeat(32));
    const connection = f.connection();
    connection.connect();
    await vi.advanceTimersByTimeAsync(250);
    const waiting = await connection.state.first((state) => state.kind === "incompatible");
    expect(waiting).toMatchObject({ kind: "incompatible", error: { kind: "pin_rejected", presentedSpkiSha256: "ee".repeat(32) } });
    expect(f.registry.engines).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(5_000);
    expect(f.dials).toHaveLength(2);
    connection.close();
  });

  it("a pin rejected by one host while the other is out of reach is retried, not unpaired", async () => {
    // Another network reusing the LAN address: that server is not ours, but ours may be back later.
    const f = new Fixture([both]);
    f.engineAt("lan", "ee".repeat(32));
    const connection = f.connection();
    connection.connect();
    await vi.advanceTimersByTimeAsync(250);
    const waiting = await connection.state.first((state) => state.kind === "unreachable");
    expect(waiting.kind === "unreachable" && waiting.error.reconnect).toBe(true);
    expect(f.registry.engines).toHaveLength(1);
    // Ours is back at the other address.
    f.engineAt("tailnet");
    await vi.advanceTimersByTimeAsync(1_000);
    expect(stateOf(connection, "connected").host).toBe("tailnet");
    connection.close();
  });

  it("a host that breaks the protocol on every connection is retried ever more slowly, up to ten seconds, never left alone", async () => {
    const f = new Fixture([lan]);
    f.listen("lan", brokenHost);
    const connection = f.connection();
    connection.connect();
    await vi.advanceTimersByTimeAsync(30 * 60_000);
    const retrying = stateOf(connection, "unreachable");
    expect(retrying.error.kind).toBe("unreachable");
    const waits = f.dials.slice(1).map((dial, i) => dial.at - f.dials[i]!.at);
    expect(waits.length, "still retried after half an hour").toBeGreaterThan(20);
    expect(waits.slice(0, 5).every((wait, i, all) => i === 0 || wait > all[i - 1]!), `ever longer waits: ${waits.join(",")}`).toBe(true);
    const policy = reconnectPolicy();
    expect(Math.max(...waits)).toBe(policy.maxDelayMs);
    connection.close();
  });

  it("a host out of reach is retried for as long as it takes", async () => {
    const f = new Fixture([lan]);
    const connection = f.connection();
    connection.connect();
    await vi.advanceTimersByTimeAsync(10 * 60_000);
    expect(connection.state.value.kind).toBe("unreachable");
    expect(f.dials.length).toBeGreaterThan(15);
    // And it connects as soon as the engine is there.
    f.engineAt("lan");
    await vi.advanceTimersByTimeAsync(15_000);
    expect(connection.state.value.kind).toBe("connected");
    connection.close();
  });

  it("a host older than KoeWire is incompatible until the user asks", async () => {
    const f = new Fixture([lan]);
    f.listen("lan", oldHost);
    const connection = f.connection();
    connection.connect();
    const stopped = await connection.state.first((state) => state.kind === "incompatible");
    expect(stopped).toMatchObject({ kind: "incompatible", error: { kind: "host_too_old", protocolVersion: 4 } });
    expect(connection.isRunning).toBe(false);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(f.dials, "no reconnection").toHaveLength(1);
    connection.wakeUp();
    await f.settle();
    expect(f.dials, "waking up does not retry it either").toHaveLength(1);
    connection.connect();
    await f.settle();
    expect(f.dials, "the user's «Connect» does").toHaveLength(2);
    expect(f.registry.engines, "it stays paired").toHaveLength(1);
    connection.close();
  });

  it("an engine that closes with protocol_incompatible is incompatible, without reconnecting", async () => {
    const f = new Fixture([lan]);
    const engine = f.engineAt("lan");
    engine.closeOnHello = { code: "protocol_incompatible", message: "this engine needs protocol 5" };
    const connection = f.connection();
    connection.connect();
    const stopped = await connection.state.first((state) => state.kind === "incompatible");
    expect(stopped.kind === "incompatible" && stopped.error.kind).toBe("protocol_incompatible");
    await vi.advanceTimersByTimeAsync(5 * 60_000);
    expect(f.dials).toHaveLength(1);
    expect(connection.session.value).toBeNull();

    // The engine was updated; the user asks again.
    engine.closeOnHello = null;
    connection.connect();
    await connection.state.first((state) => state.kind === "connected");
    connection.close();
  });

  it("a host disconnected by the app stays so until the user asks", async () => {
    const f = new Fixture([lan]);
    const { connection, engine } = await f.connected();
    connection.disconnect();
    await f.settle();
    expect(connection.state.value).toEqual({ kind: "disconnected", error: null });
    expect(engine.openConnections).toHaveLength(0);
    connection.wakeUp();
    await vi.advanceTimersByTimeAsync(5 * 60_000);
    expect(f.dials, "no reconnection").toHaveLength(1);
    connection.connect();
    await connection.state.first((state) => state.kind === "connected");
    expect(f.dials).toHaveLength(2);
    connection.close();
  });

  it("several hosts at once, each with its own connection", async () => {
    const a = pairedEngineInput({ id: "a", pin: "0a".repeat(32), hosts: ["host-a"] });
    const b = pairedEngineInput({ id: "b", pin: "0b".repeat(32), hosts: ["host-b"] });
    const f = new Fixture([a, b]);
    const engineA = f.engineAt("host-a", a.spkiPin);
    f.engineAt("host-b", b.spkiPin);
    const connections = f.connections();
    connections.start();
    const ca = connections.get("a")!;
    const cb = connections.get("b")!;
    await ca.state.first((state) => state.kind === "connected");
    await cb.state.first((state) => state.kind === "connected");
    const sessionB = cb.session.value;
    expect([...connections.connections.value.keys()], "the own engine first").toEqual([OWN_ENGINE_ID, "a", "b"]);

    // a drops: b stays connected on the same session.
    engineA.dropConnections();
    await f.settle();
    expect(ca.state.value.kind).toBe("unreachable");
    expect(cb.state.value.kind).toBe("connected");
    expect(cb.session.value).toBe(sessionB);

    // Unpairing a leaves b alone.
    expect(await connections.unpair("a")).toBe(true);
    await f.settle();
    expect([...connections.connections.value.keys()]).toEqual([OWN_ENGINE_ID, "b"]);
    expect(ca.state.value.kind).toBe("disconnected");
    expect(cb.state.value.kind).toBe("connected");
    expect(cb.session.value).toBe(sessionB);

    // An engine paired later gets its connection.
    f.engineAt("host-c", "0c".repeat(32));
    f.registry.upsert(pairedEngineInput({ id: "c", pin: "0c".repeat(32), hosts: ["host-c"] }));
    await connections.get("c")!.state.first((state) => state.kind === "connected");
    connections.stop();
    expect(connections.connections.value.size).toBe(0);
    expect(cb.state.value.kind).toBe("disconnected");
  });

  it("the user's unpair tells the host, whose revocation is not taken for it forgetting us", async () => {
    const f = new Fixture([lan]);
    const engine = f.engineAt("lan");
    const connections = f.connections();
    connections.start();
    await connections.get("engine-1")!.state.first((state) => state.kind === "connected");
    const removed: HostRemoved[] = [];
    f.registry.removed.subscribe((r) => removed.push(r));
    engine.handle(RpcMethods.DeviceUnpair, () => {
      // The engine answers, then revokes the device.
      queueMicrotask(() => engine.closeConnections("revoked", "device revoked"));
      return {};
    });
    expect(await connections.unpairTellingHost("engine-1")).toBe(true);
    await f.settle();
    expect(engine.calls.map((c) => c.rpc.method)).toEqual([RpcMethods.RemoteStatus.name, RpcMethods.LocalNetworkStatus.name, RpcMethods.DeviceUnpair.name]);
    expect(removed.map((r) => r.reason), "unpaired by the user").toEqual([null]);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(f.dials.filter((d) => d.engineId === "engine-1"), "no reconnection").toHaveLength(1);
  });

  it("a revocation that arrives while the host is being told does not unpair it for the host", async () => {
    const f = new Fixture([lan]);
    const { connection, engine } = await f.connected();
    await connection.leave(async () => {
      engine.closeConnections("revoked", "device revoked");
      await f.settle(); // The connection's loop reads the close before the user's unpair goes on.
    });
    expect(f.registry.engines, "the user's unpair removes it, not the loop").toHaveLength(1);
    expect(connection.state.value).toEqual({ kind: "disconnected", error: null });
    await vi.advanceTimersByTimeAsync(60_000);
    expect(f.dials, "no reconnection").toHaveLength(1);
  });

  it("nothing connects the host again while it is being told", async () => {
    const f = new Fixture([lan]);
    const { connection } = await f.connected();
    await connection.leave(async () => {
      connection.connect();
      await f.settle();
    });
    expect(f.dials).toHaveLength(1);
    expect(connection.state.value.kind).toBe("disconnected");
  });

  it("a host that does not take the unpair in time is unpaired here anyway", async () => {
    const f = new Fixture([lan]);
    const engine = f.engineAt("lan");
    engine.holdAnswers(RpcMethods.DeviceUnpair.name);
    const connections = f.connections();
    connections.start();
    await connections.get("engine-1")!.state.first((state) => state.kind === "connected");
    const start = Date.now();
    let doneAt = 0;
    const unpairing = connections.unpairTellingHost("engine-1").then((unpaired) => {
      doneAt = Date.now();
      return unpaired;
    });
    await vi.advanceTimersByTimeAsync(EngineConnections.UNPAIR_NOTICE_MS);
    expect(await unpairing).toBe(true);
    expect(doneAt - start).toBe(EngineConnections.UNPAIR_NOTICE_MS);
    expect(f.registry.engines).toHaveLength(0);
    await f.settle();
    expect(engine.openConnections).toHaveLength(0);
  });

  it("waking up wakes the hosts waiting to retry", async () => {
    const f = new Fixture([lan]);
    const connections = f.connections();
    connections.start();
    await f.settle();
    const connection = connections.get("engine-1")!;
    expect(connection.state.value.kind).toBe("unreachable");
    expect(f.dials).toHaveLength(1);
    f.engineAt("lan");
    connections.wakeUpAll();
    await f.settle();
    expect(f.dials).toHaveLength(2);
    expect(connection.state.value.kind).toBe("connected");
    connections.stop();
  });

  it("a new pairing under the same id has a fresh connection and ignores the former session", async () => {
    const f = new Fixture([lan]);
    const old = f.engineAt("lan");
    const pin = "cc".repeat(32);
    f.engineAt("other", pin);
    const connections = f.connections();
    connections.start();
    const before = connections.get(lan.id)!;
    await before.state.first(state => state.kind === "connected");
    await f.registry.upsert(pairedEngineInput({ hosts: ["other"], pin }));
    const current = connections.get(lan.id)!;
    expect(current).not.toBe(before);
    expect(before.session.value).toBeNull();
    old.dropConnections();
    await f.settle();
    expect(current.state.value).toMatchObject({ kind: "connected", host: "other" });
    connections.stop();
  });

  it("a host dialled differently starts over, and one only renamed keeps its connection", async () => {
    const f = new Fixture([lan]);
    f.engineAt("lan");
    f.engineAt("moved");
    const connections = f.connections();
    connections.start();
    const connection = connections.get("engine-1")!;
    await connection.state.first((state) => state.kind === "connected");
    const session = connection.session.value;

    await f.registry.rename("engine-1", "renamed");
    await f.registry.replaceAddresses("engine-1", f.registry.engines[0]!.spkiPin, []);
    await f.settle();
    expect(connection.session.value).toBe(session);

    await f.registry.upsert(pairedEngineInput({ hosts: ["moved"] }));
    const again = await connection.state.first((state) => state.kind === "connected" && state.host === "moved");
    expect(again.kind).toBe("connected");
    expect(connections.get("engine-1"), "the same connection, with its continuity").toBe(connection);
    connections.stop();
  });

  // --- The engine of this computer ----------------------------------------------------------------------

  it("the own engine connects over its socket as the desktop app, once the supervisor says where it is", async () => {
    const f = new Fixture([]);
    const engine = new FakeEngine({ name: "this-computer", engineId: "own-engine-id" });
    f.transport.listen({ kind: "unix", path: SOCKET }, engine);
    const connections = f.connections();
    connections.start();
    const own = connections.get(OWN_ENGINE_ID)!;
    await f.settle();
    expect(own.state.value, "no socket yet: nothing to dial").toEqual({ kind: "disconnected", error: null });
    expect(f.dials).toHaveLength(0);

    f.registry.setOwnSocket(SOCKET);
    const connected = await own.state.first((state) => state.kind === "connected");
    expect(connected).toMatchObject({ kind: "connected", host: undefined, transport: "unix" });
    expect(engine.connection.headers).toEqual({ "koe-client": "desktop_app" });
    expect(DESKTOP_APP_HEADERS).toEqual({ "Koe-Client": "desktop_app" });
    expect(engine.connection.hello?.client.kind).toBe("desktop_app");
    expect(f.registry.own).toMatchObject({ engineId: "own-engine-id", name: "this-computer", lastConnectedAt: 42 });

    // The engine stops (the user quit it) and comes back: only waiting, never unpaired.
    engine.stop();
    await own.state.first((state) => state.kind === "unreachable");
    engine.start();
    await vi.advanceTimersByTimeAsync(1_000);
    expect(own.state.value.kind).toBe("connected");
    connections.stop();
  });

  it("an own engine that does not know this client is shown disconnected with the error, and stays in the registry", async () => {
    const f = new Fixture([]);
    f.transport.listen({ kind: "unix", path: SOCKET }, new FakeEngine({ paired: false }));
    f.registry.setOwnSocket(SOCKET);
    const own = f.connection(OWN_ENGINE_ID);
    own.connect();
    const stopped = await own.state.first((state) => state.kind === "disconnected" && state.error !== null);
    expect((stopped as { error: ConnectionError }).error.kind).toBe("unpaired");
    expect(f.registry.entries.value.map((e) => e.id)).toEqual([OWN_ENGINE_ID]);
    expect(own.isRunning).toBe(false);
  });

  it("a call goes through the open session, and fails as disconnected when the host drops", async () => {
    const f = new Fixture([lan]);
    const { connection, engine } = await f.connected();
    const session = connection.session.value!;
    expect((await call(session, RpcMethods.EnginePing, {})).ts).toBeTypeOf("number");
    engine.holdAnswers(RpcMethods.EnginePing.name);
    const pending = call(session, RpcMethods.EnginePing, {}).catch((e: unknown) => e);
    await f.settle();
    engine.dropConnections();
    expect(await pending).toMatchObject({ kind: "disconnected", inFlight: true, reason: { kind: "connection_lost" } });
    connection.close();
  });
});

it("a path change during IPC adoption fences the old session and leaves the own socket alone", async () => {
  const f = new Fixture([lan]);
  f.registry.setOwnSocket(SOCKET);
  f.transport.listen({ kind: "unix", path: SOCKET }, new FakeEngine({ engineId: "own-machine" }));
  const remote = f.engineAt("lan");
  let resume!: () => void;
  const gate = new Promise<void>(resolve => { resume = resolve; });
  vi.spyOn(f.transport, "tunnelForward").mockImplementationOnce(() => gate);
  const connections = f.connections();
  connections.start();
  await f.settle();
  const own = connections.get(OWN_ENGINE_ID)!.session.value;
  expect(own).not.toBeNull();
  const host = connections.get(lan.id)!;
  const opened = vi.fn();
  host.onOpened(opened);
  expect(host.session.value).toBeNull();
  connections.networkChanged();
  await f.settle();
  expect(opened).toHaveBeenCalledTimes(1);
  resume();
  await f.settle();
  expect(opened).toHaveBeenCalledTimes(1);
  expect(remote.openConnections).toHaveLength(1);
  expect(connections.get(OWN_ENGINE_ID)!.session.value).toBe(own);
  host.disconnect();
  connections.networkChanged();
  await f.settle();
  expect(remote.openConnections).toHaveLength(0);
  connections.stop();
});

it("waits for the first route after an empty snapshot without reviving an explicit disconnect", async () => {
  const f = new Fixture([lan]);
  await f.registry.replaceAddresses(lan.id, PIN, []);
  f.engineAt("lan");
  const connections = f.connections();
  connections.start();
  const host = connections.get(lan.id)!;
  expect(host.state.value).toMatchObject({ kind: "disconnected", abandoned: true });
  await vi.advanceTimersByTimeAsync(60_000);
  expect(f.dials).toHaveLength(0);
  await f.registry.setAppEndpoint(lan.id, { host: "lan", port: 8765 });
  await f.settle();
  expect(host.state.value.kind).toBe("connected");
  host.disconnect();
  await f.registry.upsert(pairedEngineInput({ hosts: ["moved"] }));
  connections.networkChanged();
  await f.settle();
  expect(f.dials).toHaveLength(1);
  expect(host.isRunning).toBe(false);
  connections.stop();
});

it("a path change retries all visible remotes now and cannot bypass a Pro change", async () => {
  const other = pairedEngineInput({ id: "other", pin: "cd".repeat(32), hosts: ["other"] });
  const f = new Fixture([lan, other]);
  f.engineAt("lan");
  const connections = f.connections();
  connections.start();
  await f.settle();
  expect(connections.get(lan.id)?.state.value.kind).toBe("connected");
  expect(connections.get(other.id)?.state.value.kind).toBe("unreachable");
  f.dials.length = 0;
  connections.networkChanged();
  await f.settle();
  expect(f.dials).toEqual([lan.id, other.id].map(engineId => ({ engineId, at: Date.now() })));
  f.registry.allowSeveral(false);
  connections.networkChanged();
  await vi.advanceTimersByTimeAsync(15_000);
  expect(f.dials).toHaveLength(2);
  connections.suspend();
  f.registry.allowSeveral(true);
  connections.networkChanged();
  expect(f.dials).toHaveLength(2);
  connections.resume();
  await f.settle();
  expect(f.dials).toHaveLength(4);
  connections.stop();
});

it("a terminal refusal survives suspension and losing and regaining Pro until manual retry", async () => {
  const f = new Fixture([lan]);
  f.engineAt("lan", "ee".repeat(32));
  const connections = f.connections();
  connections.start();
  await f.settle();
  const refused = stateOf(connections.get(lan.id)!, "incompatible");
  connections.suspend();
  expect.soft(connections.get(lan.id)?.state.value).toEqual(refused);
  f.registry.allowSeveral(false);
  f.registry.allowSeveral(true);
  connections.resume();
  connections.networkChanged();
  await f.settle();
  expect(f.dials).toHaveLength(1);
  expect(connections.get(lan.id)?.state.value).toEqual(refused);
  connections.get(lan.id)!.connect();
  await f.settle();
  expect(f.dials).toHaveLength(2);
  connections.stop();
});
