import { mkdirSync } from "node:fs";
import { join } from "node:path";
import { EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, type ReadonlyState, TransportDialer } from "@koe/koewire-client";
import { composeApp, coreFeature } from "@koe/shell";
import { ClientDispatcher, ClientStore, hostOs } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines } from "@koe/testing/real";
import { RpcMethods } from "@koecode/koewire";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { KnowledgeDraft, KnowledgeEntryModel, KnowledgeFacts, KnowledgeModel, KnowledgeScopeRef, organizationFeature } from "../src/index";

/*
 * The project's context and knowledge against a real engine with a second client: the app is the
 * code the window runs (the Rust core through koe-conn-bridge, the app's connections, store and dispatcher, and
 * this package's knowledge models and draft, which the Contexto tab paints); the second client is
 * `koecode client rpc` on the engine's socket. The engine is `koecode serve` built from ../engine by the
 * harness of `@koe/testing`. The cases run in order over the same engine.
 */

/** Another client's change shows in the app within this (the same bound as the tasks). */
const EVENT_MS = 2_000;

const composition = composeApp([coreFeature, organizationFeature]);

let engines: RealEngines | undefined;
let A: RealEngine;
let bridge: BridgeTransport | undefined;
let connections: EngineConnections | undefined;
let client: ClientStore | undefined;
let dispatcher: ClientDispatcher;
let list: KnowledgeModel | undefined;
let reader: KnowledgeEntryModel | undefined;
let projectId: string;
let entryId: string;
const log: string[] = [];

interface WireSession {
  readonly id: string;
  readonly project_id: string;
}

interface WireEntry {
  readonly id: string;
  readonly kind: string;
  readonly slug: string;
  readonly title: string;
  readonly description: string;
  readonly tags: readonly string[];
  readonly author: string;
  readonly reviewed: boolean;
}

beforeAll(async () => {
  const binary = bridgeBinary();
  engines = await startEngines(1);
  [A] = engines.engines as [RealEngine];
  const folder = join(engines.root, "projects", "pk");
  mkdirSync(folder, { recursive: true });
  await A.clientJson("project", "create", "pk", folder);
  const session = await A.clientJson<WireSession>("session", "create", "pk", "--name", "k-1");
  projectId = session.project_id;

  bridge = BridgeTransport.start({ binary, deviceName: "Vitest (E-4 knowledge)" });
  const logger = (event: string, fields?: Record<string, unknown>) => log.push(`${new Date().toISOString()} ${event} ${JSON.stringify(fields ?? {})}`);
  const registry = await EngineRegistry.load(new InMemoryEngineStore(), logger);
  registry.setOwnSocket(A.socket);
  connections = EngineConnections.create({
    registry,
    dialer: new TransportDialer(bridge),
    client: () => composition.protocol.describe({ deviceName: "Vitest (E-4 knowledge)", appVersion: "0.0.0" }),
    deviceRpc: composition.protocol.deviceRpc.answer,
    logger,
  });
  client = ClientStore.following(connections, registry, { logger, os: hostOs() });
  dispatcher = new ClientDispatcher(client, { logger });
  connections.start();
  // The Contexto tab's list: the project's entries.
  list = new KnowledgeModel(client, dispatcher, OWN_ENGINE_ID, projectId, 0);
}, 15 * 60_000);

afterAll(async () => {
  reader?.dispose();
  list?.dispose();
  connections?.stop();
  client?.close();
  await bridge?.stop();
  await engines?.cleanup();
}, 60_000);

describe("the project's context and knowledge against a real engine and a second client", () => {
  it("the context the app saves is in the second client's project.list", async () => {
    showLogOnFailure();
    await within(30_000, "the project in the app's state", client!.state, (state) => state.engine(OWN_ENGINE_ID)?.state.projects.get(projectId) !== undefined && state.engine(OWN_ENGINE_ID)?.isConnected === true);
    const result = await dispatcher.request(OWN_ENGINE_ID, RpcMethods.ProjectSetContext, { projectId, context: "# Qué es\n\nKoeCode en Linux." });
    expect(result.kind).toBe("done");
    const listed = await other<{ projects: { id: string; context?: string; context_updated_by?: string }[] }>("project.list", {});
    const project = listed.projects.find((item) => item.id === projectId);
    expect(project?.context).toBe("# Qué es\n\nKoeCode en Linux.");
    expect(project?.context_updated_by).toBe("user");
    await within(EVENT_MS, "the app's own context back by project.upsert", client!.state, (state) => state.engine(OWN_ENGINE_ID)?.state.projects.get(projectId)?.context === "# Qué es\n\nKoeCode en Linux.");
  });

  it("an entry the app creates with the editor's knowledge.save is in the second client's knowledge.list and knowledge.get", async () => {
    showLogOnFailure();
    await within(30_000, "the project's knowledge list loaded", list!.page, (page) => page.list.kind === "loaded");
    const draft = KnowledgeDraft.KnowledgeEntryDraft.newOf("procedure");
    const typed = {
      ...draft,
      fields: { ...draft.fields, title: "Publicar una versión", summary: "Cuándo y cómo", tags: "release, Linux", body: "1. **Subir** la versión" },
    };
    expect(KnowledgeDraft.KnowledgeEntryDraft.canSave(typed)).toBe(true);
    const saved = await dispatcher.request(OWN_ENGINE_ID, RpcMethods.KnowledgeSave, KnowledgeDraft.KnowledgeEntryDraft.saveParams(typed, KnowledgeScopeRef.project(projectId)));
    expect(saved.kind).toBe("done");
    if (saved.kind !== "done") return;
    entryId = saved.value.entry.id;
    expect(saved.value.entry.slug).toBe(KnowledgeDraft.slugFrom("Publicar una versión"));

    const listed = await other<{ entries: WireEntry[] }>("knowledge.list", { scope: "project", project_id: projectId });
    expect(listed.entries.map((entry) => [entry.id, entry.kind, entry.title, entry.description, entry.author, entry.reviewed])).toEqual([[entryId, "procedure", "Publicar una versión", "Cuándo y cómo", "user", true]]);
    expect(listed.entries[0]?.tags).toEqual(["release", "linux"]);
    const read = await other<{ entry: WireEntry; body: string }>("knowledge.get", { scope: "project", project_id: projectId, entry_id: entryId });
    expect(read.body.trim()).toBe("1. **Subir** la versión");
    // The app's own list has it by its event.
    await within(EVENT_MS, "the app's entry in its list", list!.page, (page) => page.list.kind === "loaded" && page.list.items.some((item) => item.entry.id === entryId));
  });

  it("what the second client saves shows in the app by events: the context, a new entry, and the body of the entry being read", async () => {
    showLogOnFailure();
    reader = new KnowledgeEntryModel(client!, dispatcher, OWN_ENGINE_ID, KnowledgeScopeRef.project(projectId), entryId);
    await within(EVENT_MS * 5, "the entry read", reader.page, (page) => page.content.kind === "loaded");

    await other("project.set_context", { project_id: projectId, context: "Contexto del iPhone" });
    await within(EVENT_MS, "the second client's context", client!.state, (state) => state.engine(OWN_ENGINE_ID)?.state.projects.get(projectId)?.context === "Contexto del iPhone");

    const created = await other<{ entry: WireEntry }>("knowledge.save", { scope: "project", project_id: projectId, kind: "note", title: "Arrancar el motor", description: "Si no responde", body: "Reiniciarlo." });
    await within(EVENT_MS, "the second client's entry in the list", list!.page, (page) => page.list.kind === "loaded" && page.list.items.some((item) => item.entry.id === created.entry.id));
    const titles = (list!.page.value.list as { items: readonly KnowledgeFacts.KnowledgeItem[] }).items.map((item) => item.entry.title);
    expect(titles).toEqual(["Arrancar el motor", "Publicar una versión"]);

    await other("knowledge.save", { scope: "project", project_id: projectId, entry_id: entryId, body: "2. Firmar" });
    await within(EVENT_MS, "the new body in the reader", reader.page, (page) => page.content.kind === "loaded" && page.content.body.trim() === "2. Firmar");

    await other("knowledge.delete", { scope: "project", project_id: projectId, entry_id: created.entry.id });
    await within(EVENT_MS, "the deleted entry gone", list!.page, (page) => page.list.kind === "loaded" && !page.list.items.some((item) => item.entry.id === created.entry.id));
  });
});

/** One KoeWire call by the second client. */
function other<T = unknown>(method: string, params: Record<string, unknown>): Promise<T> {
  return A.rpc<T>(method, params);
}

/** Resolves once `predicate` holds for `state`, within `ms`. */
function within<T>(ms: number, what: string, state: ReadonlyState<T>, predicate: (value: T) => boolean): Promise<T> {
  if (predicate(state.value)) return Promise.resolve(state.value);
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      stop();
      reject(new Error(`not within ${ms} ms: ${what}`));
    }, ms);
    const stop = state.subscribe((value) => {
      if (!predicate(value)) return;
      clearTimeout(timer);
      stop();
      resolve(value);
    });
  });
}

function showLogOnFailure(): void {
  onTestFailed(() => {
    console.error(log.slice(-60).join("\n"));
  });
}
