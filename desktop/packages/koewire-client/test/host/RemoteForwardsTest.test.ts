/*
 * A remote engine reached through the own engine's local forward to its remote access address: the forwards
 * (`RemoteForwards`) and the connections that use them (`HostConnection`, `EngineConnections`), against engines in
 * memory and in fake time. The race between the hosts and the forward is the Rust core's (its own tests); here the
 * in-memory transport only asks for a forward once every host has failed.
 *
 * The loopback tunnels' routes (`TunnelRoutes`): a remote engine reached through the forward gets a forward of tunnels
 * apart (`tunnels: true`) while someone wants tunnels to it, given to the core and taken back when not needed.
 */
import { type FakeDomain, FakeEngine, FakeRpcError, FramePipe, fakeMethod } from "@koe/testing";
import { RpcMethods } from "@koecode/koewire";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  EngineConnections,
  type EngineId,
  EngineRegistry,
  type TransportTarget,
  HostConnection,
  type HostState,
  InMemoryEngineStore,
  OWN_ENGINE_ID,
  type PairedEngineInput,
  RemoteForwards,
  TransportDialer,
  type TransportEvent,
} from "../../src/index";
import { CLIENT, pairedEngineInput } from "../support";

const PIN = "ab".repeat(32);
const OTHER_PIN = "cd".repeat(32);
const SOCKET = "/tmp/koe-own.sock";
const ADDRESS = "tcomRhc2VydmVyX3B1YmxpYw";
const OWN_ENGINE = "own-engine-id";

/** The own engine's `remote.forward` and `remote.forward_close`, recorded. */
class ForwardsDomain implements FakeDomain {
  readonly id = "remote-forwards";
  readonly methods;
  readonly opened: { forwardId: string; address: string; port: number; identity?: string; tunnels?: true }[] = [];
  readonly closed: string[] = [];
  readonly reads: string[] = [];
  route: "direct" | "relay" | "undetermined" = "undetermined";
  nextPort = 41_000;
  error: FakeRpcError | null = null;

  constructor() {
    this.methods = {
      [RpcMethods.RemoteForward.name]: fakeMethod(RpcMethods.RemoteForward, ({ address, identity, tunnels }) => {
        if (this.error !== null) return this.error;
        const forward = {
          forwardId: `fwd-${this.opened.length + 1}`,
          address,
          port: address === ADDRESS + "2" ? 42_000 : this.nextPort++,
          ...(identity === undefined ? {} : { identity }),
          ...(tunnels === true ? { tunnels: true as const } : {}),
        };
        this.opened.push(forward);
        return { forwardId: forward.forwardId, port: forward.port };
      }),
      [RpcMethods.RemoteForwardRoute.name]: fakeMethod(RpcMethods.RemoteForwardRoute, ({ forwardId }) => {
        this.reads.push(forwardId);
        return { route: this.route };
      }),
      [RpcMethods.RemoteForwardClose.name]: fakeMethod(RpcMethods.RemoteForwardClose, ({ forwardId }) => {
        this.closed.push(forwardId);
        return {};
      }),
    };
  }

  get open(): string[] {
    return this.opened.map((f) => f.forwardId).filter((id) => !this.closed.includes(id));
  }

  /** The forwards of tunnels still open. */
  get openTunnels(): string[] {
    return this.opened.filter((f) => f.tunnels === true && !this.closed.includes(f.forwardId)).map((f) => f.forwardId);
  }
}

class Fixture {
  readonly transport = new FramePipe();
  readonly dialer = new TransportDialer(this.transport);
  readonly registry: EngineRegistry;
  /** Where the registry saves (what the app's data file would hold). */
  readonly store = new InMemoryEngineStore();
  readonly forwards = new ForwardsDomain();
  readonly own: FakeEngine;
  /** The remote engine, behind its forwards (and at `lan` when {@link listenLan}). */
  readonly remote = new FakeEngine({ name: "remote", engineId: "engine-1" });
  readonly targets: { engineId: EngineId; target: TransportTarget }[] = [];
  private readonly connectionsMade: HostConnection[] = [];

  /** This client's forward identity, when the connections are given one (`null`: it cannot be read). */
  private readonly identity: string | null | undefined;

  /** `ownTunnels: false`: the own engine does not announce `localhost_tunnel` (it gives no forward of tunnels). */
  constructor(engines: PairedEngineInput[], o: { identity?: string | null; ownTunnels?: boolean } = {}) {
    this.identity = o.identity;
    this.registry = new EngineRegistry(this.store, { version: 1, engines: new InMemoryEngineStore(engines).contents!.engines });
    // Several engines at once: these tests are about an account with Pro.
    this.registry.allowSeveral(true);
    this.own = new FakeEngine({
      name: "this-computer",
      engineId: OWN_ENGINE,
      capabilities: o.ownTunnels === false ? [] : ["localhost_tunnel"],
      domains: [this.forwards],
    });
    this.transport.listen({ kind: "unix", path: SOCKET }, this.own);
    const open = this.transport.open.bind(this.transport);
    this.transport.open = (engineId, target, options) => {
      this.targets.push({ engineId, target });
      return open(engineId, target, options);
    };
  }

  /** The remote engine answers at forward `port` (as the own engine's forward carries it), presenting `pin`. */
  listenForward(port: number, pin = PIN): () => void {
    return this.transport.listen(FramePipe.forwardAddress(port), this.remote, { spkiSha256: pin });
  }

  listenLan(): () => void {
    return this.transport.listen("tcp:lan:8765", this.remote, { spkiSha256: PIN });
  }

  connections(): EngineConnections {
    return new EngineConnections(this.registry, (engine, forwards) => {
      const connection = new HostConnection({
        engineId: engine.id,
        registry: this.registry,
        dialer: this.dialer,
        client: () => CLIENT,
        timeouts: { callMs: 15_000, handshakeMs: 5_000 },
        wallClock: () => 42,
        clock: () => Date.now(),
        forwards,
      });
      this.connectionsMade.push(connection);
      return connection;
    }, { ...this.forwardOptions(), tunnelCore: this.dialer });
  }

  /** The connections' forward identity: none, one that cannot be read (`null`), or this one. */
  private forwardOptions(): { forwardIdentity?: () => Promise<string> } {
    const identity = this.identity;
    if (identity === undefined) return {};
    return { forwardIdentity: () => (identity === null ? Promise.reject(new Error("store locked")) : Promise.resolve(identity)) };
  }

  /** The tunnels forwards the core was given for the remote engine, in order. */
  tunnelRoutes(): (number | null)[] {
    const selected = new Set<string>();
    return this.transport.tunnelForwards.filter(t => {
      if (t.engineId !== "engine-1") return false;
      if (!t.handle || selected.has(t.handle)) return true;
      selected.add(t.handle);
      expect(t.port).toBeNull(); // Selection, before loopback routing.
      return false;
    }).map(t => t.port);
  }

  /** The own engine and the remote one, connecting. */
  async started(): Promise<{ connections: EngineConnections; remote: HostConnection }> {
    this.registry.setOwnSocket(SOCKET);
    const connections = this.connections();
    connections.start();
    await connections.get(OWN_ENGINE_ID)!.state.first((s) => s.kind === "connected");
    return { connections, remote: connections.get("engine-1")! };
  }

  remoteTargets(): TransportTarget[] {
    return this.targets.filter((t) => t.target.kind === "candidate" && t.target.engineId === "engine-1").map((t) => t.target);
  }

  settle(): Promise<void> {
    return this.transport.settle();
  }
}

function connected(connection: HostConnection): Promise<HostState> {
  return connection.state.first((s) => s.kind === "connected");
}

const remoteOnly = pairedEngineInput({ hosts: ["lan"], tailcat: ADDRESS });

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
});

describe("RemoteForwardsTest", () => {
  it("an engine whose hosts do not answer is reached through one forward of the own engine, shown as no host", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenForward(41_000);
    const { connections, remote } = await f.started();
    const state = await connected(remote);
    expect(state).toMatchObject({ kind: "connected", transport: "forward", host: undefined });
    expect(await remote.forwardPeer(), "the own engine does not know its route yet").toBeNull();
    expect(f.forwards.reads).toEqual(["fwd-1"]);
    expect(f.forwards.opened).toEqual([{ forwardId: "fwd-1", address: ADDRESS, port: 41_000 }]);
    // Its first round may come before the own engine connected (hosts only); the own engine's arrival wakes it.
    expect(f.remoteTargets().at(-1)).toMatchObject({ kind: "candidate", route: { kind: "forward", port: 41_000 } });
    expect(JSON.stringify(f.remoteTargets()), "the core never gets the address").not.toContain(ADDRESS);
    expect(f.forwards.closed, "kept while it is used").toEqual([]);
    expect(connections.forwards.size).toBe(1);
    connections.stop();
  });

  it("reads only the winning forward on its opening session as the path changes", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenForward(41_000);
    const { connections, remote } = await f.started();
    try {
      await connected(remote);
      for (const route of ["relay", "direct", "undetermined"] as const) {
        f.forwards.route = route;
        expect(await remote.forwardPeer()).toBe(route === "undetermined" ? null : route);
      }
      expect(f.forwards.reads).toEqual(["fwd-1", "fwd-1", "fwd-1"]);
    } finally {
      connections.stop();
    }
    expect(await remote.forwardPeer()).toBeNull();
  });

  it("hosts that never answer do not hold the first round: once the own engine is there it starts again with the forward", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenForward(41_000);
    // The hosts swallow the dial (TEST-NET): only the core's connect timeout would end it, or a close.
    const open = f.transport.open.bind(f.transport);
    const close = f.transport.close.bind(f.transport);
    const hanging = new Map<string, (event: TransportEvent) => void>();
    f.transport.open = (engineId, target, options) => {
      if (target.kind === "candidate" && target.route.kind === "direct") {
        f.targets.push({ engineId, target });
        hanging.set(engineId, options.onEvent);
        return Promise.resolve();
      }
      return open(engineId, target, options);
    };
    f.transport.close = (engineId) => {
      const onEvent = hanging.get(engineId);
      if (onEvent === undefined) return close(engineId);
      hanging.delete(engineId);
      queueMicrotask(() => onEvent({ type: "closed", reason: { kind: "requested" } }));
      return Promise.resolve(true);
    };
    const { connections, remote } = await f.started();
    await vi.advanceTimersByTimeAsync(550);
    expect(remote.state.value).toMatchObject({ kind: "connected", transport: "forward" });
    expect(f.remoteTargets().map(t => t.kind === "candidate" && t.route.kind)).toEqual(["direct", "direct", "forward"]);
    expect(hanging.size).toBe(0);
    connections.stop();
  });

  it("an engine reachable by the LAN never gets a forward, connection after connection", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenLan();
    const { connections, remote } = await f.started();
    for (let i = 0; i < 10; i++) {
      expect(await connected(remote)).toMatchObject({ transport: "tcp", host: "lan" });
      remote.restart();
    }
    await connected(remote);
    expect(f.forwards.opened).toEqual([]);
    expect(connections.forwards.size).toBe(0);
    connections.stop();
  });

  it("each new round leases its own forward, and closes it when it stops", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenForward(41_000);
    const { connections, remote } = await f.started();
    await connected(remote);
    for (let i = 0; i < 3; i++) {
      f.listenForward(41_001 + i);
      f.remote.dropConnections();
      await remote.state.first((s) => s.kind === "unreachable");
      await vi.advanceTimersByTimeAsync(20_000);
      expect(await connected(remote)).toMatchObject({ transport: "forward" });
    }
    expect(f.forwards.opened, "one forward for every retry").toHaveLength(4);

    remote.disconnect();
    await f.settle();
    expect(f.forwards.closed).toEqual(["fwd-1", "fwd-2", "fwd-3", "fwd-4"]);
    expect(connections.forwards.size).toBe(0);
    connections.stop();
  });

  it("a forward whose port no longer listens is forgotten: the next round asks for a new one and the engine comes back", async () => {
    const f = new Fixture([remoteOnly]);
    const stopListening = f.listenForward(41_000);
    f.listenForward(41_001);
    const { connections, remote } = await f.started();
    expect(await connected(remote)).toMatchObject({ transport: "forward" });

    // The own engine's session goes on, but the forward's port is gone (its listener stopped): it refuses.
    stopListening();
    f.remote.dropConnections();
    await remote.state.first((s) => s.kind === "unreachable");
    await vi.advanceTimersByTimeAsync(20_000);
    await vi.advanceTimersByTimeAsync(20_000);
    expect(remote.state.value).toMatchObject({ kind: "connected", transport: "forward" });
    expect(f.forwards.opened.map((o) => o.port), "a new forward for the dead one").toEqual([41_000, 41_001]);
    expect(f.forwards.open, "the dead one is let go").toEqual(["fwd-2"]);
    connections.stop();
  });

  it("forgetting the engine closes its forward", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenForward(41_000);
    const { connections, remote } = await f.started();
    await connected(remote);
    connections.unpair("engine-1");
    await f.settle();
    expect(f.forwards.open).toEqual([]);
    connections.stop();
  });

  it("an engine that revokes this device stops being retried, by the LAN and by remote access, and its forward closes", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenForward(41_000);
    const { connections, remote } = await f.started();
    await connected(remote);
    f.remote.closeConnections("revoked");
    const stopped = await remote.state.first((s) => s.kind === "disconnected");
    expect(stopped).toMatchObject({ kind: "disconnected", error: { kind: "unpaired" } });
    await vi.advanceTimersByTimeAsync(60_000);
    expect(f.registry.get("engine-1")).toBeUndefined();
    expect(f.forwards.opened).toHaveLength(1);
    expect(f.forwards.open).toEqual([]);
    // The engine's remote access address leaves the app's data with it (this app keeps no node key: the forward
    // uses the own engine's).
    await f.registry.saved();
    expect(JSON.stringify(f.store.contents), "the stored engines").not.toContain(ADDRESS);
    connections.stop();
  });

  it("when the own engine restarts, a new forward is asked for and the engine comes back on its own", async () => {
    const f = new Fixture([remoteOnly]);
    let unlisten = f.listenForward(41_000);
    const { connections, remote } = await f.started();
    await connected(remote);
    const before = Date.now();

    // The own engine restarts: its forwards end with it (the remote connection through it drops).
    f.own.restart();
    unlisten();
    f.remote.dropConnections();
    unlisten = f.listenForward(41_001);
    await vi.advanceTimersByTimeAsync(30_000);
    expect(remote.state.value).toMatchObject({ kind: "connected", transport: "forward" });
    expect(f.forwards.opened.map((o) => o.port)).toEqual([41_000, 41_001]);
    expect(f.forwards.closed, "the old one went with the old session").toEqual([]);
    expect(Date.now() - before).toBeLessThanOrEqual(30_000);
    connections.stop();
  });

  it("the remote engine is retried as soon as the own engine is back", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenForward(41_000);
    f.listenForward(41_001);
    const { connections, remote } = await f.started();
    await connected(remote);
    // The own engine is down long enough for the remote engine's waits to grow.
    f.own.stop();
    f.remote.dropConnections();
    await vi.advanceTimersByTimeAsync(60_000);
    expect(remote.state.value.kind).toBe("unreachable");
    f.own.start();
    // The own engine's next retry (at most 15 s), then the remote one at once.
    await vi.advanceTimersByTimeAsync(15_000);
    expect(connections.get(OWN_ENGINE_ID)!.state.value.kind).toBe("connected");
    expect(remote.state.value).toMatchObject({ kind: "connected", transport: "forward" });
    connections.stop();
  });

  it("the own engine is asked for the forward with this client's identity", async () => {
    const f = new Fixture([remoteOnly], { identity: "ce".repeat(32) });
    f.listenForward(41_000);
    const { connections, remote } = await f.started();
    await connected(remote);
    expect(f.forwards.opened).toEqual([{ forwardId: "fwd-1", address: ADDRESS, port: 41_000, identity: "ce".repeat(32) }]);
    connections.stop();
  });

  it("without an identity to give, the forward goes with the engine's key", async () => {
    for (const o of [{ identity: null }, { identity: "not-a-sha" }, {}]) {
      const f = new Fixture([remoteOnly], o);
      f.listenForward(41_000);
      const { connections, remote } = await f.started();
      await connected(remote);
      expect(f.forwards.opened, JSON.stringify(o)).toEqual([{ forwardId: "fwd-1", address: ADDRESS, port: 41_000 }]);
      connections.stop();
    }
  });

  it("an own engine that cannot give a forward: the hosts only, unreachable, and asked again next time", async () => {
    const f = new Fixture([remoteOnly]);
    f.forwards.error = new FakeRpcError("unavailable", "no tunnel");
    const { connections, remote } = await f.started();
    const state = await remote.state.first((s) => s.kind === "unreachable");
    expect(state).toMatchObject({ kind: "unreachable", error: { kind: "unreachable" } });
    f.forwards.error = null;
    f.listenForward(41_000);
    await vi.advanceTimersByTimeAsync(20_000);
    expect(remote.state.value).toMatchObject({ kind: "connected", transport: "forward" });
    connections.stop();
  });

  it("the own engine's cap on forwards (rate_limited) leaves the engine unreachable, never unpaired, and it is asked again", async () => {
    const f = new Fixture([remoteOnly]);
    f.forwards.error = new FakeRpcError("rate_limited", "too many forwards");
    const { connections, remote } = await f.started();
    const state = await remote.state.first((s) => s.kind === "unreachable");
    expect(state).toMatchObject({ kind: "unreachable", error: { kind: "unreachable" } });
    expect(f.registry.get("engine-1")).toMatchObject({ tailcat: ADDRESS });
    expect(connections.forwards.size, "a refused forward is not kept").toBe(0);
    f.forwards.error = null;
    f.listenForward(41_000);
    await vi.advanceTimersByTimeAsync(20_000);
    expect(remote.state.value).toMatchObject({ kind: "connected", transport: "forward" });
    expect(f.forwards.opened).toHaveLength(1);
    connections.stop();
  });

  it("a forward that leads to another engine fails on the pin, and is still only one", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenForward(41_000, OTHER_PIN);
    const { connections, remote } = await f.started();
    const state = await remote.state.first((s) => s.kind === "unreachable");
    expect(state).toMatchObject({ error: { kind: "unreachable" } });
    expect(f.forwards.opened).toHaveLength(1);
    expect(f.remote.openConnections).toHaveLength(0);
    connections.stop();
  });

  it("a connection through remote access is not cut to move to the LAN; the next one goes by the LAN and closes the forward", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenForward(41_000);
    const { connections, remote } = await f.started();
    await connected(remote);
    const dials = f.remoteTargets().length;

    // The LAN answers now, and the engine is paired again with other addresses.
    f.listenLan();
    connections.wakeUpAll();
    f.registry.upsert(pairedEngineInput({ hosts: ["lan", "other"], tailcat: ADDRESS }));
    await vi.advanceTimersByTimeAsync(5_000);
    expect(remote.state.value).toMatchObject({ kind: "connected", transport: "forward" });
    expect(f.remoteTargets()).toHaveLength(dials);

    f.remote.dropConnections();
    await vi.advanceTimersByTimeAsync(20_000);
    expect(remote.state.value).toMatchObject({ kind: "connected", transport: "tcp", host: "lan" });
    expect(f.forwards.open, "not needed any more").toEqual([]);
    connections.stop();
  });

  it("a new pin still starts over, even through remote access", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenForward(41_000);
    const { connections, remote } = await f.started();
    await connected(remote);
    const dials = f.remoteTargets().length;
    f.registry.upsert(pairedEngineInput({ hosts: ["lan"], tailcat: ADDRESS, pin: PIN.replace("ab", "ef") }));
    await f.settle();
    expect(f.remoteTargets().length).toBeGreaterThan(dials);
    connections.stop();
  });

  it("losing the local bridge invalidates a live forward even before its socket reports loss", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenForward(41_000);
    f.listenForward(41_001);
    const { connections, remote } = await f.started();
    await connected(remote);
    const first = remote.session.value;
    f.own.dropConnections();
    await f.settle();
    expect(remote.session.value).toBeNull();
    await vi.advanceTimersByTimeAsync(500);
    expect(remote.session.value).not.toBe(first);
    expect(remote.state.value.kind).toBe("connected");
    connections.stop();
  });

  it("stopping every connection ends every forward", async () => {
    const f = new Fixture([remoteOnly, pairedEngineInput({ id: "engine-2", hosts: [], tailcat: `${ADDRESS}2`, pin: OTHER_PIN })]);
    f.listenForward(41_000);
    f.transport.listen(FramePipe.forwardAddress(42_000), new FakeEngine({ engineId: "engine-2" }), { spkiSha256: OTHER_PIN });
    const { connections } = await f.started();
    await connected(connections.get("engine-1")!);
    await connected(connections.get("engine-2")!);
    expect(f.forwards.opened.map((o) => o.address).sort()).toEqual([ADDRESS, `${ADDRESS}2`]);
    connections.stop();
    await f.settle();
    // The own engine closes a forward with the connection that asked for it.
    expect(connections.forwards.size).toBe(0);
    expect(f.own.openConnections).toHaveLength(0);
  });
});

describe("RemoteForwards", () => {
  function forwardsWith(entry: object, session: object | null): RemoteForwards {
    const registry = { get: () => entry } as unknown as EngineRegistry;
    return new RemoteForwards({ registry, ownSession: () => session as never });
  }

  const openSession = (engineId = OWN_ENGINE) => ({
    state: { value: { kind: "open" } },
    host: { engine: { engineId }, capabilities: new Set() },
  });

  it("never asks for a forward to the own engine, to an address over 1 KiB or without an own session", async () => {
    const remote = { kind: "remote", id: "engine-1", tailcat: ADDRESS };
    expect(forwardsWith(remote, openSession()).available("engine-1")).toBe(true);
    expect(forwardsWith(remote, openSession()).available(OWN_ENGINE_ID)).toBe(false);
    expect(forwardsWith(remote, openSession("engine-1")).available("engine-1"), "the own engine under its own id").toBe(false);
    expect(forwardsWith({ ...remote, tailcat: `tc${"a".repeat(1_100)}` }, openSession()).available("engine-1")).toBe(false);
    expect(forwardsWith({ ...remote, tailcat: undefined }, openSession()).available("engine-1")).toBe(false);
    expect(forwardsWith(remote, null).available("engine-1")).toBe(false);
    expect(await forwardsWith({ ...remote, tailcat: `tc${"a".repeat(1_100)}` }, openSession()).port("engine-1")).toBeNull();
  });
});

describe("the loopback tunnels' routes (TunnelRoutes)", () => {
  it("through the forward, wanting tunnels asks the own engine for a forward of tunnels apart and gives its port to the core", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenForward(41_000);
    const { connections, remote } = await f.started();
    await connected(remote);
    expect(f.forwards.opened, "no tunnels until someone wants them").toHaveLength(1);
    expect(f.tunnelRoutes()).toEqual([]);

    const lease = connections.tunnels.want("engine-1");
    await lease.routed();
    expect(f.forwards.opened).toEqual([
      { forwardId: "fwd-1", address: ADDRESS, port: 41_000 },
      { forwardId: "fwd-2", address: ADDRESS, port: 41_001, tunnels: true },
    ]);
    expect(f.tunnelRoutes(), "the tunnels go by their own forward").toEqual([41_001]);

    // A second user shares it; the engine's reconnections through the forward keep it.
    const second = connections.tunnels.want("engine-1");
    await second.routed();
    expect(f.forwards.opened).toHaveLength(2);
    expect(f.tunnelRoutes()).toEqual([41_001]);
    connections.stop();
  });

  it("is let go when nobody wants tunnels any more: the forward closes and the core loses the route; KoeWire's stays", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenForward(41_000);
    const { connections, remote } = await f.started();
    await connected(remote);
    const one = connections.tunnels.want("engine-1");
    const two = connections.tunnels.want("engine-1");
    await one.routed();
    one.release();
    one.release();
    await f.settle();
    expect(f.forwards.openTunnels, "another user still wants them").toEqual(["fwd-2"]);
    two.release();
    await f.settle();
    expect(f.forwards.closed).toEqual(["fwd-2"]);
    expect(f.forwards.open).toEqual(["fwd-1"]);
    expect(f.tunnelRoutes()).toEqual([41_001, null]);
    expect(connections.tunnels.size).toBe(0);
    expect(remote.state.value).toMatchObject({ kind: "connected", transport: "forward" });
    connections.stop();
  });

  it("by the LAN no forward of tunnels is asked for: the core dials the host that answered", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenLan();
    const { connections, remote } = await f.started();
    await connected(remote);
    const lease = connections.tunnels.want("engine-1");
    await lease.routed();
    expect(f.forwards.opened).toEqual([]);
    expect(f.tunnelRoutes()).toEqual([]);
    lease.release();
    connections.stop();
  });

  it("wanted before the engine connects, the forward of tunnels comes once it connects through the forward", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenForward(41_000);
    f.registry.setOwnSocket(SOCKET);
    const connections = f.connections();
    const lease = connections.tunnels.want("engine-1");
    await lease.routed();
    expect(f.tunnelRoutes()).toEqual([]);
    connections.start();
    const remote = connections.get("engine-1")!;
    await connected(remote);
    await lease.routed();
    expect(f.forwards.opened.filter((o) => o.tunnels === true)).toHaveLength(1);
    expect(f.tunnelRoutes()).toEqual([41_001]);
    connections.stop();
  });

  it("an own engine without localhost_tunnel gives no forward of tunnels: never the KoeWire one instead", async () => {
    const f = new Fixture([remoteOnly], { ownTunnels: false });
    f.listenForward(41_000);
    const { connections, remote } = await f.started();
    await connected(remote);
    const lease = connections.tunnels.want("engine-1");
    await lease.routed();
    expect(f.forwards.opened).toEqual([{ forwardId: "fwd-1", address: ADDRESS, port: 41_000 }]);
    expect(f.tunnelRoutes().filter((port) => port !== null), "no route: its tunnels fail, never by KoeWire's forward").toEqual([]);
    connections.stop();
  });

  it("the connection drops or the engine revokes this device: the forward of tunnels closes and the core loses the route", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenForward(41_000);
    const { connections, remote } = await f.started();
    await connected(remote);
    const lease = connections.tunnels.want("engine-1");
    await lease.routed();

    f.remote.dropConnections();
    await remote.state.first((s) => s.kind !== "connected");
    await f.settle();
    expect(f.forwards.openTunnels).toEqual([]);
    expect(f.tunnelRoutes()).toEqual([41_001, null]);

    f.listenForward(41_002);
    // Back through the forward: a new forward of tunnels while it is still wanted.
    await vi.advanceTimersByTimeAsync(20_000);
    await connected(remote);
    await lease.routed();
    expect(f.tunnelRoutes()).toEqual([41_001, null, 41_003]);

    f.remote.closeConnections("revoked");
    await remote.state.first((s) => s.kind === "disconnected");
    await f.settle();
    expect(f.forwards.openTunnels).toEqual([]);
    expect(f.tunnelRoutes().at(-1)).toBeNull();
    lease.release();
    connections.stop();
  });

  it("forgetting the engine closes its forward of tunnels and takes the route back from the core", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenForward(41_000);
    const { connections, remote } = await f.started();
    await connected(remote);
    const lease = connections.tunnels.want("engine-1");
    await lease.routed();
    connections.unpair("engine-1");
    await f.settle();
    expect(f.forwards.open).toEqual([]);
    expect(f.tunnelRoutes()).toEqual([41_001, null]);
    lease.release();
    expect(connections.tunnels.size).toBe(0);
    connections.stop();
  });

  it("a new session of the own engine (its forwards went with the old one) gives the core a new forward of tunnels", async () => {
    const f = new Fixture([remoteOnly]);
    let unlisten = f.listenForward(41_000);
    const { connections, remote } = await f.started();
    await connected(remote);
    const lease = connections.tunnels.want("engine-1");
    await lease.routed();
    expect(f.tunnelRoutes()).toEqual([41_001]);

    f.own.restart();
    unlisten();
    f.remote.dropConnections();
    unlisten = f.listenForward(41_002);
    await vi.advanceTimersByTimeAsync(30_000);
    expect(remote.state.value).toMatchObject({ kind: "connected", transport: "forward" });
    await lease.routed();
    expect(f.forwards.opened.filter((o) => o.tunnels === true).map((o) => o.port)).toEqual([41_001, 41_003]);
    expect(f.tunnelRoutes().at(-1)).toBe(41_003);
    lease.release();
    connections.stop();
  });

  it("stopping the connections lets every forward of tunnels go and takes the routes back; a lease released afterwards changes nothing", async () => {
    const f = new Fixture([remoteOnly]);
    f.listenForward(41_000);
    const { connections, remote } = await f.started();
    await connected(remote);
    const lease = connections.tunnels.want("engine-1");
    await lease.routed();
    connections.stop();
    await f.settle();
    // The own engine closes a forward with the connection that asked for it.
    expect(connections.tunnelForwards.size).toBe(0);
    expect(f.own.openConnections).toHaveLength(0);
    expect(f.tunnelRoutes().at(-1)).toBeNull();
    lease.release();
    expect(connections.tunnels.size).toBe(0);
  });
});

it("a stalled forward setup expires after 12 s and a late port cannot open", async () => {
  const f = new Fixture([pairedEngineInput({ hosts: [], tailcat: ADDRESS })]);
  const connections = f.connections();
  let resolve!: (port: number) => void;
  const port = new Promise<number>(done => { resolve = done; });
  const release = vi.fn();
  vi.spyOn(connections.forwards, "lease").mockReturnValue({ port: () => port, release });
  connections.start();
  const host = connections.get("engine-1")!;
  await vi.advanceTimersByTimeAsync(11_999);
  expect(host.state.value.kind).toBe("connecting");
  await vi.advanceTimersByTimeAsync(1);
  expect(host.state.value).toMatchObject({ kind: "unreachable", retryInMs: 500 });
  resolve(41000);
  await f.settle();
  expect(f.remoteTargets()).toHaveLength(0);
  expect(release).toHaveBeenCalledTimes(1);
  connections.stop();
});

it("resumes through a fresh bridge and never revives a stopped or removed remote", async () => {
  const f = new Fixture([remoteOnly]);
  const lost = f.listenForward(41_000);
  const { connections, remote } = await f.started();
  await connected(remote);
  const own = connections.get(OWN_ENGINE_ID)!.session.value;
  connections.suspend();
  lost();
  f.listenForward(41_001);
  connections.networkChanged();
  await vi.advanceTimersByTimeAsync(30_000);
  expect(f.forwards.open).toEqual([]);
  expect(connections.get(OWN_ENGINE_ID)!.session.value).toBe(own);
  connections.resume();
  await f.settle();
  expect(remote.state.value).toMatchObject({ kind: "connected", transport: "forward" });
  expect(f.forwards.open).toEqual(["fwd-2"]);
  connections.suspend();
  remote.disconnect();
  connections.resume();
  connections.networkChanged();
  await f.settle();
  expect(f.forwards.opened).toHaveLength(2);
  remote.connect();
  connections.suspend();
  await connections.unpair("engine-1");
  connections.resume();
  connections.networkChanged();
  await f.settle();
  expect(connections.get("engine-1")).toBeUndefined();
  expect(f.forwards.open).toEqual([]);
  connections.stop();
});
