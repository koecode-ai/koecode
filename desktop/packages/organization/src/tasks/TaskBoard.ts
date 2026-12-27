import type { ClientState, SessionRef } from "@koe/state";
import type { TextKey } from "@koe/texts";
import { RpcMethods, type Task, type TaskPriority, type TaskStatus } from "@koecode/koewire";
import { AreaFilter, isBlank } from "./AreaFilter";
import { TaskScopeRef, isFinished, taskLists } from "./TaskList";

/**
 * The board's columns, in order (the Mac's and the iPhone's: Pendiente, En curso, Finalizado), each the status of
 * its tasks. Android's `TaskColumn`.
 */
export type TaskColumn = "pending" | "in_progress" | "done";

export const TASK_COLUMNS: readonly TaskColumn[] = ["pending", "in_progress", "done"];

/** The text key of each column's title (the Mac's `boardTitle`). */
export const COLUMN_TITLES: Readonly<Record<TaskColumn, TextKey>> = {
  pending: "task_board_column_pending",
  in_progress: "task_board_column_in_progress",
  done: "task_board_column_done",
};

export const TaskColumn = {
  /**
   * The column of `status`: a task an older engine says the user verified is finished; a status this version
   * does not know shows as pending.
   */
  of(status: TaskStatus): TaskColumn {
    return isFinished(status) ? "done" : (TASK_COLUMNS.find((column) => column === status) ?? "pending");
  },
  /** The next column (a swipe on the iPhone, «Mover a…» first choice); none from the last. */
  next(column: TaskColumn): TaskColumn | undefined {
    return TASK_COLUMNS[TASK_COLUMNS.indexOf(column) + 1];
  },
};

/**
 * What the board shows before the engine says it: the tasks dragged or moved to another column,
 * and the pending order just dropped. The model drops each one when the engine's event comes, or the call fails.
 */
export interface LocalChanges {
  /** The column each moved task shows in, by id. */
  readonly moves?: ReadonlyMap<string, TaskColumn>;
  /** The visible pending ids in their new order. */
  readonly order?: readonly string[] | null;
}

/** The order of a priority on the pending column: P1, P2, then none. */
function rank(priority: TaskPriority): number {
  return priority === "high" ? 0 : priority === "medium" ? 1 : 2;
}

/** When a finished task was: its creation when it does not say. */
function finishedAt(task: Task): number {
  return task.completedAt ?? task.createdAt;
}

/** `tasks` with those named in `order` in that order, in the places they hold among the rest. */
function inOrder(tasks: readonly Task[], order: readonly string[]): readonly Task[] {
  const named = new Set(order);
  const byId = new Map(tasks.map((task) => [task.id, task]));
  const queue = order.filter((id) => byId.has(id));
  let next = 0;
  return tasks.map((task) => (named.has(task.id) ? byId.get(queue[next++]!)! : task));
}

/**
 * A scope's task board as one session sees it: the list of its project (or, without one, the session's own), the areas, every
 * column with its tasks in order, the column a narrow panel shows, and the counts. Pure: it is computed
 * from the engine's state, the filter and the column.
 */
export class TaskBoard {
  readonly engineId: string;
  /** The project's list (`scope: project`), the session's own without a project; null while the session is not known. */
  readonly scope: TaskScopeRef | null;
  /** The session's `task_area`: where new tasks go under «Todas». */
  readonly sessionArea: string | undefined;
  /** The list was loaded and its events keep it current. */
  readonly loaded: boolean;
  /** The engine is connected and lets this connection change tasks. */
  readonly canEdit: boolean;
  /** The project's areas (its tasks' and its sessions'), for the filter and the area menus. */
  readonly areas: readonly string[];
  readonly filter: AreaFilter;
  /** The column a narrow panel shows. */
  readonly column: TaskColumn;
  /** Every column's tasks that pass the filter, in the board's order. */
  readonly columns: Readonly<Record<TaskColumn, readonly Task[]>>;
  /** How many finished tasks pass the filter and are not loaded: «Ver más» brings them. */
  readonly moreFinished: number;

  constructor(o: {
    engineId: string;
    scope: TaskScopeRef | null;
    sessionArea: string | undefined;
    loaded: boolean;
    canEdit: boolean;
    areas: readonly string[];
    filter: AreaFilter;
    column: TaskColumn;
    columns: Readonly<Record<TaskColumn, readonly Task[]>>;
    moreFinished: number;
  }) {
    this.engineId = o.engineId;
    this.scope = o.scope;
    this.sessionArea = o.sessionArea;
    this.loaded = o.loaded;
    this.canEdit = o.canEdit;
    this.areas = o.areas;
    this.filter = o.filter;
    this.column = o.column;
    this.columns = o.columns;
    this.moreFinished = o.moreFinished;
  }

  /** The tasks of {@link column}. */
  get tasks(): readonly Task[] {
    return this.columns[this.column];
  }

  /** How many tasks each column has, with those not loaded. */
  get counts(): Readonly<Record<TaskColumn, number>> {
    return { pending: this.columns.pending.length, in_progress: this.columns.in_progress.length, done: this.columns.done.length + this.moreFinished };
  }

  /** Whether the board filters by area: a project's board does, a session's own board (no project) does not. */
  get hasAreas(): boolean {
    return this.scope?.scope === "project";
  }

  /** The area a task created now gets: the one filtered, none under «General», the session's under «Todas». */
  get newTaskArea(): string | undefined {
    if (!this.hasAreas) return undefined;
    switch (this.filter.kind) {
      case "all":
        return isBlank(this.sessionArea) ? undefined : this.sessionArea;
      case "general":
        return undefined;
      case "area":
        return this.filter.name;
    }
  }

  static of(state: ClientState, ref: SessionRef, filter: AreaFilter, column: TaskColumn, local: LocalChanges = {}): TaskBoard {
    const engine = state.engine(ref.engineId);
    const session = state.session(ref);
    const scope = TaskBoard.scopeOf(ref, session?.projectId, session !== undefined);
    const list = scope === null ? undefined : state.held(ref.engineId, taskLists, scope);
    const project = scope?.scope === "project";
    const shown = project ? filter : AreaFilter.all;
    const moves = local.moves;
    const moved = (task: Task): Task => {
      const to = moves?.get(task.id);
      return to === undefined || TaskColumn.of(task.status) === to ? task : { ...task, status: to };
    };
    const tasks = (list?.tasks ?? []).map(moved).filter((task) => AreaFilter.shows(shown, task.area));
    const sessionAreas = project ? [...(engine?.state.sessions.values() ?? [])].filter((other) => other.projectId === session?.projectId).map((other) => other.taskArea) : [];
    const of = (c: TaskColumn) => {
      const inColumn = tasks.filter((task) => TaskColumn.of(task.status) === c);
      return TaskBoard.ordered(c, c === "pending" && local.order ? inOrder(inColumn, local.order) : inColumn);
    };
    return new TaskBoard({
      engineId: ref.engineId,
      scope,
      sessionArea: session?.taskArea,
      loaded: list !== undefined,
      canEdit: engine?.isConnected === true && engine.state.canCall(RpcMethods.TaskUpdate),
      areas: project ? (list?.areas(sessionAreas) ?? []) : [],
      filter: shown,
      column,
      columns: { pending: of("pending"), in_progress: of("in_progress"), done: of("done") },
      moreFinished: list?.moreFinished(shown) ?? 0,
    });
  }

  /** The list a session's board shows: its project's, or its own when it has none; none while the session is unknown. */
  static scopeOf(ref: SessionRef, projectId: string | undefined, known: boolean): TaskScopeRef | null {
    if (!known) return null;
    return projectId === undefined || projectId === "" ? TaskScopeRef.session(ref.sessionId) : TaskScopeRef.project(projectId);
  }

  /**
   * Pending tasks by priority (P1, P2, then none), the list's order within each; the finished ones, the last
   * finished first; the others as listed.
   */
  static ordered(column: TaskColumn, tasks: readonly Task[]): readonly Task[] {
    // Array.prototype.sort is stable: the list's order is kept among equals.
    if (column === "pending") return [...tasks].sort((a, b) => rank(a.priority) - rank(b.priority));
    if (column === "in_progress") return tasks;
    return [...tasks].sort((a, b) => finishedAt(b) - finishedAt(a));
  }

  /** The filter a session starts with: its area, or every area. */
  static initialFilter(sessionArea: string | undefined): AreaFilter {
    return isBlank(sessionArea) ? AreaFilter.all : AreaFilter.area(sessionArea!.trim());
  }

  /**
   * The visible pending tasks in their new order when `moved` is dropped right above `before` (at the end
   * when `before` is null): what `task.reorder` takes, which puts them in the places they already hold,
   * so the hidden tasks of other areas keep theirs (the Mac's `movePendingTasks`). Null when nothing moves.
   */
  static reorderedPending(board: TaskBoard, moved: string, before: string | null): string[] | null {
    const ids = board.columns.pending.map((task) => task.id);
    const from = ids.indexOf(moved);
    if (from < 0 || moved === before) return null;
    const rest = ids.filter((id) => id !== moved);
    const to = before === null ? rest.length : rest.indexOf(before);
    if (to < 0) return null;
    rest.splice(to, 0, moved);
    return rest.every((id, index) => id === ids[index]) ? null : rest;
  }
}
