import {
  type Answer,
  CallError,
  type ConnectionLogger,
  Emitter,
  type HostState,
  NO_LOGGER,
  type ProtocolSession,
  type ReadonlyState,
  type SessionContinuity,
  type SessionEvent,
  StateValue,
  ask,
  call,
  watchChats,
} from "@koe/koewire-client";
import { type ChatWatchParams, type RpcMethod, RpcMethods, type SessionSendParams, type SessionSendResult } from "@koecode/koewire";
import { type ConnectionSnapshot, type EnginePath, type StartupFailure, projectConnection } from "./ConnectionPresentation";
import { ConnectionSettings } from "./ConnectionSettings";
import { WholeChats } from "./chat/WholeChats";
import { type DesktopOs, connectionRole, hostOs } from "./ConnectionRole";
import { EngineState } from "./EngineState";
import type { HeldEntry, HeldListKind } from "./HeldList";

/**
 * What an {@link EngineStore} follows of one engine: its connection state, its open protocol session, and
 * what survives its reconnections (Android's `EngineLink`). A `HostConnection` is one as it is; the tests
 * use a fake.
 */
export interface EngineLink {
  readonly engineId: string;

  /** The connection state, as the screens show it. */
  readonly state: ReadonlyState<HostState>;
  forwardPeer?(): Promise<"direct" | "relay" | null>;
  directNetwork?(): Promise<string | null>;

  /** The open protocol session, null while not connected. */
  readonly session: ReadonlyState<ProtocolSession | null>;

  /** Every session opened, in order and none skipped, starting with the last one (`HostConnection.onOpened`). */
  onOpened(listener: (session: ProtocolSession) => void): () => void;

  /** The engine's memory across reconnections (`chat.watch`, the outbox of prompts). */
  readonly continuity: SessionContinuity;
}

/** How an engine's connection reads in the session list. */
export type EngineStatus =
  /** Connecting for the first time since the app started. */
  | "connecting"
  /** Open. */
  | "connected"
  /** It was connected and is connecting again. */
  | "reconnecting"
  /** The last attempt failed; it retries by itself. */
  | "unreachable"
  /** The engine cannot be spoken to (protocol, version): no retry until the user asks. */
  | "incompatible"
  /** Not connecting (stopped by the app, or the engine unpaired this computer). */
  | "disconnected";

/**
 * How a connection state reads (`connectedBefore`: whether it was open earlier in this run, which tells reconnecting
 * from connecting). The one mapping from a `HostState` to the words the sidebar and Settings › Engines say; no state
 * yet reads as disconnected.
 */
export function engineStatusOf(state: HostState | undefined, connectedBefore = false): EngineStatus {
  switch (state?.kind) {
    case undefined:
      return "disconnected";
    case "connected":
      return "connected";
    case "connecting":
      return connectedBefore ? "reconnecting" : "connecting";
    case "unreachable":
      return "unreachable";
    case "incompatible":
      return "incompatible";
    case "disconnected":
      return "disconnected";
  }
}

export interface EngineStoreOptions {
  readonly logger?: ConnectionLogger;
  /** At most this many `chat.history {after}` pages per chat when filling a gap. */
  readonly maxGapPages?: number;
  /** The system the app runs on, for the role of the engine's connection (`connectionRole`); `hostOs()` unless said. */
  readonly os?: DesktopOs;
}

/**
 * The state of one engine (Android's `EngineStore`): follows its {@link link} and keeps
 * {@link state} up to date with KoeWire only.
 *
 * Each protocol session that opens:
 * - sets the connection's role, the kind of computer the engine runs on, the engine's capabilities
 *   and who this device is where terminals are open (`EngineState.withTerminalDevice`, which lets
 *   go the Chat or Terminal the engine had not confirmed on the connection before);
 * - loads `session.list` and `project.list` before reading its events, which wait in the session
 *   meanwhile (the lists replace what is held, so an event read before them would be lost; an event at
 *   or below a list's `seq` is then ignored by the reducers);
 * - reduces every event; a `session.patch` that skipped a `rev` (or named an unknown session) loads
 *   `session.list` again before the next event;
 * - after a resync with a gap, loads both lists again and fills each loaded chat with
 *   `chat.history {after}` from its forward cursor;
 * - with both lists, loads again the lists a screen loaded ({@link load}): `EngineState.heldLists`;
 * - runs what the features asked to do on every session before its events ({@link beforeEvents});
 * - sends the last `chat.watch` when its hello did not say it, and fills what the chats it covers
 *   missed while they were not watched ({@link watchChats}).
 *
 * Loading and reducing take turns in one queue of promises (Android's mutex): no event is applied while a
 * list is in flight. An engine that drops keeps its sessions here: the screens show them with its
 * {@link status}.
 */
export class EngineStore {
  readonly settings = new ConnectionSettings(this);
  readonly link: EngineLink;
  readonly engineId: string;

  /**
   * Every event, stream frame and resync of the open session, once applied to {@link state} and in the
   * same order: for what is not state (`git.changed`, a terminal's output, a notification's rule). Live
   * only: a late listener misses what came before.
   */
  readonly events = new Emitter<SessionEvent>();

  private readonly logger: ConnectionLogger;
  maxFrameBytes = 1048576;
  private readonly maxGapPages: number;
  private readonly os: DesktopOs;
  private readonly mutableState: StateValue<EngineState>;
  private readonly mutableStatus: StateValue<EngineStatus>;

  /** The queue of promises: whatever loads or reduces runs after what was asked before it. */
  private tail: Promise<void> = Promise.resolve();
  /** A list could not be loaded: it is asked again with the next event or {@link reload}. */
  private reloadPending = false;
  /** The sessions opened and not yet served, in order. */
  private readonly opened: ProtocolSession[] = [];
  private serving: ProtocolSession | null = null;
  /** The engine run (`boot_id`) of the session served last, and whether it is another one than the one before. */
  private run: { readonly bootId: string | undefined; readonly restarted: boolean } | null = null;
  private draining = false;
  private closed = false;
  /** Ends the wait for the served session's next event ({@link close}). */
  private stopWaiting: (() => void) | null = null;
  private readonly mutableSnapshot: StateValue<ConnectionSnapshot>;
  private readonly sessionHooks = new Set<(session: ProtocolSession) => Promise<void> | void>();
  private readonly stops: (() => void)[] = [];
  /** Which loaded chats are whole, and the watches asked for ({@link watchChats}). */
  private readonly wholeChats = new WholeChats();

  constructor(link: EngineLink, options: EngineStoreOptions = {}, previous?: ConnectionSnapshot) {
    this.link = link;
    this.engineId = link.engineId;
    this.logger = options.logger ?? NO_LOGGER;
    this.maxGapPages = options.maxGapPages ?? 20;
    this.os = options.os ?? hostOs();
    this.mutableState = new StateValue(new EngineState(this.engineId));
    this.mutableStatus = new StateValue(engineStatusOf(link.state.value, previous?.history !== undefined));
    this.mutableSnapshot = new StateValue(projectConnection(previous, link.state.value, Date.now()));
    this.stops.push(
      this.mutableState.subscribe(state => {
        if (this.serving && state.sessionsCurrent) link.continuity.outbox.sessions.set({ connection: this.serving, rows: state.sessions });
      }),
      link.state.subscribe((state) => {
        if (this.closed || link.state.value !== state) return;
        const snapshot = projectConnection(this.mutableSnapshot.value, state, Date.now());
        this.mutableSnapshot.set(snapshot);
        if (this.closed || link.state.value !== state) return;
        this.mutableStatus.set(engineStatusOf(state, snapshot.history !== undefined));
        this.observePath();
        if (state.kind !== "connected") this.update((held) => held.disconnected());
      }),
      // Every session opened, in turn: one that closes is served until its events run out, and one that
      // came and went while another was being served still gets its turn. The continuity counts every
      // event received (the next session resyncs after them), so any event left unapplied would be lost.
      link.onOpened((session) => {
        this.opened.push(session);
        void this.drain();
      }),
    );
    this.observePath();
  }

  private pathTimer: ReturnType<typeof setInterval> | undefined;
  private sample = 0;

  private observePath(): void {
    clearInterval(this.pathTimer);
    const source = this.connection.value;
    if (source.kind !== "connected") return;
    if (!(source.transport === "tcp" && this.link.directNetwork || source.transport === "forward" && this.link.forwardPeer)) return;
    void this.refreshPath();
    this.pathTimer = setInterval(() => void this.refreshPath(), 15000);
  }

  /** Only the selected channel or its own bridge lease can supply evidence. */
  async refreshPath(): Promise<void> {
    const source = this.connection.value;
    if (this.closed || source.kind !== "connected") return;
    const sample = ++this.sample;
    if (source.transport === "forward" && this.link.forwardPeer) {
      const peer = await this.link.forwardPeer().catch(() => null);
      const old = this.snapshot.value.history?.path;
      if (sample !== this.sample || (old?.transport === "forward" && old.peer === (peer ?? undefined))) return;
      this.recordPath(source, peer ? { transport: "forward", peer } : { transport: "forward" });
      return;
    }
    if (source.transport !== "tcp" || !this.link.directNetwork) return;
    const name = await this.link.directNetwork().catch(() => null);
    if (sample !== this.sample) return;
    const network = name === "lan" ? name : name === "Tailscale" || name === "ZeroTier" ? { vpn: name } : undefined;
    const old = this.snapshot.value.history?.path;
    if (old?.transport === "tcp" && (old.network === network ||
        (typeof old.network === "object" && typeof network === "object" && old.network.vpn === network.vpn))) return;
    this.recordPath(source, network ? { transport: "tcp", network } : { transport: "tcp" });
  }

  /** The engine's state; every change is a new value. */
  get state(): ReadonlyState<EngineState> {
    return this.mutableState;
  }

  /** Subscribe here for ordered changes. Only a change of presentation identity merits an announcement. */
  get snapshot(): ReadonlyState<ConnectionSnapshot> {
    return this.mutableSnapshot;
  }

  startupFailed(error: StartupFailure): void {
    if (!this.closed) this.mutableSnapshot.set(projectConnection(this.mutableSnapshot.value, error, Date.now()));
  }

  /** Evidence belongs to one authenticated connection. Pass the original HostState captured before sampling. */
  recordPath(source: Extract<HostState, { kind: "connected" }>, path: EnginePath): void {
    if (this.closed || this.connection.value !== source || source.transport !== path.transport) return;
    const snapshot = this.mutableSnapshot.value;
    if (snapshot.presentation.state !== "connected") return;
    this.mutableSnapshot.set({ presentation: snapshot.presentation, history: { path } });
  }

  /** Raw lifecycle status for operations. Use snapshot for presentation. */
  get status(): ReadonlyState<EngineStatus> {
    return this.mutableStatus;
  }

  /** The connection state underneath {@link status} (its error, the retry time). */
  get connection(): ReadonlyState<HostState> {
    return this.link.state;
  }

  /** Loads the sessions and the projects again (the user asked to refresh). Nothing while not connected: the next session loads them. */
  reload(): void {
    if (this.serving === null) return;
    void this.locked(async () => {
      const session = this.serving;
      if (session !== null) await this.loadLists(session);
    });
  }

  /**
   * Calls `method` on the open session. Rejects with a `CallError`: `disconnected` when the engine is not
   * connected, `remote` with the engine's error.
   */
  async call<P, R>(method: RpcMethod<P, R>, params: P): Promise<R> {
    return (await this.ask(method, params)).result;
  }

  private async ask<P, R>(method: RpcMethod<P, R>, params: P): Promise<Answer<R>> {
    const session = this.link.session.value;
    if (session === null) throw CallError.disconnected(method.name, null);
    // Registration includes the engine's full ACP startup check, which can take a minute.
    return await ask(session, method, params, method.name === RpcMethods.AgentsAdd.name ? 90_000 : undefined);
  }

  /**
   * Calls `method` like {@link call}, between two events, and applies its result with `apply`: what is
   * loaded this way loses no event and applies none twice, because events wait while it is in flight and
   * those at or below its `as_of_seq` are ignored afterwards. Never call it from {@link beforeEvents} or from a
   * listener of {@link events} and wait for it there: those run inside the queue.
   */
  loadWith<P, R>(method: RpcMethod<P, R>, params: P, apply: (state: EngineState, result: R, asOfSeq: number) => EngineState): Promise<R> {
    return this.locked(async () => {
      const { result, asOfSeq } = await this.ask(method, params);
      this.update((state) => apply(state, result, asOfSeq));
      return result;
    });
  }

  /**
   * Loads the list of `kind` for `key` between two events, as {@link loadWith}, with all its pages: from then on
   * its events keep it in {@link state}.
   */
  load<Key, Params, Result>(kind: HeldListKind<Key, Params, Result>, key: Key): Promise<void> {
    return this.locked(async () => {
      const { results, asOfSeq } = await allPages(kind, key, (params) => this.ask(kind.method, params));
      const [result, ...pages] = results;
      this.update((state) => state.withHeldList(kind, key, result, asOfSeq, pages));
    });
  }

  /** The list of `kind` for `key` is let go: it is no longer kept current nor loaded again. */
  release<Key>(kind: HeldListKind<Key>, key: Key): void {
    this.update((state) => state.withoutHeldList(kind, key));
  }

  /**
   * Sends a prompt through the engine's outbox: over the open session, or queued for the next one while
   * the engine is not connected. Waits for the answer (see `SessionContinuity.sendPrompt`).
   */
  sendPrompt(params: SessionSendParams): Promise<SessionSendResult> {
    return this.link.continuity.sendPrompt(params, this.link.session.value);
  }

  /**
   * `hook` runs on every session that opens, after its lists and before its first event (inside the
   * queue): for what a feature must ask again on each connection (subscribing its terminals again). A
   * failure is logged and the session goes on. The function returned takes it away.
   */
  beforeEvents(hook: (session: ProtocolSession) => Promise<void> | void): () => void {
    this.sessionHooks.add(hook);
    return () => this.sessionHooks.delete(hook);
  }

  /**
   * The protocol session whose events the store applies now: the one {@link events} come from, and the one
   * {@link beforeEvents} hooks receive. Null between two (none open, or the next one not served yet).
   */
  get served(): ProtocolSession | null {
    return this.serving;
  }

  /**
   * Runs `run` between two events of the session served then ({@link served}, null when none), in the
   * store's queue: what it gets from that session is applied before any event read after it (a terminal's
   * buffer before its output). Never call it from {@link beforeEvents} or from a listener of
   * {@link events} and wait for it there: those run inside the queue.
   */
  exclusive<T>(run: (session: ProtocolSession | null) => Promise<T>): Promise<T> {
    return this.locked(() => run(this.serving));
  }

  /** Changes the state (the dispatcher's local changes and loaded pages). */
  update(transform: (state: EngineState) => EngineState): void {
    this.mutableState.set(transform(this.mutableState.value));
  }

  /** Stops following the engine (it left the registry). */
  close(): void {
    if (this.closed) return;
    this.closed = true;
    this.settings.detach();
    clearInterval(this.pathTimer);
    for (const stop of this.stops) stop();
    this.opened.length = 0;
    this.stopWaiting?.();
  }

  // --- One protocol session ----------------------------------------------------------------------

  private locked<T>(run: () => Promise<T>): Promise<T> {
    const result = this.tail.then(run);
    this.tail = result.then(
      () => {},
      () => {},
    );
    return result;
  }

  private async drain(): Promise<void> {
    if (this.draining) return;
    this.draining = true;
    try {
      for (;;) {
        const session = this.opened.shift();
        if (session === undefined || this.closed) return;
        await this.serve(session);
      }
    } finally {
      this.draining = false;
    }
  }

  private async serve(session: ProtocolSession): Promise<void> {
    // The session's handshake is done: the continuity is at the engine's run now.
    this.maxFrameBytes = session.host.maxFrameBytes;
    const bootId = this.link.continuity.position.bootId;
    this.run = { bootId, restarted: this.run !== null && this.run.bootId !== bootId };
    this.update((state) =>
      state
        .withRole(connectionRole(session.host.transport, this.os))
        .withMachine(session.host.engine.machine)
        .withCapabilities(session.host.capabilities)
        .withTerminalDevice(session.host.terminalDevice)
        .copy({ sessionsCurrent: false }),
    );
    this.serving = session;
    this.settings.attach(session);
    try {
      await this.locked(async () => {
        await this.loadLists(session);
        for (const hook of [...this.sessionHooks]) {
          try {
            await hook(session);
          } catch (e) {
            this.logger("state_session_hook_failed", { engine_id: this.engineId, error: String(e) });
          }
        }
        // The session's hello said the watch asked for last; one asked for while it opened is sent here. Then what
        // it covers and missed is filled.
        const watch = this.link.continuity.chatWatch;
        if (watch !== null) {
          const generation = this.wholeChats.current;
          const said = watch === session.watching;
          if (said) this.wholeChats.taken(generation);
          const watched = said || (await this.sendWatch(session, watch, generation));
          // After a restart the gap that follows fills every loaded chat instead (its cursors are of the run before).
          if (watched && this.run?.restarted !== true) await this.catchUp(session, watch, generation);
        }
      });
      for (;;) {
        const event = await this.nextEvent(session);
        if (event === undefined) return;
        try {
          await this.locked(() => this.handle(session, event));
        } catch (e) {
          // A reducer or a listener threw: that event is left out, the ones after it still apply.
          this.logger("state_event_failed", { engine_id: this.engineId, error: String(e) });
        }
      }
    } catch (e) {
      this.logger("state_session_failed", { engine_id: this.engineId, error: String(e) });
    } finally {
      this.serving = null;
    }
  }

  /** The session's next event; undefined when it has no more, or the store closed. */
  private nextEvent(session: ProtocolSession): Promise<SessionEvent | undefined> {
    if (this.closed) return Promise.resolve(undefined);
    return new Promise((resolve, reject) => {
      this.stopWaiting = () => resolve(undefined);
      session.events.next().then((event) => {
        this.stopWaiting = null;
        resolve(event);
      }, reject);
    });
  }

  private async handle(session: ProtocolSession, event: SessionEvent): Promise<void> {
    if (event.kind === "event") {
      this.update((state) => state.reduce(event.frame));
      if (this.reloadPending) await this.loadLists(session);
      else if (this.mutableState.value.needsSessionList) await this.loadSessions(session);
      for (const entry of this.mutableState.value.staleLists) {
        this.update((state) => state.withReloading(entry));
        await this.loadHeld(session, entry);
      }
    } else if (event.kind === "resynced" && event.gap) {
      this.logger("state_gap", { engine_id: this.engineId, last_seq: event.lastSeq });
      await this.loadLists(session);
      const generation = this.wholeChats.current;
      const filled = await this.fillChats(session, this.run?.restarted === true);
      // Every loaded chat got what it missed: the ones the current watch covers are whole.
      const watch = this.link.continuity.chatWatch;
      if (filled && watch !== null) this.wholeChats.filled(watch, generation);
    }
    this.events.emit(event);
  }

  /**
   * `session.list` and `project.list`, then the lists held; a failure leaves {@link reloadPending} for the next
   * event.
   */
  private async loadLists(session: ProtocolSession): Promise<void> {
    const sessions = await this.loadSessions(session);
    const projects = await this.loadProjects(session);
    const held = await this.loadHeldLists(session);
    this.reloadPending = !(sessions && projects && held);
  }

  /** Every list a screen loaded, of any kind, again. */
  private async loadHeldLists(session: ProtocolSession): Promise<boolean> {
    let all = true;
    for (const entry of this.mutableState.value.heldLists) {
      if (!(await this.loadHeld(session, entry))) all = false;
    }
    return all;
  }

  /**
   * `entry` again. The engine refusing it (its project or session removed: `not_found`) is not retried
   * on the next event, only on the next reload: it would refuse it again, and every event would wait for it.
   */
  private loadHeld(session: ProtocolSession, entry: HeldEntry): Promise<boolean> {
    const { kind, key } = entry;
    return this.loading(kind.method.name, async () => {
      let loaded: Pages<unknown>;
      try {
        loaded = await allPages(kind, key, (params) => ask(session, kind.method, params));
      } catch (e) {
        if (!(e instanceof CallError) || e.kind !== "remote") throw e;
        this.logger("state_list_refused", { engine_id: this.engineId, method: kind.method.name, code: e.code });
        return;
      }
      try {
        const [result, ...pages] = loaded.results;
        this.update((state) => state.withHeldList(kind, key, result, loaded.asOfSeq, pages));
      } catch (e) {
        // The kind could not read its own result: its list stays as it was, and nothing waits for it.
        this.logger("state_list_unreadable", { engine_id: this.engineId, method: kind.method.name, error: String(e) });
      }
    });
  }

  private loadSessions(session: ProtocolSession): Promise<boolean> {
    return this.loading(RpcMethods.SessionList.name, async () => {
      const { result, asOfSeq } = await ask(session, RpcMethods.SessionList, {});
      this.update((state) => state.withSessionList(result, asOfSeq));
    });
  }

  private loadProjects(session: ProtocolSession): Promise<boolean> {
    return this.loading(RpcMethods.ProjectList.name, async () => {
      const { result, asOfSeq } = await ask(session, RpcMethods.ProjectList, {});
      this.update((state) => state.withProjectList(result, asOfSeq));
    });
  }

  /**
   * Each chat loaded before the gap (of `sessionIds`, all when undefined) gets what it missed:
   * `chat.history {after}` from its forward cursor, page after page while `has_more` (its newest page when it
   * has no cursor yet). True when every one was filled.
   *
   * After the engine `restarted` (another `boot_id`), a cursor of the run before reads, by the engine's
   * contract, as a first load: its answer is the newest page, and the chat of earlier runs comes from the
   * agent's own record, with ids and revs other than the ones held. So that page replaces the chat instead
   * of merging into it (keeping the local prompts); otherwise the old copies would stay next to the new ones.
   * (A difference with Android's `EngineStore`, found with two real engines.)
   */
  private async fillChats(session: ProtocolSession, restarted: boolean, sessionIds?: ReadonlySet<string>): Promise<boolean> {
    const loaded = [...this.mutableState.value.chats].filter(([id, chat]) => chat.loaded && (sessionIds === undefined || sessionIds.has(id)));
    let filled = true;
    for (const [sessionId, chat] of loaded) {
      const done = await this.loading(RpcMethods.ChatHistory.name, async () => {
        if (restarted) {
          const cursor = chat.forwardCursor;
          const result = await call(session, RpcMethods.ChatHistory, cursor === undefined ? { sessionId } : { sessionId, after: cursor });
          this.update((state) => state.withChatReloaded(sessionId, result));
          return;
        }
        let cursor = chat.forwardCursor;
        for (let page = 0; page < this.maxGapPages; page++) {
          const direction = cursor === undefined ? "newest" : "after";
          const result = await call(session, RpcMethods.ChatHistory, cursor === undefined ? { sessionId } : { sessionId, after: cursor });
          this.update((state) => state.withHistory(sessionId, direction, result));
          if (result.reset || direction === "newest" || !result.hasMore || result.cursor === undefined) break;
          cursor = result.cursor;
        }
      });
      filled &&= done;
    }
    return filled;
  }

  // --- The chats watched ---------------------------------------------------------------------------

  /** The last `chat.watch` asked for has not reached the engine: asking for the same chats sends it again. */
  get watchUnsent(): boolean {
    return this.wholeChats.unsent;
  }

  /**
   * Watches `watch`'s chats (`chat.watch`) on the open session, or remembers it for the next one, and fills
   * what a chat loaded earlier missed while it was not watched (the user was on another session or out of the
   * chat; as on Android). The catch-up runs in the queue, between two events, and
   * only while that session is still the open one (the next one catches up when it opens); this promise ends
   * once the watch was sent, not when the catch-up did. A watch that does not reach the engine is sent again
   * by the next one ({@link watchUnsent}).
   */
  async watchChats(watch: ChatWatchParams): Promise<void> {
    const generation = this.wholeChats.sending(watch);
    this.link.continuity.chatWatch = watch;
    const session = this.link.session.value;
    if (session === null || session.state.value.kind !== "open") return;
    if (!(await this.sendWatch(session, watch, generation))) return;
    void this.locked(async () => {
      if (this.link.session.value === session) await this.catchUp(session, watch, generation);
    });
  }

  /** Sends `watch` (of `generation`) on `session`; false when it failed (logged, and sent again by the next watch). */
  private async sendWatch(session: ProtocolSession, watch: ChatWatchParams, generation: number): Promise<boolean> {
    try {
      await watchChats(session, watch);
      this.wholeChats.taken(generation);
      return true;
    } catch (e) {
      if (!(e instanceof CallError)) throw e;
      this.logger("chat_watch_failed", { engine_id: this.engineId, error: e.kind, message: e.message });
      return false;
    }
  }

  /** `watch`'s chats arrive live: each loaded one that may have missed something gets it (`chat.history {after}`). */
  private async catchUp(session: ProtocolSession, watch: ChatWatchParams, generation: number): Promise<void> {
    const loaded = [...this.mutableState.value.chats].filter(([, chat]) => chat.loaded).map(([id]) => id);
    const missed = this.wholeChats.missing(watch, loaded);
    if (missed.size === 0 || (await this.fillChats(session, false, missed))) this.wholeChats.filled(watch, generation);
  }

  /** Runs a loading call; false when it failed (logged). */
  private async loading(method: string, block: () => Promise<void>): Promise<boolean> {
    try {
      await block();
      return true;
    } catch (e) {
      if (!(e instanceof CallError)) throw e;
      this.logger("state_load_failed", { engine_id: this.engineId, method, error: e.kind, message: e.message });
      return false;
    }
  }
}

/** A list as it was asked for, page by page, and the event its first page is current at: the later ones say the rest. */
interface Pages<Result> {
  readonly results: [Result, ...Result[]];
  readonly asOfSeq: number;
}

/** What `ask` answers for the list of `kind` for `key`: its result, then each page that follows ({@link HeldListKind.pages}). */
async function allPages<Key, Params, Result>(
  kind: HeldListKind<Key, Params, Result>,
  key: Key,
  ask: (params: Params) => Promise<Answer<Result>>,
): Promise<Pages<Result>> {
  const { result, asOfSeq } = await ask(kind.params(key));
  const results: [Result, ...Result[]] = [result];
  if (kind.pages === undefined) return { results, asOfSeq };
  let list = kind.fromResult(results[0], key);
  for (let next = kind.pages.next(list, key); next !== null; next = kind.pages.next(list, key)) {
    const page = (await ask(next)).result;
    results.push(page);
    list = kind.pages.add(list, page);
  }
  return { results, asOfSeq };
}
