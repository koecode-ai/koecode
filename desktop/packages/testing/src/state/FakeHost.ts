import {
  type Alert,
  type Capability,
  type ChatHistoryResult,
  type KnowledgeListResult,
  type MachineKind,
  type PlanListResult,
  type ProcessListResult,
  type Project,
  type QueueEntry,
  type RpcErrorCode,
  type RpcMethod,
  RpcMethods,
  type Session,
  type Task,
  type TaskListResult,
} from "@koecode/koewire";
import type { ProtocolSession } from "@koe/koewire-client";
import type { Frame } from "@koecode/koewire";
import { KoeWire } from "../builders";
import { FakeRpcError, type RpcFields, readParams, resultFields } from "../rpc";

/** This desktop as the fake host names it where terminals are open (`welcome.terminal_device`), as the own engine does. */
export const THIS_DESKTOP_DEVICE = "app:desktop_app";

/** One call a {@link FakeHost} received. */
export class Call {
  readonly method: string;
  readonly params: RpcFields | undefined;

  constructor(method: string, params: RpcFields | undefined) {
    this.method = method;
    this.params = params;
  }

  /** The params decoded as `method`'s. */
  paramsOf<P>(method: RpcMethod<P, unknown>): P {
    return readParams(method, this.params);
  }
}

/** A promise a test settles when it wants: a call waits for it before it answers. */
export class Gate {
  readonly opened: Promise<void>;
  open!: () => void;

  constructor() {
    this.opened = new Promise((resolve) => {
      this.open = resolve;
    });
  }
}

/**
 * What a fake host holds and answers, for the tests of the state (Android's `core/state` `FakeHost.kt`):
 * its sessions and projects with the `seq` of their lists, the chat pages, the methods that fail, and every
 * call it received (across its sessions). It speaks no frames: a fake protocol session calls
 * {@link answer} (`FakeSession` and `FakeLink`, with the `storeRig` that puts a store and a dispatcher
 * over them). For a fake that speaks KoeWire over a pipe, see `FakeEngine`.
 */
export class FakeHost {
  static readonly NEW_SESSION = "0e3b9f6c-1111-4a2b-9c3d-5e6f7a8b9c0d";

  sessions: readonly Session[] = [];
  projects: readonly Project[] = [];
  seq = 0;

  /** `welcome.capabilities`. */
  capabilities: ReadonlySet<Capability> = new Set();

  /** `welcome.terminal_device`: this device as the engine names it where terminals are open. Read when a session opens. */
  terminalDevice = THIS_DESKTOP_DEVICE;

  /** @internal The sessions open over it now: what {@link updateSession} tells. */
  readonly openSessions = new Set<{ emit(frame: Frame): void }>();

  /** `welcome.engine.machine`: the kind of computer it runs on; none unless said. */
  machine: MachineKind | undefined = undefined;

  /** `task.list` answers, by `scope_id`, and by `scope_id#cursor` the pages that follow (an empty list at `seq` otherwise). */
  tasks: ReadonlyMap<string, TaskListResult> = new Map();

  /** `knowledge.list` answers, by `project_id` (undefined: global; an empty list at `seq` otherwise). */
  knowledge: ReadonlyMap<string | undefined, KnowledgeListResult> = new Map();

  /** `process.list` answers, by `project_id` (none otherwise). */
  processes: ReadonlyMap<string, ProcessListResult> = new Map();

  /** `plan.list` answers, by `project_id` (an empty list at `seq` otherwise). */
  plans: ReadonlyMap<string, PlanListResult> = new Map();

  /** The alerts in force, newest first: what `alert.list` answers. */
  alerts: readonly Alert[] = [];

  /** «Lo que te espera», newest first: what `waiting.list` answers. */
  waiting: readonly Alert[] = [];

  /** `session.queue` answers, by `session_id` (an empty queue otherwise). */
  queues: ReadonlyMap<string, readonly QueueEntry[]> = new Map();

  /** What `terminal.subscribe` replays, by `session_id` (nothing otherwise). */
  terminalBuffers: ReadonlyMap<string, Uint8Array> = new Map();

  /** `chat.history` answers: (session id, before, after) → page. */
  history: (sessionId: string, before: string | undefined, after: string | undefined) => ChatHistoryResult = () => ({
    items: [],
    hasMore: false,
  });

  /**
   * Answers of the methods this host does not know by itself (the lists of other packages' tests): the
   * params as they came → the result as it travels (`resultFields` builds it from a typed one).
   */
  readonly handlers = new Map<string, (params: RpcFields | undefined, from: ProtocolSession | undefined) => RpcFields>();

  /** Hear every frame a session over this host sends that is not a call (`terminal.in`…), with the session. */
  readonly listeners = new Set<(frame: Frame, from: ProtocolSession) => void>();

  /** Methods answered with this error. */
  readonly failing = new Map<string, RpcErrorCode>();

  /** A call of the method waits for this before it answers (to hold a list in flight). */
  readonly gates = new Map<string, Gate>();

  readonly calls: Call[] = [];

  readonly engineId: string;

  constructor(engineId: string) {
    this.engineId = engineId;
  }

  /** @internal A session over this host sent `frame`. */
  heard(frame: Frame, from: ProtocolSession): void {
    for (const listener of [...this.listeners]) listener(frame, from);
  }

  /**
   * The engine changes session `id` by `change` (its `rev` one higher): kept for the next `session.list` and told to
   * every session open over it (`session.upsert`). Nothing when it holds no such session.
   */
  updateSession(id: string, change: (session: Session) => Session): void {
    const current = this.sessions.find((session) => session.id === id);
    if (current === undefined) return;
    const next = { ...change(current), rev: current.rev + 1 };
    this.sessions = this.sessions.map((session) => (session.id === id ? next : session));
    for (const open of [...this.openSessions]) open.emit(KoeWire.upsert(next));
  }

  callsOf(method: string | RpcMethod<unknown, unknown>): Call[] {
    const name = typeof method === "string" ? method : method.name;
    return this.calls.filter((call) => call.method === name);
  }

  /** The result of a call, as it travels; throws {@link FakeRpcError} for an error answer. */
  async answer(method: string, params: RpcFields | undefined, from?: ProtocolSession): Promise<RpcFields> {
    this.calls.push(new Call(method, params));
    await this.gates.get(method)?.opened;
    const failing = this.failing.get(method);
    if (failing !== undefined) throw new FakeRpcError(failing, `failing ${method}`);
    const handler = this.handlers.get(method);
    if (handler !== undefined) return handler(params, from);
    const M = RpcMethods;
    const p = <P>(m: RpcMethod<P, unknown>): P => readParams(m, params);
    switch (method) {
      case M.SessionList.name:
        return resultFields(M.SessionList, { sessions: this.sessions });
      case M.ProjectList.name:
        return resultFields(M.ProjectList, { projects: this.projects });
      case M.ChatHistory.name: {
        const { sessionId, before, after } = p(M.ChatHistory);
        return resultFields(M.ChatHistory, this.history(sessionId, before, after));
      }
      case M.AlertList.name:
        return resultFields(M.AlertList, { alerts: this.alerts });
      case M.WaitingList.name:
        return resultFields(M.WaitingList, { alerts: this.waiting });
      case M.SessionQueue.name:
        return resultFields(M.SessionQueue, { entries: this.queues.get(p(M.SessionQueue).sessionId) ?? [] });
      case M.TaskList.name:
        return resultFields(M.TaskList, this.tasks.get([p(M.TaskList).scopeId, p(M.TaskList).cursor].filter((part) => part !== undefined).join("#")) ?? { tasks: [], areas: [] });
      case M.ProcessList.name: {
        const { projectId } = p(M.ProcessList);
        return resultFields(M.ProcessList, (projectId === undefined ? undefined : this.processes.get(projectId)) ?? { processes: [] });
      }
      case M.PlanList.name:
        return resultFields(M.PlanList, this.plans.get(p(M.PlanList).projectId) ?? { plans: [] });
      case M.KnowledgeList.name:
        return resultFields(M.KnowledgeList, this.knowledge.get(p(M.KnowledgeList).projectId) ?? { entries: [] });
      case M.TaskCreate.name:
        return resultFields(M.TaskCreate, { task: task(p(M.TaskCreate).title) });
      case M.TaskUpdate.name: {
        const { scopeId, taskId } = p(M.TaskUpdate);
        return resultFields(M.TaskUpdate, { scope: "project", scopeId: scopeId ?? "", task: task(taskId) });
      }
      case M.TaskDelete.name: {
        const { scopeId, taskIds } = p(M.TaskDelete);
        return resultFields(M.TaskDelete, { scope: "project", scopeId: scopeId ?? "", taskIds });
      }
      case M.TerminalSubscribe.name: {
        const { sessionId, cols, rows } = p(M.TerminalSubscribe);
        return resultFields(M.TerminalSubscribe, {
          buffer: this.terminalBuffers.get(sessionId) ?? new Uint8Array(),
          cols: cols ?? 80,
          rows: rows ?? 24,
        });
      }
      case M.SessionSend.name:
        return resultFields(M.SessionSend, { itemId: p(M.SessionSend).messageId });
      case M.SessionCreate.name: {
        const created = KoeWire.session({ id: FakeHost.NEW_SESSION, projectId: p(M.SessionCreate).projectId, name: "new" });
        this.sessions = [...this.sessions, created];
        return resultFields(M.SessionCreate, { session: created });
      }
      default:
        return new Map();
    }
  }
}

function task(title: string): Task {
  return { id: `t-${title}`, title, status: "pending", priority: "none", createdAt: 0 };
}
