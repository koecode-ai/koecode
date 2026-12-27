/*
 * Android's `core/state` `TasksStateTest`, case by case with the same names: the task lists in the state, their events, and the task actions.
 *
 * What changes: the list is a held list of @koe/state's registry (`taskLists`), so `state.taskLists[scope]` is
 * `state.heldList(taskLists, scope)`; `runCurrent()` is `settle()`, and a `CompletableDeferred` gate is
 * the fake host's `Gate`.
 */
import { ActionResult, EngineState } from "@koe/state";
import { FakeHost, Gate, KoeWire, type StoreRig, settle, storeRig } from "@koe/testing";
import {
  type Frame,
  RpcMethods,
  type Task,
  type TaskStatus,
  type TaskCreateParams,
  type TaskDeleteParams,
  type TaskUpdateParams,
} from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { TaskList, TaskScopeRef, taskLists } from "../src/index";

const scope = TaskScopeRef.project(KoeWire.P1);

function task(id: string, o: { status?: TaskStatus; area?: string | null; title?: string } = {}): Task {
  return {
    id,
    title: o.title ?? `Tarea ${id}`,
    status: o.status ?? "pending",
    priority: "none",
    createdAt: 0,
    ...(o.area === undefined || o.area === null ? {} : { area: o.area }),
  };
}

function upsert(item: Task, seq: number): Frame {
  return KoeWire.event({ type: "task.upsert", scope: "project", scopeId: KoeWire.P1, task: item }, seq);
}

const listOf = (r: StoreRig): TaskList | undefined => r.store.state.value.heldList(taskLists, TaskScopeRef.project(KoeWire.P1));

async function rig(): Promise<StoreRig> {
  const host = new FakeHost("engine-1");
  host.seq = 10;
  host.tasks = new Map([[KoeWire.P1, { tasks: [task("t1", { area: "Web" }), task("t2")], areas: ["Web"] }]]);
  return storeRig(host);
}

describe("TasksStateTest", () => {
  it("a list replaces in place, appends at the end, keeps one spelling per area and reorders", () => {
    const list = TaskList.of({ tasks: [task("t1"), task("t2")], areas: ["web", "App"] });
    expect(list.areas()).toEqual(["App", "web"]);
    const changed = list.upsert(task("t1", { title: "Otra" })).upsert(task("t3", { area: "web" })).upsert(task("t4", { area: "docs" }));
    expect(changed.tasks.map((item) => item.id)).toEqual(["t1", "t2", "t3", "t4"]);
    expect(changed.tasks[0]?.title).toBe("Otra");
    expect(changed.areas()).toEqual(["App", "docs", "web"]);
    expect(changed.reorder(["t4", "t2", "t1", "t3"]).tasks.map((item) => item.id)).toEqual(["t4", "t2", "t1", "t3"]);
    expect(changed.remove(["t2", "t4"]).tasks.map((item) => item.id)).toEqual(["t1", "t3"]);
  });

  it("the areas are the tasks' and the sessions', so an area goes with its last task", () => {
    // As the engine counts them: «docs» and «web» have tasks, «app» is only a session's default.
    const list = TaskList.of({
      tasks: [task("t1", { area: "docs" }), task("t2", { area: "Web" }), task("t3", { area: "web" })],
      areas: ["app", "docs", "Web"],
    });
    expect(list.sessionAreas).toEqual(["app"]);
    expect(list.areas()).toEqual(["app", "docs", "Web"]);

    // Seen against the real engine: the last task of an area deleted by another client, and the chip stayed.
    const docsGone = list.remove(["t1"]);
    expect(docsGone.areas()).toEqual(["app", "Web"]);
    // One task of «web» left, its spelling now.
    expect(docsGone.upsert(task("t2")).areas()).toEqual(["app", "web"]);
    // Moved out of its area: gone.
    expect(docsGone.upsert(task("t2")).upsert(task("t3", { area: null })).areas()).toEqual(["app"]);

    // A session this app knows keeps its area, with or without tasks; blanks are not areas.
    expect(docsGone.areas(["DOCS", "web", null, " "])).toEqual(["app", "DOCS", "Web"]);
    expect(docsGone.upsert(task("t4", { area: "new" })).areas()).toEqual(["app", "new", "Web"]);
  });

  it("events change a held list only when newer than it, and a list not held is not kept", () => {
    const empty = new EngineState("engine-1");
    // No list held: nothing kept.
    expect(empty.reduce(upsert(task("t9"), 50))).toBe(empty);

    const held = empty.withHeldList(taskLists, scope, { tasks: [task("t1"), task("t2")], areas: [] }, 20);
    // At the list's as_of_seq: already in it.
    expect(held.reduce(upsert(task("t1", { title: "Vieja" }), 20))).toBe(held);
    const state = held.reduceAll([
      upsert(task("t3"), 21),
      KoeWire.event({ type: "task.reordered", scope: "project", scopeId: KoeWire.P1, taskIds: ["t3", "t2", "t1"] }, 22),
      KoeWire.event({ type: "task.removed", scope: "project", scopeId: KoeWire.P1, taskIds: ["t2"] }, 23),
    ]);
    expect(state.heldList(taskLists, scope)?.tasks.map((item) => item.id)).toEqual(["t3", "t1"]);
    const other = state.reduce(KoeWire.event({ type: "task.upsert", scope: "session", scopeId: KoeWire.S1, task: task("s1") }, 24));
    // Another scope's event is not kept.
    expect(other).toBe(state);
  });

  it("a list in pages is held once it has them all, with what changed meanwhile after it", async () => {
    const r = await rig();
    r.host.tasks = new Map([
      [KoeWire.P1, { tasks: [task("t1"), task("t2")], areas: ["docs", "Web"], cursor: "a" }],
      // t2 again: its place among the open tasks changed between the two pages.
      [`${KoeWire.P1}#a`, { tasks: [task("t2"), task("t3", { area: "docs" })], areas: ["docs", "Web"], cursor: "b" }],
      [`${KoeWire.P1}#b`, { tasks: [task("t4", { status: "done" })], areas: ["docs", "Web"] }],
    ]);
    const gate = new Gate();
    r.host.gates.set(RpcMethods.TaskList.name, gate);
    const loading = r.dispatcher.loadList("engine-1", taskLists, scope);
    await settle();
    r.session.emit(KoeWire.event({ type: "task.removed", scope: "project", scopeId: KoeWire.P1, taskIds: ["t3"] }, 13));
    r.session.emit(KoeWire.event({ type: "task.reordered", scope: "project", scopeId: KoeWire.P1, taskIds: ["t2", "t1"] }, 14));
    expect(listOf(r)).toBeUndefined();
    gate.open();
    expect(await loading).toEqual(ActionResult.done(undefined));
    await settle();
    expect(listOf(r)?.tasks.map((item) => item.id)).toEqual(["t2", "t1", "t4"]);
    expect(listOf(r)?.areas()).toEqual(["Web"]);

    // After a gap, every page again.
    r.host.gates.clear();
    r.host.calls.length = 0;
    r.session.resynced(true);
    await settle();
    expect(r.host.callsOf(RpcMethods.TaskList).map((call) => call.paramsOf(RpcMethods.TaskList).cursor)).toEqual([undefined, "a", "b"]);
    expect(listOf(r)?.tasks.map((item) => item.id)).toEqual(["t1", "t2", "t3", "t4"]);
  });

  it("a list is loaded with its tasks and areas", async () => {
    const r = await rig();
    expect(await r.dispatcher.loadList("engine-1", taskLists, scope)).toEqual(ActionResult.done(undefined));
    expect(listOf(r)?.tasks.map((item) => item.id)).toEqual(["t1", "t2"]);
    expect(listOf(r)?.areas()).toEqual(["Web"]);
  });

  it("an event that arrives while the list is in flight waits for it and is then applied", async () => {
    const r = await rig();
    const gate = new Gate();
    r.host.gates.set(RpcMethods.TaskList.name, gate);
    const loading = r.dispatcher.loadList("engine-1", taskLists, scope);
    await settle();
    r.session.emit(upsert(task("t3"), 11));
    await settle();
    // The event waits for the list.
    expect(listOf(r)).toBeUndefined();
    gate.open();
    expect(await loading).toEqual(ActionResult.done(undefined));
    await settle();
    expect(listOf(r)?.tasks.map((item) => item.id)).toEqual(["t1", "t2", "t3"]);
  });

  it("a held list is loaded again with the next connection", async () => {
    const r = await rig();
    await r.dispatcher.loadList("engine-1", taskLists, scope);
    r.link.drop();
    r.host.tasks = new Map([[KoeWire.P1, { tasks: [task("t2")], areas: [] }]]);
    r.host.calls.length = 0;
    r.link.connect();
    await settle();
    expect(r.host.callsOf(RpcMethods.TaskList).length).toBe(1);
    expect(listOf(r)?.tasks.map((item) => item.id)).toEqual(["t2"]);
  });

  it("the task actions are requests with their params", async () => {
    const r = await rig();
    const create: TaskCreateParams = { scope: "project", scopeId: KoeWire.P1, title: "Nueva", area: "Web" };
    const update: TaskUpdateParams = { scope: "project", scopeId: KoeWire.P1, taskId: "t1", status: "done", resolution: "Hecho" };
    const remove: TaskDeleteParams = { scope: "project", scopeId: KoeWire.P1, taskIds: ["t2"] };
    expect((await r.dispatcher.request("engine-1", RpcMethods.TaskCreate, create)).kind).toBe("done");
    expect((await r.dispatcher.request("engine-1", RpcMethods.TaskUpdate, update)).kind).toBe("done");
    expect((await r.dispatcher.request("engine-1", RpcMethods.TaskDelete, remove)).kind).toBe("done");
    expect(r.host.calls.map((call) => call.method)).toEqual(["task.create", "task.update", "task.delete"]);
    expect(r.host.calls[0]?.paramsOf(RpcMethods.TaskCreate)).toEqual(create);
    expect(r.host.calls[1]?.paramsOf(RpcMethods.TaskUpdate)).toEqual(update);
    expect(r.host.calls[2]?.paramsOf(RpcMethods.TaskDelete)).toEqual(remove);
  });
});
