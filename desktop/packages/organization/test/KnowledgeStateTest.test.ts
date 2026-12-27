/*
 * Android's `core/state` `KnowledgeStateTest`, case by case with the same names: the knowledge lists in the state (by scope, with their `seq`), their events, and the held lists of
 * every kind loaded again with the sessions.
 *
 * What changes: the lists are held lists of @koe/state's registry (`knowledgeLists`, `taskLists`);
 * `runCurrent()` is `settle()`.
 */
import { ActionResult, EngineState } from "@koe/state";
import { FakeHost, Gate, KoeWire, type StoreRig, settle, storeRig } from "@koe/testing";
import { type Frame, type KnowledgeEntry, type KnowledgeScope, RpcMethods } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { KnowledgeList, KnowledgeScopeRef, TaskScopeRef, knowledgeLists, taskLists } from "../src/index";

const project = KnowledgeScopeRef.project(KoeWire.P1);
const global = KnowledgeScopeRef.GLOBAL;

function entry(id: string, title = `Entrada ${id}`, reviewed = true): KnowledgeEntry {
  return {
    id,
    kind: "note",
    slug: id,
    title,
    description: "",
    tags: [],
    createdAt: 0,
    updatedAt: 0,
    author: "user",
    reviewed,
  };
}

function upsert(item: KnowledgeEntry, seq: number, scope: KnowledgeScope = "project", projectId: string | undefined = KoeWire.P1): Frame {
  return KoeWire.event({ type: "knowledge.upsert", scope, ...(projectId === undefined ? {} : { projectId }), entry: item }, seq);
}

const listOf = (r: StoreRig, ref: KnowledgeScopeRef): KnowledgeList | undefined => r.store.state.value.heldList(knowledgeLists, ref);

async function rig(): Promise<StoreRig> {
  const host = new FakeHost("engine-1");
  host.seq = 10;
  host.knowledge = new Map<string | undefined, { entries: KnowledgeEntry[] }>([
    [KoeWire.P1, { entries: [entry("k2", "beta"), entry("k1", "Alfa", false)] }],
    [undefined, { entries: [entry("g1")] }],
  ]);
  return storeRig(host);
}

describe("KnowledgeStateTest", () => {
  it("a list is sorted by title without case, and an upsert takes its place by title", () => {
    const list = KnowledgeList.of({ entries: [entry("b", "beta"), entry("z", "Zeta"), entry("a", "alfa")] });
    expect(list.entries.map((item) => item.title)).toEqual(["alfa", "beta", "Zeta"]);
    const changed = list.upsert(entry("z", "Aaron")).upsert(entry("c", "Gamma"));
    expect(changed.entries.map((item) => item.title)).toEqual(["Aaron", "alfa", "beta", "Gamma"]);
    expect(changed.remove("a").entries.map((item) => item.id)).toEqual(["z", "b", "c"]);
  });

  it("events change a held list only when newer than it, and a list not held is not kept", () => {
    const empty = new EngineState("engine-1");
    // No list held: nothing kept.
    expect(empty.reduce(upsert(entry("k9"), 50))).toBe(empty);

    const held = empty.withHeldList(knowledgeLists, project, { entries: [entry("k1", undefined, false)] }, 20);
    // At the list's seq: already in it.
    expect(held.reduce(upsert(entry("k1", undefined, true), 20))).toBe(held);
    const state = held.reduceAll([
      upsert(entry("k1", undefined, true), 21),
      upsert(entry("k2"), 22),
      KoeWire.event({ type: "knowledge.removed", scope: "project", projectId: KoeWire.P1, entryId: "k2" }, 23),
    ]);
    expect(state.heldList(knowledgeLists, project)?.entries.map((item) => item.id)).toEqual(["k1"]);
    expect(state.heldList(knowledgeLists, project)?.entries[0]?.reviewed).toBe(true);
    // The global list is not held.
    expect(state.reduce(upsert(entry("g1"), 24, "global", undefined))).toBe(state);

    const withGlobal = state.withHeldList(knowledgeLists, global, { entries: [] }, 24);
    const after = withGlobal.reduce(upsert(entry("g1"), 25, "global", KoeWire.P1));
    // A global event is global, whatever project it names.
    expect(after.heldList(knowledgeLists, global)?.entries.map((item) => item.id)).toEqual(["g1"]);
    expect(after.heldList(knowledgeLists, project)?.entries.map((item) => item.id)).toEqual(["k1"]);
  });

  it("a list is loaded with its own scope only", async () => {
    const r = await rig();
    expect(await r.dispatcher.loadList("engine-1", knowledgeLists, project)).toEqual(ActionResult.done(undefined));
    expect(listOf(r, project)?.entries.map((item) => item.title)).toEqual(["Alfa", "beta"]);
    // Only the list asked for.
    expect(listOf(r, global)).toBeUndefined();
    expect(r.host.callsOf(RpcMethods.KnowledgeList)[0]?.paramsOf(RpcMethods.KnowledgeList)).toEqual(knowledgeLists.params(project));
  });

  it("an event that arrives while the list is in flight waits for it and is then applied", async () => {
    const r = await rig();
    const gate = new Gate();
    r.host.gates.set(RpcMethods.KnowledgeList.name, gate);
    const loading = r.dispatcher.loadList("engine-1", knowledgeLists, project);
    await settle();
    r.session.emit(upsert(entry("k1", "Alfa", true), 11));
    await settle();
    // The event waits for the list.
    expect(listOf(r, project)).toBeUndefined();
    gate.open();
    expect(await loading).toEqual(ActionResult.done(undefined));
    await settle();
    expect(listOf(r, project)?.entries.map((item) => item.reviewed)).toEqual([true, true]);
  });

  it("every held list, tasks and knowledge, is loaded again with the next connection and after a gap", async () => {
    const r = await rig();
    const tasks = TaskScopeRef.project(KoeWire.P1);
    await r.dispatcher.loadList("engine-1", knowledgeLists, project);
    await r.dispatcher.loadList("engine-1", knowledgeLists, global);
    await r.dispatcher.loadList("engine-1", taskLists, tasks);
    r.link.drop();
    r.host.seq = 30;
    r.host.knowledge = new Map([[KoeWire.P1, { entries: [entry("k3")] }]]);
    r.host.tasks = new Map([[KoeWire.P1, { tasks: [], areas: ["web"] }]]);
    r.host.calls.length = 0;
    r.link.connect();
    await settle();
    // The project's and the global list.
    expect(r.host.callsOf(RpcMethods.KnowledgeList).length).toBe(2);
    expect(r.host.callsOf(RpcMethods.TaskList).length).toBe(1);
    expect(listOf(r, project)?.entries.map((item) => item.id)).toEqual(["k3"]);
    expect(r.store.state.value.heldList(taskLists, tasks)?.areas()).toEqual(["web"]);

    r.host.calls.length = 0;
    r.session.resynced(true);
    await settle();
    expect(r.host.callsOf(RpcMethods.KnowledgeList).length).toBe(2);
    expect(r.host.callsOf(RpcMethods.TaskList).length).toBe(1);
  });
});
