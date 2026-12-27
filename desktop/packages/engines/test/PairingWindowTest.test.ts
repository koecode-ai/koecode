/*
 * The shared pairing window of the own engine (the Mac's `EnginePairingModel`), over a scripted own engine: what it
 * calls, when, and the phase it shows.
 */
import { CallError, Deferred } from "@koe/koewire-client";
import { ActionResult } from "@koe/state";
import { type PairedDevice, type RpcMethod, RpcMethods } from "@koecode/koewire";
import { afterEach, describe, expect, it } from "vitest";
import { type OwnEngineCalls, PairingWindowModel, newDevice } from "../src/index";

const LINK = `koecode://pair?h=192.168.1.20,laptop.tailnet.ts.net&p=8767&fp=${"ab".repeat(32)}&t=tok1&n=laptop`;

/** The own engine as the model sees it: answers per method, and every call made, in order. */
class ScriptedEngine implements OwnEngineCalls {
  readonly calls: string[] = [];
  /** The link of each `pairing.close`. */
  readonly closed: unknown[] = [];
  connected = true;
  devices: PairedDevice[] = [];
  openAnswer: () => Promise<ActionResult<unknown>> | ActionResult<unknown> = () => this.window();
  private opened = 0;
  now = 1_000_000;

  window(): ActionResult<unknown> {
    this.opened += 1;
    return ActionResult.done({ pin: String(100000 + this.opened), link: LINK.replace("tok1", `tok${this.opened}`), expiresAt: this.now + 300_000 });
  }

  async request<P, R>(method: RpcMethod<P, R>, params: P): Promise<ActionResult<R>> {
    if (!this.connected) return ActionResult.notConnected;
    this.calls.push(method.name);
    if (method.name === RpcMethods.PairingClose.name) this.closed.push((params as { link?: string }).link);
    if (method.name === RpcMethods.DeviceList.name) return ActionResult.done({ devices: this.devices } as R);
    if (method.name === RpcMethods.PairingOpen.name) return (await this.openAnswer()) as ActionResult<R>;
    return ActionResult.done({} as R);
  }

  count(method: { name: string }): number {
    return this.calls.filter((name) => name === method.name).length;
  }
}

const settle = async () => {
  for (let i = 0; i < 5; i++) await new Promise((resolve) => setTimeout(resolve, 0));
};

let models: PairingWindowModel[] = [];
let releases: (() => void)[] = [];

afterEach(() => {
  for (const release of releases.splice(0)) release();
  models = [];
});

function setUp() {
  const engine = new ScriptedEngine();
  // A poll that never fires by itself: the tests call `tick`.
  const model = new PairingWindowModel(engine, { now: () => engine.now, pollIntervalMs: 3_600_000 });
  models.push(model);
  const hold = () => {
    const release = model.hold();
    releases.push(release);
    return release;
  };
  return { engine, model, hold };
}

describe("PairingWindowModel", () => {
  it("completes a starting relay on the same window and keeps the PIN on failure", async () => {
    const { engine, model, hold } = setUp();
    const pending = new Deferred<ActionResult<unknown>>();
    const initial = { pin: "123456", link: LINK, expiresAt: engine.now + 300_000 };
    engine.openAnswer = () => {
      engine.openAnswer = () => pending.promise;
      return ActionResult.done({ ...initial, relayState: "starting" });
    };
    hold();
    await settle();
    expect(model.window?.relayState).toBe("starting");
    pending.resolve(ActionResult.done({ ...initial, relayState: "failed" }));
    await settle();
    expect(model.window).toMatchObject({ ...initial, relayState: "failed" });
  });

  it("opens a window when the first sheet appears: the devices first, then pairing.open, and shows its PIN, link, h and p", async () => {
    const { engine, model, hold } = setUp();
    expect(model.phase.value.kind).toBe("idle");
    hold();
    expect(model.phase.value.kind).toBe("opening");
    await settle();
    expect(engine.calls).toEqual([RpcMethods.DeviceList.name, RpcMethods.PairingOpen.name]);
    const phase = model.phase.value;
    expect(phase.kind).toBe("open");
    if (phase.kind !== "open") return;
    expect(phase.window.pin).toBe("100001");
    expect(phase.window.link).toBe(LINK);
    expect(phase.window.hosts).toEqual(["192.168.1.20", "laptop.tailnet.ts.net"]);
    expect(phase.window.port).toBe(8767);
    expect(model.remainingMs()).toBe(300_000);
  });

  it("two sheets share one window and one PIN; pairing.close goes once, when the last one closes", async () => {
    const { engine, model, hold } = setUp();
    const first = hold();
    await settle();
    const second = hold();
    await settle();
    expect(engine.count(RpcMethods.PairingOpen)).toBe(1);
    first();
    first();
    await settle();
    expect(engine.count(RpcMethods.PairingClose)).toBe(0);
    expect(model.phase.value.kind).toBe("open");
    second();
    await settle();
    expect(engine.closed).toEqual([LINK]);
    expect(model.phase.value.kind).toBe("idle");
  });

  it("a sheet closed while pairing.open is on its way closes the window it gets", async () => {
    const { engine, model, hold } = setUp();
    const answer = new Deferred<ActionResult<unknown>>();
    engine.openAnswer = () => answer.promise;
    const release = hold();
    await settle();
    release();
    answer.resolve(engine.window());
    await settle();
    expect(engine.closed).toEqual([LINK]);
    expect(model.phase.value.kind).toBe("idle");
  });

  it("drops the open code on disconnect and gets a fresh window after reconnect", async () => {
    const { engine, model, hold } = setUp();
    hold();
    await settle();
    const previous = model.window!.link;
    engine.connected = false;
    await model.tick();
    expect(model.phase.value.kind).toBe("no_engine");
    expect(model.window).toBeNull();
    engine.connected = true;
    await model.tick();
    await settle();
    expect(model.window!.link).not.toBe(previous);
  });

  it("without the own engine connected there is no PIN; the window is asked for by itself once it connects", async () => {
    const { engine, model, hold } = setUp();
    engine.connected = false;
    hold();
    await settle();
    expect(model.phase.value.kind).toBe("no_engine");
    expect(model.canRenew).toBe(false);
    await model.tick();
    await settle();
    expect(model.phase.value.kind).toBe("no_engine");
    engine.connected = true;
    await model.tick();
    await settle();
    expect(model.phase.value.kind).toBe("open");
  });

  it("a failed pairing.open shows its error and «Reintentar» asks again", async () => {
    const { engine, model, hold } = setUp();
    engine.openAnswer = () => ActionResult.failed(CallError.remote(RpcMethods.PairingOpen.name, { code: "internal", message: "internal error" }));
    hold();
    await settle();
    const phase = model.phase.value;
    expect(phase.kind).toBe("failed");
    if (phase.kind === "failed") expect(phase.error.code).toBe("internal");
    expect(model.canRenew).toBe(true);
    engine.openAnswer = () => engine.window();
    model.renew();
    await settle();
    expect(model.phase.value.kind).toBe("open");
    expect(engine.count(RpcMethods.PairingOpen)).toBe(2);
  });

  it("expires at expires_at: no PIN, and «Nuevo código» opens another window with another PIN and link", async () => {
    const { engine, model, hold } = setUp();
    hold();
    await settle();
    engine.now += 300_000;
    await model.tick();
    expect(model.phase.value.kind).toBe("expired");
    expect(model.window).toBeNull();
    model.renew();
    await settle();
    const phase = model.phase.value;
    expect(phase.kind === "open" && phase.window.pin).toBe("100002");
    expect(phase.kind === "open" && phase.window.link).toContain("t=tok2");
  });

  it("sees the new device in device.list: «paired» with its name, and no pairing.close afterwards", async () => {
    const { engine, model, hold } = setUp();
    engine.devices = [{ deviceId: "old", name: "Old phone", pairedAt: engine.now - 86_400_000, connected: false }];
    const release = hold();
    await settle();
    await model.tick();
    expect(model.phase.value.kind).toBe("open");
    engine.devices = [...engine.devices, { deviceId: "new", name: "Pixel 9", pairedAt: engine.now + 1_000, connected: true }];
    await model.tick();
    expect(model.phase.value).toEqual({ kind: "paired", deviceName: "Pixel 9" });
    release();
    await settle();
    expect(engine.count(RpcMethods.PairingClose)).toBe(0);
  });

  it("a device not in the baseline but paired before this window is not this window's", () => {
    const since = 1_000_000;
    const devices: PairedDevice[] = [
      { deviceId: "a", name: "A", pairedAt: since - 10_000, connected: false },
      { deviceId: "b", name: "B", pairedAt: since + 5, connected: true },
    ];
    expect(newDevice(devices, new Set(["b"]), since)).toBeUndefined();
    expect(newDevice(devices, new Set(), since)?.name).toBe("B");
  });

  it("polls by itself while a sheet is open, and stops once the last one closes", async () => {
    const engine = new ScriptedEngine();
    const model = new PairingWindowModel(engine, { now: () => engine.now, pollIntervalMs: 10 });
    releases.push(model.hold());
    await new Promise((resolve) => setTimeout(resolve, 80));
    expect(engine.count(RpcMethods.DeviceList)).toBeGreaterThan(2);
    releases.pop()?.();
    expect(engine.calls.at(-1)).toBe(RpcMethods.PairingClose.name);
    const after = engine.calls.length;
    await new Promise((resolve) => setTimeout(resolve, 40));
    expect(engine.calls.length).toBe(after);
  });
});
