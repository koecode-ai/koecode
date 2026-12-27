import type { HeldListKind } from "@koe/state";
import { RpcMethods, type Task, type TaskAreaCount, type TaskScope, type TaskStatus, type TaskListParams, type TaskListResult } from "@koecode/koewire";
import { AreaFilter, isBlank, sameArea } from "./AreaFilter";

/** Whose list: a project's (`scope_id` = the project) or a session's. Android's `TaskScopeRef`. */
export interface TaskScopeRef {
  readonly scope: TaskScope;
  readonly id: string;
  /** How much of the finished tasks to load, each time the list is; {@link FINISHED_STEP} of them unless said. */
  readonly finished?: FinishedWish;
}

/**
 * The finished tasks a list is loaded with, the last finished first: `total` at least, and as many as it takes for
 * `shown` of them to pass `filter`.
 */
export interface FinishedWish {
  readonly total: number;
  readonly filter: AreaFilter;
  readonly shown: number;
}

/** How many finished tasks a board starts with, and how many «Ver más» adds. */
export const FINISHED_STEP = 50;

export const TaskScopeRef = {
  project: (projectId: string): TaskScopeRef => ({ scope: "project", id: projectId }),
  session: (sessionId: string): TaskScopeRef => ({ scope: "session", id: sessionId }),
};

/**
 * A scope's tasks as this app holds them: the engine's order, the areas the scope
 * uses. Immutable; events change it through {@link taskLists}.
 * Android's `TaskList`.
 */
export class TaskList {
  readonly tasks: readonly Task[];
  /**
   * The areas the list named that none of its tasks had: its sessions' defaults (`task_area`), which the
   * engine counts as areas too. The events say nothing of them, so they are kept as listed.
   */
  readonly sessionAreas: readonly string[];
  /** What asks for the tasks that follow, all of them finished once it is loaded; undefined when it has them all. */
  readonly cursor: string | undefined;
  /** How many finished tasks the scope has in each area, those the list does not have included. */
  readonly finished: readonly TaskAreaCount[];

  constructor(tasks: readonly Task[], sessionAreas: readonly string[], cursor?: string, finished: readonly TaskAreaCount[] = []) {
    this.tasks = tasks;
    this.sessionAreas = sessionAreas;
    this.cursor = cursor;
    this.finished = finished;
  }

  static of(result: TaskListResult): TaskList {
    const finished = result.finished ?? [];
    return new TaskList(result.tasks, withoutAreasOf([...result.tasks, ...finished], areasOf(result.areas)), result.cursor, finished);
  }

  /** Another page of the list: the tasks it does not have, behind its own (a page may repeat some). */
  add(page: TaskListResult): TaskList {
    const held = new Set(this.tasks.map((task) => task.id));
    const tasks = [...this.tasks, ...page.tasks.filter((task) => !held.has(task.id))];
    return new TaskList(tasks, withoutAreasOf(page.tasks, this.sessionAreas), page.cursor, this.finished);
  }

  /** The task `taskId`, if the list has it. */
  get(taskId: string): Task | undefined {
    return this.tasks.find((task) => task.id === taskId);
  }

  /** Whether the list has the finished tasks `wish` asks for, or every task there is. */
  meets(wish: FinishedWish = { total: FINISHED_STEP, filter: AreaFilter.all, shown: 0 }): boolean {
    return this.cursor === undefined || (this.finishedHeld(AreaFilter.all) >= wish.total && this.finishedHeld(wish.filter) >= wish.shown);
  }

  /** How many finished tasks the list has that pass `filter`. */
  finishedHeld(filter: AreaFilter): number {
    return this.tasks.filter((task) => isFinished(task.status) && AreaFilter.shows(filter, task.area)).length;
  }

  /** How many finished tasks pass `filter` and are not in the list. */
  moreFinished(filter: AreaFilter): number {
    if (this.cursor === undefined) return 0;
    const all = this.finished.filter((area) => AreaFilter.shows(filter, area.area)).reduce((sum, area) => sum + area.count, 0);
    return Math.max(0, all - this.finishedHeld(filter));
  }

  /** `task.upsert`: replaced in place, or appended at the end. */
  upsert(task: Task, finished: readonly TaskAreaCount[] = this.finished): TaskList {
    const held = this.tasks.some((item) => item.id === task.id);
    const tasks = held ? this.tasks.map((item) => (item.id === task.id ? task : item)) : [...this.tasks, task];
    return new TaskList(tasks, this.sessionAreas, this.cursor, finished);
  }

  /** `task.removed`. */
  remove(taskIds: readonly string[], finished: readonly TaskAreaCount[] = this.finished): TaskList {
    const gone = new Set(taskIds);
    return new TaskList(this.tasks.filter((task) => !gone.has(task.id)), this.sessionAreas, this.cursor, finished);
  }

  /**
   * `task.reordered`: the open tasks in their order; the ones it does not name go behind, as they
   * were.
   */
  reorder(taskIds: readonly string[]): TaskList {
    const position = new Map(taskIds.map((id, index) => [id, index]));
    const place = (task: Task): number => position.get(task.id) ?? Number.MAX_SAFE_INTEGER;
    return new TaskList([...this.tasks].sort((a, b) => place(a) - place(b)), this.sessionAreas, this.cursor, this.finished);
  }

  /**
   * The scope's areas as the engine and the iPhone count them: its tasks' areas (those of the finished ones not in
   * the list too), then its sessions' defaults
   * ({@link sessionAreas} and `moreSessionAreas`, the `task_area` of the sessions this app knows), one
   * spelling each (the first: a task's), sorted ignoring case. An area whose last task goes, and that no
   * session has, goes with it.
   */
  areas(moreSessionAreas: readonly (string | null | undefined)[] = []): string[] {
    return areasOf([...this.tasks.map((task) => task.area), ...this.finished.map((area) => area.area), ...this.sessionAreas, ...moreSessionAreas]);
  }
}

/** `areas` but those some of `tasks` (or of their counts) has. */
function withoutAreasOf(tasks: readonly { readonly area?: string }[], areas: readonly string[]): string[] {
  const taskAreas = areasOf(tasks.map((task) => task.area));
  return areas.filter((area) => !taskAreas.some((other) => sameArea(other, area)));
}

/** Whether a task with `status` is over: the user may have verified it, on an older engine. */
export function isFinished(status: TaskStatus): boolean {
  return status === "done" || status === "verified";
}

/** Whether `task` has its notes and its resolution: a list may leave them out, and `task.get` gives them. */
export function isWhole(task: Task): boolean {
  return !(hasNotes(task) && task.notes === undefined) && !(task.resolutionExcerpt !== undefined && task.resolution === undefined);
}

/** Whether `task` has notes, with them or without. */
export function hasNotes(task: Task): boolean {
  return task.notes === undefined ? task.hasNotes === true : task.notes.trim() !== "";
}

/** `areas` without blanks, one spelling per area (the engine's rule; the first one wins), sorted ignoring case. */
function areasOf(areas: readonly (string | null | undefined)[]): string[] {
  const seen = new Set<string>();
  const kept: string[] = [];
  for (const area of areas) {
    if (area === null || area === undefined || isBlank(area)) continue;
    const key = area.toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    kept.push(area);
  }
  return kept.sort(compareIgnoringCase);
}

function compareIgnoringCase(a: string, b: string): number {
  const x = a.toLowerCase();
  const y = b.toLowerCase();
  return x < y ? -1 : x > y ? 1 : 0;
}

/** A scope's tasks as a held list of the engine's state: `task.list`, `task.upsert`, `.removed` and `.reordered`. */
export const taskLists: HeldListKind<TaskScopeRef, TaskListParams, TaskListResult, TaskList> = {
  id: "organization.tasks",
  method: RpcMethods.TaskList,
  keyOf: (key) => `${key.scope}/${key.id}`,
  // The whole scope: the screens filter by area themselves.
  params: (key) => ({ scope: key.scope, scopeId: key.id }),
  fromResult: (result) => TaskList.of(result),
  pages: {
    next: (list, key) => (list.cursor === undefined || list.meets(key.finished) ? null : { scope: key.scope, scopeId: key.id, cursor: list.cursor }),
    add: (list, page) => list.add(page),
  },
  reduce(list, frame, key) {
    const message = frame.message;
    if (message.type !== "task.upsert" && message.type !== "task.removed" && message.type !== "task.reordered") return null;
    if (message.scope !== key.scope || message.scopeId !== key.id) return null;
    switch (message.type) {
      case "task.upsert":
        return list.upsert(message.task, message.finished);
      case "task.removed":
        return list.remove(message.taskIds, message.finished);
      case "task.reordered":
        return list.reorder(message.taskIds);
    }
  },
};
