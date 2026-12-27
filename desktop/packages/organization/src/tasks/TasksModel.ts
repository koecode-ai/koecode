import { type ReadonlyState, StateValue } from "@koe/koewire-client";
import { type ActionProblem, actionProblem, type ActionResult, type ClientState, CreationId, type SessionRef } from "@koe/state";
import { type RpcMethod, RpcMethods, type Task, type TaskPriority, type TaskUpdateParams } from "@koecode/koewire";
import { HeldListLoader, type ListCalls, type ListClient } from "../common/HeldListLoader";
import { AreaFilter, sameArea } from "./AreaFilter";
import { TaskBoard, TaskColumn } from "./TaskBoard";
import { FINISHED_STEP, type TaskList, isWhole, taskLists } from "./TaskList";

/** A task shown in another column until the engine speaks of it: `seen` is the list's task when it was moved. */
interface LocalMove {
  readonly to: TaskColumn;
  readonly seen: Task;
}

/** A pending order shown until the list changes: `seen` is the list when it was dropped. */
interface LocalOrder {
  readonly ids: readonly string[];
  readonly seen: TaskList | undefined;
}

/** How long a local change done by the engine waits for its event before the board shows the engine's state. */
export const LOCAL_CHANGE_TIMEOUT_MS = 5_000;

/** The texts the detail edits, committed together (Android's `TaskTexts`). */
export interface TaskTexts {
  readonly title: string;
  readonly notes: string;
  readonly resolution: string;
}

/**
 * The open task with its notes and its resolution, which its list may leave out: null until they are there, and
 * `failed` when the engine did not give them.
 */
export interface OpenedTask {
  readonly whole: Task | null;
  readonly failed: boolean;
}

const NOT_OPENED: OpenedTask = { whole: null, failed: false };

/** The calls the board makes: the app's {@link ClientDispatcher}. */
export interface TaskCalls extends ListCalls {
  request<P, R>(engineId: string, method: RpcMethod<P, R>, params: P): Promise<ActionResult<R>>;
}

/**
 * The tasks of a session's board: the
 * {@link board} for the filter and the column on screen, the task open in the {@link detail}, and the
 * actions on them. The list is loaded by a {@link HeldListLoader}; from then on the engine's events keep it.
 * Every change goes to the engine, and the board changes with its event; what was not done is
 * in {@link problem}.
 */
export class TasksModel {
  readonly board: ReadonlyState<TaskBoard>;
  /** The task open in the detail, as the list has it now; undefined when none is open, or it was deleted. */
  readonly detail: ReadonlyState<Task | undefined>;
  /** The detail's texts as they were when the task was opened, or last saved: what an edit is compared with. */
  readonly opened = new StateValue<OpenedTask>(NOT_OPENED);
  /** The last action that was not done, until it is dismissed or another one is done. */
  readonly problem = new StateValue<ActionProblem | null>(null);

  /** More finished tasks are being loaded. */
  readonly loadingMore = new StateValue(false);

  private readonly filter: StateValue<AreaFilter>;
  /** The filter whose finished tasks could not be loaded: only the user asks for them again («Ver más»). */
  private unfilled: AreaFilter | null = null;
  private readonly column = new StateValue<TaskColumn>("pending");
  private readonly openTask = new StateValue<string | null>(null);
  private readonly boardValue: StateValue<TaskBoard>;
  private readonly detailValue = new StateValue<Task | undefined>(undefined);
  private readonly moves = new StateValue<ReadonlyMap<string, LocalMove>>(new Map());
  private readonly order = new StateValue<LocalOrder | null>(null);
  private readonly timers = new Set<ReturnType<typeof setTimeout>>();
  private readonly lists: HeldListLoader<NonNullable<TaskBoard["scope"]>>;
  private readonly stops: (() => void)[] = [];
  private readonly client: ListClient;
  private readonly calls: TaskCalls;
  private readonly ref: SessionRef;
  private readonly newTasks = new CreationId();

  constructor(client: ListClient, calls: TaskCalls, ref: SessionRef) {
    this.client = client;
    this.calls = calls;
    this.ref = ref;
    this.filter = new StateValue(TaskBoard.initialFilter(client.state.value.session(ref)?.taskArea));
    this.boardValue = new StateValue(this.compute(client.state.value));
    this.board = this.boardValue;
    this.detail = this.detailValue;
    this.refreshDetail();
    const update = () => {
      this.boardValue.set(this.compute(this.client.state.value));
      this.refreshDetail();
      this.fillFinished();
    };
    const onState = () => {
      this.pruneLocal();
      update();
    };
    this.stops.push(
      client.state.subscribe(onState),
      this.filter.subscribe(update),
      this.column.subscribe(update),
      this.openTask.subscribe(update),
      this.moves.subscribe(update),
      this.order.subscribe(update),
    );
    this.lists = new HeldListLoader(client, calls, ref.engineId, taskLists, (result) => this.report(result));
    this.lists.follow((state) => {
      const session = state.session(ref);
      return TaskBoard.scopeOf(ref, session?.projectId, session !== undefined);
    });
  }

  /** Stops following the state and lets the list go. */
  dispose(): void {
    for (const stop of this.stops) stop();
    for (const timer of this.timers) clearTimeout(timer);
    this.timers.clear();
    this.lists.dispose();
  }

  /** Whether the last load of the list failed («Reintentar»). */
  get loadFailed(): ReadonlyState<boolean> {
    return this.lists.failed;
  }

  retryLoad(): void {
    const scope = this.board.value.scope;
    if (scope !== null) void this.lists.retry(scope);
  }

  selectFilter(filter: AreaFilter): void {
    this.unfilled = null;
    this.filter.set(filter);
  }

  /** «Ver más»: the finished tasks that follow those the board shows. */
  async showMore(): Promise<void> {
    const { filter, scope } = this.board.value;
    const list = this.list();
    if (scope !== null && list !== undefined) await this.loadFinished(list, filter, list.finishedHeld(filter) + FINISHED_STEP);
  }

  selectColumn(column: TaskColumn): void {
    this.column.set(column);
  }

  open(task: Task): void {
    this.opened.set(isWhole(task) ? { whole: task, failed: false } : NOT_OPENED);
    this.openTask.set(task.id);
    if (!isWhole(task)) void this.loadOpened();
  }

  /** Asks for the open task's texts (`task.get`); also «Reintentar». */
  async loadOpened(): Promise<void> {
    const id = this.openTask.value;
    const scope = this.board.value.scope;
    if (id === null || scope === null) return;
    this.opened.set(NOT_OPENED);
    const result = await this.calls.request(this.ref.engineId, RpcMethods.TaskGet, { scope: scope.scope, scopeId: scope.id, taskId: id });
    if (this.openTask.value !== id) return;
    this.opened.set(result.kind === "done" ? { whole: result.value.task, failed: false } : { whole: null, failed: true });
  }

  closeDetail(): void {
    this.openTask.set(null);
    this.opened.set(NOT_OPENED);
  }

  dismissProblem(): void {
    this.problem.set(null);
  }

  /** Adds a task titled `title` (trimmed; blank adds nothing) in the board's area; false when nothing was sent. */
  create(title: string): boolean {
    const board = this.board.value;
    const scope = board.scope;
    if (scope === null) return false;
    const trimmed = title.trim();
    if (trimmed === "") return false;
    // As the iPhone: the new task is pending, so a narrow board shows that column.
    this.column.set("pending");
    const area = board.newTaskArea;
    const params = { scope: scope.scope, scopeId: scope.id, title: trimmed, ...(area === undefined ? {} : { area }) };
    void this.perform(RpcMethods.TaskCreate, { id: this.newTasks.for(params), ...params }).then((result) => {
      if (result.kind === "done") this.newTasks.done();
    });
    return true;
  }

  /**
   * Moves `task` to `to` (`task.update {status}`); nothing when it is there already. The card shows in `to`
   * at once, and goes back to where the engine has it when the call fails.
   */
  async move(task: Task, to: TaskColumn): Promise<ActionResult<unknown> | null> {
    if (TaskColumn.of(task.status) === to) return null;
    const seen = this.listTask(task.id) ?? task;
    this.moves.set(new Map(this.moves.value).set(task.id, { to, seen }));
    const result = await this.update(task, { status: to });
    const isOurs = () => this.moves.value.get(task.id)?.seen === seen;
    const drop = () => {
      if (!isOurs()) return;
      const next = new Map(this.moves.value);
      next.delete(task.id);
      this.moves.set(next);
    };
    if (result === null || result.kind !== "done") drop();
    else this.later(drop);
    return result;
  }

  setPriority(task: Task, priority: TaskPriority): void {
    if (task.priority !== priority) void this.update(task, { priority });
  }

  /** Moves `task` to `area` (blank or undefined: general; the engine reads `""` as none). */
  setArea(task: Task, area: string | undefined): void {
    const wanted = area?.trim() ?? "";
    if (wanted !== (task.area ?? "")) void this.update(task, { area: wanted });
  }

  /**
   * The detail's texts, when they changed: only the changed fields go; a blank title is ignored. The notes and the
   * resolution are compared with the ones the detail opened with ({@link opened}), and never go before it has them.
   * The engine's answer, or null when nothing was sent.
   */
  async save(task: Task, texts: TaskTexts): Promise<ActionResult<unknown> | null> {
    const whole = this.opened.value.whole;
    const title = texts.title.trim();
    const notes = texts.notes.trim();
    const resolution = texts.resolution.trim();
    const change: { title?: string; notes?: string; resolution?: string } = {};
    if (title !== "" && title !== task.title) change.title = title;
    // Trimmed on both sides, as the Mac: a text that differs only in its surrounding blanks is not rewritten.
    if (whole !== null && notes !== (whole.notes ?? "").trim()) change.notes = notes;
    if (whole !== null && resolution !== (whole.resolution ?? "").trim()) change.resolution = resolution;
    if (Object.keys(change).length === 0) return null;
    const result = await this.update(task, change);
    const now = this.opened.value.whole;
    if (result?.kind === "done" && now?.id === task.id) {
      const saved = { ...(change.notes === undefined ? {} : { notes }), ...(change.resolution === undefined ? {} : { resolution }) };
      this.opened.set({ whole: { ...now, ...saved }, failed: false });
    }
    return result;
  }

  /**
   * The visible pending tasks in their new order (`task.reorder`), when `moved` goes right above `before`
   * (at the end when null). The board shows the engine's order again with its event.
   */
  reorder(moved: string, before: string | null): Promise<ActionResult<unknown> | null> {
    const board = this.board.value;
    const scope = board.scope;
    const taskIds = TaskBoard.reorderedPending(board, moved, before);
    if (scope === null || taskIds === null) return Promise.resolve(null);
    const local: LocalOrder = { ids: taskIds, seen: this.client.state.value.held(this.ref.engineId, taskLists, scope) };
    this.order.set(local);
    const drop = () => {
      if (this.order.value === local) this.order.set(null);
    };
    return this.perform(RpcMethods.TaskReorder, { scope: scope.scope, scopeId: scope.id, taskIds }).then((result) => {
      // `reordered: false`: the engine changed nothing (an id no longer pending), and the board shows its order.
      if (result.kind !== "done" || !result.value.reordered) drop();
      else this.later(drop);
      return result;
    });
  }

  delete(task: Task): void {
    const scope = this.board.value.scope;
    if (scope === null) return;
    if (task.id === this.openTask.value) this.openTask.set(null);
    void this.perform(RpcMethods.TaskDelete, { scope: scope.scope, scopeId: scope.id, taskIds: [task.id] });
  }

  /** The spelling an area typed with «Nueva…» takes: the project's when it has one ignoring case. */
  resolveArea(typed: string): string | undefined {
    const area = typed.trim();
    if (area === "") return undefined;
    return this.board.value.areas.find((known) => sameArea(known, area)) ?? area;
  }

  /** A filter whose finished tasks are further on than the loaded ones gets its first ones by itself. */
  private fillFinished(): void {
    const { filter, scope, moreFinished } = this.board.value;
    const list = this.list();
    if (scope === null || list === undefined || moreFinished === 0 || this.loadingMore.value) return;
    if (this.unfilled !== null && AreaFilter.same(this.unfilled, filter)) return;
    const held = list.finishedHeld(filter);
    if (held >= FINISHED_STEP || this.client.state.value.engine(this.ref.engineId)?.isConnected !== true) return;
    void this.loadFinished(list, filter, FINISHED_STEP);
  }

  /** Loads the list again with `shown` finished tasks of `filter`, and no fewer of the others than it has. */
  private async loadFinished(list: TaskList, filter: AreaFilter, shown: number): Promise<void> {
    const scope = this.board.value.scope;
    if (scope === null || this.loadingMore.value) return;
    this.loadingMore.set(true);
    const finished = { total: Math.max(FINISHED_STEP, list.finishedHeld(AreaFilter.all)), filter, shown };
    const result = await this.calls.loadList(this.ref.engineId, taskLists, { ...scope, finished });
    this.unfilled = result.kind === "done" ? null : filter;
    this.report(result);
    this.loadingMore.set(false);
    this.fillFinished();
  }

  /** The list on screen, once loaded. */
  private list(): TaskList | undefined {
    const scope = this.boardValue.value.scope;
    return scope === null ? undefined : this.client.state.value.held(this.ref.engineId, taskLists, scope);
  }

  /** Sends an update of `task` that names only `change`. */
  private update(task: Task, change: Omit<TaskUpdateParams, "scope" | "scopeId" | "taskId">): Promise<ActionResult<unknown> | null> {
    const scope = this.board.value.scope;
    if (scope === null) return Promise.resolve(null);
    return this.perform(RpcMethods.TaskUpdate, { scope: scope.scope, scopeId: scope.id, taskId: task.id, ...change });
  }

  private async perform<P, R>(method: RpcMethod<P, R>, params: P): Promise<ActionResult<R>> {
    const result = await this.calls.request(this.ref.engineId, method, params);
    this.report(result);
    return result;
  }

  private report(result: ActionResult<unknown>): void {
    const problem = actionProblem(result);
    if (problem !== null) this.problem.set(problem);
  }

  private compute(state: ClientState): TaskBoard {
    const moves = new Map([...this.moves.value].map(([id, move]) => [id, move.to] as const));
    return TaskBoard.of(state, this.ref, this.filter.value, this.column.value, { moves, order: this.order.value?.ids ?? null });
  }

  /** The list's task `id` now. */
  private listTask(id: string): Task | undefined {
    return this.list()?.get(id);
  }

  /** Lets the engine's word replace the local changes: a task it spoke of, a list it changed. */
  private pruneLocal(): void {
    const scope = TaskBoard.scopeOf(this.ref, this.client.state.value.session(this.ref)?.projectId, this.client.state.value.session(this.ref) !== undefined);
    const list = scope === null ? undefined : this.client.state.value.held(this.ref.engineId, taskLists, scope);
    if (this.moves.value.size > 0) {
      const kept = new Map([...this.moves.value].filter(([id, move]) => list?.get(id) === move.seen));
      if (kept.size !== this.moves.value.size) this.moves.set(kept);
    }
    const order = this.order.value;
    if (order !== null && order.seen !== list) this.order.set(null);
  }

  /** Runs `drop` when the engine's event has not come in {@link LOCAL_CHANGE_TIMEOUT_MS}. */
  private later(drop: () => void): void {
    const timer = setTimeout(() => {
      this.timers.delete(timer);
      drop();
    }, LOCAL_CHANGE_TIMEOUT_MS);
    this.timers.add(timer);
  }

  private refreshDetail(): void {
    const id = this.openTask.value;
    this.detailValue.set(id === null ? undefined : this.list()?.get(id));
  }
}
