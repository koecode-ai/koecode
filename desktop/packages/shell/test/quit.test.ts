/*
 * Quitting with the engine of this computer: «Salir» always, «Salir y detener las sesiones»
 * only with `canCall('own', 'engine.shutdown')`, and then the app closes when the engine has.
 */
import { CallError, OWN_ENGINE_ID } from "@koe/koewire-client";
import type { DesktopOs } from "@koe/state";
import { FakeHost, Gate, type StoreRig, settle, storeRig } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ENGINE_STOP_TIMEOUT_MS, QUIT_CHOICE_TEXTS, type QuitResult, quitAndStopSessions, quitChoices, quitWith } from "../src/index";

const SHUTDOWN = "engine.shutdown";

/** The engine of this computer, connected over its socket with the app on `os`. */
async function ownEngine(os: DesktopOs, o: { transport?: "unix" | "tcp"; engineId?: string } = {}): Promise<StoreRig> {
  const host = new FakeHost(o.engineId ?? OWN_ENGINE_ID);
  host.handlers.set(SHUTDOWN, () => new Map());
  const rig = await storeRig(host, { connect: false, store: { os } });
  rig.link.connect({ transport: o.transport ?? "unix" });
  await settle();
  host.calls.length = 0;
  return rig;
}

/** The quit's dependencies over `rig`, with the app's exit noted. */
function app(rig: StoreRig): { client: StoreRig["client"]; dispatcher: StoreRig["dispatcher"]; exit: () => void; exits: () => number } {
  let exits = 0;
  return { client: rig.client, dispatcher: rig.dispatcher, exit: () => void exits++, exits: () => exits };
}

afterEach(() => {
  vi.useRealTimers();
});

describe("quitChoices", () => {
  it("offers both on Linux, where the own socket gives desktop_app", async () => {
    const rig = await ownEngine("linux");
    expect(quitChoices(rig.client)).toEqual(["quit", "quit_and_stop_sessions"]);
    // Each choice has its text.
    const es = createTexts("es");
    expect(quitChoices(rig.client).map((choice) => es.t(QUIT_CHOICE_TEXTS[choice]))).toEqual(["Salir", "Salir y detener las sesiones"]);
  });

  it("offers only «Salir» on macOS, where the own socket gives cli", async () => {
    const rig = await ownEngine("macos");
    expect(quitChoices(rig.client)).toEqual(["quit"]);
  });

  it("offers only «Salir» without the own engine: not connected yet, dropped, or only remote engines", async () => {
    const starting = await storeRig(new FakeHost(OWN_ENGINE_ID), { connect: false });
    expect(quitChoices(starting.client)).toEqual(["quit"]);

    const dropped = await ownEngine("linux");
    dropped.link.drop();
    await settle();
    expect(quitChoices(dropped.client)).toEqual(["quit"]);
    dropped.link.connect();
    await settle();
    expect(quitChoices(dropped.client)).toEqual(["quit", "quit_and_stop_sessions"]);

    // A remote engine that could be stopped is not this computer's.
    const remote = await ownEngine("linux", { engineId: "engine-1" });
    expect(quitChoices(remote.client)).toEqual(["quit"]);
  });
});

describe("quit", () => {
  it("«Salir» closes the app without a word to the engine", async () => {
    const rig = await ownEngine("macos");
    const deps = app(rig);
    expect(await quitWith("quit", deps)).toEqual({ kind: "quit", engineStopped: false });
    expect(deps.exits()).toBe(1);
    expect(rig.host.calls).toEqual([]);
    expect(rig.store.status.value).toBe("connected");
  });

  it("«Salir y detener las sesiones» calls engine.shutdown and closes the app when the engine has closed", async () => {
    const rig = await ownEngine("linux");
    const deps = app(rig);
    let result: QuitResult | undefined;
    void quitWith("quit_and_stop_sessions", deps).then((r) => (result = r));
    await settle();
    // The engine accepted and is still stopping its sessions: the app waits.
    expect(rig.host.callsOf(SHUTDOWN)).toHaveLength(1);
    expect(deps.exits()).toBe(0);
    expect(result).toBeUndefined();

    rig.link.drop();
    await settle();
    expect(deps.exits()).toBe(1);
    expect(result).toEqual({ kind: "quit", engineStopped: true });
  });

  it("an engine that closes before answering counts as stopped", async () => {
    const rig = await ownEngine("linux");
    rig.host.gates.set(SHUTDOWN, new Gate());
    const deps = app(rig);
    const done = quitAndStopSessions(deps);
    await settle();
    expect(deps.exits()).toBe(0);
    rig.link.drop();
    expect(await done).toEqual({ kind: "quit", engineStopped: true });
    expect(deps.exits()).toBe(1);
  });

  it("waits for the local state lock after the connection closes", async () => {
    const rig = await ownEngine("linux");
    const deps = app(rig);
    const gate = new Gate();
    const done = quitAndStopSessions({ ...deps, waitForStop: async () => {
      await gate.opened;
      return true;
    } });
    await settle();
    rig.link.drop();
    await settle();
    expect(deps.exits()).toBe(0);
    gate.open();
    expect(await done).toEqual({ kind: "quit", engineStopped: true });
  });

  it("bounds shutdown even if Windows never receives an answer or a disconnect", async () => {
    vi.useFakeTimers();
    const rig = await ownEngine("windows");
    rig.host.gates.set(SHUTDOWN, new Gate());
    const deps = app(rig);
    const done = quitAndStopSessions(deps);
    await vi.advanceTimersByTimeAsync(ENGINE_STOP_TIMEOUT_MS);
    expect(await done).toEqual({ kind: "not_stopped", result: { kind: "still_connected" } });
    expect(deps.exits()).toBe(0);
  });

  it("an engine that accepted and does not close in time leaves the app open", async () => {
    vi.useFakeTimers();
    const rig = await ownEngine("linux");
    const deps = app(rig);
    let result: QuitResult | undefined;
    void quitAndStopSessions(deps).then((r) => (result = r));
    await settle();
    await vi.advanceTimersByTimeAsync(ENGINE_STOP_TIMEOUT_MS - 1);
    expect(deps.exits()).toBe(0);
    await vi.advanceTimersByTimeAsync(1);
    expect(result?.kind).toBe("not_stopped");
    expect(deps.exits()).toBe(0);
  });

  it("reports a shutdown that never left without waiting for the engine to disconnect", async () => {
    vi.useFakeTimers();
    const rig = await ownEngine("windows");
    rig.host.handlers.set(SHUTDOWN, () => { throw CallError.disconnected(SHUTDOWN, null); });
    const deps = app(rig);
    let result: QuitResult | undefined;
    void quitAndStopSessions(deps).then((r) => (result = r));
    await settle();
    expect(result?.kind).toBe("not_stopped");
    expect(deps.exits()).toBe(0);
  });

  it("where it is not offered, nothing is sent and the app stays open", async () => {
    const rig = await ownEngine("macos");
    const deps = app(rig);
    expect(await quitAndStopSessions(deps)).toEqual({ kind: "not_stopped", result: { kind: "unavailable" } });
    expect(rig.host.calls).toEqual([]);
    expect(deps.exits()).toBe(0);
  });

  it("an engine that refuses leaves the app open, with the reason", async () => {
    const rig = await ownEngine("linux");
    rig.host.failing.set(SHUTDOWN, "internal");
    const deps = app(rig);
    const result = await quitAndStopSessions(deps);
    expect(result.kind).toBe("not_stopped");
    if (result.kind !== "not_stopped" || result.result.kind !== "failed") throw new Error(`unexpected ${JSON.stringify(result)}`);
    expect(result.result.error.kind).toBe("remote");
    expect(deps.exits()).toBe(0);
    // «Salir» is still there.
    expect(await quitWith("quit", deps)).toEqual({ kind: "quit", engineStopped: false });
    expect(deps.exits()).toBe(1);
  });
});
