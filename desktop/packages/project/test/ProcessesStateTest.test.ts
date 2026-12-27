/*
 * Android's `core/state` `ProcessesStateTest`, case by case with the same names: a
 * project's processes in the state (no `seq`: loaded between two events), their events, and their list loaded again
 * with the sessions.
 *
 * What changes: the list is a held list of @koe/state's registry (`processLists`), so `state.processLists[scope]` is
 * `state.heldList(processLists, scope)`; `runCurrent()` is `settle()` and a `CompletableDeferred` gate is the fake
 * host's `Gate`. The last case loads a tasks list
 * beside it with a kind of its own, as @koe/state's `HeldListTest` does (the real one is @koe/organization's).
 */
import { ActionResult, EngineState, type HeldListKind } from "@koe/state";
import { FakeHost, Gate, KoeWire, type StoreRig, settle, storeRig } from "@koe/testing";
import {
  type Frame,
  type ProjectProcess,
  type ProjectProcessState,
  RpcMethods,
  type TaskListParams,
  type TaskListResult,
} from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { ProcessList, ProcessScopeRef, processLists } from "../src/index";

const OTHER_PROJECT = "9b2f0c3e-5d6a-4e7b-8c9d-0e1f2a3b4c5d";
const scope = ProcessScopeRef.of(KoeWire.P1);

function process(id: string, o: { rev?: number; state?: ProjectProcessState; projectId?: string; name?: string } = {}): ProjectProcess {
  return {
    id,
    projectId: o.projectId ?? KoeWire.P1,
    rev: o.rev ?? 1,
    name: o.name ?? `Proceso ${id}`,
    command: `npm run ${id}`,
    createdAt: 0,
    state: o.state ?? "idle",
  };
}

const upsert = (item: ProjectProcess): Frame => KoeWire.event({ type: "process.upsert", process: item });

const listOf = (r: StoreRig): ProcessList | undefined => r.store.state.value.heldList(processLists, ProcessScopeRef.of(KoeWire.P1));

/** A project's tasks, held beside the processes (the real kind is @koe/organization's). */
const TASKS: HeldListKind<string, TaskListParams, TaskListResult, TaskListResult> = {
  id: "test.tasks",
  method: RpcMethods.TaskList,
  keyOf: (projectId) => projectId,
  params: (projectId) => ({ scope: "project", scopeId: projectId }),
  fromResult: (result) => result,
};

async function rig(): Promise<StoreRig> {
  const host = new FakeHost("engine-1");
  host.seq = 10;
  host.processes = new Map([[KoeWire.P1, { processes: [process("web"), process("tests", { state: "running" })] }]]);
  return storeRig(host);
}

describe("ProcessesStateTest", () => {
  it("an upsert keeps the highest rev, a new process goes at the end, and a removal takes it out", () => {
    const list = ProcessList.of(scope, { processes: [process("a", { rev: 3 }), process("b")] });
    // The same rev: already held.
    expect(list.upsert(process("a", { rev: 3, state: "running" }))).toBe(list);
    // An older rev.
    expect(list.upsert(process("a", { rev: 2, state: "running" }))).toBe(list);
    const changed = list.upsert(process("a", { rev: 4, state: "running" })).upsert(process("c"));
    // In place, and the new one last.
    expect(changed.processes.map((item) => item.id)).toEqual(["a", "b", "c"]);
    expect(changed.get("a")?.state).toBe("running");
    expect(changed.remove("b").processes.map((item) => item.id)).toEqual(["a", "c"]);
    // Only the project's.
    expect(ProcessList.of(scope, { processes: [process("a"), process("x", { projectId: OTHER_PROJECT })] }).processes.map((item) => item.id)).toEqual(["a"]);
  });

  it("events change a held list, and the processes of a project not held are not kept", () => {
    const empty = new EngineState("engine-1");
    // No list held: nothing kept.
    expect(empty.reduce(upsert(process("web")))).toBe(empty);

    const held = empty.withHeldList(processLists, scope, { processes: [process("web")] }, 0);
    const state = held.reduceAll([
      upsert(process("web", { rev: 2, state: "running" })),
      upsert(process("api")),
      upsert(process("otro", { projectId: OTHER_PROJECT })),
      KoeWire.event({ type: "process.removed", projectId: KoeWire.P1, processId: "api" }),
    ]);
    const list = state.heldList(processLists, scope);
    expect(list?.processes.map((item) => item.id)).toEqual(["web"]);
    expect(list?.get("web")?.state).toBe("running");
    // Another project's event is ignored.
    expect(state.heldList(processLists, ProcessScopeRef.of(OTHER_PROJECT))).toBeUndefined();
    expect(state.heldLists.map((entry) => [entry.kind.id, entry.key])).toEqual([["project.processes", scope]]);
  });

  it("a held list the engine refuses is not asked for again on every event", async () => {
    const r = await rig();
    expect(await r.dispatcher.loadList("engine-1", processLists, scope)).toEqual(ActionResult.done(undefined));
    // Its project is removed: the engine answers not_found from then on.
    r.host.failing.set(RpcMethods.ProcessList.name, "not_found");
    r.session.resynced(true);
    await settle();
    r.host.calls.length = 0;
    for (let i = 0; i < 3; i++) r.session.emit(upsert(process("web", { rev: 2 + i })));
    await settle();
    // Events are only applied.
    expect(r.host.calls.map((call) => call.method)).toEqual([]);
  });

  it("a list is loaded with its project", async () => {
    const r = await rig();
    expect(await r.dispatcher.loadList("engine-1", processLists, scope)).toEqual(ActionResult.done(undefined));
    expect(listOf(r)?.processes.map((item) => item.id)).toEqual(["web", "tests"]);
    expect(r.host.callsOf(RpcMethods.ProcessList).map((call) => call.paramsOf(RpcMethods.ProcessList).projectId)).toEqual([KoeWire.P1]);
  });

  it("an event that arrives while the list is in flight waits for it and is then applied", async () => {
    const r = await rig();
    const gate = new Gate();
    r.host.gates.set(RpcMethods.ProcessList.name, gate);
    const loading = r.dispatcher.loadList("engine-1", processLists, scope);
    await settle();
    r.session.emit(upsert(process("web", { rev: 2, state: "running" })));
    await settle();
    // The event waits for the list.
    expect(listOf(r)).toBeUndefined();
    gate.open();
    expect(await loading).toEqual(ActionResult.done(undefined));
    await settle();
    // Applied after the list, not lost.
    expect(listOf(r)?.get("web")?.state).toBe("running");
  });

  it("the process list is loaded again with the tasks after a reconnection and after a gap", async () => {
    const r = await rig();
    await r.dispatcher.loadList("engine-1", processLists, scope);
    await r.dispatcher.loadList("engine-1", TASKS, KoeWire.P1);
    r.link.drop();
    r.host.processes = new Map([[KoeWire.P1, { processes: [process("web", { rev: 5, state: "failed" })] }]]);
    r.host.tasks = new Map([[KoeWire.P1, { tasks: [], areas: ["web"] }]]);
    r.host.calls.length = 0;
    r.link.connect();
    await settle();
    expect(r.host.callsOf(RpcMethods.ProcessList).length).toBe(1);
    expect(r.host.callsOf(RpcMethods.TaskList).length).toBe(1);
    // What the engine has now: «tests» is gone.
    expect(listOf(r)?.processes.map((item) => item.id)).toEqual(["web"]);
    expect(listOf(r)?.get("web")?.state).toBe("failed");

    r.host.calls.length = 0;
    r.session.resynced(true);
    await settle();
    expect(r.host.callsOf(RpcMethods.ProcessList).length).toBe(1);
    expect(r.host.callsOf(RpcMethods.TaskList).length).toBe(1);
  });
});
