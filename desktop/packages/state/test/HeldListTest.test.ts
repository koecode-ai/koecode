/*
 * The lists a screen holds: a kind registered from outside the state (here a test's own
 * `task.list`) is loaded between two events, kept current by its events, and loaded again with the
 * sessions and after a gap. Android has these cases in `TasksStateTest` and its siblings, over fixed
 * fields of the state; the lists themselves are the feature packages'.
 */
import { FakeHost, Gate, KoeWire, type StoreRig, settle, storeRig } from "@koe/testing";
import { type Frame, type PlanListParams, type PlanListResult, RpcMethods, type Task, type TaskListResult } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { ActionResult, EngineState, type HeldListKind, HeldListRegistry } from "../src/index";
import { TEST_TASKS, type TaskScopeRef } from "./support";

const SCOPE: TaskScopeRef = { scope: "project", scopeId: KoeWire.P1 };
const OTHER: TaskScopeRef = { scope: "project", scopeId: "another-project" };

function task(id: string): Task {
  return { id, title: id, status: "pending", priority: "none", createdAt: 0 };
}

function tasks(...ids: string[]): TaskListResult {
  return { tasks: ids.map(task), areas: [] };
}

function upsert(seq: number, id: string, scope: TaskScopeRef = SCOPE): Frame {
  return KoeWire.event({ type: "task.upsert", scope: scope.scope, scopeId: scope.scopeId, task: task(id) }, seq);
}

async function rig(): Promise<StoreRig> {
  const host = new FakeHost("engine-1");
  host.sessions = [KoeWire.session()];
  host.projects = [KoeWire.project()];
  host.seq = 10;
  host.tasks = new Map([[KoeWire.P1, tasks("t1")]]);
  return storeRig(host);
}

const held = (r: StoreRig, scope: TaskScopeRef = SCOPE): string[] | undefined =>
  r.store.state.value.heldList(TEST_TASKS, scope)?.tasks.map((item) => item.id);

/** A list without events whose count goes stale with a session event, as the plans' cards do. */
interface Counted {
  readonly count: number;
  readonly stale: boolean;
}
const COUNTED: HeldListKind<string, PlanListParams, PlanListResult, Counted> = {
  id: "test.counted",
  method: RpcMethods.PlanList,
  keyOf: (projectId) => projectId,
  params: (projectId) => ({ projectId }),
  fromResult: (result) => ({ count: result.plans.length, stale: false }),
  reduce: (list, frame) => (frame.message.type === "session.removed" ? { ...list, stale: true } : null),
  stale: (list) => list.stale,
  reloading: (list) => ({ ...list, stale: false }),
};

describe("HeldListTest", () => {
  it("a kind registered twice is an error that names it", () => {
    const registry = new HeldListRegistry([TEST_TASKS]);
    expect(registry.get("test.tasks")).toBe(TEST_TASKS);
    expect(() => registry.register({ ...TEST_TASKS })).toThrow("test.tasks");
    registry.register(COUNTED);
    expect(registry.all().map((kind) => kind.id)).toEqual(["test.tasks", "test.counted"]);
  });

  it("a list is loaded on demand and its events keep it, the ones already in it ignored", async () => {
    const r = await rig();
    expect(held(r)).toBeUndefined();
    expect(await r.dispatcher.loadList(r.host.engineId, TEST_TASKS, SCOPE)).toEqual(ActionResult.done(undefined));
    expect(r.host.callsOf(RpcMethods.TaskList).map((call) => call.paramsOf(RpcMethods.TaskList))).toEqual([{ scope: "project", scopeId: KoeWire.P1 }]);
    expect(held(r)).toEqual(["t1"]);
    expect(r.client.state.value.held(r.host.engineId, TEST_TASKS, SCOPE)?.tasks).toHaveLength(1);

    r.session.emit(upsert(10, "old"));
    r.session.emit(upsert(11, "t2"));
    // A list no screen loaded is not kept: it comes whole when one asks for it.
    r.session.emit(upsert(12, "elsewhere", OTHER));
    await settle();
    expect(held(r)).toEqual(["t1", "t2"]);
    expect(held(r, OTHER)).toBeUndefined();
    expect(r.store.state.value.heldLists.length).toBe(1);
  });

  it("the events that arrive while a list loads wait for it and are not applied twice", async () => {
    const r = await rig();
    const gate = new Gate();
    r.host.gates.set(RpcMethods.TaskList.name, gate);
    const loading = r.store.load(TEST_TASKS, SCOPE);
    await settle();
    // In the list the engine answers (seq 12), and after it.
    r.host.tasks = new Map([[KoeWire.P1, tasks("t1", "t2")]]);
    r.session.emit(upsert(12, "t2"));
    r.session.emit(upsert(13, "t3"));
    await settle();
    expect(held(r)).toBeUndefined();

    gate.open();
    await loading;
    await settle();
    expect(held(r)).toEqual(["t1", "t2", "t3"]);
  });

  it("every held list is loaded again with the sessions, on a new connection and after a gap", async () => {
    const r = await rig();
    await r.store.load(TEST_TASKS, SCOPE);
    r.host.calls.length = 0;

    r.host.tasks = new Map([[KoeWire.P1, tasks("t1", "t5")]]);
    r.host.seq = 20;
    r.session.resynced(true);
    await settle();
    expect(r.host.calls.map((call) => call.method)).toEqual(["session.list", "project.list", "task.list"]);
    expect(held(r)).toEqual(["t1", "t5"]);

    r.link.drop();
    r.host.tasks = new Map([[KoeWire.P1, tasks("t9")]]);
    r.link.connect();
    await settle();
    expect(held(r)).toEqual(["t9"]);

    // Let go: no longer loaded.
    r.store.release(TEST_TASKS, SCOPE);
    r.host.calls.length = 0;
    r.store.reload();
    await settle();
    expect(r.host.calls.map((call) => call.method)).toEqual(["session.list", "project.list"]);
  });

  it("a list the engine refuses stays as it was and is not asked again with every event", async () => {
    const r = await rig();
    await r.store.load(TEST_TASKS, SCOPE);
    r.host.failing.set(RpcMethods.TaskList.name, "not_found");
    r.session.resynced(true);
    await settle();
    expect(held(r)).toEqual(["t1"]);
    const asked = r.host.callsOf(RpcMethods.TaskList).length;

    r.session.emit(KoeWire.chat(KoeWire.assistantItem("a1", 1, "hola")));
    await settle();
    expect(r.host.callsOf(RpcMethods.TaskList).length).toBe(asked);
    expect(r.host.callsOf(RpcMethods.SessionList).length).toBe(1);
  });

  it("a list is not loaded from an engine that is not connected or not in the registry", async () => {
    const r = await rig();
    r.link.drop();
    r.host.calls.length = 0;
    expect(await r.dispatcher.loadList(r.host.engineId, TEST_TASKS, SCOPE)).toEqual(ActionResult.notConnected);
    expect(await r.dispatcher.loadList("unpaired", TEST_TASKS, SCOPE)).toEqual(ActionResult.notConnected);
    expect(r.host.calls).toEqual([]);
  });

  it("a list an event leaves stale is loaded again at once, once", async () => {
    const r = await rig();
    r.link.drop();
    r.link.connect();
    await settle();
    await r.store.load(COUNTED, KoeWire.P1);
    expect(r.store.state.value.heldList(COUNTED, KoeWire.P1)).toEqual({ count: 0, stale: false });
    r.host.calls.length = 0;

    r.session.emit(KoeWire.removed(KoeWire.S1));
    await settle();
    expect(r.host.calls.map((call) => call.method)).toEqual(["plan.list"]);
    expect(r.store.state.value.heldList(COUNTED, KoeWire.P1)?.stale).toBe(false);
    expect(r.store.state.value.staleLists).toEqual([]);
  });

  it("what a feature asks of every session runs after its lists and before its events", async () => {
    const r = await rig();
    const order: string[] = [];
    r.store.beforeEvents((session) => {
      order.push(`hook:${session === r.link.session.value}:${r.store.state.value.sessionsCurrent}`);
    });
    r.store.events.subscribe((event) => order.push(event.kind));
    r.link.drop();
    const session = r.link.connect();
    session.emit(KoeWire.patch(2, { activity: "working" }, { seq: 11 }));
    await settle();
    expect(order).toEqual(["hook:true:true", "event"]);
  });

  it("the reducers leave the state as it is when no held list takes the event", () => {
    const state = new EngineState("engine-1").withHeldList(TEST_TASKS, SCOPE, tasks("t1"), 10);
    expect(state.reduce(upsert(11, "x", OTHER))).toBe(state);
    expect(state.reduce(upsert(10, "old"))).toBe(state);
    expect(state.withoutHeldList(TEST_TASKS, OTHER)).toBe(state);
    expect(state.withoutHeldList(TEST_TASKS, SCOPE).heldLists).toEqual([]);
  });
});
