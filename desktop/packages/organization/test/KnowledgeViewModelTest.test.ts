/*
 * Android's `app` `KnowledgeViewModelTest`, case by case with the same names: the
 * knowledge list by scope, the search, and the reader with its review. What is Compose's stays out.
 *
 * What changes: the view models are `KnowledgeModel` and `KnowledgeEntryModel`, over the app's store and
 * dispatcher against a `FakeHost` (`storeRig`) instead of a `MutableStateFlow<ClientState>` and
 * `FakeEngineCalls`. So «the lists loaded» are the `knowledge.list` calls the host received, a list «held»
 * is one loaded before, a refusal is `host.failing`, a call held is a `Gate`, and the engine's events are
 * frames of the fake session. `EngineStatus.Reconnecting` is a link not connected yet. `KnowledgeTab.Project`
 * is `"project"`, `Loadable.Loaded(x)` is `{ kind: "loaded", items: x }`, and so on.
 */
import { FakeHost, Gate, KoeWire, type RpcFields, type StoreRig, readParams, resultFields, settle, storeRig } from "@koe/testing";
import { type KnowledgeEntry, type KnowledgeGetResult, type KnowledgeSearchResult, RpcMethods } from "@koecode/koewire";
import { afterEach, describe, expect, it } from "vitest";
import { KnowledgeScopeRef, knowledgeLists } from "../src/index";
import { KnowledgeItem, KnowledgeWriter, changedAt, skillName } from "../src/knowledge/KnowledgeFacts";
import { KnowledgeEntryModel, KnowledgeModel } from "../src/knowledge/KnowledgeModel";

const project = KnowledgeScopeRef.project(KoeWire.P1);
const global = KnowledgeScopeRef.GLOBAL;

function entry(id: string, o: { title?: string; reviewed?: boolean; updatedAt?: number } = {}): KnowledgeEntry {
  return {
    id,
    kind: "procedure",
    slug: id,
    title: o.title ?? `Entrada ${id}`,
    description: "",
    tags: [],
    createdAt: 0,
    updatedAt: o.updatedAt ?? 0,
    author: "session",
    authorSession: "koecode",
    reviewed: o.reviewed ?? true,
  };
}

const disposables: { dispose(): void }[] = [];
afterEach(() => {
  for (const item of disposables.splice(0)) item.dispose();
});

async function rig(o: { connect?: boolean; held?: ReadonlyMap<string | undefined, readonly KnowledgeEntry[]> } = {}): Promise<StoreRig> {
  const host = new FakeHost("e1");
  host.seq = 1;
  host.knowledge = new Map([...(o.held ?? new Map())].map(([key, entries]) => [key, { entries }]));
  return storeRig(host, { connect: o.connect ?? true });
}

async function list(r: StoreRig, projectId: string | null = KoeWire.P1): Promise<KnowledgeModel> {
  const model = new KnowledgeModel(r.client, r.dispatcher, "e1", projectId ?? undefined, 0);
  disposables.push(model);
  await settle();
  return model;
}

async function reader(r: StoreRig, scope: KnowledgeScopeRef = project): Promise<KnowledgeEntryModel> {
  const model = new KnowledgeEntryModel(r.client, r.dispatcher, "e1", scope, "k1");
  disposables.push(model);
  await settle();
  return model;
}

/** The scopes of the `knowledge.list` calls, in order. */
const loaded = (r: StoreRig) => r.host.callsOf(RpcMethods.KnowledgeList).map((call) => call.paramsOf(RpcMethods.KnowledgeList));
const listParams = (ref: KnowledgeScopeRef) => knowledgeLists.params(ref);
/** The knowledge calls besides the lists, by name. */
const names = (r: StoreRig) => r.host.calls.map((call) => call.method).filter((name) => name.startsWith("knowledge.") && name !== RpcMethods.KnowledgeList.name);

function answerGet(r: StoreRig, result: KnowledgeGetResult): void {
  r.host.handlers.set(RpcMethods.KnowledgeGet.name, () => resultFields(RpcMethods.KnowledgeGet, result));
}

function answerSearch(r: StoreRig, result: KnowledgeSearchResult): void {
  r.host.handlers.set(RpcMethods.KnowledgeSearch.name, () => resultFields(RpcMethods.KnowledgeSearch, result));
}

let seq = 100;
function emit(r: StoreRig, message: Parameters<typeof KoeWire.event>[0]): void {
  r.session.emit(KoeWire.event(message, ++seq));
}

describe("KnowledgeViewModelTest", () => {
  // --- The list ---------------------------------------------------------------------------------------

  it("it starts on the project, loads its list when the engine can answer, and shows it sorted with its scope", async () => {
    const r = await rig({ connect: false, held: new Map([[KoeWire.P1, [entry("b", { title: "beta" }), entry("a", { title: "Alfa" })]]]) });
    const vm = await list(r);
    expect(vm.page.value.tabs).toEqual(["project", "global"]);
    expect(vm.page.value.tab).toBe("project");
    expect(vm.page.value.list).toEqual({ kind: "loading" });
    // Nothing asked while not connected.
    expect(loaded(r)).toEqual([]);

    r.link.connect();
    await settle();
    expect(loaded(r)).toEqual([listParams(project)]);
    const shown = vm.page.value.list;
    if (shown.kind !== "loaded") throw new Error(`not loaded: ${shown.kind}`);
    expect(shown.items.map((item) => item.entry.title)).toEqual(["Alfa", "beta"]);
    expect(new Set(shown.items.map((item) => item.scope))).toEqual(new Set([project]));
    expect(loaded(r).length).toBe(1);
  });

  it("without a project only the global list is there, and the selector loads what the state does not hold", async () => {
    const first = await rig();
    const alone = await list(first, null);
    expect(alone.page.value.tabs).toEqual(["global"]);
    expect(loaded(first)).toEqual([listParams(global)]);

    const r = await rig();
    await r.dispatcher.loadList("e1", knowledgeLists, project);
    r.host.calls.length = 0;
    const vm = await list(r);
    // The project's list is held.
    expect(loaded(r)).toEqual([]);
    expect(vm.page.value.list).toEqual({ kind: "loaded", items: [] });
    vm.select("global");
    await settle();
    expect(loaded(r)).toEqual([listParams(global)]);
    expect(vm.page.value.tab).toBe("global");
  });

  it("a list that did not load shows the error until Reintentar", async () => {
    const r = await rig();
    r.host.failing.set(RpcMethods.KnowledgeList.name, "internal");
    const vm = await list(r);
    expect(vm.page.value.list).toEqual({ kind: "failed" });
    r.host.failing.clear();
    const gate = new Gate();
    r.host.gates.set(RpcMethods.KnowledgeList.name, gate);
    void vm.retry();
    await settle();
    expect(vm.page.value.list).toEqual({ kind: "loading" });
    expect(loaded(r)).toEqual([listParams(project), listParams(project)]);
    gate.open();
  });

  // --- The search -------------------------------------------------------------------------------------

  it("a search asks for the global entries and the project's and shows the hits best first in place of the list", async () => {
    const r = await rig({ held: new Map([[KoeWire.P1, [entry("a")]]]) });
    answerSearch(r, {
      hits: [
        { scope: "project", projectId: KoeWire.P1, entry: entry("p", { title: "Probar" }), score: 11 },
        { scope: "global", entry: entry("g", { title: "Global" }), score: 3 },
      ],
    });
    const vm = await list(r);
    vm.search("  emulador ");
    await settle();
    const searches = r.host.callsOf(RpcMethods.KnowledgeSearch).map((call) => call.paramsOf(RpcMethods.KnowledgeSearch));
    expect(searches).toEqual([{ query: "emulador", projectId: KoeWire.P1 }]);
    const hits = vm.page.value.search;
    expect(hits).toEqual({
      kind: "hits",
      items: [
        { scope: project, entry: entry("p", { title: "Probar" }) },
        { scope: global, entry: entry("g", { title: "Global" }) },
      ] satisfies KnowledgeItem[],
    });
    expect(vm.page.value.query).toBe("  emulador ");

    vm.search(" ");
    await settle();
    // Blank: the list again.
    expect(vm.page.value.search).toBeNull();
    expect(vm.page.value.list.kind).toBe("loaded");
    expect(r.host.callsOf(RpcMethods.KnowledgeSearch).length).toBe(1);
  });

  it("an old search never replaces a newer one", async () => {
    const r = await rig();
    const held = new Gate();
    r.host.handlers.set(RpcMethods.KnowledgeSearch.name, ((params: RpcFields | undefined) => {
      const query = readParams(RpcMethods.KnowledgeSearch, params).query;
      const answer = resultFields(RpcMethods.KnowledgeSearch, { hits: [{ scope: "global", entry: entry(query, { title: query }), score: 1 }] });
      return query === "vieja" ? held.opened.then(() => answer) : answer;
    }) as unknown as (params: RpcFields | undefined) => RpcFields);
    const vm = await list(r);
    vm.search("vieja");
    await settle();
    expect(vm.page.value.search).toEqual({ kind: "searching" });
    vm.search("nueva");
    await settle();
    held.open();
    await settle();
    const shown = vm.page.value.search;
    expect(shown?.kind === "hits" ? shown.items.map((item) => item.entry.title) : shown).toEqual(["nueva"]);
  });

  it("a search that fails can be tried again", async () => {
    const r = await rig();
    r.host.failing.set(RpcMethods.KnowledgeSearch.name, "internal");
    const vm = await list(r);
    vm.search("nada");
    await settle();
    expect(vm.page.value.search).toEqual({ kind: "failed" });
    r.host.failing.clear();
    answerSearch(r, { hits: [] });
    vm.retrySearch();
    await settle();
    expect(vm.page.value.search).toEqual({ kind: "hits", items: [] });
  });

  // --- The reader -------------------------------------------------------------------------------------

  it("the reader reads the entry, marks it reviewed and takes the change from the event", async () => {
    const r = await rig();
    answerGet(r, { entry: entry("k1", { reviewed: false }), body: "# Cuerpo", files: ["a.sh"] });
    const vm = await reader(r);
    expect(r.host.callsOf(RpcMethods.KnowledgeGet).map((call) => call.paramsOf(RpcMethods.KnowledgeGet))).toEqual([{ scope: "project", projectId: KoeWire.P1, entryId: "k1" }]);
    expect(vm.page.value.content).toEqual({ kind: "loaded", entry: entry("k1", { reviewed: false }), body: "# Cuerpo", files: ["a.sh"] });

    const held = new Gate();
    r.host.gates.set(RpcMethods.KnowledgeMarkReviewed.name, held);
    r.host.handlers.set(RpcMethods.KnowledgeMarkReviewed.name, () => resultFields(RpcMethods.KnowledgeMarkReviewed, { entry: entry("k1", { reviewed: true, updatedAt: 9 }) }));
    const marking = vm.markReviewed();
    await settle();
    expect(vm.page.value.marking).toBe(true);
    void vm.markReviewed();
    held.open();
    await marking;
    await settle();
    expect(vm.page.value.marking).toBe(false);
    // One at a time.
    expect(names(r)).toEqual(["knowledge.get", "knowledge.mark_reviewed"]);
    expect(r.host.callsOf(RpcMethods.KnowledgeMarkReviewed)[0]?.paramsOf(RpcMethods.KnowledgeMarkReviewed)).toEqual({ scope: "project", projectId: KoeWire.P1, entryId: "k1" });
    // Not from the result.
    const content = () => vm.page.value.content as Extract<typeof vm.page.value.content, { kind: "loaded" }>;
    expect(content().entry.reviewed).toBe(false);

    answerGet(r, { entry: entry("k1", { reviewed: true, updatedAt: 9 }), body: "# Cuerpo", files: ["a.sh"] });
    emit(r, { type: "knowledge.upsert", scope: "global", entry: entry("k1", { title: "Otra" }) });
    await settle();
    // Another scope's entry.
    expect(content().entry.title).toBe("Entrada k1");
    emit(r, { type: "knowledge.upsert", scope: "project", projectId: KoeWire.P1, entry: entry("k1", { reviewed: true, updatedAt: 9 }) });
    await settle();
    expect(content().entry.reviewed).toBe(true);
    // Changed: its body read again.
    expect(names(r).filter((name) => name === "knowledge.get").length).toBe(2);
  });

  it("an entry that is gone says so, and one that did not load can be tried again", async () => {
    const r = await rig();
    r.host.failing.set(RpcMethods.KnowledgeGet.name, "not_found");
    expect((await reader(r)).page.value.content).toEqual({ kind: "gone" });

    r.host.failing.set(RpcMethods.KnowledgeGet.name, "internal");
    const vm = await reader(r);
    expect(vm.page.value.content).toEqual({ kind: "failed" });
    r.host.failing.clear();
    answerGet(r, { entry: entry("k1"), body: "", files: [] });
    vm.retry();
    await settle();
    expect(vm.page.value.content.kind).toBe("loaded");
    emit(r, { type: "knowledge.removed", scope: "project", projectId: KoeWire.P1, entryId: "k1" });
    await settle();
    expect(vm.page.value.content).toEqual({ kind: "gone" });
  });

  it("an entry open is read again when the engine comes back and after a gap, what it missed shown", async () => {
    const r = await rig();
    answerGet(r, { entry: entry("k1"), body: "uno", files: [] });
    const vm = await reader(r);

    // Changed while this computer was away: no event reached it.
    answerGet(r, { entry: entry("k1", { updatedAt: 5 }), body: "dos", files: [] });
    r.link.drop();
    await settle();
    r.link.connect();
    await settle();
    expect(vm.page.value.content.kind === "loaded" ? vm.page.value.content.body : vm.page.value.content).toBe("dos");

    // Removed during a gap.
    r.host.handlers.delete(RpcMethods.KnowledgeGet.name);
    r.host.failing.set(RpcMethods.KnowledgeGet.name, "not_found");
    r.session.resynced(true);
    await settle();
    expect(vm.page.value.content).toEqual({ kind: "gone" });
  });

  // --- The model --------------------------------------------------------------------------------------

  it("a procedure's skill name, the writer and a date never in the future", () => {
    expect(skillName(global, "publicar")).toBe("/global:publicar");
    expect(skillName(project, "probar")).toBe("/project:probar");
    expect(KnowledgeWriter.of(entry("k"))).toEqual({ kind: "session", name: "koecode" });
    const { authorSession: _, ...withoutSession } = entry("k");
    expect(KnowledgeWriter.of(withoutSession)).toEqual({ kind: "unknown" });
    expect(KnowledgeWriter.of({ ...entry("k"), author: "robot" as KnowledgeEntry["author"] })).toEqual({ kind: "unknown" });
    expect(KnowledgeWriter.of({ ...entry("k"), author: "orchestrator" })).toEqual({ kind: "orchestrator" });
    expect(changedAt(entry("k", { updatedAt: 500 }), 100)).toBe(100);
    expect(changedAt(entry("k", { updatedAt: 50 }), 100)).toBe(50);
  });
});
