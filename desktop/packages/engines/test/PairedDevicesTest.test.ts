/*
 * The model of the own engine's paired devices over a stub of the dispatcher, where each answer comes when the test
 * says: the order answers are applied in, the poll's pace, and the Mac's connection states.
 */
import { CallError } from "@koe/koewire-client";
import type { ActionResult } from "@koe/state";
import type { PairedDevice, RpcMethod } from "@koecode/koewire";
import { afterEach, describe, expect, it, vi } from "vitest";
import { type DevicesView, type OwnEngineCalls, PairedDevicesModel, clientKindText, connectionState, indicatorOpensPairing, pairedSummary, revokeFailureText } from "../src/index";

const device = (name: string, connected: boolean): PairedDevice => ({ deviceId: `id-${name}`, name, pairedAt: 0, connected });

/** Calls whose answers wait until the test resolves them, oldest first. */
class StubCalls implements OwnEngineCalls {
  readonly pending: { method: string; params: unknown; resolve(result: ActionResult<unknown>): void }[] = [];

  request<P, R>(method: RpcMethod<P, R>, params: P): Promise<ActionResult<R>> {
    return new Promise((resolve) => this.pending.push({ method: method.name, params, resolve: resolve as (result: ActionResult<unknown>) => void }));
  }

  answer(index: number, result: ActionResult<unknown>): void {
    const [call] = this.pending.splice(index, 1);
    call!.resolve(result);
  }
}

const flush = () => new Promise((resolve) => setTimeout(resolve, 0));
const listed = (...devices: PairedDevice[]): ActionResult<unknown> => ({ kind: "done", value: { devices } });
const view = (load: DevicesView["load"], devices: PairedDevice[] = []): DevicesView => ({ load, devices, failure: null, revoking: false });

afterEach(() => {
  vi.useRealTimers();
});

describe("PairedDevicesModel", () => {
  it("applies answers in the order they were asked: an older list never replaces a newer one", async () => {
    const calls = new StubCalls();
    const model = new PairedDevicesModel(calls);
    const first = model.refresh();
    const second = model.refresh();
    calls.answer(1, listed(device("new", true)));
    await second;
    calls.answer(0, listed(device("old", true), device("gone", false)));
    await first;
    expect(model.view.value.devices.map((d) => d.name)).toEqual(["new"]);
    expect(model.view.value.load).toBe("loaded");
  });

  it("polls every 2 s unless said while a view holds it, never over a list still on its way, and stops with the last view", async () => {
    vi.useFakeTimers();
    const calls = new StubCalls();
    const model = new PairedDevicesModel(calls);
    const releaseA = model.hold();
    const releaseB = model.hold();
    expect(calls.pending).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(4_000);
    expect(calls.pending, "the first list has not come back yet").toHaveLength(1);
    calls.answer(0, listed());
    await vi.advanceTimersByTimeAsync(1_999);
    expect(calls.pending).toHaveLength(0);
    await vi.advanceTimersByTimeAsync(1);
    expect(calls.pending).toHaveLength(1);
    calls.answer(0, listed());
    releaseA();
    releaseA();
    await vi.advanceTimersByTimeAsync(2_000);
    expect(calls.pending, "one view still shows it").toHaveLength(1);
    calls.answer(0, listed());
    releaseB();
    await vi.advanceTimersByTimeAsync(10_000);
    expect(calls.pending).toHaveLength(0);
  });

  it("an engine not connected, or one that drops on the way, leaves no list", async () => {
    const calls = new StubCalls();
    const model = new PairedDevicesModel(calls);
    let refreshing = model.refresh();
    calls.answer(0, listed(device("a", true)));
    await refreshing;
    refreshing = model.refresh();
    calls.answer(0, { kind: "failed", error: CallError.disconnected("device.list", null, true) });
    await refreshing;
    expect(model.view.value).toMatchObject({ load: "no_engine", devices: [] });
    refreshing = model.refresh();
    calls.answer(0, { kind: "not_connected" });
    await refreshing;
    expect(model.view.value.load).toBe("no_engine");
  });

  it("«Desvincular todos» lists again first and revokes each device the engine has now", async () => {
    const calls = new StubCalls();
    const model = new PairedDevicesModel(calls);
    const all = model.revokeAll();
    expect(model.view.value.revoking).toBe(true);
    calls.answer(0, listed(device("a", true), device("b", false)));
    for (const id of ["id-a", "id-b"]) {
      await flush();
      expect(calls.pending[0]).toMatchObject({ method: "device.revoke", params: { deviceId: id } });
      calls.answer(0, { kind: "done", value: {} });
    }
    await flush();
    calls.answer(0, listed());
    await all;
    expect(model.view.value).toEqual(view("loaded"));
  });

  it("not_found is not a failure; other refusals are, until the next unpairing", async () => {
    const calls = new StubCalls();
    const model = new PairedDevicesModel(calls);
    let revoking = model.revoke("id-a");
    calls.answer(0, { kind: "failed", error: CallError.remote("device.revoke", { code: "not_found", message: "no device" }) });
    await flush();
    calls.answer(0, listed());
    await revoking;
    expect(model.view.value.failure).toBeNull();

    revoking = model.revoke("id-b");
    calls.answer(0, { kind: "failed", error: CallError.timeout("device.revoke", 10_000) });
    await flush();
    calls.answer(0, listed(device("b", false)));
    await revoking;
    expect(model.view.value.failure && revokeFailureText(model.view.value.failure)).toBe("link_device_error_timeout");
    model.dismissFailure();
    expect(model.view.value.failure).toBeNull();
  });

  it("has the Mac's connection states, and the indicator opens pairing only with none paired", () => {
    expect(connectionState(view("loaded"))).toEqual({ kind: "not_paired" });
    expect(indicatorOpensPairing(view("loaded"))).toBe(true);
    expect(connectionState(view("loading")), "nothing known yet").toEqual({ kind: "disconnected" });
    expect(connectionState(view("no_engine"))).toEqual({ kind: "disconnected" });
    expect(connectionState(view("loaded", [device("a", false)]))).toEqual({ kind: "disconnected" });
    expect(indicatorOpensPairing(view("loaded", [device("a", false)]))).toBe(false);
    expect(connectionState(view("loaded", [device("a", true), device("b", false)]))).toEqual({ kind: "connected", name: "a" });
    expect(connectionState(view("loaded", [device("a", true), device("b", true)]))).toEqual({ kind: "connected_multiple", count: 2 });
  });

  it("names the client kinds the engine knows, and none for one it does not", () => {
    expect(clientKindText({ kind: "android", deviceName: "x", appVersion: "1", isTablet: true })).toBe("devices_client_android_tablet");
    expect(clientKindText({ kind: "desktop_app", deviceName: "x", appVersion: "1" })).toBe("devices_client_desktop");
    expect(clientKindText(undefined)).toBeNull();
    expect(clientKindText({ kind: "watch" as never, deviceName: "x", appVersion: "1" })).toBeNull();
  });
});

describe("pairedSummary: what the empty home's «Pair your phone» says", () => {
  const at = (name: string, pairedAt: number, connected = false): PairedDevice => ({ deviceId: `id-${name}`, name, pairedAt, connected });

  it("is none until the list came, and with an empty one", () => {
    expect(pairedSummary(view("no_engine", [at("a", 1)]))).toEqual({ kind: "none" });
    expect(pairedSummary(view("loading"))).toEqual({ kind: "none" });
    expect(pairedSummary(view("loaded"))).toEqual({ kind: "none" });
  });

  it("names the connected device, the one the sidebar's indicator names, though another was paired later", () => {
    const devices = view("loaded", [at("old", 1, true), at("new", 9), at("mid", 4)]);
    expect(connectionState(devices)).toEqual({ kind: "connected", name: "old" });
    expect(pairedSummary(devices)).toEqual({ kind: "linked", name: "old", others: 2 });
    // With several connected, the one of them paired last.
    expect(pairedSummary(view("loaded", [at("old", 1, true), at("new", 9), at("mid", 4, true)]))).toEqual({ kind: "linked", name: "mid", others: 2 });
  });

  it("with none connected, names the device paired last, and counts the others", () => {
    expect(pairedSummary(view("loaded", [at("Sam's phone", 5)]))).toEqual({ kind: "linked", name: "Sam's phone", others: 0 });
    expect(pairedSummary(view("loaded", [at("old", 1), at("new", 9), at("mid", 4)]))).toEqual({ kind: "linked", name: "new", others: 2 });
  });
});
