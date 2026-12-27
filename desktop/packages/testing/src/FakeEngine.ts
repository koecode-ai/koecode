import type { CloseReason } from "@koe/koewire-client";
import {
  type Alert,
  type AlertSettings,
  type Capability,
  type ChatHistoryParams,
  type ChatHistoryResult,
  type ChatItem,
  type ChatWatchParams,
  type Close,
  type CloseCode,
  type EngineInfo,
  type Frame,
  type Hello,
  MIN_PROTOCOL_VERSION,
  type Message,
  PROTOCOL_VERSION,
  type Project,
  type QueueEntry,
  type Resync,
  type ResyncComplete,
  type Rpc,
  type RpcMethod,
  RpcMethods,
  type RpcResult,
  type Session,
  type SessionSendParams,
  decodeFrame,
  encodeFrame,
  frameOf,
  frameType,
  messageInfo,
  messageType,
} from "@koecode/koewire";
import type { EngineListener, EngineSocket } from "./FramePipe";
import { defined } from "./builders";
import { FakeRpcError, type RpcFields, paramsFields, readParams, resultFields } from "./rpc";

/** The largest frame either side may send (1 MiB), as the engine's `welcome.max_frame_bytes`. */
export const MAX_FRAME_BYTES = 1 << 20;

/** A handler's answer that never comes: the call times out on the client. */
export const NO_ANSWER: unique symbol = Symbol("koe.testing.no-answer");

/**
 * Answers the calls of one method: the params as they came and the {@link FakeEngineContext}. It returns
 * the result as it travels (a map; nothing for an empty result), a {@link FakeRpcError} (or throws it), or
 * {@link NO_ANSWER}; it may be async. {@link fakeMethod} builds one from typed params and result.
 */
export type FakeMethodHandler = (params: RpcFields, ctx: FakeEngineContext) => unknown;

/**
 * An area a fake engine serves beyond its own basics: methods, and through the context events and the
 * engine's common state. Each package exports the domains of its area (`src/testing/`) and its tests give
 * them to `new FakeEngine({ domains: [...] })`; nobody edits the fake engine.
 */
export interface FakeDomain {
  /** Unique among an engine's domains. */
  readonly id: string;
  /** The handlers, by method name. A method of two domains is an error; one of the engine's own is replaced. */
  readonly methods: Readonly<Record<string, FakeMethodHandler>>;
  /** Called once when the engine is built (to seed state, to hear what clients send). */
  start?(engine: FakeEngine): void;
}

/** What a handler gets besides the params. */
export interface FakeEngineContext {
  readonly engine: FakeEngine;
  /** The connection that called. */
  readonly connection: FakeConnection;
  /** The engine's common state (projects, sessions, chat). */
  readonly state: FakeEngineState;
  /** Sends an event, with the next `seq`, to every welcomed connection; its `seq`. */
  emit(message: Message): number;
  /** Sends a stream frame (no `seq`, never replayed) to every welcomed connection. */
  stream(message: Message): void;
}

/** A handler of `method` with its params and result typed (params that do not fit are `invalid_params`). */
export function fakeMethod<P, R>(
  method: RpcMethod<P, R>,
  handler: (params: P, ctx: FakeEngineContext) => R | FakeRpcError | typeof NO_ANSWER | Promise<R | FakeRpcError | typeof NO_ANSWER>,
): FakeMethodHandler {
  return async (fields, ctx) => {
    const answer = await handler(readParams(method, fields), ctx);
    return answer instanceof FakeRpcError || answer === NO_ANSWER ? answer : resultFields(method, answer);
  };
}

/** The state every domain of a fake engine shares: what `session.list`, `project.list` and `chat.history` answer. */
export class FakeEngineState {
  sessions: Session[] = [];
  projects: Project[] = [];
  /** The colour it gives a new project: what `project.list` answers in `next_color`; none unless a test says. */
  nextColor: string | undefined;
  /** The chat items of each session, oldest first. */
  readonly chat = new Map<string, ChatItem[]>();
  /** The messages waiting for each session, in delivery order: what `session.queue` answers. */
  readonly queues = new Map<string, QueueEntry[]>();
  /** The alerts in force, newest first: what `alert.list` answers. */
  alerts: Alert[] = [];
  /** «Lo que te espera», newest first: what `waiting.list` answers. */
  waiting: Alert[] = [];
  /** The four alert switches: what `alert.settings` answers and `alert.update_settings` changes. */
  alertSettings: AlertSettings = { needsYou: true, planFinished: true, koeMessage: true, turnEnded: false };

  session(id: string): Session | undefined {
    return this.sessions.find((s) => s.id === id);
  }

  project(id: string): Project | undefined {
    return this.projects.find((p) => p.id === id);
  }
}

/** A pairing window: the one-time token of the pairing link. */
export interface PairingWindow {
  readonly token: string;
}

export interface FakeEngineOptions {
  /** The engine's identity (a fake Linux engine named `name` otherwise). */
  engine?: EngineInfo;
  name?: string;
  engineId?: string;
  /** `welcome.capabilities`. */
  capabilities?: readonly Capability[];
  /** `welcome.boot_id` (a random one otherwise); `null` for an engine that sends none. */
  bootId?: string | null;
  /** How many events are kept for `resync`; an older `last_seq` is a gap. */
  eventBufferSize?: number;
  /** Whether its clients are trusted (true unless said): otherwise they must pair first. */
  paired?: boolean;
  /** Wrong claims allowed while a window is open; then `rate_limited`. */
  maxPairingAttempts?: number;
  /** The certificate `pairing.claim` returns. */
  certificate?: Uint8Array;
  sessions?: readonly Session[];
  projects?: readonly Project[];
  /** Whether a `session.send` becomes a `user` chat item with the prompt's `message_id` (true unless said). */
  echoPrompts?: boolean;
  /** The areas it serves beyond its basics. */
  domains?: readonly FakeDomain[];
  /** Milliseconds since 1970 (`Date.now` otherwise). */
  clock?: () => number;
}

/**
 * A fake KoeWire engine in TypeScript (Android's `testing/fake-engine` `FakeEngine.kt`, its basics). It
 * speaks KoeWire with koewire over whatever gives it {@link EngineSocket}s: the in-memory `FramePipe`
 * (`pipe.listen(target, engine)`), or a real WebSocket through the Rust core (`WsEngineServer`).
 *
 * - Every connection starts with `auth_status` (trusted unless the engine is not {@link paired}).
 * - `hello` gets `welcome` (with {@link capabilities}, the engine's `last_seq` and its `boot_id`), or
 *   `close protocol_incompatible` for a client older than KoeWire, or the `close` set in {@link closeOnHello}.
 * - `rpc` calls get their `rpc_result`: the handlers set
 *   with {@link onRpc} and {@link handle}, those of the {@link FakeDomain}s, and the engine's own:
 *   `engine.ping`, `engine.info`, `session.list`, `project.list` and `chat.history` (from {@link state}),
 *   `chat.watch` (recorded per connection) and `session.send` (idempotent by `message_id`, every delivery
 *   recorded in {@link sessionSends}); `unknown_method` otherwise. While a window is open
 *   ({@link openPairing}), `pairing.claim` by token.
 * - Events ({@link emit}) carry a `seq` and go to every welcomed connection; the last `eventBufferSize`
 *   are kept for `resync`, which replays them, or answers `gap` when the client's `seq` is older than the
 *   buffer or its `boot_id` is of another run ({@link restart}).
 * - `chat.upsert` only goes to the connections that watch its session (all of them until `chat.watch`
 *   narrows the set), and a capability's events only to the clients that announced it.
 * - The engine can `close {code}` its connections ({@link closeConnections}), drop them without a word
 *   ({@link dropConnections}), stop and start listening ({@link stop}, {@link start}) and call a client
 *   ({@link callClient}, device RPC).
 * - What a client sends besides `hello`, `rpc`, `rpc_result` and `resync` goes to {@link onMessage}.
 */
export class FakeEngine implements EngineListener {
  readonly engine: EngineInfo;
  readonly state = new FakeEngineState();
  readonly eventBufferSize: number;
  readonly maxPairingAttempts: number;
  readonly certificate: Uint8Array;
  readonly echoPrompts: boolean;
  readonly clock: () => number;

  /** `welcome.capabilities`. */
  capabilities: readonly Capability[];

  /** `welcome.boot_id`; undefined for an engine that sends none. */
  bootId: string | undefined;

  /** Whether its clients are trusted. A successful `pairing.claim` sets it. */
  paired: boolean;

  /** When set, the answer to every `hello`: the connection is closed with it. */
  closeOnHello: Pick<Close, "code" | "message"> | null = null;

  /** When false, new connections do not open: an engine out of reach. */
  reachable = true;

  /** Every connection the engine accepted, open or not, oldest first. */
  readonly connections: FakeConnection[] = [];

  /** Every `session.send` received, in order, resends included. */
  readonly sessionSends: SessionSendParams[] = [];

  /** Every call received, in order (after `hello`, whoever answered). */
  readonly calls: { readonly connection: FakeConnection; readonly rpc: Rpc }[] = [];

  /**
   * `chat.history`'s answer (the engine's own handler). By default it pages over {@link state}'s chat with
   * the items' ids as cursors: the newest `limit` without a cursor (its cursor goes back), the items
   * before `before`, or those after `after`. As the engine's, a cursor it gave in an earlier run (before a
   * {@link restart}) reads as a first load: the newest page.
   */
  history: (params: ChatHistoryParams) => ChatHistoryResult = (params) => this.defaultHistory(params);

  private readonly handlers = new Map<string, FakeMethodHandler>();
  /** The engine's runs so far ({@link restart}), and the run each `chat.history` cursor was given in. */
  private run = 0;
  private readonly cursorRuns = new Map<string, number>();
  private readonly messageListeners: ((connection: FakeConnection, message: Message) => void)[] = [];
  private readonly buffer: Frame[] = [];
  private readonly sentItems = new Map<string, string>();
  private seq = 0;
  private window: PairingWindow | null = null;
  private failedAttempts = 0;
  private connectionIds = 0;
  private callIds = 0;

  constructor(options: FakeEngineOptions = {}) {
    this.engine = options.engine ?? FakeEngine.defaultEngineInfo(options.name, options.engineId);
    this.capabilities = [...(options.capabilities ?? [])];
    this.bootId = options.bootId === null ? undefined : (options.bootId ?? crypto.randomUUID());
    this.eventBufferSize = options.eventBufferSize ?? 1_000;
    this.paired = options.paired ?? true;
    this.maxPairingAttempts = options.maxPairingAttempts ?? 5;
    this.certificate = options.certificate ?? new TextEncoder().encode(`fake-certificate:${this.engine.engineId}`);
    this.echoPrompts = options.echoPrompts ?? true;
    this.clock = options.clock ?? Date.now;
    this.state.sessions = [...(options.sessions ?? [])];
    this.state.projects = [...(options.projects ?? [])];

    const M = RpcMethods;
    this.handle(M.EnginePing, () => ({ ts: this.clock() }));
    this.handle(M.EngineInfo, () => ({ engine: this.engine, capabilities: this.capabilities }));
    this.handle(M.SessionList, () => ({ sessions: this.state.sessions }));
    this.handle(M.ProjectList, () => {
      const { projects, nextColor } = this.state;
      return { projects, ...(nextColor === undefined ? {} : { nextColor }) };
    });
    this.handle(M.ChatWatch, (params, ctx) => {
      ctx.connection.watch = params;
      return {};
    });
    this.handle(M.ChatHistory, (params) => this.history(params));
    this.handle(M.SessionSend, (params) => ({ itemId: this.itemFor(params) }));
    this.handle(M.SessionQueue, (params) => ({ entries: this.state.queues.get(params.sessionId) ?? [] }));
    this.handle(M.AlertList, () => ({ alerts: this.state.alerts }));
    this.handle(M.WaitingList, () => ({ alerts: this.state.waiting }));
    this.handle(M.AlertSettings, () => ({ settings: this.state.alertSettings }));
    this.handle(M.AlertUpdateSettings, (params) => {
      const at = params.at ?? this.clock();
      let settings = this.state.alertSettings;
      if (params.needsYou !== undefined && at >= (settings.needsYouAt ?? -1)) settings = { ...settings, needsYou: params.needsYou, needsYouAt: at };
      if (params.planFinished !== undefined && at >= (settings.planFinishedAt ?? -1)) settings = { ...settings, planFinished: params.planFinished, planFinishedAt: at };
      if (params.koeMessage !== undefined && at >= (settings.koeMessageAt ?? -1)) settings = { ...settings, koeMessage: params.koeMessage, koeMessageAt: at };
      if (params.turnEnded !== undefined && at >= (settings.turnEndedAt ?? -1)) settings = { ...settings, turnEnded: params.turnEnded, turnEndedAt: at };
      this.state.alertSettings = settings;
      queueMicrotask(() => this.emit({ type: "alert.settings_changed", settings }));
      return { settings };
    });

    const domainIds = new Set<string>();
    const owners = new Map<string, string>();
    for (const domain of options.domains ?? []) {
      if (domainIds.has(domain.id)) throw new Error(`FakeEngine: domain "${domain.id}" is registered twice`);
      domainIds.add(domain.id);
      for (const [method, handler] of Object.entries(domain.methods)) {
        const owner = owners.get(method);
        if (owner !== undefined) {
          throw new Error(`FakeEngine: method "${method}" is served by two domains: "${owner}" and "${domain.id}"`);
        }
        owners.set(method, domain.id);
        this.handlers.set(method, handler);
      }
    }
    for (const domain of options.domains ?? []) domain.start?.(this);
  }

  static defaultEngineInfo(name = "fake-engine", engineId: string = crypto.randomUUID()): EngineInfo {
    return { engineId, engineName: name, kind: "linux", os: "linux", arch: "amd64", engineVersion: "0.4.0-fake" };
  }

  /** The engine's current `seq` (0 before any event). */
  get lastSeq(): number {
    return this.seq;
  }

  /** The connections that are open, oldest first. */
  get openConnections(): FakeConnection[] {
    return this.connections.filter((c) => c.isOpen);
  }

  /** The newest open connection; throws when there is none. */
  get connection(): FakeConnection {
    const last = this.openConnections.at(-1);
    if (last === undefined) throw new Error("FakeEngine: no open connection");
    return last;
  }

  // --- Behaviour ----------------------------------------------------------------------------------------

  /** Answers `method` with `handler`, typed (replacing the handler it had, if any). */
  handle<P, R>(method: RpcMethod<P, R>, handler: Parameters<typeof fakeMethod<P, R>>[1]): void {
    this.onRpc(method.name, fakeMethod(method, handler));
  }

  /** Answers `method` with `handler` (replacing the handler it had, if any). */
  onRpc(method: string, handler: FakeMethodHandler): void {
    this.handlers.set(method, handler);
  }

  /** Never answers `method`: its calls time out on the client. */
  holdAnswers(method: string): void {
    this.onRpc(method, () => NO_ANSWER);
  }

  /** Hears every other message a welcomed client sends (`terminal.in`…). */
  onMessage(listener: (connection: FakeConnection, message: Message) => void): void {
    this.messageListeners.push(listener);
  }

  /** Opens a pairing window: a one-time token. Any previous window is replaced. */
  openPairing(token: string = crypto.randomUUID().replaceAll("-", "")): PairingWindow {
    this.window = { token };
    this.failedAttempts = 0;
    return this.window;
  }

  closePairing(): void {
    this.window = null;
  }

  /** The pairing window, if one is open. */
  get pairingWindow(): PairingWindow | null {
    return this.window;
  }

  // --- State --------------------------------------------------------------------------------------------

  /** Adds or replaces a session and tells it (`session.upsert`); its `seq`. */
  upsertSession(session: Session): number {
    this.state.sessions = [...this.state.sessions.filter((s) => s.id !== session.id), session];
    return this.emit({ type: "session.upsert", session });
  }

  /** Publishes `alert`, new or changed, as in force (`alert.upsert`); its `seq`. */
  publishAlert(alert: Alert): number {
    const known = this.state.alerts.some((each) => each.id === alert.id);
    this.state.alerts = known ? this.state.alerts.map((each) => (each.id === alert.id ? alert : each)) : [alert, ...this.state.alerts];
    return this.emit({ type: "alert.upsert", alert });
  }

  /** Withdraws alert `alertId` (`alert.removed`); its `seq`. */
  withdrawAlert(alertId: string): number {
    this.state.alerts = this.state.alerts.filter((each) => each.id !== alertId);
    return this.emit({ type: "alert.removed", alertId });
  }

  /** Replaces «Lo que te espera» and tells it whole (`waiting.changed`); its `seq`. */
  setWaiting(alerts: readonly Alert[]): number {
    this.state.waiting = [...alerts];
    return this.emit({ type: "waiting.changed", alerts: this.state.waiting });
  }

  /** Removes a session and tells it (`session.removed`); its `seq`. */
  removeSession(sessionId: string): number {
    this.state.sessions = this.state.sessions.filter((s) => s.id !== sessionId);
    this.state.chat.delete(sessionId);
    this.state.queues.delete(sessionId);
    return this.emit({ type: "session.removed", sessionId });
  }

  /**
   * Replaces the messages waiting for `sessionId` and tells it as the engine does: `session.queue_changed` with
   * the whole queue, then, for a session it has, a
   * `session.upsert` with the next `rev` and `queued_messages` (left out at 0); the queue's `seq`.
   */
  setQueue(sessionId: string, entries: readonly QueueEntry[]): number {
    this.state.queues.set(sessionId, [...entries]);
    const seq = this.emit({ type: "session.queue_changed", sessionId, entries: [...entries] });
    const session = this.state.session(sessionId);
    if (session !== undefined) {
      const { queuedMessages: _, ...rest } = session;
      this.upsertSession(entries.length > 0 ? { ...rest, rev: session.rev + 1, queuedMessages: entries.length } : { ...rest, rev: session.rev + 1 });
    }
    return seq;
  }

  /** Delivers the first message waiting for `sessionId` ({@link setQueue} with the rest); the queue's `seq`. */
  deliverQueued(sessionId: string): number {
    return this.setQueue(sessionId, (this.state.queues.get(sessionId) ?? []).slice(1));
  }

  /** Adds or replaces a project and tells it (`project.upsert`); its `seq`. */
  upsertProject(project: Project): number {
    this.state.projects = [...this.state.projects.filter((p) => p.id !== project.id), project];
    return this.emit({ type: "project.upsert", project });
  }

  /** Removes a project and tells it (`project.removed`); its `seq`. */
  removeProject(projectId: string): number {
    this.state.projects = this.state.projects.filter((p) => p.id !== projectId);
    return this.emit({ type: "project.removed", projectId });
  }

  /** Adds or replaces a chat item (by id, in its session) and tells it (`chat.upsert`); its `seq`. */
  upsertChat(item: ChatItem): number {
    const items = this.state.chat.get(item.sessionId) ?? [];
    const at = items.findIndex((i) => i.id === item.id);
    if (at >= 0) items[at] = item;
    else items.push(item);
    this.state.chat.set(item.sessionId, items);
    return this.emit({ type: "chat.upsert", item });
  }

  // --- Events -------------------------------------------------------------------------------------------

  /** Sends an event, with the next `seq`, to every welcomed connection that receives it; its `seq`. */
  emit(message: Message): number {
    this.seq++;
    const frame = frameOf(message, this.seq);
    this.buffer.push(frame);
    while (this.buffer.length > this.eventBufferSize) this.buffer.shift();
    for (const connection of this.live()) if (connection.receives(message)) connection.send(frame);
    return this.seq;
  }

  /** Sends a stream frame (no `seq`, never replayed) to every welcomed connection. */
  stream(message: Message): void {
    const frame = frameOf(message);
    for (const connection of this.live()) connection.send(frame);
  }

  private live(): FakeConnection[] {
    return this.connections.filter((c) => c.isOpen && c.welcomed && c.authenticated);
  }

  // --- Connections --------------------------------------------------------------------------------------

  accept(socket: EngineSocket): void | CloseReason {
    if (!this.reachable) return { kind: "unreachable", message: `${this.engine.engineName} is stopped` };
    const connection = new FakeConnection(this, `c${++this.connectionIds}`, socket);
    this.connections.push(connection);
    socket.onFrame = (bytes) => this.receive(connection, bytes);
    socket.onClosed = () => connection.ended();
    connection.send(
      frameOf(
        defined<Extract<Message, { type: "auth_status" }>>({
          type: "auth_status",
          authenticated: this.paired,
          reason: this.paired ? undefined : "pairing_required",
          protocolVersion: PROTOCOL_VERSION,
          minProtocolVersion: MIN_PROTOCOL_VERSION,
          appVersion: this.engine.engineVersion,
          // The machine's name, not the engine's, as a real engine.
          hostname: `${this.engine.engineName}-machine.local`,
          engine: this.engine,
        }),
      ),
    );
  }

  /**
   * `connection`'s device as this engine names it where terminals are open (`welcome.terminal_device`): the same on
   * every connection of the device its `hello` describes. None before it is trusted.
   */
  terminalDeviceOf(connection: FakeConnection): string | undefined {
    const client = connection.hello?.client;
    if (!this.paired || client === undefined) return undefined;
    return `device:${client.kind}:${client.deviceName}`;
  }

  /** Ends every open connection with `close {code, message}`. */
  closeConnections(code: CloseCode, message: string = code): void {
    for (const connection of this.openConnections) connection.close(code, message);
  }

  /** Drops every open connection without a word (an engine that vanished, a network that went away). */
  dropConnections(): void {
    for (const connection of this.openConnections) connection.drop();
  }

  /** Stops the engine: its connections drop and new ones do not open, until {@link start}. Its state stays. */
  stop(): void {
    this.reachable = false;
    this.dropConnections();
  }

  /** Listens again after {@link stop}: the same run (same `boot_id`, `seq` and events kept). */
  start(): void {
    this.reachable = true;
  }

  /**
   * Another run of the engine: its connections drop, `seq` starts again from 0 with no events kept, and
   * the `boot_id` is a new one. Its state (sessions, projects, chat) stays, as an engine's does on disk.
   */
  restart(bootId: string = crypto.randomUUID()): void {
    this.dropConnections();
    this.run++;
    this.seq = 0;
    this.buffer.length = 0;
    if (this.bootId !== undefined) this.bootId = bootId;
    this.reachable = true;
  }

  /**
   * Calls the client of `connection` (device RPC) and waits for its `rpc_result`; null when none comes in
   * `timeoutMs`, or when the connection ends first.
   */
  callClient(connection: FakeConnection, method: string, params?: RpcFields, timeoutMs = 5_000): Promise<RpcResult | null> {
    const id = `e${++this.callIds}`;
    return new Promise((resolve) => {
      const done = (result: RpcResult | null): void => {
        clearTimeout(timer);
        connection.pendingCalls.delete(id);
        resolve(result);
      };
      const timer = setTimeout(() => done(null), timeoutMs);
      connection.pendingCalls.set(id, done);
      connection.send(frameOf(defined<Rpc>({ type: "rpc", id, method, params })));
    });
  }

  /** {@link callClient} with the params of `method` typed. */
  callClientMethod<P>(connection: FakeConnection, method: RpcMethod<P, unknown>, params: P, timeoutMs?: number): Promise<RpcResult | null> {
    return this.callClient(connection, method.name, paramsFields(method, params), timeoutMs);
  }

  private receive(connection: FakeConnection, bytes: Uint8Array): void {
    const decoded = decodeFrame(bytes);
    if (!decoded.ok) {
      connection.unreadable.push(bytes);
      return;
    }
    const frame = decoded.frame;
    connection.received.push(frame);
    const message = frame.message;
    switch (message.type) {
      case "hello":
        return this.onHello(connection, message);
      case "rpc":
        return void this.onCall(connection, message);
      case "rpc_result":
        return connection.pendingCalls.get(message.id)?.(message);
      case "resync":
        return this.onResync(connection, message);
      default:
        if (connection.authenticated) for (const listener of this.messageListeners) listener(connection, message);
    }
  }

  private onHello(connection: FakeConnection, hello: Hello): void {
    connection.hello = hello;
    connection.watch = hello.watch ?? null;
    if (this.closeOnHello !== null) return connection.close(this.closeOnHello.code, this.closeOnHello.message);
    if (hello.protocolVersion < MIN_PROTOCOL_VERSION) {
      return connection.close("protocol_incompatible", `this engine speaks protocol ${PROTOCOL_VERSION} (client: ${hello.protocolVersion})`);
    }
    connection.welcomeSeq = this.seq;
    connection.welcomeAuthenticated = this.paired;
    connection.send(
      frameOf(
        defined<Extract<Message, { type: "welcome" }>>({
          type: "welcome",
          protocolVersion: PROTOCOL_VERSION,
          authenticated: this.paired,
          engine: this.engine,
          clientId: connection.clientId,
          deviceId: this.paired ? `d-${connection.clientId}` : undefined,
          terminalDevice: this.terminalDeviceOf(connection),
          capabilities: this.capabilities,
          maxFrameBytes: MAX_FRAME_BYTES,
          lastSeq: this.seq,
          bootId: this.bootId,
        }),
      ),
    );
    connection.welcomed = true;
  }

  private async onCall(connection: FakeConnection, rpc: Rpc): Promise<void> {
    this.calls.push({ connection, rpc });
    const asOfSeq = this.seq;
    let answer: unknown;
    try {
      answer = await this.answer(connection, rpc);
    } catch (e) {
      answer = e instanceof FakeRpcError ? e : new FakeRpcError("internal", e instanceof Error ? e.message : String(e));
    }
    if (answer === NO_ANSWER || !connection.isOpen) return;
    if (answer instanceof FakeRpcError) {
      const error = defined<NonNullable<RpcResult["error"]>>({
        code: answer.code,
        message: answer.message,
        detail: answer.detail,
        retryAfterMs: answer.retryAfterMs,
      });
      return connection.send(frameOf({ type: "rpc_result", id: rpc.id, error }));
    }
    const result = asFields(answer);
    if (result === null) {
      const error = { code: "internal", message: `the fake's handler of ${rpc.method} returned neither a map nor an error` } as const;
      return connection.send(frameOf({ type: "rpc_result", id: rpc.id, error }));
    }
    connection.send(frameOf({ type: "rpc_result", id: rpc.id, asOfSeq, result }));
  }

  private answer(connection: FakeConnection, rpc: Rpc): unknown {
    const params = rpc.params ?? new Map();
    if (rpc.method === RpcMethods.PairingClaim.name) return this.claim(connection, readParams(RpcMethods.PairingClaim, params));
    if (!connection.authenticated) return new FakeRpcError("unauthorized", "pair first");
    const handler = this.handlers.get(rpc.method);
    if (handler === undefined) return new FakeRpcError("unknown_method", `unknown method ${rpc.method}`);
    return handler(params, {
      engine: this,
      connection,
      state: this.state,
      emit: (message) => this.emit(message),
      stream: (message) => this.stream(message),
    });
  }

  /** Replays the events this connection missed: those after the client's `last_seq` up to its `welcome`. */
  private onResync(connection: FakeConnection, resync: Resync): void {
    connection.watch = resync.watch ?? connection.watch;
    const oldest = this.buffer[0]?.seq ?? this.seq + 1;
    const missed = resync.lastSeq < connection.welcomeSeq;
    const otherRun = resync.bootId !== undefined && this.bootId !== undefined && resync.bootId !== this.bootId;
    let done: ResyncComplete;
    if (otherRun || resync.lastSeq > this.seq || (missed && resync.lastSeq + 1 < oldest)) {
      done = { type: "resync_complete", lastSeq: this.seq, replayed: 0, gap: true };
    } else {
      const replay = this.buffer.filter((f) => f.seq! > resync.lastSeq && f.seq! <= connection.welcomeSeq);
      for (const frame of replay) if (connection.receives(frame.message)) connection.send(frame);
      done = { type: "resync_complete", lastSeq: this.seq, replayed: replay.length, gap: false };
    }
    connection.resync = done;
    connection.send(frameOf(done));
  }

  // --- Pairing ------------------------------------------------------------------------------------------

  /** `pairing.claim`, by token: trusts this engine's clients from now on and closes the window. */
  private claim(connection: FakeConnection, params: { token: string; deviceName: string }): unknown {
    if (this.window === null) return new FakeRpcError("pairing_closed", "no pairing window open");
    if (this.failedAttempts >= this.maxPairingAttempts) {
      return new FakeRpcError("rate_limited", "too many attempts", { retryAfterMs: 30_000 });
    }
    if (params.token !== this.window.token) {
      this.failedAttempts++;
      return new FakeRpcError("invalid_credentials", "invalid token");
    }
    this.window = null;
    this.paired = true;
    connection.pairedAs = params.deviceName;
    return resultFields(RpcMethods.PairingClaim, {
      deviceId: crypto.randomUUID(),
      engineCertificate: this.certificate,
      engine: this.engine,
    });
  }

  // --- The engine's own methods -------------------------------------------------------------------------

  private itemFor(params: SessionSendParams): string {
    this.sessionSends.push(params);
    const known = this.sentItems.get(params.messageId);
    if (known !== undefined) return known;
    // As the engine: the chat item of a prompt has its `message_id`.
    this.sentItems.set(params.messageId, params.messageId);
    if (this.echoPrompts) {
      this.upsertChat({
        id: params.messageId,
        sessionId: params.sessionId,
        rev: 1,
        ts: this.clock(),
        kind: "user",
        user: { text: params.text, voice: params.voice !== undefined, delivery: "received" },
      });
    }
    return params.messageId;
  }

  private defaultHistory(params: ChatHistoryParams): ChatHistoryResult {
    const fromThisRun = (cursor: string | undefined): boolean => cursor !== undefined && (this.cursorRuns.get(cursor) ?? this.run) === this.run;
    const result = this.historyPage({
      sessionId: params.sessionId,
      ...(params.limit === undefined ? {} : { limit: params.limit }),
      ...(fromThisRun(params.before) ? { before: params.before } : {}),
      ...(fromThisRun(params.after) ? { after: params.after } : {}),
    });
    if (result.cursor !== undefined) this.cursorRuns.set(result.cursor, this.run);
    return result;
  }

  private historyPage(params: ChatHistoryParams): ChatHistoryResult {
    const all = this.state.chat.get(params.sessionId) ?? [];
    const limit = Math.min(Math.max(params.limit ?? 50, 1), 200);
    const indexOf = (cursor: string): number => {
      const at = all.findIndex((item) => item.id === cursor);
      if (at < 0) throw new FakeRpcError("invalid_params", `unknown cursor ${cursor}`);
      return at;
    };
    if (params.after !== undefined) {
      const rest = all.slice(indexOf(params.after) + 1);
      const items = rest.slice(0, limit);
      return defined<ChatHistoryResult>({ items, hasMore: rest.length > items.length, cursor: items.at(-1)?.id });
    }
    const older = params.before === undefined ? all : all.slice(0, indexOf(params.before));
    const items = older.slice(-limit);
    return defined<ChatHistoryResult>({ items, hasMore: older.length > items.length, cursor: items[0]?.id });
  }
}

/** One client connection, as the fake engine sees it. */
export class FakeConnection {
  /** The client's `hello`, once it came. */
  hello: Hello | null = null;
  welcomed = false;
  isOpen = true;

  /** What this connection watches: the `watch` of its hello or resync, then its last `chat.watch`. */
  watch: ChatWatchParams | null = null;

  /** The `resync` this connection asked for, and what it got. */
  resync: ResyncComplete | null = null;

  /** The device name of the `pairing.claim` that succeeded on this connection. */
  pairedAs: string | null = null;

  /** Every frame the client sent, in order. */
  readonly received: Frame[] = [];

  /** What the client sent that is not a frame. */
  readonly unreadable: Uint8Array[] = [];

  /** Every frame sent to the client, in order. */
  readonly sent: Frame[] = [];

  /** @internal */
  readonly pendingCalls = new Map<string, (result: RpcResult | null) => void>();
  /** @internal */
  welcomeSeq = 0;
  /** @internal */
  welcomeAuthenticated = false;

  private readonly owner: FakeEngine;
  /** The engine's id for it (`welcome.client_id`). */
  readonly clientId: string;
  readonly socket: EngineSocket;

  constructor(owner: FakeEngine, clientId: string, socket: EngineSocket) {
    this.owner = owner;
    this.clientId = clientId;
    this.socket = socket;
  }

  /** Whether the connection was welcomed as a trusted client. */
  get authenticated(): boolean {
    return this.welcomeAuthenticated;
  }

  /** The headers of its WebSocket upgrade (lower-case names). */
  get headers(): Readonly<Record<string, string>> {
    return this.socket.headers;
  }

  /** The types of the frames the client sent, in order (`rpc:<method>` for calls). */
  get receivedTypes(): string[] {
    return this.received.map((f) => (f.message.type === "rpc" ? `rpc:${f.message.method}` : frameType(f)));
  }

  /** Whether the client announced `capability` in its `hello`. */
  announced(capability: Capability): boolean {
    return this.hello?.capabilities?.includes(capability) ?? false;
  }

  /** Whether this connection gets `message`: a `chat.upsert` only for a session it watches. */
  receives(message: Message): boolean {
    // A capability's events only go to the clients that announced it (protocol/schema/koewire/README.md `x-capability`).
    const capability = messageInfo(messageType(message))?.capability;
    if (capability !== undefined && !this.announced(capability)) return false;
    return message.type !== "chat.upsert" || watchCovers(this.watch, message.item.sessionId);
  }

  /** Sends a frame to this connection only. */
  send(frame: Frame): void {
    if (!this.isOpen) return;
    this.sent.push(frame);
    this.socket.send(encodeFrame(frame));
  }

  /** Sends a stream frame (no `seq`) to this connection only: a terminal's output to its subscribers. */
  stream(message: Message): void {
    this.send(frameOf(message));
  }

  /** Sends `close {code, message}` and closes the WebSocket. */
  close(code: CloseCode, message: string = code): void {
    if (!this.isOpen) return;
    this.send(frameOf({ type: "close", code, message }));
    this.ended();
    this.socket.close(1000, code);
  }

  /** Drops the connection without a close. */
  drop(): void {
    if (!this.isOpen) return;
    this.ended();
    this.socket.drop(`dropped by ${this.owner.engine.engineName}`);
  }

  /** @internal The connection ended, whoever ended it. */
  ended(): void {
    if (!this.isOpen) return;
    this.isOpen = false;
    for (const done of [...this.pendingCalls.values()]) done(null);
  }
}

/** Whether a `chat.watch` covers a session: none without a watch. */
export function watchCovers(watch: ChatWatchParams | null | undefined, sessionId: string): boolean {
  if (watch == null) return false;
  if (watch.all === true) return true;
  return (watch.sessionIds ?? []).some((id) => id.toLowerCase() === sessionId.toLowerCase());
}

function asFields(answer: unknown): RpcFields | null {
  if (answer === undefined) return new Map();
  if (answer instanceof Map) return answer as RpcFields;
  if (typeof answer === "object" && answer !== null && (answer as { kind?: unknown }).kind === "obj") {
    const value = (answer as { value?: unknown }).value;
    if (value instanceof Map) return value as RpcFields;
  }
  return null;
}
