import { RpcMethods, type Task, type TaskListResult } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { type FakeDomain, FakeEngine, FakeRpcError, FramePipe, KoeWire, fakeMethod, resultFields } from "../src/index";
import { TestClient } from "./support";

const SOCKET = { kind: "unix", path: "/tmp/koe-domain.sock" } as const;
const M = RpcMethods;

/**
 * A domain as another package writes it (`@koe/organization`'s tasks, in its `src/testing/`): its own state, its methods,
 * its events. Nothing of the fake engine is edited.
 */
function fakeTasks(seed: Record<string, Task[]> = {}): FakeDomain & { readonly lists: Map<string, Task[]> } {
  const lists = new Map(Object.entries(seed));
  return {
    id: "tasks",
    lists,
    methods: {
      "task.list": fakeMethod(M.TaskList, ({ scope, scopeId }, ctx): TaskListResult | FakeRpcError => {
        if (scope === "project" && ctx.state.project(scopeId) === undefined) return new FakeRpcError("not_found", `no project ${scopeId}`);
        return { tasks: lists.get(scopeId) ?? [], areas: [] };
      }),
      "task.create": fakeMethod(M.TaskCreate, ({ scope, scopeId, title }, ctx) => {
        const task: Task = { id: `t-${title}`, title, status: "pending", priority: "none", createdAt: ctx.engine.clock() };
        lists.set(scopeId, [...(lists.get(scopeId) ?? []), task]);
        ctx.emit({ type: "task.upsert", scope, scopeId, task });
        return { task };
      }),
      // A handler may also work on the fields as they travel.
      "task.delete": (params) => {
        throw new FakeRpcError("conflict", `cannot delete ${params.size} field(s)`);
      },
    },
  };
}

const task = (title: string): Task => ({ id: `t-${title}`, title, status: "pending", priority: "none", createdAt: 0 });

describe("FakeDomain", () => {
  it("serves task.list from a domain registered from outside the fake engine", async () => {
    const pipe = new FramePipe();
    const engine = new FakeEngine({ projects: [KoeWire.project()], domains: [fakeTasks({ [KoeWire.P1]: [task("write the docs")] })] });
    pipe.listen(SOCKET, engine);
    const client = new TestClient(pipe, "own");
    await client.open(SOCKET);
    await client.hello({});

    // Without the domain the method is unknown.
    const bare = new FakeEngine();
    pipe.listen("unix:/tmp/bare.sock", bare);
    const other = new TestClient(pipe, "bare");
    await other.open({ kind: "unix", path: "/tmp/bare.sock" });
    await other.hello();
    expect(await other.call(M.TaskList, { scope: "project", scopeId: KoeWire.P1 })).toMatchObject({ kind: "error", error: { code: "unknown_method" } });

    expect(await client.ok(M.TaskList, { scope: "project", scopeId: KoeWire.P1 })).toEqual({ tasks: [task("write the docs")], areas: [] });
    expect(await client.call(M.TaskList, { scope: "project", scopeId: KoeWire.S1 })).toMatchObject({ kind: "error", error: { code: "not_found" } });
  });

  it("lets a domain emit events and keep state between calls", async () => {
    const pipe = new FramePipe();
    const tasks = fakeTasks();
    const engine = new FakeEngine({ projects: [KoeWire.project()], domains: [tasks], clock: () => 77 });
    pipe.listen(SOCKET, engine);
    const client = new TestClient(pipe, "own");
    await client.open(SOCKET);
    await client.hello({});

    const created = await client.ok(M.TaskCreate, { scope: "project", scopeId: KoeWire.P1, title: "ship" });

    expect(created.task).toEqual({ ...task("ship"), createdAt: 77 });
    expect(await client.next("task.upsert")).toMatchObject({ scopeId: KoeWire.P1, task: { title: "ship" } });
    expect(client.seqs).toEqual(["1:task.upsert"]);
    expect((await client.ok(M.TaskList, { scope: "project", scopeId: KoeWire.P1 })).tasks).toEqual([created.task]);
    expect(await client.call(M.TaskDelete, { taskIds: ["t-ship"] })).toMatchObject({ kind: "error", error: { code: "conflict", message: "cannot delete 1 field(s)" } });
    expect(tasks.lists.get(KoeWire.P1)).toHaveLength(1);
  });

  it("answers invalid_params to a domain's method when the params do not fit", async () => {
    const pipe = new FramePipe();
    pipe.listen(SOCKET, new FakeEngine({ domains: [fakeTasks()] }));
    const client = new TestClient(pipe, "own");
    await client.open(SOCKET);
    await client.hello();

    expect((await client.callRaw({ method: "task.list" })).error).toMatchObject({ code: "invalid_params" });
  });

  it("lets a domain replace one of the engine's own methods and start with the engine", async () => {
    const started: string[] = [];
    const domain: FakeDomain = {
      id: "sessions",
      methods: { "session.list": () => resultFields(M.SessionList, { sessions: [KoeWire.session({ name: "from the domain" })] }) },
      start: (engine) => started.push(engine.engine.engineName),
    };
    const pipe = new FramePipe();
    pipe.listen(SOCKET, new FakeEngine({ name: "e", domains: [domain], sessions: [] }));
    const client = new TestClient(pipe, "own");
    await client.open(SOCKET);
    await client.hello();

    expect(started).toEqual(["e"]);
    expect(await client.ok(M.SessionList, {})).toMatchObject({ sessions: [{ name: "from the domain" }] });
  });

  it("fails naming the method two domains serve, and the domain registered twice", () => {
    const other: FakeDomain = { id: "other", methods: { "task.list": () => new Map() } };
    expect(() => new FakeEngine({ domains: [fakeTasks(), other] })).toThrow('method "task.list" is served by two domains: "tasks" and "other"');
    expect(() => new FakeEngine({ domains: [fakeTasks(), fakeTasks()] })).toThrow('domain "tasks" is registered twice');
  });

  it("answers internal when a handler breaks or returns what is not a result", async () => {
    const domain: FakeDomain = {
      id: "broken",
      methods: {
        "git.status": () => {
          throw new TypeError("boom");
        },
        "git.diff": () => 7,
      },
    };
    const pipe = new FramePipe();
    pipe.listen(SOCKET, new FakeEngine({ domains: [domain] }));
    const client = new TestClient(pipe, "own");
    await client.open(SOCKET);
    await client.hello();

    expect((await client.callRaw({ method: "git.status" })).error).toMatchObject({ code: "internal", message: "boom" });
    expect((await client.callRaw({ method: "git.diff" })).error).toMatchObject({ code: "internal" });
  });
});
