/*
 * Android's `app` `TasksViewModelTest`, case by case with the same names: the
 * board (iPhone parity) and what each action sends. What is Compose's stays out.
 *
 * What changes: the view model is `TasksModel`, over the app's store and dispatcher against a `FakeHost`
 * (`storeRig`) instead of a `MutableStateFlow<ClientState>` and `FakeEngineCalls`, so the list is the one
 * the model loads itself, and «what the board sent» is what the host received besides `task.list`.
 * `AreaFilter.Area("WEB")` is `AreaFilter.area("WEB")`, `TaskColumn.Done` is `"done"`, and
 * `ActionProblem.NotConnected` is `{ kind: "not_connected" }`. A session without a project has the
 * session's own board on the desktop, where Android shows none: that case checks it.
 * After them, the cases of the desktop's own (reordering, the engine's refusals).
 */
import type { SessionRef } from "@koe/state";
import { FakeHost, KoeWire, type StoreRig, settle, storeRig } from "@koe/testing";
import { RpcMethods, type Session, type Task, type TaskPriority, type TaskStatus } from "@koecode/koewire";
import { afterEach, describe, expect, it } from "vitest";
import { AreaFilter, TaskScopeRef, TasksModel } from "../src/index";

const ref: SessionRef = { engineId: "e1", sessionId: KoeWire.S1 };
const scope = TaskScopeRef.project(KoeWire.P1);

function task(id: string, o: { status?: TaskStatus; priority?: TaskPriority; area?: string } = {}): Task {
  return { id, title: `Tarea ${id}`, status: o.status ?? "pending", priority: o.priority ?? "none", createdAt: 0, ...(o.area === undefined ? {} : { area: o.area }) };
}

const tasks: readonly Task[] = [
  task("a"),
  task("b", { priority: "medium", area: "web" }),
  task("c", { priority: "high", area: "Web" }),
  task("d", { status: "in_progress", area: "app" }),
  task("e", { status: "done" }),
  task("f", { status: "verified", area: "web" }),
  task("g", { status: "verified" }),
];

let models: TasksModel[] = [];
afterEach(() => {
  for (const model of models) model.dispose();
  models = [];
});

async function rig(o: { taskArea?: string; connect?: boolean; session?: Session } = {}): Promise<StoreRig> {
  const host = new FakeHost("e1");
  host.sessions = [o.session ?? { ...KoeWire.session({ id: KoeWire.S1 }), ...(o.taskArea === undefined ? {} : { taskArea: o.taskArea }) }];
  host.projects = [KoeWire.project()];
  host.tasks = new Map([[KoeWire.P1, { tasks, areas: ["app", "web"] }]]);
  return storeRig(host, { connect: o.connect ?? true });
}

async function modelOf(r: StoreRig): Promise<TasksModel> {
  const model = new TasksModel(r.client, r.dispatcher, ref);
  models.push(model);
  await settle();
  return model;
}

/** What the board sent, in order: every call but the list's, with its params. */
function sent(r: StoreRig): unknown[] {
  return r.host.calls
    .filter((call) => call.method !== RpcMethods.TaskList.name)
    .map((call) => {
      switch (call.method) {
        case RpcMethods.TaskCreate.name:
          return call.paramsOf(RpcMethods.TaskCreate);
        case RpcMethods.TaskUpdate.name:
          return call.paramsOf(RpcMethods.TaskUpdate);
        case RpcMethods.TaskDelete.name:
          return call.paramsOf(RpcMethods.TaskDelete);
        case RpcMethods.TaskReorder.name:
          return call.paramsOf(RpcMethods.TaskReorder);
        default:
          return call.method;
      }
    });
}

const ids = (list: readonly Task[]) => list.map((item) => item.id);
const update = (id: string) => ({ scope: scope.scope, scopeId: scope.id, taskId: id });

describe("TasksViewModelTest", () => {
  it("the board starts on the session's area, sorts pending by priority and counts each column", async () => {
    const model = await modelOf(await rig({ taskArea: "WEB" }));
    const board = model.board.value;
    expect(board.filter).toEqual(AreaFilter.area("WEB"));
    // P1 before P2, the area matched ignoring case.
    expect(ids(board.tasks)).toEqual(["c", "b"]);
    expect(board.counts).toEqual({ pending: 2, in_progress: 0, done: 1 });

    model.selectFilter(AreaFilter.all);
    expect(ids(model.board.value.tasks)).toEqual(["c", "b", "a"]);
    model.selectFilter(AreaFilter.general);
    model.selectColumn("done");
    // «f» and «g» were verified on an older engine: finished, as the rest.
    expect(ids(model.board.value.tasks)).toEqual(["e", "g"]);
    expect(model.board.value.areas).toEqual(["app", "web"]);
  });

  it("the list is loaded when the engine is connected and has none, again when it comes back", async () => {
    const r = await rig({ connect: false });
    await modelOf(r);
    // Not connected: nothing asked.
    expect(r.host.callsOf(RpcMethods.TaskList)).toEqual([]);
    r.link.connect();
    await settle();
    expect(r.host.callsOf(RpcMethods.TaskList).map((call) => call.paramsOf(RpcMethods.TaskList))).toEqual([{ scope: "project", scopeId: KoeWire.P1 }]);
    // Held: not asked again.
    r.host.tasks = new Map([[KoeWire.P1, { tasks: [...tasks, task("h")], areas: [] }]]);
    await settle();
    expect(r.host.callsOf(RpcMethods.TaskList).length).toBe(1);

    // Back after a drop: asked once more (the store reloads what it holds), and the board has it.
    r.link.drop();
    await settle();
    r.link.connect();
    await settle();
    expect(r.host.callsOf(RpcMethods.TaskList).length).toBe(2);
    expect(models[0]!.board.value.counts.pending).toBe(4);
  });

  it("a session without a project has its own board", async () => {
    // The desktop: a session without a project has its own board (scope `session`), with no area filter.
    const noProject = await rig({ session: KoeWire.session({ id: KoeWire.S1, projectId: null }), taskArea: "web" });
    const model = await modelOf(noProject);
    expect(model.board.value.scope).toEqual(TaskScopeRef.session(KoeWire.S1));
    expect(model.board.value.hasAreas).toBe(false);
    expect(model.board.value.newTaskArea).toBeUndefined();
    expect(model.create("x")).toBe(true);
    await settle();
    expect(sent(noProject)).toEqual([{ id: expect.any(String), scope: "session", scopeId: KoeWire.S1, title: "x" }]);
  });

  it("a new task goes to the filtered area, or the session's under All, and shows the pending column", async () => {
    const r = await rig({ taskArea: "app" });
    const model = await modelOf(r);
    model.selectColumn("done");
    expect(model.create("   ")).toBe(false);
    expect(model.create("  Desplegar  ")).toBe(true);
    expect(model.board.value.column).toBe("pending");
    model.selectFilter(AreaFilter.all);
    model.create("Otra");
    model.selectFilter(AreaFilter.general);
    model.create("General");
    await settle();
    expect(sent(r)).toEqual([
      { id: expect.any(String), scope: scope.scope, scopeId: scope.id, title: "Desplegar", area: "app" },
      { id: expect.any(String), scope: scope.scope, scopeId: scope.id, title: "Otra", area: "app" },
      { id: expect.any(String), scope: scope.scope, scopeId: scope.id, title: "General" },
    ]);
  });

  it("adding again a task whose answer was lost gives the same id, and once made, another", async () => {
    const r = await rig();
    const model = await modelOf(r);
    r.host.failing.set(RpcMethods.TaskCreate.name, "internal");
    model.create("Desplegar");
    await settle();
    r.host.failing.clear();
    for (let i = 0; i < 2; i++) {
      model.create("Desplegar");
      await settle();
    }
    const [lost, again, next] = r.host.callsOf(RpcMethods.TaskCreate).map((call) => call.paramsOf(RpcMethods.TaskCreate).id);
    expect(lost).toBeDefined();
    expect(again).toBe(lost);
    expect(next).not.toBe(again);
  });

  it("moving, priority, area and the detail's texts send only what changed", async () => {
    const r = await rig();
    const model = await modelOf(r);
    const a = tasks[0]!;
    const e = tasks[4]!;

    void model.move(a, "pending"); // already there: nothing
    void model.move(a, "in_progress");
    void model.move(e, "done"); // already there: nothing
    void model.move(tasks[5]!, "done"); // there too, however the engine says it
    void model.move(e, "pending");
    model.setPriority(a, "none"); // unchanged
    model.setPriority(a, "high");
    model.setArea(a, " web ");
    model.setArea(tasks[1]!, undefined);
    model.open(a);
    void model.save(a, { title: " ", notes: "  requisito ", resolution: "" });
    void model.save(a, { title: a.title, notes: "", resolution: "" });
    await settle();
    expect(sent(r)).toEqual([
      { ...update("a"), status: "in_progress" },
      { ...update("e"), status: "pending" },
      { ...update("a"), priority: "high" },
      { ...update("a"), area: "web" },
      { ...update("b"), area: "" },
      { ...update("a"), notes: "requisito" },
    ]);
  });

  it("deleting closes the detail, and failures are reported", async () => {
    const r = await rig();
    const model = await modelOf(r);
    model.open(tasks[0]!);
    expect(model.detail.value?.id).toBe("a");
    model.delete(tasks[0]!);
    expect(model.detail.value).toBeUndefined();

    await settle();
    expect(sent(r)).toEqual([{ scope: scope.scope, scopeId: scope.id, taskIds: ["a"] }]);

    r.link.drop();
    await settle();
    await model.move(tasks[4]!, "pending");
    expect(model.problem.value).toEqual({ kind: "not_connected" });
  });
});

describe("TasksModel (the desktop's own)", () => {
  it("reordering sends the visible pending tasks in their new order, and nothing when none moves", async () => {
    const r = await rig();
    const model = await modelOf(r);
    model.selectFilter(AreaFilter.area("web"));
    // On screen: c (P1), b (P2). b above c.
    await model.reorder("b", "c");
    // Already in that place: nothing sent.
    await model.reorder("c", "b");
    model.selectFilter(AreaFilter.all);
    // c, b, a: c to the end.
    await model.reorder("c", null);
    expect(sent(r)).toEqual([
      { scope: scope.scope, scopeId: scope.id, taskIds: ["b", "c"] },
      { scope: scope.scope, scopeId: scope.id, taskIds: ["b", "a", "c"] },
    ]);
  });

  it("an engine's refusal is a problem with its code, and dismissing it clears it", async () => {
    const r = await rig();
    const model = await modelOf(r);
    r.host.failing.set(RpcMethods.TaskUpdate.name, "conflict");
    await model.move(tasks[0]!, "in_progress");
    expect(model.problem.value).toEqual({ kind: "failed", code: "conflict" });
    model.dismissProblem();
    expect(model.problem.value).toBeNull();
  });

  it("an area typed with «Nueva…» takes the spelling the project already has", async () => {
    const model = await modelOf(await rig());
    expect(model.resolveArea(" WEB ")).toBe("web");
    expect(model.resolveArea("docs")).toBe("docs");
    expect(model.resolveArea("  ")).toBeUndefined();
  });
});
