/*
 * The role of each engine's connection and `canCall`: the one answer the
 * dispatcher and the screens use, from the method's `x-auth` (koewire) and the capability it needs.
 */
import { FakeHost, KoeWire, type StoreRig, settle, storeRig } from "@koe/testing";
import { RpcMethods } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { ActionResult, type DesktopOs, canCall, connectionRole, roleMayCall, sessionRef } from "../src/index";

const M = RpcMethods;

/** An engine connected over `transport`, with the app on `os`. */
async function engine(o: { os?: DesktopOs; transport?: "unix" | "tcp"; capabilities?: FakeHost["capabilities"] } = {}): Promise<StoreRig> {
  const host = new FakeHost("engine-1");
  host.sessions = [KoeWire.session()];
  if (o.capabilities !== undefined) host.capabilities = o.capabilities;
  const r = await storeRig(host, { connect: false, store: { os: o.os ?? "linux" } });
  r.link.connect({ transport: o.transport ?? "unix" });
  await settle();
  host.calls.length = 0;
  return r;
}

describe("connectionRole", () => {
  it("the own socket on Linux and Windows is desktop_app, on macOS cli, and TCP is device", () => {
    expect(connectionRole("unix", "linux")).toBe("desktop_app");
    expect(connectionRole("unix", "macos")).toBe("cli");
    expect(connectionRole("tcp", "linux")).toBe("device");
    expect(connectionRole("tcp", "macos")).toBe("device");
    // Windows engines give it as Linux ones do (`platform.GrantsDesktopApp`).
    expect(connectionRole("unix", "windows")).toBe("desktop_app");
    expect(connectionRole("tcp", "windows")).toBe("device");
  });

  it("each engine's state exposes the role of its connection", async () => {
    const own = await engine({ os: "linux" });
    const ownOnMac = await engine({ os: "macos" });
    const remote = await engine({ os: "linux", transport: "tcp" });
    expect([own, ownOnMac, remote].map((r) => r.store.state.value.role)).toEqual(["desktop_app", "cli", "device"]);
    expect(own.client.state.value.engine("engine-1")?.state.role).toBe("desktop_app");
  });
});

describe("canCall", () => {
  it("is false when the method's x-auth leaves out the connection's role: engine.shutdown from cli", async () => {
    expect(M.EngineShutdown.auth).toEqual(["desktop_app", "mac_app"]);
    expect(roleMayCall("cli", M.EngineShutdown)).toBe(false);

    const onMac = await engine({ os: "macos" });
    expect(canCall(onMac.client, "engine-1", M.EngineShutdown)).toBe(false);
    expect(canCall(onMac.client, "engine-1", "engine.shutdown")).toBe(false);
    expect(canCall(onMac.client, "engine-1", M.SessionList)).toBe(true);

    const onLinux = await engine({ os: "linux" });
    expect(canCall(onLinux.client, "engine-1", M.EngineShutdown)).toBe(true);

    const remote = await engine({ os: "linux", transport: "tcp" });
    expect(canCall(remote.client, "engine-1", M.EngineShutdown)).toBe(false);
    expect(canCall(remote.client, "engine-1", M.SessionSend)).toBe(true);
  });

  it("is false when the method needs a capability the engine did not announce", async () => {
    expect(M.LoopbackPorts.capability).toBe("localhost_tunnel");
    const without = await engine({ transport: "tcp" });
    expect(canCall(without.client, "engine-1", M.LoopbackPorts)).toBe(false);
    expect(canCall(without.client, "engine-1", M.TaskList)).toBe(true);
    const withTunnels = await engine({ transport: "tcp", capabilities: new Set(["localhost_tunnel"]) });
    expect(canCall(withTunnels.client, "engine-1", M.LoopbackPorts)).toBe(true);
  });

  it("is false for an engine that never gave a welcome or is not in the registry, and keeps the last welcome when it drops", async () => {
    const host = new FakeHost("engine-1");
    const rig = await storeRig(host, { connect: false });
    expect(rig.store.state.value.role).toBeUndefined();
    expect(canCall(rig.client, "engine-1", M.SessionList)).toBe(false);
    expect(canCall(rig.client, "unpaired", M.SessionList)).toBe(false);

    rig.link.connect();
    await settle();
    expect(canCall(rig.client, "engine-1", M.SessionList)).toBe(true);
    expect(canCall(rig.client, "engine-1", M.EngineShutdown)).toBe(true);
    rig.link.drop();
    await settle();
    expect(canCall(rig.client, "engine-1", M.EngineShutdown)).toBe(true);
    // The dispatcher answers apart that it is not connected.
    expect(await rig.dispatcher.request("engine-1", M.EngineShutdown, {})).toEqual(ActionResult.notConnected);
  });

  it("the dispatcher answers unavailable without sending anything when canCall is false", async () => {
    const rig = await engine({ os: "macos" });
    expect(rig.dispatcher.canCall("engine-1", M.EngineShutdown)).toBe(false);
    expect(await rig.dispatcher.request("engine-1", M.EngineShutdown, {})).toEqual(ActionResult.unavailable);
    expect(await rig.dispatcher.request(sessionRef("engine-1", KoeWire.S1), M.LoopbackPorts, {})).toEqual(ActionResult.unavailable);
    expect(rig.host.calls).toEqual([]);
    // What it may call is sent.
    expect((await rig.dispatcher.request("engine-1", M.SessionList, {})).kind).toBe("done");
    expect(rig.host.calls.map((call) => call.method)).toEqual(["session.list"]);
  });
});

describe("the loopback tunnels' capability", () => {
  it("is read from each engine's welcome and kept by engine: one that announces localhost_tunnel opens tunnels, another does not", async () => {
    const withTunnels = await engine({ transport: "tcp", capabilities: new Set(["localhost_tunnel"]) });
    const without = await engine({ transport: "tcp", capabilities: new Set(["push_relay"]) });
    expect(withTunnels.store.state.value.opensTunnels).toBe(true);
    expect(withTunnels.client.state.value.engine("engine-1")?.state.opensTunnels).toBe(true);
    expect(without.store.state.value.opensTunnels).toBe(false);
    // With the engine down it is what its last welcome said.
    withTunnels.link.disconnect();
    await settle();
    expect(withTunnels.store.state.value.opensTunnels).toBe(true);
  });
});
