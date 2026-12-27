/*
 * The fake engine's remote access, which the window's tests stand on: it answers as the engine does (the same address
 * after turning it off and on, a new one after a rotation, the link's `tc` only while running) and tells every change.
 */
import { PairingLink } from "@koe/koewire-client";
import { FakeEngine, type FakeEngineContext, type RpcFields, paramsFields } from "@koe/testing";
import { KoeValue, type Message, type RpcMethod, RpcMethods } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { FakeDevices, FakeRemoteAccess } from "../src/testing";

function rig() {
  const remote = new FakeRemoteAccess();
  const devices = new FakeDevices({ remote });
  const engine = new FakeEngine({ name: "laptop", domains: [remote, devices] });
  const events: Message[] = [];
  const emit = engine.emit.bind(engine);
  engine.emit = (message) => {
    events.push(message);
    return emit(message);
  };
  const ctx = { engine } as unknown as FakeEngineContext;
  async function call<P, R>(method: RpcMethod<P, R>, params: P): Promise<R> {
    const handler = remote.methods[method.name] ?? devices.methods[method.name];
    const answer = (await handler!(paramsFields(method, params), ctx)) as RpcFields;
    return method.result.fromValue(KoeValue.obj(answer));
  }
  return { remote, devices, events, call };
}

describe("FakeRemoteAccess", () => {
  it("keeps its address across off and on, changes it on rotation, and tells each change", async () => {
    const { remote, events, call } = rig();
    const first = (await call(RpcMethods.RemoteStatus, {})).status;
    expect(first.enabled).toBe(true);
    expect(first.state).toBe("running");
    expect(PairingLink.isTailcatAddress(first.address ?? "")).toBe(true);
    expect(first.forwardNodeKey).toMatch(/^nodekey:[0-9a-f]{64}$/);

    const off = (await call(RpcMethods.RemoteSet, { enabled: false })).status;
    expect(off).toEqual({ relay: { kind: "koecode" }, relayFixed: false, enabled: false, state: "off", forwardNodeKey: first.forwardNodeKey });
    const on = (await call(RpcMethods.RemoteSet, { enabled: true })).status;
    expect(on.address).toBe(first.address);
    const rotated = (await call(RpcMethods.RemoteRotate, {})).status;
    expect(rotated.address).not.toBe(first.address);
    expect(events.map((e) => e.type)).toEqual(["remote.changed", "remote.changed", "remote.changed"]);
    expect(remote.sets).toEqual([false, true]);
    expect(remote.rotations).toBe(1);
  });

  it("preserves the switch when a relay change removes the tunnel", async () => {
    const { call, events } = rig();
    const status = (await call(RpcMethods.RemoteSet, { relay: { kind: "none" } })).status;
    expect(status).toMatchObject({ enabled: true, state: "off" });
    expect(status.address).toBeUndefined();
    expect(events[0]).toMatchObject({ relay: { kind: "none" }, state: "off" });
  });

  it("the link carries tc only while running", async () => {
    const { remote, call } = rig();
    const running = PairingLink.parse((await call(RpcMethods.PairingOpen, {})).link);
    expect(running.tailcat).toBe(remote.address);
    remote.setState("failed", { code: "remote_relay_unreachable", text: "The relay cannot be reached." });
    expect(PairingLink.parse((await call(RpcMethods.PairingOpen, {})).link).tailcat).toBeUndefined();
    expect((await call(RpcMethods.RemoteStatus, {})).status.reason?.code).toBe("remote_relay_unreachable");
  });

  it("opens and closes forwards, and registers node keys", async () => {
    const { remote, call } = rig();
    const forward = await call(RpcMethods.RemoteForward, { address: "tcother" });
    expect(forward.port).toBeGreaterThan(0);
    expect(remote.openForwards.map((f) => f.address)).toEqual(["tcother"]);
    await call(RpcMethods.RemoteForwardClose, { forwardId: forward.forwardId });
    expect(remote.openForwards).toEqual([]);
    expect((await call(RpcMethods.RemoteTailcat, { nodeKey: remote.forwardNodeKey })).address).toBe(remote.address);
    expect(remote.nodeKeys).toEqual([remote.forwardNodeKey]);
  });

  it("a device's route shows only while it is connected", () => {
    const { devices } = rig();
    devices.devices = [{ deviceId: "d1", name: "Pixel", pairedAt: 0, connected: false }];
    devices.setConnected("d1", true, "tailcat_relay");
    expect(devices.devices[0]?.route).toBe("tailcat_relay");
    devices.setConnected("d1", false);
    expect(devices.devices[0]?.route).toBeUndefined();
  });
});
