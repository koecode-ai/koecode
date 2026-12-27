/*
 * The tasks of the fake engine: `task.list`, `.create`, `.update`, `.delete` and `.reorder`, with
 * their events, as the engine does them (engine/internal/domain/tasks): an area takes the spelling the
 * scope already uses, `""` clears it, and `reorder` puts the pending tasks it names in the places they hold.
 * The tests give it to `new FakeEngine({ domains: [fakeTasks()] })`; nothing here ships in the app.
 */
import { type FakeDomain, type FakeEngine, type FakeEngineContext, type FakeMethodHandler, FakeRpcError, fakeMethod } from "@koe/testing";
import { RpcMethods, type Task, type TaskAreaCount, type TaskScope, type TaskStatus } from "@koecode/koewire";
import { sameArea } from "../tasks/AreaFilter";
import { isFinished } from "../tasks/TaskList";

type Lists = Map<string, Task[]>;

const keyOf = (scope: TaskScope, scopeId: string) => `${scope}/${scopeId}`;

/** The fake engine's tasks; {@link FakeTasks.tasks} and {@link FakeTasks.seed} for the tests. */
export class FakeTasks implements FakeDomain {
  readonly id = "tasks";
  readonly methods: Readonly<Record<string, FakeMethodHandler>>;
  private readonly lists: Lists = new Map();
  /** How many tasks a page has (the engine's default). */
  pageSize = 100;
  private engine: FakeEngine | null = null;
  private ids = 0;

  constructor(seed: Readonly<Record<string, readonly Task[]>> = {}) {
    for (const [key, tasks] of Object.entries(seed)) this.lists.set(key.includes("/") ? key : keyOf("project", key), [...tasks]);
    const M = RpcMethods;
    this.methods = {
      [M.TaskList.name]: fakeMethod(M.TaskList, ({ scope, scopeId, cursor, limit }, ctx) => {
        const missing = this.missing(scope, scopeId, ctx);
        if (missing !== null) return missing;
        const tasks = this.list(scope, scopeId);
        const common = { areas: this.areas(scope, scopeId, ctx) };
        // By pages, as the engine: the open ones first, then the last finished, without their long texts.
        const open = tasks.filter((task) => !isFinished(task.status));
        const ordered = [...open, ...tasks.filter((task) => isFinished(task.status)).sort((a, b) => (b.completedAt ?? b.createdAt) - (a.completedAt ?? a.createdAt))];
        const from = cursor === undefined ? 0 : Number(cursor);
        const end = from + (limit ?? this.pageSize);
        return { tasks: ordered.slice(from, end).map(summary), ...common, finished: finishedByArea(tasks), ...(end < ordered.length ? { cursor: String(end) } : {}) };
      }),
      [M.TaskGet.name]: fakeMethod(M.TaskGet, ({ taskId, scope, scopeId }) => {
        const where = this.find(taskId, scope, scopeId);
        if (where === null) return new FakeRpcError("not_found", `no task ${taskId}`);
        return { scope: where[0], scopeId: where[1], task: where[2] };
      }),
      [M.TaskCreate.name]: fakeMethod(M.TaskCreate, ({ scope, scopeId, title, priority, notes, area }, ctx) => {
        const missing = this.missing(scope, scopeId, ctx);
        if (missing !== null) return missing;
        if (title.trim() === "") return new FakeRpcError("invalid_params", "title is empty");
        const spelled = this.spelling(scope, scopeId, area, ctx);
        const task: Task = {
          id: this.nextId(),
          title: title.trim(),
          status: "pending",
          priority: priority ?? "none",
          createdAt: ctx.engine.clock(),
          ...(notes === undefined || notes === "" ? {} : { notes }),
          ...(spelled === undefined ? {} : { area: spelled }),
        };
        this.put(scope, scopeId, [task, ...this.list(scope, scopeId)]);
        ctx.emit({ type: "task.upsert", scope, scopeId, task, finished: finishedByArea(this.list(scope, scopeId)) });
        return { task };
      }),
      [M.TaskUpdate.name]: fakeMethod(M.TaskUpdate, (params, ctx) => {
        const where = this.find(params.taskId, params.scope, params.scopeId);
        if (where === null) return new FakeRpcError("not_found", `no task ${params.taskId}`);
        const [scope, scopeId, old] = where;
        const area = params.area === undefined ? old.area : this.spelling(scope, scopeId, params.area, ctx);
        // As the engine: a client of before that verifies a task leaves it done.
        const status = params.status === "verified" ? "done" : (params.status ?? old.status);
        const now = ctx.engine.clock();
        const changed: Task = {
          id: old.id,
          title: params.title === undefined || params.title.trim() === "" ? old.title : params.title.trim(),
          status,
          priority: params.priority ?? old.priority,
          createdAt: old.createdAt,
          ...optional("completedAt", completedAt(old, status, now)),
          ...optional("notes", params.notes === undefined ? old.notes : params.notes === "" ? undefined : params.notes),
          ...optional("resolution", params.resolution === undefined ? old.resolution : params.resolution === "" ? undefined : params.resolution),
          ...optional("area", area),
        };
        this.put(scope, scopeId, this.list(scope, scopeId).map((task) => (task.id === old.id ? changed : task)));
        ctx.emit({ type: "task.upsert", scope, scopeId, task: changed, finished: finishedByArea(this.list(scope, scopeId)) });
        return { scope, scopeId, task: changed };
      }),
      [M.TaskDelete.name]: fakeMethod(M.TaskDelete, ({ scope, scopeId, taskIds }, ctx) => {
        const first = taskIds.map((id) => this.find(id, scope, scopeId)).find((where) => where !== null);
        if (first === undefined || first === null) return new FakeRpcError("not_found", `no tasks ${taskIds.join(", ")}`);
        const [where, whereId] = first;
        const gone = new Set(taskIds);
        const list = this.list(where, whereId);
        const removed = list.filter((task) => gone.has(task.id)).map((task) => task.id);
        this.put(where, whereId, list.filter((task) => !gone.has(task.id)));
        ctx.emit({ type: "task.removed", scope: where, scopeId: whereId, taskIds: removed, finished: finishedByArea(this.list(where, whereId)) });
        return { scope: where, scopeId: whereId, taskIds: removed };
      }),
      [M.TaskReorder.name]: fakeMethod(M.TaskReorder, ({ scope, scopeId, taskIds }, ctx) => {
        const list = this.list(scope, scopeId);
        const pending = new Map(list.filter((task) => task.status === "pending").map((task) => [task.id, task]));
        // Stricter than the app, as the engine: an id that is not a pending task of the scope, or repeats, changes nothing.
        if (new Set(taskIds).size !== taskIds.length || taskIds.some((id) => !pending.has(id))) return { reordered: false };
        const named = new Set(taskIds);
        let next = 0;
        const out = list.map((task) => (named.has(task.id) ? pending.get(taskIds[next++]!)! : task));
        if (out.every((task, index) => task.id === list[index]!.id)) return { reordered: true };
        this.put(scope, scopeId, out);
        ctx.emit({ type: "task.reordered", scope, scopeId, taskIds: out.filter((task) => !isFinished(task.status)).map((task) => task.id) });
        return { reordered: true };
      }),
    };
  }

  start(engine: FakeEngine): void {
    this.engine = engine;
  }

  /** The tasks of a scope as the engine holds them, in its order. */
  tasks(scopeId: string, scope: TaskScope = "project"): readonly Task[] {
    return this.list(scope, scopeId);
  }

  /** A change by another client: `task` replaced (or added at the end), with its event. */
  upsert(scopeId: string, task: Task, scope: TaskScope = "project"): void {
    const list = this.list(scope, scopeId);
    this.put(scope, scopeId, list.some((item) => item.id === task.id) ? list.map((item) => (item.id === task.id ? task : item)) : [...list, task]);
    this.engine?.emit({ type: "task.upsert", scope, scopeId, task, finished: finishedByArea(this.list(scope, scopeId)) });
  }

  /** A deletion by another client: the task gone, with its event. */
  remove(scopeId: string, taskId: string, scope: TaskScope = "project"): void {
    this.put(scope, scopeId, this.list(scope, scopeId).filter((item) => item.id !== taskId));
    this.engine?.emit({ type: "task.removed", scope, scopeId, taskIds: [taskId], finished: finishedByArea(this.list(scope, scopeId)) });
  }

  private list(scope: TaskScope, scopeId: string): Task[] {
    return this.lists.get(keyOf(scope, scopeId)) ?? [];
  }

  private put(scope: TaskScope, scopeId: string, tasks: Task[]): void {
    this.lists.set(keyOf(scope, scopeId), tasks);
  }

  private missing(scope: TaskScope, scopeId: string, ctx: FakeEngineContext): FakeRpcError | null {
    const known = scope === "project" ? ctx.state.project(scopeId) : ctx.state.session(scopeId);
    return known === undefined ? new FakeRpcError("not_found", `no ${scope} ${scopeId}`) : null;
  }

  /** The scope's areas as the engine counts them: its tasks' and, in a project, its sessions' defaults. */
  private areas(scope: TaskScope, scopeId: string, ctx: FakeEngineContext): string[] {
    const sessions = scope === "project" ? ctx.state.sessions.filter((session) => session.projectId === scopeId).map((session) => session.taskArea) : [];
    const kept: string[] = [];
    for (const area of [...this.list(scope, scopeId).map((task) => task.area), ...sessions]) {
      if (area === undefined || area.trim() === "" || kept.some((other) => sameArea(other, area))) continue;
      kept.push(area);
    }
    return kept;
  }

  /** `area` with the spelling the scope already uses; undefined for none (`""` included). */
  private spelling(scope: TaskScope, scopeId: string, area: string | undefined, ctx: FakeEngineContext): string | undefined {
    const trimmed = area?.trim() ?? "";
    if (trimmed === "") return undefined;
    return this.areas(scope, scopeId, ctx).find((known) => sameArea(known, trimmed)) ?? trimmed;
  }

  private find(taskId: string, scope: TaskScope | undefined, scopeId: string | undefined): [TaskScope, string, Task] | null {
    if (scope !== undefined && scopeId !== undefined) {
      const task = this.list(scope, scopeId).find((item) => item.id === taskId);
      return task === undefined ? null : [scope, scopeId, task];
    }
    for (const [key, tasks] of this.lists) {
      const task = tasks.find((item) => item.id === taskId);
      if (task === undefined) continue;
      const [kind, id] = key.split("/") as [TaskScope, string];
      return [kind, id, task];
    }
    return null;
  }

  private nextId(): string {
    this.ids++;
    return `7a5c0000-0000-4000-8000-${this.ids.toString(16).padStart(12, "0")}`;
  }
}

/** The tasks domain of the fake engine, seeded by scope (`projectId`, or `session/<id>`). */
export function fakeTasks(seed: Readonly<Record<string, readonly Task[]>> = {}): FakeTasks {
  return new FakeTasks(seed);
}

/** `task` as a page has it (the engine's `tasks.Summary`). */
function summary({ notes, resolution, ...task }: Task): Task {
  return { ...task, ...optional("hasNotes", notes === undefined ? undefined : true), ...optional("resolutionExcerpt", resolution?.slice(0, 280)) };
}

/** How many finished tasks each area has, the general ones first. */
function finishedByArea(tasks: readonly Task[]): TaskAreaCount[] {
  const counts = new Map<string, TaskAreaCount>();
  for (const { area } of tasks.filter((task) => isFinished(task.status))) {
    const key = area?.toLowerCase() ?? "";
    counts.set(key, { ...optional("area", area), count: (counts.get(key)?.count ?? 0) + 1 });
  }
  return [...counts.entries()].sort(([a], [b]) => (a < b ? -1 : 1)).map(([, count]) => count);
}

function completedAt(old: Task, status: TaskStatus, now: number): number | undefined {
  return isFinished(status) ? (old.completedAt ?? now) : undefined;
}

function optional<K extends string, V>(key: K, value: V | undefined): { [P in K]?: V } {
  return (value === undefined ? {} : { [key]: value }) as { [P in K]?: V };
}
