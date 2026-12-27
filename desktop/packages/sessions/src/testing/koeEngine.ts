/*
 * The fake engine's areas of Koe, for the tests only: nothing here ships in the
 * app. One `KoeEngineDouble` holds what an engine knows of its Koe, its escalations, «Pausar a Koe», its agent, the
 * autonomy log and Koe's footprint on the sessions, and answers the methods the app calls as the engine does
 * (`engine/docs` and koewire's descriptions): `decision.list`, `decision.answer`, `decision.pause`, `koe.*`,
 * `autonomy_log.*` and `session.set_koe_footprint`, with the events each change sends.
 *
 * It serves both doubles of `@koe/testing`: the fake engine that speaks KoeWire (`koeDomains(double)` → `new FakeEngine({ domains })`)
 * and the fake host of the window's tests (`installKoeDouble(host, double, emit)`).
 */
import { type FakeDomain, type FakeHost, type FakeMethodHandler, FakeRpcError, KoeWire, type RpcFields, fakeMethod, readParams, resultFields } from "@koe/testing";
import {
  type AutonomyLogItem,
  type Decision,
  type Frame,
  type KoeAgentOption,
  type Message,
  type RpcMethod,
  RpcMethods,
  type Session,
  type SessionKoeFootprint,
} from "@koecode/koewire";

/** The engine's id of the Koe a double creates (`koe.ensure` without one). */
export const KOE_ID = "0c0e0c0e-0000-4000-8000-00000000c0e0";

/** An open decision of Koe with two options, the first one recommended, unless said. */
export function decision(id: string, o: Partial<Decision> = {}): Decision {
  return {
    id,
    kind: "decision",
    title: `Decision ${id}`,
    context: "Why it matters",
    options: [{ label: "Yes" }, { label: "No" }],
    recommendation: 0,
    urgency: "normal",
    status: "open",
    createdAt: 1_000,
    ...o,
  };
}

/** Koe, the engine's orchestrator, in `path` (the engine's default folder unless said). */
export function koeSession(id: string = KOE_ID, o: Partial<Session> = {}): Session {
  return {
    id,
    rev: 1,
    name: "Koe",
    kind: "agent",
    path: "~/KoeCode/Koe",
    fullPath: "/home/dev/KoeCode/Koe",
    sortOrder: 0,
    isOrchestrator: true,
    role: "orchestrator",
    status: "running",
    activity: "idle",
    activeSubagentIds: [],
    holdingPeerMessage: false,
    ...o,
  };
}

/** An item of the autonomy log, a delegation unless said. */
export function autonomyItem(id: string, at: number, o: Partial<AutonomyLogItem> = {}): AutonomyLogItem {
  return { id, at, kind: "delegation", needsLook: false, ...o };
}

/** The agents a new engine lists as able to run Koe: Claude Code and Codex, both available. */
export function koeAgentOptions(o: Partial<Record<string, Partial<KoeAgentOption>>> = {}): KoeAgentOption[] {
  const base: KoeAgentOption[] = [
    { agent: "claude_code", name: "Claude Code", provider: "claude_code", state: "available" },
    { agent: "codex", name: "Codex", provider: "codex", state: "available" },
  ];
  return base.map((option) => ({ ...option, ...o[option.agent] }));
}

/** How a double reaches its engine: its events and its sessions. */
export interface KoeEngineSink {
  /** Sends an event to the engine's clients. */
  emit(message: Message): void;
  /** The engine's sessions now. */
  sessions(): readonly Session[];
  /** Adds or replaces a session and tells it (`session.upsert`). */
  upsertSession(session: Session): void;
}

/** A page of the autonomy log: at most this many items. */
export const AUTONOMY_PAGE = 100;

/** A typed handler of one method: the params → the result, or a `FakeRpcError` thrown. */
interface Typed<P, R> {
  readonly method: RpcMethod<P, R>;
  answer(params: P): R;
}

function typed<P, R>(method: RpcMethod<P, R>, answer: (params: P) => R): Typed<unknown, unknown> {
  return { method, answer } as unknown as Typed<unknown, unknown>;
}

/**
 * What one engine knows of its Koe and answers about it. A test sets the fields (or {@link failing}) and reads what
 * the app sent ({@link answers}, {@link disagreements}); the calls themselves are in the fake's own record.
 */
export class KoeEngineDouble {
  /** The inbox: open and closed items, in the order `decision.list` gives the open ones. */
  decisions: Decision[] = [];
  /** «Pausar a Koe»: off unless said. */
  koePaused = false;
  /** Koe's agent, as `koe.agent` gives it. */
  koeAgent: string | undefined = "claude_code";
  /** The agents `koe.agent` lists. */
  koeAgents: KoeAgentOption[] = koeAgentOptions();
  /** The log, newest first. */
  log: AutonomyLogItem[] = [];
  /** The `seq` `decision.list` answers at. */
  seq = 0;
  /** The folder of a Koe `koe.ensure` creates without a `path`. */
  koeFolder = "~/KoeCode/Koe";
  /** The id `koe.ensure` gives a new Koe. */
  newKoeId = KOE_ID;
  /** Methods answered with this error instead. */
  readonly failing = new Map<string, FakeRpcError>();
  /** `decision.answer`s taken, in order. */
  readonly answers: { readonly decisionId: string; readonly optionIndex?: number; readonly text?: string }[] = [];
  /** `autonomy_log.disagree`s taken, in order. */
  readonly disagreements: { readonly itemId: string; readonly comment: string }[] = [];

  private sink: KoeEngineSink | null = null;

  /** The engine this double serves (the domains and {@link installKoeDouble} attach it). */
  attach(sink: KoeEngineSink): void {
    this.sink = sink;
  }

  /** Koe, when the engine has one. */
  get koe(): Session | undefined {
    return this.sink?.sessions().find((session) => session.role === "orchestrator");
  }

  // --- What the engine does by itself, for the tests -------------------------------------------------

  /** Koe posts or changes an item: `decision.upsert`. */
  upsertDecision(item: Decision): void {
    this.decisions = [...this.decisions.filter((d) => d.id !== item.id), item];
    this.emit({ type: "decision.upsert", decision: item });
  }

  /** A closed item is dropped: `decision.removed`. */
  removeDecision(decisionId: string): void {
    this.decisions = this.decisions.filter((d) => d.id !== decisionId);
    this.emit({ type: "decision.removed", decisionId });
  }

  /** «Pausar a Koe» changes (from another client, Koe's voice): `decision.paused`. */
  setPaused(paused: boolean): void {
    this.koePaused = paused;
    this.emit({ type: "decision.paused", koePaused: paused });
  }

  /** A session appears or changes on the engine (Koe, created or moved): `session.upsert`. */
  upsertSession(session: Session): void {
    this.sink?.upsertSession(session);
  }

  /**
   * The engine changes Koe's footprint on a session by its own rules (Koe wrote to it, the user wrote to it, it
   * stopped…): `undefined` takes it away. The session goes out again, as the engine publishes it.
   */
  setFootprint(sessionId: string, footprint: SessionKoeFootprint | undefined, at = 3_000): void {
    const session = this.sink?.sessions().find((s) => s.id === sessionId);
    if (session === undefined) throw new Error(`no session ${sessionId}`);
    const { koeFootprint: _footprint, koeFootprintAt: _at, ...rest } = session;
    this.upsertSession({ ...rest, rev: session.rev + 1, ...(footprint === undefined ? {} : { koeFootprint: footprint, koeFootprintAt: at }) });
  }

  // --- Its methods ------------------------------------------------------------------------------------

  /** The handlers of each area, by method name. */
  handlers(): Record<"decisions" | "koe" | "autonomy_log" | "koe_footprint", readonly Typed<unknown, unknown>[]> {
    const M = RpcMethods;
    return {
      decisions: [
        typed(M.DecisionList, ({ includeClosed }) => ({
          decisions: this.decisions.filter((d) => includeClosed === true || d.status === "open"),
          koePaused: this.koePaused,
        })),
        typed(M.DecisionAnswer, ({ decisionId, optionIndex, text }) => {
          const item = this.decisions.find((d) => d.id === decisionId);
          if (item === undefined) throw new FakeRpcError("not_found", `no decision ${decisionId}`);
          if (item.status !== "open") throw new FakeRpcError("conflict", "the decision is closed");
          if (optionIndex !== undefined && (optionIndex < 0 || optionIndex >= item.options.length)) throw new FakeRpcError("invalid_params", "no such option");
          if (optionIndex === undefined && (text ?? "").trim() === "" && item.kind !== "action") throw new FakeRpcError("invalid_params", "an empty answer");
          this.answers.push({ decisionId, ...(optionIndex === undefined ? {} : { optionIndex }), ...(text === undefined ? {} : { text }) });
          const answered: Decision = {
            ...item,
            status: item.kind === "action" ? "resolved" : "answered",
            answer: { ...(optionIndex === undefined ? {} : { optionIndex }), ...(text === undefined ? {} : { text }), at: 2_000, device: "desktop" },
            closedAt: 2_000,
          };
          this.upsertDecision(answered);
          return { decision: answered };
        }),
        typed(M.DecisionPause, ({ paused }) => {
          const changed = paused !== this.koePaused;
          if (changed) this.setPaused(paused);
          return { koePaused: this.koePaused, changed };
        }),
      ],
      koe: [
        typed(M.KoeEnsure, ({ path }) => {
          const existing = this.koe;
          if (existing !== undefined) return { session: existing, created: false };
          const created = koeSession(this.newKoeId, { path: path ?? this.koeFolder });
          this.upsertSession(created);
          return { session: created, created: true };
        }),
        typed(M.KoeAgent, () => ({
          ...(this.koeAgent === undefined ? {} : { agent: this.koeAgent, state: this.koeAgents.find((o) => o.agent === this.koeAgent)?.state ?? "not_eligible" }),
          agents: this.koeAgents,
        })),
        typed(M.KoeUpdateAgent, ({ agent }) => {
          const option = this.koeAgents.find((o) => o.agent === agent);
          if (option === undefined) throw new FakeRpcError("invalid_params", `koe_agent_unknown: ${agent}`);
          if (option.state !== "available") throw new FakeRpcError("invalid_params", `koe_agent_${option.state}: ${agent}`);
          if (agent === this.koeAgent) return { agent, changed: false };
          this.koeAgent = agent;
          const koe = this.koe;
          if (koe !== undefined) this.upsertSession({ ...koe, rev: koe.rev + 1, agent, provider: option.provider });
          return { agent, changed: true };
        }),
      ],
      autonomy_log: [
        typed(M.AutonomyLogList, ({ before }) => {
          const older = this.log.filter((item) => before === undefined || item.at < before);
          return { items: older.slice(0, AUTONOMY_PAGE), hasMore: older.length > AUTONOMY_PAGE };
        }),
        typed(M.AutonomyLogDisagree, ({ itemId, comment }) => {
          this.logItem(itemId);
          if (comment.trim() === "") throw new FakeRpcError("invalid_params", "an empty comment");
          this.disagreements.push({ itemId, comment });
          return {};
        }),
      ],
      koe_footprint: [
        // As the engine: Koe and a stopped session are refused; the change reaches every client as the session.
        typed(M.SessionSetKoeFootprint, ({ sessionId, koe }) => {
          const session = this.sink?.sessions().find((s) => s.id === sessionId);
          if (session === undefined) throw new FakeRpcError("not_found", `no session ${sessionId}`);
          if (session.role === "orchestrator") throw new FakeRpcError("invalid_params", "Koe has no footprint");
          if (session.status !== "running" && session.status !== "starting") throw new FakeRpcError("invalid_params", "the session is stopped");
          this.setFootprint(sessionId, koe ? "koe" : "taken_by_user");
          return {};
        }),
      ],
    };
  }

  /** The answer to `method`, as it travels; throws {@link FakeRpcError} (one set in {@link failing} first). */
  answer(handler: Typed<unknown, unknown>, params: RpcFields | undefined): RpcFields {
    return resultFields(handler.method, this.run(handler, readParams(handler.method, params)));
  }

  /** The answer to `handler`'s method with its typed params. */
  run(handler: Typed<unknown, unknown>, params: unknown): unknown {
    const failure = this.failing.get(handler.method.name);
    if (failure !== undefined) throw failure;
    return handler.answer(params);
  }

  private logItem(itemId: string): AutonomyLogItem {
    const item = this.log.find((entry) => entry.id === itemId);
    if (item === undefined) throw new FakeRpcError("not_found", `no item ${itemId}`);
    return item;
  }

  private emit(message: Message): void {
    this.sink?.emit(message);
  }
}

/**
 * The domains of a fake engine that speaks KoeWire (`new FakeEngine({ domains: koeDomains(double) })`): `decisions`
 * (`decision.*`), `koe` (`koe.*`), `autonomy_log` (`autonomy_log.*`) and `koe_footprint`
 * (`session.set_koe_footprint`).
 */
export function koeDomains(double: KoeEngineDouble): FakeDomain[] {
  return Object.entries(double.handlers()).map(([id, handlers], index) => ({
    id,
    methods: Object.fromEntries(
      handlers.map((handler): [string, FakeMethodHandler] => [handler.method.name, fakeMethod(handler.method, (params) => double.run(handler, params))]),
    ),
    // The first domain attaches the double to its engine.
    ...(index === 0
      ? {
          start(engine) {
            double.attach({
              emit: (message) => void engine.emit(message),
              sessions: () => engine.state.sessions,
              upsertSession: (session) => void engine.upsertSession(session),
            });
          },
        }
      : {}),
  }));
}

/**
 * The double on a fake host of the window's tests: its methods answered by `double`, its events sent with `emit`
 * (usually `(frame) => link.current.emit(frame)`), and Koe created among the host's sessions.
 */
export function installKoeDouble(host: FakeHost, double: KoeEngineDouble, emit: (frame: Frame) => void): KoeEngineDouble {
  for (const handler of Object.values(double.handlers()).flat()) {
    host.handlers.set(handler.method.name, (params) => double.answer(handler, params));
  }
  double.attach({
    emit: (message) => emit(KoeWire.event(message)),
    sessions: () => host.sessions,
    upsertSession: (session) => {
      host.sessions = [...host.sessions.filter((s) => s.id !== session.id), session];
      emit(KoeWire.upsert(session));
    },
  });
  return double;
}
