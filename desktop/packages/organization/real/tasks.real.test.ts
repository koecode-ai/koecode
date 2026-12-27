import { mkdirSync } from "node:fs";
import { join } from "node:path";
import { type EngineId, EngineConnections, type EngineTransport, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, TransportDialer } from "@koe/koewire-client";
import { composeApp, coreFeature } from "@koe/shell";
import { ClientDispatcher, ClientStore, type SessionRef, hostOs } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines } from "@koe/testing/real";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { AreaFilter, type TaskBoard, TasksModel, organizationFeature, taskLists } from "../src/index";

/*
 * The project's tasks against a real engine with a second client: the app is the code the
 * window runs (the Rust core through koe-conn-bridge, the app's connections, store and dispatcher, and this
 * package's `TasksModel`, which the Tareas tab paints); the second client is `koecode client rpc` on the
 * engine's socket. The engine is `koecode serve` built from ../engine by the harness of `@koe/testing`. The
 * cases run in order over the same engine.
 */

/** Another client's change shows in the app within this. */
const SC004_MS = 2_000;

const composition = composeApp([coreFeature, organizationFeature]);

let engines: RealEngines | undefined;
let A: RealEngine;
let bridge: BridgeTransport | undefined;
let spy: ListSpy;
let connections: EngineConnections | undefined;
let client: ClientStore | undefined;
let model: TasksModel | undefined;
let projectId: string;
let ref: SessionRef;
const log: string[] = [];

interface WireSession {
  readonly id: string;
  readonly project_id: string;
}

interface WireTask {
  readonly id: string;
  readonly title: string;
  readonly status: string;
  readonly priority: string;
  readonly area?: string;
}

/**
 * The bridge, counting the frames that ask for `task.list`: «without asking for the list again» is that no
 * other one leaves after the first load. The method's name travels as its text in the frame.
 */
class ListSpy implements EngineTransport {
  lists = 0;
  private readonly inner: EngineTransport;
  private readonly needle = new TextEncoder().encode("task.list");

  constructor(inner: EngineTransport) {
    this.inner = inner;
  }

  open(...args: Parameters<EngineTransport["open"]>) {
    return this.inner.open(...args);
  }

  send(engineId: EngineId, frame: Uint8Array) {
    if (contains(frame, this.needle)) this.lists++;
    return this.inner.send(engineId, frame);
  }

  close(engineId: EngineId) {
    return this.inner.close(engineId);
  }

  peerCertificates(engineId: EngineId) {
    return this.inner.peerCertificates(engineId);
  }

  clientIdentitySpki() {
    return this.inner.clientIdentitySpki();
  }

  clientCertificateSha256() {
    return this.inner.clientCertificateSha256();
  }

  tunnelForward(...args: Parameters<EngineTransport["tunnelForward"]>) {
    return this.inner.tunnelForward(...args);
  }
}

function contains(haystack: Uint8Array, needle: Uint8Array): boolean {
  outer: for (let i = 0; i + needle.length <= haystack.length; i++) {
    for (let j = 0; j < needle.length; j++) if (haystack[i + j] !== needle[j]) continue outer;
    return true;
  }
  return false;
}

beforeAll(async () => {
  const binary = bridgeBinary();
  engines = await startEngines(1);
  [A] = engines.engines as [RealEngine];
  const folder = join(engines.root, "projects", "pt");
  mkdirSync(folder, { recursive: true });
  await A.clientJson("project", "create", "pt", folder);
  const session = await A.clientJson<WireSession>("session", "create", "pt", "--name", "t-1");
  projectId = session.project_id;
  ref = { engineId: OWN_ENGINE_ID, sessionId: session.id };

  bridge = BridgeTransport.start({ binary, deviceName: "Vitest (E-4 tasks)" });
  spy = new ListSpy(bridge);
  const logger = (event: string, fields?: Record<string, unknown>) => log.push(`${new Date().toISOString()} ${event} ${JSON.stringify(fields ?? {})}`);
  const registry = await EngineRegistry.load(new InMemoryEngineStore(), logger);
  registry.setOwnSocket(A.socket);
  connections = EngineConnections.create({
    registry,
    dialer: new TransportDialer(spy),
    client: () => composition.protocol.describe({ deviceName: "Vitest (E-4 tasks)", appVersion: "0.0.0" }),
    deviceRpc: composition.protocol.deviceRpc.answer,
    logger,
  });
  client = ClientStore.following(connections, registry, { logger, os: hostOs() });
  const dispatcher = new ClientDispatcher(client, { logger });
  connections.start();
  model = new TasksModel(client, dispatcher, ref);
}, 15 * 60_000);

afterAll(async () => {
  model?.dispose();
  connections?.stop();
  client?.close();
  await bridge?.stop();
  await engines?.cleanup();
}, 60_000);

describe("the project's tasks against a real engine and a second client", () => {
  it("the board loads the project's list once the engine is connected, and can change it", async () => {
    showLogOnFailure();
    const board = await boardWithin(30_000, "the board loaded and editable", (b) => b.loaded && b.canEdit);
    expect(board.scope).toEqual({ scope: "project", id: projectId });
    expect(spy.lists).toBe(1);
  });

  it("a task the app creates is in the second client's task.list with its title and area", async () => {
    showLogOnFailure();
    model!.selectFilter(AreaFilter.area("web"));
    expect(model!.create("  Creada en Linux  ")).toBe(true);
    await boardWithin(SC004_MS, "the new task on the board", (b) => b.columns.pending.some((task) => task.title === "Creada en Linux"));
    const listed = await secondClientTasks();
    expect(listed.map((task) => [task.title, task.area, task.status])).toEqual([["Creada en Linux", "web", "pending"]]);
  });

  it("the second client's create, change, reorder and delete show on the board by events within 2 s, without asking for the list again", async () => {
    showLogOnFailure();
    model!.selectFilter(AreaFilter.all);
    const asked = spy.lists;

    // Create: two more, one with the project's area in another spelling (the engine keeps «web»).
    const second = await other<{ task: WireTask }>("task.create", { scope: "project", scope_id: projectId, title: "Del iPhone", area: "WEB" });
    await boardWithin(SC004_MS, "the second client's task", (b) => b.columns.pending.some((task) => task.id === second.task.id && task.area === "web"));
    const third = await other<{ task: WireTask }>("task.create", { scope: "project", scope_id: projectId, title: "Del Mac" });
    await boardWithin(SC004_MS, "the third task", (b) => b.columns.pending.some((task) => task.id === third.task.id));

    // Change: to En curso.
    await other("task.update", { scope: "project", scope_id: projectId, task_id: second.task.id, status: "in_progress" });
    await boardWithin(SC004_MS, "the task in En curso", (b) => b.columns.in_progress.some((task) => task.id === second.task.id));

    // Reorder the pending ones: the order the second client gives.
    const pending = model!.board.value.columns.pending.map((task) => task.id);
    expect(pending.length).toBe(2);
    const reversed = [...pending].reverse();
    await other("task.reorder", { scope: "project", scope_id: projectId, task_ids: reversed });
    await boardWithin(SC004_MS, "the pending tasks reordered", (b) => sameIds(b.columns.pending.map((task) => task.id), reversed));

    // Delete.
    await other("task.delete", { scope: "project", scope_id: projectId, task_ids: [third.task.id] });
    await boardWithin(SC004_MS, "the task gone", (b) => !b.columns.pending.some((task) => task.id === third.task.id));

    expect(spy.lists, "no task.list after the first load").toBe(asked);
    // The app's board is the engine's: the same tasks, in the same order, in the same columns.
    const engine = await secondClientTasks();
    const shown = (["pending", "in_progress", "done"] as const).flatMap((column) => model!.board.value.columns[column].map((task) => task.id));
    expect(new Set(shown)).toEqual(new Set(engine.map((task) => task.id)));
  });

  it("the app's move, reorder and delete are in the second client's list", async () => {
    showLogOnFailure();
    const created = model!.board.value.columns.pending.find((task) => task.title === "Creada en Linux")!;
    const result = await model!.move(created, "done");
    expect(result?.kind).toBe("done");
    expect((await secondClientTasks()).find((task) => task.id === created.id)?.status).toBe("done");

    await other("task.create", { scope: "project", scope_id: projectId, title: "Primera" });
    await other("task.create", { scope: "project", scope_id: projectId, title: "Segunda" });
    const before = await boardWithin(SC004_MS, "two pending", (b) => b.columns.pending.length === 2);
    const [top, bottom] = before.columns.pending;
    const reordered = await model!.reorder(bottom!.id, top!.id);
    expect(reordered).toMatchObject({ kind: "done", value: { reordered: true } });
    expect((await secondClientTasks()).filter((task) => task.status === "pending").map((task) => task.id)).toEqual([bottom!.id, top!.id]);

    model!.delete(created);
    await boardWithin(SC004_MS, "the deleted task gone", (b) => !b.columns.done.some((task) => task.id === created.id));
    expect((await secondClientTasks()).some((task) => task.id === created.id)).toBe(false);
  });
});

describe("a project of a thousand tasks with long notes", () => {
  const NOTES = "Un requisito largo, con su contexto. ".repeat(80).trim();
  const COUNT = 1_000;

  it("loads by pages after the connection: every open one, the last finished and the rest on request", async () => {
    showLogOnFailure();
    const ids = await secondClientTasks().then((tasks) => tasks.map((task) => task.id));
    if (ids.length > 0) await other("task.delete", { scope: "project", scope_id: projectId, task_ids: ids });
    for (let i = 0; i < COUNT; i += 20) {
      await Promise.all(Array.from({ length: 20 }, (_, j) => other("task.create", { scope: "project", scope_id: projectId, title: `Tarea ${i + j}`, notes: NOTES })));
    }
    const created = await boardWithin(30_000, "every created task on the board", (b) => b.columns.pending.length === COUNT);
    for (const task of created.columns.pending.slice(0, 300)) {
      await other("task.update", { scope: "project", scope_id: projectId, task_id: task.id, status: "done", resolution: NOTES });
    }
    // A new load, as the app's after a reconnection: by pages, whatever the size of them all (some 5 MB).
    const asked = spy.lists;
    await client!.store(OWN_ENGINE_ID)!.load(taskLists, { scope: "project", id: projectId });
    expect(spy.lists - asked).toBeGreaterThan(5);
    const board = model!.board.value;
    expect(board.columns.pending.length).toBe(700);
    expect(board.columns.done.length).toBe(100);
    expect(board.moreFinished).toBe(200);
    expect(board.columns.done[0]!.id).toBe(created.columns.pending[299]!.id);
    await model!.showMore();
    await model!.showMore();
    expect(model!.board.value.columns.done.length).toBe(300);
    expect(model!.board.value.moreFinished).toBe(0);
    expect(board.columns.pending[0]).toMatchObject({ hasNotes: true });
    expect(board.columns.pending[0]!.notes).toBeUndefined();
  }, 10 * 60_000);

  it("opening one brings its notes, and it is edited, moved and deleted as any other", async () => {
    showLogOnFailure();
    const task = model!.board.value.columns.pending[0]!;
    model!.open(task);
    await waitFor(() => model!.opened.value.whole !== null);
    expect(model!.opened.value.whole!.notes).toBe(NOTES);
    const saved = await model!.save(task, { title: "Otro título", notes: NOTES, resolution: "" });
    expect(saved?.kind).toBe("done");
    const whole = await other<{ task: WireTask & { notes: string } }>("task.get", { task_id: task.id });
    expect(whole.task).toMatchObject({ title: "Otro título", notes: NOTES });
    expect((await model!.move(task, "in_progress"))?.kind).toBe("done");
    await boardWithin(SC004_MS, "moved", (b) => b.columns.in_progress.some((t) => t.id === task.id));
    model!.delete(task);
    await boardWithin(SC004_MS, "deleted", (b) => b.columns.in_progress.length === 0 && b.columns.pending.length === 699);
  });
});

async function waitFor(done: () => boolean): Promise<void> {
  for (const end = Date.now() + 5_000; !done(); ) {
    if (Date.now() > end) throw new Error("not within 5 s");
    await new Promise((resolve) => setTimeout(resolve, 20));
  }
}

/** One KoeWire call by the second client. */
function other<T = unknown>(method: string, params: Record<string, unknown>): Promise<T> {
  return A.rpc<T>(method, params);
}

async function secondClientTasks(): Promise<WireTask[]> {
  return (await other<{ tasks: WireTask[] }>("task.list", { scope: "project", scope_id: projectId })).tasks;
}

function sameIds(a: readonly string[], b: readonly string[]): boolean {
  return a.length === b.length && a.every((id, index) => id === b[index]);
}

/** The board once `predicate` holds, within `ms`. */
function boardWithin(ms: number, what: string, predicate: (board: TaskBoard) => boolean): Promise<TaskBoard> {
  const board = model!.board;
  if (predicate(board.value)) return Promise.resolve(board.value);
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      stop();
      reject(new Error(`not within ${ms} ms: ${what}`));
    }, ms);
    const stop = board.subscribe((value) => {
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
