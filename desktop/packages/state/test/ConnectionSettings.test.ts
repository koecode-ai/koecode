import { EngineConnections, EngineRegistry, InMemoryEngineStore, TransportDialer } from "@koe/koewire-client";
import { FakeEngine, FakeRpcError, FramePipe } from "@koe/testing";
import { type LocalNetworkStatus, type RemoteStatus, RpcMethods as M } from "@koecode/koewire";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { EngineStore } from "../src";

const direct: LocalNetworkStatus = { enabled: false, tcp: { state: "off" }, addresses: [], additionalAddress: "office.example" };
const remote: RemoteStatus = { enabled: true, state: "off", relay: { kind: "none" }, forwardNodeKey: "test" };
let connections: EngineConnections;
let store: EngineStore;
beforeEach(() => { vi.useFakeTimers(); });
afterEach(() => {
  store?.close();
  connections?.stop();
  vi.useRealTimers();
});

async function boot() {
  const registry = await EngineRegistry.load(new InMemoryEngineStore());
  const pipe = new FramePipe();
  const own = new FakeEngine({ engineId: "studio" });
  own.handle(M.LocalNetworkStatus, () => ({ status: direct }));
  own.handle(M.RemoteStatus, () => ({ status: remote }));
  pipe.listen({ kind: "unix", path: "/fake/own" }, own);
  connections = EngineConnections.create({ registry, dialer: new TransportDialer(pipe),
    client: () => ({ deviceName: "test", appVersion: "1", capabilities: [] }) });
  connections.start();
  store = new EngineStore(connections.get("own")!, { os: "windows" });
  registry.setOwnSocket("/fake/own");
  await vi.advanceTimersByTimeAsync(0);
  return { own, settings: store.settings, read: () => store.settings.state.value, registry };
}

it("sends one field per edit, publishes confirmed replies and consumes rotations and changes without polling", async () => {
  const { own, settings, read } = await boot();
  expect(read()).toMatchObject({ online: true, direct, remote: { enabled: true, state: "off", relay: { kind: "none" } } });
  expect(store.state.value.role).toBe("desktop_app");
  const patches: unknown[] = [];
  let local = direct, tunnel = remote;
  own.handle(M.LocalNetworkSet, patch => {
    patches.push(patch);
    return { status: local = { ...local, ...patch } };
  });
  own.handle(M.RemoteSet, patch => {
    patches.push(patch);
    return { status: tunnel = { ...tunnel, ...patch } };
  });
  own.handle(M.RemoteRotate, patch => {
    patches.push(patch);
    return { status: { ...tunnel, state: "starting" as const, address: "tcfake" } };
  });
  const relay = { kind: "own" as const, url: "https://relay.example" };
  expect(await settings.edit({ kind: "direct", enabled: true })).toBeNull();
  expect(read().direct?.additionalAddress).toBe("office.example");
  expect(await settings.edit({ kind: "address", additionalAddress: "" })).toBeNull();
  expect(read().direct).toMatchObject({ enabled: true, additionalAddress: "" });
  expect(await settings.edit({ kind: "remote", enabled: false })).toBeNull();
  expect(read().remote?.relay).toEqual(remote.relay);
  expect(await settings.edit({ kind: "relay", relay })).toBeNull();
  expect(read().remote?.enabled).toBe(false);
  expect(await settings.edit({ kind: "remote", enabled: true })).toBeNull();
  expect(await settings.edit({ kind: "rotate" })).toBeNull();
  expect(read().remote).toEqual({ enabled: true, state: "starting", relay });
  expect(patches).toEqual([{ enabled: true }, { additionalAddress: "" }, { enabled: false }, { relay }, { enabled: true }, {}]);
  own.emit({ type: "remote.changed", enabled: true, state: "running", relay, relayFixed: true });
  own.emit({ type: "local_network.changed", status: direct });
  await vi.advanceTimersByTimeAsync(0);
  expect(read()).toMatchObject({ direct, remote: { state: "running" }, can: { relay: false, remote: true } });
  expect(await settings.edit({ kind: "relay", relay: { kind: "none" } })).toEqual({ kind: "lost" });
  expect(patches).toHaveLength(6);
  for (const method of [M.RemoteStatus, M.LocalNetworkStatus]) expect(own.calls.filter(c => c.rpc.method === method.name)).toHaveLength(1);
});

it("serializes across both paths, keeps confirmed values on rejection", async () => {
  const { own, settings, read } = await boot();
  let release!: () => void;
  own.handle(M.RemoteSet, async () => {
    await new Promise<void>(resolve => { release = resolve; });
    throw new FakeRpcError("invalid_params");
  });
  const pending = settings.edit({ kind: "relay", relay: { kind: "own", url: "http://bad.example" } });
  await vi.advanceTimersByTimeAsync(0);
  expect(read()).toMatchObject({ pending: "relay", can: { direct: false }, remote: { relay: remote.relay } });
  expect(await settings.edit({ kind: "direct", enabled: true })).toEqual({ kind: "busy" });
  release();
  expect(await pending).toEqual({ kind: "rejected", code: "invalid_params" });
  expect(read()).toMatchObject({ pending: null, failure: { kind: "rejected" }, remote: { relay: remote.relay } });
  expect(read()).toMatchObject({ direct, can: { direct: true, address: true, rotate: true } });
});

it("keeps a confirmed reply through immediate loss and refreshes on the next supervisor socket", async () => {
  const { own, settings, read, registry } = await boot();
  own.handle(M.LocalNetworkSet, () => ({ status: { ...direct, additionalAddress: "new.example" } }));
  const peer = own.connection;
  const send = peer.send.bind(peer);
  peer.send = frame => {
    send(frame);
    if (frame.message.type === "rpc_result") peer.drop();
  };
  expect(await settings.edit({ kind: "address", additionalAddress: "new.example" })).toBeNull();
  await vi.advanceTimersByTimeAsync(0);
  expect(read()).toMatchObject({ online: false, direct: { additionalAddress: "new.example" }, can: { address: false } });
  registry.setOwnSocket(null);
  registry.setOwnSocket("/fake/own");
  await vi.advanceTimersByTimeAsync(1500);
  expect(read()).toMatchObject({ online: true, direct, can: { address: true } });
  expect(own.calls.filter(c => c.rpc.method === M.LocalNetworkStatus.name)).toHaveLength(2);
});

it("refreshes after a lost reply, reports a failed read and recovers without repeating the edit", async () => {
  const { own, settings, read } = await boot();
  own.handle(M.RemoteSet, () => new Promise<never>(() => {}));
  own.handle(M.RemoteStatus, () => { throw new FakeRpcError("internal"); });
  const pending = settings.edit({ kind: "remote", enabled: false });
  await vi.advanceTimersByTimeAsync(15001);
  expect(await pending).toEqual({ kind: "lost" });
  expect(read()).toMatchObject({ remoteRead: "failed", remote: { enabled: true }, can: { remote: false } });
  own.handle(M.RemoteStatus, () => ({ status: { ...remote, enabled: false } }));
  settings.reload();
  await vi.advanceTimersByTimeAsync(0);
  expect(read()).toMatchObject({ remoteRead: "ready", remote: { enabled: false }, can: { remote: true } });
  expect(own.calls.filter(c => c.rpc.method === M.RemoteSet.name)).toHaveLength(1);
});

it("reports an interrupted write as lost and does not apply its late result after reconnect", async () => {
  const { own, settings, read } = await boot();
  let release!: () => void;
  own.handle(M.LocalNetworkSet, async () => {
    await new Promise<void>(resolve => { release = resolve; });
    return { status: { ...direct, enabled: true } };
  });
  const result = settings.edit({ kind: "direct", enabled: true });
  await vi.advanceTimersByTimeAsync(0);
  own.connection.drop();
  await vi.advanceTimersByTimeAsync(0);
  expect(await result).toEqual({ kind: "lost" });
  expect(read()).toMatchObject({ online: false, pending: null, direct });
  await vi.advanceTimersByTimeAsync(1500);
  release();
  await vi.advanceTimersByTimeAsync(0);
  expect(read()).toMatchObject({ online: true, pending: null, direct, failure: null });
});

it("handles refused edits without exposing the raw engine message", async () => {
  const { own, settings, read } = await boot();
  own.handle(M.LocalNetworkSet, () => { throw new FakeRpcError("unavailable", "opaque"); });
  expect(await settings.edit({ kind: "address", additionalAddress: "office2.example" })).toEqual({ kind: "rejected", code: "unavailable" });
  expect(read().failure).toEqual({ kind: "rejected", code: "unavailable" });
  expect(read().direct).toEqual(direct);
});
