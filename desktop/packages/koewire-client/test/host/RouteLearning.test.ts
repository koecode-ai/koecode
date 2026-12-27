import { FakeEngine, FramePipe } from "@koe/testing";
import { type DirectAddress, type LocalNetworkStatus, RpcMethods as M } from "@koecode/koewire";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { call, EngineConnections, EngineRegistry, JsonEngineStore, TransportDialer } from "../../src";
import { CLIENT, pairedEngineInput } from "../support";

const a = pairedEngineInput({ hosts: ["home.example", "old.ts.net"], port: 8900 });
const b = pairedEngineInput({ id: "engine-2", pin: "bc".repeat(32), hosts: ["other"] });
const rows: DirectAddress[] = [
  { host: "studio.local", port: 9000, kind: "local_name" },
  { host: "STUDIO.local", port: 9000, kind: "additional" },
  { host: "studio.local", port: 9001, kind: "additional" },
  { host: "192.0.2.1", port: 9002, kind: "ip" },
];
const status = (addresses?: readonly DirectAddress[]): LocalNetworkStatus => ({
  enabled: true, tcp: { state: "listening", address: ":9000" }, ...(addresses && { addresses }),
});
let contents: string;
let connections: EngineConnections;
beforeEach(() => {
  vi.useFakeTimers();
  contents = JSON.stringify({ version: 1, engines: [a, b] });
});
afterEach(() => {
  connections?.stop();
  vi.useRealTimers();
});

async function boot(beforeWrite?: () => Promise<void>) {
  connections?.stop();
  const registry = await EngineRegistry.load(new JsonEngineStore({
    read: async () => contents, write: async text => { await beforeWrite?.(); contents = text; }, backup: async () => {},
  }));
  registry.allowSeveral(true);
  const pipe = new FramePipe();
  const first = new FakeEngine({ engineId: a.id });
  const second = new FakeEngine({ engineId: b.id });
  pipe.listen("tcp:old.ts.net:8900", first, { spkiSha256: a.spkiPin });
  pipe.listen("tcp:other:8765", second, { spkiSha256: b.spkiPin });
  const attempts: string[] = [];
  const open = pipe.open.bind(pipe);
  pipe.open = (handle, target, options) => {
    if (target.kind === "candidate" && target.engineId === a.id && target.route.kind === "direct") {
      attempts.push(`${target.route.host}:${target.route.port}`);
    }
    return open(handle, target, options);
  };
  connections = EngineConnections.create({ registry, dialer: new TransportDialer(pipe), client: () => CLIENT });
  async function start(ms = 760) {
    connections.start();
    await vi.advanceTimersByTimeAsync(ms);
    await registry.saved();
  }
  return { registry, pipe, first, second, attempts, start };
}

it("reopens legacy routes until a complete authenticated list, then dials only the replacement and the app endpoint", async () => {
  const old = await boot();
  old.first.handle(M.LocalNetworkStatus, () => ({ status: status() }));
  await old.start();
  expect(old.attempts).toEqual(["home.example:8900", "old.ts.net:8900"]);
  expect(old.registry.get(a.id)).toMatchObject({ routes: { source: "legacy" } });
  const f = await boot();
  f.first.handle(M.LocalNetworkStatus, () => ({ status: status(rows) }));
  f.second.handle(M.LocalNetworkStatus, () => ({ status: status(rows.slice(-1)) }));
  await f.start();
  expect(f.attempts).toEqual(old.attempts);
  expect(f.registry.get(a.id)).toMatchObject({ routes: { source: "engine", rows } });
  expect(f.registry.directRoutes(b.id)).toEqual(rows.slice(-1));
  await f.registry.setAppEndpoint(a.id, { host: "mine.example", port: 8080 });
  const next = await boot();
  await next.start();
  expect(next.attempts).toEqual(["studio.local:9000", "studio.local:9001", "192.0.2.1:9002", "mine.example:8080"]);
});

it("keeps legacy routes when resync replays a withdrawal and current status omits addresses", async () => {
  const f = await boot();
  f.first.handle(M.LocalNetworkStatus, () => ({ status: status() }));
  await f.start();
  f.first.connection.drop();
  f.first.emit({ type: "local_network.changed", status: status([]) });
  await vi.advanceTimersByTimeAsync(1500);
  expect(f.first.connection.receivedTypes).toContain("resync");
  expect(f.registry.get(a.id)).toMatchObject({ routes: { source: "legacy" } });
  f.first.emit({ type: "local_network.changed", status: status([]) });
  await vi.advanceTimersByTimeAsync(0);
  expect(f.registry.directRoutes(a.id)).toEqual([]);
});

it("orders events and setter results ahead of stale reads, preserves absent and invalid lists, and accepts []", async () => {
  const f = await boot();
  let unblock!: () => void;
  f.first.handle(M.LocalNetworkStatus, async () => {
    await new Promise<void>(resolve => { unblock = resolve; });
    return { status: status(rows.slice(-1)) };
  });
  f.first.handle(M.LocalNetworkSet, () => ({ status: status(rows.slice(0, 1)) }));
  await f.start();
  const settings = connections.get(a.id)!.session.value!.settings!.snapshot;
  const change = (addresses?: DirectAddress[]) => f.first.emit({ type: "local_network.changed", status: status(addresses) });
  change(rows);
  await vi.advanceTimersByTimeAsync(0);
  expect(f.registry.get(a.id)).toMatchObject({ routes: { rows } });
  await call(connections.get(a.id)!.session.value!, M.LocalNetworkSet, { enabled: true });
  unblock();
  change();
  change([{ ...rows[0]!, port: 0 }]);
  await vi.advanceTimersByTimeAsync(0);
  expect(settings.value.direct?.addresses).toEqual(rows.slice(0, 1));
  expect(f.registry.directRoutes(a.id)).toEqual(rows.slice(0, 1));
  await f.registry.setAppEndpoint(a.id, { host: "mine", port: 8000 });
  change([]);
  await vi.advanceTimersByTimeAsync(0);
  expect(settings.value.direct?.addresses).toEqual([]);
  expect(f.registry.directRoutes(a.id)).toEqual([{ host: "mine", port: 8000 }]);
  expect(f.registry.get(b.id)).toMatchObject({ routes: { source: "legacy" } });
  const next = await boot();
  await next.start(1);
  expect(next.attempts).toEqual(["mine:8000"]);
  await next.registry.setAppEndpoint(a.id, null);
  expect(next.registry.directRoutes(a.id)).toEqual([]);
});

const nodeKey = "nodekey:" + "ab".repeat(32);
const running = { enabled: true, state: "running" as const, forwardNodeKey: nodeKey };
const off = { ...running, enabled: false, state: "off" as const };
function ownForward(f: Awaited<ReturnType<typeof boot>>) {
  const own = new FakeEngine({ engineId: "own-id", capabilities: ["localhost_tunnel"] });
  own.handle(M.RemoteForwardKey, ({ identity }) => {
    expect(identity).toBe(f.pipe.clientCertificate);
    return { nodeKey };
  });
  own.handle(M.RemoteStatus, () => ({ status: running }));
  f.pipe.listen({ kind: "unix", path: "/fake/own" }, own);
  f.registry.setOwnSocket("/fake/own");
  return own;
}

it("registers on running, waits for the own session and discards late answers across changes and reconnects", async () => {
  const f = await boot();
  f.first.handle(M.RemoteStatus, () => ({ status: running }));
  const keys: string[] = [];
  let unblock!: () => void;
  f.first.handle(M.RemoteTailcat, async params => {
    keys.push(params.nodeKey);
    const n = keys.length;
    if (n === 2 || n === 4) await new Promise<void>(resolve => { unblock = resolve; });
    return { address: "tcfake" + n };
  });
  await f.start();
  expect(keys).toEqual([]);
  const own = ownForward(f);
  await vi.advanceTimersByTimeAsync(0);
  expect(keys).toEqual([nodeKey]);
  expect(f.registry.get(a.id)).toMatchObject({ tailcat: "tcfake1" });
  const changed = async (state: "running" | "starting") => {
    f.first.emit({ type: "remote.changed", enabled: true, state });
    await vi.advanceTimersByTimeAsync(0);
  };
  await changed("starting");
  expect(keys).toHaveLength(1);
  await changed("running");
  await changed("running");
  unblock();
  await vi.advanceTimersByTimeAsync(0);
  expect(f.registry.get(a.id)).toMatchObject({ tailcat: "tcfake3" });
  await changed("running");
  connections.networkChanged();
  await vi.advanceTimersByTimeAsync(260);
  unblock();
  await vi.advanceTimersByTimeAsync(0);
  expect(f.registry.get(a.id)).toMatchObject({ tailcat: "tcfake5" });
  expect(own.calls.filter(c => c.rpc.method === M.RemoteForwardKey.name)).toHaveLength(5);
  expect(f.registry.get(b.id)).not.toHaveProperty("tailcat");
});

it("keeps the configured tunnel through clean shutdown and tries it after reopening", async () => {
  contents = JSON.stringify({ version: 1, engines: [{ ...a, hosts: [], tailcat: "tcold" }, b] });
  const stopped = { ...off, enabled: true, relay: { kind: "own" as const } };
  async function connect() {
    const f = await boot();
    const opened: string[] = [];
    ownForward(f).handle(M.RemoteForward, ({ address }) => {
      opened.push(address);
      f.pipe.listen(FramePipe.forwardAddress(40001), f.first, { spkiSha256: a.spkiPin });
      return { forwardId: "1", port: 40001 };
    });
    f.first.handle(M.RemoteStatus, () => ({ status: stopped }));
    f.first.handle(M.RemoteSet, () => ({ status: stopped }));
    await f.start();
    expect(opened).toContain("tcold");
    expect(f.registry.get(a.id)).toMatchObject({ tailcat: "tcold" });
    return f;
  }
  const f = await connect();
  await call(connections.get(a.id)!.session.value!, M.RemoteSet, { enabled: true });
  expect(f.registry.get(a.id)).toMatchObject({ tailcat: "tcold" });
  f.first.emit({ type: "remote.changed", enabled: true, state: "off", relay: stopped.relay });
  f.first.connection.drop();
  await vi.advanceTimersByTimeAsync(0);
  await f.registry.saved();
  await connect();
});

it("forgets an off tunnel on status and change without touching direct routes or other engines", async () => {
  contents = JSON.stringify({ version: 1, engines: [{ ...a, tailcat: "tcold" }, { ...b, tailcat: "tcother" }] });
  const f = await boot();
  f.first.handle(M.RemoteStatus, () => ({ status: off }));
  await f.start();
  expect(f.registry.get(a.id)).not.toHaveProperty("tailcat");
  await f.registry.setTailcat(a.id, a.spkiPin, "tcnew");
  f.first.emit({ type: "remote.changed", enabled: true, state: "off", relay: { kind: "none" } });
  await vi.advanceTimersByTimeAsync(0);
  const next = await boot();
  expect(next.registry.get(a.id)).not.toHaveProperty("tailcat");
  expect(next.registry.get(a.id)).toMatchObject({ hosts: a.hosts, routes: { source: "legacy" } });
  expect(next.registry.get(b.id)).toMatchObject({ tailcat: "tcother" });
});

it("persists starting before the old tunnel drops, releases its two forwards and registers through the replacement", async () => {
  contents = JSON.stringify({ version: 1, engines: [{ ...a, hosts: [], tailcat: "tcold" }, b] });
  let block: Promise<void> | undefined;
  const f = await boot(async () => { await block; });
  const own = ownForward(f);
  const opened: string[] = [], closed: string[] = [];
  own.handle(M.RemoteForward, ({ address }) => {
    const n = opened.push(address);
    f.pipe.listen(FramePipe.forwardAddress(40000 + n), f.first, { spkiSha256: a.spkiPin });
    return { forwardId: String(n), port: 40000 + n };
  });
  own.handle(M.RemoteForwardClose, ({ forwardId }) => { closed.push(forwardId); return {}; });
  let address = "tcold";
  f.first.handle(M.RemoteStatus, () => ({ status: running }));
  f.first.handle(M.RemoteTailcat, () => ({ address }));
  f.first.handle(M.RemoteSet, () => {
    address = "tcnew";
    return { status: { ...running, state: "starting" as const, address } };
  });
  await f.start();
  const lease = connections.tunnels.want(a.id);
  await lease.routed();
  expect(opened).toEqual(["tcold", "tcold"]);
  const peer = f.first.connection;
  const send = peer.send.bind(peer);
  peer.send = frame => {
    send(frame);
    if (frame.message.type === "rpc_result") peer.drop();
  };
  let release!: () => void;
  block = new Promise<void>(resolve => { release = resolve; });
  const settings = connections.get(a.id)!.session.value!.settings!.snapshot;
  const result = call(connections.get(a.id)!.session.value!, M.RemoteSet, { relay: { kind: "koecode" } });
  await vi.advanceTimersByTimeAsync(600);
  expect(settings.value.remote).toEqual({ enabled: true, state: "starting" });
  expect(own.calls.filter(c => c.rpc.method === M.RemoteStatus.name)).toHaveLength(1);
  expect(opened).toEqual(["tcold", "tcold"]);
  release();
  await result;
  expect(JSON.parse(contents).engines[0].tailcat).toBe("tcnew");
  await vi.advanceTimersByTimeAsync(510);
  await lease.routed();
  expect(opened).toEqual(["tcold", "tcold", "tcnew", "tcnew"]);
  expect(closed.sort()).toEqual(["1", "2"]);
  expect(f.first.calls.filter(c => c.rpc.method === M.RemoteTailcat.name)).toHaveLength(2);
  lease.release();

  f.first.handle(M.RemoteSet, () => ({ status: off }));
  await call(connections.get(a.id)!.session.value!, M.RemoteSet, { enabled: false });
  await vi.advanceTimersByTimeAsync(1500);
  expect(opened).toHaveLength(4);
  const next = await boot();
  expect(next.registry.get(a.id)).toMatchObject({ spkiPin: a.spkiPin, routes: { source: "legacy", rows: [] } });
  expect(next.registry.get(a.id)).not.toHaveProperty("tailcat");
});

it("ignores buffered announcements and sends no status or registration RPC to a losing tunnel", async () => {
  contents = JSON.stringify({ version: 1, engines: [{ ...a, hosts: ["one", "two", "old.ts.net"], tailcat: "tcold" }] });
  const f = await boot();
  f.registry.allowSeveral(false);
  const own = ownForward(f);
  own.handle(M.RemoteForward, () => ({ forwardId: "forward", port: 40000 }));
  own.handle(M.RemoteForwardClose, () => ({}));
  const loser = new FakeEngine({ engineId: a.id });
  f.pipe.listen(FramePipe.forwardAddress(40000), loser, { spkiSha256: a.spkiPin });
  await f.start(1);
  f.registry.allowSeveral(true);
  await vi.advanceTimersByTimeAsync(410);
  expect(loser.connection.welcomed).toBe(true);
  loser.emit({ type: "local_network.changed", status: status([]) });
  loser.emit({ type: "remote.changed", enabled: true, state: "running" });
  await vi.advanceTimersByTimeAsync(110);
  expect(loser.calls).toEqual([]);
  expect(loser.openConnections).toHaveLength(0);
  expect(f.first.calls.map(c => c.rpc.method)).toEqual(expect.arrayContaining([M.LocalNetworkStatus.name, M.RemoteStatus.name]));
  expect(f.registry.get(a.id)).toMatchObject({ routes: { source: "legacy" }, tailcat: "tcold" });
});

it("shares the supervisor socket reads, discards late results and never publishes tunnel credentials", async () => {
  const f = await boot();
  const own = new FakeEngine({ engineId: "studio" });
  f.pipe.listen({ kind: "unix", path: "/fake/own" }, own);
  f.registry.setOwnSocket("/fake/own");
  let release!: () => void;
  own.handle(M.RemoteStatus, async () => {
    await new Promise<void>(resolve => { release = resolve; });
    return { status: { ...running, address: "tcfake" } };
  });
  own.handle(M.LocalNetworkStatus, () => ({ status: status(rows) }));
  await f.start();
  const feed = connections.get("own")!.session.value!.settings!;
  expect(feed.snapshot.value).toMatchObject({ remoteRead: "loading", direct: status(rows) });
  const remote = { state: "off" as const, enabled: true, relay: { kind: "none" as const }, relayFixed: true };
  own.emit({ type: "remote.changed", ...remote });
  await vi.advanceTimersByTimeAsync(0);
  release();
  await vi.advanceTimersByTimeAsync(0);
  expect(feed.snapshot.value.remote).toEqual(remote);
  expect(own.calls.filter(c => c.rpc.method === M.RemoteStatus.name)).toHaveLength(1);
  expect(own.calls.filter(c => c.rpc.method === M.LocalNetworkStatus.name)).toHaveLength(1);
  expect(own.calls.some(c => c.rpc.method === M.RemoteTailcat.name)).toBe(false);
});
