/*
 * One state per engine of Koe's escalations and «Pausar a Koe»: `decision.list` held for as long as the app runs,
 * kept by `decision.upsert`, `decision.removed` and `decision.paused`, loaded again after a reconnection;
 * each engine its own. Against the fake host of the state tests and against the fake engine that speaks KoeWire, both
 * with the double of `src/testing/`.
 */
import { EngineConnections, EngineRegistry, HostConnection, InMemoryEngineStore, OWN_ENGINE_ID, TransportDialer } from "@koe/koewire-client";
import { ClientDispatcher, ClientStore } from "@koe/state";
import { FakeEngine, FakeHost, FramePipe, KoeWire, type StoreRig, settle, storeRig } from "@koe/testing";
import { type Frame, RpcMethods } from "@koecode/koewire";
import { afterEach, describe, expect, it, vi } from "vitest";
import { type DecisionInbox, KoeStateKeeper, koeState, reduceInbox } from "../src/index";
import { KoeEngineDouble, decision, installKoeDouble, koeDomains, koeSession } from "../src/testing";

const M = RpcMethods;

const D1 = "d1d1d1d1-0000-4000-8000-000000000001";
const D2 = "d2d2d2d2-0000-4000-8000-000000000002";
const D3 = "d3d3d3d3-0000-4000-8000-000000000003";

const ids = (inbox: DecisionInbox | null | undefined): string[] => inbox?.decisions.map((d) => d.id) ?? [];

/** A fake host with the double installed, its store connected and Koe's state kept. */
async function rig(o: { double?: KoeEngineDouble } = {}): Promise<{ r: StoreRig; double: KoeEngineDouble; stop: () => void }> {
  const host = new FakeHost("engine-a");
  const double = o.double ?? new KoeEngineDouble();
  let current: StoreRig | null = null;
  installKoeDouble(host, double, (frame: Frame) => current?.session.emit(frame));
  const r = await storeRig(host);
  current = r;
  const stop = new KoeStateKeeper(r.client, r.dispatcher).start();
  await settle();
  return { r, double, stop };
}

const stateOf = (r: StoreRig) => koeState(r.client.state.value, r.store.engineId);

afterEach(() => {
  vi.useRealTimers();
});

describe("KoeStateTest", () => {
  it("keeps the open items in the engine's order: blocking first, then the oldest; a closed one leaves", () => {
    const inbox: DecisionInbox = { decisions: [decision(D1, { createdAt: 10 })], koePaused: false };
    const blocking = reduceInbox(inbox, KoeWire.event({ type: "decision.upsert", decision: decision(D2, { createdAt: 20, urgency: "blocking" }) }, 2));
    expect(ids(blocking)).toEqual([D2, D1]);
    const older = reduceInbox(blocking!, KoeWire.event({ type: "decision.upsert", decision: decision(D3, { createdAt: 5 }) }, 3));
    expect(ids(older)).toEqual([D2, D3, D1]);
    // Changed in place: replaced, not repeated.
    const reminded = reduceInbox(older!, KoeWire.event({ type: "decision.upsert", decision: decision(D3, { createdAt: 5, title: "Changed" }) }, 4));
    expect(ids(reminded)).toEqual([D2, D3, D1]);
    expect(reminded?.decisions[1]?.title).toBe("Changed");
    // Answered elsewhere: out of the inbox without reloading.
    const answered = reduceInbox(reminded!, KoeWire.event({ type: "decision.upsert", decision: decision(D2, { status: "answered" }) }, 5));
    expect(ids(answered)).toEqual([D3, D1]);
    expect(ids(reduceInbox(answered!, KoeWire.event({ type: "decision.removed", decisionId: D1 }, 6)))).toEqual([D3]);
    // «Pausar a Koe» comes with the escalations: `decision.paused` changes only it.
    const paused = reduceInbox(answered!, KoeWire.event({ type: "decision.paused", koePaused: true }, 7));
    expect(paused).toEqual({ decisions: answered!.decisions, koePaused: true });
    expect(reduceInbox(answered!, KoeWire.upsert(KoeWire.session()))).toBeNull();
  });

  it("loads the escalations and the pause once the engine is connected, and keeps both with the engine's events", async () => {
    const double = new KoeEngineDouble();
    double.decisions = [decision(D1, { createdAt: 10 }), decision(D2, { status: "withdrawn" })];
    const { r, stop } = await rig({ double });
    expect(r.host.callsOf(M.DecisionList)).toHaveLength(1);
    expect(stateOf(r)?.decisions.map((d) => d.id)).toEqual([D1]);
    expect(stateOf(r)).toMatchObject({ paused: false });

    double.upsertDecision(decision(D3, { createdAt: 5, urgency: "blocking" }));
    await settle();
    expect(stateOf(r)?.decisions.map((d) => d.id)).toEqual([D3, D1]);
    double.removeDecision(D1);
    await settle();
    expect(stateOf(r)?.decisions.map((d) => d.id)).toEqual([D3]);

    // Paused from another client: it shows at once.
    double.setPaused(true);
    await settle();
    expect(stateOf(r)?.paused).toBe(true);

    // Nothing was loaded again for any of it.
    expect(r.host.callsOf(M.DecisionList)).toHaveLength(1);
    stop();
  });

  it("loads both again after a reconnection, with what changed meanwhile, and never twice", async () => {
    const { r, double, stop } = await rig();
    r.link.drop();
    await settle();
    double.decisions = [decision(D1)];
    double.koePaused = true;
    r.link.connect();
    await settle();
    expect(r.host.callsOf(M.DecisionList)).toHaveLength(2);
    expect(stateOf(r)?.decisions.map((d) => d.id)).toEqual([D1]);
    expect(stateOf(r)?.paused).toBe(true);
    stop();
  });

  it("tries a refused load again on the engine's next connection, not on every event", async () => {
    const host = new FakeHost("engine-b");
    host.failing.set(M.DecisionList.name, "internal");
    installKoeDouble(host, new KoeEngineDouble(), (frame) => r.session.emit(frame));
    const r = await storeRig(host);
    const stop = new KoeStateKeeper(r.client, r.dispatcher).start();
    await settle();
    r.session.emit(KoeWire.upsert(KoeWire.session()));
    r.session.emit(KoeWire.upsert(KoeWire.session({ rev: 2 })));
    await settle();
    expect(host.callsOf(M.DecisionList)).toHaveLength(1);
    expect(stateOf(r)?.paused).toBeUndefined();

    host.failing.delete(M.DecisionList.name);
    r.link.drop();
    await settle();
    r.link.connect();
    await settle();
    expect(host.callsOf(M.DecisionList)).toHaveLength(2);
    expect(stateOf(r)?.paused).toBeDefined();
    stop();
  });

  it("knows each engine's Koe by its role", async () => {
    const { r, stop } = await rig();
    expect(stateOf(r)?.koe).toBeUndefined();
    r.session.emit(KoeWire.upsert(koeSession()));
    await settle();
    expect(stateOf(r)?.koe?.role).toBe("orchestrator");
    expect(stateOf(r)?.offersKoe).toBe(true);
    stop();
  });

  it("works the same over KoeWire with the fake engine's domains", async () => {
    vi.useFakeTimers();
    const double = new KoeEngineDouble();
    double.decisions = [decision(D1)];
    const pipe = new FramePipe();
    const engine = new FakeEngine({ name: "este-equipo", domains: koeDomains(double) });
    pipe.listen("unix:/tmp/koe-state.sock", engine);
    const registry = new EngineRegistry(new InMemoryEngineStore());
    // Several engines at once: these tests are about an account with Pro.
    registry.allowSeveral(true);
    registry.setOwnSocket("/tmp/koe-state.sock");
    const dialer = new TransportDialer(pipe);
    const connections = new EngineConnections(
      registry,
      (entry) =>
        new HostConnection({
          engineId: entry.id,
          registry,
          dialer,
          client: () => ({ deviceName: "dev-laptop", appVersion: "0.1.0" }),
          clock: () => Date.now(),
        }),
    );
    const client = ClientStore.following(connections, registry);
    const dispatcher = new ClientDispatcher(client);
    connections.start();
    const stop = new KoeStateKeeper(client, dispatcher).start();
    const run = async (): Promise<void> => {
      for (let i = 0; i < 3; i++) {
        await vi.advanceTimersByTimeAsync(0);
        await pipe.settle();
      }
    };
    await run();
    expect(koeState(client.state.value, OWN_ENGINE_ID)?.decisions.map((d) => d.id)).toEqual([D1]);

    // An answer from here closes the item: its `decision.upsert` takes it out.
    expect(await dispatcher.request(OWN_ENGINE_ID, M.DecisionAnswer, { decisionId: D1, optionIndex: 0 })).toMatchObject({ kind: "done" });
    await run();
    expect(koeState(client.state.value, OWN_ENGINE_ID)?.decisions).toEqual([]);
    expect(double.answers).toEqual([{ decisionId: D1, optionIndex: 0 }]);

    // Koe created by `koe.ensure` arrives as a session; a second call gives the same one.
    const first = await dispatcher.request(OWN_ENGINE_ID, M.KoeEnsure, {});
    const second = await dispatcher.request(OWN_ENGINE_ID, M.KoeEnsure, {});
    await run();
    expect(first).toMatchObject({ kind: "done", value: { created: true } });
    expect(second).toMatchObject({ kind: "done", value: { created: false } });
    expect(koeState(client.state.value, OWN_ENGINE_ID)?.koe?.id).toBe(first.kind === "done" ? first.value.session.id : "");
    stop();
    connections.stop();
  });
});
